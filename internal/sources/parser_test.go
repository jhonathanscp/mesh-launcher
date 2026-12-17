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
	// Todas as entradas com magnet OU HTTP válido são preservadas:
	// a segunda entrada (só .torrent via HTTPS) também entra agora.
	if len(parsed.Downloads) != 3 {
		t.Fatalf("Downloads válidos = %d, want 3: %+v", len(parsed.Downloads), parsed.Downloads)
	}

	first := parsed.Downloads[0]
	if first.Title != "Cyberpunk 2077 [FitGirl Repack]" || first.FileSize != "70.5 GB" {
		t.Errorf("primeiro item inesperado: %+v", first)
	}
	// Magnet único (duplicado removido) + HTTP preservado e classificado.
	if len(first.MagnetURIs) != 1 || !strings.HasPrefix(first.MagnetURIs[0], "magnet:?") {
		t.Errorf("magnets filtrados: %v", first.MagnetURIs)
	}
	if len(first.URIs) != 2 || len(first.AllURIs()) != 2 {
		t.Errorf("URIs preservadas = %+v, want magnet + http", first.URIs)
	} else {
		if first.URIs[0].Protocol != sources.ProtocolTorrent || first.URIs[0].Label != "Torrent" {
			t.Errorf("URI[0] = %+v, want torrent/Torrent", first.URIs[0])
		}
		if first.URIs[1].Protocol != sources.ProtocolHTTP || first.URIs[1].Label != "HTTP Direto" {
			t.Errorf("URI[1] = %+v, want http/HTTP Direto", first.URIs[1])
		}
	}

	second := parsed.Downloads[1]
	if len(second.URIs) != 1 || second.URIs[0].Protocol != sources.ProtocolTorrent {
		t.Errorf("entrada só-.torrent deveria ser preservada como torrent: %+v", second.URIs)
	}

	third := parsed.Downloads[2]
	if len(third.MagnetURIs) != 1 || !strings.HasPrefix(third.MagnetURIs[0], "MAGNET:?") {
		t.Errorf("magnet maiúsculo deveria ser aceito: %v", third.MagnetURIs)
	}
}

// Estilo SteamRIP: release só com mirrors HTTP de hosters (sem magnet).
func TestParseHydraPreservesHTTPURIs(t *testing.T) {
	const steamripLike = `{
	  "name": "SteamRIP",
	  "downloads": [
	    {
	      "title": "Some Game [SteamRIP]",
	      "uris": [
	        "magnet:xt=sem-interrogacao-invalido",
	        "https://gofile.io/d/abc123",
	        "https://buzzheavier.com/xyz789",
	        "https://pixeldrain.com/u/qwerty",
	        "https://datanodes.to/file/1",
	        "https://vikingfile.com/f/2",
	        "https://www.mediafire.com/file/3/game.zip/file",
	        "ftp://example.invalid/ignorado",
	        "https://gofile.io/d/abc123"
	      ],
	      "uploadDate": "2026-12-01T00:00:00.000Z",
	      "fileSize": "12.3 GB"
	    }
	  ]
	}`
	parsed, err := sources.ParseHydraBytes([]byte(steamripLike))
	if err != nil {
		t.Fatalf("ParseHydraBytes: %v", err)
	}
	if len(parsed.Downloads) != 1 {
		t.Fatalf("Downloads = %d, want 1 (release só-HTTP preservado): %+v", len(parsed.Downloads), parsed.Downloads)
	}
	entry := parsed.Downloads[0]
	// magnet inválido + ftp fora; duplicado do Gofile removido → 6 URIs.
	if got := len(entry.URIs); got != 6 {
		t.Fatalf("URIs = %d, want 6: %+v", got, entry.URIs)
	}
	wantLabels := []string{
		"HTTP • Gofile",
		"HTTP • Buzzheavier",
		"HTTP • Pixeldrain",
		"HTTP • DataNodes",
		"HTTP • VikingFile",
		"HTTP • MediaFire",
	}
	for i, want := range wantLabels {
		if entry.URIs[i].Label != want || entry.URIs[i].Protocol != sources.ProtocolHTTP {
			t.Errorf("URIs[%d] = %+v, want label %q", i, entry.URIs[i], want)
		}
	}
	if len(entry.MagnetURIs) != 0 {
		t.Errorf("MagnetURIs = %v, want vazio", entry.MagnetURIs)
	}
	if len(entry.AllURIs()) != 6 {
		t.Errorf("AllURIs = %v", entry.AllURIs())
	}
}

func TestClassifyURI(t *testing.T) {
	cases := []struct {
		uri      string
		ok       bool
		protocol string
		label    string
	}{
		{"magnet:?xt=urn:btih:abc", true, "torrent", "Torrent"},
		{"https://example.invalid/game.torrent", true, "torrent", "Torrent"},
		{"https://gofile.io/d/abc", true, "http", "HTTP • Gofile"},
		{"https://fuckingfast.co/abc", true, "http", "HTTP • FuckingFast"},
		{"https://rootz.so/d/xyz", true, "http", "HTTP • Rootz"},
		{"http://example.invalid/game.zip", true, "http", "HTTP Direto"},
		{"ftp://example.invalid/x", false, "", ""},
		{"magnet:xt=sem-interrogacao", false, "", ""},
		{"", false, "", ""},
	}
	for _, tc := range cases {
		got, ok := sources.ClassifyURI(tc.uri)
		if ok != tc.ok {
			t.Errorf("ClassifyURI(%q) ok=%v want %v", tc.uri, ok, tc.ok)
			continue
		}
		if ok && (got.Protocol != tc.protocol || got.Label != tc.label) {
			t.Errorf("ClassifyURI(%q) = %+v, want %s/%s", tc.uri, got, tc.protocol, tc.label)
		}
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
