package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jhonathanscp/mesh-launcher/internal/serverclient"
)

type fakeFetcher struct {
	rel *serverclient.LatestRelease
	err error
}

func (f fakeFetcher) GetLatestRelease(context.Context) (*serverclient.LatestRelease, error) {
	return f.rel, f.err
}

type captureEmitter struct {
	mu     sync.Mutex
	events []string
}

func (c *captureEmitter) Emit(name string, _ ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, name)
}

func TestCompareVersions(t *testing.T) {
	if CompareVersions("1.0.0-beta.2", "1.0.0-beta.1") <= 0 {
		t.Fatal("1.0.0-beta.2 should be > 1.0.0-beta.1")
	}
	if CompareVersions("1.0.0", "1.0.0-beta.2") <= 0 {
		t.Fatal("1.0.0 should be > 1.0.0-beta.2")
	}
	if CompareVersions("v1.0.0-beta.2", "1.0.0-beta.2") != 0 {
		t.Fatal("v prefix should normalize equal")
	}
	if CompareVersions("1.0.0-beta.1", "1.0.0-beta.2") >= 0 {
		t.Fatal("1.0.0-beta.1 should be < 1.0.0-beta.2")
	}
}

func TestCheckAndPrepareDownloadsVerifiesAndReusesCache(t *testing.T) {
	payload := []byte("fake-installer-binary-beta2")
	sum := sha256.Sum256(payload)
	wantSHA := hex.EncodeToString(sum[:])

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	emitter := &captureEmitter{}
	asset := &serverclient.ReleaseAsset{
		Filename: "Mesh-Setup-1.0.0-beta.2-amd64.exe",
		URL:      srv.URL + "/Mesh-Setup.exe",
		SHA256:   wantSHA,
	}
	mgr := NewManager(fakeFetcher{
		rel: &serverclient.LatestRelease{
			Version: "1.0.0-beta.2",
			Tag:     "v1.0.0-beta.2",
			Windows: asset,
			Linux:   asset,
		},
	}, cacheDir, emitter)
	mgr.goos = "windows"

	prep, err := mgr.CheckAndPrepare(context.Background(), "1.0.0-beta.1")
	if err != nil {
		t.Fatalf("CheckAndPrepare: %v", err)
	}
	if prep == nil || prep.Version != "1.0.0-beta.2" || prep.SHA256 != wantSHA {
		t.Fatalf("prepared = %+v", prep)
	}
	if hits.Load() != 1 {
		t.Fatalf("download hits = %d, want 1", hits.Load())
	}
	if _, err := os.Stat(prep.FilePath); err != nil {
		t.Fatalf("arquivo preparado ausente: %v", err)
	}
	emitter.mu.Lock()
	if len(emitter.events) != 1 || emitter.events[0] != EventReady {
		t.Fatalf("events = %v, want [updater:ready]", emitter.events)
	}
	emitter.mu.Unlock()

	// Segunda verificação deve reutilizar o arquivo já validado em cache sem novo GET.
	prep2, err := mgr.CheckAndPrepare(context.Background(), "1.0.0-beta.1")
	if err != nil || prep2 == nil {
		t.Fatalf("2ª CheckAndPrepare: %+v err=%v", prep2, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("cache não reaproveitado: hits = %d, want 1", hits.Load())
	}
}

func TestCheckAndPrepareRejectsCorruptChecksum(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("corrupted-bytes"))
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	wrongSHA := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	asset := &serverclient.ReleaseAsset{
		Filename: "Mesh-Setup-1.0.0-beta.2-amd64.exe",
		URL:      srv.URL + "/bad.exe",
		SHA256:   wrongSHA,
	}
	mgr := NewManager(fakeFetcher{
		rel: &serverclient.LatestRelease{
			Version: "1.0.0-beta.2",
			Tag:     "v1.0.0-beta.2",
			Windows: asset,
			Linux:   asset,
		},
	}, cacheDir, nil)
	mgr.goos = "windows"

	prep, err := mgr.CheckAndPrepare(context.Background(), "1.0.0-beta.1")
	if err == nil || prep != nil {
		t.Fatalf("checksum inválido deveria falhar: prep=%+v err=%v", prep, err)
	}
	if _, serr := os.Stat(filepath.Join(cacheDir, "1.0.0-beta.2", "Mesh-Setup-1.0.0-beta.2-amd64.exe")); !os.IsNotExist(serr) {
		t.Fatalf("arquivo corrompido não pode ser promovido: %v", serr)
	}
}
