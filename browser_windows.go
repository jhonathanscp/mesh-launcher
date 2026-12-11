//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"runtime"
	debugpkg "runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/jhonathanscp/mesh-launcher/internal/sources"
	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

// WebView2 embutido para fontes atrás de Managed Challenge do Cloudflare.
//
// Desenho: uma goroutine dedicada (LockOSThread + apartamento STA via COM)
// possui a janela Win32 e o Chromium (pkg/edge, mesmo bindings do Wails) de
// ponta a ponta; todas as chamadas ao navegador acontecem nessa thread,
// dentro do loop de mensagens. A captura do JSON lê o DOM após o desafio
// passar: scripts injetados via ExecuteScript publicam o texto no título
// do documento (em chunks) e o Go o lê via GetDocumentTitle, validando por
// sources.ParseHydraBytes antes de encerrar a sessão. Nenhum cookie é
// extraído para replay em net/http — a leitura acontece dentro do próprio
// navegador, com UserDataFolder persistente entre sincronizações.

const (
	winWM_DESTROY = 0x0002
	winWM_CLOSE   = 0x0010
	winWM_QUIT    = 0x0012

	winPM_REMOVE = 0x0001

	winSW_HIDE           = 0
	winSW_SHOW           = 5
	winSW_SHOWNOACTIVATE = 4

	winSM_CXSCREEN = 0
	winSM_CYSCREEN = 1

	winSWP_NOZORDER     = 0x0004
	winSWP_NOACTIVATE   = 0x0010
	winSWP_FRAMECHANGED = 0x0020
	winSWP_SHOWWINDOW   = 0x0040

	winWS_OVERLAPPED  = 0x00000000
	winWS_CAPTION     = 0x00C00000
	winWS_SYSMENU     = 0x00080000
	winWS_MINIMIZEBOX = 0x00010000
	winWS_THICKFRAME  = 0x00040000
	winWS_VISIBLE     = 0x10000000

	winCOINIT_APARTMENTTHREADED = 2

	winOffscreenCoord = -10000

	browserWindowWidth  = 800
	browserWindowHeight = 600

	// silentChallengeGrace é quanto tempo aguardamos a conclusão
	// silenciosa do desafio com a janela offscreen antes de exibi-la.
	silentChallengeGrace = 5 * time.Second
	// stuckWithoutJSONAfter mostra a janela quando nada de JSON aparece
	// mesmo sem desafio clássico detectado (página travada/erro).
	stuckWithoutJSONAfter = 12 * time.Second
	// interactiveTimeout é o orçamento para o usuário concluir um
	// desafio interativo (ex.: checkbox do Turnstile) com a janela visível.
	interactiveTimeout = 120 * time.Second
	// hardSessionTimeout é o teto absoluto de uma sessão de captura.
	hardSessionTimeout = 170 * time.Second
	probeInterval      = 700 * time.Millisecond
)

var (
	user32dll               = syscall.NewLazyDLL("user32.dll")
	ole32dll                = syscall.NewLazyDLL("ole32.dll")
	kernel32dll             = syscall.NewLazyDLL("kernel32.dll")
	procRegisterClassExW    = user32dll.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32dll.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32dll.NewProc("DefWindowProcW")
	procDestroyWindow       = user32dll.NewProc("DestroyWindow")
	procPeekMessageW        = user32dll.NewProc("PeekMessageW")
	procTranslateMessage    = user32dll.NewProc("TranslateMessage")
	procDispatchMessageW    = user32dll.NewProc("DispatchMessageW")
	procShowWindow          = user32dll.NewProc("ShowWindow")
	procSetWindowPos        = user32dll.NewProc("SetWindowPos")
	procSetForegroundWindow = user32dll.NewProc("SetForegroundWindow")
	procGetSystemMetrics    = user32dll.NewProc("GetSystemMetrics")
	procPostQuitMessage     = user32dll.NewProc("PostQuitMessage")
	procCoInitializeEx      = ole32dll.NewProc("CoInitializeEx")
	procCoUninitialize      = ole32dll.NewProc("CoUninitialize")
	procGetModuleHandleW    = kernel32dll.NewProc("GetModuleHandleW")
)

// activeBrowser é a instância única dona da janela (o WndProc é uma função
// livre registrada via NewCallback e acessa o fetcher por esta variável).
var activeBrowser *webViewBrowserFetcher

