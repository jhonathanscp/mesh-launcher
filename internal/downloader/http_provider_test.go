package downloader

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/config"
	"github.com/jhonathanscp/mesh-launcher/internal/database"
	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
)

type captureEmitter struct {
	mu        sync.Mutex
	progress  []DownloadProgress
	updated   []DownloadProgress
	completed []DownloadProgress
}

func (c *captureEmitter) Emit(eventName string, data ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(data) == 0 {
		return
	}
	switch v := data[0].(type) {
	case DownloadProgress:
		switch eventName {
		case EventProgress:
			c.progress = append(c.progress, v)
		case EventUpdated:
			c.updated = append(c.updated, v)
		case EventCompleted:
			c.completed = append(c.completed, v)
		}
	case []DownloadProgress:
		c.progress = append(c.progress, v...)
	}
}

func newHTTPTestProvider(t *testing.T, emitter EventEmitter) (*HTTPProvider, *repository.DownloadsRepository, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "mesh.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	downloadDir := filepath.Join(dir, "downloads")
	repo := repository.NewDownloads(db)
	provider := NewHTTPProvider(repo, emitter, func() string { return downloadDir })
	if err := provider.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = provider.Close() })
	return provider, repo, downloadDir
}

func waitForStatus(t *testing.T, provider *HTTPProvider, id, want string) DownloadProgress {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		list, err := provider.List(context.Background())
		if err == nil {
			for _, item := range list {
				if item.Infohash == id && item.Status == want {
					return item
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	list, _ := provider.List(context.Background())
	for _, item := range list {
		if item.Infohash == id {
			t.Fatalf("status não chegou a %q: %+v", want, item)
		}
	}
	t.Fatalf("download %s não encontrado na lista (status %q)", id, want)
	return DownloadProgress{}
}

func patternBytes(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i % 251)
	}
	return b
}

func servePayload(w http.ResponseWriter, r *http.Request, payload []byte) {
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
	_, _ = w.Write(payload)
}

func TestHTTPDirectCompleteAtomicRename(t *testing.T) {
	payload := patternBytes(300_000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="game.zip"`)
		servePayload(w, r, payload)
	}))
	defer srv.Close()

	provider, _, downloadDir := newHTTPTestProvider(t, &captureEmitter{})
	ctx := context.Background()
	id, err := provider.AddMagnet(ctx, AddDownloadRequest{
		Title: "Game Teste",
		URI:   srv.URL + "/download?token=x",
	})
	if err != nil {
		t.Fatalf("AddMagnet: %v", err)
	}
	if !strings.HasPrefix(id, "http-") {
		t.Fatalf("id = %q, want prefixo http-", id)
	}
	item := waitForStatus(t, provider, id, StatusCompleted)
	if item.Protocol != ProtocolHTTP || item.Filename != "game.zip" {
		t.Errorf("item = %+v, want protocol=http filename=game.zip", item)
	}
	if item.DownloadedBytes != int64(len(payload)) || item.TotalBytes != int64(len(payload)) {
		t.Errorf("bytes item = %d/%d, want %d", item.DownloadedBytes, item.TotalBytes, len(payload))
	}
	final := filepath.Join(downloadDir, "game.zip")
	got, err := os.ReadFile(final)
	if err != nil {
		t.Fatalf("ler arquivo final: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Errorf("conteúdo final difere do payload (%d bytes)", len(got))
	}
	if _, err := os.Stat(final + ".part"); !os.IsNotExist(err) {
		t.Errorf(".part deveria ter sido renomeado (stat err=%v)", err)
	}
}

func TestHTTPPauseResumeWithRange(t *testing.T) {
	payload := patternBytes(512_000)
	half := len(payload) / 2
	var rangeSeen atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
			return
		}
		rangeHeader := r.Header.Get("Range")
		if rangeHeader == "" {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
			_, _ = w.Write(payload[:half])
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done() // segura até o Pause cancelar
			return
		}
		rangeSeen.Store(rangeHeader)
		var start int
		if _, err := fmt.Sscanf(rangeHeader, "bytes=%d-", &start); err != nil || start != half {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(payload)-1, len(payload)))
		w.Header().Set("Content-Length", fmt.Sprint(len(payload)-start))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[start:])
	}))
	defer srv.Close()

	provider, repo, downloadDir := newHTTPTestProvider(t, &captureEmitter{})
	ctx := context.Background()
	id, err := provider.AddMagnet(ctx, AddDownloadRequest{
		Title: "Game Pausável",
		URI:   srv.URL + "/game.bin",
	})
	if err != nil {
		t.Fatalf("AddMagnet: %v", err)
	}
	partPath := filepath.Join(downloadDir, "game.bin.part")
	deadline := time.Now().Add(10 * time.Second)
	for {
		if st, err := os.Stat(partPath); err == nil && st.Size() >= int64(half) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(".part não atingiu metade do payload")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := provider.Pause(ctx, id); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	item := waitForStatus(t, provider, id, StatusPaused)
	if item.DownloadedBytes != int64(half) {
		t.Errorf("downloaded no pause = %d, want %d", item.DownloadedBytes, half)
	}
	// O goroutine cancelado persiste "paused" logo após sair do streaming;
	// aguarda a gravação definitiva no SQLite.
	deadline = time.Now().Add(5 * time.Second)
	for {
		rec, err := repo.GetByInfohash(ctx, id)
		if err == nil && rec.Status == StatusPaused && rec.DownloadedBytes == int64(half) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("registro após pause não convergiu: %+v err=%v", rec, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st, err := os.Stat(partPath); err != nil || st.Size() != int64(half) {
		t.Fatalf(".part após pause: size err=%v, want %d (err=%v)", st, half, err)
	}

	if err := provider.Resume(ctx, id); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	waitForStatus(t, provider, id, StatusCompleted)
	if got := rangeSeen.Load(); got != fmt.Sprintf("bytes=%d-", half) {
		t.Errorf("Range enviado no resume = %v, want bytes=%d-", got, half)
	}
	final, err := os.ReadFile(filepath.Join(downloadDir, "game.bin"))
	if err != nil {
		t.Fatalf("ler final: %v", err)
	}
	if !bytes.Equal(final, payload) {
		t.Error("arquivo final após resume difere do payload")
	}
}

func TestHTTPResumeFallbackWhenServerIgnoresRange200(t *testing.T) {
	payload := patternBytes(200_000)
	half := len(payload) / 2
	var sawRange atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead && r.Header.Get("Range") != "" {
			sawRange.Store(true)
		}
		servePayload(w, r, payload) // sempre 200, ignora Range
	}))
	defer srv.Close()

	provider, repo, downloadDir := newHTTPTestProvider(t, &captureEmitter{})
	ctx := context.Background()
	url := srv.URL + "/game.bin"
	id := HTTPDownloadID(url)
	if err := os.MkdirAll(downloadDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(downloadDir, "game.bin.part"), payload[:half], 0o644); err != nil {
		t.Fatal(err)
	}
	rec := &repository.Download{
		Infohash: id, Title: "Game Fallback", MagnetURI: url, SaveDir: downloadDir,
		Status: StatusPaused, Protocol: ProtocolHTTP, Filename: "game.bin",
		DownloadedBytes: int64(half), TotalBytes: int64(len(payload)),
	}
	if err := repo.Create(ctx, rec); err != nil {
		t.Fatalf("Create registro: %v", err)
	}

	if err := provider.Resume(ctx, id); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	item := waitForStatus(t, provider, id, StatusCompleted)
	if !sawRange.Load() {
		t.Error("resume deveria ter enviado Range")
	}
	if item.DownloadedBytes != int64(len(payload)) {
		t.Errorf("downloaded = %d, want %d (reinício do zero no 200)", item.DownloadedBytes, len(payload))
	}
	final, err := os.ReadFile(filepath.Join(downloadDir, "game.bin"))
	if err != nil {
		t.Fatalf("ler final: %v", err)
	}
	if !bytes.Equal(final, payload) {
		t.Error("fallback 200 corrompeu o arquivo (prefixo + payload)")
	}
}

func TestHTTPRejectsHTMLResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("<title>Just a moment...</title> Enable JavaScript and cookies"))
	}))
	defer srv.Close()

	provider, _, downloadDir := newHTTPTestProvider(t, &captureEmitter{})
	ctx := context.Background()
	id, err := provider.AddMagnet(ctx, AddDownloadRequest{Title: "Game HTML", URI: srv.URL + "/game.zip"})
	if err != nil {
		t.Fatalf("AddMagnet: %v", err)
	}
	item := waitForStatus(t, provider, id, StatusError)
	if !strings.Contains(item.ErrorMessage, "verificação manual") {
		t.Errorf("erro = %q, want mensagem de verificação manual", item.ErrorMessage)
	}
	entries, err := os.ReadDir(downloadDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("nenhum arquivo deveria ser gravado em resposta HTML, achei %v", entries)
	}
}

func TestPixeldrainResolver(t *testing.T) {
	r := PixeldrainResolver{}
	if !r.Match("https://pixeldrain.com/u/AbC123") {
		t.Fatal("Match deveria aceitar pixeldrain /u/")
	}
	if r.Match("https://example.invalid/u/AbC123") {
		t.Error("Match não deveria aceitar outro host")
	}
	res, err := r.Resolve(context.Background(), http.DefaultClient, "https://pixeldrain.com/u/AbC123?foo=1")
	if err != nil {
		t.Fatal(err)
	}
	want := "https://pixeldrain.com/api/file/AbC123?download"
	if res.URL != want || res.Label != "Pixeldrain" {
		t.Errorf("res = %+v, want %s", res, want)
	}
}

func TestGofileResolverAndDownload(t *testing.T) {
	payload := patternBytes(10_000)
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/accounts", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"token":"tok123"},"status":"ok"}`))
	})
	mux.HandleFunc("/js/wt.obf.js", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`function generateWT(t){return "wt-"+t;}`))
	})
	mux.HandleFunc("/contents/abc123", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok123" || r.Header.Get("X-Website-Token") != "wt-tok123" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"status":"error-token","data":{}}`))
			return
		}
		if r.URL.Query().Get("pageSize") != "100" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprintf(w, `{"status":"ok","data":{"canAccess":true,"children":{"f1":{"name":"game.zip","type":"file","link":%q}}}}`, srv.URL+"/files/game.zip")
	})
	mux.HandleFunc("/files/game.zip", func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Cookie"), "accountToken=tok123") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		servePayload(w, r, payload)
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	resolver := &GofileResolver{APIBase: srv.URL, ScriptURL: srv.URL + "/js/wt.obf.js"}
	if !resolver.Match("https://gofile.io/d/abc123") {
		t.Fatal("Match deveria aceitar gofile /d/")
	}
	res, err := resolver.Resolve(context.Background(), http.DefaultClient, "https://gofile.io/d/abc123")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if res.URL != srv.URL+"/files/game.zip" || res.Headers["Cookie"] != "accountToken=tok123" || res.Filename != "game.zip" {
		t.Errorf("res = %+v", res)
	}

	// Integração: página gofile.io → API mockada → download com cookie.
	provider, _, downloadDir := newHTTPTestProvider(t, &captureEmitter{})
	provider.resolvers = []HTTPResolver{resolver, DirectResolver{}}
	id, err := provider.AddMagnet(context.Background(), AddDownloadRequest{
		Title: "Game Gofile",
		URI:   "https://gofile.io/d/abc123",
	})
	if err != nil {
		t.Fatalf("AddMagnet: %v", err)
	}
	waitForStatus(t, provider, id, StatusCompleted)
	got, err := os.ReadFile(filepath.Join(downloadDir, "game.zip"))
	if err != nil {
		t.Fatalf("ler final: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Error("conteúdo via Gofile difere do payload")
	}
}

func TestBuzzheavierResolverRedirect(t *testing.T) {
	payload := patternBytes(5_000)
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/file123", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><a href="/download/xyz">Download</a></html>`))
	})
	mux.HandleFunc("/download/xyz", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("HX-Request") != "true" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Location", srv.URL+"/direct.bin")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/direct.bin", func(w http.ResponseWriter, r *http.Request) {
		servePayload(w, r, payload)
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	resolver := BuzzheavierResolver{Base: srv.URL}
	if !resolver.Match("https://buzzheavier.com/file123") || !resolver.Match("https://bzzhr.co/file123") {
		t.Fatal("Match deveria aceitar buzzheavier.com e bzzhr.co")
	}
	res, err := resolver.Resolve(context.Background(), http.DefaultClient, srv.URL+"/file123")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if res.URL != srv.URL+"/direct.bin" || res.Label != "Buzzheavier" {
		t.Errorf("res = %+v, want direct.bin/Buzzheavier", res)
	}
}

func TestRoutedProviderRoutesAndMerges(t *testing.T) {
	dir := t.TempDir()
	cfgMgr, err := config.NewManager(filepath.Join(dir, "cfg"))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfgMgr.Load(); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(filepath.Join(dir, "mesh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewDownloads(db)
	emitter := &captureEmitter{}
	torrentP := NewTorrentProvider(repo, cfgMgr, emitter)
	torrentP.disableClient = true
	httpP := NewHTTPProvider(repo, emitter, func() string { return dir })
	routed := NewRoutedProvider(torrentP, httpP, emitter)
	ctx := context.Background()
	if err := routed.Start(ctx); err != nil {
		t.Fatalf("Start roteado: %v", err)
	}
	defer func() { _ = routed.Close() }()

	payload := patternBytes(4096)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		servePayload(w, r, payload)
	}))
	defer srv.Close()

	httpID, err := routed.AddMagnet(ctx, AddDownloadRequest{Title: "Via HTTP", URI: srv.URL + "/jogo.zip", SaveDir: dir})
	if err != nil {
		t.Fatalf("AddMagnet HTTP roteado: %v", err)
	}
	hash, err := routed.AddMagnet(ctx, AddDownloadRequest{Title: "Via Torrent", MagnetURI: testMagnet, SaveDir: dir})
	if err != nil {
		t.Fatalf("AddMagnet magnet roteado: %v", err)
	}
	if hash != testInfohash {
		t.Errorf("torrent id = %q, want %q", hash, testInfohash)
	}
	deadline := time.Now().Add(10 * time.Second)
	found := map[string]bool{}
	for time.Now().Before(deadline) {
		list, err := routed.List(ctx)
		if err != nil {
			t.Fatalf("List roteado: %v", err)
		}
		found = map[string]bool{}
		for _, item := range list {
			found[item.Infohash] = true
			if item.Infohash == httpID && item.Status == StatusCompleted {
				found["http-completed"] = true
			}
		}
		if found[httpID] && found[testInfohash] && found["http-completed"] {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !found[httpID] || !found[testInfohash] || !found["http-completed"] {
		t.Fatalf("lista roteada incompleta: %v", found)
	}
	list, _ := routed.List(ctx)
	protocols := map[string]string{}
	for _, item := range list {
		protocols[item.Infohash] = item.Protocol
	}
	if protocols[httpID] != ProtocolHTTP || protocols[testInfohash] != ProtocolTorrent {
		t.Errorf("protocolos = %v (http=%s torrent=%s)", protocols, httpID, testInfohash)
	}
	if _, err := os.Stat(filepath.Join(dir, "jogo.zip")); err != nil {
		t.Errorf("arquivo HTTP roteado não encontrado: %v", err)
	}
}

func TestHTTPProviderRejectsMagnetURI(t *testing.T) {
	provider, _, _ := newHTTPTestProvider(t, &captureEmitter{})
	if _, err := provider.AddMagnet(context.Background(), AddDownloadRequest{MagnetURI: testMagnet}); !errors.Is(err, ErrInvalidHTTP) {
		t.Errorf("AddMagnet magnet no HTTPProvider: err=%v, want ErrInvalidHTTP", err)
	}
}

func TestHTTPPauseAllForGamePreservesManualPause(t *testing.T) {
	var allowComplete atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		if r.Method == http.MethodHead {
			if allowComplete.Load() {
				w.Header().Set("Content-Length", "4")
			} else {
				w.Header().Set("Content-Length", "1024")
			}
			return
		}
		if allowComplete.Load() {
			w.Header().Set("Content-Length", "4")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("done"))
			return
		}
		w.Header().Set("Content-Length", "1024")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("part"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done()
	}))
	defer srv.Close()

	provider, repo, _ := newHTTPTestProvider(t, &captureEmitter{})
	ctx := context.Background()

	idManual, err := provider.AddMagnet(ctx, AddDownloadRequest{Title: "Manual", URI: srv.URL + "/manual.bin"})
	if err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, provider, idManual, StatusDownloading)
	if err := provider.Pause(ctx, idManual); err != nil {
		t.Fatal(err)
	}

	idAuto, err := provider.AddMagnet(ctx, AddDownloadRequest{Title: "Auto", URI: srv.URL + "/auto.bin"})
	if err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, provider, idAuto, StatusDownloading)

	if err := provider.PauseAllForGame(ctx); err != nil {
		t.Fatal(err)
	}
	recManual, _ := repo.GetByInfohash(ctx, idManual)
	recAuto, _ := repo.GetByInfohash(ctx, idAuto)
	if recManual.Status != StatusPaused || recManual.PauseReason != repository.PauseReasonUser {
		t.Fatalf("manual = (%q, %q), want (paused, user)", recManual.Status, recManual.PauseReason)
	}
	if recAuto.Status != StatusPaused || recAuto.PauseReason != repository.PauseReasonGame {
		t.Fatalf("auto = (%q, %q), want (paused, game)", recAuto.Status, recAuto.PauseReason)
	}

	allowComplete.Store(true)
	if err := provider.ResumeAutoPaused(ctx); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, provider, idAuto, StatusCompleted)
	recManualAfter, _ := repo.GetByInfohash(ctx, idManual)
	if recManualAfter.Status != StatusPaused || recManualAfter.PauseReason != repository.PauseReasonUser {
		t.Fatalf("manual retomado indevidamente: (%q, %q)", recManualAfter.Status, recManualAfter.PauseReason)
	}
}
