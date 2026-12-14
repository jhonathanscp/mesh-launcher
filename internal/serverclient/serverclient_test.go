package serverclient_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/serverclient"
)

type fakeTokenStore struct {
	mu      sync.Mutex
	access  string
	refresh string
	saves   int
}

func (f *fakeTokenStore) AccessToken() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.access
}

func (f *fakeTokenStore) RefreshToken() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refresh
}

func (f *fakeTokenStore) SetTokens(accessToken, refreshToken string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.access, f.refresh = accessToken, refreshToken
	f.saves++
	return nil
}

func writeJSON(t *testing.T, w http.ResponseWriter, status int, v any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	fmt.Fprintf(w, `{"error":{"code":%q,"message":%q}}`, code, message)
}

func TestHealthAndLoginPersistsTokens(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]string{
			"status": "ok", "database": "connected", "timestamp": "2026-12-09T04:30:00Z",
		})
	})
	mux.HandleFunc("POST /api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["login"] != "jogador@exemplo.com" || body["password"] != "SenhaForte123!" {
			writeErr(w, 400, "BAD_REQUEST", "credenciais inesperadas")
			return
		}
		writeJSON(t, w, 200, map[string]any{
			"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": 3600,
			"user": map[string]any{
				"id": "550e8400-e29b-41d4-a716-446655440000", "username": "jogador",
				"email": "jogador@exemplo.com", "created_at": "2026-12-09T04:30:00Z",
			},
		})
	})
	mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-1" {
			writeErr(w, 401, "UNAUTHORIZED", "token inválido")
			return
		}
		writeJSON(t, w, 200, map[string]any{
			"id": "550e8400-e29b-41d4-a716-446655440000", "username": "jogador",
			"email": "jogador@exemplo.com", "created_at": "2026-12-09T04:30:00Z",
		})
	})

	store := &fakeTokenStore{}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, store)
	ctx := context.Background()

	health, err := client.Health(ctx)
	if err != nil || health.Status != "ok" || health.Database != "connected" {
		t.Fatalf("Health: %+v err=%v", health, err)
	}

	auth, err := client.Login(ctx, "jogador@exemplo.com", "SenhaForte123!")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if auth.AccessToken != "access-1" || auth.User == nil || auth.User.Username != "jogador" {
		t.Fatalf("Login auth: %+v", auth)
	}
	if store.AccessToken() != "access-1" || store.RefreshToken() != "refresh-1" {
		t.Fatalf("tokens não persistidos no store: %q/%q", store.AccessToken(), store.RefreshToken())
	}

	me, err := client.GetMe(ctx)
	if err != nil || me.Email != "jogador@exemplo.com" {
		t.Fatalf("GetMe: %+v err=%v", me, err)
	}
}

