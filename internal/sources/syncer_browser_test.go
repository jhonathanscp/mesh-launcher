package sources

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
)

var errFakeBrowser = errors.New("janela fechada pelo usuário (simulado)")

// fakeBrowserFetcher registra chamadas e devolve payload/erro fixos.
type fakeBrowserFetcher struct {
	mu      sync.Mutex
	calls   []string
	payload []byte
	err     error
}

func (f *fakeBrowserFetcher) FetchInBrowser(_ context.Context, rawURL string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, rawURL)
	if f.err != nil {
		return nil, f.err
	}
	return f.payload, nil
}

func (f *fakeBrowserFetcher) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// managedChallengeServer responde sempre 403 com a assinatura completa do
// Managed Challenge do Cloudflare (Cf-Mitigated + CF-Ray + HTML).
func managedChallengeServer(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Cf-Mitigated", "challenge")
		w.Header().Set("CF-RAY", "ray-teste-123")
		w.Header().Set("Server", "cloudflare")
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<html><head><title>Just a moment...</title></head><body><script>window._cf_chl_opt={cType:"managed"};</script></body></html>`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// plain403Server responde 403 simples, sem marcadores de desafio.
func plain403Server(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("blocked"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newBrowserTestSyncer(t *testing.T, srv *httptest.Server, browser BrowserFetcher) (*Syncer, *repository.SourcesRepository) {
	t.Helper()
	sourcesRepo, catalogRepo := openFallbackDB(t)
	syncer := NewSyncer(sourcesRepo, catalogRepo, stubResolver{})
	syncer.httpClient = srv.Client()
	syncer.utlsClient = srv.Client()
	syncer.browser = browser
	return syncer, sourcesRepo
}

func TestDetectCloudflareChallengeTable(t *testing.T) {
	cases := []struct {
		name string
		res  fetchResult
		want bool
	}{
		{"header mitigated", fetchResult{status: 403, cfMitigated: "challenge"}, true},
		{"snippet cf chl opt", fetchResult{status: 403, snippet: "window._cf_chl_opt={}"}, true},
		{"snippet just a moment", fetchResult{status: 403, snippet: "<title>Just a moment...</title>"}, true},
		{"cloudflare html challenge assets", fetchResult{status: 403, server: "cloudflare", contentType: "text/html", snippet: "https://challenges.cloudflare.com/x"}, true},
		{"403 simples", fetchResult{status: 403, snippet: "blocked"}, false},
		{"200 json", fetchResult{status: 200, contentType: "application/json", snippet: `{"name":1}`}, false},
	}
	for _, tc := range cases {
		if got := detectCloudflareChallenge(tc.res); got != tc.want {
			t.Errorf("%s: detect = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Managed Challenge na tentativa inicial: pula o uTLS (seria só mais um
// desafio sem JavaScript) e resolve pela tentativa via navegador.
func TestFetchUsesBrowserAfterManagedChallenge(t *testing.T) {
	var hits atomic.Int32
	srv := managedChallengeServer(t, &hits)
	browser := &fakeBrowserFetcher{payload: []byte(fallbackPayload)}
	syncer, _ := newBrowserTestSyncer(t, srv, browser)

	data, err := syncer.fetchSourceBytes(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("fetchSourceBytes: %v", err)
	}
	if string(data) != fallbackPayload {
		t.Errorf("payload = %q, want %q", data, fallbackPayload)
	}
	if hits.Load() != 1 {
		t.Errorf("servidor HTTP recebeu %d requisições, want 1 (utls pulado no desafio gerenciado)", hits.Load())
	}
	if browser.callCount() != 1 {
		t.Errorf("navegador chamado %d vezes, want 1", browser.callCount())
	}
}

// Sem navegador disponível, o erro preserva CF-Ray/Cf-Mitigated/Content-Type
// e traz a orientação em PT-BR (inclusive a saída pelo JSON local).
func TestFetchCloudflareChallengeErrorPreservesRay(t *testing.T) {
	var hits atomic.Int32
	srv := managedChallengeServer(t, &hits)
	syncer, _ := newBrowserTestSyncer(t, srv, nil)

	_, err := syncer.fetchSourceBytes(context.Background(), srv.URL)
	if !errors.Is(err, ErrCloudflareChallenge) {
		t.Fatalf("err = %v, want ErrCloudflareChallenge", err)
	}
	var cerr *CloudflareChallengeError
	if !errors.As(err, &cerr) {
		t.Fatalf("errors.As não encontrou *CloudflareChallengeError em %T", err)
	}
	if cerr.Ray != "ray-teste-123" || cerr.Mitigated != "challenge" || !strings.Contains(cerr.ContentType, "text/html") {
		t.Errorf("diagnóstico preservado = %+v", cerr)
	}
	msg := err.Error()
	if !strings.Contains(msg, "ray-teste-123") || !strings.Contains(msg, "Cloudflare") || !strings.Contains(msg, "Importar JSON Local") {
		t.Errorf("mensagem pouco clara: %q", msg)
	}
}

// Falha do navegador após desafio gerenciado: o CF-Ray da tentativa HTTP e
// a causa do navegador convivem no erro final.
func TestFetchBrowserErrorAfterManagedChallenge(t *testing.T) {
	var hits atomic.Int32
	srv := managedChallengeServer(t, &hits)
	browser := &fakeBrowserFetcher{err: errFakeBrowser}
	syncer, _ := newBrowserTestSyncer(t, srv, browser)

	_, err := syncer.fetchSourceBytes(context.Background(), srv.URL)
	if !errors.Is(err, ErrCloudflareChallenge) {
		t.Fatalf("err = %v, want ErrCloudflareChallenge", err)
	}
	if !errors.Is(err, errFakeBrowser) {
		t.Fatalf("err = %v, want embrulhar a causa do navegador", err)
	}
	if !strings.Contains(err.Error(), "ray-teste-123") {
		t.Errorf("mensagem deveria preservar o CF-Ray: %q", err.Error())
	}
}

// 403 simples nas duas tentativas Go: o navegador ainda é a saída final.
func TestFetchUsesBrowserAfterPlain403(t *testing.T) {
	var hits atomic.Int32
	srv := plain403Server(t, &hits)
	browser := &fakeBrowserFetcher{payload: []byte(fallbackPayload)}
	syncer, _ := newBrowserTestSyncer(t, srv, browser)

	data, err := syncer.fetchSourceBytes(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("fetchSourceBytes: %v", err)
	}
	if string(data) != fallbackPayload {
		t.Errorf("payload inesperado: %q", data)
	}
	if hits.Load() != 2 {
		t.Errorf("servidor recebeu %d requisições, want 2 (inicial + utls)", hits.Load())
	}
	if browser.callCount() != 1 {
		t.Errorf("navegador chamado %d vezes, want 1", browser.callCount())
	}
}

// 403 simples sem navegador: preserva a mensagem histórica.
func TestFetchNoBrowserPlain403KeepsLegacyMessage(t *testing.T) {
	var hits atomic.Int32
	srv := plain403Server(t, &hits)
	syncer, _ := newBrowserTestSyncer(t, srv, nil)

	_, err := syncer.fetchSourceBytes(context.Background(), srv.URL)
	if err == nil || !strings.Contains(err.Error(), "após 403 na tentativa inicial") {
		t.Fatalf("err = %v, want mensagem histórica de 403", err)
	}
	if hits.Load() != 2 {
		t.Errorf("servidor recebeu %d requisições, want 2", hits.Load())
	}
}
