package sources_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
	"github.com/jhonathanscp/mesh-launcher/internal/serverclient"
	"github.com/jhonathanscp/mesh-launcher/internal/sources"
)

// --- fakes ---------------------------------------------------------------------

type recordedEvent struct {
	name string
	ev   sources.SyncEvent
}

type fakeEmitter struct {
	mu     sync.Mutex
	events []recordedEvent
}

func (f *fakeEmitter) Emit(eventName string, data ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ev, _ := data[0].(sources.SyncEvent)
	f.events = append(f.events, recordedEvent{name: eventName, ev: ev})
}

func (f *fakeEmitter) find(name string, match func(sources.SyncEvent) bool) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, rec := range f.events {
		if rec.name == name && (match == nil || match(rec.ev)) {
			return true
		}
	}
	return false
}

type fakeTokens struct {
	access       string
	refreshed    string
	refreshCalls atomic.Int32
}

func (f *fakeTokens) AccessTokenForRequest(context.Context) (string, error) {
	return f.access, nil
}

func (f *fakeTokens) ForceRefreshAccessToken(context.Context) (string, error) {
	f.refreshCalls.Add(1)
	return f.refreshed, nil
}

const hydraOneGame = `{"name":"Fonte X","downloads":[{"title":"Game 001 [FitGirl Repack]",` +
	`"uris":["magnet:?xt=urn:btih:cccccccccccccccccccccccccccccccccccccccc"],"uploadDate":"","fileSize":"1 GB"}]}`

// recordingHydraServer serve Hydra registrando o Authorization recebido.
func recordingHydraServer(t *testing.T, seen *atomic.Value) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Store(r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(hydraOneGame))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSyncerSendsJWTOnlyToServerHost(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)

	var serverAuth, thirdAuth atomic.Value
	serverHost := recordingHydraServer(t, &serverAuth)
	thirdParty := recordingHydraServer(t, &thirdAuth)

	syncer := sources.NewSyncer(sourcesRepo, catalogRepo, &fakeResolver{}).
		WithTokenProvider(&fakeTokens{access: "tok-1", refreshed: "tok-2"})
	syncer.SetServerBaseURL(serverHost.URL)

	mk := func(name, url string) repository.Source {
		src := &repository.Source{Name: name, URL: url, Enabled: true}
		if err := sourcesRepo.Create(ctx, src); err != nil {
			t.Fatal(err)
		}
		return *src
	}
	mirrorSrc := mk("Espelho do servidor", serverHost.URL+"/mirrors/fitgirl.json")
	thirdSrc := mk("Fonte de terceiro", thirdParty.URL+"/fonte.json")

	if _, err := syncer.SyncSource(ctx, &mirrorSrc); err != nil {
		t.Fatalf("sync espelho próprio: %v", err)
	}
	if _, err := syncer.SyncSource(ctx, &thirdSrc); err != nil {
		t.Fatalf("sync terceiro: %v", err)
	}

	if got, _ := serverAuth.Load().(string); got != "Bearer tok-1" {
		t.Errorf("host do servidor recebeu Authorization=%q, want Bearer tok-1", got)
	}
	if got, _ := thirdAuth.Load().(string); got != "" {
		t.Errorf("terceiro recebeu Authorization=%q — JWT nunca deve sair para fora do servidor", got)
	}
}

func TestSyncerMirror401RetriesWithRefreshedToken(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)

	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Authorization"))
		mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer new-token" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"UNAUTHORIZED","message":"expirado"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(hydraOneGame))
	}))
	t.Cleanup(srv.Close)

	tokens := &fakeTokens{access: "old-token", refreshed: "new-token"}
	syncer := sources.NewSyncer(sourcesRepo, catalogRepo, &fakeResolver{}).WithTokenProvider(tokens)
	syncer.SetServerBaseURL(srv.URL)

	src := &repository.Source{Name: "Espelho", URL: srv.URL + "/mirrors/x.json", Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}
	res, err := syncer.SyncSource(ctx, src)
	if err != nil {
		t.Fatalf("SyncSource com retry 401: %v", err)
	}
	if res.ItemsCount != 1 {
		t.Errorf("items_count=%d, want 1", res.ItemsCount)
	}
	if calls := tokens.refreshCalls.Load(); calls != 1 {
		t.Errorf("ForceRefresh chamado %d vezes, want 1", calls)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 || seen[0] != "Bearer old-token" || seen[1] != "Bearer new-token" {
		t.Errorf("Authorization por tentativa = %v, want [old-token new-token]", seen)
	}
}

type blockingResolver struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	calls   atomic.Int32
}

