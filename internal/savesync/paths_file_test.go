package savesync

import (
	"archive/zip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
)

// seedSaveTree cria .../SaveGames/{steamID}/Slots/Slot_1/Data.sav e
// retorna (slotDir, dataFile) para os cenários de caminho de ARQUIVO.
func seedSaveTree(t *testing.T) (string, string) {
	t.Helper()
	slotDir := filepath.Join(t.TempDir(), "Hk_project", "Saved", "SaveGames", "76561198650056427", "Slots", "Slot_1")
	if err := os.MkdirAll(slotDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dataFile := filepath.Join(slotDir, "Data.sav")
	if err := os.WriteFile(dataFile, []byte("STRAY-SAVE-PAYLOAD"), 0o644); err != nil {
		t.Fatal(err)
	}
	return slotDir, dataFile
}

func zipEntries(t *testing.T, zipPath string) []string {
	t.Helper()
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	names := []string{}
	for _, f := range r.File {
		names = append(names, f.Name)
	}
	return names
}

func TestResolveSaveDirAcceptsSaveFileAndWildcard(t *testing.T) {
	slotDir, dataFile := seedSaveTree(t)
	ctx := context.Background()

	cases := map[string]string{
		"arquivo direto (Data.sav)": dataFile,
		"wildcard de extensão":      filepath.Join(slotDir, "*.sav"),
	}
	for name, custom := range cases {
		t.Run(name, func(t *testing.T) {
			s, lib, _ := newTestSyncer(t, &fakeCloud{})
			saveGame(t, lib, 1332010, custom, true, "")

			got, err := s.ResolveSaveDir(ctx, 1332010)
			if err != nil {
				t.Fatalf("ResolveSaveDir(%q): %v", custom, err)
			}
			if got != slotDir {
				t.Fatalf("ResolveSaveDir(%q) = %q, want parent dir %q", custom, got, slotDir)
			}
			zipPath, hash, err := CreateSaveZip(got)
			if err != nil {
				t.Fatalf("CreateSaveZip(%q): %v", got, err)
			}
			defer os.Remove(zipPath)
			if hash == "" {
				t.Error("hash vazio após compactar")
			}
			names := zipEntries(t, zipPath)
			found := false
			for _, n := range names {
				if n == "Data.sav" {
					found = true
				}
			}
			if !found {
				t.Errorf("zip entries = %v, want Data.sav", names)
			}
		})
	}
}

// Caminho vindo do catálogo (Ludusavi) apontando para um arquivo:
// ResolveSaveDir deve converter para a pasta pai antes de compactar.
func TestResolveSaveDirCatalogFilePath(t *testing.T) {
	slotDir, dataFile := seedSaveTree(t)
	s, lib, _ := newTestSyncer(t, &fakeCloud{})
	saveGame(t, lib, 1332010, "", true, "")

	pathsJSON, err := json.Marshal([]string{dataFile})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.catalog.Upsert(ctx, &repository.CatalogGame{
		SteamAppID:       1332010,
		Title:            "Stray",
		Slug:             "stray",
		SavePathsWinJSON: string(pathsJSON),
	}); err != nil {
		t.Fatal(err)
	}

	got, err := s.ResolveSaveDir(ctx, 1332010)
	if err != nil {
		t.Fatalf("ResolveSaveDir(catalog file): %v", err)
	}
	if got != slotDir {
		t.Fatalf("ResolveSaveDir(catalog file) = %q, want %q", got, slotDir)
	}
	zipPath, _, err := CreateSaveZip(got)
	if err != nil {
		t.Fatalf("CreateSaveZip após catálogo: %v", err)
	}
	_ = os.Remove(zipPath)
}

// CreateSaveZip chamado diretamente com um arquivo regular compacta a
// pasta pai (nunca falha com "não é uma pasta").
func TestCreateSaveZipAcceptsRegularFile(t *testing.T) {
	_, dataFile := seedSaveTree(t)
	zipPath, hash, err := CreateSaveZip(dataFile)
	if err != nil {
		t.Fatalf("CreateSaveZip(file): %v", err)
	}
	defer os.Remove(zipPath)
	if hash == "" {
		t.Error("hash vazio")
	}
	if names := zipEntries(t, zipPath); len(names) != 1 || names[0] != "Data.sav" {
		t.Errorf("zip entries = %v, want [Data.sav]", names)
	}
}

func TestStaticFallbackTarget(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		name    string
		pattern string
		want    string
	}{
		{
			"curinga no meio + arquivo no fim",
			filepath.Join(root, "Game", "*", "Slots", "Slot_1", "Data.sav"),
			filepath.Join(root, "Game", "Slots", "Slot_1"),
		},
		{
			"glob de arquivo no fim",
			filepath.Join(root, "Game", "Slot_1", "*.sav"),
			filepath.Join(root, "Game", "Slot_1"),
		},
		{
			"sem curinga não deriva nada",
			filepath.Join(root, "Game", "Slot_1"),
			"",
		},
		{
			"só curinga não deriva nada",
			"*",
			"",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := staticFallbackTarget(tc.pattern); got != tc.want {
				t.Errorf("staticFallbackTarget(%q) = %q, want %q", tc.pattern, got, tc.want)
			}
		})
	}
}

// Padrão sem nenhum match: erro descritivo, nunca pânico.
func TestCreateSaveZipWildcardNoMatch(t *testing.T) {
	slotDir, _ := seedSaveTree(t)
	if _, _, err := CreateSaveZip(filepath.Join(slotDir, "*.none")); err == nil {
		t.Fatal("CreateSaveZip(*.none) = nil error, want descriptive error")
	}
}
