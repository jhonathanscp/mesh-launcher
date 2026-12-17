package downloader

import (
	"context"
	"errors"
	"strings"
)

// RoutedProvider é o gerenciador único da fila de downloads: roteia cada
// download para o motor certo (magnet → TorrentProvider; http(s) →
// HTTPProvider) compartilhando SQLite e eventos. Na lista e no evento
// downloads:progress os dois motores aparecem mesclados.
type RoutedProvider struct {
	torrent *TorrentProvider
	http    *HTTPProvider
	emitter EventEmitter
}

var _ DownloadProvider = (*RoutedProvider)(nil)
var _ GamePauseController = (*RoutedProvider)(nil)
var _ IdleSuspender = (*RoutedProvider)(nil)

// NewRoutedProvider monta o roteador. Os sub-providers devem ter sido
// construídos com o mesmo repositório; o emitter real é o do roteador.
func NewRoutedProvider(torrent *TorrentProvider, httpP *HTTPProvider, emitter EventEmitter) *RoutedProvider {
	if emitter == nil {
		emitter = noopEmitter{}
	}
	return &RoutedProvider{torrent: torrent, http: httpP, emitter: emitter}
}

// routingEmitter intercepta os eventos dos sub-providers: downloads:progress
// é recomputado como a lista unificada (a UI espera []DownloadProgress);
// os demais eventos (updated/completed, payload DownloadProgress) passam.
type routingEmitter struct{ owner *RoutedProvider }

func (e routingEmitter) Emit(eventName string, data ...any) {
	if eventName == EventProgress {
		if list, err := e.owner.List(context.Background()); err == nil {
			e.owner.emitter.Emit(EventProgress, list)
			return
		}
	}
	e.owner.emitter.Emit(eventName, data...)
}

func (p *RoutedProvider) setSubEmitters() {
	re := routingEmitter{owner: p}
	if p.torrent != nil {
		p.torrent.emitter = re
	}
	if p.http != nil {
		p.http.emitter = re
	}
}

func (p *RoutedProvider) Start(ctx context.Context) error {
	p.setSubEmitters()
	var errs []error
	if p.torrent != nil {
		if err := p.torrent.Start(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if p.http != nil {
		if err := p.http.Start(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (p *RoutedProvider) routeForID(id string) DownloadProvider {
	if strings.HasPrefix(strings.ToLower(id), "http-") {
		return p.http
	}
	return p.torrent
}

func (p *RoutedProvider) AddMagnet(ctx context.Context, req AddDownloadRequest) (string, error) {
	uri := req.EffectiveURI()
	if IsHTTPURI(uri) {
		if p.http == nil {
			return "", ErrNotImplemented
		}
		return p.http.AddMagnet(ctx, req)
	}
	if p.torrent == nil {
		return "", ErrNotImplemented
	}
	return p.torrent.AddMagnet(ctx, req)
}

func (p *RoutedProvider) Pause(ctx context.Context, infohash string) error {
	provider := p.routeForID(infohash)
	if provider == nil {
		return ErrNotFound
	}
	return provider.Pause(ctx, infohash)
}

func (p *RoutedProvider) Resume(ctx context.Context, infohash string) error {
	provider := p.routeForID(infohash)
	if provider == nil {
		return ErrNotFound
	}
	return provider.Resume(ctx, infohash)
}

func (p *RoutedProvider) Remove(ctx context.Context, infohash string, deleteFiles bool) error {
	provider := p.routeForID(infohash)
	if provider == nil {
		return ErrNotFound
	}
	return provider.Remove(ctx, infohash, deleteFiles)
}

// List mescla torrents + HTTP (cada sub-provider filtra o seu protocolo).
func (p *RoutedProvider) List(ctx context.Context) ([]DownloadProgress, error) {
	out := []DownloadProgress{}
	if p.torrent != nil {
		list, err := p.torrent.List(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	if p.http != nil {
		list, err := p.http.List(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	sortedProgresses(out)
	return out, nil
}

func (p *RoutedProvider) ApplyLimits(downloadKBps, uploadKBps, maxConnsPerTorrent int) {
	if p.torrent != nil {
		p.torrent.ApplyLimits(downloadKBps, uploadKBps, maxConnsPerTorrent)
	}
	if p.http != nil {
		p.http.ApplyLimits(downloadKBps, uploadKBps, maxConnsPerTorrent)
	}
}

func (p *RoutedProvider) Close() error {
	var errs []error
	if p.torrent != nil {
		errs = append(errs, p.torrent.Close())
	}
	if p.http != nil {
		errs = append(errs, p.http.Close())
	}
	return errors.Join(errs...)
}

// PauseAllForGame pausa downloads ativos (torrent + HTTP) marcando pause_reason='game'.
func (p *RoutedProvider) PauseAllForGame(ctx context.Context) error {
	var errs []error
	if p.torrent != nil {
		if err := p.torrent.PauseAllForGame(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if p.http != nil {
		if err := p.http.PauseAllForGame(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// ResumeAutoPaused retoma somente downloads pausados automaticamente ao iniciar jogo.
func (p *RoutedProvider) ResumeAutoPaused(ctx context.Context) error {
	var errs []error
	if p.torrent != nil {
		if err := p.torrent.ResumeAutoPaused(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if p.http != nil {
		if err := p.http.ResumeAutoPaused(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// SuspendIfIdle libera o cliente torrent ocioso ao entrar na bandeja.
func (p *RoutedProvider) SuspendIfIdle() error {
	if p.torrent != nil {
		return p.torrent.SuspendIfIdle()
	}
	return nil
}
