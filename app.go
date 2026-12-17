package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	goruntime "runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"fyne.io/systray"
	"github.com/jhonathanscp/mesh-launcher/internal/config"
	"github.com/jhonathanscp/mesh-launcher/internal/database"
	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
	"github.com/jhonathanscp/mesh-launcher/internal/downloader"
	"github.com/jhonathanscp/mesh-launcher/internal/runner"
	"github.com/jhonathanscp/mesh-launcher/internal/savesync"
	"github.com/jhonathanscp/mesh-launcher/internal/serverclient"
	"github.com/jhonathanscp/mesh-launcher/internal/sources"
	"github.com/jhonathanscp/mesh-launcher/internal/sysmem"
	"github.com/jhonathanscp/mesh-launcher/internal/updater"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App é a struct exposta como bindings Wails ao frontend React.
// Somente este arquivo (fora de internal/) usa o runtime do Wails.
type App struct {
	ctx    context.Context
	config *config.Manager
	db     *sql.DB
	client *serverclient.Client

	sources   *repository.SourcesRepository
	catalog   *repository.CatalogRepository
	downloads *repository.DownloadsRepository
	library   *repository.LibraryRepository

	syncer          *sources.Syncer
	torrentProvider downloader.DownloadProvider
	gameRunner      *runner.Runner
	saveSyncer      *savesync.Syncer
	updaterMgr      *updater.Manager
	instLock        *instanceLock

	// catalogMu serializa as sincronizações incrementais do catálogo
	// (startup/login/SyncAllSources compartilham a mesma execução).
	catalogMu sync.Mutex

	// Rota corrente reportada pelo frontend (para descarregar/restaurar a UI).
	routeMu       sync.Mutex
	currentURL    string
	currentView   string
	uiUnloaded    bool
	trayTrimTimer *time.Timer

	shutdownOnce sync.Once
}

// NewApp cria o App. O ciclo de vida completo (config, banco, cliente HTTP,
// sincronizador de fontes e motor de downloads) acontece em startup.
func NewApp() *App {
	return &App{}
}

// SetInstanceLock associa o lock de instância única para liberação limpa no QuitApp.
func (a *App) SetInstanceLock(lock *instanceLock) {
	a.instLock = lock
}

// eventEmitter adapta runtime.EventsEmit à interface consumida por internal/.
// É o único ponto de contato com o runtime do Wails fora deste arquivo.
type eventEmitter struct{ ctx context.Context }

func (e eventEmitter) Emit(eventName string, data ...any) {
	runtime.EventsEmit(e.ctx, eventName, data...)
}

var _ downloader.EventEmitter = eventEmitter{}
var _ sources.EventEmitter = eventEmitter{}

func (a *App) appCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *App) startup(ctx context.Context) {
	// O startup roda em goroutine do frontend Wails: um panic aqui derrubaria
	// o processo (silencioso no binário windowsgui). Recuperamos e logamos
	// em launcher.log; a UI abre degradada em vez de sumir sem deixar rastro.
	defer func() {
		if r := recover(); r != nil {
			log.Printf("PANIC no startup: %v\n%s", r, debug.Stack())
		}
	}()
	a.ctx = ctx

	cfgMgr, err := config.NewManager("")
	if err != nil {
		log.Printf("mesh-launcher: diretório de configuração: %v", err)
		return
	}
	if err := cfgMgr.Load(); err != nil {
		log.Printf("mesh-launcher: carregar configuração: %v", err)
		return
	}
	a.config = cfgMgr
	log.Printf("config carregada: %s (server=%s)", cfgMgr.Path(), cfgMgr.Config().ServerURL)

	dbPath := filepath.Join(cfgMgr.Dir(), "mesh.db")
	db, err := database.Open(dbPath)
	if err != nil {
		log.Printf("mesh-launcher: abrir banco local %s: %v", dbPath, err)
		return
	}
	if err := database.Migrate(db); err != nil {
		db.Close()
		log.Printf("mesh-launcher: migrar banco local: %v", err)
		return
	}
	a.db = db
	log.Printf("banco local pronto: %s", dbPath)

	a.client = serverclient.New(cfgMgr.Config().ServerURL, cfgMgr)

	a.sources = repository.NewSources(db)
	a.catalog = repository.NewCatalog(db)
	a.downloads = repository.NewDownloads(db)
	a.library = repository.NewLibrary(db)

	a.saveSyncer = savesync.NewSyncer(a.library, a.catalog, a.client, eventEmitter{ctx: ctx})
	a.gameRunner = runner.New(a.library, a.client, a.saveSyncer, eventEmitter{ctx: ctx})
	a.gameRunner.OnStart = func(_ int64) {
		if ctrl, ok := a.torrentProvider.(downloader.GamePauseController); ok && a.torrentProvider != nil {
			_ = ctrl.PauseAllForGame(a.appCtx())
		}
		a.HideToTray()
	}
	a.gameRunner.OnStop = func(_ int64) {
		a.showFromTray()
		if ctrl, ok := a.torrentProvider.(downloader.GamePauseController); ok && a.torrentProvider != nil {
			_ = ctrl.ResumeAutoPaused(a.appCtx())
		}
	}

	a.syncer = sources.NewSyncer(a.sources, a.catalog).
		WithEventEmitter(eventEmitter{ctx: ctx}).
		WithTokenProvider(a.client)
	a.syncer.SetServerBaseURL(cfgMgr.Config().ServerURL)

	a.updaterMgr = updater.NewManager(a.client, "", eventEmitter{ctx: ctx})
	a.updaterMgr.StartBackgroundCheck(ctx, currentVersion, 4*time.Second)

	torrentProvider := downloader.NewTorrentProvider(a.downloads, cfgMgr, eventEmitter{ctx: ctx})
	httpProvider := downloader.NewHTTPProvider(a.downloads, eventEmitter{ctx: ctx}, func() string {
		if cfgMgr == nil {
			return ""
		}
		return cfgMgr.Config().DefaultDownloadDir
	})
	provider := downloader.NewRoutedProvider(torrentProvider, httpProvider, eventEmitter{ctx: ctx})
	a.torrentProvider = provider
	if err := provider.Start(ctx); err != nil {
		// Downloads não devem impedir a abertura da UI (resiliência offline).
		log.Printf("mesh-launcher: iniciar motor de downloads: %v", err)
	} else {
		log.Printf("motor de downloads iniciado")
	}

	// Sessão salva validada na abertura -> sincronização automática em
	// background (a UI nunca espera a rede; o progresso vem por eventos).
	if a.client.HasSession() {
		go func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("mesh-launcher: panic na sincronização automática inicial: %v", r)
				}
			}()
			if status := a.probeSession(a.appCtx()); status.Validated {
				a.triggerAutoSync()
			}
		}()
	}
}

func (a *App) shutdown(ctx context.Context) {
	a.closeResources()
}

// closeResources encerra provider e banco exatamente uma vez (chamado pelo
// OnShutdown do Wails e pelo item "Sair" da bandeja).
func (a *App) closeResources() {
	a.shutdownOnce.Do(func() {
		a.routeMu.Lock()
		if a.trayTrimTimer != nil {
			a.trayTrimTimer.Stop()
			a.trayTrimTimer = nil
		}
		a.routeMu.Unlock()
		if a.gameRunner != nil {
			_ = a.gameRunner.Close()
		}
		if a.torrentProvider != nil {
			_ = a.torrentProvider.Close()
		}
		if a.db != nil {
			a.db.Close()
		}
		if a.instLock != nil {
			a.instLock.Release()
		}
	})
}

// --- Configuração & saúde do servidor ---

// GetConfig retorna a configuração local corrente.
func (a *App) GetConfig() config.Config {
	if a.config == nil {
		return config.DefaultConfig()
	}
	return a.config.Config()
}

