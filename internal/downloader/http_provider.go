package downloader

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
)

// httpEmitInterval é a cadência de telemetria/persistência do streaming HTTP.
const httpEmitInterval = 500 * time.Millisecond

// HTTPDownloadID deriva o ID persistente de um download HTTP:
// "http-" + sha256 hex da URL original (a coluna infohash é a PK da fila).
func HTTPDownloadID(rawURL string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawURL)))
	return "http-" + hex.EncodeToString(sum[:])
}

// httpEntry é o estado em memória de um download HTTP.
type httpEntry struct {
	mu          sync.Mutex
	progress    DownloadProgress
	tracker     *emaSpeedTracker
	cancel      context.CancelFunc
	done        chan struct{}
	running     bool
	paused      bool   // intenção de pausa (distingue cancelamento de erro)
	pauseReason string // "user" | "game" | ""
}

func (e *httpEntry) snapshot() DownloadProgress {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.progress
}

func (e *httpEntry) isPausedIntent() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.paused
}

// HTTPProvider implementa DownloadProvider para http:// e https://:
// resolve o hoster (Pixeldrain/Gofile/Buzzheavier/direto), baixa com
// streaming para arquivo .part, suporta pause/resume real via Range e
// conclui com rename atômico. Persiste na mesma fila SQLite dos torrents
// (protocol="http") e emite a telemetria pela interface EventEmitter —
// nunca importa o runtime do Wails. Zero CGO (net/http puro).
type HTTPProvider struct {
	mu         sync.Mutex
	repo       *repository.DownloadsRepository
	emitter    EventEmitter
	defaultDir func() string
	resolvers  []HTTPResolver
	client     *http.Client

	entries map[string]*httpEntry
	started bool
	closed  bool
	runCtx  context.Context
	cancel  context.CancelFunc
	limits  providerLimits
}

var _ DownloadProvider = (*HTTPProvider)(nil)

