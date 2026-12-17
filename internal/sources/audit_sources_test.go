package sources_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
	"github.com/jhonathanscp/mesh-launcher/internal/sources"
)

// TestAuditServerSources audita a taxa real de indexação (>= 10 jogos por fonte + Factorio)
// contra os espelhos do servidor quando MESH_AUDIT_EMAIL e MESH_AUDIT_PASSWORD estão definidos.
func TestAuditServerSources(t *testing.T) {
	email := os.Getenv("MESH_AUDIT_EMAIL")
	password := os.Getenv("MESH_AUDIT_PASSWORD")
	if email == "" || password == "" {
		t.Skip("defina MESH_AUDIT_EMAIL e MESH_AUDIT_PASSWORD para executar a auditoria real")
	}

	baseURL := os.Getenv("MESH_AUDIT_URL")
	if baseURL == "" {
		baseURL = "https://mesh.dinolabz.duckdns.org"
	}
	baseURL = strings.TrimRight(baseURL, "/")

	hc := &http.Client{Timeout: 30 * time.Second}
	loginBody, _ := json.Marshal(map[string]string{"login": email, "password": password})
	resp, err := hc.Post(baseURL+"/api/v1/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	rawLogin, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status %d: %s", resp.StatusCode, rawLogin)
	}
	var lr struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(rawLogin, &lr); err != nil || lr.AccessToken == "" {
		t.Fatalf("token inválido: %v", err)
	}

	getAuth := func(path string) ([]byte, int) {
		req, _ := http.NewRequest(http.MethodGet, baseURL+path, nil)
		req.Header.Set("Authorization", "Bearer "+lr.AccessToken)
		r, err := hc.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return b, r.StatusCode
	}

	var rows []repository.CatalogTitleRow
	var afterID int64 = -9223372036854775808
	for {
		b, code := getAuth(fmt.Sprintf("/api/v1/catalog/sync?limit=5000&after_id=%d", afterID))
		if code != http.StatusOK {
			t.Fatalf("catalog/sync status %d: %s", code, b)
		}
		var sr struct {
			Items []struct {
				AppID           int64   `json:"app_id"`
				Name            string  `json:"name"`
				NormalizedName  string  `json:"normalized_name"`
				PopularityScore float64 `json:"popularity_score"`
			} `json:"items"`
			HasMore     bool  `json:"has_more"`
			NextAfterID int64 `json:"next_after_id"`
		}
		if err := json.Unmarshal(b, &sr); err != nil {
			t.Fatalf("decode catalog/sync: %v", err)
		}
		for _, it := range sr.Items {
			rows = append(rows, repository.CatalogTitleRow{
				SteamAppID:      it.AppID,
				Title:           it.Name,
				NormalizedName:  it.NormalizedName,
				PopularityScore: it.PopularityScore,
			})
		}
		if !sr.HasMore || len(sr.Items) == 0 {
			break
		}
		afterID = sr.NextAfterID
	}
	t.Logf("Catálogo carregado: %d jogos", len(rows))
	matcher := sources.NewCatalogMatcher(rows)

	// Índice auxiliar por primeira palavra para diagnosticar se um MISS existe no catálogo.
	byFirstWord := map[string][]string{}
	for _, r := range rows {
		fields := strings.Fields(sources.NormalizeTitle(r.Title))
		if len(fields) > 0 {
			byFirstWord[fields[0]] = append(byFirstWord[fields[0]], r.Title)
		}
	}

	mb, code := getAuth("/api/v1/mirrors")
	if code != http.StatusOK {
		t.Fatalf("mirrors status %d: %s", code, mb)
	}
	var mWrap struct {
		Mirrors []struct {
			Slug       string `json:"slug"`
			Name       string `json:"name"`
			MirrorPath string `json:"mirror_path"`
		} `json:"mirrors"`
	}
	if err := json.Unmarshal(mb, &mWrap); err != nil || len(mWrap.Mirrors) == 0 {
		_ = json.Unmarshal(mb, &mWrap.Mirrors)
	}
	t.Logf("Espelhos encontrados: %d", len(mWrap.Mirrors))

	for _, m := range mWrap.Mirrors {
		jb, sc := getAuth(m.MirrorPath)
		if sc != http.StatusOK {
			t.Logf("=== %s (%s): HTTP %d ===", m.Name, m.Slug, sc)
			continue
		}
		parsed, err := sources.ParseHydraBytes(jb)
		if err != nil {
			t.Logf("=== %s (%s): erro parse %v ===", m.Name, m.Slug, err)
			continue
		}

		total := len(parsed.Downloads)
		matchedAll := 0
		var sampleMisses []string
		for _, d := range parsed.Downloads {
			if matcher.Match(d.Title) > 0 {
				matchedAll++
			} else if len(sampleMisses) < 25 {
				norm := sources.NormalizeTitle(d.Title)
				first := ""
				if f := strings.Fields(norm); len(f) > 0 {
					first = f[0]
				}
				cands := byFirstWord[first]
				if len(cands) > 3 {
					cands = cands[:3]
				}
				sampleMisses = append(sampleMisses, fmt.Sprintf("raw=%q | clean=%q | norm=%q | catCands=%v",
					d.Title, sources.CleanReleaseTitle(d.Title), norm, cands))
			}
		}
		pct := 0.0
		if total > 0 {
			pct = float64(matchedAll) * 100.0 / float64(total)
		}
		t.Logf("=== %s (slug=%s, json.name=%q): %d/%d (%.1f%%) ===",
			m.Name, m.Slug, parsed.Name, matchedAll, total, pct)

		// Amostra de >= 12 jogos distribuídos (populares/início, médios/meio, nicho/fim)
		step := 1
		if total > 12 {
			step = total / 12
		}
		count := 0
		for i := 0; i < total && count < 12; i += step {
			d := parsed.Downloads[i]
			id := matcher.Match(d.Title)
			t.Logf("  [%d] appID=%d | raw=%q | norm=%q", count+1, id, d.Title, sources.NormalizeTitle(d.Title))
			count++
		}
		for _, d := range parsed.Downloads {
			if strings.Contains(strings.ToLower(d.Title), "factorio") {
				id := matcher.Match(d.Title)
				t.Logf("  [FACTORIO] appID=%d | raw=%q | clean=%q | norm=%q",
					id, d.Title, sources.CleanReleaseTitle(d.Title), sources.NormalizeTitle(d.Title))
			}
		}
		for i, miss := range sampleMisses {
			if i >= 12 {
				break
			}
			t.Logf("  MISS#%d: %s", i+1, miss)
		}
	}
}
