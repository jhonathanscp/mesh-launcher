package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"

	"fyne.io/systray"
	"github.com/jhonathanscp/mesh-launcher/internal/config"
	"github.com/jhonathanscp/mesh-launcher/internal/database"
	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
	"github.com/jhonathanscp/mesh-launcher/internal/downloader"
	"github.com/jhonathanscp/mesh-launcher/internal/serverclient"
	"github.com/jhonathanscp/mesh-launcher/internal/sources"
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
	browserFetcher  sources.BrowserFetcher
	torrentProvider downloader.DownloadProvider

	// Rota corrente reportada pelo frontend (para descarregar/restaurar a UI).
	routeMu     sync.Mutex
	currentURL  string
	currentView string
	uiUnloaded  bool

	shutdownOnce sync.Once
}

// NewApp cria o App. O ciclo de vida completo (config, banco, cliente HTTP,
// sincronizador de fontes e motor de downloads) acontece em startup.
func NewApp() *App {
	return &App{}
}

// eventEmitter adapta runtime.EventsEmit à interface consumida por internal/.
// É o único ponto de contato com o runtime do Wails fora deste arquivo.
type eventEmitter struct{ ctx context.Context }

func (e eventEmitter) Emit(eventName string, data ...any) {
	runtime.EventsEmit(e.ctx, eventName, data...)
}

var _ downloader.EventEmitter = eventEmitter{}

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

	a.syncer = sources.NewSyncer(a.sources, a.catalog, a.client)

	// Navegador embutido (WebView2 no Windows) para fontes atrás de
	// Managed Challenge do Cloudflare: a captura do JSON acontece dentro
	// do Chromium, com UserDataFolder persistente para reaproveitar
	// cookies/clearance entre sincronizações. O status ("challenge",
	// "done", "error") é emitido para a tela de Fontes.
	if userCfgDir, err := os.UserConfigDir(); err == nil {
		folder := filepath.Join(userCfgDir, "mesh", "webview2-sources")
		bf := newBrowserFetcher(folder, func(phase, rawURL string) {
			if a.ctx == nil {
				return
			}
			runtime.EventsEmit(a.ctx, "sources:browser-status", map[string]any{
				"phase": phase,
				"url":   rawURL,
			})
		})
		a.browserFetcher = bf
		a.syncer.SetBrowserFetcher(bf)
	} else {
		log.Printf("mesh-launcher: diretório do usuário para o WebView2: %v", err)
	}

	provider := downloader.NewTorrentProvider(a.downloads, cfgMgr, eventEmitter{ctx: ctx})
	a.torrentProvider = provider
	if err := provider.Start(ctx); err != nil {
		// Downloads não devem impedir a abertura da UI (resiliência offline).
		log.Printf("mesh-launcher: iniciar motor de downloads: %v", err)
	} else {
		log.Printf("motor de downloads iniciado")
	}
}

func (a *App) shutdown(ctx context.Context) {
	a.closeResources()
}