func TestAutoRefreshOn401(t *testing.T) {
	var refreshCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/refresh", func(w http.ResponseWriter, r *http.Request) {
		refreshCalls.Add(1)
		var body struct {
			RefreshToken string `json:"refresh_token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.RefreshToken != "valid-refresh" {
			writeErr(w, 401, "UNAUTHORIZED", "refresh inválido")
			return
		}
		writeJSON(t, w, 200, map[string]any{
			"access_token": "new-access", "refresh_token": "new-refresh", "expires_in": 3600,
			"user": map[string]any{"id": "u1", "username": "jogador", "email": "j@e.com", "created_at": "2026-12-09T04:30:00Z"},
		})
	})
	mux.HandleFunc("GET /api/v1/library", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer new-access" {
			writeErr(w, 401, "UNAUTHORIZED", "access expirado")
			return
		}
		writeJSON(t, w, 200, map[string]any{
			"total_games": 1, "total_playtime_minutes": 2910,
			"items": []map[string]any{{
				"steam_app_id": 1091500, "title": "Cyberpunk 2077",
				"cover_url": "https://example.invalid/c.jpg", "playtime_minutes": 2910,
				"last_played_at": "2026-12-08T23:45:00Z", "snapshots_count": 3,
				"last_backup_at": "2026-12-08T23:45:12Z",
			}},
		})
	})

	store := &fakeTokenStore{access: "expired-access", refresh: "valid-refresh"}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, store)

	lib, err := client.GetLibrary(context.Background())
	if err != nil {
		t.Fatalf("GetLibrary com auto-refresh: %v", err)
	}
	if len(lib.Items) != 1 || lib.Items[0].SteamAppID != 1091500 {
		t.Fatalf("library inesperada: %+v", lib)
	}
	if refreshCalls.Load() != 1 {
		t.Errorf("refresh chamado %d vezes, want 1", refreshCalls.Load())
	}
	if store.AccessToken() != "new-access" || store.RefreshToken() != "new-refresh" {
		t.Errorf("tokens após refresh: %q/%q", store.AccessToken(), store.RefreshToken())
	}
}

func TestAutoRefreshConcurrentCallsRefreshOnce(t *testing.T) {
	var refreshCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/refresh", func(w http.ResponseWriter, r *http.Request) {
		refreshCalls.Add(1)
		time.Sleep(20 * time.Millisecond) // janela para concorrência
		writeJSON(t, w, 200, map[string]any{
			"access_token": "new-access", "refresh_token": "new-refresh", "expires_in": 3600,
		})
	})
	mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer new-access" {
			writeErr(w, 401, "UNAUTHORIZED", "access expirado")
			return
		}
		writeJSON(t, w, 200, map[string]any{
			"id": "u1", "username": "jogador", "email": "j@e.com",
			"created_at": "2026-12-09T04:30:00Z",
		})
	})

	store := &fakeTokenStore{access: "expired-access", refresh: "valid-refresh"}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, store)

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := client.GetMe(context.Background())
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("GetMe concorrente: %v", err)
		}
	}
	if refreshCalls.Load() != 1 {
		t.Errorf("refresh concorrente chamado %d vezes, want exatamente 1", refreshCalls.Load())
	}
}

func TestApiErrorParsing(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/games/{appId}", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, 404, "NOT_FOUND", "Jogo não encontrado.")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, nil)

	_, err := client.GetGameDetails(context.Background(), 999999999)
	var apiErr *serverclient.ApiError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %T %v, want *ApiError", err, err)
	}
	if apiErr.StatusCode != 404 || apiErr.Code != "NOT_FOUND" || apiErr.Message != "Jogo não encontrado." {
		t.Errorf("ApiError = %+v", apiErr)
	}
}

// Lista de snapshots vazia é estado normal: 200 vazio do servidor atual
// e 404 de servidores antigos viram lista vazia sem erro.
func TestGetGameSnapshotsEmptyIsNotError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/saves/{appId}", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/saves/999" {
			writeErr(w, 404, "NOT_FOUND", "nenhum snapshot")
			return
		}
		writeJSON(t, w, 200, map[string]any{
			"steam_app_id":   42,
			"save_paths_win": []string{},
			"snapshots":      []string{},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, nil)
	ctx := context.Background()

	res, err := client.GetGameSnapshots(ctx, 42)
	if err != nil || res == nil || len(res.Snapshots) != 0 {
		t.Fatalf("200 vazio: res=%+v err=%v", res, err)
	}
	res, err = client.GetGameSnapshots(ctx, 999)
	if err != nil || res == nil || res.SteamAppID != 999 || len(res.Snapshots) != 0 {
		t.Fatalf("404 antigo pupado como vazio: res=%+v err=%v", res, err)
	}
	if res.Snapshots == nil {
		t.Error("snapshots deveria ser slice não-nulo (JSON [])")
	}
}

func TestResolveTitlesValidatesBatchBeforeRequest(t *testing.T) {
	var hits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/catalog/resolve", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		writeJSON(t, w, 200, map[string]any{"resolved": map[string]any{}, "unresolved": []string{}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, nil)
	ctx := context.Background()

	titles := make([]string, 51)
	for i := range titles {
		titles[i] = fmt.Sprintf("jogo %d", i)
	}
	if _, err := client.ResolveTitles(ctx, titles); !errors.Is(err, serverclient.ErrInvalidBatchSize) {
		t.Errorf("51 títulos: err=%v, want ErrInvalidBatchSize", err)
	}
	if _, err := client.ResolveTitles(ctx, nil); !errors.Is(err, serverclient.ErrInvalidBatchSize) {
		t.Errorf("0 títulos: err=%v, want ErrInvalidBatchSize", err)
	}
	if hits.Load() != 0 {
		t.Errorf("servidor foi chamado %d vezes para lote inválido, want 0", hits.Load())
	}

	// Lote válido (sanitizado) segue para a API.
	mux2 := http.NewServeMux()
	mux2.HandleFunc("POST /api/v1/catalog/resolve", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Titles []string `json:"titles"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body.Titles) != 2 || body.Titles[0] != "cyberpunk 2077" {
			writeErr(w, 400, "BAD_REQUEST", "payload inesperado")
			return
		}
		writeJSON(t, w, 200, map[string]any{
			"resolved": map[string]any{
				"cyberpunk 2077": map[string]any{
					"steam_app_id": 1091500, "title": "Cyberpunk 2077", "slug": "cyberpunk-2077",
					"cover_url": "c.jpg", "banner_url": "b.jpg", "genres": []string{"RPG"},
					"release_year": 2020, "save_paths_win": []string{`%USERPROFILE%\Saved Games\CDPR`},
					"save_paths_linux": []string{"~/.local/share/Saves"},
				},
			},
			"unresolved": []string{"jogo inexistente xyz"},
		})
	})
	srv2 := httptest.NewServer(mux2)
	defer srv2.Close()
	client2 := serverclient.New(srv2.URL, nil)
	resp, err := client2.ResolveTitles(ctx, []string{"cyberpunk 2077", "jogo inexistente xyz"})
	if err != nil {
		t.Fatalf("ResolveTitles válido: %v", err)
	}
	if resp.Resolved["cyberpunk 2077"].SteamAppID != 1091500 || len(resp.Unresolved) != 1 {
		t.Fatalf("resolve inesperado: %+v", resp)
	}
}

