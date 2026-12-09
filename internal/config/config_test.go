package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhonathanscp/mesh-launcher/internal/config"
)

func loadManager(t *testing.T, dir string) *config.Manager {
	t.Helper()
	m, err := config.NewManager(dir)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if err := m.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	return m
}

func TestDefaultsCreatedOnFirstLoad(t *testing.T) {
	dir := t.TempDir()
	m := loadManager(t, dir)
	cfg := m.Config()

	if cfg.ServerURL != "https://mesh.dinolabz.duckdns.org" {
		t.Errorf("ServerURL = %q, want padrão DuckDNS", cfg.ServerURL)
	}
	if cfg.MaxConnectionsPerTorrent != 60 {
		t.Errorf("MaxConnectionsPerTorrent = %d, want 60", cfg.MaxConnectionsPerTorrent)
	}
	if cfg.DownloadLimitKBps != 0 || cfg.UploadLimitKBps != 0 {
		t.Errorf("limites = %d/%d, want 0/0", cfg.DownloadLimitKBps, cfg.UploadLimitKBps)
	}
	if cfg.SeedAfterComplete {
		t.Error("SeedAfterComplete = true, want false")
	}
	if !cfg.UnloadUIOnTray {
		t.Error("UnloadUIOnTray = false, want true")
	}
	if cfg.AccessToken != "" || cfg.RefreshToken != "" {
		t.Errorf("tokens deveriam nascer vazios: %q/%q", cfg.AccessToken, cfg.RefreshToken)
	}
	wantDir := filepath.Join("Games", "Mesh")
	if !strings.HasSuffix(cfg.DefaultDownloadDir, wantDir) {
		t.Errorf("DefaultDownloadDir = %q, want sufixo %q", cfg.DefaultDownloadDir, wantDir)
	}
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err != nil {
		t.Errorf("config.json deveria existir após Load: %v", err)
	}
	if m.Path() != filepath.Join(dir, "config.json") {
		t.Errorf("Path() = %q", m.Path())
	}
}

func TestSaveAtomicAndReload(t *testing.T) {
	dir := t.TempDir()
	m := loadManager(t, dir)

	cfg := m.Config()
	cfg.ServerURL = "http://localhost:9090"
	cfg.MaxConnectionsPerTorrent = 120
	cfg.SeedAfterComplete = true
	if err := m.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if err := m.SetTokens("access-123", "refresh-456"); err != nil {
		t.Fatalf("SetTokens: %v", err)
	}

	reloaded := loadManager(t, dir)
	got := reloaded.Config()
	if got.ServerURL != "http://localhost:9090" || got.MaxConnectionsPerTorrent != 120 || !got.SeedAfterComplete {
		t.Errorf("reload divergiu: %+v", got)
	}
	if reloaded.AccessToken() != "access-123" || reloaded.RefreshToken() != "refresh-456" {
		t.Errorf("tokens após reload = %q/%q", reloaded.AccessToken(), reloaded.RefreshToken())
	}

	// Nenhum arquivo temporário da escrita atômica deve sobrar.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".config-") {
			t.Errorf("arquivo temporário residual: %s", e.Name())
		}
	}
	if len(entries) != 1 {
		t.Errorf("diretório deveria conter apenas config.json, contém %d entradas", len(entries))
	}
}

func TestLoadMergesDefaultsForMissingFields(t *testing.T) {
	dir := t.TempDir()
	content := []byte("{\n  \"access_token\": \"tok\"\n}\n")
	if err := os.WriteFile(filepath.Join(dir, "config.json"), content, 0o600); err != nil {
		t.Fatal(err)
	}
	m := loadManager(t, dir)
	cfg := m.Config()
	if cfg.AccessToken != "tok" {
		t.Errorf("AccessToken = %q, want tok", cfg.AccessToken)
	}
	if cfg.ServerURL != config.DefaultServerURL {
		t.Errorf("ServerURL deveria receber o padrão, veio %q", cfg.ServerURL)
	}
	if cfg.MaxConnectionsPerTorrent != 60 {
		t.Errorf("MaxConnectionsPerTorrent = %d, want 60", cfg.MaxConnectionsPerTorrent)
	}
}
