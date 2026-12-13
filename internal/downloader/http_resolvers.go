package downloader

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

// httpUserAgent é o UA enviado nas chamadas de API dos hosters e no
// download direto (mesma família Chrome/Windows usada nas fontes).
const httpUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// ResolvedDownload é o resultado de um HTTPResolver: a URL direta pronta
// para o GET de streaming, headers obrigatórios (ex.: Cookie do Gofile),
// o nome de arquivo conhecido (se houver) e o rótulo do hoster.
type ResolvedDownload struct {
	URL      string
	Headers  map[string]string
	Filename string
	Label    string
}

// HTTPResolver resolve a página de um hoster para o link direto do arquivo.
type HTTPResolver interface {
	Name() string
	Match(rawURL string) bool
	Resolve(ctx context.Context, client *http.Client, rawURL string) (*ResolvedDownload, error)
}

// DefaultResolvers devolve a cadeia padrão: hosters conhecidos primeiro,
// DirectResolver como fallback validado.
func DefaultResolvers() []HTTPResolver {
	return []HTTPResolver{
		PixeldrainResolver{},
		&GofileResolver{},
		BuzzheavierResolver{},
		DirectResolver{},
	}
}

func parseHTTPURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("%w: %q", ErrInvalidHTTP, rawURL)
	}
	return u, nil
}

func hostIs(host string, allowed ...string) bool {
	host = strings.ToLower(host)
	for _, a := range allowed {
		if host == a || strings.HasSuffix(host, "."+a) {
			return true
		}
	}
	return false
}

// firstPathSegment devolve o primeiro segmento não vazio do path após prefix.
func firstPathSegment(path, prefix string) string {
	rest := strings.TrimPrefix(path, prefix)
	rest = strings.Trim(rest, "/")
	if rest == "" {
		return ""
	}
	if i := strings.Index(rest, "/"); i >= 0 {
		return rest[:i]
	}
	return rest
}

// HosterLabel devolve o rótulo amigável do hoster de uma URL HTTP(S).
func HosterLabel(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "HTTP Direto"
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case hostIs(host, "gofile.io"):
		return "Gofile"
	case hostIs(host, "buzzheavier.com", "bzzhr.co"):
		return "Buzzheavier"
	case hostIs(host, "pixeldrain.com"):
		return "Pixeldrain"
	case strings.Contains(host, "datanodes"):
		return "DataNodes"
	case strings.Contains(host, "vikingfile"):
		return "VikingFile"
	case hostIs(host, "mediafire.com"):
		return "MediaFire"
	default:
		return "HTTP Direto"
	}
}

func newAPIRequest(ctx context.Context, method, rawURL string, headers map[string]string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", httpUserAgent)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req, nil
}

