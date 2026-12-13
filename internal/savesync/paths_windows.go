//go:build windows

package savesync

import (
	"os"
	"path/filepath"
)

// platformEnv resolve as variáveis estilo Windows para %VAR%.
func platformEnv() map[string]string {
	home, _ := os.UserHomeDir()
	get := func(keys ...string) string {
		for _, k := range keys {
			if v := os.Getenv(k); v != "" {
				return v
			}
		}
		return ""
	}
	userProfile := get("USERPROFILE")
	if userProfile == "" {
		userProfile = home
	}
	appData := get("APPDATA")
	if appData == "" && userProfile != "" {
		appData = filepath.Join(userProfile, "AppData", "Roaming")
	}
	localAppData := get("LOCALAPPDATA")
	if localAppData == "" && userProfile != "" {
		localAppData = filepath.Join(userProfile, "AppData", "Local")
	}
	localLow := get("LOCALLOW")
	if localLow == "" && userProfile != "" {
		localLow = filepath.Join(userProfile, "AppData", "LocalLow")
	}
	documents := get("DOCUMENTS")
	if documents == "" && userProfile != "" {
		documents = filepath.Join(userProfile, "Documents")
	}
	publicDir := get("PUBLIC")
	if publicDir == "" {
		publicDir = `C:\Users\Public`
	}
	programData := get("PROGRAMDATA")
	if programData == "" {
		programData = `C:\ProgramData`
	}
	return map[string]string{
		"APPDATA":      appData,
		"LOCALAPPDATA": localAppData,
		"LOCALLOW":     localLow,
		"USERPROFILE":  userProfile,
		"HOME":         userProfile,
		"PUBLIC":       publicDir,
		"PROGRAMDATA":  programData,
		"DOCUMENTS":    documents,
	}
}
