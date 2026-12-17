package sources_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
	"github.com/jhonathanscp/mesh-launcher/internal/sources"
)

func catalogRow(appID int64, title string, popularity float64) repository.CatalogTitleRow {
	slug := strings.ReplaceAll(strings.ToLower(title), " ", "-")
	return repository.CatalogTitleRow{
		SteamAppID:      appID,
		Title:           title,
		Slug:            slug,
		NormalizedName:  strings.ToLower(title),
		PopularityScore: popularity,
	}
}

func baseCatalog() []repository.CatalogTitleRow {
	return []repository.CatalogTitleRow{
		catalogRow(1332010, "Stray", 50),
		catalogRow(1831800, "Grief like a stray dog", 1),
		catalogRow(1145350, "Hades II", 80),
		catalogRow(1245620, "Elden Ring", 100),
		catalogRow(292030, "The Witcher 3: Wild Hunt", 90),
		catalogRow(1091500, "Cyberpunk 2077", 95),
		catalogRow(374320, "Dark Souls III", 70),
		catalogRow(374310, "Dark Souls II", 60),
		catalogRow(400, "Portal", 40),
		catalogRow(620, "Portal 2", 45),
		catalogRow(883710, "Resident Evil 2", 85),
		catalogRow(952060, "Resident Evil 3", 80),
		catalogRow(1174180, "Red Dead Redemption 2", 98),
		catalogRow(1817070, "Marvel's Spider-Man Remastered", 88),
		catalogRow(2327840, "Marvel's Spider-Man", 86),
		catalogRow(427520, "Factorio", 99),
		catalogRow(1799840, "Queen's Domain", 20),
		catalogRow(1484900, "Hoa", 30),
		catalogRow(239030, "Papers, Please", 85),
		catalogRow(3527290, "PEAK", 65),
		catalogRow(2868840, "Stellaris", 82),
	}
}

