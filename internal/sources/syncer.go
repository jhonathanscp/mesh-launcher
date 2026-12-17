package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
)

const (
	maxSourceBytes = 50 << 20 // 50 MB
	fetchTimeout   = 30 * time.Second
)

// Eventos de sincronização emitidos pelo Syncer via EventEmitter (a UI só
// consome; o estado autoritativo é consultável via Status()/GetSyncStatus).
const (
	EventSyncStarted  = "sources:sync-started"
	EventSyncProgress = "sources:sync-progress"
	EventSyncFinished = "sources:sync-finished"
)

// ErrSyncAlreadyRunning indica que outra sincronização (geral ou de fonte)
// já está em andamento — o single-flight nunca roda duas em paralelo.
var ErrSyncAlreadyRunning = errors.New("sources: uma sincronização já está em andamento")

// ErrSourceNotModified indica que o servidor respondeu 304 ao
// If-None-Match da fonte: nada a baixar/reprocessar.
var ErrSourceNotModified = errors.New("sources: fonte não modificada (304)")

// EventEmitter é a interface de emissão injetada por app.go (internal/
// nunca importa o runtime do Wails diretamente).
type EventEmitter interface {
	Emit(eventName string, data ...any)
}

// TokenProvider fornece o JWT do mesh-server SOMENTE para downloads cujo
// host coincide com o servidor configurado (nunca para fontes de terceiros).
type TokenProvider interface {
	AccessTokenForRequest(ctx context.Context) (string, error)
	ForceRefreshAccessToken(ctx context.Context) (string, error)
}

// SyncEvent é o payload dos eventos sources:sync-*.
type SyncEvent struct {
	SourceID         string `json:"source_id"`
	SourceName       string `json:"source_name"`
	SyncingAll       bool   `json:"syncing_all"`
	Phase            string `json:"phase"` // downloading|resolving|finished
	Success          bool   `json:"success"`
	ItemsCount       int    `json:"items_count"`
	Resolved         int    `json:"resolved"`
	CacheHits        int    `json:"cache_hits"`
	Unresolved       int    `json:"unresolved"`
	CompletedSources int    `json:"completed_sources"`
	TotalSources     int    `json:"total_sources"`
	PendingTitles    int    `json:"pending_titles,omitempty"`
	ResolvedTitles   int    `json:"resolved_titles,omitempty"`
	Error            string `json:"error,omitempty"`
}

// SyncStatus é o estado autoritativo da sincronização, consultável via
// binding GetSyncStatus mesmo se a UI trocou de aba no meio do processo.
type SyncStatus struct {
	Running           bool   `json:"running"`
	SyncingAll        bool   `json:"syncing_all"`
	CurrentSourceID   string `json:"current_source_id"`
	CurrentSourceName string `json:"current_source_name"`
	Phase             string `json:"phase"`
	CompletedSources  int    `json:"completed_sources"`
	TotalSources      int    `json:"total_sources"`
	ItemsCount        int    `json:"items_count"`
	Resolved          int    `json:"resolved"`
	Unresolved        int    `json:"unresolved"`
	// PendingTitles/ResolvedTitles: progresso da resolução da fonte atual
	// (títulos restantes / já resolvidos nesta passada), para a UI mostrar
	// contagem real em vez de um spinner sem fim aparente.
	PendingTitles  int    `json:"pending_titles"`
	ResolvedTitles int    `json:"resolved_titles"`
	LastError      string `json:"last_error,omitempty"`
	StartedAt      string `json:"started_at,omitempty"`
	FinishedAt     string `json:"finished_at,omitempty"`
}

// SyncResult resume uma sincronização de fonte.
type SyncResult struct {
	SourceID      string `json:"source_id"`
	ItemsCount    int    `json:"items_count"`
	CacheHits     int    `json:"cache_hits"`
	Resolved      int    `json:"resolved"`
	Unresolved    int    `json:"unresolved"`
	ResolverCalls int    `json:"resolver_calls"`
	SyncedAt      string `json:"synced_at"`
	// PendingTitles: títulos distintos sem correspondência no catálogo
	// local nesta passada (ficam com app_id NULL, sem bloquear a sync).
	PendingTitles int `json:"pending_titles"`
}