func TestOfflineReturnsErrOffline(t *testing.T) {
	srv := httptest.NewServer(http.NewServeMux())
	url := srv.URL
	srv.Close() // fecha antes da chamada: conexão recusada

	client := serverclient.New(url, nil)
	_, err := client.Health(context.Background())
	if !errors.Is(err, serverclient.ErrOffline) {
		t.Fatalf("err = %v, want ErrOffline", err)
	}
}

func TestUpsertLibraryGameOmitsZeroLastPlayed(t *testing.T) {
	var bodies []map[string]any
	var mu sync.Mutex
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/v1/library/{appId}", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		writeJSON(t, w, 200, map[string]any{
			"steam_app_id": 1091500, "playtime_minutes": 2945,
			"last_played_at": "2026-12-09T01:10:00Z", "updated_at": "2026-12-09T01:10:02Z",
		})
	})
	store := &fakeTokenStore{access: "tok", refresh: "ref"}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, store)
	ctx := context.Background()

	if _, err := client.UpsertLibraryGame(ctx, 1091500, 2945, time.Time{}); err != nil {
		t.Fatal(err)
	}
	played := time.Date(2026, 12, 9, 1, 10, 0, 0, time.UTC)
	if _, err := client.UpsertLibraryGame(ctx, 1091500, 2945, played); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 {
		t.Fatalf("PUTs recebidos: %d", len(bodies))
	}
	if _, ok := bodies[0]["last_played_at"]; ok {
		t.Errorf("last_played_at zero deveria ser omitido: %v", bodies[0])
	}
	if bodies[1]["last_played_at"] != "2026-12-09T01:10:00Z" {
		t.Errorf("last_played_at = %v, want 2026-12-09T01:10:00Z", bodies[1]["last_played_at"])
	}
}

