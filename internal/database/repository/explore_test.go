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
