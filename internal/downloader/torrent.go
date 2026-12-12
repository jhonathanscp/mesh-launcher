package downloader

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/storage"
	"golang.org/x/time/rate"

	"github.com/jhonathanscp/mesh-launcher/internal/config"
	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
)

type noopEmitter struct{}

func (noopEmitter) Emit(string, ...any) {}

type providerLimits struct {
	downloadKBps int
	uploadKBps   int
	maxConns     int
}

// TorrentProvider implementa DownloadProvider sobre anacrolix/torrent,
// persistindo a fila no SQLite (DownloadsRepository) e lendo limites e
// seed_after_complete do config.Manager. Nunca importa o runtime do Wails:
// eventos saem pela interface EventEmitter injetada.
type TorrentProvider struct {
	mu       sync.RWMutex
	repo     *repository.DownloadsRepository
	cfg      *config.Manager
	emitter  EventEmitter
	limits   providerLimits
	client   *torrent.Client
	torrents map[string]*torrent.Torrent
	trackers map[string]*speedTracker
	// storages cacheia UMA storage.ClientImpl por diretório: múltiplas
	// instâncias de storage.NewFile no mesmo dir disputam o bolt.db de
	// piece-completion (timeout em toda restauração). Compartilhar a
	// instância persiste metadados/completion entre reinícios.
	storages map[string]storage.ClientImpl

	started bool
	closed  bool
	// runCtx é o contexto de vida do provider (cancelado no Close);
	// as goroutines de metadados dos torrents pendem dele.
	runCtx context.Context
	// listenPort sobrescreve a porta de escuta (testes usam 0 = aleatória;
	// nil mantém o padrão da lib, 42069).
	listenPort *int
	// disableClient é usado apenas por testes do mesmo pacote: a máquina de
	// estados e a persistência são exercitadas sem rede BitTorrent.
	disableClient bool

	cancel context.CancelFunc
	done   chan struct{}
}

func NewTorrentProvider(repo *repository.DownloadsRepository, cfg *config.Manager, emitter EventEmitter) *TorrentProvider {
	if emitter == nil {
		emitter = noopEmitter{}
	}
	p := &TorrentProvider{
		repo:     repo,
		cfg:      cfg,
		emitter:  emitter,
		torrents: map[string]*torrent.Torrent{},
		trackers: map[string]*speedTracker{},
		storages: map[string]storage.ClientImpl{},
	}
	if cfg != nil {
		c := cfg.Config()
		p.limits = providerLimits{
			downloadKBps: c.DownloadLimitKBps,
			uploadKBps:   c.UploadLimitKBps,
			maxConns:     c.MaxConnectionsPerTorrent,
		}
	}
	return p
}

var _ DownloadProvider = (*TorrentProvider)(nil)

// Start cria o cliente BitTorrent (salvo em modo de teste), restaura a fila
// do SQLite — retomando queued/downloading/seeding e mantendo paused sem
// baixar dados — e dispara o ticker de telemetria de 1s.
func (p *TorrentProvider) Start(ctx context.Context) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ErrClosed
	}
	if p.started {
		p.mu.Unlock()
		return nil
	}
	p.started = true
	p.mu.Unlock()

	if !p.disableClient {
		if err := p.startClient(); err != nil {
			p.mu.Lock()
			p.started = false
			p.mu.Unlock()
			return err
		}
	}

	// Contexto de vida do provider: as goroutines de metadados pendem dele
	// e morrem no Close.
	bgCtx, cancel := context.WithCancel(context.Background())
	p.mu.Lock()
	p.cancel = cancel
	p.runCtx = bgCtx
	p.done = make(chan struct{})
	done := p.done
	p.mu.Unlock()

	records, err := p.repo.List(ctx)
	if err != nil {
		return fmt.Errorf("downloader: restaurar fila: %w", err)
	}
	for i := range records {
		rec := &records[i]
		if rec.Protocol == ProtocolHTTP || !strings.HasPrefix(strings.ToLower(rec.MagnetURI), "magnet:") {
			continue // fila HTTP é restaurada pelo HTTPProvider
		}
		if rec.Status == StatusCompleted || rec.Status == StatusError {
			continue
		}
		p.mu.Lock()
		p.trackers[rec.Infohash] = newSpeedTracker(3 * time.Second)
		p.mu.Unlock()

		if p.client == nil {
			p.mu.Lock()
			p.torrents[rec.Infohash] = nil
			p.mu.Unlock()
			continue
		}
		t, err := p.addToClient(rec)
		if err != nil {
			_ = p.repo.UpdateStatus(ctx, rec.Infohash, StatusError, err.Error())
			continue
		}
		if rec.Status == StatusPaused {
			t.DisallowDataDownload()
			t.DisallowDataUpload()
		}
		p.mu.Lock()
		p.torrents[rec.Infohash] = t
		p.mu.Unlock()
		// DownloadAll SÓ após GotInfo (ver watchTorrentMetadata): chamar
		// antes disso pede 0 peças e o torrent nunca baixa nada.
		p.watchTorrentMetadata(bgCtx, t, rec.Infohash)
	}

	go p.tickLoop(bgCtx, done)
	return nil
}

