package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
	"github.com/jhonathanscp/mesh-launcher/internal/serverclient"
)

const (
	maxSourceBytes = 50 << 20 // 50 MB
	batchSize      = 50       // lote máximo de POST /catalog/resolve
	fetchTimeout   = 30 * time.Second
)

// TitleResolver é a fatia do serverclient usada pelo sincronizador.
type TitleResolver interface {
	ResolveTitles(ctx context.Context, titles []string) (*serverclient.ResolveResponse, error)
}

// SyncResult resume uma sincronização de fonte.
type SyncResult struct {
	SourceID      string `json:"source_id"`
	ItemsCount    int    `json:"items_count"`
	CacheHits     int    `json:"cache_hits"`
	Resolved      int    `json:"resolved"`
	Unresolved    int    `json:"unresolved"`
	ResolverCalls int    `json:"resolver_calls"`
	SyncedAt      string `json:"synced_at"`
}

// Syncer baixa fontes Hydra, persiste os itens localmente e resolve títulos
// inéditos no mesh-server em lotes de até 50. Apenas títulos sanitizados
// saem da máquina — nunca URLs de fonte ou magnet links.
type Syncer struct {
	sources    *repository.SourcesRepository
	catalog    *repository.CatalogRepository
	resolver   TitleResolver
	httpClient *http.Client // tentativa 1 (navegador/HTTP2)
	// utlsClient é o override da tentativa 2 usado em testes;
	// em produção fica nil e o cliente utls real é montado sob demanda.
	utlsClient *http.Client
	// browser é a tentativa final via navegador embutido (WebView2),
	// injetada pelo app.go; nil em testes que não exercitam o caminho.
	browser BrowserFetcher
}

func NewSyncer(sources *repository.SourcesRepository, catalog *repository.CatalogRepository, resolver TitleResolver) *Syncer {
	return &Syncer{
		sources:    sources,
		catalog:    catalog,
		resolver:   resolver,
		httpClient: newBrowserHTTPClient(),
	}
}

func NewSyncerWithHTTPClient(sources *repository.SourcesRepository, catalog *repository.CatalogRepository, resolver TitleResolver, hc *http.Client) *Syncer {
	s := NewSyncer(sources, catalog, resolver)
	if hc != nil {
		s.httpClient = hc
	}
	return s
}