// SaveConfig persiste a configuração, reaplica server_url no cliente HTTP
// e atualiza os limites do motor de downloads.
func (a *App) SaveConfig(cfg config.Config) error {
	if a.config == nil {
		return fmt.Errorf("mesh-launcher: configuração não carregada")
	}
	if cfg.ServerURL == "" {
		cfg.ServerURL = config.DefaultServerURL
	}
	if err := a.config.SaveConfig(cfg); err != nil {
		return err
	}
	if a.client != nil {
		a.client.SetBaseURL(cfg.ServerURL)
	}
	if a.syncer != nil {
		a.syncer.SetServerBaseURL(cfg.ServerURL)
	}
	if a.torrentProvider != nil {
		a.torrentProvider.ApplyLimits(cfg.DownloadLimitKBps, cfg.UploadLimitKBps, cfg.MaxConnectionsPerTorrent)
	}
	return nil
}

// CheckServerHealth retorna o payload estruturado de GET /health
// (status, database, timestamp) para a UI exibir o estado do servidor.
func (a *App) CheckServerHealth() (*serverclient.HealthResponse, error) {
	if a.client == nil {
		return nil, fmt.Errorf("mesh-launcher: cliente do servidor não inicializado")
	}
	return a.client.Health(a.appCtx())
}

// --- Fontes & Catálogo (Etapa 1) ---

func (a *App) requireSources() error {
	if a.sources == nil {
		return fmt.Errorf("mesh-launcher: banco local não inicializado")
	}
	return nil
}

// AddSource cadastra uma nova fonte JSON Hydra (habilitada por padrão).
func (a *App) AddSource(name, url string) (repository.Source, error) {
	if err := a.requireSources(); err != nil {
		return repository.Source{}, err
	}
	name = strings.TrimSpace(name)
	url = strings.TrimSpace(url)
	if name == "" {
		return repository.Source{}, fmt.Errorf("mesh-launcher: nome da fonte vazio")
	}
	if url == "" {
		return repository.Source{}, fmt.Errorf("mesh-launcher: URL da fonte vazia")
	}
	src := &repository.Source{Name: name, URL: url, Enabled: true}
	if err := a.sources.Create(a.appCtx(), src); err != nil {
		return repository.Source{}, err
	}
	return *src, nil
}

// ListSources lista as fontes cadastradas.
func (a *App) ListSources() ([]repository.Source, error) {
	if err := a.requireSources(); err != nil {
		return nil, err
	}
	return a.sources.List(a.appCtx())
}

// ToggleSource habilita/pausa uma fonte.
func (a *App) ToggleSource(id string, enabled bool) error {
	if err := a.requireSources(); err != nil {
		return err
	}
	src, err := a.sources.GetByID(a.appCtx(), id)
	if err != nil {
		return err
	}
	src.Enabled = enabled
	if err := a.sources.Update(a.appCtx(), src); err != nil {
		return err
	}
	a.emitEvent(eventSourcesChanged)
	return nil
}

// RemoveSource remove a fonte e, em cascade, seus itens indexados.
func (a *App) RemoveSource(id string) error {
	if err := a.requireSources(); err != nil {
		return err
	}
	return a.sources.Delete(a.appCtx(), id)
}

// SyncSource sincroniza uma fonte (download local + resolução em lote).
// Exige sessão autenticada (a resolução de títulos vai ao servidor).
func (a *App) SyncSource(id string) (sources.SyncResult, error) {
	if a.syncer == nil {
		return sources.SyncResult{}, fmt.Errorf("mesh-launcher: sincronizador não inicializado")
	}
	if err := a.requireAuth(); err != nil {
		return sources.SyncResult{SourceID: id}, err
	}
	res, err := a.syncer.SyncSourceByID(a.appCtx(), id)
	if err != nil {
		_ = a.handleAuthError(err)
		if res != nil {
			return *res, err
		}
		return sources.SyncResult{SourceID: id}, err
	}
	return *res, nil
}

// GetSyncStatus devolve o estado autoritativo da sincronização (binding de
// consulta; sobrevive à troca de aba, ao contrário do estado local da UI).
func (a *App) GetSyncStatus() (sources.SyncStatus, error) {
	if a.syncer == nil {
		return sources.SyncStatus{}, nil
	}
	return a.syncer.Status(), nil
}

// SelectJSONFile abre o diálogo nativo para escolher um arquivo de fonte .json.
func (a *App) SelectJSONFile() (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("mesh-launcher: janela não disponível")
	}
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Selecionar arquivo de fonte JSON",
		Filters: []runtime.FileFilter{
			{DisplayName: "Fonte JSON Hydra (*.json)", Pattern: "*.json"},
			{DisplayName: "Todos os arquivos (*.*)", Pattern: "*.*"},
		},
	})
}

// ImportLocalSource registra uma fonte a partir de um arquivo JSON local
// (lido com teto de 50 MB), guardada como file:///<caminho> e sincronizada
// imediatamente a partir dos bytes — sem rede e sem enviar nada ao servidor.
func (a *App) ImportLocalSource(name, filePath string) (repository.Source, error) {
	if err := a.requireSources(); err != nil {
		return repository.Source{}, err
	}
	if a.syncer == nil {
		return repository.Source{}, fmt.Errorf("mesh-launcher: sincronizador não inicializado")
	}
	if err := a.requireAuth(); err != nil {
		return repository.Source{}, err
	}
	filePath = strings.TrimSpace(filePath)
	if filePath == "" {
		return repository.Source{}, fmt.Errorf("mesh-launcher: caminho do arquivo vazio")
	}

	f, err := os.Open(filePath)
	if err != nil {
		return repository.Source{}, fmt.Errorf("mesh-launcher: abrir arquivo da fonte: %w", err)
	}
	defer f.Close()
	payload, err := io.ReadAll(io.LimitReader(f, (50<<20)+1))
	if err != nil {
		return repository.Source{}, fmt.Errorf("mesh-launcher: ler arquivo da fonte: %w", err)
	}
	if len(payload) > 50<<20 {
		return repository.Source{}, fmt.Errorf("mesh-launcher: arquivo da fonte excede o limite de 50 MB")
	}

	absPath, err := filepath.Abs(filePath)
	if err != nil {
		absPath = filePath
	}
	url := "file:///" + filepath.ToSlash(absPath)

	displayName := strings.TrimSpace(name)
	if displayName == "" {
		displayName = strings.TrimSuffix(filepath.Base(absPath), filepath.Ext(absPath))
	}
	if displayName == "" {
		displayName = "Fonte local"
	}

	src := &repository.Source{Name: displayName, URL: url, Enabled: true}
	if err := a.sources.Create(a.appCtx(), src); err != nil {
		return repository.Source{}, err
	}
	if _, err := a.syncer.SyncSourceFromBytes(a.appCtx(), src.ID, payload); err != nil {
		_ = a.handleAuthError(err)
		// A fonte fica registrada (com last_error); a UI recarrega a lista.
		return *src, fmt.Errorf("mesh-launcher: importar fonte local: %w", err)
	}
	saved, err := a.sources.GetByID(a.appCtx(), src.ID)
	if err != nil {
		return *src, nil
	}
	return *saved, nil
}

// --- Catálogo oficial sincronizado (Catalog-First) ---

const (
	eventCatalogSyncStarted  = "catalog:sync-started"
	eventCatalogSyncFinished = "catalog:sync-finished"
	eventSourcesChanged      = "sources:changed"

	catalogMetaSinceKey = "catalog_last_synced_at"
	catalogMetaETagKey  = "catalog_etag"
)

func (a *App) emitEvent(name string, data ...any) {
	if a.ctx == nil {
		return
	}
	eventEmitter{ctx: a.ctx}.Emit(name, data...)
}

// CatalogSyncEvent é o payload de catalog:sync-started/finished.
type CatalogSyncEvent struct {
	Phase string `json:"phase"` // started|finished
	Items int    `json:"items"`
	Error string `json:"error,omitempty"`
}

