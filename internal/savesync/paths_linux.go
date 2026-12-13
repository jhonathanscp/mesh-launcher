//go:build linux

package savesync

import (
	"os"
	"path/filepath"
)

// platformEnv resolve XDG (~/.config, ~/.local/share) e prefixos
// Wine/Proton usuais; também mapeia variáveis estilo Windows para os
// diretórios equivalentes (útil em caminhos de compatdata).
func platformEnv() map[string]string {
	home, _ := os.UserHomeDir()
	if v := os.Getenv("HOME"); v != "" {
		home = v
	}
	xdgConfig := os.Getenv("XDG_CONFIG_HOME")
	if xdgConfig == "" && home != "" {
		xdgConfig = filepath.Join(home, ".config")
	}
	xdgData := os.Getenv("XDG_DATA_HOME")
	if xdgData == "" && home != "" {
		xdgData = filepath.Join(home, ".local", "share")
	}
	documents := os.Getenv("XDG_DOCUMENTS_DIR")
	if documents == "" && home != "" {
		documents = filepath.Join(home, "Documents")
	}
	return map[string]string{
		"HOME":           home,
		"USERPROFILE":    home,
		"XDG_CONFIG_HOME": xdgConfig,
		"XDG_DATA_HOME":   xdgData,
		"XDG_DOCUMENTS_DIR": documents,
		"APPDATA":        xdgConfig,
		"LOCALAPPDATA":   xdgData,
		"LOCALLOW":       xdgConfig,
		"DOCUMENTS":      documents,
		"PUBLIC":         filepath.Join(home, "Public"),
		"PROGRAMDATA":    filepath.Join(xdgData, "ProgramData"),
	}
}
