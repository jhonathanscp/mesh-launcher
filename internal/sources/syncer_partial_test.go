package sources_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
	"github.com/jhonathanscp/mesh-launcher/internal/sources"
)

// Matching Catalog-First parcial: metade dos títulos existe no catálogo
// local e vincula na hora; a outra metade fica com app_id NULL — sem erro,
// sem bloquear a sincronização e sem last_error.
func TestSyncerPartialCatalogMatchPersistsAll(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)

	// Catálogo local só com Game 026..075 (50 dos 75 títulos da fonte).
	games := make([]repository.CatalogGame, 0, 50)
	for i := 26; i <= 75; i++ {
		games = append(games, repository.CatalogGame{
			SteamAppID: int64(2000 + i),
			Title:      fmt.Sprintf("Game %03d", i),
			Slug:       fmt.Sprintf("game-%03d", i),
		})
	}
	if err := catalogRepo.UpsertBatch(ctx, games); err != nil {
		t.Fatal(err)
	}

	srv := hydraServer(t, 75)
	src := &repository.Source{Name: "F", URL: srv.URL, Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}

	syncer := sources.NewSyncer(sourcesRepo, catalogRepo)
	result, err := syncer.SyncSource(ctx, src)
	if err != nil {
		t.Fatalf("matching parcial não deveria falhar: %v", err)
	}
	if result == nil {
		t.Fatal("resultado não deveria ser nil")
	}
	if result.ItemsCount != 75 || result.Resolved != 50 || result.PendingTitles != 25 {
		t.Errorf("resultado = %+v, want 75 itens / 50 vinculados / 25 pendentes", result)
	}
	if result.ResolverCalls != 0 {
		t.Errorf("nenhuma chamada de resolve ao vivo deveria ocorrer, ResolverCalls=%d", result.ResolverCalls)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM source_items WHERE source_id = ?", src.ID); n != 75 {
		t.Errorf("source_items = %d, want 75", n)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM source_items WHERE steam_app_id IS NOT NULL"); n != 50 {
		t.Errorf("itens vinculados = %d, want 50 (só os que estão no catálogo local)", n)
	}
	updated, _ := sourcesRepo.GetByID(ctx, src.ID)
	if updated.LastError != nil && strings.TrimSpace(*updated.LastError) != "" {
		t.Errorf("matching parcial não deve gravar last_error: %+v", updated.LastError)
	}
}
