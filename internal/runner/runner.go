package runner

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
	"github.com/jhonathanscp/mesh-launcher/internal/serverclient"
)

// Eventos e estados emitidos pelo runner.
const (
	EventGameState = "games:state"
	StateRunning   = "running"
	StateStopped   = "stopped"
)

// EventEmitter é injetado por app.go; internal/ nunca importa o runtime
// do Wails diretamente.
type EventEmitter interface {
	Emit(eventName string, data ...any)
}

// LibraryUpserter é a fatia do serverclient usada ao encerrar a sessão.
type LibraryUpserter interface {
	UpsertLibraryGame(ctx context.Context, appID int64, playtimeMinutes int64, lastPlayedAt time.Time) (*serverclient.UpsertLibraryGameResponse, error)
}

// SaveSyncer é disparado ao encerrar o jogo (auto-sync pós-sessão).
type SaveSyncer interface {
	SyncAfterExit(ctx context.Context, appID int64) error
}

// GameStateEvent é o payload de games:state.
type GameStateEvent struct {
	AppID     int64     `json:"app_id"`
	State     string    `json:"state"` // running | stopped
	PID       int       `json:"pid,omitempty"`
	StartedAt time.Time `json:"started_at,omitempty"`
}

var (
	ErrAlreadyRunning = errors.New("runner: já existe um jogo em execução")
	ErrNoExecutable   = errors.New("runner: jogo sem executável vinculado")
)

// SessionMinutes converte o intervalo da sessão em minutos inteiros.
func SessionMinutes(start, end time.Time) int64 {
	if !end.After(start) {
		return 0
	}
	return int64(end.Sub(start) / time.Minute)
}

// SplitLaunchArgs divide a string de argumentos respeitando aspas
// simples/duplas (ex.: -windowed --path "C:\Meu Jogo").
func SplitLaunchArgs(raw string) []string {
	var args []string
	var cur strings.Builder
	inQuote := false
	var quoteChar rune
	hasToken := false
	flush := func() {
		if hasToken {
			args = append(args, cur.String())
		}
		cur.Reset()
		hasToken = false
	}
	for _, r := range raw {
		switch {
		case inQuote:
			if r == quoteChar {
				inQuote = false
			} else {
				cur.WriteRune(r)
			}
			hasToken = true
		case r == '"' || r == '\'':
			inQuote = true
			quoteChar = r
			hasToken = true
		case r == ' ' || r == '\t':
			flush()
		default:
			cur.WriteRune(r)
			hasToken = true
		}
	}
	flush()
	return args
}

type session struct {
	appID     int64
	pid       int
	startedAt time.Time
}

// Runner executa UM jogo por vez, monitora a árvore de processos,
// registra playtime no SQLite ao encerrar, sincroniza com o servidor
// e dispara o auto-sync de save. A implementação de processo por SO
// vive em process_windows.go / process_linux.go (funções injetáveis
// startProcess/treeAlive para testes sem abrir jogos reais).
type Runner struct {
	library *repository.LibraryRepository
	upserter LibraryUpserter
	saver   SaveSyncer
	emitter EventEmitter

	// Hooks opcionais de sessão (pausa/retomada de downloads e bandeja).
	OnStart func(appID int64)
	OnStop  func(appID int64)

	startProcess func(exe string, args []string, dir string) (int, error)
	treeAlive    func(rootPID int) bool
	now          func() time.Time
	pollInterval time.Duration

	mu       sync.Mutex
	current  *session
	runCtx   context.Context
	cancel   context.CancelFunc
}

type noopEmitter struct{}

func (noopEmitter) Emit(string, ...any) {}

// New monta o runner.
func New(library *repository.LibraryRepository, upserter LibraryUpserter, saver SaveSyncer, emitter EventEmitter) *Runner {
	if emitter == nil {
		emitter = noopEmitter{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Runner{
		library:      library,
		upserter:     upserter,
		saver:        saver,
		emitter:      emitter,
		startProcess: platformStartProcess,
		treeAlive:    platformTreeAlive,
		now:          time.Now,
		pollInterval: time.Second,
		runCtx:       ctx,
		cancel:       cancel,
	}
}

// Launch inicia o jogo (bloqueando um segundo simultâneo), emite
// games:state=running e monitora a árvore até o encerramento.
func (r *Runner) Launch(ctx context.Context, appID int64) error {
	if r.library == nil {
		return errors.New("runner: repositório de biblioteca não inicializado")
	}
	game, err := r.library.GetByAppID(ctx, appID)
	if err != nil {
		return fmt.Errorf("runner: jogo %d não vinculado localmente: %w", appID, err)
	}
	exe := strings.TrimSpace(game.ExePath)
	if exe == "" {
		return fmt.Errorf("%w: vincule o .exe do jogo na Biblioteca", ErrNoExecutable)
	}

	r.mu.Lock()
	if r.current != nil {
		r.mu.Unlock()
		return fmt.Errorf("%w: feche o jogo atual antes de abrir outro", ErrAlreadyRunning)
	}
	pid, err := r.startProcess(exe, SplitLaunchArgs(game.LaunchArgs), filepath.Dir(exe))
	if err != nil {
		r.mu.Unlock()
		return fmt.Errorf("runner: iniciar %s: %w", exe, err)
	}
	sess := &session{appID: appID, pid: pid, startedAt: r.now()}
	r.current = sess
	r.mu.Unlock()

	r.emitter.Emit(EventGameState, GameStateEvent{
		AppID: appID, State: StateRunning, PID: pid, StartedAt: sess.startedAt,
	})
	if r.OnStart != nil {
		r.OnStart(appID)
	}
	go r.monitor(sess)
	return nil
}

// RunningAppID devolve o appID em execução (0 = nenhum).
func (r *Runner) RunningAppID() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.current == nil {
		return 0
	}
	return r.current.appID
}

// Close interrompe o monitoramento (o jogo continua rodando por conta
// própria; a sessão aberta é simplesmente abandonada).
func (r *Runner) Close() error {
	if r.cancel != nil {
		r.cancel()
	}
	return nil
}

func (r *Runner) monitor(sess *session) {
	ticker := time.NewTicker(r.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-r.runCtx.Done():
			return
		case <-ticker.C:
			if !r.treeAlive(sess.pid) {
				r.finish(sess)
				return
			}
		}
	}
}

func (r *Runner) finish(sess *session) {
	r.mu.Lock()
	if r.current == sess {
		r.current = nil
	}
	r.mu.Unlock()

	endedAt := r.now()
	minutes := SessionMinutes(sess.startedAt, endedAt)
	ctx := context.Background()
	if r.library != nil {
		_ = r.library.AddPlaytime(ctx, sess.appID, minutes, endedAt)
	}
	r.emitter.Emit(EventGameState, GameStateEvent{
		AppID: sess.appID, State: StateStopped, PID: sess.pid, StartedAt: sess.startedAt,
	})
	if r.OnStop != nil {
		r.OnStop(sess.appID)
	}

	// Sincroniza o playtime acumulado (se estiver offline, a próxima
	// sessão reenvia o total acumulado lido do SQLite).
	if r.upserter != nil && r.library != nil {
		if game, err := r.library.GetByAppID(ctx, sess.appID); err == nil {
			_, _ = r.upserter.UpsertLibraryGame(ctx, sess.appID, game.PlaytimeMinutes, endedAt)
		}
	}
	// Auto-sync pós-sessão do Cloud Save.
	if r.saver != nil {
		_ = r.saver.SyncAfterExit(ctx, sess.appID)
	}
}
