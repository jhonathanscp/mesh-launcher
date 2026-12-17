package repository_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/database"
	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
)

func openDB(t *testing.T) (*sql.DB, context.Context) {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "mesh.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return db, context.Background()
}

func TestSourcesCRUDAndUpsertConflict(t *testing.T) {
	db, ctx := openDB(t)
	defer db.Close() // fecha antes do RemoveAll do TempDir no Windows (WAL)
	sources := repository.NewSources(db)

	src := &repository.Source{Name: "A", URL: "https://example.invalid/a.json", Enabled: true}
	if err := sources.Create(ctx, src); err != nil {
		t.Fatal(err)
	}
	if src.ID == "" {
		t.Fatal("ID deveria ter sido gerado (UUID)")
	}

	got, err := sources.GetByURL(ctx, src.URL)
	if err != nil || got.ID != src.ID {
		t.Fatalf("GetByURL: %+v err=%v", got, err)
	}
	if _, err := sources.GetByID(ctx, "inexistente"); !errors.Is(err, repository.ErrNotFound) {
		t.Errorf("GetByID inexistente: err=%v, want ErrNotFound", err)
	}

	// Upsert duas vezes com a mesma (source_id, raw_title): uma linha só, dados novos.
	item := repository.SourceItem{
		RawTitle: "Hades II [v1.0]", NormalizedTitle: "hades ii",
		URIsJSON: `["magnet:?xt=urn:btih:1"]`, FileSize: "10 GB",
	}
	if err := sources.UpsertItems(ctx, src.ID, []repository.SourceItem{item}); err != nil {
		t.Fatal(err)
	}
	item.FileSize = "11 GB"
	if err := sources.UpsertItems(ctx, src.ID, []repository.SourceItem{item}); err != nil {
		t.Fatal(err)
	}
	found, err := sources.SearchItems(ctx, "hades", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].FileSize != "11 GB" || found[0].ID == 0 {
		t.Fatalf("upsert conflict falhou: %+v", found)
	}
	appID := int64(1145350)
	if err := sources.SetItemAppID(ctx, found[0].ID, &appID); err != nil {
		t.Fatal(err)
	}
	pending, err := sources.ItemsWithoutAppID(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Errorf("ItemsWithoutAppID deveria ser 0 após vincular, veio %d", len(pending))
	}

	src.ItemsCount = 1
	lastErr := "timeout simulado"
	src.LastError = &lastErr
	if err := sources.Update(ctx, src); err != nil {
		t.Fatal(err)
	}
	list, err := sources.List(ctx)
	if err != nil || len(list) != 1 || list[0].LastError == nil || *list[0].LastError != lastErr {
		t.Fatalf("List pós-update: %+v err=%v", list, err)
	}

	if err := sources.Delete(ctx, src.ID); err != nil {
		t.Fatal(err)
	}
	// Cascade: itens da fonte somem junto.
	found, _ = sources.SearchItems(ctx, "hades", 10)
	if len(found) != 0 {
		t.Errorf("cascade não removeu itens: %d restantes", len(found))
	}
}

