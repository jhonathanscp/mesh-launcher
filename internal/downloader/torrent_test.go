package downloader

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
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

func TestEMASpeedTrackerSmoothing(t *testing.T) {
	tracker := newEMASpeedTracker(defaultEMATau)
	t0 := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

	if down, up := tracker.Add(t0, 0, 0); down != 0 || up != 0 {
		t.Fatalf("primeira amostra = %d/%d, want 0/0", down, up)
	}
	// Sub-intervalo (< 400ms) deve ser ignorado sem alterar baseline.
	if down, up := tracker.Add(t0.Add(100*time.Millisecond), 1_000_000, 0); down != 0 || up != 0 {
		t.Fatalf("dt < 400ms = %d/%d, want 0/0", down, up)
	}
	// Warm-start na primeira janela válida (+4 MB em 1s).
	down, up := tracker.Add(t0.Add(1*time.Second), 4_000_000, 1_000_000)
	if down != 4_000_000 || up != 1_000_000 {
		t.Fatalf("warm-start = %d/%d, want 4000000/1000000", down, up)
	}
	// Rajada brusca (+20 MB em 1s): EMA amortecendo (entre 4 MB/s e 8 MB/s, nunca 20 MB/s).
	downSpike, _ := tracker.Add(t0.Add(2*time.Second), 24_000_000, 1_000_000)
	if downSpike <= 4_000_000 || downSpike >= 10_000_000 {
		t.Fatalf("EMA deveria suavizar rajada de 20 MB/s: got %d", downSpike)
	}
	// Read-only Current() devolve exatamente o mesmo valor sem alterar estado.
	curDown, _ := tracker.Current()
	if curDown != downSpike {
		t.Fatalf("Current() = %d, want %d", curDown, downSpike)
	}
	// Retenção curta em 2 ticks parados e zeragem no 3º tick parado.
	d1, _ := tracker.Add(t0.Add(3*time.Second), 24_000_000, 1_000_000)
	d2, _ := tracker.Add(t0.Add(4*time.Second), 24_000_000, 1_000_000)
	if d1 == 0 || d2 == 0 || d2 >= d1 {
		t.Fatalf("micro-pausa deveria decair suavemente (d1=%d, d2=%d)", d1, d2)
	}
	d3, _ := tracker.Add(t0.Add(5*time.Second), 24_000_000, 1_000_000)
	if d3 != 0 {
		t.Fatalf("3º tick ocioso deveria zerar velocidade: got %d", d3)
	}
}

