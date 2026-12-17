package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/serverclient"
)

// EventReady é emitido via EventEmitter quando um instalador/binário novo
// já foi baixado e teve sua integridade SHA-256 validada em segundo plano.
const EventReady = "updater:ready"

// EventEmitter desacopla internal/updater do runtime do Wails.
type EventEmitter interface {
	Emit(eventName string, data ...any)
}

type noopEmitter struct{}

func (noopEmitter) Emit(string, ...any) {}

// ReleaseFetcher consulta o endpoint público /releases/latest.
type ReleaseFetcher interface {
	GetLatestRelease(ctx context.Context) (*serverclient.LatestRelease, error)
}

// PreparedUpdate descreve uma atualização já baixada e validada localmente.
type PreparedUpdate struct {
	Version      string                        `json:"version"`
	Tag          string                        `json:"tag"`
	FilePath     string                        `json:"file_path"`
	SHA256       string                        `json:"sha256"`
	Mandatory    bool                          `json:"mandatory,omitempty"`
	Changelog    []serverclient.ChangelogEntry `json:"changelog,omitempty"`
}

// Manager verifica atualizações em segundo plano, baixa silenciosamente o
// artefato da plataforma e valida SHA-256 antes de sinalizar a Sidebar.
type Manager struct {
	fetcher    ReleaseFetcher
	emitter    EventEmitter
	httpClient *http.Client
	cacheDir   string
	goos       string

	mu       sync.RWMutex
	prepared *PreparedUpdate
	checking bool
}

// NewManager instancia o gerenciador de auto-update. cacheDir vazio usa
// <UserCacheDir>/mesh/updates.
func NewManager(fetcher ReleaseFetcher, cacheDir string, emitter EventEmitter) *Manager {
	if emitter == nil {
		emitter = noopEmitter{}
	}
	if strings.TrimSpace(cacheDir) == "" {
		if base, err := os.UserCacheDir(); err == nil && base != "" {
			cacheDir = filepath.Join(base, "mesh", "updates")
		} else {
			cacheDir = filepath.Join(os.TempDir(), "mesh-updates")
		}
	}
	return &Manager{
		fetcher:    fetcher,
		emitter:    emitter,
		httpClient: &http.Client{Timeout: 15 * time.Minute},
		cacheDir:   cacheDir,
		goos:       runtime.GOOS,
	}
}

// StartBackgroundCheck agenda uma verificação única em segundo plano após delay.
func (m *Manager) StartBackgroundCheck(ctx context.Context, currentVersion string, delay time.Duration) {
	if m == nil || m.fetcher == nil {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("updater: panic recuperado no background check: %v", r)
			}
		}()
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		if _, err := m.CheckAndPrepare(ctx, currentVersion); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("updater: verificação silenciosa: %v", err)
		}
	}()
}

// Prepared devolve uma cópia da atualização pronta para aplicar, ou nil.
func (m *Manager) Prepared() *PreparedUpdate {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.prepared == nil {
		return nil
	}
	cp := *m.prepared
	if m.prepared.Changelog != nil {
		cp.Changelog = append([]serverclient.ChangelogEntry{}, m.prepared.Changelog...)
	}
	return &cp
}

// CheckAndPrepare consulta a última release e, se for estritamente mais nova
// que currentVersion e trouxer URL + SHA-256 válidos, baixa em segundo plano.
func (m *Manager) CheckAndPrepare(ctx context.Context, currentVersion string) (*PreparedUpdate, error) {
	if m == nil || m.fetcher == nil {
		return nil, nil
	}
	m.mu.Lock()
	if m.checking {
		m.mu.Unlock()
		return m.Prepared(), nil
	}
	m.checking = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.checking = false
		m.mu.Unlock()
	}()

	rel, err := m.fetcher.GetLatestRelease(ctx)
	if err != nil {
		return nil, err
	}
	if rel == nil {
		return nil, nil
	}
	latest := strings.TrimSpace(rel.Version)
	if latest == "" {
		latest = strings.TrimPrefix(strings.TrimSpace(rel.Tag), "v")
	}
	if latest == "" || latest == "0.0.0" || CompareVersions(latest, currentVersion) <= 0 {
		return nil, nil
	}

	asset := selectAssetForOS(rel, m.goos)
	if asset == nil || strings.TrimSpace(asset.URL) == "" {
		return nil, nil
	}
	expectedSHA := strings.ToLower(strings.TrimSpace(asset.SHA256))
	if !isValidNonZeroSHA256(expectedSHA) {
		return nil, fmt.Errorf("updater: checksum SHA-256 ausente ou inválido para %s", m.goos)
	}

	filename := safeAssetFilename(asset.Filename, asset.URL, latest, m.goos)
	targetDir := filepath.Join(m.cacheDir, sanitizePathPart(latest))
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return nil, fmt.Errorf("updater: criar cache de atualização: %w", err)
	}
	targetPath := filepath.Join(targetDir, filename)

	// Reaproveita arquivo já baixado e íntegro do cache local.
	if err := verifyFileSHA256(targetPath, expectedSHA); err != nil {
		if err := m.downloadAndVerify(ctx, asset.URL, targetPath, expectedSHA); err != nil {
			return nil, err
		}
	}
	if m.goos == "linux" {
		_ = os.Chmod(targetPath, 0o755)
	}

	tag := strings.TrimSpace(rel.Tag)
	if tag == "" {
		tag = "v" + latest
	}
	prep := &PreparedUpdate{
		Version:   latest,
		Tag:       tag,
		FilePath:  targetPath,
		SHA256:    expectedSHA,
		Mandatory: rel.Mandatory,
		Changelog: append([]serverclient.ChangelogEntry{}, rel.Changelog...),
	}
	m.mu.Lock()
	m.prepared = prep
	m.mu.Unlock()

	m.emitter.Emit(EventReady, *prep)
	return m.Prepared(), nil
}