func TestUploadAndDownloadSaveZip(t *testing.T) {
	zipBytes := []byte("PK\x03\x04-conteudo-zip-simulado")
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/saves/{appId}", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			writeErr(w, 400, "BAD_REQUEST", "multipart inválido: "+err.Error())
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			writeErr(w, 400, "BAD_REQUEST", "campo file ausente")
			return
		}
		defer file.Close()
		content, _ := io.ReadAll(file)
		if string(content) != string(zipBytes) || header.Filename != "save.zip" {
			writeErr(w, 422, "INVALID_ZIP_ARCHIVE", "conteúdo inesperado")
			return
		}
		if r.FormValue("note") != "Auto-sync pós-sessão" {
			writeErr(w, 400, "BAD_REQUEST", "note inesperada")
			return
		}
		writeJSON(t, w, 201, map[string]any{
			"deduplicated": false,
			"snapshot": map[string]any{
				"id":         "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d",
				"sha256":     "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
				"size_bytes": len(zipBytes), "note": "Auto-sync pós-sessão",
				"created_at": "2026-12-08T23:45:12Z",
			},
		})
	})
	mux.HandleFunc("GET /api/v1/saves/{appId}/{snapshotId}/download", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("X-Checksum-SHA256", "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855")
		w.WriteHeader(200)
		_, _ = w.Write(zipBytes)
	})

	store := &fakeTokenStore{access: "tok", refresh: "ref"}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, store)
	ctx := context.Background()

	dir := t.TempDir()
	zipPath := filepath.Join(dir, "save.zip")
	if err := os.WriteFile(zipPath, zipBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	up, err := client.UploadSaveZip(ctx, 1091500, zipPath, "Auto-sync pós-sessão")
	if err != nil {
		t.Fatalf("UploadSaveZip: %v", err)
	}
	if up.Deduplicated || up.Snapshot.ID != "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d" {
		t.Fatalf("upload inesperado: %+v", up)
	}

	dest := filepath.Join(dir, "restaurado", "save.zip")
	if err := client.DownloadSnapshotZip(ctx, 1091500, "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d", dest); err != nil {
		t.Fatalf("DownloadSnapshotZip: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(zipBytes) {
		t.Fatalf("download gravado = %q err=%v", got, err)
	}
	if !strings.Contains(string(got), "zip-simulado") {
		t.Errorf("conteúdo baixado inesperado: %q", got)
	}
}

// Upload de save grande (20 MiB) contra httptest: o cliente usa o
// timeout longo de transferência e o multipart chega íntegro.
func TestUploadSaveZipLargeAgainstTestServer(t *testing.T) {
	const size = 20 << 20
	var gotBytes int64
	var gotAuth, gotCT string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/saves/{appId}", func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotCT = r.Header.Get("Content-Type")
		file, _, err := r.FormFile("file")
		if err != nil {
			writeErr(w, 400, "BAD_REQUEST", "campo file ausente")
			return
		}
		defer file.Close()
		n, _ := io.Copy(io.Discard, file)
		gotBytes = n
		writeJSON(t, w, 201, map[string]any{
			"deduplicated": false,
			"snapshot": map[string]any{
				"id": "snap-large", "sha256": strings.Repeat("a", 64),
				"size_bytes": n, "created_at": "2026-12-08T23:45:12Z",
			},
		})
	})
	store := &fakeTokenStore{access: "tok", refresh: "ref"}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, store)

	dir := t.TempDir()
	zipPath := filepath.Join(dir, "big-save.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	chunk := bytes.Repeat([]byte{0x5a, 0x33, 0x9e, 0x71}, 1<<16)
	for written := 0; written < size; {
		n, werr := f.Write(chunk)
		written += n
		if werr != nil {
			t.Fatal(werr)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	up, err := client.UploadSaveZip(context.Background(), 241100, zipPath, "Backup manual via launcher")
	if err != nil {
		t.Fatalf("UploadSaveZip large: %v", err)
	}
	if gotBytes != size {
		t.Errorf("servidor recebeu %d bytes do arquivo, want %d", gotBytes, size)
	}
	if gotAuth != "Bearer tok" {
		t.Errorf("Authorization = %q, want Bearer tok", gotAuth)
	}
	if !strings.HasPrefix(gotCT, "multipart/form-data") {
		t.Errorf("Content-Type = %q, want multipart/form-data", gotCT)
	}
	if up.Snapshot.SizeBytes != size {
		t.Errorf("snapshot size = %d, want %d", up.Snapshot.SizeBytes, size)
	}
}

// Um 413 com corpo HTML (ex.: Traefik) vira *ApiError 413 tipado — é
// esse erro que o frontend traduz para a mensagem de tamanho máximo,
// nunca para "servidor indisponível".
func TestUploadSaveZip413HTMLBecomesTypedApiError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/saves/{appId}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_, _ = w.Write([]byte("<html><head><title>413 Request Entity Too Large</title></head><body>too large</body></html>"))
	})
	store := &fakeTokenStore{access: "tok", refresh: "ref"}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, store)

	dir := t.TempDir()
	zipPath := filepath.Join(dir, "save.zip")
	if err := os.WriteFile(zipPath, []byte("zip-simulado"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := client.UploadSaveZip(context.Background(), 241100, zipPath, "")
	if err == nil {
		t.Fatal("esperado erro 413")
	}
	var apiErr *serverclient.ApiError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 413 {
		t.Fatalf("err = %v, want *ApiError 413", err)
	}
	if !strings.Contains(err.Error(), "413") {
		t.Errorf("mensagem = %q, want conter 413 para o frontend classificar", err.Error())
	}
}

func TestChangePasswordAndDeleteSnapshot(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("PATCH /api/v1/auth/password", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["current_password"] == "" || body["new_password"] == "" {
			writeErr(w, 400, "BAD_REQUEST", "senhas ausentes")
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("DELETE /api/v1/saves/{appId}/{snapshotId}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(204)
	})
	store := &fakeTokenStore{access: "tok", refresh: "ref"}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, store)
	ctx := context.Background()

	if err := client.ChangePassword(ctx, "SenhaForte123!", "NovaSenhaForte456!"); err != nil {
		t.Errorf("ChangePassword: %v", err)
	}
	if err := client.DeleteSnapshot(ctx, 1091500, "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d"); err != nil {
		t.Errorf("DeleteSnapshot: %v", err)
	}
}

const refreshOKBody = `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`

func TestResolveTitlesSendsAuthAndRefreshesOn401(t *testing.T) {
	var seenAuth []string
	var mu sync.Mutex
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/refresh", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			RefreshToken string `json:"refresh_token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.RefreshToken != "valid-refresh" {
			writeErr(w, 401, "UNAUTHORIZED", "refresh inválido")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(refreshOKBody))
	})
	mux.HandleFunc("POST /api/v1/catalog/resolve", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seenAuth = append(seenAuth, r.Header.Get("Authorization"))
		mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer new-access" {
			writeErr(w, 401, "UNAUTHORIZED", "access expirado")
			return
		}
		writeJSON(t, w, 200, map[string]any{
			"resolved":   map[string]any{},
			"unresolved": []string{"cyberpunk 2077"},
		})
	})

	store := &fakeTokenStore{access: "expired-access", refresh: "valid-refresh"}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, store)

	resp, err := client.ResolveTitles(context.Background(), []string{"cyberpunk 2077"})
	if err != nil {
		t.Fatalf("ResolveTitles autenticado com refresh: %v", err)
	}
	if len(resp.Unresolved) != 1 {
		t.Fatalf("resposta inesperada: %+v", resp)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seenAuth) != 2 || seenAuth[0] != "Bearer expired-access" || seenAuth[1] != "Bearer new-access" {
		t.Errorf("Authorization enviado = %v, want [expired new-access]", seenAuth)
	}
}

