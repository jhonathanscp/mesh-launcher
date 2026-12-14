package serverclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// TokenStore é a persistência mínima de tokens que o cliente precisa.
// *config.Manager satisfaz esta interface.
type TokenStore interface {
	AccessToken() string
	RefreshToken() string
	SetTokens(accessToken, refreshToken string) error
}

// Timeouts padrão por requisição. Sem eles, uma resposta travada do
// servidor deixava a promise do Wails pendente para sempre (o spinner de
// sincronização nunca encerrava). Chamadores com deadline próprio (ex.: o
// syncer, que envelopa cada lote de resolve) não são encurtados.
const (
	defaultRequestTimeout = 120 * time.Second
	resolveRequestTimeout = 180 * time.Second
	healthRequestTimeout  = 15 * time.Second
	longRequestTimeout    = 10 * time.Minute // upload/download de saves (.zip)
)

// withTimeoutIfNoDeadline applies d unless ctx already carries a deadline.
func withTimeoutIfNoDeadline(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

// cancelBody cancela o contexto derivado quando o corpo é fechado, para o
// timeout de doRaw não matar leituras do chamador (upload/download).
type cancelBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelBody) Close() error {
	defer b.cancel()
	return b.ReadCloser.Close()
}

// wrapAuthError classifica um *ApiError 401/403 nas sentinelas de sessão.
func wrapAuthError(err error) error {
	if err == nil {
		return nil
	}
	var apiErr *ApiError
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case http.StatusUnauthorized:
			return fmt.Errorf("%w: %w", ErrUnauthorized, err)
		case http.StatusForbidden:
			return fmt.Errorf("%w: %w", ErrForbidden, err)
		}
	}
	return err
}

// bodyFactory cria um corpo novo a cada tentativa (retry após refresh),
// retornando o reader e o Content-Type apropriado.
type bodyFactory func() (io.ReadCloser, string, error)

func jsonBody(v any) bodyFactory {
	return func() (io.ReadCloser, string, error) {
		data, err := json.Marshal(v)
		if err != nil {
			return nil, "", err
		}
		return io.NopCloser(bytes.NewReader(data)), "application/json", nil
	}
}

func noBody() (io.ReadCloser, string, error) { return nil, "", nil }

// Client é um cliente HTTP tipado para o mesh-server (docs/API_CONTRACT.md).
type Client struct {
	mu         sync.RWMutex
	baseURL    string
	httpClient *http.Client
	tokens     TokenStore

	refreshMu sync.Mutex
}

// New cria um client para baseURL (ex.: "https://mesh.dinolabz.duckdns.org").
// tokens pode ser nil para uso sem autenticação.
func New(baseURL string, tokens TokenStore) *Client {
	return &Client{
		baseURL:    normalizeBaseURL(baseURL),
		httpClient: &http.Client{},
		tokens:     tokens,
	}
}

// NewWithHTTPClient cria um client com um http.Client customizado (testes).
func NewWithHTTPClient(baseURL string, tokens TokenStore, hc *http.Client) *Client {
	c := New(baseURL, tokens)
	if hc != nil {
		c.httpClient = hc
	}
	return c
}

func normalizeBaseURL(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), "/")
}

// SetBaseURL troca a URL base (usado quando o usuário salva outra URL nas configs).
func (c *Client) SetBaseURL(baseURL string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.baseURL = normalizeBaseURL(baseURL)
}

// BaseURL retorna a URL base corrente (sem barra final).
func (c *Client) BaseURL() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.baseURL
}

// --- núcleo HTTP com auto-refresh ---

// do executa a requisição, decodifica o JSON de sucesso em out (se não-nil)
// e trata 204 No Content. Em 401 de rota autenticada, renova o par de tokens
// via POST /api/v1/auth/refresh (Mutex + rechecagem) e tenta uma única vez mais.
func (c *Client) do(ctx context.Context, method, path string, auth bool, factory bodyFactory, out any) error {
	resp, err := c.doRaw(ctx, method, path, auth, factory)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: %w", ErrOffline, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("serverclient: decodificar resposta de %s: %w", path, err)
	}
	return nil
}

