package runner

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/database"
	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
	"github.com/jhonathanscp/mesh-launcher/internal/serverclient"
)

type fakeSaver struct {
	calls atomic.Int32
	last  atomic.Int64
}

func (f *fakeSaver) SyncAfterExit(_ context.Context, appID int64) error {
	f.calls.Add(1)
	f.last.Store(appID)
	return nil
}

type fakeUpserter struct {
	mu        sync.Mutex
	calls     int
	lastApp   int64
	lastTotal int64
}

func (f *fakeUpserter) UpsertLibraryGame(_ context.Context, appID int64, playtimeMinutes int64, _ time.Time) (*serverclient.UpsertLibraryGameResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.lastApp = appID
	f.lastTotal = playtimeMinutes
	return &serverclient.UpsertLibraryGameResponse{SteamAppID: appID, PlaytimeMinutes: playtimeMinutes}, nil
}

type captureEmitter struct {
	mu     sync.Mutex
	events []GameStateEvent
}

func (c *captureEmitter) Emit(_ string, data ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, d := range data {
		if ev, ok := d.(GameStateEvent); ok {
			c.events = append(c.events, ev)
		}
	}
}

func (c *captureEmitter) states() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, len(c.events))
	for i, e := range c.events {
		out[i] = e.State
	}
	return out
}

func TestRunnerLaunchPlaytimeAndSyncAfterExit(t *testing.T) {
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "mesh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	lib := repository.NewLibrary(db)
	ctx := context.Background()
	base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	if err := lib.Upsert(ctx, &repository.LibraryGame{
		SteamAppID: 55, Title: "Game Runner", ExePath: filepath.Join(dir, "game.exe"),
		LaunchArgs: "-windowed", PlaytimeMinutes: 10,
	}); err != nil {
		t.Fatal(err)
	}

	var nowUnix atomic.Int64
	nowUnix.Store(base.Unix())
	var alive atomic.Bool
	alive.Store(true)
	saver := &fakeSaver{}
	upserter := &fakeUpserter{}
	emitter := &captureEmitter{}
	r := New(lib, upserter, saver, emitter)
	defer r.Close()
	r.startProcess = func(exe string, args []string, dir string) (int, error) {
		if dir != filepath.Dir(exe) {
			t.Errorf("Dir = %q, want %q", dir, filepath.Dir(exe))
		}
		if len(args) != 1 || args[0] != "-windowed" {
			t.Errorf("args = %v, want [-windowed]", args)
		}
		return 4321, nil
	}
	r.treeAlive = func(pid int) bool { return alive.Load() }
	r.now = func() time.Time { return time.Unix(nowUnix.Load(), 0).UTC() }
	r.pollInterval = 5 * time.Millisecond

	if err := r.Launch(ctx, 55); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	if got := r.RunningAppID(); got != 55 {
		t.Fatalf("RunningAppID = %d, want 55", got)
	}
	if err := r.Launch(ctx, 55); !errors.Is(err, ErrAlreadyRunning) {
		t.Errorf("segundo Launch simultâneo: err=%v, want ErrAlreadyRunning", err)
	}

	// Jogo encerra após 90 minutos de sessão.
	nowUnix.Store(base.Add(90 * time.Minute).Unix())
	alive.Store(false)

	deadline := time.Now().Add(5 * time.Second)
	for saver.calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if saver.calls.Load() != 1 || saver.last.Load() != 55 {
		t.Fatalf("SyncAfterExit calls=%d last=%d, want 1/55", saver.calls.Load(), saver.last.Load())
	}
	if got := r.RunningAppID(); got != 0 {
		t.Errorf("RunningAppID após encerrar = %d, want 0", got)
	}
	game, err := lib.GetByAppID(ctx, 55)
	if err != nil {
		t.Fatal(err)
	}
	if game.PlaytimeMinutes != 100 {
		t.Errorf("playtime = %d, want 100 (10 + 90)", game.PlaytimeMinutes)
	}
	if game.LastPlayedAt == nil || !strings.HasPrefix(*game.LastPlayedAt, "2026-12-12T11:30") {
		t.Errorf("last_played_at = %v", game.LastPlayedAt)
	}
	upserter.mu.Lock()
	if upserter.calls != 1 || upserter.lastApp != 55 || upserter.lastTotal != 100 {
		t.Errorf("upserter = calls=%d app=%d total=%d, want 1/55/100", upserter.calls, upserter.lastApp, upserter.lastTotal)
	}
	upserter.mu.Unlock()
	states := emitter.states()
	if len(states) != 2 || states[0] != StateRunning || states[1] != StateStopped {
		t.Errorf("eventos games:state = %v, want [running stopped]", states)
	}
}

func TestSessionMinutesAndSplitArgs(t *testing.T) {
	start := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	if got := SessionMinutes(start, start.Add(90*time.Second)); got != 1 {
		t.Errorf("90s = %d min, want 1", got)
	}
	if got := SessionMinutes(start, start.Add(-time.Minute)); got != 0 {
		t.Errorf("intervalo negativo = %d, want 0", got)
	}
	args := SplitLaunchArgs(`-windowed --path "C:\Meu Jogo\game" -dx11`)
	want := []string{"-windowed", "--path", `C:\Meu Jogo\game`, "-dx11"}
	if len(args) != len(want) {
		t.Fatalf("args = %q, want %q", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Errorf("args[%d] = %q, want %q", i, args[i], want[i])
		}
	}
}

func TestRunnerOnStartAndOnStopHooks(t *testing.T) {
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "mesh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	lib := repository.NewLibrary(db)
	ctx := context.Background()
	if err := lib.Upsert(ctx, &repository.LibraryGame{
		SteamAppID: 77, Title: "Hook Game", ExePath: filepath.Join(dir, "hook.exe"),
	}); err != nil {
		t.Fatal(err)
	}

	var alive atomic.Bool
	alive.Store(true)
	var started, stopped atomic.Int64
	r := New(lib, nil, nil, nil)
	defer r.Close()
	r.startProcess = func(string, []string, string) (int, error) { return 9001, nil }
	r.treeAlive = func(int) bool { return alive.Load() }
	r.pollInterval = 5 * time.Millisecond
	r.OnStart = func(appID int64) { started.Store(appID) }
	r.OnStop = func(appID int64) { stopped.Store(appID) }

	if err := r.Launch(ctx, 77); err != nil {
		t.Fatal(err)
	}
	if started.Load() != 77 {
		t.Fatalf("OnStart appID = %d, want 77", started.Load())
	}
	alive.Store(false)
	deadline := time.Now().Add(5 * time.Second)
	for stopped.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if stopped.Load() != 77 {
		t.Fatalf("OnStop appID = %d, want 77", stopped.Load())
	}
}