func (a *App) emitCatalogEvent(phase string, items int, err error) {
	if a.ctx == nil {
		return
	}
	ev := CatalogSyncEvent{Phase: phase, Items: items}
	name := eventCatalogSyncStarted
	if phase == "finished" {
		name = eventCatalogSyncFinished
		if err != nil {
			ev.Error = err.Error()
		}
	}
	eventEmitter{ctx: a.ctx}.Emit(name, ev)
}

// doSyncCatalog executa a sincronização incremental do catálogo (serializada
// por catalogMu), emitindo catalog:sync-started/finished. Retorna quantos
// jogos foram gravados/atualizados nesta execução.
func (a *App) doSyncCatalog(ctx context.Context) (int, error) {
	a.catalogMu.Lock()
	defer a.catalogMu.Unlock()
	a.emitCatalogEvent("started", 0, nil)
	processed := 0
	err := a.syncCatalogLocked(ctx, &processed)
	a.emitCatalogEvent("finished", processed, err)
	return processed, err
}

func (a *App) syncCatalogLocked(ctx context.Context, processed *int) error {
	since, _, err := a.catalog.GetCatalogMeta(ctx, catalogMetaSinceKey)
	if err != nil {
		return err
	}
	storedETag, _, err := a.catalog.GetCatalogMeta(ctx, catalogMetaETagKey)
	if err != nil {
		return err
	}

	var afterID int64
	var firstETag, maxUpdated string
	for page := 0; page < 10000; page++ {
		etagToSend := ""
		if page == 0 {
			etagToSend = storedETag
		}
		result, err := a.client.SyncCatalog(ctx, since, afterID, etagToSend)
		if err != nil {
			return err
		}
		if page == 0 {
			firstETag = result.ETag
		}
		if result.NotModified {
			break
		}
		if len(result.Items) > 0 {
			games := make([]repository.CatalogGame, 0, len(result.Items))
			for _, item := range result.Items {
				games = append(games, catalogGameFromSyncItem(item))
				if item.UpdatedAt > maxUpdated {
					maxUpdated = item.UpdatedAt
				}
			}
			if err := a.catalog.UpsertBatch(ctx, games); err != nil {
				return err
			}
			*processed += len(games)
		}
		if !result.HasMore || result.NextAfterID == afterID {
			break
		}
		afterID = result.NextAfterID
	}

	newSince, newETag := since, ""
	if *processed > 0 {
		newSince = maxUpdated
	} else {
		// Nada mudou: reutiliza o par since+ETag para o próximo 304.
		newETag = firstETag
	}
	if err := a.catalog.SetCatalogMeta(ctx, catalogMetaSinceKey, newSince); err != nil {
		return err
	}
	return a.catalog.SetCatalogMeta(ctx, catalogMetaETagKey, newETag)
}