// doRaw executa a requisição e, em sucesso (2xx ou 304), devolve a resposta
// aberta para o chamador ler/fechar. Erros viram *ApiError; transporte vira
// ErrOffline.
func (c *Client) doRaw(ctx context.Context, method, path string, auth bool, factory bodyFactory) (*http.Response, error) {
	return c.doRawWithHeaders(ctx, method, path, auth, factory, nil)
}

func (c *Client) doRawWithHeaders(ctx context.Context, method, path string, auth bool, factory bodyFactory, extraHeaders map[string]string) (*http.Response, error) {
	// Timeout padrão: nenhuma chamada pode ficar pendente indefinidamente.
	// Em sucesso, o cancelamento é transferido ao corpo da resposta
	// (cancelBody dispara ao fechar); em erro, cancelamos aqui mesmo.
	ctx, cancel := withTimeoutIfNoDeadline(ctx, defaultRequestTimeout)
	if factory == nil {
		factory = noBody
	}
	var staleAccess string
	if auth && c.tokens != nil {
		staleAccess = c.tokens.AccessToken()
	}

	for attempt := 0; attempt < 2; attempt++ {
		body, contentType, err := factory()
		if err != nil {
			cancel()
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, method, c.BaseURL()+path, body)
		if body != nil {
			defer body.Close()
		}
		if err != nil {
			cancel()
			return nil, err
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		req.Header.Set("Accept", "application/json")
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		if auth && c.tokens != nil {
			if tok := c.tokens.AccessToken(); tok != "" {
				req.Header.Set("Authorization", "Bearer "+tok)
			}
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			cancel()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("%w: %w", ErrOffline, err)
		}

		if resp.StatusCode == http.StatusUnauthorized && auth && attempt == 0 {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if rerr := c.refreshAfter401(ctx, staleAccess); rerr != nil {
				cancel()
				return nil, rerr
			}
			continue
		}

		if resp.StatusCode == http.StatusNotModified {
			resp.Body = &cancelBody{ReadCloser: resp.Body, cancel: cancel}
			return resp, nil
		}

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			apiErr := parseApiError(resp)
			resp.Body.Close()
			cancel()
			if auth && resp.StatusCode == http.StatusUnauthorized {
				// Refresh já tentado (ou indisponível) e o servidor ainda
				// rejeita: a sessão salva não vale mais — limpar tokens.
				c.clearTokens()
				return nil, wrapAuthError(apiErr)
			}
			return nil, apiErr
		}
		resp.Body = &cancelBody{ReadCloser: resp.Body, cancel: cancel}
		return resp, nil
	}
	cancel()
	c.clearTokens()
	return nil, fmt.Errorf("%w: sessão expirada; faça login novamente", ErrUnauthorized)
}

// refreshAfter401 renova o par de tokens uma única vez, mesmo sob concorrência:
// o Mutex serializa as chamadas e a rechecagem do access token evita refresh
// duplicado quando outra goroutine já renovou.
func (c *Client) refreshAfter401(ctx context.Context, staleAccess string) error {
	if c.tokens == nil {
		return fmt.Errorf("%w: não autenticado", ErrUnauthorized)
	}
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	if current := c.tokens.AccessToken(); current != "" && current != staleAccess {
		return nil // outra goroutine já renovou
	}
	refreshToken := c.tokens.RefreshToken()
	if refreshToken == "" {
		c.clearTokensLocked()
		return fmt.Errorf("%w: sessão expirada; faça login novamente", ErrUnauthorized)
	}
	auth, err := c.refreshLocked(ctx, refreshToken)
	if err != nil {
		if IsAuthError(err) {
			// Refresh rejeitado (401/403): a sessão foi revogada/expirou.
			c.clearTokensLocked()
			return wrapAuthError(err)
		}
		return err
	}
	return c.persistTokens(auth)
}

// clearTokensLocked apaga o par persistido. O chamador pode ou não segurar
// refreshMu; SetTokens do config.Manager é seguro concorrentemente.
func (c *Client) clearTokensLocked() { c.clearTokens() }