func TestCatalogLibraryDownloadsRepositories(t *testing.T) {
	db, ctx := openDB(t)
	defer db.Close() // fecha antes do RemoveAll do TempDir no Windows (WAL)
	catalog := repository.NewCatalog(db)
	library := repository.NewLibrary(db)
	downloads := repository.NewDownloads(db)

	year := int64(2020)
	game := &repository.CatalogGame{
		SteamAppID: 1091500, Title: "Cyberpunk 2077", Slug: "cyberpunk-2077",
		CoverURL: "https://example.invalid/cover.jpg", ReleaseYear: &year,
		GenresJSON: `["RPG"]`,
	}
	if err := catalog.Upsert(ctx, game); err != nil {
		t.Fatal(err)
	}
	game.Title = "Cyberpunk 2077 ( directors cut )"
	if err := catalog.Upsert(ctx, game); err != nil {
		t.Fatal(err)
	}
	gotGame, err := catalog.GetByAppID(ctx, 1091500)
	if err != nil || gotGame.Title != game.Title {
		t.Fatalf("GetByAppID: %+v err=%v", gotGame, err)
	}
	list, err := catalog.List(ctx, 10, 0)
	if err != nil || len(list) != 1 {
		t.Fatalf("catalog List: %d err=%v", len(list), err)
	}

	lib := &repository.LibraryGame{
		SteamAppID: 1091500, Title: "Cyberpunk 2077",
		ExePath:       `C:\Games\Cyberpunk2077\bin\x64\Cyberpunk2077.exe`,
		AutoCloudSave: true,
	}
	if err := library.Upsert(ctx, lib); err != nil {
		t.Fatal(err)
	}
	playedAt := time.Date(2026, 12, 9, 1, 10, 0, 0, time.UTC)
	if err := library.AddPlaytime(ctx, 1091500, 35, playedAt); err != nil {
		t.Fatal(err)
	}
	if err := library.AddPlaytime(ctx, 1091500, 10, playedAt); err != nil {
		t.Fatal(err)
	}
	libGot, err := library.GetByAppID(ctx, 1091500)
	if err != nil || libGot.PlaytimeMinutes != 45 || libGot.LastPlayedAt == nil {
		t.Fatalf("playtime: %+v err=%v", libGot, err)
	}
	if err := library.SetSyncedSHA256(ctx, 1091500, "abc123"); err != nil {
		t.Fatal(err)
	}

	dl := &repository.Download{
		Infohash:  "0123456789abcdef0123456789abcdef01234567",
		Title:     "Cyberpunk 2077",
		MagnetURI: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567",
		SaveDir:   `C:\Games\Mesh`,
	}
	if err := downloads.Create(ctx, dl); err != nil {
		t.Fatal(err)
	}
	if err := downloads.UpdateProgress(ctx, dl.Infohash, 500, 1000); err != nil {
		t.Fatal(err)
	}
	if err := downloads.UpdateStatus(ctx, dl.Infohash, repository.StatusPaused, ""); err != nil {
		t.Fatal(err)
	}
	gotDl, err := downloads.GetByInfohash(ctx, dl.Infohash)
	if err != nil || gotDl.Status != repository.StatusPaused || gotDl.DownloadedBytes != 500 {
		t.Fatalf("download: %+v err=%v", gotDl, err)
	}
	paused, err := downloads.ListByStatus(ctx, repository.StatusPaused)
	if err != nil || len(paused) != 1 {
		t.Fatalf("ListByStatus: %d err=%v", len(paused), err)
	}
	if err := downloads.Delete(ctx, dl.Infohash); err != nil {
		t.Fatal(err)
	}
	if _, err := downloads.GetByInfohash(ctx, dl.Infohash); !errors.Is(err, repository.ErrNotFound) {
		t.Errorf("após Delete, err=%v, want ErrNotFound", err)
	}
}

func TestItemsByAppIDOrderedByUploadDateDesc(t *testing.T) {
	db, ctx := openDB(t)
	defer db.Close()
	sources := repository.NewSources(db)

	src := &repository.Source{Name: "SteamRip", URL: "https://example.invalid/sr.json", Enabled: true}
	if err := sources.Create(ctx, src); err != nil {
		t.Fatal(err)
	}
	appID := int64(427520)
	items := []repository.SourceItem{
		{RawTitle: "Factorio Antigo", NormalizedTitle: "factorio", SteamAppID: &appID, URIsJSON: `["https://gofile.io/d/1"]`, UploadDate: "2024-01-10"},
		{RawTitle: "Factorio Sem Data", NormalizedTitle: "factorio", SteamAppID: &appID, URIsJSON: `["https://gofile.io/d/2"]`, UploadDate: ""},
		{RawTitle: "Factorio Mais Novo", NormalizedTitle: "factorio", SteamAppID: &appID, URIsJSON: `["https://gofile.io/d/3"]`, UploadDate: "2026-12-01T10:00:00.000Z"},
		{RawTitle: "Factorio Medio", NormalizedTitle: "factorio", SteamAppID: &appID, URIsJSON: `["https://gofile.io/d/4"]`, UploadDate: "15/06/2025"},
	}
	if err := sources.UpsertItems(ctx, src.ID, items); err != nil {
		t.Fatal(err)
	}

	got, err := sources.ItemsByAppID(ctx, appID)
	if err != nil {
		t.Fatalf("ItemsByAppID: %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("len = %d, want 4", len(got))
	}
	wantOrder := []string{"Factorio Mais Novo", "Factorio Medio", "Factorio Antigo", "Factorio Sem Data"}
	for i, want := range wantOrder {
		if got[i].RawTitle != want {
			t.Errorf("pos %d = %q, want %q", i, got[i].RawTitle, want)
		}
	}
}
