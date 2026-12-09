package sources

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	utls "github.com/refraction-networking/utls"

	"github.com/jhonathanscp/mesh-launcher/internal/database"
	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
	"github.com/jhonathanscp/mesh-launcher/internal/serverclient"
)

// O wrapper precisa satisfazer a interface que net/http e x/net/http2 usam
// para detectar o ALPN negociado (crypto/tls.ConnectionState por valor).
func TestChromeConnExposesStdlibConnectionState(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()
	defer client.Close()

	conn := &chromeConn{UConn: utls.UClient(client, &utls.Config{}, utls.HelloChrome_Auto)}
	var _ interface{ ConnectionState() tls.ConnectionState } = conn

	state := conn.ConnectionState()
	if state.HandshakeComplete {
		t.Error("sem handshake o estado não deveria estar completo")
	}
}

type stubResolver struct{}

func (stubResolver) ResolveTitles(ctx context.Context, titles []string) (*serverclient.ResolveResponse, error) {
	return &serverclient.ResolveResponse{
		Resolved:   map[string]serverclient.ResolvedGame{},
		Unresolved: titles,
	}, nil
}

func openFallbackDB(t *testing.T) (*repository.SourcesRepository, *repository.CatalogRepository) {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "mesh.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	return repository.NewSources(db), repository.NewCatalog(db)
}

const fallbackPayload = `{"name":"F","downloads":[{"title":"Game 001 [FitGirl Repack]","uris":["magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"],"uploadDate":"","fileSize":"1 GB"}]}`

// 403 na primeira tentativa (HTTPS) deve acionar o fallback uma segunda vez.
func TestFetchSourceBytesFallbackOn403(t *testing.T) {
	var hits atomic.Int32
	var mu sync.Mutex
	var secondUA string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("blocked by cloudflare"))
			return
		}
		mu.Lock()
		secondUA = r.Header.Get("User-Agent")
		mu.Unlock()
		_, _ = w.Write([]byte(fallbackPayload))
	}))
	defer srv.Close()

	sourcesRepo, catalogRepo := openFallbackDB(t)
	syncer := NewSyncer(sourcesRepo, catalogRepo, stubResolver{})
	// Clientes injetados confiam no certificado de teste; em produção o
	// fallback é o cliente utls real (HelloChrome_Auto).
	syncer.httpClient = srv.Client()
	syncer.utlsClient = srv.Client()

	ctx := context.Background()
	src := &repository.Source{Name: "F", URL: srv.URL, Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}
	result, err := syncer.SyncSource(ctx, src)
	if err != nil {
		t.Fatalf("SyncSource com fallback: %v", err)
	}
	if result.ItemsCount != 1 {
		t.Errorf("result = %+v, want 1 item", result)
	}
	if hits.Load() != 2 {
		t.Errorf("servidor recebeu %d requisições, want 2 (403 + fallback)", hits.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(secondUA, "Chrome/131") {
		t.Errorf("fallback deveria enviar UA de navegador, veio %q", secondUA)
	}
}

// 403 em HTTP puro NÃO deve acionar o fallback (ele é só para https://).
func TestFetchSourceBytesNoFallbackOnPlainHTTP403(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	sourcesRepo, catalogRepo := openFallbackDB(t)
	syncer := NewSyncer(sourcesRepo, catalogRepo, stubResolver{})
	syncer.httpClient = srv.Client()
	syncer.utlsClient = srv.Client()

	_, err := syncer.fetchSourceBytes(context.Background(), srv.URL)
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("err = %v, want HTTP 403", err)
	}
	if hits.Load() != 1 {
		t.Errorf("HTTP puro não deveria repetir: %d requisições", hits.Load())
	}
}