// NewHTTPProvider monta o provider HTTP sobre o repositório compartilhado
// da fila. defaultDir (pode ser nil) fornece a pasta padrão vigente.
func NewHTTPProvider(repo *repository.DownloadsRepository, emitter EventEmitter, defaultDir func() string) *HTTPProvider {
	if emitter == nil {
		emitter = noopEmitter{}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	return &HTTPProvider{
		repo:       repo,
		emitter:    emitter,
		defaultDir: defaultDir,
		resolvers:  DefaultResolvers(),
		client:     &http.Client{Transport: transport},
		entries:    map[string]*httpEntry{},
	}
}

func (p *HTTPProvider) saveDirFor(reqDir string) string {
	if strings.TrimSpace(reqDir) != "" {
		return strings.TrimSpace(reqDir)
	}
	if p.defaultDir != nil {
		return strings.TrimSpace(p.defaultDir())
	}
	return ""
}

// Start restaura os downloads HTTP interrompidos (status
// downloading/resolving/queued) retomando do .part existente; pausados,
// concluídos e com erro permanecem parados.
func (p *HTTPProvider) Start(ctx context.Context) error {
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
	bgCtx, cancel := context.WithCancel(context.Background())
	p.runCtx = bgCtx
	p.cancel = cancel
	p.mu.Unlock()

	records, err := p.repo.List(ctx)
	if err != nil {
		return fmt.Errorf("downloader: restaurar fila HTTP: %w", err)
	}
	for i := range records {
		rec := &records[i]
		if rec.Protocol != ProtocolHTTP {
			continue
		}
		if rec.Status == StatusDownloading || rec.Status == StatusResolving || rec.Status == StatusQueued {
			entry := p.entryFor(rec)
			p.launch(entry)
		}
	}
	return nil
}

func (p *HTTPProvider) entryFor(rec *repository.Download) *httpEntry {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e, ok := p.entries[rec.Infohash]; ok {
		if e.tracker == nil {
			e.tracker = newEMASpeedTracker(defaultEMATau)
		}
		return e
	}
	e := &httpEntry{
		progress:    progressFromRecord(rec),
		tracker:     newEMASpeedTracker(defaultEMATau),
		pauseReason: rec.PauseReason,
	}
	p.entries[rec.Infohash] = e
	return e
}

func progressFromRecord(rec *repository.Download) DownloadProgress {
	label := HosterLabel(rec.MagnetURI)
	percent := ProgressPercent(rec.DownloadedBytes, rec.TotalBytes)
	return DownloadProgress{
		Infohash:        rec.Infohash,
		SteamAppID:      rec.SteamAppID,
		Title:           rec.Title,
		Status:          rec.Status,
		ProgressPercent: percent,
		DownloadedBytes: rec.DownloadedBytes,
		TotalBytes:      rec.TotalBytes,
		SaveDir:         rec.SaveDir,
		ErrorMessage:    rec.ErrorMessage,
		Protocol:        ProtocolHTTP,
		HosterLabel:     label,
		Filename:        rec.Filename,
		SourceURL:       rec.MagnetURI,
		// HTTP não tem metadados de torrent: nunca mostrar
		// "Obtendo metadados..." para esses itens.
		HasMetadata: true,
		ETASeconds:  ComputeETASeconds(rec.DownloadedBytes, rec.TotalBytes, 0),
	}
}

// AddMagnet adiciona uma URL HTTP(S) à fila e inicia o download em background.
func (p *HTTPProvider) AddMagnet(ctx context.Context, req AddDownloadRequest) (string, error) {
	rawURL := req.EffectiveURI()
	if !IsHTTPURI(rawURL) {
		return "", fmt.Errorf("%w: %q", ErrInvalidHTTP, rawURL)
	}
	id := HTTPDownloadID(rawURL)

	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	if closed {
		return "", ErrClosed
	}
	if _, err := p.repo.GetByInfohash(ctx, id); err == nil {
		return "", fmt.Errorf("%w: %s", ErrAlreadyExists, id)
	} else if !errors.Is(err, repository.ErrNotFound) {
		return "", err
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "download HTTP"
	}
	saveDir := p.saveDirFor(req.SaveDir)
	if saveDir != "" {
		if err := os.MkdirAll(saveDir, 0o755); err != nil {
			return "", err
		}
	}

	rec := &repository.Download{
		Infohash:   id,
		SteamAppID: req.SteamAppID,
		Title:      title,
		MagnetURI:  rawURL,
		SaveDir:    saveDir,
		Status:     StatusResolving,
		Protocol:   ProtocolHTTP,
	}
	if err := p.repo.Create(ctx, rec); err != nil {
		return "", fmt.Errorf("downloader: persistir download HTTP: %w", err)
	}
	entry := p.entryFor(rec)
	p.launch(entry)
	return id, nil
}

// Pause cancela o streaming mantendo o arquivo .part para retomada manual ('user').
func (p *HTTPProvider) Pause(ctx context.Context, infohash string) error {
	return p.pauseWithReason(ctx, infohash, repository.PauseReasonUser)
}

func (p *HTTPProvider) pauseWithReason(ctx context.Context, infohash, reason string) error {
	rec, err := p.repo.GetByInfohash(ctx, infohash)
	if err != nil {
		return normNotFound(err)
	}
	if rec.Protocol != ProtocolHTTP {
		return ErrNotFound
	}
	entry := p.entryFor(rec)
	entry.mu.Lock()
	entry.paused = true
	entry.pauseReason = reason
	cancel := entry.cancel
	done := entry.done
	tracker := entry.tracker
	entry.mu.Unlock()
	if tracker != nil {
		tracker.Reset()
	}
	// Persistir pause_reason ANTES de cancelar o streaming: o fail() do
	// goroutine usa UpdateDownloadState que preserva pause_reason quando
	// status == 'paused'.
	_ = p.repo.UpdatePauseState(context.Background(), infohash, StatusPaused, reason, "")
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
	snap := p.setEntryProgress(entry, func(pr *DownloadProgress) {
		pr.Status = StatusPaused
		pr.DownloadSpeedBPS = 0
		pr.UploadSpeedBPS = 0
	})
	_ = p.repo.UpdateDownloadState(context.Background(), infohash, StatusPaused,
		snap.DownloadedBytes, snap.TotalBytes, "", rec.ResolvedURL, firstNonEmpty(snap.Filename, rec.Filename))
	_ = p.repo.UpdatePauseState(context.Background(), infohash, StatusPaused, reason, "")
	p.emitUpdated(snap)
	return nil
}

// PauseAllForGame pausa todos os downloads HTTP ativos gravando pause_reason='game'.
func (p *HTTPProvider) PauseAllForGame(ctx context.Context) error {
	records, err := p.repo.List(ctx)
	if err != nil {
		return err
	}
	for i := range records {
		rec := &records[i]
		if rec.Protocol != ProtocolHTTP {
			continue
		}
		if rec.Status == StatusDownloading || rec.Status == StatusResolving || rec.Status == StatusQueued {
			if err := p.pauseWithReason(ctx, rec.Infohash, repository.PauseReasonGame); err != nil {
				return err
			}
		}
	}
	return nil
}

// ResumeAutoPaused retoma apenas downloads HTTP pausados pelo início de jogo.
func (p *HTTPProvider) ResumeAutoPaused(ctx context.Context) error {
	records, err := p.repo.ListAutoPaused(ctx)
	if err != nil {
		return err
	}
	for i := range records {
		rec := &records[i]
		if rec.Protocol != ProtocolHTTP {
			continue
		}
		if err := p.Resume(ctx, rec.Infohash); err != nil {
			return err
		}
	}
	return nil
}

// Resume retoma um download pausado/erro relendo o tamanho do .part.
func (p *HTTPProvider) Resume(ctx context.Context, infohash string) error {
	rec, err := p.repo.GetByInfohash(ctx, infohash)
	if err != nil {
		return normNotFound(err)
	}
	if rec.Protocol != ProtocolHTTP {
		return ErrNotFound
	}
	if rec.Status == StatusCompleted {
		return nil
	}
	entry := p.entryFor(rec)
	entry.mu.Lock()
	running := entry.running
	tracker := entry.tracker
	if !running {
		entry.pauseReason = ""
	}
	entry.mu.Unlock()
	if running {
		return nil
	}
	if tracker != nil {
		tracker.Reset()
	}
	if err := p.repo.UpdateDownloadState(ctx, infohash, StatusResolving,
		rec.DownloadedBytes, rec.TotalBytes, "", rec.ResolvedURL, rec.Filename); err != nil {
		return err
	}
	p.launch(entry)
	return nil
}

// Remove cancela, apaga o registro e, com deleteFiles, apaga .part e final.
func (p *HTTPProvider) Remove(ctx context.Context, infohash string, deleteFiles bool) error {
	rec, err := p.repo.GetByInfohash(ctx, infohash)
	if err != nil {
		return normNotFound(err)
	}
	if rec.Protocol != ProtocolHTTP {
		return ErrNotFound
	}
	p.mu.Lock()
	entry := p.entries[infohash]
	delete(p.entries, infohash)
	p.mu.Unlock()
	filename := rec.Filename
	if entry != nil {
		entry.mu.Lock()
		entry.paused = true
		cancel := entry.cancel
		entry.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if filename == "" {
			filename = entry.snapshot().Filename
		}
	}
	if err := p.repo.Delete(ctx, infohash); err != nil {
		return err
	}
	if deleteFiles && filename != "" {
		removeValidatedPaths(rec.SaveDir, []string{
			filepath.Join(rec.SaveDir, filename),
			filepath.Join(rec.SaveDir, filename+".part"),
		})
	}
	return nil
}

// List devolve apenas os downloads HTTP, mesclando SQLite + memória.
func (p *HTTPProvider) List(ctx context.Context) ([]DownloadProgress, error) {
	records, err := p.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]DownloadProgress, 0, len(records))
	for i := range records {
		rec := &records[i]
		if rec.Protocol != ProtocolHTTP {
			continue
		}
		p.mu.Lock()
		entry := p.entries[rec.Infohash]
		p.mu.Unlock()
		if entry != nil {
			out = append(out, entry.snapshot())
		} else {
			out = append(out, progressFromRecord(rec))
		}
	}
	sortedProgresses(out)
	return out, nil
}

