package sources

import (
	"context"
	"time"
)

// browserFetchTimeout é o orçamento total da tentativa via navegador
// embutido: cobre a fase silenciosa (oculta) e a janela interativa de
// 120s para o usuário concluir um desafio Cloudflare manual.
const browserFetchTimeout = 150 * time.Second

// BrowserFetcher busca o conteúdo de uma fonte dentro de um navegador real
// (WebView2/Chromium) quando a pilha HTTP do Go é barrada por um desafio
// Cloudflare. A implementação captura o payload pela própria pilha do
// navegador — nunca por replay de cookies em net/http — e vive fora de
// internal/ (pacote main, com build tags por sistema operacional), para
// que este pacote não importe Wails nem WebView2.
type BrowserFetcher interface {
	FetchInBrowser(ctx context.Context, rawURL string) ([]byte, error)
}

// SetBrowserFetcher injeta o navegador embutido usado como última
// tentativa das fontes HTTPS protegidas por Cloudflare.
func (s *Syncer) SetBrowserFetcher(f BrowserFetcher) {
	s.browser = f
}