func TestRefreshFailureClearsSessionTokens(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, 401, "UNAUTHORIZED", "token revogado")
	})
	mux.HandleFunc("POST /api/v1/auth/refresh", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, 401, "UNAUTHORIZED", "refresh revogado")
	})

	store := &fakeTokenStore{access: "old-access", refresh: "bad-refresh"}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, store)

	_, err := client.GetMe(context.Background())
	if !errors.Is(err, serverclient.ErrUnauthorized) {
		t.Fatalf("GetMe err=%v, want ErrUnauthorized", err)
	}
	if !serverclient.IsAuthError(err) {
		t.Errorf("IsAuthError(%v) = false, want true", err)
	}
	if store.AccessToken() != "" || store.RefreshToken() != "" {
		t.Errorf("tokens deveriam ser limpos após refresh rejeitado: %q/%q", store.AccessToken(), store.RefreshToken())
	}
	if client.HasSession() {
		t.Error("HasSession deveria ser false após limpeza")
	}
}

func TestListAvailableMirrorsWithAuthRefresh(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/refresh", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(refreshOKBody))
	})
	mux.HandleFunc("GET /api/v1/mirrors", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer new-access" {
			writeErr(w, 401, "UNAUTHORIZED", "access expirado")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"mirrors":[` +
			`{"id":"m1","slug":"fitgirl","name":"FitGirl Repacks","mirror_path":"/mirrors/fitgirl.json",` +
			`"last_status":"ok","item_count":42,"file_size_bytes":1234,"last_synced_at":"2026-12-10T12:00:00Z","etag":"abc"},` +
			`{"id":"m2","slug":"dodi","name":"DODI Repacks","mirror_path":"/mirrors/dodi.json",` +
			`"last_status":"pending","item_count":0,"file_size_bytes":0,"last_synced_at":null,"etag":""}` +
			`]}`))
	})

	store := &fakeTokenStore{access: "expired-access", refresh: "valid-refresh"}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, store)

	mirrors, err := client.ListAvailableMirrors(context.Background())
	if err != nil {
		t.Fatalf("ListAvailableMirrors: %v", err)
	}
	if len(mirrors) != 2 || mirrors[0].Slug != "fitgirl" || mirrors[0].MirrorPath != "/mirrors/fitgirl.json" ||
		mirrors[0].ItemCount != 42 || mirrors[0].LastSyncedAt == nil || mirrors[1].LastSyncedAt != nil {
		t.Fatalf("espelhos inesperados: %+v", mirrors)
	}
}

func TestListAvailableMirrorsWithoutSessionIsAuthError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/mirrors", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, 401, "UNAUTHORIZED", "token ausente")
	})

	store := &fakeTokenStore{}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, store)

	_, err := client.ListAvailableMirrors(context.Background())
	if !serverclient.IsAuthError(err) {
		t.Fatalf("sem sessão err=%v, want IsAuthError true", err)
	}
	if !errors.Is(err, serverclient.ErrUnauthorized) {
		t.Errorf("err=%v, want ErrUnauthorized", err)
	}
}

func TestRequestTimeoutPreventsHang(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
		writeJSON(t, w, 200, map[string]string{"status": "ok", "database": "connected", "timestamp": "2026-12-09T04:30:00Z"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, &fakeTokenStore{})

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := client.Health(ctx)
	if err == nil {
		t.Fatal("Health contra servidor travado deveria falhar por timeout")
	}
	if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
		t.Errorf("Health demorou %v com timeout de 100ms configurado", elapsed)
	}
}

func syncHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/refresh", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(refreshOKBody))
	})
	mux.HandleFunc("GET /api/v1/catalog/sync", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer new-access" {
			writeErr(w, 401, "UNAUTHORIZED", "access expirado")
			return
		}
		if r.Header.Get("If-None-Match") == `"page1"` {
			w.Header().Set("ETag", `"page1"`)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		q := r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		if q.Get("after_id") == "200" {
			w.Header().Set("ETag", `"page2"`)
			_, _ = w.Write([]byte(`{"items":[{"app_id":300,"name":"Gamma Quest","normalized_name":"gamma quest","cover_url":"c300","header_url":"h300","genres":["RPG"],"popularity_score":3,"release_year":2021,"save_paths_win":[],"save_paths_linux":[],"updated_at":"2026-12-10T00:00:00Z"}],"has_more":false,"next_after_id":0,"server_time":"2026-12-10T02:00:00Z"}`))
			return
		}
		if q.Get("since") == "" {
			writeErr(w, 400, "BAD_REQUEST", "since esperado neste teste")
			return
		}
		w.Header().Set("ETag", `"page1"`)
		_, _ = w.Write([]byte(`{"items":[` +
			`{"app_id":100,"name":"Alpha Game","normalized_name":"alpha game","cover_url":"c100","header_url":"h100","genres":["Ação"],"popularity_score":9,"release_year":2020,"save_paths_win":["%USERPROFILE%\\Saved Games\\Alpha"],"save_paths_linux":[],"updated_at":"2026-12-09T00:00:00Z"},` +
			`{"app_id":200,"name":"Beta Tactics","normalized_name":"beta tactics","cover_url":"c200","header_url":"h200","genres":["Estratégia"],"popularity_score":5,"release_year":null,"save_paths_win":[],"save_paths_linux":[],"updated_at":"2026-12-09T01:00:00Z"}` +
			`],"has_more":true,"next_after_id":200,"server_time":"2026-12-10T02:00:00Z"}`))
	})
	return mux
}

func TestSyncCatalogPaginationRefreshAnd304(t *testing.T) {
	store := &fakeTokenStore{access: "expired-access", refresh: "valid-refresh"}
	srv := httptest.NewServer(syncHandler())
	defer srv.Close()
	client := serverclient.New(srv.URL, store)
	ctx := context.Background()

	// Página 1 (com refresh automático após 401).
	p1, err := client.SyncCatalog(ctx, "2026-01-01T00:00:00Z", 0, "")
	if err != nil {
		t.Fatalf("SyncCatalog p1: %v", err)
	}
	if p1.NotModified || len(p1.Items) != 2 || !p1.HasMore || p1.NextAfterID != 200 || p1.ETag != `"page1"` {
		t.Fatalf("p1 = %+v", p1)
	}
	if p1.Items[0].NormalizedName != "alpha game" || p1.Items[0].PopularityScore != 9 {
		t.Errorf("item = %+v", p1.Items[0])
	}

	// Página 2 via cursor.
	p2, err := client.SyncCatalog(ctx, "2026-01-01T00:00:00Z", p1.NextAfterID, "")
	if err != nil {
		t.Fatalf("SyncCatalog p2: %v", err)
	}
	if len(p2.Items) != 1 || p2.Items[0].AppID != 300 || p2.HasMore {
		t.Fatalf("p2 = %+v", p2)
	}

	// Mesmos parâmetros + ETag guardado → 304.
	p3, err := client.SyncCatalog(ctx, "2026-01-01T00:00:00Z", 0, p1.ETag)
	if err != nil {
		t.Fatalf("SyncCatalog 304: %v", err)
	}
	if !p3.NotModified || len(p3.Items) != 0 {
		t.Fatalf("p3 = %+v, want NotModified sem itens", p3)
	}
}

func TestSyncCatalogWithoutSessionIsAuthError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/catalog/sync", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, 401, "UNAUTHORIZED", "token ausente")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := serverclient.New(srv.URL, &fakeTokenStore{})

	_, err := client.SyncCatalog(context.Background(), "", 0, "")
	if !serverclient.IsAuthError(err) {
		t.Fatalf("sem sessão err=%v, want IsAuthError", err)
	}
}