// Syncer baixa fontes Hydra, persiste os itens localmente e resolve títulos
// inéditos no mesh-server em lotes de até 50. Apenas títulos sanitizados
// saem da máquina — nunca URLs de fonte ou magnet links.
type Syncer struct {
	sources    *repository.SourcesRepository
	catalog    *repository.CatalogRepository
	httpClient *http.Client // tentativa 1 (navegador/HTTP2)
	// utlsClient é o override da tentativa 2 usado em testes;
	// em produção fica nil e o cliente utls real é montado sob demanda.
	utlsClient *http.Client

	emitter EventEmitter
	tokens  TokenProvider
	// serverBaseURL é o host do mesh-server; só URLs nesse host recebem JWT.
	serverBaseURL string

	// Estado da sincronização em andamento (single-flight + Status()).
	mu               sync.Mutex
	running          bool
	runKind          string // "one" | "all"
	done             chan struct{}
	currentID        string
	currentName      string
	phase            string
	completedSources int
	totalSources     int
	lastItems        int
	lastResolved     int
	lastUnresolved   int
	pendingTitles    int
	resolvedTitles   int
	lastError        string
	startedAt        time.Time
	finishedAt       time.Time
	lastAllResults   []SyncResult
	lastAllErr       error
}

// NewSyncer cria o sincronizador Catalog-First: o matching título→jogo é
// 100% local contra o catalog_cache (zero chamadas a /catalog/resolve).
func NewSyncer(sources *repository.SourcesRepository, catalog *repository.CatalogRepository) *Syncer {
	return &Syncer{
		sources:    sources,
		catalog:    catalog,
		httpClient: newBrowserHTTPClient(),
	}
}

func NewSyncerWithHTTPClient(sources *repository.SourcesRepository, catalog *repository.CatalogRepository, hc *http.Client) *Syncer {
	s := NewSyncer(sources, catalog)
	if hc != nil {
		s.httpClient = hc
	}
	return s
}

// WithEventEmitter injeta o emissor de eventos (app.go) e retorna o Syncer.
func (s *Syncer) WithEventEmitter(emitter EventEmitter) *Syncer {
	s.emitter = emitter
	return s
}

// WithTokenProvider injeta o provedor de JWT do mesh-server (serverclient).
func (s *Syncer) WithTokenProvider(tokens TokenProvider) *Syncer {
	s.tokens = tokens
	return s
}

// SetServerBaseURL define o host do mesh-server cujas URLs recebem JWT.
func (s *Syncer) SetServerBaseURL(baseURL string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.serverBaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
}

func (s *Syncer) serverBaseURLValue() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.serverBaseURL
}

// Status devolve o estado corrente da sincronização (running=false quando
// ocioso, inclusive logo após qualquer término — sucesso ou erro).
func (s *Syncer) Status() SyncStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := SyncStatus{
		Running:           s.running,
		SyncingAll:        s.running && s.runKind == "all",
		CurrentSourceID:   s.currentID,
		CurrentSourceName: s.currentName,
		Phase:             s.phase,
		CompletedSources:  s.completedSources,
		TotalSources:      s.totalSources,
		ItemsCount:        s.lastItems,
		Resolved:          s.lastResolved,
		Unresolved:        s.lastUnresolved,
		PendingTitles:     s.pendingTitles,
		ResolvedTitles:    s.resolvedTitles,
		LastError:         s.lastError,
	}
	if !s.startedAt.IsZero() {
		st.StartedAt = s.startedAt.UTC().Format(time.RFC3339)
	}
	if !s.finishedAt.IsZero() {
		st.FinishedAt = s.finishedAt.UTC().Format(time.RFC3339)
	}
	return st
}

// WaitForIdle aguarda o fim da sincronização em andamento (se houver).
func (s *Syncer) WaitForIdle(ctx context.Context) error {
	for {
		s.mu.Lock()
		if !s.running {
			s.mu.Unlock()
			return nil
		}
		done := s.done
		s.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (s *Syncer) emit(eventName string, ev SyncEvent) {
	if s.emitter != nil {
		s.emitter.Emit(eventName, ev)
	}
}

// tryStartRun tenta assumir o slot único de sincronização. Retorna o canal
// de conclusão e started=false se outra execução já está em andamento.
func (s *Syncer) tryStartRun(kind, sourceID, sourceName string, total int) (chan struct{}, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return s.done, false
	}
	s.running = true
	s.runKind = kind
	s.done = make(chan struct{})
	s.currentID = sourceID
	s.currentName = sourceName
	s.phase = "downloading"
	s.completedSources = 0
	s.totalSources = total
	s.lastItems, s.lastResolved, s.lastUnresolved = 0, 0, 0
	s.pendingTitles, s.resolvedTitles = 0, 0
	s.lastError = ""
	s.startedAt = time.Now().UTC()
	s.finishedAt = time.Time{}
	s.lastAllResults, s.lastAllErr = nil, nil
	return s.done, true
}

// finishRun encerra o slot único SEMPRE (chamar via defer nos caminhos
// públicos): libera o canal dos participantes, persiste o cache do SyncAll e,
// para execuções gerais, emite sources:sync-finished.
func (s *Syncer) finishRun(results []SyncResult, err error) {
	s.mu.Lock()
	kind := s.runKind
	done := s.done
	s.running = false
	s.finishedAt = time.Now().UTC()
	if err != nil {
		s.lastError = truncateErrorText(err.Error(), 500)
	}
	completed, total := s.completedSources, s.totalSources
	if kind == "all" {
		s.lastAllResults = append([]SyncResult(nil), results...)
		s.lastAllErr = err
	}
	s.mu.Unlock()
	if done != nil {
		close(done)
	}
	if kind == "all" {
		ev := SyncEvent{
			SyncingAll: true, Phase: "finished", Success: err == nil,
			CompletedSources: completed, TotalSources: total,
		}
		if err != nil {
			ev.Error = err.Error()
		}
		s.emit(EventSyncFinished, ev)
	}
}

func (s *Syncer) setCurrent(id, name, phase string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.currentID, s.currentName, s.phase = id, name, phase
}

func (s *Syncer) setPhase(phase string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.phase = phase
}

func (s *Syncer) incCompleted() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.completedSources++
}

