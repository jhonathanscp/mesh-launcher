package repository_test

import (
	"context"
	"testing"

	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
)

func seedExplore(t *testing.T, ctx context.Context, catalog *repository.CatalogRepository, games []repository.CatalogGame) {
	t.Helper()
	if err := catalog.UpsertBatch(ctx, games); err != nil {
		t.Fatal(err)
	}
}

func TestListExplorePaginationGenrePopularityAndSourcesFilter(t *testing.T) {
	db, ctx := openDB(t)
	defer db.Close()
	sources := repository.NewSources(db)
	catalog := repository.NewCatalog(db)

	seedExplore(t, ctx, catalog, []repository.CatalogGame{
		{SteamAppID: 100, Title: "Alpha Game", Slug: "alpha-game", NormalizedName: "alpha game", GenresJSON: `["RPG"]`, PopularityScore: 5},
		{SteamAppID: 200, Title: "Beta Tactics", Slug: "beta-tactics", NormalizedName: "beta tactics", GenresJSON: `["Estratégia"]`, PopularityScore: 50},
		{SteamAppID: 300, Title: "Gamma Quest", Slug: "gamma-quest", NormalizedName: "gamma quest", GenresJSON: `["RPG","Indie"]`, PopularityScore: 20},
	})

	src := &repository.Source{Name: "Fonte", URL: "https://example.invalid/f.json", Enabled: true}
	if err := sources.Create(ctx, src); err != nil {
		t.Fatal(err)
	}
	if err := sources.UpsertItems(ctx, src.ID, []repository.SourceItem{
		{RawTitle: "Gamma Quest [FitGirl]", NormalizedTitle: "gamma quest", URIsJSON: `["magnet:?xt=urn:btih:aaa"]`},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := sources.SetAppIDByNormalizedTitle(ctx, "gamma quest", 300); err != nil {
		t.Fatal(err)
	}

	// Popularidade DESC + paginação real.
	page1, err := catalog.ListExplore(ctx, repository.ExploreQuery{Limit: 2, Offset: 0})
	if err != nil {
		t.Fatal(err)
	}
	if page1.Total != 3 || len(page1.Items) != 2 || page1.Items[0].SteamAppID != 200 || page1.Items[1].SteamAppID != 300 {
		t.Fatalf("página 1 = %+v total=%d, want [200 300] de 3", page1.Items, page1.Total)
	}
	if page1.Items[1].ActiveSources != 1 || page1.Items[1].ActiveOptions != 1 {
		t.Errorf("badge de fontes ativas = %+v, want 1/1 para Gamma", page1.Items[1])
	}
	if page1.Items[0].ActiveSources != 0 {
		t.Errorf("jogo sem fontes deveria ter ActiveSources=0: %+v", page1.Items[0])
	}
	page2, err := catalog.ListExplore(ctx, repository.ExploreQuery{Limit: 2, Offset: 2})
	if err != nil || len(page2.Items) != 1 || page2.Items[0].SteamAppID != 100 {
		t.Fatalf("página 2 = %+v err=%v, want [100]", page2.Items, err)
	}

	// Filtro por gênero (JSON).
	rpg, err := catalog.ListExplore(ctx, repository.ExploreQuery{Genre: "RPG", Limit: 10})
	if err != nil || rpg.Total != 2 {
		t.Fatalf("RPG total=%d err=%v, want 2", rpg.Total, err)
	}

	// Filtro "somente com fontes ativas".
	only, err := catalog.ListExplore(ctx, repository.ExploreQuery{OnlyWithSources: true, Limit: 10})
	if err != nil || only.Total != 1 || only.Items[0].SteamAppID != 300 {
		t.Fatalf("somente-com-fontes = %+v err=%v, want [300]", only.Items, err)
	}

	// Busca FTS5 pelo título (Ctrl+K usa esta query).
	found, err := catalog.ListExplore(ctx, repository.ExploreQuery{Query: "gamma", Limit: 10})
	if err != nil || found.Total != 1 || found.Items[0].SteamAppID != 300 {
		t.Fatalf("FTS gamma = %+v err=%v, want [300]", found.Items, err)
	}
}

func exploreIDs(items []repository.ExploreGame) []int64 {
	ids := make([]int64, 0, len(items))
	for _, g := range items {
		ids = append(ids, g.SteamAppID)
	}
	return ids
}

func equalIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func intp64(v int64) *int64 { return &v }

// Cenário dos filtros combináveis: 4 jogos (anos/popularidades distintos),
// fontes A/B ativas e C desativada; itens com magnet e http misturados.
func seedExploreFilters(t *testing.T, ctx context.Context, catalog *repository.CatalogRepository, sources *repository.SourcesRepository) (a, b, c string) {
	t.Helper()
	paths := `["%APPDATA%/Save"]`
	seedExplore(t, ctx, catalog, []repository.CatalogGame{
		{SteamAppID: 100, Title: "Alpha Game", Slug: "alpha-game", NormalizedName: "alpha game", GenresJSON: `["RPG"]`, PopularityScore: 5, ReleaseYear: intp64(2024), SavePathsWinJSON: paths, SavePathsLinuxJSON: paths},
		{SteamAppID: 200, Title: "Beta Tactics", Slug: "beta-tactics", NormalizedName: "beta tactics", GenresJSON: `["Estratégia"]`, PopularityScore: 50, ReleaseYear: intp64(2020)},
		{SteamAppID: 300, Title: "Gamma Quest", Slug: "gamma-quest", NormalizedName: "gamma quest", GenresJSON: `["RPG"]`, PopularityScore: 20, ReleaseYear: intp64(2016), SavePathsWinJSON: paths, SavePathsLinuxJSON: paths},
		{SteamAppID: 400, Title: "Delta Force", Slug: "delta-force", NormalizedName: "delta force", GenresJSON: `["Ação"]`, PopularityScore: 80, ReleaseYear: intp64(1999)},
	})
	mkSource := func(name string, enabled bool) string {
		src := &repository.Source{Name: name, URL: "https://example.invalid/" + name + ".json", Enabled: enabled}
		if err := sources.Create(ctx, src); err != nil {
			t.Fatal(err)
		}
		return src.ID
	}
	a = mkSource("AlphaSrc", true)
	b = mkSource("BetaSrc", true)
	c = mkSource("OffSrc", false)

	link := func(sourceID string, appID int64, normalized, uri string) {
		if err := sources.UpsertItems(ctx, sourceID, []repository.SourceItem{
			{RawTitle: normalized + " [repack]", NormalizedTitle: normalized, URIsJSON: `["` + uri + `"]`},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := sources.SetAppIDByNormalizedTitle(ctx, normalized, appID); err != nil {
			t.Fatal(err)
		}
	}
	link(a, 100, "alpha game", "magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	link(a, 300, "gamma quest", "https://example.invalid/gamma.zip")
	link(b, 300, "gamma quest", "magnet:?xt=urn:btih:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	link(b, 200, "beta tactics", "https://example.invalid/beta.zip")
	link(c, 400, "delta force", "magnet:?xt=urn:btih:cccccccccccccccccccccccccccccccccccccccc")
	return a, b, c
}

func TestListExploreSourceProtocolYearCloudFilters(t *testing.T) {
	db, ctx := openDB(t)
	defer db.Close()
	sources := repository.NewSources(db)
	catalog := repository.NewCatalog(db)
	srcA, srcB, srcC := seedExploreFilters(t, ctx, catalog, sources)

	cases := []struct {
		name  string
		query repository.ExploreQuery
		want  []int64
	}{
		{"fonte A", repository.ExploreQuery{SourceID: srcA}, []int64{300, 100}},
		{"fonte B", repository.ExploreQuery{SourceID: srcB}, []int64{200, 300}},
		{"fonte desativada não casa", repository.ExploreQuery{SourceID: srcC}, nil},
		{"protocolo torrent", repository.ExploreQuery{Protocol: "torrent"}, []int64{300, 100}},
		{"protocolo http", repository.ExploreQuery{Protocol: "http"}, []int64{200, 300}},
		{"ano 2024-2026", repository.ExploreQuery{YearFrom: 2024, YearTo: 2026}, []int64{100}},
		{"ano 2020-2023", repository.ExploreQuery{YearFrom: 2020, YearTo: 2023}, []int64{200}},
		{"ano 2015-2019", repository.ExploreQuery{YearFrom: 2015, YearTo: 2019}, []int64{300}},
		{"clássicos 1-2014", repository.ExploreQuery{YearFrom: 1, YearTo: 2014}, []int64{400}},
		{"somente cloud save", repository.ExploreQuery{OnlyCloudSave: true}, []int64{300, 100}},
		{"fonte B + http", repository.ExploreQuery{SourceID: srcB, Protocol: "http"}, []int64{200}},
		{"fonte B + torrent", repository.ExploreQuery{SourceID: srcB, Protocol: "torrent"}, []int64{300}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.query.Limit = 24
			page, err := catalog.ListExplore(ctx, tc.query)
			if err != nil {
				t.Fatal(err)
			}
			if got := exploreIDs(page.Items); !equalIDs(got, tc.want) {
				t.Errorf("ids = %v, want %v", got, tc.want)
			}
			if int64(page.Total) != int64(len(tc.want)) {
				t.Errorf("total = %d, want %d", page.Total, len(tc.want))
			}
		})
	}
}

func TestListExploreSortOrders(t *testing.T) {
	db, ctx := openDB(t)
	defer db.Close()
	sources := repository.NewSources(db)
	catalog := repository.NewCatalog(db)
	seedExploreFilters(t, ctx, catalog, sources)

	cases := []struct {
		name   string
		sortBy string
		want   []int64
	}{
		{"popular (padrão)", "popular", []int64{400, 200, 300, 100}},
		{"popular vazio cai no padrão", "", []int64{400, 200, 300, 100}},
		{"sources", "sources", []int64{300, 200, 100, 400}}, // 400 só tem fonte desativada (0 ativas → último)
		{"recent", "recent", []int64{100, 200, 300, 400}},
		{"alpha", "alpha", []int64{100, 200, 400, 300}},
		{"desconhecido cai no popular", "xyz", []int64{400, 200, 300, 100}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			page, err := catalog.ListExplore(ctx, repository.ExploreQuery{SortBy: tc.sortBy, Limit: 24})
			if err != nil {
				t.Fatal(err)
			}
			if got := exploreIDs(page.Items); !equalIDs(got, tc.want) {
				t.Errorf("ordem = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestListActiveSourcesForExplore(t *testing.T) {
	db, ctx := openDB(t)
	defer db.Close()
	sources := repository.NewSources(db)
	catalog := repository.NewCatalog(db)
	seedExploreFilters(t, ctx, catalog, sources)

	opts, err := catalog.ListActiveSourcesForExplore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(opts) != 2 {
		t.Fatalf("fontes ativas = %+v, want 2 (desativada fora)", opts)
	}
	if opts[0].Name != "AlphaSrc" || opts[0].Slug != "alphasrc" || opts[0].GameCount != 2 {
		t.Errorf("opts[0] = %+v, want AlphaSrc/alphasrc/2 jogos", opts[0])
	}
	if opts[1].Name != "BetaSrc" || opts[1].GameCount != 2 {
		t.Errorf("opts[1] = %+v, want BetaSrc/2 jogos", opts[1])
	}
}

func TestDisabledSourceHidesOptionsButKeepsItems(t *testing.T) {
	db, ctx := openDB(t)
	defer db.Close()
	sources := repository.NewSources(db)
	catalog := repository.NewCatalog(db)

	seedExplore(t, ctx, catalog, []repository.CatalogGame{
		{SteamAppID: 300, Title: "Gamma Quest", Slug: "gamma-quest", NormalizedName: "gamma quest", GenresJSON: `["RPG"]`, PopularityScore: 20},
	})
	src := &repository.Source{Name: "Fonte", URL: "https://example.invalid/f.json", Enabled: true}
	if err := sources.Create(ctx, src); err != nil {
		t.Fatal(err)
	}
	if err := sources.UpsertItems(ctx, src.ID, []repository.SourceItem{
		{RawTitle: "Gamma Quest [FitGirl]", NormalizedTitle: "gamma quest", URIsJSON: `["magnet:?xt=urn:btih:aaa"]`},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := sources.SetAppIDByNormalizedTitle(ctx, "gamma quest", 300); err != nil {
		t.Fatal(err)
	}

	detail, err := sources.GetGameDetail(ctx, 300)
	if err != nil || len(detail.Options) != 1 {
		t.Fatalf("detalhe com fonte ativa = %+v err=%v, want 1 opção", detail, err)
	}

	// Desativar: itens PRESERVADOS no SQLite, mas opções/contagens somem.
	src.Enabled = false
	if err := sources.Update(ctx, src); err != nil {
		t.Fatal(err)
	}
	var rawCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM source_items WHERE source_id = ?", src.ID).Scan(&rawCount); err != nil {
		t.Fatal(err)
	}
	if rawCount != 1 {
		t.Fatalf("itens deveriam continuar salvos após desativar, count=%d", rawCount)
	}
	detail, err = sources.GetGameDetail(ctx, 300)
	if err != nil || len(detail.Options) != 0 {
		t.Fatalf("detalhe com fonte desativada = %+v err=%v, want 0 opções", detail, err)
	}
	page, err := catalog.ListExplore(ctx, repository.ExploreQuery{OnlyWithSources: true, Limit: 10})
	if err != nil || page.Total != 0 {
		t.Fatalf("filtro somente-com-fontes após desativar total=%d err=%v, want 0", page.Total, err)
	}
	page, err = catalog.ListExplore(ctx, repository.ExploreQuery{Limit: 10})
	if err != nil || page.Total != 1 || page.Items[0].ActiveSources != 0 {
		t.Fatalf("card sem badge após desativar = %+v err=%v", page.Items, err)
	}

	// Reativar: opções voltam na hora, dos mesmos itens salvos.
	src.Enabled = true
	if err := sources.Update(ctx, src); err != nil {
		t.Fatal(err)
	}
	detail, err = sources.GetGameDetail(ctx, 300)
	if err != nil || len(detail.Options) != 1 {
		t.Fatalf("detalhe após reativar = %+v err=%v, want 1 opção de volta", detail, err)
	}
}

func linkSourceItem(t *testing.T, ctx context.Context, sources *repository.SourcesRepository, sourceID, normalized string, appID int64) {
	t.Helper()
	if err := sources.UpsertItems(ctx, sourceID, []repository.SourceItem{
		{RawTitle: normalized + " [FitGirl Repack]", NormalizedTitle: normalized, URIsJSON: `["magnet:?xt=urn:btih:aaa"]`},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := sources.SetAppIDByNormalizedTitle(ctx, normalized, appID); err != nil {
		t.Fatal(err)
	}
}

func TestListExploreOrderingPopularActiveCoverAndPagination(t *testing.T) {
	db, ctx := openDB(t)
	defer db.Close()
	sources := repository.NewSources(db)
	catalog := repository.NewCatalog(db)

	seedExplore(t, ctx, catalog, []repository.CatalogGame{
		{SteamAppID: 100, Title: "Zeta WithSources", Slug: "zeta", NormalizedName: "zeta withsources", CoverURL: "c100", GenresJSON: `[]`, PopularityScore: 100},
		{SteamAppID: 200, Title: "Aardvark Popular", Slug: "aardvark", NormalizedName: "aardvark popular", CoverURL: "c200", GenresJSON: `[]`, PopularityScore: 100},
		{SteamAppID: 300, Title: "Middle Generic", Slug: "middle", NormalizedName: "middle generic", CoverURL: "", GenresJSON: `[]`, PopularityScore: 0},
	})
	src := &repository.Source{Name: "Fonte", URL: "https://example.invalid/f.json", Enabled: true}
	if err := sources.Create(ctx, src); err != nil {
		t.Fatal(err)
	}
	linkSourceItem(t, ctx, sources, src.ID, "zeta withsources", 100)

	page1, err := catalog.ListExplore(ctx, repository.ExploreQuery{Limit: 2, Offset: 0})
	if err != nil {
		t.Fatal(err)
	}
	// Empate de popularidade: fontes ativas vêm primeiro (Zeta antes
	// de Aardvark, contra a ordem alfabética); score 0 fica por último.
	if page1.Total != 3 || len(page1.Items) != 2 || page1.Items[0].SteamAppID != 100 || page1.Items[1].SteamAppID != 200 {
		t.Fatalf("página 1 = %+v total=%d, want [100 200] de 3", page1.Items, page1.Total)
	}
	page2, err := catalog.ListExplore(ctx, repository.ExploreQuery{Limit: 2, Offset: 2})
	if err != nil || len(page2.Items) != 1 || page2.Items[0].SteamAppID != 300 {
		t.Fatalf("página 2 = %+v err=%v, want [300]", page2.Items, err)
	}
}

func TestListExploreSearchRankingExactPrefixPopularity(t *testing.T) {
	db, ctx := openDB(t)
	defer db.Close()
	sources := repository.NewSources(db)
	catalog := repository.NewCatalog(db)

	seedExplore(t, ctx, catalog, []repository.CatalogGame{
		{SteamAppID: 10, Title: "Resident Evil", Slug: "resident-evil", NormalizedName: "resident evil", CoverURL: "c10", GenresJSON: `[]`, PopularityScore: 10},
		{SteamAppID: 11, Title: "Resident Evil 2", Slug: "resident-evil-2", NormalizedName: "resident evil 2", CoverURL: "c11", GenresJSON: `[]`, PopularityScore: 5},
		{SteamAppID: 12, Title: "Resident Evil: Operation Raccoon City", Slug: "re-orc", NormalizedName: "resident evil operation raccoon city", CoverURL: "c12", GenresJSON: `[]`, PopularityScore: 9999},
		{SteamAppID: 13, Title: "Evil Resident Clone", Slug: "evil-resident-clone", NormalizedName: "evil resident clone", CoverURL: "c13", GenresJSON: `[]`, PopularityScore: 9999},
	})

	found, err := catalog.ListExplore(ctx, repository.ExploreQuery{Query: "resident evil", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{10, 12, 11, 13} // exato > prefixo (pop desc) > FTS
	if found.Total != 4 || len(found.Items) != len(want) {
		t.Fatalf("busca = %+v total=%d, want %v", found.Items, found.Total, want)
	}
	for i, id := range want {
		if found.Items[i].SteamAppID != id {
			t.Fatalf("posição %d = %d, want %d (todos: %+v)", i, found.Items[i].SteamAppID, id, found.Items)
		}
	}

	// O filtro "somente com fontes ativas" continua valendo na busca.
	src := &repository.Source{Name: "Fonte", URL: "https://example.invalid/f2.json", Enabled: true}
	if err := sources.Create(ctx, src); err != nil {
		t.Fatal(err)
	}
	linkSourceItem(t, ctx, sources, src.ID, "resident evil", 10)
	only, err := catalog.ListExplore(ctx, repository.ExploreQuery{Query: "resident evil", OnlyWithSources: true, Limit: 10})
	if err != nil || only.Total != 1 || only.Items[0].SteamAppID != 10 {
		t.Fatalf("busca somente-com-fontes = %+v err=%v, want [10]", only.Items, err)
	}
}

func TestListExploreWeeklyTrendingAndFallback(t *testing.T) {
	db, ctx := openDB(t)
	defer db.Close()
	catalog := repository.NewCatalog(db)

	seedExplore(t, ctx, catalog, []repository.CatalogGame{
		{SteamAppID: 10, Title: "Legacy Top", Slug: "legacy-top", NormalizedName: "legacy top", CoverURL: "c10", GenresJSON: `[]`, PopularityScore: 50000, TrendingRank: 0},
		{SteamAppID: 20, Title: "Weekly Two", Slug: "weekly-two", NormalizedName: "weekly two", CoverURL: "c20", GenresJSON: `[]`, PopularityScore: 100, TrendingRank: 2},
		{SteamAppID: 30, Title: "Weekly One", Slug: "weekly-one", NormalizedName: "weekly one", CoverURL: "c30", GenresJSON: `[]`, PopularityScore: 50, TrendingRank: 1},
	})

	for _, sortBy := range []string{"trending", ""} {
		page, err := catalog.ListExplore(ctx, repository.ExploreQuery{SortBy: sortBy, Limit: 10})
		if err != nil {
			t.Fatalf("sort=%q: %v", sortBy, err)
		}
		if got := exploreIDs(page.Items); !equalIDs(got, []int64{30, 20, 10}) {
			t.Errorf("sort=%q ordem = %v, want [30 20 10]", sortBy, got)
		}
	}

	// "popular" ignora trending_rank e ordena estritamente por popularidade.
	pop, err := catalog.ListExplore(ctx, repository.ExploreQuery{SortBy: "popular", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if got := exploreIDs(pop.Items); !equalIDs(got, []int64{10, 20, 30}) {
		t.Errorf("popular = %v, want [10 20 30]", got)
	}

	// Sem nenhum jogo com trending_rank > 0, "trending" cai para popularidade DESC.
	dbFallback, ctxFallback := openDB(t)
	defer dbFallback.Close()
	catFallback := repository.NewCatalog(dbFallback)
	seedExplore(t, ctxFallback, catFallback, []repository.CatalogGame{
		{SteamAppID: 1, Title: "Less Popular", Slug: "less", NormalizedName: "less", CoverURL: "c1", GenresJSON: `[]`, PopularityScore: 10},
		{SteamAppID: 2, Title: "Most Popular", Slug: "most", NormalizedName: "most", CoverURL: "c2", GenresJSON: `[]`, PopularityScore: 999},
	})
	fbPage, err := catFallback.ListExplore(ctxFallback, repository.ExploreQuery{SortBy: "trending", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if got := exploreIDs(fbPage.Items); !equalIDs(got, []int64{2, 1}) {
		t.Errorf("fallback trending = %v, want [2 1]", got)
	}
}

func TestSimilarGamesRankingAndExcludesSelf(t *testing.T) {
	db, ctx := openDB(t)
	defer db.Close()
	sources := repository.NewSources(db)
	catalog := repository.NewCatalog(db)

	y2020 := int64(2020)
	y2022 := int64(2022)
	y2010 := int64(2010)
	seedExplore(t, ctx, catalog, []repository.CatalogGame{
		{SteamAppID: 100, Title: "Target RPG", Slug: "target", NormalizedName: "target rpg", GenresJSON: `["RPG","Ação"]`, Developer: "Studio Alpha", ReleaseYear: &y2020, PopularityScore: 500},
		{SteamAppID: 200, Title: "Closest Peer", Slug: "closest", NormalizedName: "closest peer", GenresJSON: `["RPG","Ação"]`, Developer: "Studio Alpha", ReleaseYear: &y2022, PopularityScore: 100},
		{SteamAppID: 300, Title: "One Genre Old", Slug: "old", NormalizedName: "one genre old", GenresJSON: `["RPG"]`, Developer: "Studio Beta", ReleaseYear: &y2010, PopularityScore: 999},
		{SteamAppID: 400, Title: "Unrelated Sports", Slug: "sports", NormalizedName: "unrelated sports", GenresJSON: `["Esportes"]`, Developer: "Studio Gamma", ReleaseYear: &y2020, PopularityScore: 99999},
	})
	src := &repository.Source{Name: "AlphaSrc", URL: "https://example.invalid/a.json", Enabled: true}
	if err := sources.Create(ctx, src); err != nil {
		t.Fatal(err)
	}
	linkSourceItem(t, ctx, sources, src.ID, "closest peer", 200)

	sim, err := catalog.SimilarGames(ctx, 100, 6)
	if err != nil {
		t.Fatal(err)
	}
	if got := exploreIDs(sim); !equalIDs(got, []int64{200, 300}) {
		t.Fatalf("similares = %v, want [200 300] (sem self 100 e sem unrelated 400)", got)
	}
	if sim[0].ActiveSources != 1 {
		t.Errorf("sim[0].ActiveSources = %d, want 1", sim[0].ActiveSources)
	}
}
