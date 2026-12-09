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

	started bool
	closed  bool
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

	records, err := p.repo.List(ctx)
	if err != nil {
		return fmt.Errorf("downloader: restaurar fila: %w", err)
	}
	for i := range records {
		rec := &records[i]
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
		} else {
			t.DownloadAll()
		}
		p.mu.Lock()
		p.torrents[rec.Infohash] = t
		p.mu.Unlock()
	}

	bgCtx, cancel := context.WithCancel(context.Background())
	p.mu.Lock()
	p.cancel = cancel
	p.done = make(chan struct{})
	done := p.done
	p.mu.Unlock()
	go p.tickLoop(bgCtx, done)
	return nil
}

func (p *TorrentProvider) startClient() error {
	cfg := torrent.NewDefaultClientConfig()
	if p.cfg != nil {
		dir := p.cfg.Config().DefaultDownloadDir
		if dir != "" {
			_ = os.MkdirAll(dir, 0o755)
			cfg.DataDir = dir
		}
	}
	cfg.NoDefaultPortForwarding = true
	lim := p.currentLimits()
	if lim.maxConns > 0 {
		cfg.EstablishedConnsPerTorrent = lim.maxConns
	}
	cfg.DownloadRateLimiter = kbpsToLimiter(lim.downloadKBps)
	cfg.UploadRateLimiter = kbpsToLimiter(lim.uploadKBps)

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
		spec.Storage = storage.NewFile(rec.SaveDir)
	}
	if rec.Title != "" {
		spec.DisplayName = rec.Title
	}
	t, _, err := p.client.AddTorrentSpec(spec)
	if err != nil {
		return nil, err
	}
	p.applyLimitsToTorrent(t)
	return t, nil
}

func (p *TorrentProvider) applyLimitsToTorrent(t *torrent.Torrent) {
	lim := p.currentLimits()
	t.SetRateLimiters(kbpsToLimiter(lim.downloadKBps), kbpsToLimiter(lim.uploadKBps))
	if lim.maxConns > 0 {
		t.SetMaxEstablishedConns(lim.maxConns)
	}
}

func kbpsToLimiter(kbps int) *rate.Limiter {
	if kbps <= 0 {
		// IMPORTANTE: nunca nil aqui. O anacrolix/torrent chama
		// cfg.UploadRateLimiter.Burst() sem checar nil em
		// setRateLimiterBursts() durante NewClient — limiter nil
		// causa panic (nil dereference) na inicialização no Windows.
		// rate.Inf é o "ilimitado" seguro para a lib.
		return rate.NewLimiter(rate.Inf, 0)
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
	infohash, err := ExtractInfohash(req.MagnetURI)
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
		MagnetURI:  req.MagnetURI,
		SaveDir:    saveDir,
		Status:     StatusDownloading,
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
		t.DownloadAll()
		p.mu.Lock()
		p.torrents[infohash] = t
		p.mu.Unlock()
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
	if t := p.torrentOf(infohash); t != nil {
		t.DownloadAll()
	}
	p.resetTracker(infohash)
	if err := p.repo.UpdateStatus(ctx, infohash, StatusDownloading, ""); err != nil {
		return err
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
		progress := DownloadProgress{
			Infohash:        rec.Infohash,
			SteamAppID:      rec.SteamAppID,
			Title:           rec.Title,
			Status:          rec.Status,
			DownloadedBytes: rec.DownloadedBytes,
			TotalBytes:      rec.TotalBytes,
			SaveDir:         rec.SaveDir,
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
	if client != nil {
		return errors.Join(client.Close()...)
	}
	return nil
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
