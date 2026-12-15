package savesync

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/database"
	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
	"github.com/jhonathanscp/mesh-launcher/internal/serverclient"
)

type fakeCloud struct {
	snapshots       []serverclient.SaveSnapshot
	zipByID         map[string][]byte
	uploads         int
	lastNote        string
	lastAppID       int64
	uploadHash      string
	libraryUpserts  int
	libraryPlaytime int64
	uploadAfterLink bool
	linkedBeforeUp  bool
}

func (f *fakeCloud) GetGameSnapshots(_ context.Context, _ int64) (*serverclient.GameSnapshotsResponse, error) {
	return &serverclient.GameSnapshotsResponse{Snapshots: f.snapshots}, nil
}

func (f *fakeCloud) UpsertLibraryGame(_ context.Context, _ int64, playtimeMinutes int64, _ time.Time) (*serverclient.UpsertLibraryGameResponse, error) {
	f.libraryUpserts++
	f.libraryPlaytime = playtimeMinutes
	f.linkedBeforeUp = f.uploads == 0
	return &serverclient.UpsertLibraryGameResponse{}, nil
}

func (f *fakeCloud) UploadSaveZip(_ context.Context, appID int64, zipPath, note string) (*serverclient.UploadSaveResponse, error) {
	if f.libraryUpserts > 0 {
		f.uploadAfterLink = true
	}
	f.uploads++
	f.lastNote = note
	f.lastAppID = appID
	hash, err := hashFileSHA256(zipPath)
	if err != nil {
		return nil, err
	}
	f.uploadHash = hash
	return &serverclient.UploadSaveResponse{Snapshot: serverclient.SaveSnapshot{
		ID: "snap-up", SHA256: hash,
	}}, nil
}

func (f *fakeCloud) DownloadSnapshotZip(_ context.Context, _ int64, snapshotID, destPath string) error {
	data, ok := f.zipByID[snapshotID]
	if !ok {
		return os.ErrNotExist
	}
	if dir := filepath.Dir(destPath); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(destPath, data, 0o644)
}

type testEmitter struct{ events []SyncEvent }

func (e *testEmitter) Emit(_ string, data ...any) {
	for _, d := range data {
		if ev, ok := d.(SyncEvent); ok {
			e.events = append(e.events, ev)
		}
	}
}

func newTestSyncer(t *testing.T, cloud *fakeCloud) (*Syncer, *repository.LibraryRepository, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "mesh.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	lib := repository.NewLibrary(db)
	cat := repository.NewCatalog(db)
	s := NewSyncer(lib, cat, cloud, &testEmitter{})
	s.backupDir = filepath.Join(dir, "backups")
	return s, lib, dir
}

func saveGame(t *testing.T, lib *repository.LibraryRepository, appID int64, saveDir string, auto bool, lastSynced string) {
	t.Helper()
	g := &repository.LibraryGame{
		SteamAppID: appID, Title: "Game Teste", ExePath: "game.exe",
		CustomSavePath: saveDir, AutoCloudSave: auto, LastSyncedSHA256: lastSynced,
	}
	if err := lib.Upsert(context.Background(), g); err != nil {
		t.Fatal(err)
	}
}

