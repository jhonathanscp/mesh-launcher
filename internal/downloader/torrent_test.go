package downloader

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/config"
	"github.com/jhonathanscp/mesh-launcher/internal/database"
	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
)

type fakeEmitter struct {
	mu     sync.Mutex
	events []string
}

func (f *fakeEmitter) Emit(eventName string, data ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, eventName)
}

const testMagnet = "magnet:?xt=urn:btih:ABCDEF0123456789ABCDEF0123456789ABCDEF01&dn=Jogo+Teste"
const testInfohash = "abcdef0123456789abcdef0123456789abcdef01"

func newTestProvider(t *testing.T) (*TorrentProvider, *repository.DownloadsRepository, context.Context) {
	t.Helper()
	dir := t.TempDir()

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

	repo := repository.NewDownloads(db)
	provider := NewTorrentProvider(repo, cfgMgr, &fakeEmitter{})
	provider.disableClient = true // sem rede BitTorrent: só estado + SQLite
	ctx := context.Background()
	if err := provider.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { provider.Close() })
	return provider, repo, ctx
}

func TestExtractInfohash(t *testing.T) {
	cases := []struct {
		name    string
		magnet  string
		want    string
		wantErr bool
	}{
		{"hex maiúsculo com dn", testMagnet, testInfohash, false},
		{"hex minúsculo", "magnet:?xt=urn:btih:" + testInfohash, testInfohash, false},
		{"base32 zeros", "magnet:?xt=urn:btih:" + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "0000000000000000000000000000000000000000", false},
		{"sem xt", "magnet:?dn=sem-hash", "", true},
		{"curto", "magnet:?xt=urn:btih:abc123", "", true},
		{"não hex", "magnet:?xt=urn:btih:zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz", "", true},
		{"http", "https://example.invalid/x.torrent", "", true},
		{"vazio", "", "", true},
		{"espacos", "  magnet:?xt=urn:btih:" + testInfohash + "  ", testInfohash, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExtractInfohash(tc.magnet)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("esperava erro, veio %q", got)
				}
				if !errors.Is(err, ErrInvalidMagnet) {
					t.Errorf("err = %v, want ErrInvalidMagnet", err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Errorf("ExtractInfohash = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestAddPauseResumeRemoveTransitions(t *testing.T) {
	provider, repo, ctx := newTestProvider(t)
	saveDir := filepath.Join(t.TempDir(), "game")

	hash, err := provider.AddMagnet(ctx, AddDownloadRequest{
		Title:     "Jogo Teste",
		MagnetURI: testMagnet,
		SaveDir:   saveDir,
	})
	if err != nil {
		t.Fatalf("AddMagnet: %v", err)
	}
	if hash != testInfohash {
		t.Fatalf("infohash = %q, want %q", hash, testInfohash)
	}
	if _, err := provider.AddMagnet(ctx, AddDownloadRequest{Title: "dup", MagnetURI: testMagnet}); !errors.Is(err, ErrAlreadyExists) {
		t.Errorf("duplicado: err=%v, want ErrAlreadyExists", err)
	}

	assertStatus := func(want string) {
		t.Helper()
		rec, err := repo.GetByInfohash(ctx, testInfohash)
		if err != nil || rec.Status != want {
			t.Fatalf("status no SQLite = %q (err=%v), want %q", rec.Status, err, want)
		}
		list, err := provider.List(ctx)
		if err != nil || len(list) != 1 || list[0].Status != want {
			t.Fatalf("List = %+v err=%v, want status %q", list, err, want)
		}
	}
	assertStatus(StatusDownloading)

	if err := provider.Pause(ctx, testInfohash); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	assertStatus(StatusPaused)

	if err := provider.Resume(ctx, testInfohash); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	assertStatus(StatusDownloading)

	if err := provider.Remove(ctx, testInfohash, false); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := repo.GetByInfohash(ctx, testInfohash); !errors.Is(err, repository.ErrNotFound) {
		t.Errorf("após Remove, repo err=%v, want ErrNotFound", err)
	}
	if list, _ := provider.List(ctx); len(list) != 0 {
		t.Errorf("após Remove, List deveria ser vazia: %+v", list)
	}
	if err := provider.Pause(ctx, testInfohash); !errors.Is(err, ErrNotFound) {
		t.Errorf("Pause em removido: err=%v, want ErrNotFound", err)
	}
}

func TestRemoveWithDeleteFiles(t *testing.T) {
	provider, _, ctx := newTestProvider(t)
	saveDir := filepath.Join(t.TempDir(), "game")
	dataFile := filepath.Join(saveDir, "data", "arquivo.bin")
	if err := os.MkdirAll(filepath.Dir(dataFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataFile, []byte("conteudo"), 0o600); err != nil {
		t.Fatal(err)
	}

	hash, err := provider.AddMagnet(ctx, AddDownloadRequest{
		Title: "Jogo Teste", MagnetURI: testMagnet, SaveDir: saveDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.Remove(ctx, hash, true); err != nil {
		t.Fatalf("Remove(deleteFiles): %v", err)
	}
	if _, err := os.Stat(dataFile); !os.IsNotExist(err) {
		t.Errorf("arquivo deveria ter sido apagado, stat err=%v", err)
	}
}

func TestStartRestoresQueueFromSQLite(t *testing.T) {
	dir := t.TempDir()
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
	defer db.Close()
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewDownloads(db)
	ctx := context.Background()

	paused := &repository.Download{
		Infohash: "1111111111111111111111111111111111111111",
		Title:    "Pausado", MagnetURI: "magnet:?xt=urn:btih:1111111111111111111111111111111111111111",
		SaveDir: filepath.Join(dir, "a"), Status: StatusPaused,
	}
	active := &repository.Download{
		Infohash: "2222222222222222222222222222222222222222",
		Title:    "Ativo", MagnetURI: "magnet:?xt=urn:btih:2222222222222222222222222222222222222222",
		SaveDir: filepath.Join(dir, "b"), Status: StatusDownloading,
	}
	if err := repo.Create(ctx, paused); err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(ctx, active); err != nil {
		t.Fatal(err)
	}

	provider := NewTorrentProvider(repo, cfgMgr, &fakeEmitter{})
	provider.disableClient = true
	provider.ApplyLimits(100, 50, 10)
	if lim := provider.currentLimits(); lim.downloadKBps != 100 || lim.uploadKBps != 50 || lim.maxConns != 10 {
		t.Errorf("limites = %+v", lim)
	}
	if err := provider.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer provider.Close()

	list, err := provider.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byHash := map[string]string{}
	for _, p := range list {
		byHash[p.Infohash] = p.Status
	}
	if byHash[paused.Infohash] != StatusPaused {
		t.Errorf("pausado restaurado como %q, want paused", byHash[paused.Infohash])
	}
	if byHash[active.Infohash] != StatusDownloading {
		t.Errorf("ativo restaurado como %q, want downloading", byHash[active.Infohash])
	}
}

func TestComputeETA(t *testing.T) {
	cases := []struct {
		downloaded, total, speed, want int64
	}{
		{0, 1000, 100, 10},
		{500, 1000, 100, 5},
		{1000, 1000, 100, 0},
		{1500, 1000, 0, 0},
		{0, 1000, 0, -1},
		{0, 0, 100, 0},
	}
	for _, tc := range cases {
		if got := ComputeETASeconds(tc.downloaded, tc.total, tc.speed); got != tc.want {
			t.Errorf("ETA(%d,%d,%d) = %d, want %d", tc.downloaded, tc.total, tc.speed, got, tc.want)
		}
	}
	if got := ProgressPercent(250, 1000); got != 25 {
		t.Errorf("ProgressPercent(250,1000) = %v, want 25", got)
	}
	if got := ProgressPercent(0, 0); got != 0 {
		t.Errorf("ProgressPercent(0,0) = %v, want 0", got)
	}
}

func TestSpeedTrackerMovingAverage3s(t *testing.T) {
	tracker := newSpeedTracker(3 * time.Second)
	t0 := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

	if down, up := tracker.Add(t0, 0, 0); down != 0 || up != 0 {
		t.Fatalf("primeira amostra = %d/%d, want 0/0", down, up)
	}
	// +3 MB em 1s de download, +1 MB de upload.
	if down, up := tracker.Add(t0.Add(1*time.Second), 3_000_000, 1_000_000); down != 3_000_000 || up != 1_000_000 {
		t.Fatalf("segunda amostra = %d/%d, want 3000000/1000000", down, up)
	}
	// Em t+4s a janela de 3s descarta t0; média sobre [t+1, t+4]: +6 MB / 3s.
	if down, up := tracker.Add(t0.Add(4*time.Second), 9_000_000, 4_000_000); down != 2_000_000 || up != 1_000_000 {
		t.Fatalf("janela = %d/%d, want 2000000/1000000", down, up)
	}
}

func TestHTTPStubReturnsNotImplemented(t *testing.T) {
	p := NewHTTPProvider()
	ctx := context.Background()
	if err := p.Start(ctx); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("Start err=%v", err)
	}
	if _, err := p.AddMagnet(ctx, AddDownloadRequest{MagnetURI: testMagnet}); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("AddMagnet err=%v", err)
	}
	if err := p.Pause(ctx, testInfohash); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("Pause err=%v", err)
	}
	if err := p.Resume(ctx, testInfohash); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("Resume err=%v", err)
	}
	if err := p.Remove(ctx, testInfohash, true); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("Remove err=%v", err)
	}
	if _, err := p.List(ctx); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("List err=%v", err)
	}
	if err := p.Close(); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("Close err=%v", err)
	}
	p.ApplyLimits(10, 10, 10) // não deve panicar
}
