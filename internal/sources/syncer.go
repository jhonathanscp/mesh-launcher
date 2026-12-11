package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// fetchMeta preserva os cabeçalhos relevantes de uma tentativa HTTP
// malsucedida para classificação do erro (Cloudflare) e diagnóstico.
// Antes, doFetch descartava corpo e cabeçalhos, restando apenas o
// status — o que escondia o Managed Challenge por trás de um "HTTP 403".
type fetchMeta struct {
	cfMitigated  string
	cfRay        string
	contentType  string
	challengeBody bool // corpo contém a página de desafio (_cf_chl_opt / "Just a moment...")
}

func (m fetchMeta) isCloudflareChallenge() bool {
	return m.challengeBody || strings.EqualFold(strings.TrimSpace(m.cfMitigated), "challenge")
}

// describe devolve "Cf-Mitigated: …; CF-Ray: …; Content-Type: …" apenas
// com os campos presentes, para compor a mensagem em PT-BR do last_error.
func (m fetchMeta) describe() string {
	var parts []string
	if m.cfMitigated != "" {
		parts = append(parts, "Cf-Mitigated: "+m.cfMitigated)
	}
	if m.cfRay != "" {
		parts = append(parts, "CF-Ray: "+m.cfRay)
	}
	if m.contentType != "" {
		parts = append(parts, "Content-Type: "+m.contentType)
	}
	return strings.Join(parts, "; ")
}

// cloudflareChallengeError monta a mensagem clara exibida ao usuário
// (coluna last_error) quando a fonte está atrás de Managed Challenge.
func cloudflareChallengeError(rawURL string, status int, meta fetchMeta) error {
	if desc := meta.describe(); desc != "" {
		return fmt.Errorf("sources: fonte %s respondeu HTTP %d — Cloudflare exigiu verificação (Managed Challenge; %s). Conclua a verificação no navegador ou importe o JSON localmente", rawURL, status, desc)
	}
	return fmt.Errorf("sources: fonte %s respondeu HTTP %d — Cloudflare exigiu verificação (Managed Challenge). Conclua a verificação no navegador ou importe o JSON localmente", rawURL, status)
}