func TestBackupNowDedupeByHash(t *testing.T) {
	cloud := &fakeCloud{}
	s, lib, dir := newTestSyncer(t, cloud)
	saveDir := filepath.Join(dir, "saves")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saveDir, "save.dat"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	saveGame(t, lib, 42, saveDir, true, "")
	ctx := context.Background()

	if err := s.BackupNow(ctx, 42); err != nil {
		t.Fatalf("BackupNow: %v", err)
	}
	if cloud.uploads != 1 {
		t.Fatalf("uploads = %d, want 1", cloud.uploads)
	}
	if cloud.libraryUpserts < 1 || !cloud.uploadAfterLink {
		t.Errorf("pré-vínculo não executado antes do upload (upserts=%d afterLink=%v)", cloud.libraryUpserts, cloud.uploadAfterLink)
	}
	game, _ := lib.GetByAppID(ctx, 42)
	if game.LastSyncedSHA256 == "" || game.LastSyncedSHA256 != cloud.uploadHash {
		t.Fatalf("last_synced = %q, upload hash = %q", game.LastSyncedSHA256, cloud.uploadHash)
	}

	// Nada mudou no disco → dedupe por SHA-256, sem novo upload.
	if err := s.BackupNow(ctx, 42); err != nil {
		t.Fatal(err)
	}
	if err := s.SyncAfterExit(ctx, 42); err != nil {
		t.Fatal(err)
	}
	if cloud.uploads != 1 {
		t.Errorf("uploads após dedupe = %d, want 1", cloud.uploads)
	}

	// Mudou → SyncAfterExit envia com a nota pós-sessão.
	if err := os.WriteFile(filepath.Join(saveDir, "save.dat"), []byte("v2-progress"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.SyncAfterExit(ctx, 42); err != nil {
		t.Fatal(err)
	}
	if cloud.uploads != 2 || cloud.lastNote != "Auto-sync pós-sessão" {
		t.Errorf("uploads=%d note=%q, want 2/Auto-sync pós-sessão", cloud.uploads, cloud.lastNote)
	}
}

func TestSyncAfterExitRespectsAutoCloudSaveOff(t *testing.T) {
	cloud := &fakeCloud{}
	s, lib, dir := newTestSyncer(t, cloud)
	saveDir := filepath.Join(dir, "saves")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saveDir, "save.dat"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	saveGame(t, lib, 43, saveDir, false, "")
	if err := s.SyncAfterExit(context.Background(), 43); err != nil {
		t.Fatal(err)
	}
	if cloud.uploads != 0 {
		t.Errorf("auto desligado não deveria enviar (uploads=%d)", cloud.uploads)
	}
}

func TestRestoreSnapshotCreatesPreventiveBackup(t *testing.T) {
	cloudZip := writeZipEntries(t, map[string]string{
		"save.dat":   "CLOUD",
		"sub/x.txt":  "X",
		"sub/x2.txt": "Y",
	})
	cloudBytes, err := os.ReadFile(cloudZip)
	if err != nil {
		t.Fatal(err)
	}
	cloud := &fakeCloud{
		snapshots: []serverclient.SaveSnapshot{{ID: "snap1", SHA256: "cloudhash"}},
		zipByID:   map[string][]byte{"snap1": cloudBytes},
	}
	s, lib, dir := newTestSyncer(t, cloud)
	saveDir := filepath.Join(dir, "saves")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saveDir, "save.dat"), []byte("LOCAL"), 0o644); err != nil {
		t.Fatal(err)
	}
	saveGame(t, lib, 44, saveDir, true, "")

	if err := s.RestoreSnapshot(context.Background(), 44, "snap1"); err != nil {
		t.Fatalf("RestoreSnapshot: %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(saveDir, "save.dat"))
	if string(got) != "CLOUD" {
		t.Errorf("save restaurado = %q, want CLOUD", got)
	}
	if got, _ := os.ReadFile(filepath.Join(saveDir, "sub", "x.txt")); string(got) != "X" {
		t.Errorf("sub/x.txt = %q", got)
	}
	// Backup preventivo com o conteúdo LOCAL anterior, em backups/{appID}/.
	backups, err := filepath.Glob(filepath.Join(dir, "backups", "44", "pre-restore-*.zip"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups preventivos = %v err=%v", backups, err)
	}
	restoreDir := filepath.Join(dir, "from-backup")
	if err := ExtractZipSafe(backups[0], restoreDir); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(restoreDir, "save.dat")); string(got) != "LOCAL" {
		t.Errorf("conteúdo do backup preventivo = %q, want LOCAL", got)
	}
	game, _ := lib.GetByAppID(context.Background(), 44)
	if game.LastSyncedSHA256 != "cloudhash" {
		t.Errorf("last_synced após restore = %q", game.LastSyncedSHA256)
	}
}

func TestCheckBeforeLaunchConflict(t *testing.T) {
	cloud := &fakeCloud{
		snapshots: []serverclient.SaveSnapshot{{ID: "snap9", SHA256: "cloudhash", Note: "PC quarto"}},
	}
	s, lib, dir := newTestSyncer(t, cloud)
	saveDir := filepath.Join(dir, "saves")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saveDir, "save.dat"), []byte("local-progress"), 0o644); err != nil {
		t.Fatal(err)
	}
	saveGame(t, lib, 45, saveDir, true, "oldhash")
	ctx := context.Background()

	res, err := s.CheckBeforeLaunch(ctx, 45)
	if err != nil {
		t.Fatal(err)
	}
	if !res.HasConflict || res.LatestSnapshotID != "snap9" || res.CloudSHA256 != "cloudhash" {
		t.Errorf("conflito esperado: %+v", res)
	}
	if res.LocalSHA256 == "" || res.LocalSHA256 == "cloudhash" {
		t.Errorf("local hash inesperado: %+v", res)
	}

	// Se o save local já é o da nuvem (mesmo hash), não há conflito e o
	// marcador local acompanha a nuvem.
	cloud.snapshots[0].SHA256 = res.LocalSHA256
	res2, err := s.CheckBeforeLaunch(ctx, 45)
	if err != nil {
		t.Fatal(err)
	}
	if res2.HasConflict {
		t.Errorf("não deveria haver conflito quando local == nuvem: %+v", res2)
	}
	game, _ := lib.GetByAppID(ctx, 45)
	if game.LastSyncedSHA256 != res.LocalSHA256 {
		t.Errorf("last_synced deveria acompanhar a nuvem: %q", game.LastSyncedSHA256)
	}
}