// noteResolveProgress atualiza o progresso por título da passada atual.
func (s *Syncer) noteResolveProgress(pendingRemaining, resolved int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendingTitles = pendingRemaining
	s.resolvedTitles = resolved
}

func (s *Syncer) noteResult(res *SyncResult) {
	if res == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastItems += res.ItemsCount
	s.lastResolved += res.Resolved
	s.lastUnresolved += res.Unresolved
}

func (s *Syncer) currentEvent(phase string) SyncEvent {
	st := s.Status()
	return SyncEvent{
		SourceID: st.CurrentSourceID, SourceName: st.CurrentSourceName,
		SyncingAll: st.SyncingAll, Phase: phase,
		CompletedSources: st.CompletedSources, TotalSources: st.TotalSources,
	}
}

// SyncSourceByID carrega a fonte pelo ID e a sincroniza.
func (s *Syncer) SyncSourceByID(ctx context.Context, sourceID string) (*SyncResult, error) {
	src, err := s.sources.GetByID(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	return s.SyncSource(ctx, src)
}

// SyncSource baixa, persiste e resolve uma fonte (slot único: se outra
// sincronização está em andamento, retorna ErrSyncAlreadyRunning).
func (s *Syncer) SyncSource(ctx context.Context, src *repository.Source) (*SyncResult, error) {
	if !src.Enabled {
		return nil, fmt.Errorf("sources: fonte %q está pausada", src.ID)
	}
	_, started := s.tryStartRun("one", src.ID, src.Name, 1)
	if !started {
		return nil, ErrSyncAlreadyRunning
	}
	res, err := s.syncOne(ctx, src, false)
	s.finishRun(nil, err)
	return res, err
}

// syncOne executa UMA fonte assumindo que o slot já foi adquirido pelo
// chamador. Emite sources:sync-started/finished (com defer — o estado de
// "sincronizando" termina sempre, sucesso ou erro) e mantém Status() fiel.
func (s *Syncer) syncOne(ctx context.Context, src *repository.Source, syncingAll bool) (res *SyncResult, err error) {
	s.setCurrent(src.ID, src.Name, "downloading")
	started := s.currentEvent("downloading")
	started.SyncingAll = syncingAll || started.SyncingAll
	s.emit(EventSyncStarted, started)
	defer func() {
		s.incCompleted()
		ev := s.currentEvent("finished")
		ev.SyncingAll = syncingAll
		ev.Success = err == nil
		if res != nil {
			ev.ItemsCount = res.ItemsCount
			ev.Resolved = res.Resolved
			ev.CacheHits = res.CacheHits
			ev.Unresolved = res.Unresolved
			s.noteResult(res)
		}
		if err != nil {
			ev.Error = err.Error()
		}
		s.emit(EventSyncFinished, ev)
	}()

	var data []byte
	var respETag, respLastMod string
	if isFileURL(src.URL) {
		// Fonte importada de arquivo local: relê do disco (sem rede).
		data, err = readLocalSourceFile(src.URL)
	} else {
		data, respETag, respLastMod, err = s.fetchSourceBytes(ctx, src.URL, src.ETag)
	}
	if errors.Is(err, ErrSourceNotModified) {
		// 304: fonte inalterada no servidor — sucesso sem baixar nada,
		// apenas atualizando last_synced_at.
		now := time.Now().UTC().Format(time.RFC3339)
		if merr := s.sources.MarkSourceSynced(ctx, src.ID, now); merr != nil {
			return nil, merr
		}
		res = &SyncResult{SourceID: src.ID, ItemsCount: src.ItemsCount, SyncedAt: now}
		return res, nil
	}
	if err != nil {
		s.markError(ctx, src.ID, err)
		return nil, err
	}
	var parsed *ParsedSource
	parsed, err = parseHydraBytes(data)
	if err != nil {
		s.markError(ctx, src.ID, err)
		return nil, err
	}
	res, err = s.persistAndMatch(ctx, src, parsed)
	if err == nil && (respETag != "" || respLastMod != "") {
		_ = s.sources.SetSourceETag(ctx, src.ID, respETag, respLastMod)
	}
	return res, err
}

// SyncSourceFromBytes sincroniza a partir de um payload já em memória
// (ex.: arquivo JSON importado localmente), reutilizando a mesma
// transação SQLite e a resolução em lotes de 50 títulos. Aguarda uma
// sincronização em andamento terminar antes de assumir o slot (ação
// síncrona iniciada pelo usuário, ex.: importar arquivo).
func (s *Syncer) SyncSourceFromBytes(ctx context.Context, sourceID string, payload []byte) (res *SyncResult, err error) {
	src, err := s.sources.GetByID(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	if !src.Enabled {
		return nil, fmt.Errorf("sources: fonte %q está pausada", src.ID)
	}
	parsed, err := parseHydraBytes(payload)
	if err != nil {
		s.markError(ctx, src.ID, err)
		return nil, err
	}
	for {
		if werr := s.WaitForIdle(ctx); werr != nil {
			return nil, werr
		}
		if _, started := s.tryStartRun("one", src.ID, src.Name, 1); started {
			break
		}
	}
	defer func() { s.finishRun(nil, err) }()
	s.setCurrent(src.ID, src.Name, "matching")
	ev := s.currentEvent("matching")
	s.emit(EventSyncStarted, ev)
	defer func() {
		s.incCompleted()
		fin := s.currentEvent("finished")
		fin.Success = err == nil
		if res != nil {
			fin.ItemsCount, fin.Resolved, fin.CacheHits, fin.Unresolved = res.ItemsCount, res.Resolved, res.CacheHits, res.Unresolved
			s.noteResult(res)
		}
		if err != nil {
			fin.Error = err.Error()
		}
		s.emit(EventSyncFinished, fin)
	}()
	res, err = s.persistAndMatch(ctx, src, parsed)
	return res, err
}

// persistAndMatch grava os itens em uma transação e vincula cada título ao
// catálogo local em memória (matching 100% local, sem rede).
func (s *Syncer) persistAndMatch(ctx context.Context, src *repository.Source, parsed *ParsedSource) (*SyncResult, error) {
	items := make([]repository.SourceItem, 0, len(parsed.Downloads))
	for _, d := range parsed.Downloads {
		normalized := NormalizeTitle(d.Title)
		if normalized == "" {
			continue
		}
		urisJSON, err := json.Marshal(d.AllURIs())
		if err != nil {
			return nil, err
		}
		items = append(items, repository.SourceItem{
			RawTitle:        d.Title,
			NormalizedTitle: normalized,
			URIsJSON:        string(urisJSON),
			FileSize:        d.FileSize,
			UploadDate:      d.UploadDate,
		})
	}

	syncedAt := time.Now().UTC().Format(time.RFC3339)
	if err := s.sources.SyncItems(ctx, src.ID, items, syncedAt); err != nil {
		s.markError(ctx, src.ID, err)
		return nil, err
	}
	if parsed.Name != "" && !strings.EqualFold(src.Name, parsed.Name) && isHostnameSourceName(src.Name, src.URL) {
		if latest, gerr := s.sources.GetByID(ctx, src.ID); gerr == nil {
			latest.Name = parsed.Name
			if uerr := s.sources.Update(ctx, latest); uerr == nil {
				src.Name = parsed.Name
			}
		}
	}

	result := &SyncResult{SourceID: src.ID, ItemsCount: len(items), SyncedAt: syncedAt}
	s.setPhase("matching")

	// Matching em camadas 100% local contra o catalog_cache (matcher.go):
	// itens sem correspondência ficam com app_id NULL e nunca bloqueiam
	// a sync.
	matcher, err := s.buildMatcher(ctx)
	if err != nil {
		s.markError(ctx, src.ID, err)
		return result, err
	}
	type pendingLink struct {
		rawTitle string
		appID    int64
	}
	var links []pendingLink
	matched := map[string]bool{}
	distinct := map[string]bool{}
	for _, it := range items {
		distinct[it.NormalizedTitle] = true
		if appID := matcher.Match(it.RawTitle); appID > 0 {
			links = append(links, pendingLink{rawTitle: it.RawTitle, appID: appID})
			matched[it.NormalizedTitle] = true
		}
	}
	s.noteResolveProgress(len(distinct)-len(matched), len(matched))
	for _, link := range links {
		if _, err := s.sources.SetAppIDByRawTitle(ctx, src.ID, link.rawTitle, link.appID); err != nil {
			s.markError(ctx, src.ID, err)
			return result, err
		}
	}
	result.Resolved = len(matched)
	result.PendingTitles = len(distinct) - len(matched)
	result.Unresolved = result.PendingTitles
	ev := s.currentEvent("matching")
	ev.PendingTitles = result.PendingTitles
	ev.ResolvedTitles = result.Resolved
	s.emit(EventSyncProgress, ev)
	return result, nil
}

// buildMatcher monta o CatalogMatcher em camadas a partir do catálogo
// local (com popularidade para desempate).
func (s *Syncer) buildMatcher(ctx context.Context) (*CatalogMatcher, error) {
	rows, err := s.catalog.ListCatalogTitleRows(ctx)
	if err != nil {
		return nil, err
	}
	return NewCatalogMatcher(rows), nil
}

// EnsureMatcherVersion executa o re-matching completo quando a
// MatcherVersion em catalog_meta está atrás da atual: reavalia TODOS os
// source_items pelo título bruto salvo (renovando normalized_title pela
// nova limpeza), vincula os que casarem em uma única transação e grava a
// nova versão. Roda no startup/fluxos de rematch mesmo com fontes em 304.
// Retorna quantos itens foram vinculados nesta passada.
func (s *Syncer) EnsureMatcherVersion(ctx context.Context) (int, error) {
	savedVersion := 0
	if saved, found, err := s.catalog.GetCatalogMeta(ctx, matcherVersionMetaKey); err == nil && found {
		if v, perr := strconv.Atoi(strings.TrimSpace(saved)); perr == nil {
			savedVersion = v
		}
	}
	if savedVersion >= MatcherVersion {
		return 0, nil
	}
	matcher, err := s.buildMatcher(ctx)
	if err != nil {
		return 0, err
	}
	items, err := s.sources.ListAllSourceItems(ctx)
	if err != nil {
		return 0, err
	}
	updates := make([]repository.RematchUpdate, 0, len(items))
	linked := 0
	for i := range items {
		it := &items[i]
		upd := repository.RematchUpdate{
			ID:              it.ID,
			NormalizedTitle: NormalizeTitle(it.RawTitle),
		}
		if it.SteamAppID == nil {
			if appID := matcher.Match(it.RawTitle); appID > 0 {
				v := appID
				upd.AppID = &v
				linked++
			}
		}
		updates = append(updates, upd)
	}
	if err := s.sources.ApplyRematch(ctx, updates); err != nil {
		return 0, err
	}
	if err := s.catalog.SetCatalogMeta(ctx, matcherVersionMetaKey, FormatMatcherVersion()); err != nil {
		return linked, err
	}
	return linked, nil
}

// RematchUnlinked religa source_items com app_id NULL aos jogos do
// catálogo. Primeiro aplica o upgrade de MatcherVersion (re-matching
// completo, inclusive quando as fontes responderam 304); sem upgrade,
// tenta vincular os pendentes com o matcher atual. Nunca chama a rede.
func (s *Syncer) RematchUnlinked(ctx context.Context) (int, error) {
	if linked, err := s.EnsureMatcherVersion(ctx); err != nil {
		return 0, err
	} else if linked > 0 {
		return linked, nil
	}
	matcher, err := s.buildMatcher(ctx)
	if err != nil {
		return 0, err
	}
	items, err := s.sources.ListAllSourceItems(ctx)
	if err != nil {
		return 0, err
	}
	var updates []repository.RematchUpdate
	linked := 0
	for i := range items {
		it := &items[i]
		if it.SteamAppID != nil {
			continue
		}
		if appID := matcher.Match(it.RawTitle); appID > 0 {
			v := appID
			updates = append(updates, repository.RematchUpdate{
				ID: it.ID, NormalizedTitle: NormalizeTitle(it.RawTitle), AppID: &v,
			})
			linked++
		}
	}
	if err := s.sources.ApplyRematch(ctx, updates); err != nil {
		return linked, err
	}
	return linked, nil
}

// SyncAll sincroniza todas as fontes habilitadas, continuando após falhas.
// Single-flight: se um SyncAll já está em andamento, o chamador aguarda a
// MESMA execução e recebe seus resultados (nunca roda em paralelo); se uma
// sincronização individual está em andamento, retorna ErrSyncAlreadyRunning.
func (s *Syncer) SyncAll(ctx context.Context) (results []SyncResult, err error) {
	var enabled []repository.Source
	for {
		s.mu.Lock()
		if s.running {
			kind, done := s.runKind, s.done
			s.mu.Unlock()
			if kind != "all" {
				return nil, ErrSyncAlreadyRunning
			}
			select {
			case <-done:
				s.mu.Lock()
				cached := append([]SyncResult(nil), s.lastAllResults...)
				cachedErr := s.lastAllErr
				s.mu.Unlock()
				if cached == nil {
					cached = []SyncResult{}
				}
				return cached, cachedErr
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		s.mu.Unlock()

		all, lerr := s.sources.List(ctx)
		if lerr != nil {
			return nil, lerr
		}
		enabled = enabled[:0]
		for i := range all {
			if all[i].Enabled {
				enabled = append(enabled, all[i])
			}
		}
		if _, started := s.tryStartRun("all", "", "", len(enabled)); started {
			break
		}
		// Perdeu a corrida para outra goroutine: volta ao loop e junta-se a ela.
	}

	results = []SyncResult{}
	defer func() { s.finishRun(results, err) }()
	var errs []error
	for i := range enabled {
		res, serr := s.syncOne(ctx, &enabled[i], true)
		if res != nil {
			results = append(results, *res)
		}
		if serr != nil {
			errs = append(errs, fmt.Errorf("fonte %q (%s): %w", enabled[i].Name, enabled[i].URL, serr))
		}
	}
	// Upgrade do matcher: re-matching completo dos itens já persistidos
	// (cobre fontes que responderam 304 e não passaram pelo match novo).
	if _, merr := s.EnsureMatcherVersion(ctx); merr != nil {
		errs = append(errs, fmt.Errorf("re-matching por versão do matcher: %w", merr))
	}
	err = errors.Join(errs...)
	return results, err
}

func (s *Syncer) markError(ctx context.Context, sourceID string, err error) {
	// Contexto novo e curto: o erro original pode vir de um ctx cancelado.
	bg, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.sources.MarkSyncError(bg, sourceID, err.Error())
}

// fetchMeta preserva os cabeçalhos relevantes de uma tentativa HTTP
// malsucedida para classificação do erro (Cloudflare) e diagnóstico.
// Antes, doFetch descartava corpo e cabeçalhos, restando apenas o
// status — o que escondia o Managed Challenge por trás de um "HTTP 403".
type fetchMeta struct {
	cfMitigated   string
	cfRay         string
	contentType   string
	challengeBody bool // corpo contém a página de desafio (_cf_chl_opt / "Just a moment...")
}

func (m fetchMeta) isCloudflareChallenge() bool {
	return m.challengeBody || strings.EqualFold(strings.TrimSpace(m.cfMitigated), "challenge")
}

// describe devolve "Cf-Mitigated: …; CF-Ray: …; Content-Type: …" apenas
// com os campos presentes, para compor a mensagem em PT-BR do last_error.
func (m fetchMeta) describe() string {
	var parts []string
	if m.cfMitigated != "" {
		parts = append(parts, "Cf-Mitigated: "+m.cfMitigated)
	}
	if m.cfRay != "" {
		parts = append(parts, "CF-Ray: "+m.cfRay)
	}
	if m.contentType != "" {
		parts = append(parts, "Content-Type: "+m.contentType)
	}
	return strings.Join(parts, "; ")
}

// cloudflareChallengeError monta a mensagem clara exibida ao usuário
// (coluna last_error) quando a fonte está atrás de Managed Challenge.
func cloudflareChallengeError(rawURL string, status int, meta fetchMeta) error {
	if desc := meta.describe(); desc != "" {
		return fmt.Errorf("sources: fonte %s respondeu HTTP %d — Cloudflare exigiu verificação (Managed Challenge; %s). Conclua a verificação no navegador ou importe o JSON localmente", rawURL, status, desc)
	}
	return fmt.Errorf("sources: fonte %s respondeu HTTP %d — Cloudflare exigiu verificação (Managed Challenge). Conclua a verificação no navegador ou importe o JSON localmente", rawURL, status)
}

// fetchSourceBytes baixa o JSON da fonte respeitando timeout de 30s e o
// limite de 50 MB. Tentativa 1: HTTP/2 com headers de navegador. Se a
// fonte HTTPS responder 403 (Cloudflare bloqueando o fingerprint/TLS),
// tenta automaticamente o fallback com fingerprint Chrome via utls.
// Se ambas as tentativas caírem em Managed Challenge, devolve erro
// classificado preservando Cf-Mitigated/CF-Ray/Content-Type.
// Quando etag != "", envia If-None-Match: um 304 vira
// ErrSourceNotModified. Em 200, devolve os ETag/Last-Modified da
// resposta para persistência local.
func (s *Syncer) fetchSourceBytes(ctx context.Context, rawURL string, etag string) ([]byte, string, string, error) {
	client := s.httpClient
	if client == nil {
		client = newBrowserHTTPClient()
	}

	// JWT do mesh-server SOMENTE quando a URL pertence ao próprio servidor
	// (espelhos /mirrors/{slug}.json privados). Fontes manuais de terceiros
	// nunca recebem o token.
	var token string
	useAuth := s.tokens != nil && s.isServerURL(rawURL)
	if useAuth {
		tok, terr := s.tokens.AccessTokenForRequest(ctx)
		if terr != nil {
			return nil, "", "", terr
		}
		token = tok
	}

	attemptCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	data, status, meta, respETag, respLastMod, err := s.doFetch(attemptCtx, client, rawURL, token, etag)
	cancel()
	if err == nil && status == http.StatusOK {
		return data, respETag, respLastMod, nil
	}
	if err == nil && status == http.StatusNotModified {
		return nil, "", "", ErrSourceNotModified
	}

	if status == http.StatusUnauthorized && useAuth {
		// Token expirado/revogado no download do espelho: refresh único e
		// nova tentativa com o access token renovado.
		newTok, rerr := s.tokens.ForceRefreshAccessToken(ctx)
		if rerr != nil {
			return nil, "", "", rerr
		}
		token = newTok
		retryCtx, rcancel := context.WithTimeout(ctx, fetchTimeout)
		data, status, meta, respETag, respLastMod, err = s.doFetch(retryCtx, client, rawURL, token, etag)
		rcancel()
		if err == nil && status == http.StatusOK {
			return data, respETag, respLastMod, nil
		}
		if err == nil && status == http.StatusNotModified {
			return nil, "", "", ErrSourceNotModified
		}
	}

	if status == http.StatusForbidden && isHTTPSURL(rawURL) {
		fallback, ferr := s.fallbackClient()
		if ferr == nil {
			fctx, fcancel := context.WithTimeout(ctx, fetchTimeout)
			fdata, fstatus, fmeta, fetag, flastmod, ferr2 := s.doFetch(fctx, fallback, rawURL, token, etag)
			fcancel()
			if ferr2 == nil && fstatus == http.StatusOK {
				return fdata, fetag, flastmod, nil
			}
			if ferr2 == nil && fstatus == http.StatusNotModified {
				return nil, "", "", ErrSourceNotModified
			}
			if ferr2 != nil {
				if meta.isCloudflareChallenge() {
					return nil, "", "", fmt.Errorf("%w (fallback utls falhou: %v)", cloudflareChallengeError(rawURL, status, meta), ferr2)
				}
				return nil, "", "", fmt.Errorf("sources: fonte %s: HTTP 403 na tentativa com navegador e fallback utls falhou: %w", rawURL, ferr2)
			}
			effective := fmeta
			if !effective.isCloudflareChallenge() && meta.isCloudflareChallenge() {
				effective = meta
			}
			if effective.isCloudflareChallenge() {
				return nil, "", "", cloudflareChallengeError(rawURL, fstatus, effective)
			}
			return nil, "", "", fmt.Errorf("sources: fonte %s respondeu HTTP %d na tentativa inicial e no fallback utls", rawURL, fstatus)
		}
		if meta.isCloudflareChallenge() {
			return nil, "", "", fmt.Errorf("%w (fallback utls não pôde ser montado: %v)", cloudflareChallengeError(rawURL, status, meta), ferr)
		}
		return nil, "", "", fmt.Errorf("sources: fonte %s respondeu HTTP 403 e o fallback utls não pôde ser montado: %w", rawURL, ferr)
	}

	if err != nil {
		return nil, "", "", err
	}
	if meta.isCloudflareChallenge() {
		return nil, "", "", cloudflareChallengeError(rawURL, status, meta)
	}
	return nil, "", "", fmt.Errorf("sources: fonte %s respondeu HTTP %d", rawURL, status)
}

func isFileURL(rawURL string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(rawURL)), "file://")
}

// readLocalSourceFile lê uma fonte file:///<caminho> do disco (teto de 50 MB).
func readLocalSourceFile(rawURL string) ([]byte, error) {
	trimmed := strings.TrimSpace(rawURL)
	// Remove o esquema: file:///C:/... → C:/... (Windows) ou
	// file:///home/... → /home/... (Linux, mantém a barra inicial).
	rest := trimmed[len("file://"):]
	if len(rest) >= 3 && rest[0] == '/' && rest[2] == ':' &&
		((rest[1] >= 'A' && rest[1] <= 'Z') || (rest[1] >= 'a' && rest[1] <= 'z')) {
		rest = rest[1:]
	}
	path := filepath.FromSlash(rest)
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("sources: abrir fonte local %s: %w", path, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSourceBytes+1))
	if err != nil {
		return nil, fmt.Errorf("sources: ler fonte local %s: %w", path, err)
	}
	if len(data) > maxSourceBytes {
		return nil, fmt.Errorf("sources: fonte local %s excede o limite de 50 MB", path)
	}
	return data, nil
}

func truncateErrorText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

// isServerURL reports whether rawURL points to the configured mesh-server
// (same scheme + effective host:port). Only then may the JWT be attached.
func (s *Syncer) isServerURL(rawURL string) bool {
	base := s.serverBaseURLValue()
	if strings.TrimSpace(base) == "" {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return false
	}
	b, err := url.Parse(base)
	if err != nil || b.Host == "" {
		return false
	}
	return hostKey(u) == hostKey(b)
}

func hostKey(u *url.URL) string {
	scheme := strings.ToLower(u.Scheme)
	port := u.Port()
	if port == "" {
		switch scheme {
		case "https":
			port = "443"
		case "http":
			port = "80"
		}
	}
	return scheme + "://" + strings.ToLower(u.Hostname()) + ":" + port
}

// isHostnameSourceName detecta nomes auto-derivados do domínio da URL
// (ex.: "mesh.dinolabz.duckdns.org") para permitir autocorreção pelo campo
// "name" do JSON Hydra ou pelo nome configurado no servidor.
func isHostnameSourceName(name, rawURL string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return true
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	normName := strings.TrimPrefix(strings.ToLower(trimmed), "www.")
	return host != "" && normName == host
}

func isHTTPSURL(rawURL string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(rawURL)), "https://")
}

