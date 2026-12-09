package sources_test

import (
	"strings"
	"testing"

	"github.com/jhonathanscp/mesh-launcher/internal/sources"
)

const sampleHydra = `{
  "name": "Hydra Local",
  "downloads": [
    {
      "title": "Cyberpunk 2077 [FitGirl Repack]",
      "uris": [
        "magnet:?xt=urn:btih:0123456789ABCDEF0123456789ABCDEF01234567&dn=Cyberpunk",
        "https://example.invalid/torrent-nao-magnet",
        "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Cyberpunk"
      ],
      "uploadDate": "2026-12-01T00:00:00.000Z",
      "fileSize": "70.5 GB"
    },
    {
      "title": "Sem magnet válido",
      "uris": ["https://example.invalid/x.torrent", "magnet:xt=sem-interrogacao"],
      "uploadDate": "2026-12-01T00:00:00.000Z",
      "fileSize": "1 GB"
    },
    {
      "title": "Hades II",
      "uris": ["MAGNET:?xt=urn:btih:FEDCBA9876543210FEDCBA9876543210FEDCBA98"],
      "uploadDate": "2026-11-20T00:00:00.000Z",
      "fileSize": "12 GB"
    }
  ]
}`

func TestParseHydraValidAndFiltersMagnets(t *testing.T) {
	parsed, err := sources.ParseHydraBytes([]byte(sampleHydra))
	if err != nil {
		t.Fatalf("ParseHydraBytes: %v", err)
	}
	if parsed.Name != "Hydra Local" {
		t.Errorf("Name = %q", parsed.Name)
	}
	if len(parsed.Downloads) != 2 {
		t.Fatalf("Downloads válidos = %d, want 2 (sem magnet deve ser ignorado): %+v", len(parsed.Downloads), parsed.Downloads)
	}

	first := parsed.Downloads[0]
	if first.Title != "Cyberpunk 2077 [FitGirl Repack]" || first.FileSize != "70.5 GB" {
		t.Errorf("primeiro item inesperado: %+v", first)
	}
	// Apenas magnets, sem a URL http e sem o duplicado (case-insensitive).
	if len(first.MagnetURIs) != 1 || !strings.HasPrefix(first.MagnetURIs[0], "magnet:?") {
		t.Errorf("magnets filtrados: %v", first.MagnetURIs)
	}

	second := parsed.Downloads[1]
	if len(second.MagnetURIs) != 1 || !strings.HasPrefix(second.MagnetURIs[0], "MAGNET:?") {
		t.Errorf("magnet maiúsculo deveria ser aceito: %v", second.MagnetURIs)
	}
}

func TestParseHydraReaderAndInvalidJSON(t *testing.T) {
	if _, err := sources.ParseHydra(strings.NewReader("{isto não é json")); err == nil {
		t.Error("JSON inválido deveria retornar erro")
	}
	if _, err := sources.ParseHydraBytes([]byte(`{"name": 123, "downloads": "x"}`)); err == nil {
		t.Error("tipos incompatíveis deveriam retornar erro")
	}
	parsed, err := sources.ParseHydra(strings.NewReader(`{"name":"Vazia","downloads":[]}`))
	if err != nil || parsed.Name != "Vazia" || len(parsed.Downloads) != 0 {
		t.Errorf("fonte vazia válida: %+v err=%v", parsed, err)
	}
}

func TestValidMagnets(t *testing.T) {
	got := sources.ValidMagnets([]string{
		"  magnet:?xt=urn:btih:abc  ",
		"",
		"magnet:?xt=urn:btih:abc",
		"http://example.invalid/x",
	})
	if len(got) != 1 || got[0] != "magnet:?xt=urn:btih:abc" {
		t.Errorf("ValidMagnets = %v", got)
	}
}