// SyncSourceByID carrega a fonte pelo ID e a sincroniza.
func (s *Syncer) SyncSourceByID(ctx context.Context, sourceID string) (*SyncResult, error) {
	src, err := s.sources.GetByID(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	return s.SyncSource(ctx, src)
}

// SyncSource baixa, persiste e resolve uma fonte.
func (s *Syncer) SyncSource(ctx context.Context, src *repository.Source) (*SyncResult, error) {
	if !src.Enabled {
		return nil, fmt.Errorf("sources: fonte %q está pausada", src.ID)
	}

	var data []byte
	var err error
	if isFileURL(src.URL) {
		// Fonte importada de arquivo local: relê do disco (sem rede).
		data, err = readLocalSourceFile(src.URL)
	} else {
		data, err = s.fetchSourceBytes(ctx, src.URL)
	}
	if err != nil {
		s.markError(ctx, src.ID, err)
		return nil, err
	}
	parsed, err := parseHydraBytes(data)
	if err != nil {
		s.markError(ctx, src.ID, err)
		return nil, err
	}
	return s.persistAndResolve(ctx, src, parsed)
}

// SyncSourceFromBytes sincroniza a partir de um payload já em memória
// (ex.: arquivo JSON importado localmente), reutilizando a mesma
// transação SQLite e a resolução em lotes de 50 títulos.
func (s *Syncer) SyncSourceFromBytes(ctx context.Context, sourceID string, payload []byte) (*SyncResult, error) {
	src, err := s.sources.GetByID(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	if !src.Enabled {
		return nil, fmt.Errorf("sources: fonte %q está pausada", src.ID)
	}
	parsed, err := parseHydraBytes(payload)
	if err != nil {
		s.markError(ctx, src.ID, err)
		return nil, err
	}
	return s.persistAndResolve(ctx, src, parsed)
}

// persistAndResolve grava os itens em uma transação e resolve os títulos
// pendentes (cache local primeiro, depois lotes de 50 no mesh-server).
func (s *Syncer) persistAndResolve(ctx context.Context, src *repository.Source, parsed *ParsedSource) (*SyncResult, error) {
	items := make([]repository.SourceItem, 0, len(parsed.Downloads))
	for _, d := range parsed.Downloads {
		normalized := NormalizeTitle(d.Title)
		if normalized == "" {
			continue
		}
		urisJSON, err := json.Marshal(d.MagnetURIs)
		if err != nil {
			return nil, err
		}
		items = append(items, repository.SourceItem{
			RawTitle:        d.Title,
			NormalizedTitle: normalized,
			URIsJSON:        string(urisJSON),
			FileSize:        d.FileSize,
			UploadDate:      d.UploadDate,
		})
	}

	syncedAt := time.Now().UTC().Format(time.RFC3339)
	if err := s.sources.SyncItems(ctx, src.ID, items, syncedAt); err != nil {
		s.markError(ctx, src.ID, err)
		return nil, err
	}

	result := &SyncResult{SourceID: src.ID, ItemsCount: len(items), SyncedAt: syncedAt}
	if err := s.resolvePending(ctx, result); err != nil {
		s.markError(ctx, src.ID, err)
		return result, err
	}
	return result, nil
}

// SyncAll sincroniza todas as fontes habilitadas, continuando após falhas.
func (s *Syncer) SyncAll(ctx context.Context) ([]SyncResult, error) {
	all, err := s.sources.List(ctx)
	if err != nil {
		return nil, err
	}
	results := []SyncResult{}
	var errs []error
	for i := range all {
		if !all[i].Enabled {
			continue
		}
		res, err := s.SyncSource(ctx, &all[i])
		if res != nil {
			results = append(results, *res)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("fonte %q (%s): %w", all[i].Name, all[i].URL, err))
		}
	}
	return results, errors.Join(errs...)
}

func (s *Syncer) markError(ctx context.Context, sourceID string, err error) {
	// Contexto novo e curto: o erro original pode vir de um ctx cancelado.
	bg, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.sources.MarkSyncError(bg, sourceID, err.Error())
}

// fetchSourceBytes baixa o JSON da fonte respeitando timeout de 30s por
// tentativa HTTP e o limite de 50 MB. Cadeia de tentativas para fontes
// HTTPS barradas com 403:
//  1. HTTP/2 do Go com headers de navegador;
//  2. fallback uTLS com fingerprint Chrome (pulado quando a tentativa 1
//     já classificou um Managed Challenge — insistir só repetiria o
//     desafio sem executar JavaScript);
//  3. navegador embutido WebView2 (BrowserFetcher), que conclui o
//     desafio dentro do Chromium e captura o JSON do DOM.
func (s *Syncer) fetchSourceBytes(ctx context.Context, rawURL string) ([]byte, error) {
	client := s.httpClient
	if client == nil {
		client = newBrowserHTTPClient()
	}

	attemptCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	first, err := s.doFetch(attemptCtx, client, rawURL)
	cancel()
	if err == nil && first.status == http.StatusOK {
		return first.data, nil
	}
	logFetchResult(rawURL, "tentativa inicial", first, err)
	if err != nil {
		return nil, err
	}

	if first.status == http.StatusForbidden && isHTTPSURL(rawURL) {
		last := first
		var utlsErr error
		if !first.challenge {
			fallback, ferr := s.fallbackClient()
			if ferr != nil {
				utlsErr = ferr
			} else {
				fctx, fcancel := context.WithTimeout(ctx, fetchTimeout)
				second, ferr2 := s.doFetch(fctx, fallback, rawURL)
				fcancel()
				logFetchResult(rawURL, "fallback utls", second, ferr2)
				if ferr2 == nil && second.status == http.StatusOK {
					return second.data, nil
				}
				if ferr2 != nil {
					utlsErr = ferr2
				} else {
					last = second
				}
			}
		}

		if s.browser != nil {
			data, berr := s.fetchViaBrowser(ctx, rawURL)
			if berr == nil {
				return data, nil
			}
			browserErr := berr
			if utlsErr != nil {
				browserErr = fmt.Errorf("%w; navegador: %w", utlsErr, berr)
			}
			if last.challenge {
				return nil, &CloudflareChallengeError{
					URL: rawURL, Ray: last.cfRay, Mitigated: last.cfMitigated,
					ContentType: last.contentType, BrowserErr: browserErr,
				}
			}
			return nil, fmt.Errorf("sources: fonte %s respondeu HTTP 403%s e a verificação no navegador não concluiu: %w",
				rawURL, raySuffix(last.cfRay), browserErr)
		}

		if utlsErr != nil && !first.challenge {
			return nil, fmt.Errorf("sources: fonte %s: HTTP 403 na tentativa com navegador e fallback utls falhou: %w", rawURL, utlsErr)
		}
		if last.challenge {
			return nil, &CloudflareChallengeError{
				URL: rawURL, Ray: last.cfRay, Mitigated: last.cfMitigated,
				ContentType: last.contentType,
			}
		}
		return nil, fmt.Errorf("sources: fonte %s respondeu HTTP %d (após 403 na tentativa inicial)", rawURL, last.status)
	}

	return nil, fmt.Errorf("sources: fonte %s respondeu HTTP %d", rawURL, first.status)
}

// fetchViaBrowser executa a tentativa final no navegador embutido,
// respeitando o teto de 50 MB e o orçamento de browserFetchTimeout.
func (s *Syncer) fetchViaBrowser(ctx context.Context, rawURL string) ([]byte, error) {
	bctx, cancel := context.WithTimeout(ctx, browserFetchTimeout)
	data, err := s.browser.FetchInBrowser(bctx, rawURL)
	cancel()
	if err != nil {
		log.Printf("sources: verificação no navegador para %s falhou: %v", rawURL, err)
		return nil, err
	}
	if len(data) > maxSourceBytes {
		return nil, fmt.Errorf("sources: fonte %s excede o limite de 50 MB", rawURL)
	}
	return data, nil
}

// logFetchResult registra no launcher.log o diagnóstico de cada tentativa
// HTTP (status, Content-Type, Cf-Mitigated, CF-Ray e classificação do
// desafio), preservando no log o que a UI resume em last_error.
func logFetchResult(rawURL, attempt string, r fetchResult, err error) {
	if err != nil {
		log.Printf("sources: %s baixar %s: %v", attempt, rawURL, err)
		return
	}
	log.Printf("sources: %s %s -> HTTP %d content-type=%q cf-mitigated=%q cf-ray=%q server=%q challenge=%v",
		attempt, rawURL, r.status, r.contentType, r.cfMitigated, r.cfRay, r.server, r.challenge)
}

func isFileURL(rawURL string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(rawURL)), "file://")
}

