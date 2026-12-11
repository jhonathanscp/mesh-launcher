package sources_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jhonathanscp/mesh-launcher/internal/database"
	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
	"github.com/jhonathanscp/mesh-launcher/internal/serverclient"
	"github.com/jhonathanscp/mesh-launcher/internal/sources"
)

// fakeResolver registra os lotes recebidos e resolve "game NNN" → appID determinístico.
type fakeResolver struct {
	mu      sync.Mutex
	batches [][]string
	err     error
}

func (f *fakeResolver) ResolveTitles(ctx context.Context, titles []string) (*serverclient.ResolveResponse, error) {
	f.mu.Lock()
	cp := make([]string, len(titles))
	copy(cp, titles)
	f.batches = append(f.batches, cp)
	f.mu.Unlock()

	if f.err != nil {
		return nil, f.err
	}
	resp := &serverclient.ResolveResponse{Resolved: map[string]serverclient.ResolvedGame{}}
	for _, title := range titles {
		n, _ := strconv.Atoi(title[strings.LastIndex(title, " ")+1:])
		year := int64(2020)
		resp.Resolved[title] = serverclient.ResolvedGame{
			SteamAppID:     int64(2000 + n),
			Title:          title,
			Slug:           strings.ReplaceAll(title, " ", "-"),
			CoverURL:       "https://example.invalid/cover.jpg",
			BannerURL:      "https://example.invalid/banner.jpg",
			Genres:         []string{"RPG"},
			ReleaseYear:    &year,
			SavePathsWin:   []string{`%USERPROFILE%\Saved Games\Game`},
			SavePathsLinux: []string{"~/.local/share/Saves"},
		}
	}
	return resp, nil
}

func (f *fakeResolver) batchSizes() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	sizes := make([]int, len(f.batches))
	for i, b := range f.batches {
		sizes[i] = len(b)
	}
	return sizes
}

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "mesh.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return db
}

// hydraServer serve um JSON Hydra com n jogos "Game NNN [FitGirl Repack]".
func hydraServer(t *testing.T, n int) *httptest.Server {
	t.Helper()
	var b strings.Builder
	b.WriteString(`{"name":"Fonte Teste","downloads":[`)
	for i := 1; i <= n; i++ {
		if i > 1 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"title":"Game %03d [FitGirl Repack]","uris":["magnet:?xt=urn:btih:%040d"],"uploadDate":"2026-12-01T00:00:00.000Z","fileSize":"10 GB"}`, i, i)
	}
	b.WriteString(`]}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(b.String()))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func countRows(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSyncerBatchesOver50AndPersists(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)
	resolver := &fakeResolver{}

	srv := hydraServer(t, 75)
	src := &repository.Source{Name: "Fonte Teste", URL: srv.URL, Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}

	syncer := sources.NewSyncer(sourcesRepo, catalogRepo, resolver)
	result, err := syncer.SyncSource(ctx, src)
	if err != nil {
		t.Fatalf("SyncSource: %v", err)
	}
	if result.ItemsCount != 75 || result.Resolved != 75 || result.ResolverCalls != 2 {
		t.Errorf("resultado inesperado: %+v", result)
	}
	if sizes := resolver.batchSizes(); len(sizes) != 2 || sizes[0] != 50 || sizes[1] != 25 {
		t.Errorf("lotes = %v, want [50 25]", sizes)
	}

	// Persistência: itens, vínculos e cache.
	if n := countRows(t, db, "SELECT COUNT(*) FROM source_items WHERE source_id = ?", src.ID); n != 75 {
		t.Errorf("source_items = %d, want 75", n)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM source_items WHERE steam_app_id IS NOT NULL"); n != 75 {
		t.Errorf("itens vinculados = %d, want 75", n)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM catalog_cache"); n != 75 {
		t.Errorf("catalog_cache = %d, want 75", n)
	}

	updated, err := sourcesRepo.GetByID(ctx, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ItemsCount != 75 || updated.LastSyncedAt == nil || updated.LastError != nil {
		t.Errorf("fonte pós-sync: %+v", updated)
	}

	// Busca unificada agrupa por jogo.
	found, err := sourcesRepo.SearchUnified(ctx, "game 007", 10)
	if err != nil || len(found) == 0 || found[0].SteamAppID == nil || *found[0].SteamAppID != 2007 {
		t.Fatalf("SearchUnified: %+v err=%v", found, err)
	}
	detail, err := sourcesRepo.GetGameDetail(ctx, 2007)
	if err != nil || detail.Catalog == nil || len(detail.Options) != 1 {
		t.Fatalf("GetGameDetail: %+v err=%v", detail, err)
	}
}

func TestSyncSourceSendsBrowserHeaders(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)

	var mu sync.Mutex
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = r.Header.Clone()
		mu.Unlock()
		_, _ = w.Write([]byte(`{"name":"F","downloads":[{"title":"Game 001 [FitGirl Repack]","uris":["magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"],"uploadDate":"","fileSize":"1 GB"}]}`))
	}))
	defer srv.Close()

	src := &repository.Source{Name: "F", URL: srv.URL, Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}
	syncer := sources.NewSyncer(sourcesRepo, catalogRepo, &fakeResolver{})
	if _, err := syncer.SyncSource(ctx, src); err != nil {
		t.Fatalf("SyncSource: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	wantUA := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	if got.Get("User-Agent") != wantUA {
		t.Errorf("User-Agent = %q, want Chromium/Windows", got.Get("User-Agent"))
	}
	if got.Get("Accept") != "application/json, text/plain, */*" {
		t.Errorf("Accept = %q", got.Get("Accept"))
	}
	if !strings.Contains(got.Get("Accept-Language"), "pt-BR") {
		t.Errorf("Accept-Language = %q, want pt-BR", got.Get("Accept-Language"))
	}
	if !strings.Contains(got.Get("Sec-CH-UA"), `"Chromium";v="131"`) {
		t.Errorf("Sec-CH-UA = %q", got.Get("Sec-CH-UA"))
	}
	if got.Get("Sec-CH-UA-Mobile") != "?0" || got.Get("Sec-CH-UA-Platform") != `"Windows"` {
		t.Errorf("Sec-CH-UA-Mobile/Platform = %q/%q", got.Get("Sec-CH-UA-Mobile"), got.Get("Sec-CH-UA-Platform"))
	}
	if got.Get("Sec-Fetch-Dest") != "empty" || got.Get("Sec-Fetch-Mode") != "cors" || got.Get("Sec-Fetch-Site") != "cross-site" {
		t.Errorf("Sec-Fetch-* = %q/%q/%q", got.Get("Sec-Fetch-Dest"), got.Get("Sec-Fetch-Mode"), got.Get("Sec-Fetch-Site"))
	}
}

