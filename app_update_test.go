package main

import (
	"fmt"
	"net/http"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.0.0", "1.0.0", -1},
		{"1.0.0", "1.0.0", 0},
		{"v1.0.0", "1.0.0", 0},
		{"1.2.0", "1.0.0", 1},
		{"1.0.1", "1.0.0", 1},
		{"2.0", "1.9.9", 1},
		{"1.0", "1.0.0", 0},
		{"0.9.9", "1.0.0", -1},
		{"1.10.0", "1.9.0", 1},
		// Pré-lançamento: prefixo "v" normalizado, pré < final.
		{"1.0.0-beta.1", "1.0.0-beta.1", 0},
		{"v1.0.0-beta.1", "1.0.0-beta.1", 0},
		{"1.0.0", "1.0.0-beta.1", 1},
		{"1.0.0-beta.1", "1.0.0", -1},
		{"1.0.1", "1.0.0-beta.1", 1},
		{"1.0.0-beta.2", "1.0.0-beta.1", 1},
		{"1.0.0-beta.10", "1.0.0-beta.2", 1},
		{"1.0.0-alpha", "1.0.0-beta", -1},
		{"1.0.0-beta", "1.0.0-beta.1", -1},
		{"1.0.0-rc.1", "1.0.0-beta.9", 1},
		{"1.0.0+build.5", "1.0.0", 0},
	}
	for _, tc := range cases {
		if got := compareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("compareVersions(%q,%q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func releaseMux(version string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"version":%q,"tag":"v%s","windows":{"filename":"Mesh-Setup.exe","url":"https://example.invalid/setup.exe"}}`, version, version)
	})
	return mux
}

func TestCheckLauncherUpdateZeroVersionNotAvailable(t *testing.T) {
	app := newTestApp(t, releaseMux("0.0.0"))
	update, err := app.CheckLauncherUpdate()
	if err != nil {
		t.Fatalf("CheckLauncherUpdate: %v", err)
	}
	if update.Available {
		t.Errorf("versão 0.0.0 (placeholder) não pode sinalizar atualização: %+v", update)
	}
}

func TestCheckLauncherUpdateNewerVersionAvailable(t *testing.T) {
	app := newTestApp(t, releaseMux("1.2.0"))
	update, err := app.CheckLauncherUpdate()
	if err != nil {
		t.Fatalf("CheckLauncherUpdate: %v", err)
	}
	if !update.Available || update.LatestVersion != "1.2.0" || update.CurrentVersion != currentVersion {
		t.Errorf("update = %+v, want available 1.2.0 vs %s", update, currentVersion)
	}
	if update.URL == "" {
		t.Error("URL do instalador deveria vir do release")
	}
}

// Mesma versão da tag (com ou sem prefixo "v") não pode acender o badge de
// atualização: o servidor publica a release que o próprio launcher já é.
func TestCheckLauncherUpdatePrereleaseNotAvailable(t *testing.T) {
	for _, version := range []string{"1.0.0-beta.1", "v1.0.0-beta.1"} {
		t.Run(version, func(t *testing.T) {
			app := newTestApp(t, releaseMux(version))
			update, err := app.CheckLauncherUpdate()
			if err != nil {
				t.Fatalf("CheckLauncherUpdate: %v", err)
			}
			if update.Available {
				t.Errorf("versão %q não pode sinalizar atualização: %+v", version, update)
			}
			if update.CurrentVersion != "1.0.0-beta.1" {
				t.Errorf("CurrentVersion = %q, want 1.0.0-beta.1", update.CurrentVersion)
			}
		})
	}
}

// A versão final (ou um patch) é estritamente maior que o pré-lançamento.
func TestCheckLauncherUpdateFinalVersionAvailable(t *testing.T) {
	for _, version := range []string{"1.0.0", "1.0.1"} {
		t.Run(version, func(t *testing.T) {
			app := newTestApp(t, releaseMux(version))
			update, err := app.CheckLauncherUpdate()
			if err != nil {
				t.Fatalf("CheckLauncherUpdate: %v", err)
			}
			if !update.Available {
				t.Errorf("versão %q deveria sinalizar atualização: %+v", version, update)
			}
		})
	}
}

func TestApplyPreparedUpdateRequiresPreparedState(t *testing.T) {
	app := newTestApp(t, releaseMux("1.0.0-beta.2"))
	if got := app.GetPreparedUpdate(); got != nil {
		t.Fatalf("sem update preparado deveria ser nil, got %+v", got)
	}
	if err := app.ApplyPreparedUpdate(); err == nil {
		t.Fatal("ApplyPreparedUpdate sem update preparado deveria falhar")
	}
}