func TestTorrentListIsReadOnlyAndPauseReasons(t *testing.T) {
	provider, repo, ctx := newTestProvider(t)
	hAuto := "1111111111111111111111111111111111111111"
	hManual := "2222222222222222222222222222222222222222"

	if _, err := provider.AddMagnet(ctx, AddDownloadRequest{
		Title: "Auto Pause", MagnetURI: "magnet:?xt=urn:btih:" + hAuto,
		SaveDir: filepath.Join(t.TempDir(), "a"),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.AddMagnet(ctx, AddDownloadRequest{
		Title: "Manual Pause", MagnetURI: "magnet:?xt=urn:btih:" + hManual,
		SaveDir: filepath.Join(t.TempDir(), "b"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Pause(ctx, hManual); err != nil {
		t.Fatal(err)
	}
	recManual, _ := repo.GetByInfohash(ctx, hManual)
	if recManual.PauseReason != repository.PauseReasonUser {
		t.Fatalf("pause manual reason = %q, want %q", recManual.PauseReason, repository.PauseReasonUser)
	}

	// List() repetida não pode alterar o estado do EMA tracker.
	provider.mu.Lock()
	provider.trackers[hAuto].Add(time.Now().Add(-time.Second), 0, 0)
	provider.trackers[hAuto].Add(time.Now(), 2_000_000, 0)
	provider.mu.Unlock()
	l1, err := provider.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	l2, err := provider.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if l1[0].DownloadSpeedBPS != l2[0].DownloadSpeedBPS {
		t.Fatalf("List() mutou speed tracker: %d != %d", l1[0].DownloadSpeedBPS, l2[0].DownloadSpeedBPS)
	}

	// PauseAllForGame grava 'game' só no ativo, mantendo 'user' no manual.
	if err := provider.PauseAllForGame(ctx); err != nil {
		t.Fatal(err)
	}
	recAuto, _ := repo.GetByInfohash(ctx, hAuto)
	recManual, _ = repo.GetByInfohash(ctx, hManual)
	if recAuto.Status != StatusPaused || recAuto.PauseReason != repository.PauseReasonGame {
		t.Fatalf("auto após jogo = (%q, %q), want (paused, game)", recAuto.Status, recAuto.PauseReason)
	}
	if recManual.Status != StatusPaused || recManual.PauseReason != repository.PauseReasonUser {
		t.Fatalf("manual após jogo = (%q, %q), want (paused, user)", recManual.Status, recManual.PauseReason)
	}

	// ResumeAutoPaused retoma só o pausado pelo jogo.
	if err := provider.ResumeAutoPaused(ctx); err != nil {
		t.Fatal(err)
	}
	recAuto, _ = repo.GetByInfohash(ctx, hAuto)
	recManual, _ = repo.GetByInfohash(ctx, hManual)
	if recAuto.Status != StatusDownloading || recAuto.PauseReason != repository.PauseReasonNone {
		t.Fatalf("auto após sair do jogo = (%q, %q), want (downloading, '')", recAuto.Status, recAuto.PauseReason)
	}
	if recManual.Status != StatusPaused || recManual.PauseReason != repository.PauseReasonUser {
		t.Fatalf("manual não poderia ser retomado automaticamente: (%q, %q)", recManual.Status, recManual.PauseReason)
	}
}

func TestBuildClientConfigPolicies(t *testing.T) {
	dir := t.TempDir()
	cfgMgr, err := config.NewManager(filepath.Join(dir, "cfg"))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfgMgr.Load(); err != nil {
		t.Fatal(err)
	}
	downloadDir := filepath.Join(dir, "downloads")
	cfg := cfgMgr.Config()
	cfg.DefaultDownloadDir = downloadDir
	if err := cfgMgr.SaveConfig(cfg); err != nil {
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
	p := NewTorrentProvider(repository.NewDownloads(db), cfgMgr, &fakeEmitter{})
	defer p.Close() // fecha o storage criado pelo buildClientConfig (bolt.db)

	clientCfg, err := p.buildClientConfig()
	if err != nil {
		t.Fatalf("buildClientConfig: %v", err)
	}
	if _, err := os.Stat(downloadDir); err != nil {
		t.Errorf("diretório de downloads deveria ser criado antes do cliente: %v", err)
	}
	if clientCfg.DataDir != downloadDir {
		t.Errorf("DataDir = %q, want %q", clientCfg.DataDir, downloadDir)
	}
	if !clientCfg.HeaderObfuscationPolicy.Preferred || clientCfg.HeaderObfuscationPolicy.RequirePreferred {
		t.Errorf("obfuscação = %+v, want Preferred=true RequirePreferred=false", clientCfg.HeaderObfuscationPolicy)
	}
	if clientCfg.DisableTCP || clientCfg.DisableUTP || clientCfg.NoDHT || clientCfg.DisablePEX {
		t.Errorf("transporte desligado indevidamente: TCP=%v uTP=%v DHT=%v PEX=%v",
			clientCfg.DisableTCP, clientCfg.DisableUTP, clientCfg.NoDHT, clientCfg.DisablePEX)
	}
	if clientCfg.NoUpload {
		t.Error("NoUpload deveria ser false (upload permite unchoke enquanto baixa)")
	}
	if clientCfg.Seed {
		t.Error("Seed global deveria ser false (seed pós-conclusão é por torrent)")
	}
}

func TestAddFallbackTrackers(t *testing.T) {
	// Sem trackers no magnet: ganha os fallbacks públicos.
	spec := &torrent.TorrentSpec{}
	addFallbackTrackers(spec)
	count := 0
	for _, tier := range spec.Trackers {
		count += len(tier)
	}
	if count < 3 {
		t.Fatalf("fallbacks adicionados = %d, want >=3: %v", count, spec.Trackers)
	}

	// Magnet já com 3+ trackers: intocado.
	many := &torrent.TorrentSpec{Trackers: [][]string{{"udp://a:1/announce", "udp://b:2/announce", "udp://c:3/announce"}}}
	addFallbackTrackers(many)
	if len(many.Trackers) != 1 || len(many.Trackers[0]) != 3 {
		t.Errorf("magnet com trackers suficientes não deveria mudar: %v", many.Trackers)
	}

	// Dedup: fallback já presente (outra caixa) não duplica.
	dup := &torrent.TorrentSpec{Trackers: [][]string{{"UDP://TRACKER.OPENTRACKR.ORG:1337/ANNOUNCE"}}}
	addFallbackTrackers(dup)
	seen := map[string]int{}
	for _, tier := range dup.Trackers {
		for _, tr := range tier {
			seen[tr]++
		}
	}
	if seen["UDP://TRACKER.OPENTRACKR.ORG:1337/ANNOUNCE"] != 1 {
		t.Errorf("tracker duplicado após fallback: %v -> %v", dup.Trackers, seen)
	}
	for _, fb := range publicTrackerFallbacks {
		if fb != "udp://tracker.opentrackr.org:1337/announce" && seen[fb] != 1 {
			t.Errorf("fallback %q ausente/duplicado: %v", fb, seen)
		}
	}
}

func TestStatusAllowsDownloadOnInfo(t *testing.T) {
	for status, want := range map[string]bool{
		StatusDownloading: true,
		StatusSeeding:     true,
		StatusQueued:      true,
		StatusPaused:      false,
		StatusCompleted:   false,
		StatusError:       false,
		"":                false,
	} {
		if got := statusAllowsDownloadOnInfo(status); got != want {
			t.Errorf("statusAllowsDownloadOnInfo(%q) = %v, want %v", status, got, want)
		}
	}
}

// Com metainfo local (Info presente na hora), o watcher deve disparar no
// GotInfo já fechado, persistir o total e pedir as peças — o fluxo que
// faltava nos magnets (DownloadAll antes do GotInfo pedía 0 peças).
func TestWatchTorrentMetadataPersistsTotalOnInfo(t *testing.T) {
	dir := t.TempDir()
	cfgMgr, err := config.NewManager(filepath.Join(dir, "cfg"))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfgMgr.Load(); err != nil {
		t.Fatal(err)
	}
	cfg := cfgMgr.Config()
	cfg.DefaultDownloadDir = filepath.Join(dir, "downloads")
	if err := cfgMgr.SaveConfig(cfg); err != nil {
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
	p := NewTorrentProvider(repo, cfgMgr, &fakeEmitter{})
	port := 0 // aleatória: não colide com o app rodando na máquina (42069)
	p.listenPort = &port
	if err := p.startClient(); err != nil {
		t.Fatalf("startClient: %v", err)
	}
	defer p.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.runCtx = ctx

	info := metainfo.Info{
		Name:        "game.bin",
		PieceLength: 16384,
		Pieces:      make([]byte, 20),
		Files:       []metainfo.FileInfo{{Length: 100, Path: []string{"game.bin"}}},
	}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatalf("marshal info: %v", err)
	}
	mi := &metainfo.MetaInfo{InfoBytes: infoBytes}
	spec := torrent.TorrentSpecFromMetaInfo(mi)
	// Sem Storage própria: usa o DefaultStorage do cliente (fechado no
	// p.Close(), senão o TempDir do Windows não remove o bolt.db).
	tr, _, err := p.client.AddTorrentSpec(spec)
	if err != nil {
		t.Fatalf("AddTorrentSpec: %v", err)
	}
	if tr.Info() == nil {
		t.Fatal("metainfo local deveria trazer Info imediato")
	}
	hash := tr.InfoHash().HexString()
	rec := &repository.Download{
		Infohash: hash, Title: "Jogo Teste",
		MagnetURI: "magnet:?xt=urn:btih:" + hash,
		SaveDir:   filepath.Join(dir, "data"), Status: StatusDownloading,
	}
	if err := repo.Create(ctx, rec); err != nil {
		t.Fatal(err)
	}

	p.watchTorrentMetadata(ctx, tr, hash)

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		got, gerr := repo.GetByInfohash(ctx, hash)
		if gerr == nil && got.TotalBytes == 100 {
			return // watcher persistiu o total ao acordar no GotInfo
		}
		time.Sleep(25 * time.Millisecond)
	}
	got, _ := repo.GetByInfohash(ctx, hash)
	t.Fatalf("total persistido = %d (err=%v), want 100 após GotInfo", got.TotalBytes, got.ErrorMessage)
}

// Regressão: limiter ilimitado com burst 0 travava handshakes (peers
// descobertos, zero conexões ativas, metadados nunca chegavam).
func TestKbpsToLimiterUnlimitedHasUsableBurst(t *testing.T) {
	lim := kbpsToLimiter(0)
	if lim == nil {
		t.Fatal("limiter ilimitado não pode ser nil (lib chama Burst() sem checar)")
	}
	if lim.Burst() <= 0 {
		t.Fatalf("burst do limiter ilimitado = %d, want > 0", lim.Burst())
	}
	if err := lim.WaitN(context.Background(), 1<<20); err != nil {
		t.Fatalf("WaitN de 1MiB no limiter ilimitado: %v", err)
	}
	limited := kbpsToLimiter(500)
	if limited.Burst() < 1<<20 {
		t.Errorf("burst do limiter limitado = %d, want >= 1MiB (maior chunk)", limited.Burst())
	}
}

func TestStorageForDirSharesInstance(t *testing.T) {
	p := &TorrentProvider{storages: map[string]storage.ClientImpl{}}
	defer p.Close() // libera os bolt/sqlite dos storages de teste
	dirA := filepath.Join(t.TempDir(), "a")
	dirB := filepath.Join(t.TempDir(), "b")
	first := p.storageForDir(dirA)
	second := p.storageForDir(dirA)
	if first != second {
		t.Error("mesmo diretório deveria reutilizar a mesma storage (bolt único)")
	}
	other := p.storageForDir(dirB)
	if first == other {
		t.Error("diretórios diferentes deveriam ter storages distintas")
	}
}

// O antigo TestHTTPStubReturnsNotImplemented foi substituído pela suíte
// HTTP real em http_provider_test.go (HTTPProvider agora é funcional).