func TestSyncSourceFromBytes(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)

	src := &repository.Source{Name: "Local", URL: "file:///tmp/nao-usado.json", Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}
	resolver := &fakeResolver{}
	syncer := sources.NewSyncer(sourcesRepo, catalogRepo, resolver)

	payload := []byte(`{"name":"Local","downloads":[
		{"title":"Game 001 [FitGirl Repack]","uris":["magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"],"uploadDate":"","fileSize":"1 GB"},
		{"title":"Game 002 [DODI Repack]","uris":["magnet:?xt=urn:btih:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"],"uploadDate":"","fileSize":"2 GB"}
	]}`)
	result, err := syncer.SyncSourceFromBytes(ctx, src.ID, payload)
	if err != nil {
		t.Fatalf("SyncSourceFromBytes: %v", err)
	}
	if result.ItemsCount != 2 || result.Resolved != 2 {
		t.Errorf("resultado = %+v, want 2 itens resolvidos", result)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM source_items WHERE source_id = ?", src.ID); n != 2 {
		t.Errorf("source_items = %d, want 2", n)
	}

	// JSON inválido: erro + last_error gravado, sem persistir itens novos.
	if _, err := syncer.SyncSourceFromBytes(ctx, src.ID, []byte("{invalido")); err == nil {
		t.Fatal("payload inválido deveria retornar erro")
	}
	updated, _ := sourcesRepo.GetByID(ctx, src.ID)
	if updated.LastError == nil || *updated.LastError == "" {
		t.Errorf("last_error deveria estar gravado após payload inválido: %+v", updated)
	}
}