// ApplyLimits guarda os limites configurados (o streaming HTTP não os
// aplica no escopo atual; downloads completos não são afetados).
func (p *HTTPProvider) ApplyLimits(downloadKBps, uploadKBps, maxConnsPerTorrent int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.limits = providerLimits{downloadKBps: downloadKBps, uploadKBps: uploadKBps, maxConns: maxConnsPerTorrent}
}

// Close cancela todos os downloads HTTP em andamento (os .part ficam
// para retomada na próxima abertura).
func (p *HTTPProvider) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	cancelAll := p.cancel
	var cancels []context.CancelFunc
	for _, e := range p.entries {
		e.mu.Lock()
		if e.cancel != nil {
			cancels = append(cancels, e.cancel)
		}
		e.mu.Unlock()
	}
	p.mu.Unlock()
	for _, c := range cancels {
		c()
	}
	if cancelAll != nil {
		cancelAll()
	}
	return nil
}

func (p *HTTPProvider) launch(entry *httpEntry) {
	entry.mu.Lock()
	if entry.running {
		entry.mu.Unlock()
		return
	}
	parent := p.runCtx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	entry.cancel = cancel
	entry.done = done
	entry.running = true
	entry.paused = false
	entry.mu.Unlock()
	go func() {
		defer close(done)
		p.run(ctx, entry)
	}()
}

