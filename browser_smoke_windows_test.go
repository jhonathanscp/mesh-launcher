//go:build windows

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/sources"
)

// Smoke manual do fetcher WebView2 real: criar a janela oculta, navegar,
// sondar o DOM e capturar o JSON. Desligado por padrão (exige sessão
// gráfica interativa); rode com MESH_WV2_SMOKE=1 go test -run Smoke .
// Com MESH_WV2_SMOKE_URL definida, exercita a URL real (ex.: a fonte
// HydraLink atrás do Cloudflare), podendo abrir a janela interativa.
func TestWebViewBrowserFetcherSmoke(t *testing.T) {
	if os.Getenv("MESH_WV2_SMOKE") == "" {
		t.Skip("defina MESH_WV2_SMOKE=1 para exercitar o WebView2 real")
	}

	url := os.Getenv("MESH_WV2_SMOKE_URL")
	if url == "" {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"name":"Smoke","downloads":[{"title":"Game 001 [FitGirl Repack]","uris":["magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"],"uploadDate":"","fileSize":"1 GB"}]}`))
		}))
		t.Cleanup(srv.Close)
		url = srv.URL
	}

	folder, err := os.MkdirTemp("", "wv2smoke-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(folder) // tolera arquivos ainda em liberação pelo processo do browser

	bf := newBrowserFetcher(folder, func(phase, rawURL string) {
		t.Logf("webview2 status=%s url=%s", phase, rawURL)
	})
	defer func() {
		bf.(interface{ Close() }).Close()
		time.Sleep(300 * time.Millisecond)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	data, err := bf.FetchInBrowser(ctx, url)
	if err != nil {
		t.Fatalf("FetchInBrowser(%s): %v", url, err)
	}
	parsed, err := sources.ParseHydraBytes(data)
	if err != nil {
		t.Fatalf("payload capturado inválido: %v (início: %.120q)", err, data)
	}
	if len(parsed.Downloads) == 0 {
		t.Fatalf("payload sem downloads: %.200q", data)
	}
	t.Logf("capturados %d downloads", len(parsed.Downloads))
}