func (b *blockingResolver) ResolveTitles(ctx context.Context, titles []string) (*serverclient.ResolveResponse, error) {
	b.calls.Add(1)
	b.once.Do(func() { close(b.entered) })
	select {
	case <-b.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &serverclient.ResolveResponse{Resolved: map[string]serverclient.ResolvedGame{}, Unresolved: titles}, nil
}

func TestSyncAllSingleFlightAndStatusLifecycle(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)
	resolver := &blockingResolver{entered: make(chan struct{}), release: make(chan struct{})}
	emitter := &fakeEmitter{}

	srv := hydraServer(t, 2)
	src := &repository.Source{Name: "Fonte Bloqueante", URL: srv.URL, Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}

	syncer := sources.NewSyncer(sourcesRepo, catalogRepo, resolver).WithEventEmitter(emitter)

	type outcome struct {
		results []sources.SyncResult
		err     error
	}
	first := make(chan outcome, 1)
	go func() {
		results, err := syncer.SyncAll(ctx)
		first <- outcome{results, err}
	}()

	select {
	case <-resolver.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("primeiro SyncAll não chegou ao resolve")
	}

	st := syncer.Status()
	if !st.Running || !st.SyncingAll || st.TotalSources != 1 {
		t.Fatalf("status durante sync = %+v, want running syncing_all total=1", st)
	}
	if st.PendingTitles != 2 || st.ResolvedTitles != 0 {
		t.Errorf("progresso por título durante o resolve = pending %d resolved %d, want 2/0", st.PendingTitles, st.ResolvedTitles)
	}

	// Sincronizar fonte avulsa durante o SyncAll: recusado na hora.
	if _, err := syncer.SyncSourceByID(ctx, src.ID); !errors.Is(err, sources.ErrSyncAlreadyRunning) {
		t.Errorf("SyncSourceByID concorrente err=%v, want ErrSyncAlreadyRunning", err)
	}

	// Segundo SyncAll: NÃO roda em paralelo — aguarda a mesma execução.
	second := make(chan outcome, 1)
	go func() {
		results, err := syncer.SyncAll(ctx)
		second <- outcome{results, err}
	}()
	select {
	case <-second:
		t.Fatal("segundo SyncAll retornou antes do término da execução em andamento")
	case <-time.After(200 * time.Millisecond):
	}

	close(resolver.release)
	o1 := <-first
	o2 := <-second
	if o1.err != nil || o2.err != nil {
		t.Fatalf("SyncAll errs: %v / %v", o1.err, o2.err)
	}
	if len(o1.results) != 1 || len(o2.results) != 1 || o1.results[0].SourceID != o2.results[0].SourceID {
		t.Errorf("resultados divergentes: %+v vs %+v", o1.results, o2.results)
	}
	if calls := resolver.calls.Load(); calls != 1 {
		t.Errorf("resolver chamado %d vezes, want 1 (single-flight)", calls)
	}

	st = syncer.Status()
	if st.Running {
		t.Errorf("status após término = %+v, want running=false", st)
	}
	if !emitter.find(sources.EventSyncStarted, nil) {
		t.Error("evento sync-started não emitido")
	}
	if !emitter.find(sources.EventSyncFinished, func(ev sources.SyncEvent) bool {
		return ev.SyncingAll && ev.SourceID == "" && ev.Success && ev.CompletedSources == 1 && ev.TotalSources == 1
	}) {
		t.Error("evento sync-finished geral (sucesso) não emitido")
	}
}

func TestSyncSourceFailureAlwaysFinishesStatusAndEvent(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)
	emitter := &fakeEmitter{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	src := &repository.Source{Name: "Fonte Quebrada", URL: srv.URL, Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}

	syncer := sources.NewSyncer(sourcesRepo, catalogRepo, &fakeResolver{}).WithEventEmitter(emitter)
	if _, err := syncer.SyncSource(ctx, src); err == nil {
		t.Fatal("SyncSource contra HTTP 500 deveria falhar")
	}
	if st := syncer.Status(); st.Running {
		t.Errorf("status após erro = %+v, want running=false (spinner nunca pode travar)", st)
	}
	if !emitter.find(sources.EventSyncFinished, func(ev sources.SyncEvent) bool {
		return ev.SourceID == src.ID && !ev.Success && ev.Error != ""
	}) {
		t.Error("evento sync-finished de erro não emitido")
	}

	// E o slot é liberado: uma nova tentativa pode rodar (não fica preso).
	if _, err := syncer.SyncSource(ctx, src); err == nil {
		t.Fatal("segunda tentativa também deveria falhar (servidor 500), mas não com ErrSyncAlreadyRunning")
	} else if errors.Is(err, sources.ErrSyncAlreadyRunning) {
		t.Error("slot não foi liberado após o erro")
	}
}