// ClearSession limpa os tokens persistidos (sessão revogada/expirada ou
// logout). Idempotente.
func (c *Client) ClearSession() { c.clearTokens() }

func (c *Client) clearTokens() {
	if c.tokens == nil {
		return
	}
	_ = c.tokens.SetTokens("", "")
}

// HasSession reports whether any token is saved locally.
func (c *Client) HasSession() bool {
	if c.tokens == nil {
		return false
	}
	return c.tokens.AccessToken() != "" || c.tokens.RefreshToken() != ""
}

// AccessTokenForRequest devolve um access token utilizável: o atual, ou um
// recém-renovado via refresh token quando não há access salvo. Usado pelo
// sincronizador de fontes apenas para downloads do próprio servidor.
func (c *Client) AccessTokenForRequest(ctx context.Context) (string, error) {
	if c.tokens == nil {
		return "", nil
	}
	if tok := c.tokens.AccessToken(); tok != "" {
		return tok, nil
	}
	if c.tokens.RefreshToken() == "" {
		return "", nil
	}
	return c.ForceRefreshAccessToken(ctx)
}

// ForceRefreshAccessToken força um refresh do par de tokens e devolve o novo
// access token. Em 401/403 do refresh, limpa a sessão e classifica o erro.
func (c *Client) ForceRefreshAccessToken(ctx context.Context) (string, error) {
	if c.tokens == nil {
		return "", fmt.Errorf("%w: não autenticado", ErrUnauthorized)
	}
	ctx, cancel := withTimeoutIfNoDeadline(ctx, defaultRequestTimeout)
	defer cancel()
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	refreshToken := c.tokens.RefreshToken()
	if refreshToken == "" {
		c.clearTokensLocked()
		return "", fmt.Errorf("%w: sessão expirada; faça login novamente", ErrUnauthorized)
	}
	auth, err := c.refreshLocked(ctx, refreshToken)
	if err != nil {
		if IsAuthError(err) {
			c.clearTokensLocked()
			return "", wrapAuthError(err)
		}
		return "", err
	}
	if err := c.persistTokens(auth); err != nil {
		return "", err
	}
	if auth == nil {
		return "", fmt.Errorf("%w: sessão expirada; faça login novamente", ErrUnauthorized)
	}
	return auth.AccessToken, nil
}

// refreshLocked chama POST /api/v1/auth/refresh sem interceptação recursiva.
// O chamador deve segurar refreshMu.
func (c *Client) refreshLocked(ctx context.Context, refreshToken string) (*AuthResponse, error) {
	body := struct {
		RefreshToken string `json:"refresh_token"`
	}{RefreshToken: refreshToken}

	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.BaseURL()+"/api/v1/auth/refresh", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %w", ErrOffline, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseApiError(resp)
	}
	var auth AuthResponse
	if err := json.NewDecoder(resp.Body).Decode(&auth); err != nil {
		return nil, fmt.Errorf("serverclient: decodificar refresh: %w", err)
	}
	return &auth, nil
}

func (c *Client) persistTokens(auth *AuthResponse) error {
	if auth == nil || c.tokens == nil {
		return nil
	}
	if auth.AccessToken == "" && auth.RefreshToken == "" {
		return nil
	}
	return c.tokens.SetTokens(auth.AccessToken, auth.RefreshToken)
}

func parseApiError(resp *http.Response) error {
	const maxErrBody = 1 << 20
	data, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrBody))

	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(data, &envelope)

	code := envelope.Error.Code
	if code == "" {
		code = defaultCodeForStatus(resp.StatusCode)
	}
	msg := envelope.Error.Message
	if msg == "" {
		msg = http.StatusText(resp.StatusCode)
	}
	return &ApiError{StatusCode: resp.StatusCode, Code: code, Message: msg}
}

// --- Sistema & Releases ---