func readLimited(resp *http.Response, limit int64) ([]byte, error) {
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// ---- Pixeldrain -----------------------------------------------------------

// PixeldrainResolver converte pixeldrain.com/u/{id} para a API de download.
type PixeldrainResolver struct{}

func (PixeldrainResolver) Name() string { return "Pixeldrain" }

func (PixeldrainResolver) Match(rawURL string) bool {
	u, err := parseHTTPURL(rawURL)
	return err == nil && hostIs(u.Hostname(), "pixeldrain.com") && strings.HasPrefix(u.Path, "/u/")
}

func (PixeldrainResolver) Resolve(_ context.Context, _ *http.Client, rawURL string) (*ResolvedDownload, error) {
	u, err := parseHTTPURL(rawURL)
	if err != nil {
		return nil, err
	}
	id := firstPathSegment(u.Path, "/u/")
	if id == "" {
		return nil, fmt.Errorf("%w: link Pixeldrain sem ID de arquivo", ErrUnsupportedHost)
	}
	return &ResolvedDownload{
		URL:   "https://pixeldrain.com/api/file/" + url.PathEscape(id) + "?download",
		Label: "Pixeldrain",
	}, nil
}

// ---- Gofile ---------------------------------------------------------------

// GofileResolver usa a API atual do Gofile (verificado empiricamente):
//  1. POST /accounts → token guest;
//  2. X-Website-Token = generateWT(token) executando o /js/wt.obf.js
//     oficial num interpretador JS puro Go (goja, zero CGO) — o script é
//     baixado fresco a cada sessão porque o segredo rotaciona no servidor;
//  3. GET /contents/{id} com Bearer + X-Website-Token → children[].link
//     (URL direta file-*.gofile.io/download/...; download exige o cookie
//     accountToken).
type GofileResolver struct {
	// APIBase é sobrescrevível em testes (httptest). Vazio = api.gofile.io.
	APIBase string
	// ScriptURL é a URL do wt.obf.js em testes. Vazio = gofile.io/js/wt.obf.js.
	ScriptURL string

	mu     sync.Mutex
	script string
}

func (*GofileResolver) Name() string { return "Gofile" }

func (*GofileResolver) Match(rawURL string) bool {
	u, err := parseHTTPURL(rawURL)
	return err == nil && hostIs(u.Hostname(), "gofile.io") && strings.HasPrefix(u.Path, "/d/")
}

func (r *GofileResolver) base() string {
	if strings.TrimSpace(r.APIBase) != "" {
		return strings.TrimRight(r.APIBase, "/")
	}
	return "https://api.gofile.io"
}

func (r *GofileResolver) scriptURL() string {
	if strings.TrimSpace(r.ScriptURL) != "" {
		return r.ScriptURL
	}
	return "https://gofile.io/js/wt.obf.js"
}

// fetchScript baixa (com cache em memória) o gerador wt.obf.js oficial.
func (r *GofileResolver) fetchScript(ctx context.Context, client *http.Client) (string, error) {
	r.mu.Lock()
	if r.script != "" {
		script := r.script
		r.mu.Unlock()
		return script, nil
	}
	r.mu.Unlock()

	req, err := newAPIRequest(ctx, http.MethodGet, r.scriptURL(), nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("gofile: baixar wt.obf.js: %w", err)
	}
	body, _ := readLimited(resp, 1<<20)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gofile: wt.obf.js respondeu HTTP %d", resp.StatusCode)
	}
	r.mu.Lock()
	r.script = string(body)
	r.mu.Unlock()
	return r.script, nil
}

// generateWebsiteToken executa generateWT(token) do wt.obf.js via goja
// (puro Go). O script só usa primitivas de linguagem + navigator básico.
func (r *GofileResolver) generateWebsiteToken(ctx context.Context, client *http.Client, token string) (string, error) {
	script, err := r.fetchScript(ctx, client)
	if err != nil {
		return "", err
	}
	type result struct {
		wt  string
		err error
	}
	done := make(chan result, 1)
	go func() {
		vm := goja.New()
		if _, err := vm.RunString(`var navigator = {language: "pt-BR", userAgent: ` + strconv.Quote(httpUserAgent) + `, platform: "Win32"};`); err != nil {
			done <- result{"", fmt.Errorf("gofile: preparar JS do token: %w", err)}
			return
		}
		if _, err := vm.RunString(script); err != nil {
			done <- result{"", fmt.Errorf("gofile: executar wt.obf.js: %w", err)}
			return
		}
		fn, ok := vm.Get("generateWT").Export().(func(goja.FunctionCall) goja.Value)
		if !ok {
			done <- result{"", fmt.Errorf("gofile: generateWT indisponível no wt.obf.js")}
			return
		}
		out := fn(goja.FunctionCall{Arguments: []goja.Value{vm.ToValue(token)}}).String()
		if strings.TrimSpace(out) == "" {
			done <- result{"", fmt.Errorf("gofile: generateWT retornou token vazio")}
			return
		}
		done <- result{out, nil}
	}()
	select {
	case res := <-done:
		return res.wt, res.err
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(15 * time.Second):
		return "", fmt.Errorf("gofile: tempo esgotado ao gerar token do site")
	}
}