// buildClientConfig monta a configuração do cliente BitTorrent (testável):
// diretório criado antes de iniciar, transporte completo (TCP+uTP+DHT+PEX),
// ofuscação preferida sem exigir, upload ligado durante o download.
func (p *TorrentProvider) buildClientConfig() (*torrent.ClientConfig, error) {
	cfg := torrent.NewDefaultClientConfig()
	if p.cfg != nil {
		dir := p.cfg.Config().DefaultDownloadDir
		if dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("downloader: criar diretório de downloads %s: %w", dir, err)
			}
			cfg.DataDir = dir
			cfg.DefaultStorage = p.storageForDir(dir)
		}
	}
	// Transporte completo e compatível: TCP+uTP, DHT e PEX ligados (sem eles
	// sobram poucos peers) e ofuscação de cabeçalho (MSE) preferida sem ser
	// obrigatória — peers estilo qBittorrent que exigem cripto funcionam, e
	// os demais continuam aceitos em claro.
	cfg.DisableTCP = false
	cfg.DisableUTP = false
	cfg.NoDHT = false
	cfg.DisablePEX = false
	cfg.HeaderObfuscationPolicy = torrent.HeaderObfuscationPolicy{Preferred: true, RequirePreferred: false}
	// Upload PERMITIDO enquanto baixa: desconectar o upload
	// (NoUpload/aggressive upload off) impede que peers nos deem unchoke e
	// o download fica em 0 B/s mesmo com centenas de peers. O seed é
	// cortado por torrent ao concluir (finishDownload → DisallowDataUpload,
	// salvo seed_after_complete).
	cfg.NoUpload = false
	cfg.Seed = false
	cfg.NoDefaultPortForwarding = true
	if p.listenPort != nil {
		cfg.ListenPort = *p.listenPort
	}
	lim := p.currentLimits()
	if lim.maxConns > 0 {
		cfg.EstablishedConnsPerTorrent = lim.maxConns
	}
	cfg.DownloadRateLimiter = kbpsToLimiter(lim.downloadKBps)
	cfg.UploadRateLimiter = kbpsToLimiter(lim.uploadKBps)
	return cfg, nil
}

func (p *TorrentProvider) startClient() error {
	cfg, err := p.buildClientConfig()
	if err != nil {
		return err
	}
	client, err := torrent.NewClient(cfg)
	if err != nil {
		return fmt.Errorf("downloader: criar cliente torrent: %w", err)
	}
	p.mu.Lock()
	p.client = client
	p.mu.Unlock()
	return nil
}

func (p *TorrentProvider) addToClient(rec *repository.Download) (*torrent.Torrent, error) {
	spec, err := torrent.TorrentSpecFromMagnetUri(rec.MagnetURI)
	if err != nil {
		return nil, err
	}
	if rec.SaveDir != "" {
		_ = os.MkdirAll(rec.SaveDir, 0o755)
		spec.Storage = p.storageForDir(rec.SaveDir)
	}
	if rec.Title != "" {
		spec.DisplayName = rec.Title
	}
	addFallbackTrackers(spec)
	t, _, err := p.client.AddTorrentSpec(spec)
	if err != nil {
		return nil, err
	}
	p.applyLimitsToTorrent(t)
	return t, nil
}