func TestResolveSaveDirPrefersCustomPath(t *testing.T) {
	cloud := &fakeCloud{}
	s, lib, dir := newTestSyncer(t, cloud)
	custom := filepath.Join(dir, "meu-save")
	saveGame(t, lib, 46, custom, true, "")
	got, err := s.ResolveSaveDir(context.Background(), 46)
	if err != nil {
		t.Fatal(err)
	}
	if got != custom {
		t.Errorf("ResolveSaveDir = %q, want custom %q", got, custom)
	}
	if !strings.Contains(strings.Repeat("x", 1), "x") || bytes.Equal([]byte(got), []byte(custom)) == false {
		t.Error("sanidade")
	}
}

// RestoreSnapshot sem custom_save_path: resolve a pasta pelo catálogo
// (caminho de ARQUIVO Data.sav, ainda inexistente em máquina limpa) e
// recria a árvore de diretórios antes de extrair o .zip.
func TestRestoreSnapshotFromCatalogFilePathRecreatesDir(t *testing.T) {
	saveDir := filepath.Join(t.TempDir(), "Hk_project", "Saved", "SaveGames",
		"76561198650056427", "Slots", "Slot_1")
	dataFile := filepath.Join(saveDir, "Data.sav")
	// saveDir e Data.sav NÃO existem: máquina limpa antes da 1ª restauração.

	cloudZip := writeZipEntries(t, map[string]string{"Data.sav": "CLOUD-DATA"})
	cloudBytes, err := os.ReadFile(cloudZip)
	if err != nil {
		t.Fatal(err)
	}
	cloud := &fakeCloud{
		snapshots: []serverclient.SaveSnapshot{{ID: "snap-cat", SHA256: "cloudhash"}},
		zipByID:   map[string][]byte{"snap-cat": cloudBytes},
	}
	s, lib, _ := newTestSyncer(t, cloud)
	saveGame(t, lib, 1332010, "", true, "")

	pathsJSON, err := json.Marshal([]string{dataFile})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.catalog.Upsert(ctx, &repository.CatalogGame{
		SteamAppID:         1332010,
		Title:              "Stray",
		Slug:               "stray",
		SavePathsWinJSON:   string(pathsJSON),
		SavePathsLinuxJSON: string(pathsJSON),
	}); err != nil {
		t.Fatal(err)
	}

	if err := s.RestoreSnapshot(ctx, 1332010, "snap-cat"); err != nil {
		t.Fatalf("RestoreSnapshot via catálogo: %v", err)
	}
	got, err := os.ReadFile(dataFile)
	if err != nil {
		t.Fatalf("Data.sav não restaurado em %q: %v", dataFile, err)
	}
	if string(got) != "CLOUD-DATA" {
		t.Errorf("conteúdo restaurado = %q, want CLOUD-DATA", got)
	}
	if info, err := os.Stat(saveDir); err != nil || !info.IsDir() {
		t.Fatalf("pasta %q não foi recriada como diretório: %v", saveDir, err)
	}
}