// Health chama GET /health (fora do prefixo /api/v1, sem autenticação).
func (c *Client) Health(ctx context.Context) (*HealthResponse, error) {
	ctx, cancel := withTimeoutIfNoDeadline(ctx, healthRequestTimeout)
	defer cancel()
	var out HealthResponse
	if err := c.do(ctx, http.MethodGet, "/health", false, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetLatestRelease chama GET /api/v1/releases/latest.
func (c *Client) GetLatestRelease(ctx context.Context) (*LatestRelease, error) {
	var out LatestRelease
	if err := c.do(ctx, http.MethodGet, "/api/v1/releases/latest", false, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// --- Autenticação & Perfil ---

type registerRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type loginRequest struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

// Register chama POST /api/v1/auth/register e persiste os tokens recebidos.
func (c *Client) Register(ctx context.Context, username, email, password string) (*AuthResponse, error) {
	var out AuthResponse
	body := registerRequest{Username: username, Email: email, Password: password}
	if err := c.do(ctx, http.MethodPost, "/api/v1/auth/register", false, jsonBody(body), &out); err != nil {
		return nil, err
	}
	if err := c.persistTokens(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Login chama POST /api/v1/auth/login e persiste os tokens recebidos.
func (c *Client) Login(ctx context.Context, login, password string) (*AuthResponse, error) {
	var out AuthResponse
	body := loginRequest{Login: login, Password: password}
	if err := c.do(ctx, http.MethodPost, "/api/v1/auth/login", false, jsonBody(body), &out); err != nil {
		return nil, err
	}
	if err := c.persistTokens(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RefreshToken chama POST /api/v1/auth/refresh com o token informado,
// persiste o novo par e o retorna. Serializado pelo mesmo Mutex do auto-refresh.
func (c *Client) RefreshToken(ctx context.Context, refreshToken string) (*AuthResponse, error) {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	auth, err := c.refreshLocked(ctx, refreshToken)
	if err != nil {
		if IsAuthError(err) {
			c.clearTokensLocked()
			return nil, wrapAuthError(err)
		}
		return nil, err
	}
	if err := c.persistTokens(auth); err != nil {
		return nil, err
	}
	return auth, nil
}

// GetMe chama GET /api/v1/auth/me (autenticado, com auto-refresh em 401).
func (c *Client) GetMe(ctx context.Context) (*User, error) {
	var out User
	if err := c.do(ctx, http.MethodGet, "/api/v1/auth/me", true, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// ChangePassword chama PATCH /api/v1/auth/password (204 No Content).
func (c *Client) ChangePassword(ctx context.Context, currentPassword, newPassword string) error {
	body := changePasswordRequest{CurrentPassword: currentPassword, NewPassword: newPassword}
	return c.do(ctx, http.MethodPatch, "/api/v1/auth/password", true, jsonBody(body), nil)
}

// --- Catálogo ---

type resolveRequest struct {
	Titles []string `json:"titles"`
}

// ResolveTitles chama POST /api/v1/catalog/resolve. Valida localmente que o
// lote tenha entre 1 e 50 títulos ANTES de qualquer requisição. O payload
// contém exclusivamente títulos sanitizados — nunca magnets, infohashes ou URLs.
func (c *Client) ResolveTitles(ctx context.Context, titles []string) (*ResolveResponse, error) {
	if len(titles) < 1 || len(titles) > 50 {
		return nil, fmt.Errorf("%w: recebidos %d títulos", ErrInvalidBatchSize, len(titles))
	}
	// Timeout generoso por lote (o servidor pode consultar provedores para
	// títulos inéditos), mas sempre finito — nunca pendente para sempre.
	ctx, cancel := withTimeoutIfNoDeadline(ctx, resolveRequestTimeout)
	defer cancel()
	var out ResolveResponse
	if err := c.do(ctx, http.MethodPost, "/api/v1/catalog/resolve", true, jsonBody(resolveRequest{Titles: titles}), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SearchGames chama GET /api/v1/games com q/genre/limit/offset opcionais.
func (c *Client) SearchGames(ctx context.Context, query, genre string, limit, offset int) (*SearchGamesResponse, error) {
	q := url.Values{}
	if query != "" {
		q.Set("q", query)
	}
	if genre != "" {
		q.Set("genre", genre)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	path := "/api/v1/games"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out SearchGamesResponse
	if err := c.do(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetGameDetails chama GET /api/v1/games/{appId}.
func (c *Client) GetGameDetails(ctx context.Context, appID int64) (*GameDetails, error) {
	var out GameDetails
	path := fmt.Sprintf("/api/v1/games/%d", appID)
	if err := c.do(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// --- Espelhos de fontes do servidor ---

// ListAvailableMirrors chama GET /api/v1/mirrors (autenticado): fontes
// espelhadas disponíveis no mesh-server, ordenadas por nome. A resposta
// nunca contém upstream_url (apenas metadados seguros + mirror_path).
func (c *Client) ListAvailableMirrors(ctx context.Context) ([]AvailableMirror, error) {
	var out AvailableMirrorsResponse
	if err := c.do(ctx, http.MethodGet, "/api/v1/mirrors", true, nil, &out); err != nil {
		return nil, err
	}
	if out.Mirrors == nil {
		out.Mirrors = []AvailableMirror{}
	}
	return out.Mirrors, nil
}

// SyncCatalog chama GET /api/v1/catalog/sync (autenticado, com auto-refresh
// em 401). since="" sincroniza tudo; etag!="" é enviado como If-None-Match
// e um 304 volta como NotModified=true com Items vazio.
func (c *Client) SyncCatalog(ctx context.Context, since string, afterID int64, etag string) (*CatalogSyncResult, error) {
	q := url.Values{}
	q.Set("limit", "2000")
	if strings.TrimSpace(since) != "" {
		q.Set("since", since)
	}
	if afterID > 0 {
		q.Set("after_id", strconv.FormatInt(afterID, 10))
	}
	path := "/api/v1/catalog/sync?" + q.Encode()

	var headers map[string]string
	if strings.TrimSpace(etag) != "" {
		headers = map[string]string{"If-None-Match": etag}
	}
	resp, err := c.doRawWithHeaders(ctx, http.MethodGet, path, true, nil, headers)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	result := &CatalogSyncResult{ETag: resp.Header.Get("ETag"), Items: []CatalogSyncItem{}}
	if resp.StatusCode == http.StatusNotModified {
		result.NotModified = true
		return result, nil
	}
	var page CatalogSyncPage
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("serverclient: decodificar sync do catálogo: %w", err)
	}
	result.Items = page.Items
	if result.Items == nil {
		result.Items = []CatalogSyncItem{}
	}
	result.HasMore = page.HasMore
	result.NextAfterID = page.NextAfterID
	result.ServerTime = page.ServerTime
	return result, nil
}

// GetCatalogGameDetails chama GET /api/v1/catalog/{appId} (autenticado):
// payload completo (descrição/screenshots) para carregamento sob demanda.
func (c *Client) GetCatalogGameDetails(ctx context.Context, appID int64) (*GameDetails, error) {
	var out GameDetails
	path := fmt.Sprintf("/api/v1/catalog/%d", appID)
	if err := c.do(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// --- Biblioteca ---

// GetLibrary chama GET /api/v1/library (autenticado).
func (c *Client) GetLibrary(ctx context.Context) (*LibraryResponse, error) {
	var out LibraryResponse
	if err := c.do(ctx, http.MethodGet, "/api/v1/library", true, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type upsertLibraryGameRequest struct {
	PlaytimeMinutes int64   `json:"playtime_minutes"`
	LastPlayedAt    *string `json:"last_played_at,omitempty"`
}

// UpsertLibraryGame chama PUT /api/v1/library/{appId}. last_played_at é
// omitido do JSON quando lastPlayedAt é zero.
func (c *Client) UpsertLibraryGame(ctx context.Context, appID int64, playtimeMinutes int64, lastPlayedAt time.Time) (*UpsertLibraryGameResponse, error) {
	body := upsertLibraryGameRequest{PlaytimeMinutes: playtimeMinutes}
	if !lastPlayedAt.IsZero() {
		s := lastPlayedAt.UTC().Format(time.RFC3339)
		body.LastPlayedAt = &s
	}
	var out UpsertLibraryGameResponse
	path := fmt.Sprintf("/api/v1/library/%d", appID)
	if err := c.do(ctx, http.MethodPut, path, true, jsonBody(body), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// --- Cloud Saves ---

// GetSavesOverview chama GET /api/v1/saves (autenticado).
func (c *Client) GetSavesOverview(ctx context.Context) (*SavesOverview, error) {
	var out SavesOverview
	if err := c.do(ctx, http.MethodGet, "/api/v1/saves", true, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetGameSnapshots chama GET /api/v1/saves/{appId} (autenticado).
// Jogo sem snapshots ainda é uma lista vazia válida: um 404 de
// servidores antigos (pré-fix) também vira lista vazia aqui, para a UI
// nunca mostrar erro técnico por estado vazio normal.
func (c *Client) GetGameSnapshots(ctx context.Context, appID int64) (*GameSnapshotsResponse, error) {
	var out GameSnapshotsResponse
	path := fmt.Sprintf("/api/v1/saves/%d", appID)
	if err := c.do(ctx, http.MethodGet, path, true, nil, &out); err != nil {
		if IsNotFound(err) {
			return &GameSnapshotsResponse{SteamAppID: appID, Snapshots: []SaveSnapshot{}}, nil
		}
		return nil, err
	}
	if out.Snapshots == nil {
		out.Snapshots = []SaveSnapshot{}
	}
	return &out, nil
}

// UploadSaveZip chama POST /api/v1/saves/{appId} em multipart/form-data
// (campos file + note). O arquivo é relido a cada tentativa, então o retry
// após refresh JWT funciona. O contrato limita a 100 MB.
func (c *Client) UploadSaveZip(ctx context.Context, appID int64, zipPath, note string) (*UploadSaveResponse, error) {
	ctx, cancel := withTimeoutIfNoDeadline(ctx, longRequestTimeout)
	defer cancel()
	factory := func() (io.ReadCloser, string, error) {
		f, err := os.Open(zipPath)
		if err != nil {
			return nil, "", err
		}
		defer f.Close()

		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		part, err := w.CreateFormFile("file", filepath.Base(zipPath))
		if err != nil {
			return nil, "", err
		}
		if _, err := io.Copy(part, f); err != nil {
			return nil, "", err
		}
		if note != "" {
			if err := w.WriteField("note", note); err != nil {
				return nil, "", err
			}
		}
		if err := w.Close(); err != nil {
			return nil, "", err
		}
		return io.NopCloser(bytes.NewReader(buf.Bytes())), w.FormDataContentType(), nil
	}

	var out UploadSaveResponse
	path := fmt.Sprintf("/api/v1/saves/%d", appID)
	if err := c.do(ctx, http.MethodPost, path, true, factory, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DownloadSnapshotZip chama GET /api/v1/saves/{appId}/{snapshotId}/download
// e grava o binário em destPath (criando o diretório pai, se preciso).
// Em erro HTTP, destPath não é criado/alterado.
func (c *Client) DownloadSnapshotZip(ctx context.Context, appID int64, snapshotID, destPath string) error {
	ctx, cancel := withTimeoutIfNoDeadline(ctx, longRequestTimeout)
	defer cancel()
	path := fmt.Sprintf("/api/v1/saves/%d/%s/download", appID, url.PathEscape(snapshotID))
	resp, err := c.doRaw(ctx, http.MethodGet, path, true, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if dir := filepath.Dir(destPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	out, err := os.Create(destPath)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, resp.Body); err != nil {
		out.Close()
		os.Remove(destPath)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: %w", ErrOffline, err)
	}
	return out.Close()
}

// DeleteSnapshot chama DELETE /api/v1/saves/{appId}/{snapshotId} (204 No Content).
func (c *Client) DeleteSnapshot(ctx context.Context, appID int64, snapshotID string) error {
	path := fmt.Sprintf("/api/v1/saves/%d/%s", appID, url.PathEscape(snapshotID))
	return c.do(ctx, http.MethodDelete, path, true, nil, nil)
}