// fetchSourceBytes baixa o JSON da fonte respeitando timeout de 30s e o
// limite de 50 MB. Tentativa 1: HTTP/2 com headers de navegador. Se a
// fonte HTTPS responder 403 (Cloudflare bloqueando o fingerprint/TLS),
// tenta automaticamente o fallback com fingerprint Chrome via utls.
// Se ambas as tentativas caírem em Managed Challenge, devolve erro
// classificado preservando Cf-Mitigated/CF-Ray/Content-Type.
func (s *Syncer) fetchSourceBytes(ctx context.Context, rawURL string) ([]byte, error) {
	client := s.httpClient
	if client == nil {
		client = newBrowserHTTPClient()
	}

	attemptCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	data, status, meta, err := s.doFetch(attemptCtx, client, rawURL)
	cancel()
	if err == nil && status == http.StatusOK {
		return data, nil
	}

	if status == http.StatusForbidden && isHTTPSURL(rawURL) {
		fallback, ferr := s.fallbackClient()
		if ferr == nil {
			fctx, fcancel := context.WithTimeout(ctx, fetchTimeout)
			fdata, fstatus, fmeta, ferr2 := s.doFetch(fctx, fallback, rawURL)
			fcancel()
			if ferr2 == nil && fstatus == http.StatusOK {
				return fdata, nil
			}
			if ferr2 != nil {
				if meta.isCloudflareChallenge() {
					return nil, fmt.Errorf("%w (fallback utls falhou: %v)", cloudflareChallengeError(rawURL, status, meta), ferr2)
				}
				return nil, fmt.Errorf("sources: fonte %s: HTTP 403 na tentativa com navegador e fallback utls falhou: %w", rawURL, ferr2)
			}
			effective := fmeta
			if !effective.isCloudflareChallenge() && meta.isCloudflareChallenge() {
				effective = meta
			}
			if effective.isCloudflareChallenge() {
				return nil, cloudflareChallengeError(rawURL, fstatus, effective)
			}
			return nil, fmt.Errorf("sources: fonte %s respondeu HTTP %d na tentativa inicial e no fallback utls", rawURL, fstatus)
		}
		if meta.isCloudflareChallenge() {
			return nil, fmt.Errorf("%w (fallback utls não pôde ser montado: %v)", cloudflareChallengeError(rawURL, status, meta), ferr)
		}
		return nil, fmt.Errorf("sources: fonte %s respondeu HTTP 403 e o fallback utls não pôde ser montado: %w", rawURL, ferr)
	}

	if err != nil {
		return nil, err
	}
	if meta.isCloudflareChallenge() {
		return nil, cloudflareChallengeError(rawURL, status, meta)
	}
	return nil, fmt.Errorf("sources: fonte %s respondeu HTTP %d", rawURL, status)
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

// doFetch executa um GET com headers de navegador. Em HTTP != 200 devolve
// (nil, status, meta, nil) preservando Cf-Mitigated/CF-Ray/Content-Type e
// a detecção da página de desafio no corpo; em 200 devolve os bytes
// (respeitando o teto de 50 MB).
func (s *Syncer) doFetch(ctx context.Context, client *http.Client, rawURL string) ([]byte, int, fetchMeta, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, fetchMeta{}, err
	}
	applyBrowserHeaders(req)

	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, 0, fetchMeta{}, ctx.Err()
		}
		// Trunca o texto do erro de transporte: falhas de parse despejam
		// frames crus na mensagem (ex.: "malformed HTTP response \x00\x00…"),
		// o que polui a UI. O log completo continua no launcher.log.
		return nil, 0, fetchMeta{}, fmt.Errorf("sources: baixar fonte %s: %s", rawURL, truncateErrorText(err.Error(), 280))
	}
	defer resp.Body.Close()

	meta := fetchMeta{
		cfMitigated: resp.Header.Get("Cf-Mitigated"),
		cfRay:       resp.Header.Get("CF-RAY"),
		contentType: resp.Header.Get("Content-Type"),
	}

	if resp.StatusCode != http.StatusOK {
		// Lê um trecho do corpo apenas para detectar a página de desafio
		// ("Just a moment..." / _cf_chl_opt) quando o cabeçalho Cf-Mitigated
		// não vem presente; nada disso é persistido como item de fonte.
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if strings.Contains(string(snippet), "_cf_chl_opt") || strings.Contains(string(snippet), "Just a moment...") {
			meta.challengeBody = true
		}
		return nil, resp.StatusCode, meta, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSourceBytes+1))
	if err != nil {
		return nil, resp.StatusCode, meta, fmt.Errorf("sources: ler fonte %s: %w", rawURL, err)
	}
	if len(data) > maxSourceBytes {
		return nil, resp.StatusCode, meta, fmt.Errorf("sources: fonte %s excede o limite de 50 MB", rawURL)
	}
	return data, resp.StatusCode, meta, nil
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
	var firstResolveErr error
	for start := 0; start < len(misses); start += batchSize {
		end := min(start+batchSize, len(misses))
		batch := misses[start:end]

		resp, err := s.resolver.ResolveTitles(ctx, batch)
		result.ResolverCalls++
		if err != nil {
			// Resiliência parcial: a falha de um lote não interrompe os
			// seguintes. Os lotes bem-sucedidos já foram persistidos;
			// ao final, last_error recebe apenas o resumo da falha.
			if firstResolveErr == nil {
				firstResolveErr = err
			}
			failedBatches++
			result.Unresolved += len(batch)
			if end < len(misses) {
				select {
				case <-time.After(500 * time.Millisecond):
				case <-ctx.Done():
					return fmt.Errorf("sources: falha parcial na resolução de títulos no mesh-server: %d de %d lote(s) falharam (primeiro erro: %w); contexto encerrado (%v)", failedBatches, totalBatches, firstResolveErr, ctx.Err())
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
		// Apenas o resumo vai para last_error (via markError no chamador);
		// %w preserva o erro original para errors.Is (ex.: ErrOffline).
		return fmt.Errorf("sources: falha parcial na resolução de títulos no mesh-server: %d de %d lote(s) de 50 falharam (primeiro erro: %w); os lotes bem-sucedidos foram persistidos", failedBatches, totalBatches, firstResolveErr)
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