// storageForDir devolve a MESMA storage.ClientImpl para o mesmo diretório
// (uma por pasta): várias instâncias de NewFile no mesmo dir disputam o
// bolt.db de piece-completion (timeout a cada restauração) e perdem o
// cache de metadados/completion entre reinícios.
func (p *TorrentProvider) storageForDir(dir string) storage.ClientImpl {
	key := dir
	if abs, err := filepath.Abs(dir); err == nil {
		key = abs
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.storages == nil {
		p.storages = map[string]storage.ClientImpl{}
	}
	if existing, ok := p.storages[key]; ok {
		return existing
	}
	created := storage.NewFile(dir)
	p.storages[key] = created
	return created
}

func (p *TorrentProvider) applyLimitsToTorrent(t *torrent.Torrent) {
	lim := p.currentLimits()
	t.SetRateLimiters(kbpsToLimiter(lim.downloadKBps), kbpsToLimiter(lim.uploadKBps))
	if lim.maxConns > 0 {
		t.SetMaxEstablishedConns(lim.maxConns)
	}
}

// publicTrackerFallbacks são trackers públicos estáveis adicionados a
// magnets com poucos trackers próprios (a maioria dos magnets Hydra traz
// 0–2, o que deixa o enxame pequeno demais para achar peers).
var publicTrackerFallbacks = []string{
	"udp://tracker.opentrackr.org:1337/announce",
	"udp://open.psychodalia.net:8000/announce",
	"udp://tracker.torrent.eu.org:451/announce",
	"udp://open.demonii.com:1337/announce",
	"udp://tracker.openbittorrent.com:80/announce",
	"udp://exodus.desync.com:6969/announce",
}

// addFallbackTrackers acrescenta trackers públicos ao spec quando o magnet
// tem menos de 3 trackers distintos (deduplicado, sem repetir os do magnet).
func addFallbackTrackers(spec *torrent.TorrentSpec) {
	if spec == nil {
		return
	}
	seen := map[string]bool{}
	count := 0
	for _, tier := range spec.Trackers {
		for _, tr := range tier {
			key := strings.ToLower(strings.TrimSpace(tr))
			if key != "" && !seen[key] {
				seen[key] = true
				count++
			}
		}
	}
	if count >= 3 {
		return
	}
	missing := make([]string, 0, len(publicTrackerFallbacks))
	for _, fb := range publicTrackerFallbacks {
		if !seen[strings.ToLower(fb)] {
			missing = append(missing, fb)
		}
	}
	if len(missing) > 0 {
		spec.Trackers = append(spec.Trackers, missing)
	}
}

// statusAllowsDownloadOnInfo decide se, ao chegar os metadados, o torrent
// deve pedir todas as peças (false = pausado/terminal: nunca baixa sozinho).
func statusAllowsDownloadOnInfo(status string) bool {
	switch status {
	case StatusDownloading, StatusSeeding, StatusQueued:
		return true
	default:
		return false
	}
}

func (p *TorrentProvider) runContext() context.Context {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.runCtx != nil {
		return p.runCtx
	}
	return context.Background()
}

// watchTorrentMetadata aguarda os metadados do magnet e SÓ ENTÃO pede as
// peças. DownloadAll() antes de GotInfo() é um no-op (numPieces()==0):
// era a causa de "centenas de peers, 0 B/s para sempre". Ao acordar,
// persiste o tamanho total e respeita o status atual no SQLite (pausado
// não baixa; retomado baixa).
func (p *TorrentProvider) watchTorrentMetadata(ctx context.Context, t *torrent.Torrent, infohash string) {
	if t == nil {
		return
	}
	go func() {
		select {
		case <-t.GotInfo():
		case <-ctx.Done():
			return
		}
		if total := t.Length(); total > 0 {
			_ = p.repo.UpdateProgress(ctx, infohash, t.BytesCompleted(), total)
		}
		rec, err := p.repo.GetByInfohash(ctx, infohash)
		if err != nil {
			return
		}
		if statusAllowsDownloadOnInfo(rec.Status) {
			t.AllowDataDownload()
			t.AllowDataUpload()
			t.DownloadAll()
		}
		p.emitProgressNow(ctx)
	}()
}

func (p *TorrentProvider) emitProgressNow(ctx context.Context) {
	if list, err := p.List(ctx); err == nil && list != nil {
		p.emitter.Emit(EventProgress, list)
	}
}

func kbpsToLimiter(kbps int) *rate.Limiter {
	if kbps <= 0 {
		// IMPORTANTE: nunca nil aqui. O anacrolix/torrent chama
		// cfg.UploadRateLimiter.Burst() sem checar nil em
		// setRateLimiterBursts() durante NewClient — limiter nil
		// causa panic (nil dereference) na inicialização no Windows.
		// E o burst NÃO pode ser 0: burst 0 trava handshakes/leitura de
		// metadados (peers são descobertos mas nenhum conecta — reproduzido:
		// active=0 para sempre). Ilimitado = Inf com burst gigante.
		return rate.NewLimiter(rate.Inf, 1<<30)
	}
	bps := int64(kbps) * 1000 // 1 KB/s = 1000 B/s nas configurações da UI
	burst := int(bps)
	if burst < 1<<20 {
		burst = 1 << 20 // >= maior chunk/leitura do cliente
	}
	return rate.NewLimiter(rate.Limit(bps), burst)
}

func (p *TorrentProvider) currentLimits() providerLimits {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.limits
}

// AddMagnet valida o infohash, persiste o download e inicia o torrent.
func (p *TorrentProvider) AddMagnet(ctx context.Context, req AddDownloadRequest) (string, error) {
	if IsHTTPURI(req.EffectiveURI()) {
		return "", fmt.Errorf("%w: use o HTTPProvider para URLs http(s)", ErrInvalidMagnet)
	}
	infohash, err := ExtractInfohash(req.EffectiveURI())
	if err != nil {
		return "", err
	}

	p.mu.RLock()
	closed := p.closed
	_, exists := p.torrents[infohash]
	p.mu.RUnlock()
	if closed {
		return "", ErrClosed
	}
	if exists {
		return "", fmt.Errorf("%w: %s", ErrAlreadyExists, infohash)
	}
	if _, err := p.repo.GetByInfohash(ctx, infohash); err == nil {
		return "", fmt.Errorf("%w: %s", ErrAlreadyExists, infohash)
	} else if !errors.Is(err, repository.ErrNotFound) {
		return "", err
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "download " + infohash[:8]
	}
	saveDir := strings.TrimSpace(req.SaveDir)
	if saveDir == "" && p.cfg != nil {
		saveDir = p.cfg.Config().DefaultDownloadDir
	}
	if saveDir != "" {
		if err := os.MkdirAll(saveDir, 0o755); err != nil {
			return "", err
		}
	}

	rec := &repository.Download{
		Infohash:   infohash,
		SteamAppID: req.SteamAppID,
		Title:      title,
		MagnetURI:  req.EffectiveURI(),
		SaveDir:    saveDir,
		Status:     StatusDownloading,
		Protocol:   ProtocolTorrent,
	}
	if err := p.repo.Create(ctx, rec); err != nil {
		return "", fmt.Errorf("downloader: persistir download: %w", err)
	}

	p.mu.Lock()
	p.torrents[infohash] = nil
	p.trackers[infohash] = newSpeedTracker(3 * time.Second)
	client := p.client
	p.mu.Unlock()

	if client != nil {
		t, err := p.addToClient(rec)
		if err != nil {
			_ = p.repo.UpdateStatus(ctx, infohash, StatusError, err.Error())
			return "", fmt.Errorf("downloader: adicionar magnet: %w", err)
		}
		p.mu.Lock()
		p.torrents[infohash] = t
		p.mu.Unlock()
		// NUNCA DownloadAll() aqui: os metadados ainda não chegaram e o
		// pedido cobriria 0 peças para sempre. O watcher pede tudo quando
		// GotInfo() fechar (e persiste o total na hora).
		p.watchTorrentMetadata(p.runContext(), t, infohash)
	}
	return infohash, nil
}

// Pause interrompe download/upload sem remover o torrent nem os arquivos.
func (p *TorrentProvider) Pause(ctx context.Context, infohash string) error {
	infohash = strings.ToLower(infohash)
	if _, err := p.repo.GetByInfohash(ctx, infohash); err != nil {
		return normNotFound(err)
	}
	if t := p.torrentOf(infohash); t != nil {
		t.DisallowDataDownload()
		t.DisallowDataUpload()
	}
	p.resetTracker(infohash)
	return p.repo.UpdateStatus(ctx, infohash, StatusPaused, "")
}

// Resume retoma um download pausado (status volta para downloading).
func (p *TorrentProvider) Resume(ctx context.Context, infohash string) error {
	infohash = strings.ToLower(infohash)
	if _, err := p.repo.GetByInfohash(ctx, infohash); err != nil {
		return normNotFound(err)
	}
	p.resetTracker(infohash)
	if err := p.repo.UpdateStatus(ctx, infohash, StatusDownloading, ""); err != nil {
		return err
	}
	if t := p.torrentOf(infohash); t != nil {
		// DownloadAll só funciona depois dos metadados: o watcher decide
		// pelo status atualizado (downloading) e pede tudo na hora certa.
		// Se os metadados já chegaram, GotInfo() já está fechado e o
		// DownloadAll acontece imediatamente no watcher.
		p.watchTorrentMetadata(p.runContext(), t, infohash)
	}
	return nil
}

// Remove tira o torrent do cliente e do SQLite; com deleteFiles=true apaga
// também os arquivos baixados (caminhos validados dentro do save_dir).
func (p *TorrentProvider) Remove(ctx context.Context, infohash string, deleteFiles bool) error {
	infohash = strings.ToLower(infohash)
	rec, err := p.repo.GetByInfohash(ctx, infohash)
	if err != nil {
		return normNotFound(err)
	}

	t := p.torrentOf(infohash)
	var candidates []string
	if t != nil {
		for _, f := range t.Files() {
			candidates = append(candidates, filepath.Join(rec.SaveDir, f.Path()))
		}
		if name := t.Name(); name != "" {
			candidates = append(candidates, filepath.Join(rec.SaveDir, name))
		}
		t.Drop()
	}

	p.mu.Lock()
	delete(p.torrents, infohash)
	delete(p.trackers, infohash)
	p.mu.Unlock()

	if err := p.repo.Delete(ctx, infohash); err != nil {
		return err
	}
	if deleteFiles {
		if t == nil {
			// Sem handle (ex.: teste/modo sem cliente): remove os arquivos
			// do diretório dedicado do download.
			removeFilesUnder(rec.SaveDir)
		} else {
			removeValidatedPaths(rec.SaveDir, candidates)
		}
	}
	return nil
}

func normNotFound(err error) error {
	if errors.Is(err, repository.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

func (p *TorrentProvider) torrentOf(infohash string) *torrent.Torrent {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.torrents[infohash]
}

func (p *TorrentProvider) resetTracker(infohash string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.trackers[infohash] = newSpeedTracker(3 * time.Second)
}

// List mescla a fila persistida com as estatísticas ao vivo dos torrents.
func (p *TorrentProvider) List(ctx context.Context) ([]DownloadProgress, error) {
	records, err := p.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]DownloadProgress, 0, len(records))
	for i := range records {
		rec := &records[i]
		if rec.Protocol == ProtocolHTTP {
			continue // HTTP aparece pela lista do HTTPProvider (mesma fila)
		}
		progress := DownloadProgress{
			Infohash:        rec.Infohash,
			SteamAppID:      rec.SteamAppID,
			Title:           rec.Title,
			Status:          rec.Status,
			DownloadedBytes: rec.DownloadedBytes,
			TotalBytes:      rec.TotalBytes,
			SaveDir:         rec.SaveDir,
			ErrorMessage:    rec.ErrorMessage,
			Protocol:        ProtocolTorrent,
			HosterLabel:     "Torrent",
			SourceURL:       rec.MagnetURI,
			ETASeconds:      -1,
		}

		p.mu.Lock()
		t := p.torrents[rec.Infohash]
		tracker := p.trackers[rec.Infohash]
		if tracker == nil {
			tracker = newSpeedTracker(3 * time.Second)
			p.trackers[rec.Infohash] = tracker
		}
		p.mu.Unlock()

		var uploadedCum int64
		if t != nil {
			progress.HasMetadata = t.Info() != nil
			progress.DownloadedBytes = t.BytesCompleted()
			if l := t.Length(); l > 0 {
				progress.TotalBytes = l
			}
			stats := t.Stats()
			progress.PeersConnected = stats.TotalPeers
			uploadedCum = stats.BytesWrittenData.Int64()
		}
		if rec.Status == StatusDownloading || rec.Status == StatusSeeding {
			down, up := tracker.Add(now, progress.DownloadedBytes, uploadedCum)
			progress.DownloadSpeedBPS = down
			progress.UploadSpeedBPS = up
		}
		progress.ProgressPercent = ProgressPercent(progress.DownloadedBytes, progress.TotalBytes)
		progress.ETASeconds = ComputeETASeconds(progress.DownloadedBytes, progress.TotalBytes, progress.DownloadSpeedBPS)
		out = append(out, progress)
	}
	sortedProgresses(out)
	return out, nil
}

// ApplyLimits atualiza os limitadores por torrent (download/upload KB/s e
// conexões máximas) com efeito imediato sobre os torrents ativos.
func (p *TorrentProvider) ApplyLimits(downloadKBps, uploadKBps, maxConnsPerTorrent int) {
	p.mu.Lock()
	p.limits = providerLimits{downloadKBps: downloadKBps, uploadKBps: uploadKBps, maxConns: maxConnsPerTorrent}
	torrents := make([]*torrent.Torrent, 0, len(p.torrents))
	for _, t := range p.torrents {
		if t != nil {
			torrents = append(torrents, t)
		}
	}
	p.mu.Unlock()
	for _, t := range torrents {
		p.applyLimitsToTorrent(t)
	}
}

// Close encerra o ticker de telemetria e o cliente BitTorrent.
func (p *TorrentProvider) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	cancel := p.cancel
	done := p.done
	client := p.client
	p.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
	var errs []error
	if client != nil {
		errs = append(errs, client.Close()...)
	}
	// Storages fornecidas pelo provider são nossas: fechar após o cliente
	// (o DefaultStorage do ClientConfig NÃO é fechado pela lib).
	p.mu.Lock()
	storages := make([]storage.ClientImpl, 0, len(p.storages))
	for _, s := range p.storages {
		storages = append(storages, s)
	}
	p.mu.Unlock()
	for _, s := range storages {
		if closer, ok := s.(interface{ Close() error }); ok {
			if err := closer.Close(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (p *TorrentProvider) tickLoop(ctx context.Context, done chan struct{}) {
	defer close(done)
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.tick(ctx)
		}
	}
}

func (p *TorrentProvider) tick(ctx context.Context) {
	list, err := p.List(ctx)
	if err != nil {
		return
	}
	active := false
	for i := range list {
		pr := &list[i]
		if pr.Status == StatusDownloading || pr.Status == StatusSeeding {
			active = true
		}
		t := p.torrentOf(pr.Infohash)
		if t != nil && (pr.Status == StatusDownloading || pr.Status == StatusSeeding) {
			_ = p.repo.UpdateProgress(ctx, pr.Infohash, pr.DownloadedBytes, pr.TotalBytes)
		}
		if pr.Status == StatusDownloading && pr.TotalBytes > 0 && pr.ProgressPercent >= 100 {
			p.finishDownload(ctx, pr, t)
		}
	}
	if active {
		p.emitter.Emit(EventProgress, list)
	}
}

func (p *TorrentProvider) finishDownload(ctx context.Context, pr *DownloadProgress, t *torrent.Torrent) {
	seed := false
	if p.cfg != nil {
		seed = p.cfg.Config().SeedAfterComplete
	}
	newStatus := StatusCompleted
	if seed {
		newStatus = StatusSeeding
	}
	if err := p.repo.UpdateStatus(ctx, pr.Infohash, newStatus, ""); err != nil {
		return
	}
	pr.Status = newStatus
	pr.ETASeconds = 0
	if newStatus == StatusCompleted && t != nil {
		t.DisallowDataDownload()
		t.DisallowDataUpload()
	}
	p.emitter.Emit(EventCompleted, *pr)
}

// --- remoção segura de arquivos ---

// removeValidatedPaths remove apenas caminhos estritamente dentro de saveDir.
func removeValidatedPaths(saveDir string, candidates []string) {
	absSave, err := filepath.Abs(saveDir)
	if err != nil {
		return
	}
	absSave = filepath.Clean(absSave)
	seen := map[string]bool{}
	for _, cand := range candidates {
		abs, err := filepath.Abs(cand)
		if err != nil {
			continue
		}
		abs = filepath.Clean(abs)
		if abs == absSave {
			continue // nunca remover a raiz compartilhada
		}
		rel, err := filepath.Rel(absSave, abs)
		if err != nil || rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if seen[abs] {
			continue
		}
		seen[abs] = true
		_ = os.RemoveAll(abs)
	}
}

// removeFilesUnder apaga todos os arquivos sob dir (modo sem handle de torrent),
// preservando o próprio diretório.
func removeFilesUnder(dir string) {
	if dir == "" {
		return
	}
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		_ = os.Remove(path)
		return nil
	})
}