func catalogGameFromSyncItem(item serverclient.CatalogSyncItem) repository.CatalogGame {
	genres, _ := json.Marshal(nonNilStrings(item.Genres))
	winPaths, _ := json.Marshal(nonNilStrings(item.SavePathsWin))
	linuxPaths, _ := json.Marshal(nonNilStrings(item.SavePathsLinux))
	return repository.CatalogGame{
		SteamAppID:         item.AppID,
		Title:              item.Name,
		Slug:               slugFromNormalized(item.NormalizedName),
		CoverURL:           item.CoverURL,
		BannerURL:          item.HeaderURL,
		GenresJSON:         string(genres),
		ReleaseYear:        item.ReleaseYear,
		SavePathsWinJSON:   string(winPaths),
		SavePathsLinuxJSON: string(linuxPaths),
		NormalizedName:     item.NormalizedName,
		HeaderURL:          item.HeaderURL,
		PopularityScore:    item.PopularityScore,
		TrendingRank:       item.TrendingRank,
		UpdatedAt:          item.UpdatedAt,
	}
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func slugFromNormalized(normalized string) string {
	return strings.Join(strings.Fields(normalized), "-")
}

// SyncCatalog sincroniza o catálogo oficial do servidor para o SQLite local
// (incremental: since + ETag) e religa itens pendentes aos jogos novos.
func (a *App) SyncCatalog() (int, error) {
	if a.client == nil || a.catalog == nil || a.syncer == nil {
		return 0, fmt.Errorf("mesh-launcher: catálogo não inicializado")
	}
	if err := a.requireAuth(); err != nil {
		return 0, err
	}
	ctx := a.appCtx()
	n, err := a.doSyncCatalog(ctx)
	if err != nil {
		_ = a.handleAuthError(err)
		return n, err
	}
	if n > 0 {
		_, _ = a.syncer.RematchUnlinked(ctx)
	}
	return n, nil
}

// GetExploreGames lista a página do Explorar unificado a partir do
// catalog_cache local, com busca FTS5, gênero, fonte, protocolo, faixa de
// ano, cloud save, ordenação e filtro "somente com fontes ativas".
func (a *App) GetExploreGames(
	query, genre string,
	onlyWithSources bool,
	sourceID, protocol string,
	yearFrom, yearTo int,
	onlyCloudSave bool,
	sortBy string,
	limit, offset int,
) (repository.ExplorePage, error) {
	if a.catalog == nil {
		return repository.ExplorePage{}, fmt.Errorf("mesh-launcher: catálogo não inicializado")
	}
	if strings.EqualFold(strings.TrimSpace(genre), "Todos") {
		genre = ""
	}
	return a.catalog.ListExplore(a.appCtx(), repository.ExploreQuery{
		Query:           query,
		Genre:           genre,
		OnlyWithSources: onlyWithSources,
		SourceID:        strings.TrimSpace(sourceID),
		Protocol:        strings.TrimSpace(protocol),
		YearFrom:        yearFrom,
		YearTo:          yearTo,
		OnlyCloudSave:   onlyCloudSave,
		SortBy:          strings.TrimSpace(sortBy),
		Limit:           limit,
		Offset:          offset,
	})
}

// GetExploreSources lista as fontes ATIVAS (nome/slug + jogos vinculados)
// para popular o seletor de Fonte do Explorar.
func (a *App) GetExploreSources() ([]repository.ExploreSourceOption, error) {
	if a.catalog == nil {
		return nil, fmt.Errorf("mesh-launcher: catálogo não inicializado")
	}
	return a.catalog.ListActiveSourcesForExplore(a.appCtx())
}

// SyncAllSources executa o fluxo Catalog-First completo (single-flight):
// 1) sync incremental do catálogo, 2) rematch local dos itens pendentes,
// 3) sincronização sequencial das fontes habilitadas (matching local).
// Falha de rede no catálogo não impede o uso do cache local já populado.
func (a *App) SyncAllSources() ([]sources.SyncResult, error) {
	if a.syncer == nil {
		return nil, fmt.Errorf("mesh-launcher: sincronizador não inicializado")
	}
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	ctx := a.appCtx()
	if _, err := a.doSyncCatalog(ctx); err != nil {
		_ = a.handleAuthError(err)
		if serverclient.IsAuthError(err) {
			return nil, err
		}
	}
	_, _ = a.syncer.RematchUnlinked(ctx)
	results, err := a.syncer.SyncAll(ctx)
	if err != nil {
		_ = a.handleAuthError(err)
	}
	return results, err
}

// ServerMirror é um espelho disponível no mesh-server enriquecido com o
// estado local (ativada ou não nesta máquina).
type ServerMirror struct {
	ID            string  `json:"id"`
	Slug          string  `json:"slug"`
	Name          string  `json:"name"`
	MirrorPath    string  `json:"mirror_path"`
	MirrorURL     string  `json:"mirror_url"`
	LastStatus    string  `json:"last_status"`
	ItemCount     int     `json:"item_count"`
	FileSizeBytes int64   `json:"file_size_bytes"`
	LastSyncedAt  *string `json:"last_synced_at"`
	ETag          string  `json:"etag"`
	Enabled       bool    `json:"enabled"`
	SourceID      string  `json:"source_id,omitempty"`
	LocalItems    int     `json:"local_items_count"`
	LocalLinked   int     `json:"local_linked_count"`
}

// ListServerMirrors lista as fontes espelhadas disponíveis no servidor
// (GET /api/v1/mirrors, autenticado), marcando quais estão ativadas
// localmente (matching pela URL completa do espelho).
func (a *App) ListServerMirrors() ([]ServerMirror, error) {
	if err := a.requireSources(); err != nil {
		return nil, err
	}
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	mirrors, err := a.client.ListAvailableMirrors(a.appCtx())
	if err != nil {
		_ = a.handleAuthError(err)
		return nil, err
	}
	locals, err := a.sources.List(a.appCtx())
	if err != nil {
		return nil, err
	}
	byURL := make(map[string]repository.Source, len(locals))
	for _, local := range locals {
		byURL[strings.TrimRight(local.URL, "/")] = local
	}
	base := a.client.BaseURL()
	out := make([]ServerMirror, 0, len(mirrors))
	for _, m := range mirrors {
		mirrorURL := base + m.MirrorPath
		entry := ServerMirror{
			ID: m.ID, Slug: m.Slug, Name: m.Name, MirrorPath: m.MirrorPath,
			MirrorURL: mirrorURL, LastStatus: m.LastStatus, ItemCount: m.ItemCount,
			FileSizeBytes: m.FileSizeBytes, ETag: m.ETag,
		}
		if m.LastSyncedAt != nil {
			formatted := m.LastSyncedAt.UTC().Format(time.RFC3339)
			entry.LastSyncedAt = &formatted
		}
		if local, ok := byURL[strings.TrimRight(mirrorURL, "/")]; ok {
			if m.Name != "" && isHostnameSourceName(local.Name, mirrorURL) && local.Name != m.Name {
				local.Name = m.Name
				if uerr := a.sources.Update(a.appCtx(), &local); uerr == nil {
					a.emitEvent(eventSourcesChanged)
				}
			}
			entry.Enabled = local.Enabled
			entry.SourceID = local.ID
			entry.LocalItems = local.ItemsCount
			entry.LocalLinked = local.LinkedItems
		}
		out = append(out, entry)
	}
	return out, nil
}

// SetServerMirrorEnabled ativa/desativa localmente uma fonte espelhada do
// servidor. Ativar cria (ou reativa, sem duplicar pela URL) o registro em
// sources apontando para mirrorURL e dispara a sincronização dessa fonte
// em background; desativar apenas marca enabled=false no SQLite local.
func (a *App) SetServerMirrorEnabled(slug, name, mirrorURL string, enabled bool) (repository.Source, error) {
	if err := a.requireSources(); err != nil {
		return repository.Source{}, err
	}
	if err := a.requireAuth(); err != nil {
		return repository.Source{}, err
	}
	if a.syncer == nil {
		return repository.Source{}, fmt.Errorf("mesh-launcher: sincronizador não inicializado")
	}

	src, shouldSync, err := a.persistMirrorToggle(a.appCtx(), MirrorToggleChange{
		Slug:      slug,
		Name:      name,
		MirrorURL: mirrorURL,
		Enabled:   enabled,
	})
	if err != nil {
		return repository.Source{}, err
	}
	a.emitEvent(eventSourcesChanged)

	if shouldSync {
		a.syncSourcesAsync([]string{src.ID})
	}
	if src.ID == "" {
		return src, nil
	}
	saved, err := a.sources.GetByID(a.appCtx(), src.ID)
	if err != nil {
		return src, nil
	}
	return *saved, nil
}

// MirrorToggleChange representa uma alteração pendente em espelho do servidor.
type MirrorToggleChange struct {
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	MirrorURL string `json:"mirror_url"`
	Enabled   bool   `json:"enabled"`
}

// LocalToggleChange representa uma alteração pendente em fonte local/manual.
type LocalToggleChange struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

// ApplySourceChanges persiste um lote de alterações de fontes/espelhos sem
// disparar múltiplos ciclos de UI e sincroniza em uma única fila apenas os
// espelhos/fontes recém-ativados.
func (a *App) ApplySourceChanges(mirrors []MirrorToggleChange, locals []LocalToggleChange) error {
	if err := a.requireSources(); err != nil {
		return err
	}
	if len(mirrors) == 0 && len(locals) == 0 {
		return nil
	}
	if len(mirrors) > 0 {
		if err := a.requireAuth(); err != nil {
			return err
		}
		if a.syncer == nil {
			return fmt.Errorf("mesh-launcher: sincronizador não inicializado")
		}
	}

	ctx := a.appCtx()
	var toSync []string

	for _, ch := range mirrors {
		src, shouldSync, err := a.persistMirrorToggle(ctx, ch)
		if err != nil {
			return err
		}
		if shouldSync && src.ID != "" {
			toSync = append(toSync, src.ID)
		}
	}
	for _, ch := range locals {
		src, err := a.sources.GetByID(ctx, ch.ID)
		if err != nil {
			return err
		}
		src.Enabled = ch.Enabled
		if err := a.sources.Update(ctx, src); err != nil {
			return err
		}
	}

	a.emitEvent(eventSourcesChanged)
	if len(toSync) > 0 && a.syncer != nil {
		a.syncSourcesAsync(toSync)
	}
	return nil
}

func (a *App) persistMirrorToggle(ctx context.Context, ch MirrorToggleChange) (repository.Source, bool, error) {
	slug := strings.TrimSpace(ch.Slug)
	name := strings.TrimSpace(ch.Name)
	mirrorURL := strings.TrimRight(strings.TrimSpace(ch.MirrorURL), "/")
	if slug == "" || name == "" || mirrorURL == "" {
		return repository.Source{}, false, fmt.Errorf("mesh-launcher: espelho do servidor inválido (slug/nome/URL vazios)")
	}
	if !sameServerHost(mirrorURL, a.client.BaseURL()) {
		return repository.Source{}, false, fmt.Errorf("mesh-launcher: URL do espelho %q não pertence ao servidor configurado", mirrorURL)
	}

	existing, err := a.sources.GetByURL(ctx, mirrorURL)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return repository.Source{}, false, err
	}

	if !ch.Enabled {
		if existing == nil {
			return repository.Source{}, false, nil
		}
		existing.Enabled = false
		if err := a.sources.Update(ctx, existing); err != nil {
			return repository.Source{}, false, err
		}
		return *existing, false, nil
	}

	var src repository.Source
	if existing != nil {
		src = *existing
		src.Name = name
		src.Enabled = true
		if err := a.sources.Update(ctx, &src); err != nil {
			return repository.Source{}, false, err
		}
	} else {
		src = repository.Source{Name: name, URL: mirrorURL, Enabled: true}
		if err := a.sources.Create(ctx, &src); err != nil {
			return repository.Source{}, false, err
		}
	}
	return src, true, nil
}

func (a *App) syncSourcesAsync(ids []string) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("mesh-launcher: panic ao sincronizar fontes: %v", r)
			}
		}()
		ctx := a.appCtx()
		_ = a.syncer.WaitForIdle(ctx)
		for _, id := range ids {
			if _, serr := a.syncer.SyncSourceByID(ctx, id); serr != nil {
				_ = a.handleAuthError(serr)
			}
		}
	}()
}

// isHostnameSourceName detecta nomes locais salvos apenas como domínio (ex.:
// "mesh.dinolabz.duckdns.org") para reconciliar automaticamente com o nome
// oficial do espelho no servidor.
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

// sameServerHost compara esquema + host efetivo (porta padrão por esquema).
func sameServerHost(rawURL, baseURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return false
	}
	b, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || b.Host == "" {
		return false
	}
	return urlHostKey(u) == urlHostKey(b)
}