func (p *HTTPProvider) emitProgress(snap DownloadProgress) {
	p.emitter.Emit(EventProgress, snap)
}

func (p *HTTPProvider) emitUpdated(snap DownloadProgress) {
	p.emitter.Emit(EventUpdated, snap)
}

func (p *HTTPProvider) persist(snap DownloadProgress, resolvedURL string) {
	_ = p.repo.UpdateDownloadState(context.Background(), snap.Infohash, snap.Status,
		snap.DownloadedBytes, snap.TotalBytes, snap.ErrorMessage, resolvedURL, snap.Filename)
}

func (p *HTTPProvider) setEntryProgress(entry *httpEntry, mutate func(*DownloadProgress)) DownloadProgress {
	entry.mu.Lock()
	defer entry.mu.Unlock()
	mutate(&entry.progress)
	entry.progress.ProgressPercent = ProgressPercent(entry.progress.DownloadedBytes, entry.progress.TotalBytes)
	entry.progress.ETASeconds = ComputeETASeconds(entry.progress.DownloadedBytes, entry.progress.TotalBytes, entry.progress.DownloadSpeedBPS)
	return entry.progress
}

// fail encerra o download com erro (ou pausa, se foi intencional),
// persistindo o estado e emitindo updated/progress.
func (p *HTTPProvider) fail(entry *httpEntry, ctx context.Context, cause error) {
	entry.mu.Lock()
	entry.running = false
	pausedIntent := entry.paused
	entry.mu.Unlock()

	_ = pausedIntent
	var snap DownloadProgress
	if ctx.Err() != nil {
		// Cancelamento (pausa explícita ou Close do provider): mantém o
		// .part para retomada, nunca marca erro por isso.
		snap = p.setEntryProgress(entry, func(pr *DownloadProgress) {
			pr.Status = StatusPaused
			pr.DownloadSpeedBPS = 0
			pr.UploadSpeedBPS = 0
			pr.ErrorMessage = ""
		})
		resolvedURL := ""
		if rec, err := p.repo.GetByInfohash(context.Background(), snap.Infohash); err == nil {
			resolvedURL = rec.ResolvedURL
		}
		p.persist(snap, resolvedURL)
		p.emitUpdated(snap)
		p.emitProgress(snap)
		return
	}
	msg := cause.Error()
	snap = p.setEntryProgress(entry, func(pr *DownloadProgress) {
		pr.Status = StatusError
		pr.DownloadSpeedBPS = 0
		pr.UploadSpeedBPS = 0
		pr.ErrorMessage = msg
	})
	if rec, err := p.repo.GetByInfohash(context.Background(), snap.Infohash); err == nil {
		p.persist(snap, rec.ResolvedURL)
	} else {
		p.persist(snap, "")
	}
	p.emitUpdated(snap)
	p.emitProgress(snap)
}