// closeResources encerra provider e banco exatamente uma vez (chamado pelo
// OnShutdown do Wails e pelo item "Sair" da bandeja).
func (a *App) closeResources() {
	a.shutdownOnce.Do(func() {
		if a.browserFetcher != nil {
			if closer, ok := a.browserFetcher.(interface{ Close() }); ok {
				closer.Close()
			}
		}
		if a.torrentProvider != nil {
			_ = a.torrentProvider.Close()
		}
		if a.db != nil {
			a.db.Close()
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
	return a.sources.Update(a.appCtx(), src)
}

// RemoveSource remove a fonte e, em cascade, seus itens indexados.
func (a *App) RemoveSource(id string) error {
	if err := a.requireSources(); err != nil {
		return err
	}
	return a.sources.Delete(a.appCtx(), id)
}

// SyncSource sincroniza uma fonte (download local + resolução em lote).
func (a *App) SyncSource(id string) (sources.SyncResult, error) {
	if a.syncer == nil {
		return sources.SyncResult{}, fmt.Errorf("mesh-launcher: sincronizador não inicializado")
	}
	res, err := a.syncer.SyncSourceByID(a.appCtx(), id)
	if err != nil {
		if res != nil {
			return *res, err
		}
		return sources.SyncResult{SourceID: id}, err
	}
	return *res, nil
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
		// A fonte fica registrada (com last_error); a UI recarrega a lista.
		return *src, fmt.Errorf("mesh-launcher: importar fonte local: %w", err)
	}
	saved, err := a.sources.GetByID(a.appCtx(), src.ID)
	if err != nil {
		return *src, nil
	}
	return *saved, nil
}

// SyncAllSources sincroniza todas as fontes habilitadas.
func (a *App) SyncAllSources() ([]sources.SyncResult, error) {
	if a.syncer == nil {
		return nil, fmt.Errorf("mesh-launcher: sincronizador não inicializado")
	}
	return a.syncer.SyncAll(a.appCtx())
}

// SearchCatalog busca no catálogo local unificado (FTS5), agrupando
// repacks por jogo (steam_app_id ou título normalizado).
func (a *App) SearchCatalog(query string) ([]repository.CatalogSearchResult, error) {
	if err := a.requireSources(); err != nil {
		return nil, err
	}
	return a.sources.SearchUnified(a.appCtx(), query, 100)
}

// GetCatalogGameDetails retorna metadados do cache + opções de download
// locais de um jogo resolvido.
func (a *App) GetCatalogGameDetails(steamAppID int64) (repository.GameDetail, error) {
	if err := a.requireSources(); err != nil {
		return repository.GameDetail{}, err
	}
	detail, err := a.sources.GetGameDetail(a.appCtx(), steamAppID)
	if err != nil {
		return repository.GameDetail{}, err
	}
	return *detail, nil
}

// --- Downloads (Etapa 2) ---

func (a *App) requireDownloader() (downloader.DownloadProvider, error) {
	if a.torrentProvider == nil {
		return nil, fmt.Errorf("mesh-launcher: motor de downloads não inicializado")
	}
	return a.torrentProvider, nil
}

// StartMagnetDownload adiciona um magnet à fila e retorna o infohash.
func (a *App) StartMagnetDownload(title, magnetURI string, steamAppID *int64, saveDir string) (string, error) {
	provider, err := a.requireDownloader()
	if err != nil {
		return "", err
	}
	return provider.AddMagnet(a.appCtx(), downloader.AddDownloadRequest{
		Title:      title,
		MagnetURI:  magnetURI,
		SteamAppID: steamAppID,
		SaveDir:    saveDir,
	})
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
// da janela (OnBeforeClose com HideWindowOnClose).
func (a *App) handleWindowHide() {
	if a.ctx == nil {
		return
	}
	unload := a.config != nil && a.config.Config().UnloadUIOnTray
	if unload {
		runtime.WindowExecJS(a.ctx, "window.location.href = 'about:blank';")
		a.routeMu.Lock()
		a.uiUnloaded = true
		a.routeMu.Unlock()
	}
	runtime.WindowHide(a.ctx)
}

// showFromTray restaura a janela a partir do item "Abrir Mesh" da bandeja,
// recarregando a interface na URL salva se ela tiver sido descarregada.
func (a *App) showFromTray() {
	if a.ctx == nil {
		return
	}
	runtime.WindowShow(a.ctx)
	a.routeMu.Lock()
	unloaded, url := a.uiUnloaded, a.currentURL
	if unloaded {
		a.uiUnloaded = false
	}
	a.routeMu.Unlock()
	if unloaded && url != "" {
		runtime.WindowExecJS(a.ctx, "window.location.href = "+strconv.Quote(url)+";")
	}
}

// QuitApp encerra o app a partir da bandeja/botão Sair: fecha provider e
// banco, sai da bandeja e encerra o Wails.
func (a *App) QuitApp() {
	a.closeResources()
	systray.Quit()
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

// --- Conta & Autenticação (Etapa 3) ---

// Login autentica no mesh-server e persiste o par de tokens no config.
func (a *App) Login(login, password string) (*serverclient.AuthResponse, error) {
	if a.client == nil {
		return nil, fmt.Errorf("mesh-launcher: cliente do servidor não inicializado")
	}
	return a.client.Login(a.appCtx(), login, password)
}

// Register cria a conta no mesh-server e persiste o par de tokens.
func (a *App) Register(username, email, password string) (*serverclient.AuthResponse, error) {
	if a.client == nil {
		return nil, fmt.Errorf("mesh-launcher: cliente do servidor não inicializado")
	}
	return a.client.Register(a.appCtx(), username, email, password)
}

// Logout limpa os tokens persistidos.
func (a *App) Logout() error {
	if a.config == nil {
		return fmt.Errorf("mesh-launcher: configuração não carregada")
	}
	return a.config.SetTokens("", "")
}

// GetCurrentUser retorna o usuário da sessão, ou (nil, nil) se deslogado.
func (a *App) GetCurrentUser() (*serverclient.User, error) {
	if a.client == nil || a.config == nil {
		return nil, fmt.Errorf("mesh-launcher: sessão não inicializada")
	}
	if a.config.AccessToken() == "" {
		return nil, nil
	}
	return a.client.GetMe(a.appCtx())
}

// --- Catálogo do servidor & Biblioteca local (Etapa 3) ---

// SearchServerCatalog chama GET /api/v1/games no mesh-server.
func (a *App) SearchServerCatalog(query, genre string, limit, offset int) (*serverclient.SearchGamesResponse, error) {
	if a.client == nil {
		return nil, fmt.Errorf("mesh-launcher: cliente do servidor não inicializado")
	}
	return a.client.SearchGames(a.appCtx(), query, genre, limit, offset)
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
		if p.Status == downloader.StatusDownloading || p.Status == downloader.StatusSeeding {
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

// --- Cloud Saves: leitura/exclusão + stubs da Etapa 5 (Etapa 3) ---

// ListGameCloudSaves lista o histórico de snapshots do jogo no servidor.
func (a *App) ListGameCloudSaves(appID int64) (*serverclient.GameSnapshotsResponse, error) {
	if a.client == nil {
		return nil, fmt.Errorf("mesh-launcher: cliente do servidor não inicializado")
	}
	return a.client.GetGameSnapshots(a.appCtx(), appID)
}

// DeleteGameCloudSave exclui um snapshot na nuvem.
func (a *App) DeleteGameCloudSave(appID int64, snapshotID string) error {
	if a.client == nil {
		return fmt.Errorf("mesh-launcher: cliente do servidor não inicializado")
	}
	return a.client.DeleteSnapshot(a.appCtx(), appID, snapshotID)
}

// errRunnerEtapa5 é o aviso claro exibido pelos botões que dependem do
// runner/savesync completos da Etapa 5.
var errRunnerEtapa5 = errors.New("runner e Cloud Save automáticos serão ativados na Etapa 5")

// LaunchGame será ligado ao runner na Etapa 5.
func (a *App) LaunchGame(appID int64) error {
	return fmt.Errorf("mesh-launcher: jogar %d: %w", appID, errRunnerEtapa5)
}

// BackupSaveNow será ligado ao savesync na Etapa 5.
func (a *App) BackupSaveNow(appID int64) error {
	return fmt.Errorf("mesh-launcher: backup do jogo %d: %w", appID, errRunnerEtapa5)
}

// RestoreCloudSave será ligado ao savesync (com backup preventivo) na Etapa 5.
func (a *App) RestoreCloudSave(appID int64, snapshotID string) error {
	return fmt.Errorf("mesh-launcher: restaurar snapshot %s do jogo %d: %w", snapshotID, appID, errRunnerEtapa5)
}