func urlHostKey(u *url.URL) string {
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

// SearchCatalog busca no catálogo local unificado (FTS5), agrupando
// repacks por jogo (steam_app_id ou título normalizado).
func (a *App) SearchCatalog(query string) ([]repository.CatalogSearchResult, error) {
	if err := a.requireSources(); err != nil {
		return nil, err
	}
	return a.sources.SearchUnified(a.appCtx(), query, 100)
}

// CatalogGameDetail estende repository.GameDetail com a taxonomia Hydra
// classificada localmente por opção/URI (`"{item.id}:{uri}"`).
type CatalogGameDetail struct {
	repository.GameDetail
	Taxonomies map[string]sources.OptionTaxonomy `json:"taxonomies,omitempty"`
}

func (a *App) enrichGameDetail(ctx context.Context, detail repository.GameDetail) CatalogGameDetail {
	out := CatalogGameDetail{GameDetail: detail}
	if len(detail.Options) == 0 {
		return out
	}
	sourceMap := map[string]string{}
	if list, err := a.sources.List(ctx); err == nil {
		for _, s := range list {
			sourceMap[s.ID] = s.Name
		}
	}
	taxonomies := make(map[string]sources.OptionTaxonomy, len(detail.Options))
	for _, opt := range detail.Options {
		srcName := sourceMap[opt.SourceID]
		var uris []string
		_ = json.Unmarshal([]byte(opt.URIsJSON), &uris)
		if len(uris) == 0 {
			taxonomies[fmt.Sprintf("%d:", opt.ID)] = sources.ClassifyOptionTaxonomy(srcName, opt.RawTitle, "", "")
			continue
		}
		for _, rawURI := range uris {
			classified, ok := sources.ClassifyURI(rawURI)
			proto, label := "", ""
			if ok {
				proto = classified.Protocol
				label = classified.Label
			}
			taxonomies[fmt.Sprintf("%d:%s", opt.ID, rawURI)] = sources.ClassifyOptionTaxonomy(srcName, opt.RawTitle, proto, label)
		}
	}
	out.Taxonomies = taxonomies
	return out
}

// GetCatalogGameDetails retorna metadados do cache + opções de download
// (somente de fontes ATIVAS) de um jogo. Se a descrição ainda não está no
// cache local, carrega o payload completo sob demanda do servidor
// (GET /catalog/{appId}) e o persiste para as próximas aberturas.
func (a *App) GetCatalogGameDetails(steamAppID int64) (CatalogGameDetail, error) {
	if err := a.requireSources(); err != nil {
		return CatalogGameDetail{}, err
	}
	ctx := a.appCtx()
	detail, err := a.sources.GetGameDetail(ctx, steamAppID)
	if err == nil && detail.Catalog != nil && detail.Catalog.Description != "" {
		return a.enrichGameDetail(ctx, *detail), nil
	}
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return CatalogGameDetail{}, err
	}

	if a.client != nil && a.client.HasSession() {
		full, ferr := a.client.GetCatalogGameDetails(ctx, steamAppID)
		if ferr == nil && full != nil {
			shots, _ := json.Marshal(nonNilStrings(full.Screenshots))
			if detail != nil && detail.Catalog != nil {
				_ = a.catalog.UpdateCatalogDetails(ctx, steamAppID, full.Description, string(shots), full.TrailerURL, full.TrailerThumbURL)
			} else {
				genres, _ := json.Marshal(nonNilStrings(full.Genres))
				winPaths, _ := json.Marshal(nonNilStrings(full.SavePathsWin))
				linuxPaths, _ := json.Marshal(nonNilStrings(full.SavePathsLinux))
				_ = a.catalog.Upsert(ctx, &repository.CatalogGame{
					SteamAppID:         full.SteamAppID,
					Title:              full.Title,
					Slug:               full.Slug,
					CoverURL:           full.CoverURL,
					BannerURL:          full.BannerURL,
					ScreenshotsJSON:    string(shots),
					Description:        full.Description,
					Developer:          full.Developer,
					ReleaseYear:        full.ReleaseYear,
					GenresJSON:         string(genres),
					SavePathsWinJSON:   string(winPaths),
					SavePathsLinuxJSON: string(linuxPaths),
					NormalizedName:     strings.Join(strings.Fields(strings.TrimSpace(strings.ToLower(full.Title))), " "),
					HeaderURL:          full.BannerURL,
					TrailerURL:         full.TrailerURL,
					TrailerThumbURL:    full.TrailerThumbURL,
					UpdatedAt:          full.UpdatedAt.Format(time.RFC3339),
				})
			}
			if refreshed, rerr := a.sources.GetGameDetail(ctx, steamAppID); rerr == nil {
				return a.enrichGameDetail(ctx, *refreshed), nil
			}
		} else if ferr != nil {
			_ = a.handleAuthError(ferr)
		}
	}

	if err != nil {
		return CatalogGameDetail{}, err
	}
	return a.enrichGameDetail(ctx, *detail), nil
}

// GetSimilarGames calcula recomendações locais em catalog_cache para o
// jogo aberto (sem chamadas de rede).
func (a *App) GetSimilarGames(steamAppID int64, limit int) ([]repository.ExploreGame, error) {
	if a.catalog == nil {
		return []repository.ExploreGame{}, nil
	}
	return a.catalog.SimilarGames(a.appCtx(), steamAppID, limit)
}

// --- Downloads (Etapa 2) ---

func (a *App) requireDownloader() (downloader.DownloadProvider, error) {
	if a.torrentProvider == nil {
		return nil, fmt.Errorf("mesh-launcher: motor de downloads não inicializado")
	}
	return a.torrentProvider, nil
}

// StartDownload adiciona uma URI (magnet ou HTTP/HTTPS) à fila unificada
// e retorna o ID do download (infohash ou id HTTP sintético). O roteamento
// por protocolo é feito pelo RoutedProvider.
func (a *App) StartDownload(title, uri string, steamAppID *int64, saveDir string) (string, error) {
	provider, err := a.requireDownloader()
	if err != nil {
		return "", err
	}
	return provider.AddMagnet(a.appCtx(), downloader.AddDownloadRequest{
		Title:      title,
		URI:        uri,
		MagnetURI:  uri,
		SteamAppID: steamAppID,
		SaveDir:    saveDir,
	})
}

// StartMagnetDownload é mantido por compatibilidade com bindings antigos;
// delega para StartDownload (que também aceita URLs HTTP).
func (a *App) StartMagnetDownload(title, magnetURI string, steamAppID *int64, saveDir string) (string, error) {
	return a.StartDownload(title, magnetURI, steamAppID, saveDir)
}

// PauseDownload pausa um download em andamento.
func (a *App) PauseDownload(infohash string) error {
	provider, err := a.requireDownloader()
	if err != nil {
		return err
	}
	return provider.Pause(a.appCtx(), infohash)
}

// ResumeDownload retoma um download pausado.
func (a *App) ResumeDownload(infohash string) error {
	provider, err := a.requireDownloader()
	if err != nil {
		return err
	}
	return provider.Resume(a.appCtx(), infohash)
}

// RemoveDownload remove o download; deleteFiles apaga os arquivos baixados.
func (a *App) RemoveDownload(infohash string, deleteFiles bool) error {
	provider, err := a.requireDownloader()
	if err != nil {
		return err
	}
	return provider.Remove(a.appCtx(), infohash, deleteFiles)
}

// ListDownloads retorna a telemetria corrente da fila de downloads.
func (a *App) ListDownloads() ([]downloader.DownloadProgress, error) {
	provider, err := a.requireDownloader()
	if err != nil {
		return nil, err
	}
	return provider.List(a.appCtx())
}

// --- Janela, bandeja e economia de RAM (Etapa 3) ---

// WindowMinimize minimiza a janela (sem efeito fora do Wails, ex.: testes).
func (a *App) WindowMinimize() {
	if a.ctx != nil {
		runtime.WindowMinimise(a.ctx)
	}
}

// WindowToggleMaximize alterna maximizar/restaurar da janela.
func (a *App) WindowToggleMaximize() {
	if a.ctx != nil {
		runtime.WindowToggleMaximise(a.ctx)
	}
}