// RestoreSnapshot sem custom_save_path e com padrão do catálogo contendo
// curinga (...\*\Slots\Slot_1\Data.sav) em máquina limpa: a expansão por
// listagem não encontra nada, então o fallback estático do padrão resolve
// a pasta, a restauração cria a árvore inteira e extrai o .zip nela.
func TestRestoreSnapshotCatalogWildcardCleanMachine(t *testing.T) {
	root := t.TempDir()
	slotDir := filepath.Join(root, "Game", "Slots", "Slot_1")
	pattern := filepath.Join(root, "Game", "*", "Slots", "Slot_1", "Data.sav")
	// Nada existe sob root/Game: máquina limpa/formatada.

	cloudZip := writeZipEntries(t, map[string]string{"Data.sav": "CLOUD-WILD"})
	cloudBytes, err := os.ReadFile(cloudZip)
	if err != nil {
		t.Fatal(err)
	}
	cloud := &fakeCloud{
		snapshots: []serverclient.SaveSnapshot{{ID: "snap-wild", SHA256: "cloudhash"}},
		zipByID:   map[string][]byte{"snap-wild": cloudBytes},
	}
	s, lib, _ := newTestSyncer(t, cloud)
	saveGame(t, lib, 1332010, "", true, "")

	pathsJSON, err := json.Marshal([]string{pattern})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.catalog.Upsert(ctx, &repository.CatalogGame{
		SteamAppID:         1332010,
		Title:              "Stray",
		Slug:               "stray",
		SavePathsWinJSON:   string(pathsJSON),
		SavePathsLinuxJSON: string(pathsJSON),
	}); err != nil {
		t.Fatal(err)
	}

	resolved, err := s.ResolveSaveDir(ctx, 1332010)
	if err != nil {
		t.Fatalf("ResolveSaveDir (curinga, máquina limpa): %v", err)
	}
	if resolved != slotDir {
		t.Fatalf("ResolveSaveDir = %q, want %q (fallback estático do padrão)", resolved, slotDir)
	}

	if err := s.RestoreSnapshot(ctx, 1332010, "snap-wild"); err != nil {
		t.Fatalf("RestoreSnapshot (curinga, máquina limpa): %v", err)
	}
	got, err := os.ReadFile(filepath.Join(slotDir, "Data.sav"))
	if err != nil {
		t.Fatalf("Data.sav não restaurado em %q: %v", slotDir, err)
	}
	if string(got) != "CLOUD-WILD" {
		t.Errorf("conteúdo restaurado = %q, want CLOUD-WILD", got)
	}
}

// Sem custom_save_path e sem catálogo: o erro de caminho desconhecido é
// reservado para esse caso, nunca para pasta ausente no disco.
func TestRestoreSnapshotWithoutAnyKnownPathFailsClearly(t *testing.T) {
	cloud := &fakeCloud{
		snapshots: []serverclient.SaveSnapshot{{ID: "snap-x", SHA256: "h"}},
		zipByID:   map[string][]byte{"snap-x": []byte("PK-not-read")},
	}
	s, lib, _ := newTestSyncer(t, cloud)
	saveGame(t, lib, 1332010, "", true, "")

	err := s.RestoreSnapshot(context.Background(), 1332010, "snap-x")
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "nenhum caminho de save conhecido") {
		t.Fatalf("err = %v, want 'nenhum caminho de save conhecido'", err)
	}
}
