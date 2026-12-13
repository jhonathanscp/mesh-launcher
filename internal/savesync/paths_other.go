//go:build !windows && !linux

package savesync

import "os"

// platformEnv genérico para outros SOs (fallback HOME/APPDATA).
func platformEnv() map[string]string {
	home, _ := os.UserHomeDir()
	return map[string]string{
		"HOME":         home,
		"USERPROFILE":  home,
		"APPDATA":      home,
		"LOCALAPPDATA": home,
		"LOCALLOW":     home,
		"DOCUMENTS":    home,
		"PUBLIC":       home,
		"PROGRAMDATA":  home,
	}
}
