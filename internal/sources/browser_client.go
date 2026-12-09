package sources

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"time"

	utls "github.com/refraction-networking/utls"
	"golang.org/x/net/http2"
)

// chromeConn adapta o *utls.UConn para o http.Transport reconhecer o ALPN
// negociado: o ConnectionState() do utls devolve o tipo forkado dele
// (utls.ConnectionState), enquanto net/http e x/net/http2 procuram a
// interface com crypto/tls.ConnectionState. Sem este wrapper, uma conexão
// negociada em "h2" é tratada como HTTP/1.1 e o cliente quebra com
// "malformed HTTP response" ao ler frames HTTP/2 crus.
type chromeConn struct {
	*utls.UConn
}

var _ interface{ ConnectionState() tls.ConnectionState } = (*chromeConn)(nil)

func (c *chromeConn) ConnectionState() tls.ConnectionState {
	st := c.UConn.ConnectionState()
	return tls.ConnectionState{
		Version:                     st.Version,
		HandshakeComplete:           st.HandshakeComplete,
		DidResume:                   st.DidResume,
		CipherSuite:                 st.CipherSuite,
		NegotiatedProtocol:          st.NegotiatedProtocol,
		NegotiatedProtocolIsMutual:  st.NegotiatedProtocolIsMutual,
		ServerName:                  st.ServerName,
		PeerCertificates:            st.PeerCertificates,
		VerifiedChains:              st.VerifiedChains,
		SignedCertificateTimestamps: st.SignedCertificateTimestamps,
		OCSPResponse:                st.OCSPResponse,
	}
}

// Assinatura de navegador Chromium/Windows para fontes atrás da Cloudflare.
// O User-Agent padrão do Go ("Go-http-client/1.1") e o fingerprint TLS
// padrão são bloqueados com HTTP 403 por essas fontes (ex.: HydraLinks).

const browserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

func applyBrowserHeaders(req *http.Request) {
	h := req.Header
	h.Set("User-Agent", browserUserAgent)
	h.Set("Accept", "application/json, text/plain, */*")
	h.Set("Accept-Language", "pt-BR,pt;q=0.9,en-US;q=0.8,en;q=0.7")
	h.Set("Sec-CH-UA", `"Chromium";v="131", "Not_A Brand";v="24"`)
	h.Set("Sec-CH-UA-Mobile", "?0")
	h.Set("Sec-CH-UA-Platform", `"Windows"`)
	// Client hints completos pedidos via Accept-CH/Critical-Ch pela Cloudflare.
	h.Set("Sec-CH-UA-Full-Version", `"131.0.6778.86"`)
	h.Set("Sec-CH-UA-Full-Version-List", `"Chromium";v="131.0.6778.86", "Google Chrome";v="131.0.6778.86", "Not_A Brand";v="24.0.0.0"`)
	h.Set("Sec-CH-UA-Bitness", `"64"`)
	h.Set("Sec-CH-UA-Arch", `"x86"`)
	h.Set("Sec-CH-UA-Platform-Version", `"15.0.0"`)
	h.Set("Sec-CH-UA-Model", `""`)
	h.Set("Sec-Fetch-Dest", "empty")
	h.Set("Sec-Fetch-Mode", "cors")
	h.Set("Sec-Fetch-Site", "cross-site")
}

// newBrowserHTTPClient é a tentativa 1: HTTP/2 com headers de navegador.
func newBrowserHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ForceAttemptHTTP2 = true
	return &http.Client{Transport: transport, Timeout: fetchTimeout}
}

// newUTLSHTTPClient é a tentativa 2 (fallback): fingerprint TLS de Chrome
// via utls (HelloChrome_Auto, com ALPN h2/http1.1) + http2 do x/net.
// Mantém os mesmos headers de navegador da tentativa 1.
func newUTLSHTTPClient() (*http.Client, error) {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialTLSContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialChromeTLS(ctx, network, addr)
		},
		ForceAttemptHTTP2:   false, // HTTP/2 vem do ConfigureTransport abaixo
		TLSHandshakeTimeout: 10 * time.Second,
	}
	if err := http2.ConfigureTransport(transport); err != nil {
		return nil, fmt.Errorf("sources: configurar HTTP/2 no fallback utls: %w", err)
	}
	return &http.Client{Transport: transport, Timeout: fetchTimeout}, nil
}

func dialChromeTLS(ctx context.Context, network, addr string) (net.Conn, error) {
	var dialer net.Dialer
	rawConn, err := dialer.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	uconn := utls.UClient(rawConn, &utls.Config{
		ServerName: host,
		// Verificação de certificado padrão do sistema (produção).
		// ALPN pelo preset do Chrome (h2, http/1.1); o wrapper chromeConn
		// expõe o estado em crypto/tls para o transporte detectar o h2.
		NextProtos: nil,
	}, utls.HelloChrome_131) // casa com o User-Agent Chrome/131 da tentativa 1
	if err := uconn.HandshakeContext(ctx); err != nil {
		rawConn.Close()
		return nil, err
	}
	return &chromeConn{UConn: uconn}, nil
}