func TestCatalogMatcherPositiveCases(t *testing.T) {
	matcher := sources.NewCatalogMatcher(baseCatalog())
	cases := []struct{ raw string; want int64 }{
		{"Stray Free Game", 1332010},
		{"Stray Free Download (v1.5)", 1332010},
		{"Stray Free Download (v1.5#368)", 1332010},
		{"Elden Ring Free Download (v1.16 + Shadow of the Erdtree)", 1245620},
		{"Elden Ring – Shadow of the Erdtree", 1245620},
		{"The Witcher 3: Wild Hunt – Complete Edition [FitGirl Repack]", 292030},
		{"Dark Souls III – Deluxe Edition", 374320},
		{"Marvel's Spider-Man Remastered (v2.616 + All DLCs)", 1817070},
		{"Red Dead Redemption 2 Build 1491.50 (DODI Repack)", 1174180},
		{"Cyberpunk 2077 Pre-Installed + Phantom Liberty", 1091500},
		{"Portal", 400},
		{"Portal 2", 620},
		{"Resident Evil 2", 883710},
		// Casos reais da auditoria multi-fonte (Item 5).
		{"Factorio 2.0.73", 427520},
		{"Factorio 1.1.104", 427520},
		{"Factorio v2.1.24+DLC", 427520},
		{"Factorio v.2.0.77 [Папка игры (Steam)] (2020)", 427520},
		{"Factorio v.1.1.104 [GOG] (2020) Лицензия", 427520},
		{"Factorio Free Download (v2.0.73)", 427520},
		{"Factorio – v2.1.25 (Build 88022) + Space Age DLC + Bonus Soundtracks", 427520},
		{"Queen's Domain v.1.01.08 [Архив] (2026)", 1799840},
		{"Hoa v. 1.03 [GOG] (2021) Лицензия", 1484900},
		{"Papers, Please 1.4.11 Modification version: 0.1.2", 239030},
		{"PEAK 2.6.b", 3527290},
		{"Stellaris Ultimate Bundle Free Download (v4.6.0)", 2868840},
		{"Cyberpunk 2077 Build 23102026Версия модификации:  0.2.2-beta", 1091500},
	}
	for _, tc := range cases {
		if got := matcher.Match(tc.raw); got != tc.want {
			t.Errorf("Match(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}
}

func TestCatalogMatcherCanonicalRomanNumerals(t *testing.T) {
	// Catálogo só com dígitos: a Camada 2 converte romanos isolados.
	matcher := sources.NewCatalogMatcher([]repository.CatalogTitleRow{
		catalogRow(374320, "Dark Souls 3", 70),
		catalogRow(282800, "Dark Souls 2", 60),
	})
	if got := matcher.Match("Dark Souls III Free Download"); got != 374320 {
		t.Errorf("Dark Souls III -> %d, want 374320 (camada 2)", got)
	}
	if got := matcher.Match("The Witcher 3: Wild Hunt"); got != 0 {
		t.Logf("sem Witcher no catálogo mínimo: got=%d (esperado 0)", got)
	}
}

func TestCatalogMatcherNegativeCases(t *testing.T) {
	matcher := sources.NewCatalogMatcher(baseCatalog())
	if got := matcher.Match("Stray Blade – Build 12682948 + Valley of Strays DLC"); got != 0 {
		t.Errorf("Stray Blade não pode vincular a Stray: got %d", got)
	}
	if got := matcher.Match("Stray Blade (MULTi11) [DODI Repack]"); got != 0 {
		t.Errorf("Stray Blade (DODI) não pode vincular: got %d", got)
	}

	// Catálogo mínimo sem o jogo certo: nada de cruzar sequências.
	onlyRE3 := sources.NewCatalogMatcher([]repository.CatalogTitleRow{
		catalogRow(952060, "Resident Evil 3", 80),
	})
	if got := onlyRE3.Match("Resident Evil 2"); got != 0 {
		t.Errorf("Resident Evil 2 não pode vincular a Resident Evil 3: got %d", got)
	}
	onlyDS3 := sources.NewCatalogMatcher([]repository.CatalogTitleRow{
		catalogRow(374320, "Dark Souls III", 70),
	})
	if got := onlyDS3.Match("Dark Souls II"); got != 0 {
		t.Errorf("Dark Souls II não pode vincular a Dark Souls III: got %d", got)
	}
	onlyPortal2 := sources.NewCatalogMatcher([]repository.CatalogTitleRow{
		catalogRow(620, "Portal 2", 45),
	})
	if got := onlyPortal2.Match("Portal"); got != 0 {
		t.Errorf("Portal não pode vincular a Portal 2: got %d", got)
	}
	onlyStray := sources.NewCatalogMatcher([]repository.CatalogTitleRow{
		catalogRow(1332010, "Stray", 50),
	})
	if got := onlyStray.Match("Stray"); got != 1332010 {
		t.Errorf("Stray exato deveria vincular: got %d", got)
	}
}

// O título curto nunca passa pela similaridade: "Prey"/"Rust" não casam
// com bases por substring/prefixo fuzzy.
func TestCatalogMatcherShortTitlesNoSimilarity(t *testing.T) {
	matcher := sources.NewCatalogMatcher([]repository.CatalogTitleRow{
		catalogRow(1, "Prey for the Gods", 5),
		catalogRow(2, "Rusty Lake", 5),
	})
	if got := matcher.Match("Prey"); got != 0 {
		t.Errorf("Prey curto não deveria casar por similaridade: got %d", got)
	}
	if got := matcher.Match("Rust"); got != 0 {
		t.Errorf("Rust curto não deveria casar por similaridade: got %d", got)
	}
}

func TestCatalogMatcherPopularityTieBreak(t *testing.T) {
	matcher := sources.NewCatalogMatcher([]repository.CatalogTitleRow{
		catalogRow(111, "Tie Game", 1),
		catalogRow(222, "Tie Game", 99),
	})
	if got := matcher.Match("Tie Game Free Download"); got != 222 {
		t.Errorf("desempate por popularidade: got %d, want 222", got)
	}
}

// Upgrade de MatcherVersion: item prévio NULL (normalizado pela v1)
// é vinculado pelo re-matching mesmo após a fonte responder 304.
func TestEnsureMatcherVersionRematchesAfter304(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)

	if err := catalogRepo.Upsert(ctx, &repository.CatalogGame{
		SteamAppID: 1332010, Title: "Stray", Slug: "stray",
		NormalizedName: "stray", PopularityScore: 10,
	}); err != nil {
		t.Fatal(err)
	}
	if err := catalogRepo.SetCatalogMeta(ctx, "matcher_version", "1"); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte(`{"name":"SteamRIP","downloads":[{"title":"Stray Free Download (v1.5#368)","uris":["https://example.invalid/stray.zip"],"uploadDate":"","fileSize":"10 GB"}]}`))
	}))
	defer srv.Close()

	src := &repository.Source{Name: "SteamRIP Teste", URL: srv.URL, Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}
	// Item como persistido pela limpeza antiga: normalized v1 errada, sem vínculo.
	if err := sourcesRepo.UpsertItems(ctx, src.ID, []repository.SourceItem{{
		RawTitle:        "Stray Free Download (v1.5#368)",
		NormalizedTitle: "stray free download",
		URIsJSON:        `["https://example.invalid/stray.zip"]`,
	}}); err != nil {
		t.Fatal(err)
	}
	if err := sourcesRepo.SetSourceETag(ctx, src.ID, `"v1"`, ""); err != nil {
		t.Fatal(err)
	}

	syncer := sources.NewSyncer(sourcesRepo, catalogRepo)
	saved, err := sourcesRepo.GetByID(ctx, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := syncer.SyncSource(ctx, saved); err != nil {
		t.Fatalf("sync 304: %v", err)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM source_items WHERE steam_app_id IS NOT NULL"); n != 0 {
		t.Fatalf("antes do rematch deveriam ser 0 vinculados, tem %d", n)
	}

	linked, err := syncer.RematchUnlinked(ctx)
	if err != nil {
		t.Fatalf("RematchUnlinked: %v", err)
	}
	if linked != 1 {
		t.Fatalf("linked = %d, want 1", linked)
	}
	var appID int64
	var normalized string
	row := db.QueryRow("SELECT steam_app_id, normalized_title FROM source_items WHERE raw_title LIKE 'Stray Free%'")
	if err := row.Scan(&appID, &normalized); err != nil {
		t.Fatal(err)
	}
	if appID != 1332010 {
		t.Errorf("app_id = %d, want 1332010 (Stray)", appID)
	}
	if normalized != "stray" {
		t.Errorf("normalized_title renovado = %q, want stray", normalized)
	}
	savedVersion, found, err := catalogRepo.GetCatalogMeta(ctx, "matcher_version")
	if err != nil || !found || savedVersion != "3" {
		t.Errorf("matcher_version salva = %q found=%v err=%v, want 3", savedVersion, found, err)
	}
	// Segunda chamada: versão já atual, nada novo a vincular.
	again, err := syncer.RematchUnlinked(ctx)
	if err != nil || again != 0 {
		t.Errorf("segundo RematchUnlinked = %d err=%v, want 0", again, err)
	}
}
