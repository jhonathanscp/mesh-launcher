package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/config"
	"github.com/jhonathanscp/mesh-launcher/internal/database"
	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
	"github.com/jhonathanscp/mesh-launcher/internal/runner"
	"github.com/jhonathanscp/mesh-launcher/internal/savesync"
	"github.com/jhonathanscp/mesh-launcher/internal/serverclient"
	"github.com/jhonathanscp/mesh-launcher/internal/sources"
)

// tempDirRetry cria um diretório temporário com cleanup resiliente:
// o RemoveAll padrão do t.TempDir falha intermitentemente no Windows
// (arquivo recém-criado ainda escaneado pelo antivírus).
func tempDirRetry(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "mesh-app-test-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for range 20 {
			if err := os.RemoveAll(dir); err == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	return dir
}

// newTestApp monta um App sem janela Wails (ctx nil): config em diretório
// temporário, SQLite temporário e cliente HTTP apontando para o httptest.
func newTestApp(t *testing.T, handler http.Handler) *App {
	t.Helper()
	dir := tempDirRetry(t)

	cfgMgr, err := config.NewManager(filepath.Join(dir, "cfg"))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfgMgr.Load(); err != nil {
		t.Fatal(err)
	}

	db, err := database.Open(filepath.Join(dir, "mesh.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	cfg := cfgMgr.Config()
	cfg.ServerURL = srv.URL
	if err := cfgMgr.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	app := &App{
		config:    cfgMgr,
		db:        db,
		client:    serverclient.New(srv.URL, cfgMgr),
		sources:   repository.NewSources(db),
		catalog:   repository.NewCatalog(db),
		downloads: repository.NewDownloads(db),
		library:   repository.NewLibrary(db),
	}
	app.syncer = sources.NewSyncer(app.sources, app.catalog).
		WithTokenProvider(app.client)
	app.syncer.SetServerBaseURL(srv.URL)
	app.saveSyncer = savesync.NewSyncer(app.library, app.catalog, app.client, nil)
	app.gameRunner = runner.New(app.library, app.client, app.saveSyncer, nil)
	return app
}

func authMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["login"] != "jogador@exemplo.com" || body["password"] != "SenhaForte123!" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":{"code":"UNAUTHORIZED","message":"credenciais inválidas"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"access-test","refresh_token":"refresh-test","expires_in":3600,` +
			`"user":{"id":"u1","username":"jogador","email":"jogador@exemplo.com","created_at":"2026-12-09T04:30:00Z"}}`))
	})
	mux.HandleFunc("POST /api/v1/catalog/resolve", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Titles []string `json:"titles"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		resolved := map[string]any{}
		for _, title := range body.Titles {
			resolved[title] = map[string]any{
				"steam_app_id": 555, "title": title, "slug": "imported-game",
				"cover_url": "", "banner_url": "", "genres": []string{},
				"save_paths_win": []string{}, "save_paths_linux": []string{},
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"resolved": resolved, "unresolved": []string{}})
	})
	mux.HandleFunc("GET /api/v1/mirrors", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-test" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":{"code":"UNAUTHORIZED","message":"token inválido"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"mirrors":[{"id":"m1","slug":"fitgirl","name":"FitGirl Repacks",` +
			`"mirror_path":"/mirrors/fitgirl.json","last_status":"ok","item_count":7,"file_size_bytes":999,` +
			`"last_synced_at":"2026-12-10T12:00:00Z","etag":"abc123"}]}`))
	})
	mux.HandleFunc("GET /api/v1/catalog/sync", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-test" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":{"code":"UNAUTHORIZED","message":"token inválido"}}`)
			return
		}
		w.Header().Set("ETag", `"cat-v1"`)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[` +
			`{"app_id":555,"name":"Imported Game","normalized_name":"imported game","cover_url":"cover555","header_url":"header555","genres":["RPG"],"popularity_score":10,"release_year":2024,"save_paths_win":[],"save_paths_linux":[],"updated_at":"2026-12-10T00:00:00Z"},` +
			`{"app_id":777,"name":"Mirror Game","normalized_name":"mirror game","cover_url":"cover777","header_url":"header777","genres":["Ação"],"popularity_score":20,"release_year":2025,"save_paths_win":[],"save_paths_linux":[],"updated_at":"2026-12-10T01:00:00Z"}` +
			`],"has_more":false,"next_after_id":0,"server_time":"2026-12-10T02:00:00Z"}`))
	})
	mux.HandleFunc("GET /api/v1/catalog/{appId}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"steam_app_id":555,"title":"Imported Game","slug":"imported-game","cover_url":"cover555","banner_url":"header555","screenshots":["ss1"],"description":"Descricao completa do jogo","developer":"Dev","release_year":2024,"genres":["RPG"],"save_paths_win":[],"save_paths_linux":[],"updated_at":"2026-12-10T00:00:00Z"}`))
	})
	mux.HandleFunc("GET /mirrors/fitgirl.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"FitGirl Repacks","downloads":[{"title":"Mirror Game [FitGirl Repack]",` +
			`"uris":["magnet:?xt=urn:btih:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"],"uploadDate":"","fileSize":"2 GB"}]}`))
	})
	mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-test" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":{"code":"UNAUTHORIZED","message":"token inválido"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"u1","username":"jogador","email":"jogador@exemplo.com","created_at":"2026-12-09T04:30:00Z"}`))
	})
	return mux
}

func TestAppLoginCurrentUserAndLogout(t *testing.T) {
	app := newTestApp(t, authMux())

	user, err := app.GetCurrentUser()
	if err != nil || user != nil {
		t.Fatalf("deslogado deveria ser (nil, nil): user=%+v err=%v", user, err)
	}

	auth, err := app.Login("jogador@exemplo.com", "SenhaForte123!")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if auth.User == nil || auth.User.Username != "jogador" {
		t.Fatalf("Login auth: %+v", auth)
	}
	if app.config.AccessToken() != "access-test" || app.config.RefreshToken() != "refresh-test" {
		t.Fatalf("tokens não persistidos: %q/%q", app.config.AccessToken(), app.config.RefreshToken())
	}

	user, err = app.GetCurrentUser()
	if err != nil || user == nil || user.Email != "jogador@exemplo.com" {
		t.Fatalf("GetCurrentUser: %+v err=%v", user, err)
	}

	if err := app.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if app.config.AccessToken() != "" || app.config.RefreshToken() != "" {
		t.Errorf("Logout deveria limpar os tokens")
	}
	user, err = app.GetCurrentUser()
	if err != nil || user != nil {
		t.Fatalf("pós-logout deveria ser (nil, nil): %+v err=%v", user, err)
	}
}

func TestAppSaveListRemoveLibraryGamePreservesPlaytime(t *testing.T) {
	app := newTestApp(t, authMux())
	ctx := context.Background()

	saved, err := app.SaveLibraryGame(SaveLibraryGameRequest{
		SteamAppID:     1091500,
		Title:          "Cyberpunk 2077",
		ExePath:        `C:\Games\Cyberpunk2077.exe`,
		AutoCloudSave:  true,
		CustomSavePath: `%USERPROFILE%\Saved Games\CDPR`,
	})
	if err != nil {
		t.Fatalf("SaveLibraryGame: %v", err)
	}
	if saved.SteamAppID != 1091500 || saved.ExePath == "" {
		t.Fatalf("saved inesperado: %+v", saved)
	}

	// Playtime acumulado (runner, Etapa 5) deve sobreviver a um re-save.
	if err := app.library.AddPlaytime(ctx, 1091500, 45, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	resaved, err := app.SaveLibraryGame(SaveLibraryGameRequest{
		SteamAppID:    1091500,
		Title:         "Cyberpunk 2077",
		ExePath:       `D:\Jogos\Cyberpunk2077.exe`,
		LaunchArgs:    "--launcher-skip",
		AutoCloudSave: false,
	})
	if err != nil {
		t.Fatalf("SaveLibraryGame (2º): %v", err)
	}
	if resaved.PlaytimeMinutes != 45 {
		t.Errorf("playtime = %d, want 45 preservado", resaved.PlaytimeMinutes)
	}
	if resaved.ExePath != `D:\Jogos\Cyberpunk2077.exe` || resaved.LaunchArgs != "--launcher-skip" {
		t.Errorf("re-save não atualizou campos: %+v", resaved)
	}

	list, err := app.ListLibraryGames()
	if err != nil || len(list) != 1 {
		t.Fatalf("ListLibraryGames: %+v err=%v", list, err)
	}

	if err := app.RemoveLibraryGame(1091500); err != nil {
		t.Fatalf("RemoveLibraryGame: %v", err)
	}
	list, err = app.ListLibraryGames()
	if err != nil || len(list) != 0 {
		t.Fatalf("após remover: %+v err=%v", list, err)
	}

	if _, err := app.SaveLibraryGame(SaveLibraryGameRequest{SteamAppID: 0, Title: "x"}); err == nil {
		t.Error("steam_app_id 0 deveria ser rejeitado")
	}
}

func TestAppEtapa5Bindings(t *testing.T) {
	app := newTestApp(t, authMux())

	if got := app.GetRunningGameAppID(); got != 0 {
		t.Errorf("GetRunningGameAppID = %d, want 0 sem jogo rodando", got)
	}
	// Jogo não vinculado: o runner real consulta o SQLite e falha claro.
	if err := app.LaunchGame(1091500); err == nil || !strings.Contains(err.Error(), "não vinculado") {
		t.Errorf("LaunchGame sem vínculo: err=%v", err)
	}
	// Cloud Saves exigem sessão (auth gate da Etapa 7).
	if err := app.BackupSaveNow(1091500); !errors.Is(err, errNotAuthenticated) {
		t.Errorf("BackupSaveNow sem login: err=%v, want errNotAuthenticated", err)
	}
	if err := app.RestoreCloudSave(1091500, "snap-1"); !errors.Is(err, errNotAuthenticated) {
		t.Errorf("RestoreCloudSave sem login: err=%v, want errNotAuthenticated", err)
	}
	if _, err := app.CheckSaveConflict(1091500); !errors.Is(err, errNotAuthenticated) {
		t.Errorf("CheckSaveConflict sem login: err=%v, want errNotAuthenticated", err)
	}
	// Sem jogo vinculado, não há pasta de save resolvível.
	if _, err := app.ResolveGameSaveDir(1091500); err == nil {
		t.Error("ResolveGameSaveDir sem vínculo deveria falhar")
	}
}

func TestAppImportLocalSource(t *testing.T) {
	app := newTestApp(t, authMux())
	ctx := context.Background()

	if _, err := app.Login("jogador@exemplo.com", "SenhaForte123!"); err != nil {
		t.Fatalf("Login (pré-requisito de sessão): %v", err)
	}

	payload := `{"name":"Fonte Local","downloads":[{"title":"Imported Game [FitGirl Repack]","uris":["magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"],"uploadDate":"","fileSize":"3 GB"}]}`
	filePath := filepath.Join(t.TempDir(), "minha-fonte.json")
	if err := os.WriteFile(filePath, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}

	created, err := app.ImportLocalSource("", filePath)
	if err != nil {
		t.Fatalf("ImportLocalSource: %v", err)
	}
	if created.Name != "minha-fonte" {
		t.Errorf("name derivado do arquivo = %q, want minha-fonte", created.Name)
	}
	if !strings.HasPrefix(created.URL, "file:///") {
		t.Errorf("URL deveria ter prefixo file:///, veio %q", created.URL)
	}
	if created.ItemsCount != 1 {
		t.Errorf("items_count = %d, want 1 sincronizado", created.ItemsCount)
	}

	items, err := app.sources.SearchItems(ctx, "imported", 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("itens importados: %+v err=%v", items, err)
	}

	// Re-sincronizar a fonte file:// lê o arquivo de novo (sem rede).
	// A sincronização automática do login pode estar em andamento
	// (single-flight): tenta até ela terminar.
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, err := app.SyncSource(created.ID)
		if err == nil {
			break
		}
		if !errors.Is(err, sources.ErrSyncAlreadyRunning) || time.Now().After(deadline) {
			t.Fatalf("SyncSource de fonte local: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	if _, err := app.ImportLocalSource("", filepath.Join(t.TempDir(), "nao-existe.json")); err == nil {
		t.Error("arquivo inexistente deveria retornar erro")
	}
}

func TestAppAuthGateBlocksWithoutSession(t *testing.T) {
	app := newTestApp(t, authMux())

	status, err := app.GetSessionStatus()
	if err != nil || status.Authenticated {
		t.Fatalf("GetSessionStatus sem sessão = %+v err=%v, want authenticated=false", status, err)
	}
	if _, err := app.SyncAllSources(); !errors.Is(err, errNotAuthenticated) {
		t.Errorf("SyncAllSources sem sessão err=%v, want errNotAuthenticated", err)
	}
	if _, err := app.SyncSource("qualquer-id"); !errors.Is(err, errNotAuthenticated) {
		t.Errorf("SyncSource sem sessão err=%v, want errNotAuthenticated", err)
	}
	if _, err := app.ListServerMirrors(); !errors.Is(err, errNotAuthenticated) {
		t.Errorf("ListServerMirrors sem sessão err=%v, want errNotAuthenticated", err)
	}
	mirrorURL := app.client.BaseURL() + "/mirrors/fitgirl.json"
	if _, err := app.SetServerMirrorEnabled("fitgirl", "FitGirl Repacks", mirrorURL, true); !errors.Is(err, errNotAuthenticated) {
		t.Errorf("SetServerMirrorEnabled sem sessão err=%v, want errNotAuthenticated", err)
	}
	if _, err := app.SearchServerCatalog("cyber", "", 10, 0); !errors.Is(err, errNotAuthenticated) {
		t.Errorf("SearchServerCatalog sem sessão err=%v, want errNotAuthenticated", err)
	}
}

func TestAppGetSessionStatusRevokedClearsTokens(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(401)
		fmt.Fprint(w, `{"error":{"code":"UNAUTHORIZED","message":"token revogado"}}`)
	})
	mux.HandleFunc("POST /api/v1/auth/refresh", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(401)
		fmt.Fprint(w, `{"error":{"code":"UNAUTHORIZED","message":"refresh revogado"}}`)
	})
	app := newTestApp(t, mux)
	if err := app.config.SetTokens("old-access", "bad-refresh"); err != nil {
		t.Fatal(err)
	}

	status, err := app.GetSessionStatus()
	if err != nil {
		t.Fatalf("GetSessionStatus: %v", err)
	}
	if status.Authenticated {
		t.Fatalf("sessão revogada deveria ser authenticated=false: %+v", status)
	}
	if app.config.AccessToken() != "" || app.config.RefreshToken() != "" {
		t.Errorf("tokens deveriam ser limpos após revogação: %q/%q", app.config.AccessToken(), app.config.RefreshToken())
	}
}

func waitForSourceItems(t *testing.T, app *App, sourceID string, wantAtLeast int) repository.Source {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		src, err := app.sources.GetByID(context.Background(), sourceID)
		if err == nil && src.ItemsCount >= wantAtLeast {
			return *src
		}
		time.Sleep(50 * time.Millisecond)
	}
	src, _ := app.sources.GetByID(context.Background(), sourceID)
	t.Fatalf("fonte %s não sincronizou a tempo (items_count=%v)", sourceID, func() any {
		if src == nil {
			return nil
		}
		return src.ItemsCount
	}())
	return repository.Source{}
}

func TestAppServerMirrorEnableDisableNoDuplicate(t *testing.T) {
	app := newTestApp(t, authMux())
	if _, err := app.Login("jogador@exemplo.com", "SenhaForte123!"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	mirrorURL := app.client.BaseURL() + "/mirrors/fitgirl.json"

	saved, err := app.SetServerMirrorEnabled("fitgirl", "FitGirl Repacks", mirrorURL, true)
	if err != nil {
		t.Fatalf("ativar espelho: %v", err)
	}
	if saved.URL != mirrorURL || !saved.Enabled {
		t.Fatalf("fonte ativada inesperada: %+v", saved)
	}
	// A ativação dispara a sincronização em background.
	synced := waitForSourceItems(t, app, saved.ID, 1)
	if !synced.Enabled {
		t.Errorf("fonte deveria estar habilitada após sync: %+v", synced)
	}

	// Ativar de novo: mesma fonte, sem duplicar pela URL.
	again, err := app.SetServerMirrorEnabled("fitgirl", "FitGirl Repacks", mirrorURL, true)
	if err != nil {
		t.Fatalf("reativar espelho: %v", err)
	}
	if again.ID != saved.ID {
		t.Fatalf("reativação duplicou a fonte: %q != %q", again.ID, saved.ID)
	}
	list, err := app.ListSources()
	if err != nil || len(list) != 1 {
		t.Fatalf("fontes após reativar = %+v err=%v, want 1", list, err)
	}

	mirrors, err := app.ListServerMirrors()
	if err != nil || len(mirrors) != 1 {
		t.Fatalf("ListServerMirrors = %+v err=%v", mirrors, err)
	}
	if mirrors[0].Slug != "fitgirl" || !mirrors[0].Enabled || mirrors[0].SourceID != saved.ID ||
		mirrors[0].MirrorURL != mirrorURL || mirrors[0].ItemCount != 7 || mirrors[0].LastSyncedAt == nil ||
		mirrors[0].LocalItems < 1 {
		t.Errorf("espelho listado inesperado: %+v", mirrors[0])
	}

	disabled, err := app.SetServerMirrorEnabled("fitgirl", "FitGirl Repacks", mirrorURL, false)
	if err != nil {
		t.Fatalf("desativar espelho: %v", err)
	}
	if disabled.Enabled || disabled.ID != saved.ID {
		t.Fatalf("fonte desativada inesperada: %+v", disabled)
	}
	mirrors, err = app.ListServerMirrors()
	if err != nil || len(mirrors) != 1 || mirrors[0].Enabled {
		t.Fatalf("espelho após desativar = %+v err=%v, want enabled=false", mirrors, err)
	}

	// URL de terceiro nunca vira fonte de servidor (JWT jamais sairia daqui).
	if _, err := app.SetServerMirrorEnabled("evil", "Evil", "https://evil.example/mirrors/x.json", true); err == nil {
		t.Error("mirrorURL de host terceiro deveria ser rejeitada")
	}
}

func TestAppLoginTriggersBackgroundSync(t *testing.T) {
	app := newTestApp(t, authMux())
	mirrorURL := app.client.BaseURL() + "/mirrors/fitgirl.json"
	src, err := app.AddSource("FitGirl Repacks", mirrorURL)
	if err != nil {
		t.Fatalf("AddSource: %v", err)
	}
	if _, err := app.Login("jogador@exemplo.com", "SenhaForte123!"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	// Sem nenhuma chamada explícita de sync: o login dispara o SyncAll.
	waitForSourceItems(t, app, src.ID, 1)
}

func TestAppWindowControlsSafeWithoutWindow(t *testing.T) {
	app := newTestApp(t, authMux())

	// Sem ctx de janela (testes/headless): não pode panicar.
	app.WindowMinimize()
	app.WindowToggleMaximize()
	app.HideToTray()
	app.SetCurrentRoute("http://wails.localhost/", "explore")

	if _, err := app.SelectExecutableFile(); err == nil {
		t.Error("SelectExecutableFile sem janela deveria retornar erro")
	}
	if _, err := app.SelectJSONFile(); err == nil {
		t.Error("SelectJSONFile sem janela deveria retornar erro")
	}
	if _, err := app.SelectDirectory(); err == nil {
		t.Error("SelectDirectory sem janela deveria retornar erro")
	}
	if err := app.PauseAllDownloads(); err == nil {
		t.Error("PauseAllDownloads sem provider deveria retornar erro")
	}
}

func TestAppSyncCatalogExploreAndOnDemandDetails(t *testing.T) {
	app := newTestApp(t, authMux())
	ctx := context.Background()

	if _, err := app.Login("jogador@exemplo.com", "SenhaForte123!"); err != nil {
		t.Fatalf("Login: %v", err)
	}

	// SyncCatalog grava os 2 jogos do mux no catalog_cache local.
	n, err := app.SyncCatalog()
	if err != nil {
		t.Fatalf("SyncCatalog: %v", err)
	}
	if n != 2 {
		t.Fatalf("SyncCatalog gravou %d jogos, want 2", n)
	}
	if since, ok, _ := app.catalog.GetCatalogMeta(ctx, "catalog_last_synced_at"); !ok || since != "2026-12-10T01:00:00Z" {
		t.Errorf("watermark = %q ok=%v, want 2026-12-10T01:00:00Z (maior updated_at)", since, ok)
	}

	// Explorar: popularidade DESC (777 antes de 555), sem fontes ativas ainda.
	page, err := app.GetExploreGames("", "", false, "", "", 0, 0, false, "popular", 24, 0)
	if err != nil || page.Total != 2 || len(page.Items) != 2 || page.Items[0].SteamAppID != 777 {
		t.Fatalf("GetExploreGames = %+v err=%v", page, err)
	}
	if page.Items[0].ActiveSources != 0 {
		t.Errorf("sem fontes ativas, badge deveria ser 0: %+v", page.Items[0])
	}

	// Detalhe sob demanda: descrição vazia no cache → busca no servidor e salva.
	detail, err := app.GetCatalogGameDetails(555)
	if err != nil {
		t.Fatalf("GetCatalogGameDetails: %v", err)
	}
	if detail.Catalog == nil || !strings.Contains(detail.Catalog.Description, "Descricao completa") {
		t.Fatalf("detalhe não carregou descrição do servidor: %+v", detail.Catalog)
	}
	again, err := app.sources.GetGameDetail(ctx, 555)
	if err != nil || again.Catalog == nil || again.Catalog.Description == "" {
		t.Fatalf("descrição deveria estar persistida no SQLite: %+v err=%v", again.Catalog, err)
	}
}

func TestAddGameToLibraryAndCustomSavePath(t *testing.T) {
	app := newTestApp(t, authMux())
	ctx := context.Background()

	if err := app.catalog.Upsert(ctx, &repository.CatalogGame{
		SteamAppID: 1332010, Title: "Stray", Slug: "stray", NormalizedName: "stray",
		CoverURL: "https://example.invalid/stray.jpg", HeaderURL: "https://example.invalid/stray-hero.jpg",
		SavePathsWinJSON: `["%USERPROFILE%\\Saved Games\\Stray"]`,
	}); err != nil {
		t.Fatal(err)
	}

	// Jogo fora do catálogo local: erro claro, nada persistido.
	if _, err := app.AddGameToLibrary(999999); err == nil {
		t.Error("AddGameToLibrary fora do catálogo deveria falhar")
	}

	game, err := app.AddGameToLibrary(1332010)
	if err != nil {
		t.Fatalf("AddGameToLibrary: %v", err)
	}
	if game.Title != "Stray" || !game.AutoCloudSave {
		t.Errorf("game = %+v, want Stray com auto_cloud_save", game)
	}
	stored, err := app.library.GetByAppID(ctx, 1332010)
	if err != nil || stored.Title != "Stray" {
		t.Fatalf("vínculo não persistido: %+v err=%v", stored, err)
	}

	// Idempotente: segunda chamada retorna o mesmo registro.
	again, err := app.AddGameToLibrary(1332010)
	if err != nil || again.SteamAppID != 1332010 {
		t.Errorf("segunda adição = %+v err=%v", again, err)
	}

	// Salvar custom_save_path a partir do jogo recém-adicionado (fluxo do
	// botão Configurar Save) e resolver a pasta expandida.
	if _, err := app.SaveLibraryGame(SaveLibraryGameRequest{
		SteamAppID:     1332010,
		Title:          "Stray",
		CustomSavePath: `%APPDATA%\MeshTestSaves\Stray`,
		AutoCloudSave:  true,
	}); err != nil {
		t.Fatalf("SaveLibraryGame custom: %v", err)
	}
	resolved, err := app.ResolveGameSaveDir(1332010)
	if err != nil {
		t.Fatalf("ResolveGameSaveDir: %v", err)
	}
	normalized := strings.ReplaceAll(resolved, "\\", "/")
	if !strings.Contains(normalized, "MeshTestSaves/Stray") || strings.Contains(normalized, "%") {
		t.Errorf("resolved = %q, want caminho expandido terminando em MeshTestSaves/Stray", resolved)
	}
}

func TestApplySourceChangesBatch(t *testing.T) {
	app := newTestApp(t, authMux())
	if _, err := app.Login("jogador@exemplo.com", "SenhaForte123!"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	localSrc, err := app.AddSource("Fonte Local", "https://local.invalid/source.json")
	if err != nil {
		t.Fatalf("AddSource: %v", err)
	}
	mirrorURL := app.client.BaseURL() + "/mirrors/fitgirl.json"

	err = app.ApplySourceChanges(
		[]MirrorToggleChange{{Slug: "fitgirl", Name: "FitGirl Repacks", MirrorURL: mirrorURL, Enabled: true}},
		[]LocalToggleChange{{ID: localSrc.ID, Enabled: false}},
	)
	if err != nil {
		t.Fatalf("ApplySourceChanges: %v", err)
	}

	updatedLocal, err := app.sources.GetByID(context.Background(), localSrc.ID)
	if err != nil || updatedLocal.Enabled {
		t.Fatalf("fonte local deveria estar desabilitada: %+v err=%v", updatedLocal, err)
	}
	mirrorSrc, err := app.sources.GetByURL(context.Background(), mirrorURL)
	if err != nil || !mirrorSrc.Enabled {
		t.Fatalf("espelho deveria estar habilitado: %+v err=%v", mirrorSrc, err)
	}
	synced := waitForSourceItems(t, app, mirrorSrc.ID, 1)
	if !synced.Enabled {
		t.Errorf("espelho deveria permanecer habilitado após sync em lote: %+v", synced)
	}
	_ = app.syncer.WaitForIdle(context.Background())
}