// readLocalSourceFile lê uma fonte file:///<caminho> do disco (teto de 50 MB).
func readLocalSourceFile(rawURL string) ([]byte, error) {
	trimmed := strings.TrimSpace(rawURL)
	// Remove o esquema: file:///C:/... → C:/... (Windows) ou
	// file:///home/... → /home/... (Linux, mantém a barra inicial).
	rest := trimmed[len("file://"):]
	if len(rest) >= 3 && rest[0] == '/' && rest[2] == ':' &&
		((rest[1] >= 'A' && rest[1] <= 'Z') || (rest[1] >= 'a' && rest[1] <= 'z')) {
		rest = rest[1:]
	}
	path := filepath.FromSlash(rest)
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("sources: abrir fonte local %s: %w", path, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSourceBytes+1))
	if err != nil {
		return nil, fmt.Errorf("sources: ler fonte local %s: %w", path, err)
	}
	if len(data) > maxSourceBytes {
		return nil, fmt.Errorf("sources: fonte local %s excede o limite de 50 MB", path)
	}
	return data, nil
}

func truncateErrorText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

func isHTTPSURL(rawURL string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(rawURL)), "https://")
}

// fallbackClient devolve o cliente da tentativa 2: o override injetado
// (testes) ou um cliente utls Chrome real montado sob demanda.
func (s *Syncer) fallbackClient() (*http.Client, error) {
	if s.utlsClient != nil {
		return s.utlsClient, nil
	}
	return newUTLSHTTPClient()
}

// fetchResult resume uma resposta HTTP de fonte preservando os cabeçalhos
// diagnósticos do Cloudflare (Cf-Mitigated, CF-Ray, Content-Type, Server)
// e um trecho inicial do corpo para classificar desafios.
type fetchResult struct {
	data        []byte
	status      int
	contentType string
	cfMitigated string
	cfRay       string
	server      string
	snippet     string
	challenge   bool
}

// detectCloudflareChallenge reconhece a página de Managed Challenge:
// header Cf-Mitigated ou marcadores do HTML de desafio (_cf_chl_opt,
// "Just a moment...", assets de challenges.cloudflare.com).
func detectCloudflareChallenge(r fetchResult) bool {
	if strings.EqualFold(strings.TrimSpace(r.cfMitigated), "challenge") {
		return true
	}
	s := r.snippet
	if strings.Contains(s, "_cf_chl_opt") || strings.Contains(s, "Just a moment") {
		return true
	}
	return strings.EqualFold(r.server, "cloudflare") &&
		strings.Contains(r.contentType, "text/html") &&
		strings.Contains(s, "challenges.cloudflare.com")
}