// SetCurrentRoute é chamado pelo frontend a cada troca de tela, para que a
// restauração pós-descarga (about:blank) volte à rota salva.
func (a *App) SetCurrentRoute(url, view string) {
	a.routeMu.Lock()
	defer a.routeMu.Unlock()
	if strings.TrimSpace(url) != "" {
		a.currentURL = url
	}
	if strings.TrimSpace(view) != "" {
		a.currentView = view
	}
}

// HideToTray esconde a janela na bandeja; com unload_ui_on_tray ativo,
// descarrega a WebView para about:blank antes de ocultar.
func (a *App) HideToTray() {
	a.handleWindowHide()
}

// handleWindowHide é usado pelo botão esconder da titlebar e pelo fechamento
// da janela (OnBeforeClose com HideWindowOnClose). Apenas aqui (bandeja)
// aplicamos redução profunda de RAM e suspensão de serviços ociosos.
func (a *App) handleWindowHide() {
	if a.ctx == nil {
		return
	}
	unload := a.config != nil && a.config.Config().UnloadUIOnTray
	if unload {
		runtime.WindowExecJS(a.ctx, "window.location.href = 'about:blank';")
		a.routeMu.Lock()
		a.uiUnloaded = true
		if a.trayTrimTimer != nil {
			a.trayTrimTimer.Stop()
		}
		a.trayTrimTimer = time.AfterFunc(400*time.Millisecond, a.suspendIdleServicesOnTray)
		a.routeMu.Unlock()
	}
	runtime.WindowHide(a.ctx)
}

func (a *App) suspendIdleServicesOnTray() {
	a.routeMu.Lock()
	stillUnloaded := a.uiUnloaded
	a.trayTrimTimer = nil
	a.routeMu.Unlock()
	if !stillUnloaded {
		return
	}
	if susp, ok := a.torrentProvider.(downloader.IdleSuspender); ok && a.torrentProvider != nil {
		_ = susp.SuspendIfIdle()
	}
	goruntime.GC()
	debug.FreeOSMemory()
	_, _ = sysmem.TrimProcessTree()
}

// showFromTray restaura a janela a partir do item "Abrir Mesh" da bandeja,
// recarregando a interface na URL salva se ela tiver sido descarregada.
func (a *App) showFromTray() {
	if a.ctx == nil {
		return
	}
	a.routeMu.Lock()
	if a.trayTrimTimer != nil {
		a.trayTrimTimer.Stop()
		a.trayTrimTimer = nil
	}
	unloaded, url := a.uiUnloaded, a.currentURL
	if unloaded {
		a.uiUnloaded = false
	}
	a.routeMu.Unlock()
	runtime.WindowUnminimise(a.ctx)
	runtime.WindowShow(a.ctx)
	if unloaded && url != "" {
		runtime.WindowExecJS(a.ctx, "window.location.href = "+strconv.Quote(url)+";")
	}
}

// QuitApp encerra o app a partir da bandeja/botão Sair: fecha provider e
// banco, sai da bandeja e encerra o Wails.
func (a *App) QuitApp() {
	a.closeResources()
	closePlatformTray()
	systray.Quit()
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

// --- Conta & Autenticação (Etapa 3) ---

// --- Sessão obrigatória (auth gate) ---

// eventAuthSessionExpired é emitido quando o refresh/validação falha por
// credencial inválida ou revogada (401/403): a UI volta ao login na hora.
const eventAuthSessionExpired = "auth:session-expired"

// errNotAuthenticated bloqueia chamadas dependentes do servidor sem sessão.
var errNotAuthenticated = errors.New("mesh-launcher: sessão não autenticada; faça login para continuar")

func (a *App) requireAuth() error {
	if a.client == nil {
		return fmt.Errorf("mesh-launcher: cliente do servidor não inicializado")
	}
	if !a.client.HasSession() {
		return errNotAuthenticated
	}
	return nil
}

// handleAuthError: em erro de sessão (401/403), limpa os tokens locais e
// avisa a UI via EventEmitter para voltar imediatamente à tela de login.
func (a *App) handleAuthError(err error) error {
	if err != nil && serverclient.IsAuthError(err) {
		if a.client != nil {
			a.client.ClearSession()
		}
		a.emitSessionExpired()
	}
	return err
}

func (a *App) emitSessionExpired() {
	if a.ctx == nil {
		return
	}
	eventEmitter{ctx: a.ctx}.Emit(eventAuthSessionExpired, map[string]string{
		"message": "Sua sessão expirou ou foi revogada. Faça login novamente para continuar.",
	})
}

// SessionStatus é o estado da sessão para o auth gate da UI.
type SessionStatus struct {
	Authenticated bool               `json:"authenticated"`
	Validated     bool               `json:"validated"`
	User          *serverclient.User `json:"user,omitempty"`
}

// GetSessionStatus valida a sessão salva (quando há tokens): credencial
// revogada (401/403) limpa os tokens e retorna authenticated=false; falha
// de rede preserva a sessão salva (validated=false, modo local-first).
func (a *App) GetSessionStatus() (SessionStatus, error) {
	if a.client == nil {
		return SessionStatus{}, fmt.Errorf("mesh-launcher: cliente do servidor não inicializado")
	}
	return a.probeSession(a.appCtx()), nil
}

func (a *App) probeSession(ctx context.Context) SessionStatus {
	if a.client == nil || !a.client.HasSession() {
		return SessionStatus{Authenticated: false}
	}
	vctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	user, err := a.client.GetMe(vctx)
	if err != nil {
		if serverclient.IsAuthError(err) {
			_ = a.handleAuthError(err)
			return SessionStatus{Authenticated: false}
		}
		// Offline/timeout: confia nos tokens salvos (não bloqueia o uso local).
		return SessionStatus{Authenticated: true, Validated: false}
	}
	return SessionStatus{Authenticated: true, Validated: true, User: user}
}

// triggerAutoSync dispara, em background, o fluxo Catalog-First:
// 1) sync incremental do catálogo, 2) rematch local, 3) lista de espelhos,
// 4) SyncAll das fontes habilitadas (matching local). Nunca bloqueia o
// chamador (login/cadastro/startup abrem na hora).
func (a *App) triggerAutoSync() {
	if a.syncer == nil || a.client == nil || !a.client.HasSession() {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("mesh-launcher: panic na sincronização automática: %v", r)
			}
		}()
		ctx := a.appCtx()
		if _, err := a.doSyncCatalog(ctx); err != nil {
			_ = a.handleAuthError(err)
			if serverclient.IsAuthError(err) {
				return
			}
		}
		_, _ = a.syncer.RematchUnlinked(ctx)
		if _, err := a.client.ListAvailableMirrors(ctx); err != nil {
			_ = a.handleAuthError(err)
			if serverclient.IsAuthError(err) {
				return
			}
		}
		if _, err := a.syncer.SyncAll(ctx); err != nil {
			_ = a.handleAuthError(err)
		}
	}()
}

// Login autentica no mesh-server e persiste o par de tokens no config.
// Em sucesso, dispara a sincronização automática em background.
func (a *App) Login(login, password string) (*serverclient.AuthResponse, error) {
	if a.client == nil {
		return nil, fmt.Errorf("mesh-launcher: cliente do servidor não inicializado")
	}
	res, err := a.client.Login(a.appCtx(), login, password)
	if err == nil {
		a.triggerAutoSync()
	}
	return res, err
}

// Register cria a conta no mesh-server e persiste o par de tokens.
// Em sucesso (com tokens emitidos), dispara a sincronização automática.
func (a *App) Register(username, email, password string) (*serverclient.AuthResponse, error) {
	if a.client == nil {
		return nil, fmt.Errorf("mesh-launcher: cliente do servidor não inicializado")
	}
	res, err := a.client.Register(a.appCtx(), username, email, password)
	if err == nil {
		a.triggerAutoSync()
	}
	return res, err
}

