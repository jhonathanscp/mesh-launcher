//go:build !windows

package main

import (
	"context"
	"fmt"

	"github.com/jhonathanscp/mesh-launcher/internal/sources"
)

// stubBrowserFetcher é o substituto do fetcher WebView2 fora do Windows:
// sem navegador embutido, sincronizações atrás do Cloudflare seguem com
// as tentativas HTTP/uTLS e com a importação de JSON local.
type stubBrowserFetcher struct{}

func newBrowserFetcher(_ string, _ func(phase string, rawURL string)) sources.BrowserFetcher {
	return &stubBrowserFetcher{}
}

func (*stubBrowserFetcher) FetchInBrowser(_ context.Context, _ string) ([]byte, error) {
	return nil, fmt.Errorf("%w: disponível apenas no Windows (use a importação de JSON local)", sources.ErrBrowserUnsupported)
}

func (*stubBrowserFetcher) Close() {}
