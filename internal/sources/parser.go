package sources

import (
	"encoding/json"
	"fmt"
	"io"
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

// DownloadEntry é uma entrada já filtrada: apenas magnets válidos,
// exatamente como será persistida em source_items.URIsJSON.
type DownloadEntry struct {
	Title      string
	MagnetURIs []string
	UploadDate string
	FileSize   string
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
		magnets := ValidMagnets(d.URIs)
		if len(magnets) == 0 {
			continue // sem magnet válido: entrada ignorada, nunca persistida
		}
		out.Downloads = append(out.Downloads, DownloadEntry{
			Title:      title,
			MagnetURIs: magnets,
			UploadDate: d.UploadDate,
			FileSize:   d.FileSize,
		})
	}
	return out, nil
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