// Logout limpa os tokens persistidos.
func (a *App) Logout() error {
	if a.config == nil {
		return fmt.Errorf("mesh-launcher: configuração não carregada")
	}
	return a.config.SetTokens("", "")
}

// GetCurrentUser retorna o usuário da sessão, ou (nil, nil) se deslogado.
// Erro de sessão (401/403) limpa os tokens e volta a UI ao login.
func (a *App) GetCurrentUser() (*serverclient.User, error) {
	if a.client == nil || a.config == nil {
		return nil, fmt.Errorf("mesh-launcher: sessão não inicializada")
	}
	if !a.client.HasSession() {
		return nil, nil
	}
	user, err := a.client.GetMe(a.appCtx())
	if err != nil {
		_ = a.handleAuthError(err)
		return nil, err
	}
	return user, nil
}

// --- Catálogo do servidor & Biblioteca local (Etapa 3) ---

// SearchServerCatalog chama GET /api/v1/games no mesh-server (autenticado).
func (a *App) SearchServerCatalog(query, genre string, limit, offset int) (*serverclient.SearchGamesResponse, error) {
	if a.client == nil {
		return nil, fmt.Errorf("mesh-launcher: cliente do servidor não inicializado")
	}
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	res, err := a.client.SearchGames(a.appCtx(), query, genre, limit, offset)
	if err != nil {
		_ = a.handleAuthError(err)
	}
	return res, err
}

func (a *App) requireLibrary() error {
	if a.library == nil {
		return fmt.Errorf("mesh-launcher: banco local não inicializado")
	}
	return nil
}

// ListLibraryGames lista os jogos vinculados nesta máquina.
func (a *App) ListLibraryGames() ([]repository.LibraryGame, error) {
	if err := a.requireLibrary(); err != nil {
		return nil, err
	}
	return a.library.List(a.appCtx())
}

// SaveLibraryGameRequest é o payload de vincular/editar um jogo local.
type SaveLibraryGameRequest struct {
	SteamAppID     int64  `json:"steam_app_id"`
	Title          string `json:"title"`
	ExePath        string `json:"exe_path"`
	LaunchArgs     string `json:"launch_args"`
	CustomSavePath string `json:"custom_save_path"`
	AutoCloudSave  bool   `json:"auto_cloud_save"`
}

// SaveLibraryGame vincula/atualiza um jogo local preservando playtime e
// o hash do último Cloud Save já sincronizado.
func (a *App) SaveLibraryGame(req SaveLibraryGameRequest) (repository.LibraryGame, error) {
	if err := a.requireLibrary(); err != nil {
		return repository.LibraryGame{}, err
	}
	if req.SteamAppID <= 0 {
		return repository.LibraryGame{}, fmt.Errorf("mesh-launcher: steam_app_id inválido")
	}
	game := repository.LibraryGame{
		SteamAppID:     req.SteamAppID,
		Title:          strings.TrimSpace(req.Title),
		ExePath:        strings.TrimSpace(req.ExePath),
		LaunchArgs:     req.LaunchArgs,
		CustomSavePath: strings.TrimSpace(req.CustomSavePath),
		AutoCloudSave:  req.AutoCloudSave,
	}
	if existing, err := a.library.GetByAppID(a.appCtx(), req.SteamAppID); err == nil {
		game.PlaytimeMinutes = existing.PlaytimeMinutes
		game.LastPlayedAt = existing.LastPlayedAt
		game.LastSyncedSHA256 = existing.LastSyncedSHA256
		if game.Title == "" {
			game.Title = existing.Title
		}
	} else if !errors.Is(err, repository.ErrNotFound) {
		return repository.LibraryGame{}, err
	}
	if game.Title == "" {
		return repository.LibraryGame{}, fmt.Errorf("mesh-launcher: título do jogo vazio")
	}
	if err := a.library.Upsert(a.appCtx(), &game); err != nil {
		return repository.LibraryGame{}, err
	}
	saved, err := a.library.GetByAppID(a.appCtx(), req.SteamAppID)
	if err != nil {
		return repository.LibraryGame{}, err
	}
	return *saved, nil
}

// AddGameToLibrary adiciona um jogo do catalog_cache local à biblioteca
// (idempotente: já vinculado retorna o registro atual) e sincroniza com o
// servidor em background — falha de rede/atraso NUNCA derruba o vínculo
// local, que é a fonte da verdade para a aba Biblioteca.
func (a *App) AddGameToLibrary(appID int64) (repository.LibraryGame, error) {
	if err := a.requireLibrary(); err != nil {
		return repository.LibraryGame{}, err
	}
	if appID <= 0 {
		return repository.LibraryGame{}, fmt.Errorf("mesh-launcher: steam_app_id inválido")
	}
	if existing, err := a.library.GetByAppID(a.appCtx(), appID); err == nil {
		return *existing, nil
	} else if !errors.Is(err, repository.ErrNotFound) {
		return repository.LibraryGame{}, err
	}
	if a.catalog == nil {
		return repository.LibraryGame{}, fmt.Errorf("mesh-launcher: catálogo local não inicializado")
	}
	cat, err := a.catalog.GetByAppID(a.appCtx(), appID)
	if err != nil {
		return repository.LibraryGame{}, fmt.Errorf("mesh-launcher: jogo %d não está no catálogo local: %w", appID, err)
	}
	game := repository.LibraryGame{
		SteamAppID:    appID,
		Title:         cat.Title,
		AutoCloudSave: true,
	}
	if err := a.library.Upsert(a.appCtx(), &game); err != nil {
		return repository.LibraryGame{}, err
	}
	saved, err := a.library.GetByAppID(a.appCtx(), appID)
	if err != nil {
		return repository.LibraryGame{}, err
	}
	// Best-effort: PUT /library/{appId} com playtime 0 para o jogo
	// existir na biblioteca do servidor. Offline/atraso é ignorado
	// (o próximo LaunchGame/upsert pós-sessão ressincroniza o total).
	if a.client != nil {
		go func() {
			if _, uerr := a.client.UpsertLibraryGame(context.Background(), appID, 0, time.Time{}); uerr != nil {
				_ = a.handleAuthError(uerr)
			}
		}()
	}
	return *saved, nil
}

// RemoveLibraryGame desvincula um jogo local (não apaga arquivos do jogo).
func (a *App) RemoveLibraryGame(appID int64) error {
	if err := a.requireLibrary(); err != nil {
		return err
	}
	return a.library.Delete(a.appCtx(), appID)
}

// SelectExecutableFile abre o diálogo nativo para escolher o .exe do jogo.
func (a *App) SelectExecutableFile() (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("mesh-launcher: janela não disponível")
	}
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Selecionar executável do jogo",
		Filters: []runtime.FileFilter{
			{DisplayName: "Executável (*.exe)", Pattern: "*.exe"},
			{DisplayName: "Todos os arquivos (*.*)", Pattern: "*.*"},
		},
	})
}

// SelectDirectory abre o diálogo nativo de seleção de pasta.
func (a *App) SelectDirectory() (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("mesh-launcher: janela não disponível")
	}
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Selecionar pasta",
	})
}

// --- Downloads em lote (Etapa 3) ---

// PauseAllDownloads pausa todos os downloads ativos/semeando.
func (a *App) PauseAllDownloads() error {
	provider, err := a.requireDownloader()
	if err != nil {
		return err
	}
	list, err := provider.List(a.appCtx())
	if err != nil {
		return err
	}
	for _, p := range list {
		if p.Status == downloader.StatusDownloading || p.Status == downloader.StatusSeeding || p.Status == downloader.StatusResolving {
			if err := provider.Pause(a.appCtx(), p.Infohash); err != nil {
				return err
			}
		}
	}
	return nil
}