// doFetch executa um GET com headers de navegador. Em HTTP != 200 devolve
// o fetchResult diagnóstico (com snippet inicial do corpo); em 200 devolve
// os bytes (respeitando o teto de 50 MB).
func (s *Syncer) doFetch(ctx context.Context, client *http.Client, rawURL string) (fetchResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fetchResult{}, err
	}
	applyBrowserHeaders(req)

	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return fetchResult{}, ctx.Err()
		}
		// Trunca o texto do erro de transporte: falhas de parse despejam
		// frames crus na mensagem (ex.: "malformed HTTP response \x00\x00…"),
		// o que polui a UI. O log completo continua no launcher.log.
		return fetchResult{}, fmt.Errorf("sources: baixar fonte %s: %s", rawURL, truncateErrorText(err.Error(), 280))
	}
	defer resp.Body.Close()

	res := fetchResult{
		status:      resp.StatusCode,
		contentType: resp.Header.Get("Content-Type"),
		cfMitigated: resp.Header.Get("Cf-Mitigated"),
		cfRay:       resp.Header.Get("CF-RAY"),
		server:      resp.Header.Get("Server"),
	}
	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		res.snippet = string(snippet)
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		res.challenge = detectCloudflareChallenge(res)
		return res, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSourceBytes+1))
	if err != nil {
		return res, fmt.Errorf("sources: ler fonte %s: %w", rawURL, err)
	}
	if len(data) > maxSourceBytes {
		return res, fmt.Errorf("sources: fonte %s excede o limite de 50 MB", rawURL)
	}
	res.data = data
	return res, nil
}

// resolvePending vincula títulos sem steam_app_id: primeiro o cache local,
// depois o mesh-server em lotes de até 50 títulos sanitizados.
func (s *Syncer) resolvePending(ctx context.Context, result *SyncResult) error {
	pending, err := s.sources.DistinctNormalizedTitlesWithoutAppID(ctx)
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}

	misses := []string{}
	for _, title := range pending {
		cached, err := s.catalog.GetByNormalizedTitle(ctx, title)
		if err != nil && !errors.Is(err, repository.ErrNotFound) {
			return err
		}
		if cached != nil {
			if _, err := s.sources.SetAppIDByNormalizedTitle(ctx, title, cached.SteamAppID); err != nil {
				return err
			}
			result.CacheHits++
			continue
		}
		misses = append(misses, title)
	}

	if len(misses) == 0 || s.resolver == nil {
		result.Unresolved += len(misses)
		return nil
	}

	totalBatches := (len(misses) + batchSize - 1) / batchSize
	failedBatches := 0
	var firstErr error
	batchIndex := 0
	for start := 0; start < len(misses); start += batchSize {
		batchIndex++
		end := min(start+batchSize, len(misses))
		batch := misses[start:end]

		resp, err := s.resolver.ResolveTitles(ctx, batch)
		result.ResolverCalls++
		if err != nil {
			// Resiliência parcial: um lote falho não aborta os demais.
			// Registra o erro, aguarda 500ms e continua; cada lote
			// bem-sucedido é persistido logo em seguida. Ao final, o
			// resumo vai para last_error via partialResolveError.
			failedBatches++
			result.Unresolved += len(batch)
			if firstErr == nil {
				firstErr = err
			}
			log.Printf("sources: lote %d/%d de títulos falhou ao resolver no mesh-server: %v (aguardando 500ms e continuando)", batchIndex, totalBatches, err)
			if batchIndex < totalBatches {
				select {
				case <-time.After(500 * time.Millisecond):
				case <-ctx.Done():
					return &partialResolveError{FailedBatches: failedBatches, TotalBatches: totalBatches, FirstErr: firstErr}
				}
			}
			continue
		}

		games := make([]repository.CatalogGame, 0, len(resp.Resolved))
		for _, normalized := range batch {
			resolved, ok := resp.Resolved[normalized]
			if !ok {
				result.Unresolved++
				continue
			}
			games = append(games, catalogGameFromResolved(resolved))
			if _, err := s.sources.SetAppIDByNormalizedTitle(ctx, normalized, resolved.SteamAppID); err != nil {
				return err
			}
			result.Resolved++
		}
		if len(games) > 0 {
			if err := s.catalog.UpsertBatch(ctx, games); err != nil {
				return err
			}
		}
	}
	if failedBatches > 0 {
		return &partialResolveError{FailedBatches: failedBatches, TotalBatches: totalBatches, FirstErr: firstErr}
	}
	return nil
}

func catalogGameFromResolved(r serverclient.ResolvedGame) repository.CatalogGame {
	genres, _ := json.Marshal(orEmpty(r.Genres))
	winPaths, _ := json.Marshal(orEmpty(r.SavePathsWin))
	linuxPaths, _ := json.Marshal(orEmpty(r.SavePathsLinux))
	return repository.CatalogGame{
		SteamAppID:         r.SteamAppID,
		Title:              r.Title,
		Slug:               strings.TrimSpace(r.Slug),
		CoverURL:           r.CoverURL,
		BannerURL:          r.BannerURL,
		ScreenshotsJSON:    "[]",
		GenresJSON:         string(genres),
		ReleaseYear:        r.ReleaseYear,
		SavePathsWinJSON:   string(winPaths),
		SavePathsLinuxJSON: string(linuxPaths),
	}
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