type winPoint struct{ X, Y int32 }

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	_       uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	_       uint32
	Pt      winPoint
	Private uint32
	_       uint32
}

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

func browserWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	// Um panic ao cruzar para o código nativo derrubaria o processo;
	// recuperamos e seguimos com o DefWindowProc padrão.
	defer func() { _ = recover() }()
	switch msg {
	case winWM_CLOSE:
		if activeBrowser != nil {
			select {
			case activeBrowser.userClosedCh <- struct{}{}:
			default:
			}
		}
		return 0
	case winWM_DESTROY:
		procPostQuitMessage.Call(0)
		return 0
	}
	r1, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r1
}

// buildProbeScript gera o script de sondagem executado na página já
// navegada. Ele publica o estado no título do documento (lido via
// GetDocumentTitle): "MESHSTAT:cf|wait|uploading|upfail:<seq>" durante o
// carregamento/desafio e "MESHSTAT:done:<total>" ao final. Quando o corpo
// já é o JSON da fonte, o texto é enviado em chunks de 1Mi via fetch para
// o servidor loopback do fetcher (uploadURL) — título e postMessage são
// evitados para payloads grandes (título trunca; mensagens de MBs pela
// ponte já causaram corrupção de heap nos bindings em testes).
func buildProbeScript(uploadURL string) string {
	return `(() => {
  const UPLOAD = ` + strconv.Quote(uploadURL) + `;
  try {
    window.__meshSeq = (window.__meshSeq || 0) + 1;
    const seq = window.__meshSeq;
    const curTitle = document.title || "";
    const text = document.body ? (document.body.innerText || "") : "";
    const cf = !!window._cf_chl_opt || curTitle.indexOf("Just a moment") !== -1 || curTitle.indexOf("Um momento") !== -1 || curTitle.indexOf("MESHSTAT:cf") === 0;
    const trimmed = text.trim();
    const ready = !cf && trimmed.length > 0 && trimmed.charAt(0) === "{";
    if (!ready) {
      window.__meshUploading = false; window.__meshDone = false;
      document.title = "MESHSTAT:" + (cf ? "cf" : "wait") + ":" + seq;
      return;
    }
    if (window.__meshDone) { document.title = "MESHSTAT:done:" + window.__meshTotal; return; }
    if (window.__meshUploading) { document.title = "MESHSTAT:uploading:" + seq; return; }
    window.__meshUploading = true;
    const full = text;
    const total = full.length;
    document.title = "MESHSTAT:uploading:" + seq;
    (async () => {
      try {
        const CH = 1048576;
        for (let i = 0; i * CH < total; i++) {
          const chunk = full.slice(i * CH, (i + 1) * CH);
          const r = await fetch(UPLOAD + "/upload", {method: "POST", headers: {"X-Mesh-Idx": "" + i, "X-Mesh-Total": "" + total}, body: chunk});
          if (!r.ok) throw new Error("upload status " + r.status);
        }
        window.__meshDone = true; window.__meshTotal = total; window.__meshUploading = false;
        document.title = "MESHSTAT:done:" + total;
      } catch (e) {
        window.__meshUploading = false;
        document.title = "MESHSTAT:upfail:" + seq;
      }
    })();
  } catch (e) {
    try { document.title = "MESHSTAT:wait"; } catch (ignored) {}
  }
})()`
}

var (
	errBrowserClosedByUser = errors.New("sources: verificação do Cloudflare cancelada pelo usuário (janela fechada)")
	errBrowserTimeout      = errors.New("sources: tempo limite excedido aguardando a verificação do Cloudflare")
	errBrowserClosed       = errors.New("sources: navegador embutido encerrado")
)

type browserFetchTask struct {
	url   string
	reply chan browserFetchOutcome
}

type browserFetchOutcome struct {
	data []byte
	err  error
}

type browserSession struct {
	task         browserFetchTask
	startedAt    time.Time
	navigated    bool
	needProbe    bool
	lastProbe    time.Time
	cf           bool
	title        string
	shown        bool
	shownAt      time.Time
	finished     bool
	lastLogState string

	// Espera do título publicado pelo probeScript.
	awaitingTitle bool
	titleDeadline time.Time
	lastTitle     string
	lastNavAt     time.Time
	lastTitlePoll time.Time
}

