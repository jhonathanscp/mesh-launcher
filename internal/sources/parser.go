package sources

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
)

// Esquema JSON padrão Hydra:
//
//	{
//	  "name": "Nome da Fonte",
//	  "downloads": [
//	    {
//	      "title": "Nome do Release",
//	      "uris": ["magnet:?xt=urn:btih:..."],
//	      "uploadDate": "2026-12-01T00:00:00.000Z",
//	      "fileSize": "45.2 GB"
//	    }
//	  ]
//	}

// HydraFile é o arquivo JSON bruto de uma fonte.
type HydraFile struct {
	Name      string          `json:"name"`
	Downloads []HydraDownload `json:"downloads"`
}

// HydraDownload é uma entrada bruta do JSON da fonte.
type HydraDownload struct {
	Title      string   `json:"title"`
	URIs       []string `json:"uris"`
	UploadDate string   `json:"uploadDate"`
	FileSize   string   `json:"fileSize"`
}

// Protocolos de download das fontes Hydra.
const (
	ProtocolTorrent = "torrent" // magnet: ou arquivo .torrent
	ProtocolHTTP    = "http"    // http:// ou https:// (página de hoster ou link direto)
)

// ClassifiedURI é uma URI válida de uma fonte já classificada por
// protocolo e rótulo amigável do hoster (ex.: "HTTP • Gofile").
type ClassifiedURI struct {
	URI      string `json:"uri"`
	Protocol string `json:"protocol"` // torrent | http
	Label    string `json:"label"`    // Torrent | HTTP • Gofile | HTTP Direto …
}

// DownloadEntry é uma entrada já filtrada (magnets e URLs HTTP/HTTPS
// válidas, ex.: SteamRIP), exatamente como será persistida em
// source_items.URIsJSON. MagnetURIs é mantido por compatibilidade.
type DownloadEntry struct {
	Title      string
	URIs       []ClassifiedURI
	MagnetURIs []string
	UploadDate string
	FileSize   string
}

// AllURIs devolve todas as URIs válidas da entrada, na ordem da fonte.
func (e DownloadEntry) AllURIs() []string {
	out := make([]string, 0, len(e.URIs))
	for _, u := range e.URIs {
		out = append(out, u.URI)
	}
	if len(out) == 0 {
		out = append(out, e.MagnetURIs...)
	}
	return out
}

// ParsedSource é o resultado de Parse: nome da fonte + entradas válidas.
type ParsedSource struct {
	Name      string
	Downloads []DownloadEntry
}

// ParseHydra decodifica o JSON de uma fonte a partir de um reader.
// Se o reader for io.Closer, ele é fechado ao final.
func ParseHydra(r io.Reader) (*ParsedSource, error) {
	if closer, ok := r.(io.Closer); ok {
		defer closer.Close()
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("sources: ler JSON da fonte: %w", err)
	}
	return parseHydraBytes(data)
}

// ParseHydraBytes decodifica o JSON de uma fonte a partir de bytes.
func ParseHydraBytes(data []byte) (*ParsedSource, error) {
	return parseHydraBytes(data)
}

func parseHydraBytes(data []byte) (*ParsedSource, error) {
	var file HydraFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("sources: JSON Hydra inválido: %w", err)
	}

	out := &ParsedSource{Name: strings.TrimSpace(file.Name)}
	for _, d := range file.Downloads {
		title := strings.TrimSpace(d.Title)
		if title == "" {
			continue
		}
		classified := ValidURIs(d.URIs)
		if len(classified) == 0 {
			continue // sem URI válida (magnet ou HTTP): entrada ignorada, nunca persistida
		}
		magnets := make([]string, 0, len(classified))
		for _, c := range classified {
			if strings.HasPrefix(strings.ToLower(c.URI), "magnet:?") {
				magnets = append(magnets, c.URI)
			}
		}
		out.Downloads = append(out.Downloads, DownloadEntry{
			Title:      title,
			URIs:       classified,
			MagnetURIs: magnets,
			UploadDate: d.UploadDate,
			FileSize:   d.FileSize,
		})
	}
	return out, nil
}

// HostLabel devolve o rótulo amigável do hoster de uma URL HTTP(S)
// (ex.: "Gofile") ou "HTTP Direto" para hosts desconhecidos.
func HostLabel(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "HTTP Direto"
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case host == "gofile.io" || strings.HasSuffix(host, ".gofile.io"):
		return "Gofile"
	case host == "buzzheavier.com" || strings.HasSuffix(host, ".buzzheavier.com") ||
		host == "bzzhr.co" || strings.HasSuffix(host, ".bzzhr.co"):
		return "Buzzheavier"
	case host == "pixeldrain.com" || strings.HasSuffix(host, ".pixeldrain.com"):
		return "Pixeldrain"
	case strings.Contains(host, "datanodes"):
		return "DataNodes"
	case strings.Contains(host, "vikingfile"):
		return "VikingFile"
	case host == "mediafire.com" || strings.HasSuffix(host, ".mediafire.com"):
		return "MediaFire"
	case strings.Contains(host, "fuckingfast"):
		return "FuckingFast"
	case strings.Contains(host, "rootz"):
		return "Rootz"
	default:
		return "HTTP Direto"
	}
}

// ClassifyURI valida e classifica uma URI de fonte. O segundo retorno é
// false para esquemas não suportados (ftp:, magnet sem "?", URLs sem host…).
func ClassifyURI(raw string) (ClassifiedURI, bool) {
	raw = strings.TrimSpace(raw)
	lower := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(lower, "magnet:?"):
		return ClassifiedURI{URI: raw, Protocol: ProtocolTorrent, Label: "Torrent"}, true
	case strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://"):
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return ClassifiedURI{}, false
		}
		if strings.HasSuffix(strings.ToLower(u.Path), ".torrent") {
			return ClassifiedURI{URI: raw, Protocol: ProtocolTorrent, Label: "Torrent"}, true
		}
		hoster := HostLabel(raw)
		label := "HTTP • " + hoster
		if hoster == "HTTP Direto" {
			label = "HTTP Direto"
		}
		return ClassifiedURI{URI: raw, Protocol: ProtocolHTTP, Label: label}, true
	default:
		return ClassifiedURI{}, false
	}
}

// ValidURIs filtra URIs válidas (magnet:? e http/https), classificando
// cada uma e removendo duplicatas preservando a ordem.
func ValidURIs(uris []string) []ClassifiedURI {
	seen := map[string]bool{}
	out := []ClassifiedURI{}
	for _, u := range uris {
		c, ok := ClassifyURI(u)
		if !ok {
			continue
		}
		// Magnet: duplicata case-insensitive (hash não diferencia caixa).
		// HTTP: URL distingue caixa no path — usa a forma exata aparada.
		key := c.URI
		if c.Protocol == ProtocolTorrent && strings.HasPrefix(strings.ToLower(c.URI), "magnet:") {
			key = strings.ToLower(c.URI)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
	}
	return out
}

// ValidMagnets filtra URIs que começam com "magnet:?" (case-insensitive),
// removendo duplicatas preservando a ordem.
func ValidMagnets(uris []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, u := range uris {
		u = strings.TrimSpace(u)
		if !strings.HasPrefix(strings.ToLower(u), "magnet:?") {
			continue
		}
		key := strings.ToLower(u)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, u)
	}
	return out
}
