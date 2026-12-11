package sources_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
	"github.com/jhonathanscp/mesh-launcher/internal/serverclient"
	"github.com/jhonathanscp/mesh-launcher/internal/sources"
)

// failFirstResolver falha na primeira chamada e resolve as demais via fakeResolver.
type failFirstResolver struct {
	inner *fakeResolver
	calls atomic.Int32
	err   error
}

func (f *failFirstResolver) ResolveTitles(ctx context.Context, titles []string) (*serverclient.ResolveResponse, error) {
	if f.calls.Add(1) == 1 {
		return nil, f.err
	}
	return f.inner.ResolveTitles(ctx, titles)
}

// Falha no primeiro lote de 50 não pode impedir o segundo lote: os itens
// persistem, o lote seguinte resolve e last_error guarda só o resumo.
func TestSyncerPartialBatchFailureContinues(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)

	sentinel := serverclient.ErrOffline
	resolver := &failFirstResolver{inner: &fakeResolver{}, err: sentinel}

	srv := hydraServer(t, 75) // lotes de 50 + 25
	src := &repository.Source{Name: "F", URL: srv.URL, Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}

	syncer := sources.NewSyncer(sourcesRepo, catalogRepo, resolver)
	result, err := syncer.SyncSource(ctx, src)
	if err == nil {
		t.Fatal("falha parcial deveria retornar erro")
	}
	if !errors.Is(err, sentinel) {
		t.Errorf("err = %v, want errors.Is sentinel (%v)", err, sentinel)
	}
	if !strings.Contains(err.Error(), "falha parcial") || !strings.Contains(err.Error(), "1 de 2") {
		t.Errorf("erro deveria ser o resumo de falha parcial:\n%s", err)
	}
	if result == nil {
		t.Fatal("resultado não deveria ser nil na falha parcial")
	}
	if result.ItemsCount != 75 || result.Resolved != 25 || result.ResolverCalls != 2 {
		t.Errorf("resultado = %+v, want 75 itens / 25 resolvidos / 2 chamadas", result)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM source_items WHERE source_id = ?", src.ID); n != 75 {
		t.Errorf("source_items = %d, want 75", n)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM source_items WHERE steam_app_id IS NOT NULL"); n != 25 {
		t.Errorf("itens vinculados = %d, want 25 (apenas o segundo lote)", n)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM catalog_cache"); n != 25 {
		t.Errorf("catalog_cache = %d, want 25", n)
	}
	updated, _ := sourcesRepo.GetByID(ctx, src.ID)
	if updated.LastError == nil || !strings.Contains(*updated.LastError, "falha parcial") {
		t.Errorf("last_error deveria guardar o resumo de falha parcial: %+v", updated.LastError)
	}
}