type webViewBrowserFetcher struct {
	userDataFolder string
	onStatus       func(phase string, rawURL string)

	mu        sync.Mutex
	startOnce sync.Once
	started   atomic.Bool
	closeOnce sync.Once

	tasks        chan browserFetchTask
	cancelCh     chan struct{}
	closeCh      chan struct{}
	done         chan struct{}
	navCh        chan struct{}
	userClosedCh chan struct{}

	runErr error

	// Servidor loopback que recebe o payload em chunks da página.
	uploadMu      sync.Mutex
	uploadBuf     []byte
	uploadIdx     int
	uploadBaseURL string
	uploadHTTP    *http.Server

	// Campos tocados apenas pela goroutine do navegador (e pelo WndProc,
	// que roda na mesma thread durante o dispatch de mensagens).
	controller *edge.ICoreWebView2Controller
	webview    *edge.ICoreWebView2
	hwnd       uintptr
}

func newBrowserFetcher(userDataFolder string, onStatus func(phase string, rawURL string)) sources.BrowserFetcher {
	return &webViewBrowserFetcher{
		userDataFolder: userDataFolder,
		onStatus:       onStatus,
		tasks:          make(chan browserFetchTask, 4),
		cancelCh:       make(chan struct{}, 4),
		closeCh:        make(chan struct{}),
		done:           make(chan struct{}),
		navCh:          make(chan struct{}, 4),
		userClosedCh:   make(chan struct{}, 4),
	}
}

// FetchInBrowser navega até a URL dentro do WebView2 dedicado e retorna o
// JSON capturado do DOM assim que o desafio Cloudflare (se houver) for
// concluído. Chamadas concorrentes são serializadas: há uma única janela.
func (f *webViewBrowserFetcher) FetchInBrowser(ctx context.Context, rawURL string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.startOnce.Do(func() {
		f.started.Store(true)
		go f.run()
	})

	reply := make(chan browserFetchOutcome, 1)
	select {
	case f.tasks <- browserFetchTask{url: rawURL, reply: reply}:
	case <-ctx.Done():
		return nil, fmt.Errorf("sources: verificação no navegador cancelada antes de iniciar: %w", ctx.Err())
	case <-f.done:
		return nil, fmt.Errorf("%w: %v", errBrowserClosed, f.runErr)
	}

	select {
	case out := <-reply:
		return out.data, out.err
	case <-ctx.Done():
		select {
		case f.cancelCh <- struct{}{}:
		default:
		}
		return nil, fmt.Errorf("sources: verificação no navegador cancelada ou expirada: %w", ctx.Err())
	case <-f.done:
		return nil, fmt.Errorf("%w: %v", errBrowserClosed, f.runErr)
	}
}

// Close encerra a thread do navegador (janela e apartamento COM).
func (f *webViewBrowserFetcher) Close() {
	f.closeOnce.Do(func() {
		if !f.started.Load() {
			close(f.done)
			return
		}
		close(f.closeCh)
	})
	if f.started.Load() {
		<-f.done
	}
}

func (f *webViewBrowserFetcher) emitStatus(phase, rawURL string) {
	if f.onStatus == nil {
		return
	}
	defer func() { _ = recover() }()
	f.onStatus(phase, rawURL)
}

func (f *webViewBrowserFetcher) createWindow() (uintptr, error) {
	className, err := windows.UTF16PtrFromString("MeshLauncherSourceVerifier")
	if err != nil {
		return 0, err
	}
	title, err := windows.UTF16PtrFromString("Verificação da fonte — Mesh")
	if err != nil {
		return 0, err
	}
	instanceHandle, _, _ := procGetModuleHandleW.Call(0)
	wc := wndClassEx{
		Size:      uint32(unsafe.Sizeof(wndClassEx{})),
		WndProc:   uintptr(edge.NewComProc(browserWndProc)),
		Instance:  instanceHandle,
		ClassName: className,
	}
	if r1, _, callErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r1 == 0 {
		// 1410 = ERROR_CLASS_ALREADY_EXISTS (aceitável em reuso da thread).
		if callErr != nil && syscall.Errno(1410) != callErr {
			log.Printf("sources: RegisterClassExW: %v", callErr)
		}
	}
	// Janela criada já visível mas totalmente offscreen, em tamanho real:
	// o compositor do WebView2 roda normalmente sem nada aparecer ao usuário.
	style := uint32(winWS_OVERLAPPED | winWS_CAPTION | winWS_SYSMENU | winWS_MINIMIZEBOX | winWS_THICKFRAME | winWS_VISIBLE)
	hwnd, _, callErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		uintptr(style),
		int32Arg(winOffscreenCoord),
		int32Arg(winOffscreenCoord),
		uintptr(browserWindowWidth),
		uintptr(browserWindowHeight),
		0, 0, instanceHandle, 0,
	)
	if hwnd == 0 {
		return 0, fmt.Errorf("sources: criar janela do WebView2: %v", callErr)
	}
	return hwnd, nil
}