func (p *HTTPProvider) resolve(ctx context.Context, rawURL string) (*ResolvedDownload, error) {
	for _, r := range p.resolvers {
		if !r.Match(rawURL) {
			continue
		}
		res, err := r.Resolve(ctx, p.client, rawURL)
		if err != nil {
			return nil, err
		}
		if res.Label == "" {
			res.Label = r.Name()
		}
		return res, nil
	}
	return &ResolvedDownload{URL: rawURL, Label: HosterLabel(rawURL)}, nil
}

func (p *HTTPProvider) run(ctx context.Context, entry *httpEntry) {
	rec, err := p.repo.GetByInfohash(context.Background(), entry.snapshot().Infohash)
	if err != nil {
		entry.mu.Lock()
		entry.running = false
		entry.mu.Unlock()
		return
	}
	// Recarrega a telemetria a partir do registro persistido.
	entry.mu.Lock()
	entry.progress = progressFromRecord(rec)
	entry.mu.Unlock()

	snap := p.setEntryProgress(entry, func(pr *DownloadProgress) {
		pr.Status = StatusResolving
		pr.ErrorMessage = ""
	})
	p.persist(snap, rec.ResolvedURL)
	p.emitUpdated(snap)
	p.emitProgress(snap)

	resolved, err := p.resolve(ctx, rec.MagnetURI)
	if err != nil {
		p.fail(entry, ctx, err)
		return
	}

	label := resolved.Label
	if label == "" {
		label = HosterLabel(rec.MagnetURI)
	}
	filename := firstNonEmpty(resolved.Filename, rec.Filename)
	if filename == "" {
		filename = filenameFromURL(resolved.URL)
	}
	if filename == "" {
		filename = filenameFromURL(rec.MagnetURI)
	}
	if filename == "" {
		filename = sanitizeFilename(rec.Title) + ".zip"
	}
	filename = sanitizeFilename(filename)
	if filename == "" {
		filename = "download.zip"
	}
	if rec.SaveDir == "" {
		rec.SaveDir = p.saveDirFor("")
	}
	if err := os.MkdirAll(rec.SaveDir, 0o755); err != nil {
		p.fail(entry, ctx, fmt.Errorf("downloader: criar pasta de download %s: %w", rec.SaveDir, err))
		return
	}

	snap = p.setEntryProgress(entry, func(pr *DownloadProgress) {
		pr.HosterLabel = label
		pr.Filename = filename
		pr.SaveDir = rec.SaveDir
	})
	p.persist(snap, resolved.URL)

	if err := p.downloadToFile(ctx, entry, rec, resolved, &filename); err != nil {
		p.fail(entry, ctx, err)
		return
	}

	// Rename atômico .part → final.
	finalPath := filepath.Join(rec.SaveDir, filename)
	partPath := finalPath + ".part"
	if err := os.Rename(partPath, finalPath); err != nil {
		// No Windows, Rename falha se o destino existir: remove e tenta de novo.
		_ = os.Remove(finalPath)
		if err2 := os.Rename(partPath, finalPath); err2 != nil {
			p.fail(entry, ctx, fmt.Errorf("downloader: concluir arquivo %s: %w", filename, err))
			return
		}
	}

	snap = p.setEntryProgress(entry, func(pr *DownloadProgress) {
		pr.Status = StatusCompleted
		pr.DownloadSpeedBPS = 0
		pr.UploadSpeedBPS = 0
		pr.ErrorMessage = ""
		if pr.TotalBytes > 0 {
			pr.DownloadedBytes = pr.TotalBytes
		}
		pr.Filename = filename
	})
	entry.mu.Lock()
	entry.running = false
	entry.mu.Unlock()
	p.persist(snap, resolved.URL)
	p.emitProgress(snap)
	p.emitUpdated(snap)
	p.emitter.Emit(EventCompleted, snap)
}