// Apply revalida a integridade do arquivo em cache e dispara o aplicador
// da plataforma atual (instalador silencioso no Windows / troca atômica no Linux).
func (m *Manager) Apply() error {
	prep := m.Prepared()
	if prep == nil {
		return errors.New("updater: nenhuma atualização preparada")
	}
	if err := verifyFileSHA256(prep.FilePath, prep.SHA256); err != nil {
		return fmt.Errorf("updater: arquivo de atualização inválido: %w", err)
	}
	return applyPreparedUpdate(prep.FilePath)
}

func (m *Manager) downloadAndVerify(ctx context.Context, rawURL, targetPath, expectedSHA string) error {
	partPath := targetPath + ".part"
	_ = os.Remove(partPath)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(rawURL), nil)
	if err != nil {
		return fmt.Errorf("updater: requisição de download: %w", err)
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("updater: baixar atualização: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("updater: servidor respondeu HTTP %d ao baixar atualização", resp.StatusCode)
	}

	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("updater: criar arquivo temporário: %w", err)
	}
	hasher := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(f, hasher), resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(partPath)
		return fmt.Errorf("updater: gravar atualização: %w", copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(partPath)
		return fmt.Errorf("updater: fechar atualização: %w", closeErr)
	}

	gotSHA := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(gotSHA, expectedSHA) {
		_ = os.Remove(partPath)
		return fmt.Errorf("updater: checksum SHA-256 inválido (esperado %s, recebido %s)", expectedSHA, gotSHA)
	}

	_ = os.Remove(targetPath)
	if err := os.Rename(partPath, targetPath); err != nil {
		_ = os.Remove(partPath)
		return fmt.Errorf("updater: promover arquivo de atualização: %w", err)
	}
	return nil
}

func verifyFileSHA256(filePath, expectedSHA string) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, expectedSHA) {
		return fmt.Errorf("checksum divergente: %s != %s", got, expectedSHA)
	}
	return nil
}

func selectAssetForOS(rel *serverclient.LatestRelease, goos string) *serverclient.ReleaseAsset {
	switch goos {
	case "windows":
		return rel.Windows
	case "linux":
		return rel.Linux
	default:
		return nil
	}
}

func isValidNonZeroSHA256(sha string) bool {
	if len(sha) != 64 || strings.Trim(sha, "0") == "" {
		return false
	}
	_, err := hex.DecodeString(sha)
	return err == nil
}

func safeAssetFilename(declared, rawURL, version, goos string) string {
	name := filepath.Base(strings.TrimSpace(declared))
	if name == "" || name == "." || name == "/" {
		name = path.Base(strings.TrimSpace(rawURL))
		if i := strings.IndexByte(name, '?'); i >= 0 {
			name = name[:i]
		}
	}
	name = sanitizePathPart(name)
	if name == "" {
		if goos == "windows" {
			return fmt.Sprintf("Mesh-Setup-%s-amd64.exe", sanitizePathPart(version))
		}
		return fmt.Sprintf("Mesh-Launcher-%s-linux-amd64", sanitizePathPart(version))
	}
	return name
}

func sanitizePathPart(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		return ""
	}
	return out
}

// CompareVersions compara versões semver-like: >0 se a>b, <0 se a<b, 0 se
// iguais. Prefixo "v" e build (+meta) são ignorados; pré-lançamento tem
// precedência menor que a versão final (1.0.0-beta.1 < 1.0.0).
func CompareVersions(a, b string) int {
	coreA, preA, okA := splitVersion(a)
	coreB, preB, okB := splitVersion(b)
	if !okA || !okB {
		return strings.Compare(normalizeVersion(a), normalizeVersion(b))
	}
	if c := compareVersionCore(coreA, coreB); c != 0 {
		return c
	}
	return comparePrerelease(preA, preB)
}

func splitVersion(v string) ([]int, string, bool) {
	v = normalizeVersion(v)
	if v == "" {
		return nil, "", false
	}
	pre := ""
	if i := strings.IndexByte(v, '-'); i >= 0 {
		pre = v[i+1:]
		v = v[:i]
		if j := strings.IndexByte(pre, '+'); j >= 0 {
			pre = pre[:j]
		}
	} else if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	var out []int
	for _, part := range strings.Split(v, ".") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 0 {
			return nil, "", false
		}
		out = append(out, n)
	}
	return out, pre, len(out) > 0
}

func normalizeVersion(v string) string {
	return strings.TrimPrefix(strings.TrimSpace(v), "v")
}

func compareVersionCore(a, b []int) int {
	for i := 0; i < len(a) || i < len(b); i++ {
		var va, vb int
		if i < len(a) {
			va = a[i]
		}
		if i < len(b) {
			vb = b[i]
		}
		if va != vb {
			if va > vb {
				return 1
			}
			return -1
		}
	}
	return 0
}

func comparePrerelease(a, b string) int {
	if a == "" && b == "" {
		return 0
	}
	if a == "" {
		return 1
	}
	if b == "" {
		return -1
	}
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		if i >= len(as) {
			return -1
		}
		if i >= len(bs) {
			return 1
		}
		ai, aErr := strconv.Atoi(as[i])
		bi, bErr := strconv.Atoi(bs[i])
		switch {
		case aErr == nil && bErr == nil:
			if ai != bi {
				if ai > bi {
					return 1
				}
				return -1
			}
		case aErr == nil:
			return -1
		case bErr == nil:
			return 1
		default:
			if c := strings.Compare(as[i], bs[i]); c != 0 {
				return c
			}
		}
	}
	return 0
}