// int32Arg converte um inteiro com sinal para o argumento uintptr das
// chamadas Win32 (coordenadas negativas offscreen preservam os bits).
func int32Arg(v int32) uintptr {
	return uintptr(int64(v))
}

func (f *webViewBrowserFetcher) setWindowPos(x, y, w, h int, flags uintptr) {
	procSetWindowPos.Call(f.hwnd, 0, int32Arg(int32(x)), int32Arg(int32(y)),
		int32Arg(int32(w)), int32Arg(int32(h)), flags)
}

func (f *webViewBrowserFetcher) showOffscreen() {
	f.setWindowPos(winOffscreenCoord, winOffscreenCoord, browserWindowWidth, browserWindowHeight,
		winSWP_NOZORDER|winSWP_NOACTIVATE)
	procShowWindow.Call(f.hwnd, winSW_SHOWNOACTIVATE)
}

func (f *webViewBrowserFetcher) showInteractive() {
	sw, _, _ := procGetSystemMetrics.Call(winSM_CXSCREEN)
	sh, _, _ := procGetSystemMetrics.Call(winSM_CYSCREEN)
	x := (int(sw) - browserWindowWidth) / 2
	y := (int(sh) - browserWindowHeight) / 2
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	f.setWindowPos(x, y, browserWindowWidth, browserWindowHeight, winSWP_SHOWWINDOW|winSWP_FRAMECHANGED)
	procShowWindow.Call(f.hwnd, winSW_SHOW)
	procSetForegroundWindow.Call(f.hwnd)
	if f.controller != nil {
		_ = f.controller.MoveFocus(edge.COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
	}
}

func (f *webViewBrowserFetcher) hideWindow() {
	procShowWindow.Call(f.hwnd, winSW_HIDE)
}

// pumpMessages despacha todas as mensagens pendentes da thread; retorna
// false quando WM_QUIT é recebido.
func (f *webViewBrowserFetcher) pumpMessages() bool {
	// O MSG fica no heap (nunca na stack da goroutine): o código nativo
	// mantém esse ponteiro durante o DispatchMessageW, e um crescimento
	// de stack no meio de um callback COM (strings de MBs, logging)
	// moveria um MSG de stack e corromperia o frame nativo.
	msg := new(winMsg)
	for {
		r1, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(msg)), 0, 0, 0, winPM_REMOVE)
		if r1 == 0 {
			return true
		}
		if msg.Message == winWM_QUIT {
			return false
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(msg)))
	}
}

// finishSession entrega o resultado uma única vez (canal com buffer 1).
func finishSession(s *browserSession, data []byte, err error) {
	if s == nil || s.finished {
		return
	}
	s.finished = true
	select {
	case s.task.reply <- browserFetchOutcome{data: data, err: err}:
	default:
	}
}

// getDocumentTitle lê o título corrente via ICoreWebView2::GetDocumentTitle
// (slot 48 da vtbl: IUnknown(3) + 45 métodos até GetDocumentTitle, na ordem
// de declaração dos bindings). O pacote edge não expõe esse método; a
// chamada direta evita a ponte postMessage para payloads grandes.
func (f *webViewBrowserFetcher) getDocumentTitle() string {
	if f.webview == nil {
		return ""
	}
	vtbl := *(*unsafe.Pointer)(unsafe.Pointer(f.webview))
	fn := *(*uintptr)(unsafe.Add(vtbl, 48*unsafe.Sizeof(uintptr(0))))
	var result *uint16
	hr, _, _ := syscall.SyscallN(fn, uintptr(unsafe.Pointer(f.webview)), uintptr(unsafe.Pointer(&result)))
	if int32(hr) < 0 || result == nil {
		return ""
	}
	s := windows.UTF16PtrToString(result)
	windows.CoTaskMemFree(unsafe.Pointer(result))
	return s
}