// fallbackClient devolve o cliente da tentativa 2: o override injetado
// (testes) ou um cliente utls Chrome real montado sob demanda.
func (s *Syncer) fallbackClient() (*http.Client, error) {
	if s.utlsClient != nil {
		return s.utlsClient, nil
	}
	return newUTLSHTTPClient()
}

// doFetch executa um GET com headers de navegador. Em HTTP != 200 devolve
// (nil, status, meta, nil) preservando Cf-Mitigated/CF-Ray/Content-Type e
// a detecção da página de desafio no corpo; em 200 devolve os bytes
// (respeitando o teto de 50 MB).
func (s *Syncer) doFetch(ctx context.Context, client *http.Client, rawURL string, token string, etag string) ([]byte, int, fetchMeta, string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, fetchMeta{}, "", "", err
	}
	applyBrowserHeaders(req)
	if token != "" {
		// Apenas chamado com token para URLs do próprio mesh-server
		// (ver isServerURL em fetchSourceBytes).
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}

	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, 0, fetchMeta{}, "", "", ctx.Err()
		}
		// Trunca o texto do erro de transporte: falhas de parse despejam
		// frames crus na mensagem (ex.: "malformed HTTP response \x00\x00…"),
		// o que polui a UI. O log completo continua no launcher.log.
		return nil, 0, fetchMeta{}, "", "", fmt.Errorf("sources: baixar fonte %s: %s", rawURL, truncateErrorText(err.Error(), 280))
	}
	defer resp.Body.Close()

	meta := fetchMeta{
		cfMitigated: resp.Header.Get("Cf-Mitigated"),
		cfRay:       resp.Header.Get("CF-RAY"),
		contentType: resp.Header.Get("Content-Type"),
	}
	respETag := resp.Header.Get("ETag")
	respLastMod := resp.Header.Get("Last-Modified")

	if resp.StatusCode != http.StatusOK {
		// Lê um trecho do corpo apenas para detectar a página de desafio
		// ("Just a moment..." / _cf_chl_opt) quando o cabeçalho Cf-Mitigated
		// não vem presente; nada disso é persistido como item de fonte.
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if strings.Contains(string(snippet), "_cf_chl_opt") || strings.Contains(string(snippet), "Just a moment...") {
			meta.challengeBody = true
		}
		return nil, resp.StatusCode, meta, respETag, respLastMod, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSourceBytes+1))
	if err != nil {
		return nil, resp.StatusCode, meta, respETag, respLastMod, fmt.Errorf("sources: ler fonte %s: %w", rawURL, err)
	}
	if len(data) > maxSourceBytes {
		return nil, resp.StatusCode, meta, respETag, respLastMod, fmt.Errorf("sources: fonte %s excede o limite de 50 MB", rawURL)
	}
	return data, resp.StatusCode, meta, respETag, respLastMod, nil
}
