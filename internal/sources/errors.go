package sources

import (
	"errors"
	"fmt"
	"strings"
)

// ErrCloudflareChallenge indica que a fonte está atrás de um desafio
// gerenciado (Managed Challenge) do Cloudflare: a resposta HTTP 403 traz
// "Cf-Mitigated: challenge" e uma página HTML de desafio em vez do JSON.
var ErrCloudflareChallenge = errors.New("sources: desafio do Cloudflare")

// ErrBrowserUnsupported indica que não há navegador embutido (WebView2)
// disponível na plataforma corrente para responder ao desafio.
var ErrBrowserUnsupported = errors.New("sources: navegador embutido não suportado nesta plataforma")

// CloudflareChallengeError preserva os cabeçalhos diagnósticos da resposta
// bloqueada (CF-Ray, Cf-Mitigated, Content-Type) junto à orientação ao
// usuário, para exibição em last_error e no launcher.log.
type CloudflareChallengeError struct {
	URL         string
	Ray         string
	Mitigated   string
	ContentType string
	// BrowserErr é a falha da tentativa via navegador embutido, se houve.
	BrowserErr error
}

func (e *CloudflareChallengeError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "sources: fonte %s bloqueada pelo desafio do Cloudflare (HTTP 403", e.URL)
	if e.Ray != "" {
		fmt.Fprintf(&b, ", CF-Ray %s", e.Ray)
	}
	b.WriteString(")")
	if e.BrowserErr != nil {
		fmt.Fprintf(&b, ": a verificação no navegador não concluiu (%s)",
			truncateErrorText(e.BrowserErr.Error(), 160))
	}
	b.WriteString(" — conclua a verificação na janela aberta e tente sincronizar novamente, ou importe o JSON local pela opção “Importar JSON Local”")
	return b.String()
}

func (e *CloudflareChallengeError) Unwrap() []error {
	if e.BrowserErr == nil {
		return []error{ErrCloudflareChallenge}
	}
	return []error{ErrCloudflareChallenge, e.BrowserErr}
}

// partialResolveError resume falhas de lotes isolados de ResolveTitles:
// mantém os lotes bem-sucedidos persistidos e expõe apenas o resumo em
// last_error, embrulhando o primeiro erro para errors.Is continuar válido.
type partialResolveError struct {
	FailedBatches int
	TotalBatches  int
	FirstErr      error
}

func (e *partialResolveError) Error() string {
	return fmt.Sprintf("sources: resolução parcial no mesh-server: %d de %d lote(s) de até 50 títulos falharam (primeiro erro: %s); os lotes bem-sucedidos foram mantidos no banco local",
		e.FailedBatches, e.TotalBatches, truncateErrorText(e.FirstErr.Error(), 160))
}

func (e *partialResolveError) Unwrap() error { return e.FirstErr }

// raySuffix formata o sufixo " (CF-Ray …)" reutilizado nas mensagens HTTP.
func raySuffix(ray string) string {
	if ray == "" {
		return ""
	}
	return " (CF-Ray " + ray + ")"
}