// downloadToFile executa o streaming com retomada por Range. Retorna erro
// (incluindo ErrUnsupportedHost para respostas HTML) sem apagar o .part
// de um download válido anterior — em resposta HTML nada é escrito.
func (p *HTTPProvider) downloadToFile(ctx context.Context, entry *httpEntry, rec *repository.Download, resolved *ResolvedDownload, filename *string) error {
	partPath := filepath.Join(rec.SaveDir, *filename+".part")

	for attempt := 0; attempt < 2; attempt++ {
		var offset int64
		if st, err := os.Stat(partPath); err == nil {
			offset = st.Size()
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, resolved.URL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", httpUserAgent)
		req.Header.Set("Accept", "application/octet-stream,*/*;q=0.8")
		for k, v := range resolved.Headers {
			req.Header.Set(k, v)
		}
		if offset > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		}

		resp, err := p.client.Do(req)
		if err != nil {
			return err
		}

		// Nome real via Content-Disposition (sanitizado).
		if disp := parseContentDispositionFilename(resp.Header.Get("Content-Disposition")); disp != "" && disp != *filename {
			*filename = disp
			partPath = filepath.Join(rec.SaveDir, *filename+".part")
			if offset > 0 {
				// O parcial existente é de outro nome: recomeça do zero.
				offset = 0
			}
			p.setEntryProgress(entry, func(pr *DownloadProgress) { pr.Filename = *filename })
		}

		// 416 com Range além do fim: se o .part já está completo, aceita;
		// senão zera o parcial e tenta de novo sem Range (uma vez).
		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && offset > 0 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			_ = resp.Body.Close()
			if st, err := os.Stat(partPath); err == nil && resp.ContentLength >= 0 && st.Size() >= resp.ContentLength {
				return nil
			}
			if attempt == 0 {
				_ = os.Remove(partPath)
				continue
			}
			return fmt.Errorf("%w: servidor recusou o intervalo solicitado (HTTP 416)", ErrInvalidHTTP)
		}

		// Proteção contra HTML: páginas de erro/CAPTCHA/desafio nunca
		// são gravadas em disco.
		contentType := strings.ToLower(resp.Header.Get("Content-Type"))
		if strings.Contains(contentType, "text/html") {
			_ = resp.Body.Close()
			return fmt.Errorf("%w: o servidor respondeu HTML (%s) em vez do arquivo", ErrUnsupportedHost, resp.Status)
		}
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			status := resp.StatusCode
			_ = resp.Body.Close()
			return fmt.Errorf("%w: hoster respondeu HTTP %d ao baixar o arquivo", ErrUnsupportedHost, status)
		}

		appendMode := resp.StatusCode == http.StatusPartialContent && offset > 0
		if !appendMode {
			// 200 (sem Range ou servidor ignorou): reinicia do zero.
			offset = 0
		}

		var total int64
		if appendMode {
			total = parseContentRangeTotal(resp.Header.Get("Content-Range"))
			if total <= 0 && resp.ContentLength >= 0 {
				total = offset + resp.ContentLength
			}
		} else if resp.ContentLength >= 0 {
			total = resp.ContentLength
		}

		flags := os.O_CREATE | os.O_WRONLY
		if appendMode {
			flags |= os.O_APPEND
		} else {
			flags |= os.O_TRUNC
		}
		file, err := os.OpenFile(partPath, flags, 0o644)
		if err != nil {
			_ = resp.Body.Close()
			return fmt.Errorf("downloader: criar arquivo parcial %s: %w", partPath, err)
		}

		snap := p.setEntryProgress(entry, func(pr *DownloadProgress) {
			pr.Status = StatusDownloading
			pr.DownloadedBytes = offset
			pr.TotalBytes = total
			pr.Filename = *filename
			pr.ErrorMessage = ""
		})
		p.persist(snap, resolved.URL)

		downloaded := offset
		buf := make([]byte, 256<<10)
		lastEmit := time.Now()
		if entry.tracker != nil {
			entry.tracker.Reset()
			entry.tracker.Add(lastEmit, downloaded, 0)
		}
		var streamErr error
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 {
				if _, werr := file.Write(buf[:n]); werr != nil {
					streamErr = werr
					break
				}
				downloaded += int64(n)
				now := time.Now()
				if now.Sub(lastEmit) >= httpEmitInterval {
					var speed int64
					if entry.tracker != nil {
						speed, _ = entry.tracker.Add(now, downloaded, 0)
					}
					snap = p.setEntryProgress(entry, func(pr *DownloadProgress) {
						pr.DownloadedBytes = downloaded
						pr.TotalBytes = total
						pr.DownloadSpeedBPS = speed
					})
					p.persist(snap, resolved.URL)
					p.emitProgress(snap)
					lastEmit = now
				} else {
					entry.mu.Lock()
					entry.progress.DownloadedBytes = downloaded
					entry.mu.Unlock()
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				streamErr = rerr
				break
			}
		}
		_ = resp.Body.Close()
		if cerr := file.Close(); cerr != nil && streamErr == nil {
			streamErr = cerr
		}
		if streamErr != nil {
			// Persiste o parcial atual para a retomada saber o offset.
			snap = p.setEntryProgress(entry, func(pr *DownloadProgress) {
				pr.DownloadedBytes = downloaded
			})
			p.persist(snap, resolved.URL)
			return streamErr
		}
		if total > 0 && downloaded < total && ctx.Err() == nil {
			return fmt.Errorf("download incompleto: %d de %d bytes recebidos", downloaded, total)
		}
		// Atualiza totais finais para o rename/completed do chamador.
		p.setEntryProgress(entry, func(pr *DownloadProgress) {
			pr.DownloadedBytes = downloaded
			if total > 0 {
				pr.TotalBytes = total
			}
		})
		return nil
	}
	return fmt.Errorf("downloader: download HTTP não concluído após nova tentativa")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// sanitizeFilename valida um nome de arquivo contra path traversal