func (r *GofileResolver) Resolve(ctx context.Context, client *http.Client, rawURL string) (*ResolvedDownload, error) {
	u, err := parseHTTPURL(rawURL)
	if err != nil {
		return nil, err
	}
	contentID := firstPathSegment(u.Path, "/d/")
	if contentID == "" {
		return nil, fmt.Errorf("%w: link Gofile sem ID de conteúdo", ErrUnsupportedHost)
	}
	base := r.base()

	// 1) Token guest: POST /accounts → data.token.
	token := ""
	{
		req, err := newAPIRequest(ctx, http.MethodPost, base+"/accounts", nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("gofile: obter token guest: %w", err)
		}
		body, _ := readLimited(resp, 1<<20)
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("gofile: token guest respondeu HTTP %d", resp.StatusCode)
		}
		var parsed struct {
			Data struct {
				Token string `json:"token"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil || parsed.Data.Token == "" {
			return nil, fmt.Errorf("gofile: resposta de token guest inválida")
		}
		token = parsed.Data.Token
	}

	// 2) X-Website-Token atual: generateWT(token) via wt.obf.js (goja).
	wt, err := r.generateWebsiteToken(ctx, client, token)
	if err != nil {
		return nil, err
	}

	// 3) Conteúdo: GET /contents/{id} com Bearer + X-Website-Token
	//    → data.children[*].link (arquivo direto em file-*.gofile.io).
	query := url.Values{
		"page":         {"1"},
		"pageSize":     {"100"},
		"sortField":    {"name"},
		"sortDirection": {"1"},
	}
	contentsURL := base + "/contents/" + url.PathEscape(contentID) + "?" + query.Encode()
	req, err := newAPIRequest(ctx, http.MethodGet, contentsURL, map[string]string{
		"Authorization":   "Bearer " + token,
		"X-Website-Token": wt,
		"X-BL":            "pt-BR",
		"Cookie":          "accountToken=" + token,
	})
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gofile: consultar conteúdo: %w", err)
	}
	body, _ := readLimited(resp, 4<<20)
	var parsed struct {
		Status string `json:"status"`
		Data   struct {
			CanAccess  *bool `json:"canAccess"`
			Children   map[string]struct {
				Name       string `json:"name"`
				Type       string `json:"type"`
				Link       string `json:"link"`
				DirectLink string `json:"directLink"`
			} `json:"children"`
			DirectLink string `json:"directLink"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &parsed)
	if resp.StatusCode != http.StatusOK || parsed.Status != "ok" {
		switch parsed.Status {
		case "error-notPremium":
			return nil, fmt.Errorf("%w: o Gofile exige conta premium para este conteúdo", ErrUnsupportedHost)
		case "error-token", "error-wrongToken":
			return nil, fmt.Errorf("gofile: token recusado pelo servidor (%s) — tente baixar novamente", parsed.Status)
		case "":
			return nil, fmt.Errorf("gofile: conteúdo respondeu HTTP %d", resp.StatusCode)
		default:
			return nil, fmt.Errorf("gofile: conteúdo retornou %s (HTTP %d)", parsed.Status, resp.StatusCode)
		}
	}
	if parsed.Data.CanAccess != nil && !*parsed.Data.CanAccess {
		return nil, fmt.Errorf("%w: conteúdo protegido por senha ou verificação no Gofile", ErrUnsupportedHost)
	}

	direct, filename := parsed.Data.DirectLink, ""
	if direct == "" {
		type child struct{ name, link string; isFile bool }
		var files []child
		for _, c := range parsed.Data.Children {
			link := c.Link
			if link == "" {
				link = c.DirectLink
			}
			if link != "" {
				files = append(files, child{c.Name, link, c.Type == "file"})
			}
		}
		sort.Slice(files, func(i, j int) bool {
			if files[i].isFile != files[j].isFile {
				return files[i].isFile
			}
			return files[i].name < files[j].name
		})
		if len(files) > 0 {
			direct, filename = files[0].link, files[0].name
		}
	}
	if direct == "" {
		return nil, fmt.Errorf("%w: Gofile não retornou link direto para este conteúdo", ErrUnsupportedHost)
	}
	return &ResolvedDownload{
		URL:      direct,
		Headers:  map[string]string{"Cookie": "accountToken=" + token},
		Filename: filename,
		Label:    "Gofile",
	}, nil
}

// ---- Buzzheavier ----------------------------------------------------------

// BuzzheavierResolver segue a página do arquivo até a rota /download e
// captura o redirecionamento direto (HX-Redirect ou Location).
type BuzzheavierResolver struct {
	// Base é sobrescrevível em testes (httptest). Vazio = buzzheavier.com.
	Base string
}

func (BuzzheavierResolver) Name() string { return "Buzzheavier" }

func (r BuzzheavierResolver) Match(rawURL string) bool {
	u, err := parseHTTPURL(rawURL)
	return err == nil && hostIs(u.Hostname(), "buzzheavier.com", "bzzhr.co")
}

func (r BuzzheavierResolver) Resolve(ctx context.Context, client *http.Client, rawURL string) (*ResolvedDownload, error) {
	u, err := parseHTTPURL(rawURL)
	if err != nil {
		return nil, err
	}
	pageURL := u
	if strings.TrimSpace(r.Base) != "" {
		base, err := url.Parse(r.Base)
		if err != nil {
			return nil, fmt.Errorf("%w: base Buzzheavier inválida", ErrInvalidHTTP)
		}
		pageURL = base.ResolveReference(&url.URL{Path: u.Path})
	}

	// Sem seguir redirect na etapa do /download para capturar Location/HX-Redirect.
	noRedirect := *client
	noRedirect.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}

	// 1) Página do arquivo: localizar o href de download (ou vir já redirecionada).
	req, err := newAPIRequest(ctx, http.MethodGet, pageURL.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("buzzheavier: abrir página do arquivo: %w", err)
	}
	body, _ := readLimited(resp, 512<<10)
	if hx := strings.TrimSpace(resp.Header.Get("HX-Redirect")); hx != "" {
		return &ResolvedDownload{URL: resolveAgainst(pageURL, hx), Label: "Buzzheavier"}, nil
	}
	href := findDownloadHref(string(body))
	if href == "" {
		if !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
			// A própria URL já é o arquivo.
			return &ResolvedDownload{URL: pageURL.String(), Label: "Buzzheavier"}, nil
		}
		return nil, fmt.Errorf("%w: Buzzheavier não expôs link de download nesta página", ErrUnsupportedHost)
	}
	downloadURL := resolveAgainst(pageURL, href)

	// 2) Rota de download com headers HTMX: capturar o redirect direto.
	req2, err := newAPIRequest(ctx, http.MethodGet, downloadURL, map[string]string{
		"HX-Request": "true",
		"Accept":     "text/html,application/xhtml+xml,*/*;q=0.8",
	})
	if err != nil {
		return nil, err
	}
	resp2, err := noRedirect.Do(req2)
	if err != nil {
		return nil, fmt.Errorf("buzzheavier: rota de download: %w", err)
	}
	_, _ = readLimited(resp2, 64<<10)
	if hx := strings.TrimSpace(resp2.Header.Get("HX-Redirect")); hx != "" {
		return &ResolvedDownload{URL: resolveAgainst(pageURL, hx), Label: "Buzzheavier"}, nil
	}
	if loc := strings.TrimSpace(resp2.Header.Get("Location")); resp2.StatusCode >= 300 && resp2.StatusCode < 400 && loc != "" {
		return &ResolvedDownload{URL: resolveAgainst(pageURL, loc), Label: "Buzzheavier"}, nil
	}
	if resp2.StatusCode >= 200 && resp2.StatusCode < 300 {
		// O próprio endpoint entrega o arquivo (o provider revalida o Content-Type).
		return &ResolvedDownload{URL: downloadURL, Label: "Buzzheavier"}, nil
	}
	return nil, fmt.Errorf("%w: Buzzheavier respondeu HTTP %d na rota de download", ErrUnsupportedHost, resp2.StatusCode)
}

