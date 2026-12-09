// Package config persiste as configurações locais do Mesh Launcher em
// os.UserConfigDir()/mesh/config.json, com escrita atômica
// (arquivo temporário no mesmo diretório + os.Rename).
package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	DefaultServerURL                = "https://mesh.dinolabz.duckdns.org"
	defaultMaxConnectionsPerTorrent = 60
	configDirName                   = "mesh"
	configFileName                  = "config.json"
)

// Config é o espelho serializável de config.json.
type Config struct {
	ServerURL                string `json:"server_url"`
	DefaultDownloadDir       string `json:"default_download_dir"`
	MaxConnectionsPerTorrent int    `json:"max_connections_per_torrent"`
	DownloadLimitKBps        int    `json:"download_limit_kbps"`
	UploadLimitKBps          int    `json:"upload_limit_kbps"`
	SeedAfterComplete        bool   `json:"seed_after_complete"`
	UnloadUIOnTray           bool   `json:"unload_ui_on_tray"`
	AccessToken              string `json:"access_token"`
	RefreshToken             string `json:"refresh_token"`
}

// DefaultConfig retorna os padrões documentados na Etapa 0.
func DefaultConfig() Config {
	home, err := os.UserHomeDir()
	downloadDir := filepath.Join("Games", "Mesh")
	if err == nil && home != "" {
		downloadDir = filepath.Join(home, "Games", "Mesh")
	}
	return Config{
		ServerURL:                DefaultServerURL,
		DefaultDownloadDir:       downloadDir,
		MaxConnectionsPerTorrent: defaultMaxConnectionsPerTorrent,
		DownloadLimitKBps:        0,
		UploadLimitKBps:          0,
		SeedAfterComplete:        false,
		UnloadUIOnTray:           true,
	}
}

// DefaultDir resolve os.UserConfigDir()/mesh.
func DefaultDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, configDirName), nil
}

// Manager guarda a configuração corrente e o caminho do arquivo.
// É seguro para uso concorrente.
type Manager struct {
	mu   sync.RWMutex
	dir  string
	path string
	cfg  Config
}

// NewManager cria um Manager para um diretório explícito. Se dir for
// vazio, usa os.UserConfigDir()/mesh. Não lê o disco: chame Load.
func NewManager(dir string) (*Manager, error) {
	if strings.TrimSpace(dir) == "" {
		resolved, err := DefaultDir()
		if err != nil {
			return nil, err
		}
		dir = resolved
	}
	return &Manager{
		dir:  dir,
		path: filepath.Join(dir, configFileName),
		cfg:  DefaultConfig(),
	}, nil
}

// Dir retorna o diretório de configuração.
func (m *Manager) Dir() string { return m.dir }

// Path retorna o caminho completo de config.json.
func (m *Manager) Path() string { return m.path }

// Load lê config.json merges sobre os defaults (campos ausentes recebem
// o padrão). Se o arquivo não existir, persiste os defaults.
func (m *Manager) Load() error {
	data, err := os.ReadFile(m.path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.cfg = DefaultConfig()
			return m.saveLocked()
		}
		return err
	}

	cfg := DefaultConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return err
	}
	if strings.TrimSpace(cfg.ServerURL) == "" {
		cfg.ServerURL = DefaultServerURL
	}
	if strings.TrimSpace(cfg.DefaultDownloadDir) == "" {
		cfg.DefaultDownloadDir = DefaultConfig().DefaultDownloadDir
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.cfg = cfg
	return nil
}

// Config retorna uma cópia da configuração corrente.
func (m *Manager) Config() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg
}

// SaveConfig substitui a configuração corrente e persiste atomicamente.
func (m *Manager) SaveConfig(cfg Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cfg = cfg
	return m.saveLocked()
}

// Save persiste a configuração corrente sem alterá-la.
func (m *Manager) Save() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.saveLocked()
}

// AccessToken retorna o access token corrente (TokenStore do serverclient).
func (m *Manager) AccessToken() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg.AccessToken
}

// RefreshToken retorna o refresh token corrente (TokenStore do serverclient).
func (m *Manager) RefreshToken() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg.RefreshToken
}

// SetTokens atualiza e persiste o par de tokens (usado no auto-refresh JWT).
func (m *Manager) SetTokens(accessToken, refreshToken string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cfg.AccessToken = accessToken
	m.cfg.RefreshToken = refreshToken
	return m.saveLocked()
}

// saveLocked grava via arquivo temporário no mesmo diretório + os.Rename.
// O chamador deve segurar m.mu.
func (m *Manager) saveLocked() error {
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m.cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(m.dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op após um Rename bem-sucedido

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, m.path)
}
