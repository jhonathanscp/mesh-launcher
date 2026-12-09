package downloader

import (
	"context"
	"fmt"
)

// HTTPProvider é a estrutura base para downloads diretos HTTP (v2).
// Na Etapa 2 ele existe apenas para materializar a abstração — cada método
// retorna ErrNotImplemented explicitamente.
type HTTPProvider struct{}

var _ DownloadProvider = (*HTTPProvider)(nil)

func NewHTTPProvider() *HTTPProvider { return &HTTPProvider{} }

func (p *HTTPProvider) Start(ctx context.Context) error {
	return fmt.Errorf("%w: HTTPProvider.Start", ErrNotImplemented)
}

func (p *HTTPProvider) AddMagnet(ctx context.Context, req AddDownloadRequest) (string, error) {
	return "", fmt.Errorf("%w: HTTPProvider.AddMagnet", ErrNotImplemented)
}

func (p *HTTPProvider) Pause(ctx context.Context, infohash string) error {
	return fmt.Errorf("%w: HTTPProvider.Pause", ErrNotImplemented)
}

func (p *HTTPProvider) Resume(ctx context.Context, infohash string) error {
	return fmt.Errorf("%w: HTTPProvider.Resume", ErrNotImplemented)
}

func (p *HTTPProvider) Remove(ctx context.Context, infohash string, deleteFiles bool) error {
	return fmt.Errorf("%w: HTTPProvider.Remove", ErrNotImplemented)
}

func (p *HTTPProvider) List(ctx context.Context) ([]DownloadProgress, error) {
	return nil, fmt.Errorf("%w: HTTPProvider.List", ErrNotImplemented)
}

func (p *HTTPProvider) ApplyLimits(downloadKBps, uploadKBps, maxConnsPerTorrent int) {
	// Sem efeito na v2: os limites serão aplicados na implementação HTTP.
}

func (p *HTTPProvider) Close() error {
	return fmt.Errorf("%w: HTTPProvider.Close", ErrNotImplemented)
}