var downloadHrefRe = regexp.MustCompile(`href="([^"]*[Dd]ownload[^"]*)"`)

func findDownloadHref(html string) string {
	m := downloadHrefRe.FindStringSubmatch(html)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(m[1])
}

func resolveAgainst(base *url.URL, ref string) string {
	parsed, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return base.ResolveReference(parsed).String()
}

// ---- Direto ---------------------------------------------------------------

// DirectResolver é o fallback: testa a URL diretamente via HEAD
// (com GET Range de 1 byte quando HEAD não é suportado).
type DirectResolver struct{}

func (DirectResolver) Name() string { return "HTTP Direto" }

func (DirectResolver) Match(rawURL string) bool { return IsHTTPURI(rawURL) }

func (DirectResolver) Resolve(ctx context.Context, client *http.Client, rawURL string) (*ResolvedDownload, error) {
	if _, err := parseHTTPURL(rawURL); err != nil {
		return nil, err
	}
	label := HosterLabel(rawURL)

	probe := func(method string, headers map[string]string) (*http.Response, error) {
		req, err := newAPIRequest(ctx, method, rawURL, headers)
		if err != nil {
			return nil, err
		}
		return client.Do(req)
	}

	resp, err := probe(http.MethodHead, nil)
	if err != nil || resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented {
		if resp != nil {
			_ = resp.Body.Close()
		}
		resp, err = probe(http.MethodGet, map[string]string{
			"Accept":  "application/octet-stream,*/*;q=0.8",
			"Range":   "bytes=0-0",
			"Referer": rawURL,
		})
		if err != nil {
			// Sem sondagem conclusiva: devolve a URL e deixa o download decidir.
			return &ResolvedDownload{URL: rawURL, Label: label}, nil
		}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedHost, label)
	}
	return &ResolvedDownload{URL: rawURL, Label: label}, nil
}