func TestSyncerCacheHitSkipsResolver(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)

	// Cache local pré-populado para "cached game".
	if err := catalogRepo.Upsert(ctx, &repository.CatalogGame{
		SteamAppID: 42, Title: "Cached Game", Slug: "cached-game",
	}); err != nil {
		t.Fatal(err)
	}

	body := `{"name":"F","downloads":[
		{"title":"Cached Game [DODI Repack]","uris":["magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"],"uploadDate":"","fileSize":"1 GB"},
		{"title":"Game 009 [FitGirl Repack]","uris":["magnet:?xt=urn:btih:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"],"uploadDate":"","fileSize":"2 GB"}
	]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	src := &repository.Source{Name: "F", URL: srv.URL, Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}

	resolver := &fakeResolver{}
	syncer := sources.NewSyncer(sourcesRepo, catalogRepo, resolver)
	result, err := syncer.SyncSource(ctx, src)
	if err != nil {
		t.Fatalf("SyncSource: %v", err)
	}
	if result.CacheHits != 1 || result.Resolved != 1 {
		t.Errorf("resultado = %+v, want 1 cache hit + 1 resolvido", result)
	}
	for _, batch := range resolver.batches {
		for _, title := range batch {
			if title == "cached game" {
				t.Errorf("título em cache NÃO deveria ir ao resolver: %v", batch)
			}
		}
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM source_items WHERE steam_app_id = 42"); n != 1 {
		t.Errorf("item do cache deveria estar vinculado ao appID 42, count=%d", n)
	}
}

func TestSyncerOfflineResolverKeepsItemsAndMarksError(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)

	srv := hydraServer(t, 3)
	src := &repository.Source{Name: "Fonte", URL: srv.URL, Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}

	resolver := &fakeResolver{err: serverclient.ErrOffline}
	syncer := sources.NewSyncer(sourcesRepo, catalogRepo, resolver)
	result, err := syncer.SyncSource(ctx, src)
	if !errors.Is(err, serverclient.ErrOffline) {
		t.Fatalf("err = %v, want ErrOffline", err)
	}
	if result == nil || result.ItemsCount != 3 {
		t.Fatalf("itens deveriam estar persistidos apesar do offline: %+v", result)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM source_items"); n != 3 {
		t.Errorf("source_items = %d, want 3", n)
	}
	updated, _ := sourcesRepo.GetByID(ctx, src.ID)
	if updated.LastError == nil || *updated.LastError == "" {
		t.Errorf("last_error deveria estar gravado: %+v", updated)
	}

	// Fonte pausada não sincroniza.
	updated.Enabled = false
	if err := sourcesRepo.Update(ctx, updated); err != nil {
		t.Fatal(err)
	}
	if _, err := syncer.SyncSourceByID(ctx, src.ID); err == nil {
		t.Error("fonte pausada deveria recusar sync")
	}
}

// flakyFirstBatchResolver falha apenas no primeiro lote (offline simulado)
// e resolve normalmente os seguintes, para exercitar a resiliência parcial.
type flakyFirstBatchResolver struct {
	mu    sync.Mutex
	calls int
}

func (f *flakyFirstBatchResolver) ResolveTitles(_ context.Context, titles []string) (*serverclient.ResolveResponse, error) {
	f.mu.Lock()
	f.calls++
	call := f.calls
	f.mu.Unlock()
	if call == 1 {
		return nil, serverclient.ErrOffline
	}
	resp := &serverclient.ResolveResponse{Resolved: map[string]serverclient.ResolvedGame{}}
	for _, title := range titles {
		n, _ := strconv.Atoi(title[strings.LastIndex(title, " ")+1:])
		year := int64(2020)
		resp.Resolved[title] = serverclient.ResolvedGame{
			SteamAppID:     int64(2000 + n),
			Title:          title,
			Slug:           strings.ReplaceAll(title, " ", "-"),
			CoverURL:       "https://example.invalid/cover.jpg",
			BannerURL:      "https://example.invalid/banner.jpg",
			Genres:         []string{"RPG"},
			ReleaseYear:    &year,
			SavePathsWin:   []string{`%USERPROFILE%\Saved Games\Game`},
			SavePathsLinux: []string{"~/.local/share/Saves"},
		}
	}
	return resp, nil
}

// Falha no primeiro lote de 50 não aborta o segundo: itens são persistidos,
// o lote bom é resolvido e last_error recebe apenas o resumo da falha.
func TestSyncerPartialBatchFailureContinues(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)

	srv := hydraServer(t, 75)
	src := &repository.Source{Name: "Fonte Teste", URL: srv.URL, Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}

	syncer := sources.NewSyncer(sourcesRepo, catalogRepo, &flakyFirstBatchResolver{})
	result, err := syncer.SyncSource(ctx, src)
	if err == nil {
		t.Fatal("falha parcial deveria retornar erro")
	}
	if !errors.Is(err, serverclient.ErrOffline) {
		t.Errorf("err = %v, want embrulhar ErrOffline", err)
	}
	if !strings.Contains(err.Error(), "resolução parcial") || !strings.Contains(err.Error(), "1 de 2") {
		t.Errorf("erro deveria ser o resumo parcial: %q", err.Error())
	}
	if result == nil || result.ItemsCount != 75 || result.Resolved != 25 || result.Unresolved != 50 || result.ResolverCalls != 2 {
		t.Fatalf("resultado inesperado: %+v", result)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM source_items WHERE steam_app_id IS NOT NULL"); n != 25 {
		t.Errorf("itens vinculados = %d, want 25 (só o segundo lote)", n)
	}
	updated, _ := sourcesRepo.GetByID(ctx, src.ID)
	if updated.LastError == nil || !strings.Contains(*updated.LastError, "resolução parcial") {
		t.Errorf("last_error deveria guardar o resumo: %+v", updated.LastError)
	}
}