func TestResolvePendingAuthErrorAbortsImmediately(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)

	srv := hydraServer(t, 60) // 60 títulos → 2 lotes de resolve
	src := &repository.Source{Name: "Fonte Teste", URL: srv.URL, Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}

	resolver := &authFailResolver{}
	syncer := sources.NewSyncer(sourcesRepo, catalogRepo, resolver)
	_, err := syncer.SyncSource(ctx, src)
	if err == nil {
		t.Fatal("sync deveria falhar por sessão inválida")
	}
	if !errors.Is(err, serverclient.ErrUnauthorized) {
		t.Errorf("err=%v, want ErrUnauthorized na cadeia", err)
	}
	if calls := resolver.calls.Load(); calls != 1 {
		t.Errorf("resolver chamado %d vezes, want 1 (aborta após 401, sem insistir nos lotes)", calls)
	}
	if st := syncer.Status(); st.Running {
		t.Errorf("status após aborto por auth = %+v, want running=false", st)
	}
}

func TestResolvePassBudgetStopsAndResumes(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)
	resolver := &fakeResolver{}

	srv := hydraServer(t, 60) // 2 lotes de 50
	src := &repository.Source{Name: "Fonte Teste", URL: srv.URL, Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}

	// Orçamento mínimo: só o primeiro lote roda nesta passada.
	syncer := sources.NewSyncer(sourcesRepo, catalogRepo, resolver).
		WithResolvePassBudget(time.Nanosecond)
	res, err := syncer.SyncSource(ctx, src)
	if err != nil {
		t.Fatalf("sync com orçamento esgotado deveria terminar como sucesso parcial retomável: %v", err)
	}
	if res.ItemsCount != 60 || res.ResolverCalls != 1 {
		t.Fatalf("resultado = %+v, want 60 itens e 1 chamada de resolve", res)
	}
	if res.PendingTitles != 10 {
		t.Errorf("pending_titles = %d, want 10 (segundo lote retomável)", res.PendingTitles)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM source_items WHERE steam_app_id IS NOT NULL"); n != 50 {
		t.Errorf("itens resolvidos após 1ª passada = %d, want 50", n)
	}

	// Próxima sincronização retoma os 10 restantes (sem refazer os 50).
	syncer2 := sources.NewSyncer(sourcesRepo, catalogRepo, resolver)
	res2, err := syncer2.SyncSource(ctx, src)
	if err != nil {
		t.Fatalf("sync retomada: %v", err)
	}
	if res2.PendingTitles != 0 {
		t.Errorf("pending após retomada = %d, want 0", res2.PendingTitles)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM source_items WHERE steam_app_id IS NOT NULL"); n != 60 {
		t.Errorf("itens resolvidos após retomada = %d, want 60", n)
	}
}

// unresolvedResolver responde 200 com tudo não-resolvido (cache negativo).
type unresolvedResolver struct {
	calls atomic.Int32
}

func (u *unresolvedResolver) ResolveTitles(_ context.Context, titles []string) (*serverclient.ResolveResponse, error) {
	u.calls.Add(1)
	return &serverclient.ResolveResponse{Resolved: map[string]serverclient.ResolvedGame{}, Unresolved: titles}, nil
}

func TestResolveNegativeCacheSkipsUnresolvedTitles(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	sourcesRepo := repository.NewSources(db)
	catalogRepo := repository.NewCatalog(db)
	resolver := &unresolvedResolver{}

	srv := hydraServer(t, 3)
	src := &repository.Source{Name: "Fonte Teste", URL: srv.URL, Enabled: true}
	if err := sourcesRepo.Create(ctx, src); err != nil {
		t.Fatal(err)
	}

	syncer := sources.NewSyncer(sourcesRepo, catalogRepo, resolver)
	if _, err := syncer.SyncSource(ctx, src); err != nil {
		t.Fatalf("primeiro sync: %v", err)
	}
	if calls := resolver.calls.Load(); calls != 1 {
		t.Fatalf("resolver após 1º sync = %d chamadas, want 1", calls)
	}

	// Segundo sync (outro processo abriria de novo): títulos sem match já
	// tentados dentro do TTL não são reenviados ao servidor.
	if _, err := syncer.SyncSource(ctx, src); err != nil {
		t.Fatalf("segundo sync: %v", err)
	}
	if calls := resolver.calls.Load(); calls != 1 {
		t.Errorf("resolver após 2º sync = %d chamadas, want 1 (cache negativo local)", calls)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM resolve_attempts"); n != 3 {
		t.Errorf("resolve_attempts = %d, want 3 títulos registrados", n)
	}
}

type authFailResolver struct {
	calls atomic.Int32
}

func (a *authFailResolver) ResolveTitles(context.Context, []string) (*serverclient.ResolveResponse, error) {
	a.calls.Add(1)
	// Espelha o client real: ApiError 401 embrulhado na sentinela de sessão.
	return nil, fmt.Errorf("%w: %w", serverclient.ErrUnauthorized,
		&serverclient.ApiError{StatusCode: 401, Code: "UNAUTHORIZED", Message: "sessão expirada"})
}