// startUploadServer sobe o servidor loopback que recebe, em chunks, o
// JSON capturado da página. A página (HTTPS) fala com 127.0.0.1 (loopback
// é contexto seguro e isento de bloqueio de mixed content no Chromium);
// o CORS é liberado pelo próprio servidor.
func (f *webViewBrowserFetcher) startUploadServer() error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("sources: servidor loopback do WebView2: %w", err)
	}
	f.uploadBaseURL = "http://" + ln.Addr().String()
	f.uploadHTTP = &http.Server{Handler: http.HandlerFunc(f.serveUpload)}
	go func() { _ = f.uploadHTTP.Serve(ln) }()
	return nil
}

func (f *webViewBrowserFetcher) resetUpload() {
	f.uploadMu.Lock()
	f.uploadBuf = f.uploadBuf[:0]
	f.uploadIdx = 0
	f.uploadMu.Unlock()
}

func (f *webViewBrowserFetcher) snapshotUpload() []byte {
	f.uploadMu.Lock()
	defer f.uploadMu.Unlock()
	out := make([]byte, len(f.uploadBuf))
	copy(out, f.uploadBuf)
	return out
}

func (f *webViewBrowserFetcher) serveUpload(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if origin == "" {
		origin = "*"
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Vary", "Origin")
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Mesh-Idx, X-Mesh-Total")
		w.Header().Set("Access-Control-Max-Age", "600")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.URL.Path != "/upload" || r.Method != http.MethodPost {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, (2<<20)+1))
	if err != nil || len(body) > 2<<20 {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	idx, err := strconv.Atoi(r.Header.Get("X-Mesh-Idx"))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.uploadMu.Lock()
	defer f.uploadMu.Unlock()
	if idx == 0 {
		f.uploadBuf = f.uploadBuf[:0]
		f.uploadIdx = 0
	}
	if idx != f.uploadIdx {
		w.WriteHeader(http.StatusConflict)
		return
	}
	if len(f.uploadBuf)+len(body) > (50<<20)+(2<<20) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	f.uploadBuf = append(f.uploadBuf, body...)
	f.uploadIdx++
	w.WriteHeader(http.StatusNoContent)
}

// resetUploadScripts limpa no JS as flags de upload para uma nova tentativa.
const resetUploadScripts = `window.__meshUploading = false; window.__meshDone = false;`

// handleTitle interpreta o estado publicado pelo probeScript no título do
// documento. Em "done", valida o payload remontado pelo servidor loopback
// e encerra a sessão em caso de sucesso; retorna true nesse caso (ou em
// erro definitivo).
func (f *webViewBrowserFetcher) handleTitle(s *browserSession, title string) bool {
	if !strings.HasPrefix(title, "MESHSTAT:") {
		return false
	}
	kind := title
	if i := strings.LastIndex(title, ":"); i > len("MESHSTAT:") {
		kind = title[:i]
	}
	if kind != s.lastLogState {
		s.lastLogState = kind
		log.Printf("sources: sondagem de %s -> %s", s.task.url, kind)
	}
	switch {
	case strings.HasPrefix(title, "MESHSTAT:cf"):
		s.cf = true
		f.resetUpload()
		return false
	case strings.HasPrefix(title, "MESHSTAT:wait"):
		s.cf = false
		return false
	case strings.HasPrefix(title, "MESHSTAT:uploading"):
		s.cf = false
		return false
	case strings.HasPrefix(title, "MESHSTAT:upfail"):
		s.cf = false
		s.needProbe = true
		return false
	case strings.HasPrefix(title, "MESHSTAT:done:"):
		s.cf = false
		total, _ := strconv.Atoi(strings.TrimPrefix(title, "MESHSTAT:done:"))
		if total > 50<<20 {
			finishSession(s, nil, fmt.Errorf("sources: fonte %s excede o limite de 50 MB", s.task.url))
			f.emitStatus("error", s.task.url)
			return true
		}
		text := extractJSONText(string(f.snapshotUpload()))
		if text == "" {
			return false
		}
		if len(text) > 50<<20 {
			finishSession(s, nil, fmt.Errorf("sources: fonte %s excede o limite de 50 MB", s.task.url))
			f.emitStatus("error", s.task.url)
			return true
		}
		if _, err := sources.ParseHydraBytes([]byte(text)); err != nil {
			// Bytes recebidos não formam o JSON esperado (transferência
			// incompleta ou página recarregada no meio): limpa os dois lados
			// e deixa a próxima sondagem reenviar do zero.
			log.Printf("sources: payload capturado de %s ainda inválido como JSON Hydra: %v", s.task.url, err)
			f.resetUpload()
			if f.webview != nil {
				_ = f.webview.ExecuteScript(resetUploadScripts, nil)
			}
			s.needProbe = true
			return false
		}
		finishSession(s, []byte(text), nil)
		f.emitStatus("done", s.task.url)
		return true
	}
	return false
}

// extractJSONText recorta o documento JSON do texto renderizado pelo
// visualizador de JSON do Chromium (do primeiro "{" ao último "}").
func extractJSONText(text string) string {
	text = strings.TrimPrefix(text, "\ufeff")
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end < start {
		return strings.TrimSpace(text)
	}
	return text[start : end+1]
}

func (f *webViewBrowserFetcher) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(f.done)

	hr, _, _ := procCoInitializeEx.Call(0, winCOINIT_APARTMENTTHREADED)
	if int32(hr) < 0 && hr != 1 { // S_FALSE = já inicializado nesta thread
		f.runErr = fmt.Errorf("CoInitializeEx falhou (HRESULT %#x)", hr)
		log.Printf("sources: %v", f.runErr)
		return
	}
	defer procCoUninitialize.Call()

	activeBrowser = f
	hwnd, err := f.createWindow()
	if err != nil {
		f.runErr = err
		log.Printf("sources: %v", err)
		return
	}
	f.hwnd = hwnd
	defer procDestroyWindow.Call(hwnd)

	if err := f.startUploadServer(); err != nil {
		f.runErr = err
		log.Printf("sources: %v", err)
		return
	}
	defer f.uploadHTTP.Close()

	chromium := edge.NewChromium()
	chromium.DataPath = f.userDataFolder
	chromium.SetErrorCallback(func(err error) {
		log.Printf("sources: webview2: %v", err)
	})
	chromium.NavigationCompletedCallback = func(_ *edge.ICoreWebView2, _ *edge.ICoreWebView2NavigationCompletedEventArgs) {
		select {
		case f.navCh <- struct{}{}:
		default:
		}
	}

	// Embed bombeia a fila de mensagens até o controller ficar pronto.
	chromium.Embed(hwnd)

	controller := chromium.GetController()
	if controller == nil {
		f.runErr = errors.New("sources: controller WebView2 indisponível após Embed")
		log.Printf("sources: %v", f.runErr)
		return
	}
	f.controller = controller
	webview, err := controller.GetCoreWebView2()
	if err != nil || webview == nil {
		f.runErr = fmt.Errorf("sources: obter ICoreWebView2: %v", err)
		log.Printf("sources: %v", f.runErr)
		return
	}
	f.webview = webview
	_ = controller.PutBounds(edge.Rect{Left: 0, Top: 0, Right: browserWindowWidth, Bottom: browserWindowHeight})

	var current *browserSession
	// Última linha de defesa: um panic na thread do navegador (callbacks
	// COM, títulos, uploads) encerra o fetcher com erro claro em vez de
	// derrubar o launcher inteiro; as tentativas HTTP seguem funcionando
	// e um novo processo restaura o navegador embutido.
	defer func() {
		if r := recover(); r != nil {
			log.Printf("sources: panic no fetcher WebView2 recuperado: %v\n%s", r, debugpkg.Stack())
			f.runErr = fmt.Errorf("sources: panic no navegador embutido: %v", r)
			if current != nil {
				finishSession(current, nil, f.runErr)
				current = nil
			}
		}
	}()
	quit := false
	for !quit {
		// Canal de eventos da sessão (não-bloqueante).
		select {
		case <-f.closeCh:
			if current != nil {
				finishSession(current, nil, errBrowserClosed)
				current = nil
			}
			quit = true
		case task := <-f.tasks:
			if current != nil {
				finishSession(current, nil, errors.New("sources: captura anterior substituída por nova sincronização"))
			}
			f.showOffscreen()
			f.resetUpload()
			current = &browserSession{task: task, startedAt: time.Now(), lastNavAt: time.Now()}
			log.Printf("sources: navegando para %s no WebView2 (offscreen)", task.url)
			if err := webview.Navigate(task.url); err != nil {
				log.Printf("sources: navegar para %s no WebView2: %v", task.url, err)
				finishSession(current, nil, fmt.Errorf("sources: navegar para a fonte no navegador: %w", err))
				f.emitStatus("error", task.url)
				f.hideWindow()
				current = nil
			}
		case <-f.cancelCh:
			if current != nil {
				finishSession(current, nil, fmt.Errorf("sources: verificação no navegador cancelada: %w", context.Canceled))
				f.emitStatus("error", current.task.url)
				f.hideWindow()
				_ = webview.Navigate("about:blank")
				current = nil
			}
		case <-f.userClosedCh:
			if current != nil {
				finishSession(current, nil, errBrowserClosedByUser)
				f.emitStatus("error", current.task.url)
				f.hideWindow()
				_ = webview.Navigate("about:blank")
				current = nil
			}
		case <-f.navCh:
			if current != nil {
				current.navigated = true
				current.needProbe = true
				current.lastNavAt = time.Now()
				log.Printf("sources: navegação concluída para %s", current.task.url)
			}
		default:
		}
		if quit {
			break
		}

		if !f.pumpMessages() {
			break
		}

		if current != nil {
			now := time.Now()
			elapsed := now.Sub(current.startedAt)
			switch {
			case elapsed > hardSessionTimeout:
				log.Printf("sources: sessão WebView2 para %s excedeu o teto de %v", current.task.url, hardSessionTimeout)
				finishSession(current, nil, errBrowserTimeout)
				f.emitStatus("error", current.task.url)
				f.hideWindow()
				_ = webview.Navigate("about:blank")
				current = nil
			case !current.shown && ((current.cf && elapsed > silentChallengeGrace) || elapsed > stuckWithoutJSONAfter):
				current.shown = true
				current.shownAt = now
				log.Printf("sources: desafio Cloudflare ainda ativo para %s; exibindo janela de verificação", current.task.url)
				f.showInteractive()
				f.emitStatus("challenge", current.task.url)
			case current.shown && now.Sub(current.shownAt) > interactiveTimeout:
				log.Printf("sources: janela interativa para %s excedeu %v sem concluir o desafio", current.task.url, interactiveTimeout)
				finishSession(current, nil, errBrowserTimeout)
				f.emitStatus("error", current.task.url)
				f.hideWindow()
				_ = webview.Navigate("about:blank")
				current = nil
			}
			// Sonda preferencialmente após o NavigationCompleted (sondar
			// durante a troca de página executa o script num documento
			// moribundo); após 3s sem o evento, sonda mesmo assim — o
			// script é idempotente e só lê o DOM corrente. O resultado
			// volta pelo título do documento (ver getDocumentTitle).
			if current != nil && (current.navigated || elapsed > 3*time.Second) {
				if current.awaitingTitle {
					if now.After(current.titleDeadline) {
						current.awaitingTitle = false
					} else if now.Sub(current.lastTitlePoll) >= 100*time.Millisecond {
						current.lastTitlePoll = now
						if t := f.getDocumentTitle(); t != current.lastTitle {
							current.awaitingTitle = false
							if f.handleTitle(current, t) {
								f.hideWindow()
								_ = webview.Navigate("about:blank")
								current = nil
							}
						}
					}
				}
				// Nada de sondar logo após uma navegação: a página do
				// desafio recarrega várias vezes e o script cairia num
				// documento em teardown.
				if current != nil && !current.awaitingTitle && now.Sub(current.lastNavAt) > 1000*time.Millisecond && (current.needProbe || now.Sub(current.lastProbe) > probeInterval) {
					current.lastTitle = f.getDocumentTitle()
					current.lastProbe = now
					current.needProbe = false
					if err := webview.ExecuteScript(buildProbeScript(f.uploadBaseURL), nil); err != nil {
						log.Printf("sources: sondar página de %s: %v", current.task.url, err)
					} else {
						current.awaitingTitle = true
						current.titleDeadline = now.Add(2 * time.Second)
					}
				}
			}
		} else {
			time.Sleep(15 * time.Millisecond)
		}
		if current != nil {
			// Respiro do loop ocupado: sem ele a thread do navegador gira
			// a 100% despachando mensagens e pode competir com o restante
			// do processo (servidor local, renderização).
			time.Sleep(10 * time.Millisecond)
		}
	}

	if f.webview != nil {
		f.webview.Release()
	}
	if f.controller != nil {
		f.controller.Release()
	}
}
