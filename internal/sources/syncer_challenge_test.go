package sources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// Managed Challenge nas duas tentativas: o erro final deve preservar
// Cf-Mitigated/CF-Ray/Content-Type e explicar o desafio em PT-BR.
func TestFetchSourceBytesCloudflareChallengeMessage(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Cf-Mitigated", "challenge")
		w.Header().Set("CF-RAY", "test-ray-123-CFC")
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<title>Just a moment...</title><script>window._cf_chl_opt={cType:'managed'}</script>`))
	}))
	defer srv.Close()

	sourcesRepo, catalogRepo := openFallbackDB(t)
	syncer := NewSyncer(sourcesRepo, catalogRepo, stubResolver{})
	syncer.httpClient = srv.Client()
	syncer.utlsClient = srv.Client()

	_, err := syncer.fetchSourceBytes(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("esperava erro de desafio Cloudflare")
	}
	msg := err.Error()
	for _, want := range []string{
		"403",
		"Managed Challenge",
		"Cf-Mitigated: challenge",
		"CF-Ray: test-ray-123-CFC",
		"Content-Type: text/html; charset=UTF-8",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("mensagem não contém %q:\n%s", want, msg)
		}
	}
	if hits.Load() != 2 {
		t.Errorf("servidor recebeu %d requisições, want 2 (inicial + fallback)", hits.Load())
	}
}
