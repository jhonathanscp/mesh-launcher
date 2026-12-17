package database_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/jhonathanscp/mesh-launcher/internal/database"
	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
)

func openMigrated(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mesh.db")
	db, err := database.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return db
}

func tableExists(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var n int
	err := db.QueryRow(
		"SELECT COUNT(*) FROM sqlite_master WHERE name = ?", name).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func TestMigrateCreatesSchemaIdempotently(t *testing.T) {
	db := openMigrated(t)
	defer db.Close() // fecha antes do RemoveAll do TempDir no Windows (WAL)

	for _, table := range []string{
		"sources", "source_items", "source_items_fts",
		"catalog_cache", "library_games", "downloads", "schema_migrations",
		"resolve_attempts",
	} {
		if !tableExists(t, db, table) {
			t.Errorf("tabela %q não criada", table)
		}
	}
	for _, trigger := range []string{"source_items_ai", "source_items_au", "source_items_ad"} {
		if !tableExists(t, db, trigger) {
			t.Errorf("trigger %q não criada", trigger)
		}
	}

	// Aplicar de novo não pode falhar nem duplicar o registro da migration.
	if err := database.Migrate(db); err != nil {
		t.Fatalf("Migrate (2ª vez): %v", err)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 7 {
		t.Errorf("schema_migrations com %d registros, want 7 (000001..000007)", count)
	}

	// Migrations 000005/000007: fila de downloads com protocolo HTTP e motivo de pausa.
	for _, column := range []string{"protocol", "resolved_url", "filename", "pause_reason"} {
		var colCount int
		err := db.QueryRow(
			"SELECT COUNT(*) FROM pragma_table_info('downloads') WHERE name = ?", column,
		).Scan(&colCount)
		if err != nil {
			t.Fatal(err)
		}
		if colCount != 1 {
			t.Errorf("coluna %q ausente em downloads", column)
		}
	}

	// Migration 000006: trending semanal e trailer no catalog_cache.
	for _, column := range []string{"trending_rank", "trailer_url", "trailer_thumb_url"} {
		var colCount int
		err := db.QueryRow(
			"SELECT COUNT(*) FROM pragma_table_info('catalog_cache') WHERE name = ?", column,
		).Scan(&colCount)
		if err != nil {
			t.Fatal(err)
		}
		if colCount != 1 {
			t.Errorf("coluna %q ausente em catalog_cache", column)
		}
	}

	// WAL deve estar ativo no arquivo.
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Errorf("journal_mode = %q, want wal", mode)
	}
}

func TestFTS5TriggersInsertUpdateDelete(t *testing.T) {
	db := openMigrated(t)
	defer db.Close() // fecha antes do RemoveAll do TempDir no Windows (WAL)
	ctx := context.Background()
	sources := repository.NewSources(db)

	src := &repository.Source{
		Name:    "Hydra Local",
		URL:     "https://example.invalid/source.json",
		Enabled: true,
	}
	if err := sources.Create(ctx, src); err != nil {
		t.Fatalf("Create source: %v", err)
	}

	items := []repository.SourceItem{
		{
			RawTitle:        "Cyberpunk 2077 [v2.12] [FitGirl Repack]",
			NormalizedTitle: "cyberpunk 2077",
			URIsJSON:        `["magnet:?xt=urn:btih:abc"]`,
			FileSize:        "70 GB",
		},
		{
			RawTitle:        "Pokémon Red (Bootleg)",
			NormalizedTitle: "pokemon red",
			URIsJSON:        `["magnet:?xt=urn:btih:def"]`,
		},
	}
	if err := sources.UpsertItems(ctx, src.ID, items); err != nil {
		t.Fatalf("UpsertItems: %v", err)
	}

	// INSERT alimenta a FTS5 (inclusive com remoção de diacríticos).
	found, err := sources.SearchItems(ctx, "cyberpunk", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("busca cyberpunk: %d resultados, want 1", len(found))
	}
	found, err = sources.SearchItems(ctx, "pokemon", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("busca pokemon (sem diacrítico): %d resultados, want 1", len(found))
	}

	// UPDATE troca a entrada indexada.
	if _, err := db.ExecContext(ctx,
		"UPDATE source_items SET raw_title = ?, normalized_title = ? WHERE id = ?",
		"The Witcher 3: Wild Hunt", "the witcher 3 wild hunt", items[0].ID); err != nil {
		t.Fatal(err)
	}
	found, _ = sources.SearchItems(ctx, "cyberpunk", 10)
	if len(found) != 0 {
		t.Errorf("após UPDATE, cyberpunk ainda retornou %d", len(found))
	}
	found, _ = sources.SearchItems(ctx, "witcher", 10)
	if len(found) != 1 {
		t.Errorf("após UPDATE, witcher retornou %d, want 1", len(found))
	}

	// DELETE remove a entrada indexada.
	if _, err := db.ExecContext(ctx, "DELETE FROM source_items WHERE id = ?", items[0].ID); err != nil {
		t.Fatal(err)
	}
	found, _ = sources.SearchItems(ctx, "witcher", 10)
	if len(found) != 0 {
		t.Errorf("após DELETE, witcher retornou %d, want 0", len(found))
	}
}