// ("../../evil", "C:\\...", absolutos) e caracteres inválidos no Windows.
func sanitizeFilename(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	base := path.Base(name)
	if base == "." || base == "/" || base == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range base {
		switch {
		case r < 0x20:
			b.WriteRune('_')
		case strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimRight(strings.TrimSpace(b.String()), " .")
	runes := []rune(out)
	if len(runes) > 180 {
		ext := path.Ext(out)
		keep := 180 - len([]rune(ext))
		if keep > 0 && len([]rune(ext)) < 180 {
			out = string(runes[:keep]) + ext
		} else {
			out = string(runes[:180])
		}
	}
	if out == "." || out == ".." {
		return ""
	}
	return out
}

func filenameFromURL(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	base := path.Base(strings.TrimSpace(u.Path))
	if base == "." || base == "/" {
		return ""
	}
	return sanitizeFilename(base)
}

func parseContentDispositionFilename(header string) string {
	if strings.TrimSpace(header) == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(header)
	if err != nil {
		return ""
	}
	return sanitizeFilename(params["filename"])
}

// parseContentRangeTotal extrai o total de "bytes 0-999/1234" (ou "*").
func parseContentRangeTotal(header string) int64 {
	slash := strings.LastIndex(strings.TrimSpace(header), "/")
	if slash < 0 || slash == len(strings.TrimSpace(header))-1 {
		return -1
	}
	totalStr := strings.TrimSpace(header[slash+1:])
	if totalStr == "*" {
		return -1
	}
	n, err := strconv.ParseInt(totalStr, 10, 64)
	if err != nil {
		return -1
	}
	return n
}
