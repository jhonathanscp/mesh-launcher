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
	app.syncer = sources.NewSyncer(app.sources, app.catalog, app.client)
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

func TestAppEtapa5Stubs(t *testing.T) {
	app := newTestApp(t, authMux())

	for name, err := range map[string]error{
		"LaunchGame":       app.LaunchGame(1091500),
		"BackupSaveNow":    app.BackupSaveNow(1091500),
		"RestoreCloudSave": app.RestoreCloudSave(1091500, "snap-1"),
	} {
		if !errors.Is(err, errRunnerEtapa5) {
			t.Errorf("%s: err=%v, want errRunnerEtapa5", name, err)
		}
		if !strings.Contains(err.Error(), "Etapa 5") {
			t.Errorf("%s: mensagem deveria mencionar a Etapa 5: %v", name, err)
		}
	}
}

func TestAppImportLocalSource(t *testing.T) {
	app := newTestApp(t, authMux())
	ctx := context.Background()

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
	if _, err := app.SyncSource(created.ID); err != nil {
		t.Fatalf("SyncSource de fonte local: %v", err)
	}

	if _, err := app.ImportLocalSource("", filepath.Join(t.TempDir(), "nao-existe.json")); err == nil {
		t.Error("arquivo inexistente deveria retornar erro")
	}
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