// ResumeAllDownloads retoma todos os downloads pausados.
func (a *App) ResumeAllDownloads() error {
	provider, err := a.requireDownloader()
	if err != nil {
		return err
	}
	list, err := provider.List(a.appCtx())
	if err != nil {
		return err
	}
	for _, p := range list {
		if p.Status == downloader.StatusPaused {
			if err := provider.Resume(a.appCtx(), p.Infohash); err != nil {
				return err
			}
		}
	}
	return nil
}

// --- Cloud Saves + Game Runner (Etapa 5) ---

// ListGameCloudSaves lista o histórico de snapshots do jogo no servidor.
func (a *App) ListGameCloudSaves(appID int64) (*serverclient.GameSnapshotsResponse, error) {
	if a.client == nil {
		return nil, fmt.Errorf("mesh-launcher: cliente do servidor não inicializado")
	}
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	res, err := a.client.GetGameSnapshots(a.appCtx(), appID)
	if err != nil {
		if serverclient.IsNotFound(err) {
			// Sem snapshots ainda: estado vazio normal, nunca erro na UI.
			return &serverclient.GameSnapshotsResponse{
				SteamAppID: appID,
				Snapshots:  []serverclient.SaveSnapshot{},
			}, nil
		}
		_ = a.handleAuthError(err)
	}
	return res, err
}

// DeleteGameCloudSave exclui um snapshot na nuvem.
func (a *App) DeleteGameCloudSave(appID int64, snapshotID string) error {
	if a.client == nil {
		return fmt.Errorf("mesh-launcher: cliente do servidor não inicializado")
	}
	if err := a.requireAuth(); err != nil {
		return err
	}
	err := a.client.DeleteSnapshot(a.appCtx(), appID, snapshotID)
	if err != nil {
		_ = a.handleAuthError(err)
	}
	return err
}

func (a *App) requireSaveSync() error {
	if a.saveSyncer == nil {
		return fmt.Errorf("mesh-launcher: sincronizador de saves não inicializado")
	}
	return a.requireAuth()
}

// LaunchGame inicia o jogo via runner (árvore de processos, playtime e
// auto-sync pós-sessão). Bloqueia um segundo jogo simultâneo.
func (a *App) LaunchGame(appID int64) error {
	if a.gameRunner == nil {
		return fmt.Errorf("mesh-launcher: runner não inicializado")
	}
	return a.gameRunner.Launch(a.appCtx(), appID)
}

// GetRunningGameAppID devolve o jogo em execução (0 = nenhum).
func (a *App) GetRunningGameAppID() int64 {
	if a.gameRunner == nil {
		return 0
	}
	return a.gameRunner.RunningAppID()
}

// CheckSaveConflict verifica (antes de jogar) se a nuvem tem um save
// divergente do local, para a UI perguntar se deve restaurar.
func (a *App) CheckSaveConflict(appID int64) (*savesync.ConflictCheck, error) {
	if err := a.requireSaveSync(); err != nil {
		return nil, err
	}
	res, err := a.saveSyncer.CheckBeforeLaunch(a.appCtx(), appID)
	if err != nil {
		_ = a.handleAuthError(err)
	}
	return res, err
}

// ResolveGameSaveDir devolve a pasta de save efetiva (custom ou catálogo).
func (a *App) ResolveGameSaveDir(appID int64) (string, error) {
	if a.saveSyncer == nil {
		return "", fmt.Errorf("mesh-launcher: sincronizador de saves não inicializado")
	}
	return a.saveSyncer.ResolveSaveDir(a.appCtx(), appID)
}

// BackupSaveNow envia o save local atual para a nuvem (dedupe por SHA-256).
func (a *App) BackupSaveNow(appID int64) error {
	if err := a.requireSaveSync(); err != nil {
		return err
	}
	err := a.saveSyncer.BackupNow(a.appCtx(), appID)
	if err != nil {
		_ = a.handleAuthError(err)
	}
	return err
}

// RestoreCloudSave baixa o snapshot com backup preventivo local obrigatório.
func (a *App) RestoreCloudSave(appID int64, snapshotID string) error {
	if err := a.requireSaveSync(); err != nil {
		return err
	}
	err := a.saveSyncer.RestoreSnapshot(a.appCtx(), appID, snapshotID)
	if err != nil {
		_ = a.handleAuthError(err)
	}
	return err
}

// currentVersion é a versão do launcher comparada com /releases/latest.
// No CI é sobrescrita pela tag via:
//
//	-ldflags "-X main.currentVersion=1.0.0-beta.1"
//
// O fallback local acompanha a versão em preparação.
var currentVersion = "1.0.0-beta.1"

// LauncherUpdate resume o resultado da verificação de atualização.
type LauncherUpdate struct {
	Available      bool                          `json:"available"`
	CurrentVersion string                        `json:"current_version"`
	LatestVersion  string                        `json:"latest_version"`
	Tag            string                        `json:"tag"`
	URL            string                        `json:"url,omitempty"`
	Changelog      []serverclient.ChangelogEntry `json:"changelog,omitempty"`
}

// compareVersions compara versões semver-like: >0 se a>b, <0 se a<b, 0 se
// iguais. Prefixo "v" e build (+meta) são ignorados; pré-lançamento tem
// precedência menor que a versão final (1.0.0-beta.1 < 1.0.0). Entradas não
// numéricas caem para comparação de strings normalizadas.
func compareVersions(a, b string) int {
	return updater.CompareVersions(a, b)
}

// GetPreparedUpdate retorna a atualização já baixada e validada em cache
// (pronta para aplicar ao reiniciar), ou nil.
func (a *App) GetPreparedUpdate() *updater.PreparedUpdate {
	if a.updaterMgr == nil {
		return nil
	}
	return a.updaterMgr.Prepared()
}

// ApplyPreparedUpdate verifica se não há jogo rodando nem downloads ativos,
// libera o lock de instância, dispara a atualização silenciosa e encerra.
func (a *App) ApplyPreparedUpdate() error {
	if a.updaterMgr == nil || a.updaterMgr.Prepared() == nil {
		return errors.New("Nenhuma atualização pronta para instalar.")
	}
	if a.gameRunner != nil && a.gameRunner.RunningAppID() != 0 {
		return errors.New("Feche o jogo em execução antes de reiniciar para atualizar.")
	}
	if a.torrentProvider != nil {
		if list, err := a.torrentProvider.List(a.appCtx()); err == nil {
			for _, item := range list {
				if item.Status == downloader.StatusDownloading || item.Status == downloader.StatusResolving {
					return errors.New("Pause ou conclua os downloads em andamento antes de atualizar.")
				}
			}
		}
	}
	if a.instLock != nil {
		a.instLock.Release()
	}
	if err := a.updaterMgr.Apply(); err != nil {
		return err
	}
	go func() {
		time.Sleep(150 * time.Millisecond)
		a.QuitApp()
	}()
	return nil
}

// CheckLauncherUpdate consulta GET /api/v1/releases/latest (startup da UI).
func (a *App) CheckLauncherUpdate() (*LauncherUpdate, error) {
	if a.client == nil {
		return nil, fmt.Errorf("mesh-launcher: cliente do servidor não inicializado")
	}
	rel, err := a.client.GetLatestRelease(a.appCtx())
	if err != nil {
		return nil, err
	}
	latest := strings.TrimSpace(rel.Version)
	if latest == "" {
		latest = strings.TrimPrefix(strings.TrimSpace(rel.Tag), "v")
	}
	url := ""
	if goruntime.GOOS == "linux" && rel.Linux != nil && rel.Linux.URL != "" {
		url = rel.Linux.URL
	} else if rel.Windows != nil {
		url = rel.Windows.URL
	}
	// Só há atualização quando a versão do servidor é ESTRITAMENTE maior
	// (o servidor pode responder "0.0.0" como placeholder sem release).
	available := latest != "" && compareVersions(latest, currentVersion) > 0
	return &LauncherUpdate{
		Available:      available,
		CurrentVersion: currentVersion,
		LatestVersion:  latest,
		Tag:            rel.Tag,
		URL:            url,
		Changelog:      rel.Changelog,
	}, nil
}
