package downloader

import (
	"context"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// EventEmitter é injetado por app.go (adapter sobre o runtime do Wails).
// Pacotes em internal/ nunca importam wails/v2/pkg/runtime diretamente.
type EventEmitter interface {
	Emit(eventName string, data ...any)
}

// Eventos emitidos pelos providers de download (payloads via EventEmitter).
const (
	EventProgress  = "downloads:progress"  // payload: []DownloadProgress (fila unificada)
	EventUpdated   = "downloads:updated"   // payload: DownloadProgress (transição de estado HTTP)
	EventCompleted = "downloads:completed" // payload: DownloadProgress
)

// Status espelham repository.Download.Status (persistido no SQLite).
const (
	StatusQueued      = "queued"
	StatusResolving   = "resolving" // HTTP: resolvendo o hoster antes do arquivo
	StatusDownloading = "downloading"
	StatusPaused      = "paused"
	StatusSeeding     = "seeding"
	StatusCompleted   = "completed"
	StatusError       = "error"
)

// Protocolos roteados pelo gerenciador unificado de fila.
const (
	ProtocolTorrent = "torrent" // magnet: / .torrent (motor BitTorrent)
	ProtocolHTTP    = "http"    // http:// ou https:// (HTTPProvider)
)

// AddDownloadRequest é o pedido de novo download (magnet ou HTTP).
// URI genérica tem precedência; MagnetURI é mantido por compatibilidade
// com chamadores existentes.
type AddDownloadRequest struct {
	Title      string `json:"title"`
	URI        string `json:"uri,omitempty"`
	MagnetURI  string `json:"magnet_uri"`
	SteamAppID *int64 `json:"steam_app_id,omitempty"`
	SaveDir    string `json:"save_dir,omitempty"`
	// SourceItemID, quando presente, referencia o item da fonte de origem.
	SourceItemID *int64 `json:"source_item_id,omitempty"`
}

// EffectiveURI devolve a URI a baixar (campo genérico ou o legado magnet).
func (r AddDownloadRequest) EffectiveURI() string {
	if strings.TrimSpace(r.URI) != "" {
		return strings.TrimSpace(r.URI)
	}
	return strings.TrimSpace(r.MagnetURI)
}

// IsHTTPURI informa se a URI é http:// ou https:// (rota HTTPProvider).
func IsHTTPURI(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// DownloadProgress é a telemetria emitida para a UI (Evento downloads:progress).
type DownloadProgress struct {
	Infohash         string  `json:"infohash"`
	SteamAppID       *int64  `json:"steam_app_id,omitempty"`
	Title            string  `json:"title"`
	Status           string  `json:"status"`
	ProgressPercent  float64 `json:"progress_percent"`
	DownloadedBytes  int64   `json:"downloaded_bytes"`
	TotalBytes       int64   `json:"total_bytes"`
	DownloadSpeedBPS int64   `json:"download_speed_bps"`
	UploadSpeedBPS   int64   `json:"upload_speed_bps"`
	PeersConnected   int     `json:"peers_connected"`
	SaveDir          string  `json:"save_dir"`
	// HasMetadata é false enquanto o magnet ainda não trouxe os metadados
	// (Info()==nil): a UI mostra "Obtendo metadados..." em vez de 0 B/ETA 0s.
	HasMetadata bool `json:"has_metadata"`
	// ErrorMessage é o último erro persistido (magnet/storage), se houver.
	ErrorMessage string `json:"error_message,omitempty"`
	// Protocolo/host do download: torrent ou http (+ hoster amigável).
	Protocol    string `json:"protocol"`
	HosterLabel string `json:"hoster_label,omitempty"`
	// Filename é o nome real do arquivo HTTP (vazio em torrents).
	Filename string `json:"filename,omitempty"`
	// SourceURL é a URI original escolhida (magnet ou URL do hoster).
	SourceURL string `json:"source_url,omitempty"`
	// ETASeconds é -1 quando desconhecido (sem velocidade ou sem total).
	ETASeconds int64 `json:"eta_seconds"`
}

// GamePauseController é opcionalmente implementado por providers que
// suportam pausa automática ao iniciar jogo e retomada exclusiva desses
// itens ao encerrar a sessão (Item 4).
type GamePauseController interface {
	PauseAllForGame(ctx context.Context) error
	ResumeAutoPaused(ctx context.Context) error
}

// IdleSuspender é opcionalmente implementado por providers que liberam
// conexões/estruturas ociosas ao descarregar para a bandeja (Item 6).
type IdleSuspender interface {
	SuspendIfIdle() error
}

// DownloadProvider abstrai o motor de downloads (BitTorrent hoje, HTTP na v2).
type DownloadProvider interface {
	Start(ctx context.Context) error
	AddMagnet(ctx context.Context, req AddDownloadRequest) (infohash string, err error)
	Pause(ctx context.Context, infohash string) error
	Resume(ctx context.Context, infohash string) error
	Remove(ctx context.Context, infohash string, deleteFiles bool) error
	List(ctx context.Context) ([]DownloadProgress, error)
	ApplyLimits(downloadKBps, uploadKBps, maxConnsPerTorrent int)
	Close() error
}

var (
	ErrAlreadyExists  = errors.New("downloader: download já existe para este infohash")
	ErrNotFound       = errors.New("downloader: download não encontrado")
	ErrInvalidMagnet  = errors.New("downloader: magnet URI inválido")
	ErrInvalidHTTP    = errors.New("downloader: URL HTTP inválida")
	ErrUnsupportedHost = errors.New("downloader: hoster exige verificação manual ou não suporta download direto — abra o link no navegador")
	ErrClosed         = errors.New("downloader: provider encerrado")
	ErrNotImplemented = errors.New("downloader: funcionalidade ainda não habilitada")
)

// ExtractInfohash extrai e valida o infohash (40 hex minúsculos) de um
// magnet URI. Aceita também a forma base32 de 32 caracteres (btih v1).
func ExtractInfohash(magnet string) (string, error) {
	magnet = strings.TrimSpace(magnet)
	if magnet == "" {
		return "", fmt.Errorf("%w: URI vazia", ErrInvalidMagnet)
	}
	u, err := url.Parse(magnet)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidMagnet, err)
	}
	if !strings.EqualFold(u.Scheme, "magnet") {
		return "", fmt.Errorf("%w: esquema %q não é magnet", ErrInvalidMagnet, u.Scheme)
	}
	xt := ""
	for _, v := range u.Query()["xt"] {
		if strings.HasPrefix(strings.ToLower(v), "urn:btih:") {
			xt = v[len("urn:btih:"):]
			break
		}
	}
	if xt == "" {
		return "", fmt.Errorf("%w: parâmetro xt=urn:btih ausente", ErrInvalidMagnet)
	}
	return NormalizeInfohash(xt)
}

// NormalizeInfohash valida um hash btih e o devolve em hex minúsculo de 40 chars.
func NormalizeInfohash(hash string) (string, error) {
	hash = strings.TrimSpace(hash)
	if len(hash) == 40 {
		lower := strings.ToLower(hash)
		if _, err := hex.DecodeString(lower); err != nil {
			return "", fmt.Errorf("%w: infohash não é hexadecimal", ErrInvalidMagnet)
		}
		return lower, nil
	}
	if len(hash) == 32 {
		decoded, err := base32.StdEncoding.DecodeString(strings.ToUpper(hash))
		if err != nil {
			return "", fmt.Errorf("%w: infohash base32 inválido: %v", ErrInvalidMagnet, err)
		}
		if len(decoded) != 20 {
			return "", fmt.Errorf("%w: infohash base32 decodificado tem %d bytes, want 20", ErrInvalidMagnet, len(decoded))
		}
		return hex.EncodeToString(decoded), nil
	}
	return "", fmt.Errorf("%w: infohash com %d caracteres, want 40 (hex) ou 32 (base32)", ErrInvalidMagnet, len(hash))
}

// ProgressPercent calcula o percentual 0–100 (0 quando o total é desconhecido).
func ProgressPercent(downloaded, total int64) float64 {
	if total <= 0 || downloaded <= 0 {
		if downloaded > 0 && total > 0 {
			return 100
		}
		return 0
	}
	pct := float64(downloaded) / float64(total) * 100
	if pct > 100 {
		return 100
	}
	return pct
}

// ComputeETASeconds estima os segundos restantes. Retorna -1 quando a
// velocidade é zero/desconhecida e o total ainda não foi atingido.
func ComputeETASeconds(downloaded, total, speedBPS int64) int64 {
	if total > 0 && downloaded >= total {
		return 0
	}
	remaining := total - downloaded
	if remaining <= 0 {
		return 0
	}
	if speedBPS <= 0 {
		return -1
	}
	return remaining / speedBPS
}

// --- velocidade suavizada por EMA (tau = 10s, janela efetiva ~15-20s) ---

const (
	defaultEMATau        = 10 * time.Second
	minEMASampleInterval = 400 * time.Millisecond
	emaZeroHoldTicks     = 3
)

// emaSpeedTracker calcula a velocidade média exponencial contínua em B/s.
// Evita oscilações abruptas no ETA, mantém uma retenção curta em micro-quedas
// e exige intervalo mínimo entre amostras (sem dupla amostragem via List()).
type emaSpeedTracker struct {
	mu          sync.Mutex
	tau         time.Duration
	minSampleDt time.Duration
	hasSample   bool
	lastAt      time.Time
	lastDown    int64
	lastUp      int64
	downEMA     float64
	upEMA       float64
	hasRate     bool
	idleTicks   int
}

func newEMASpeedTracker(tau time.Duration) *emaSpeedTracker {
	if tau <= 0 {
		tau = defaultEMATau
	}
	return &emaSpeedTracker{
		tau:         tau,
		minSampleDt: minEMASampleInterval,
	}
}

// Add registra totais acumulados de bytes e devolve download/upload B/s suavizados.
func (t *emaSpeedTracker) Add(now time.Time, downloaded, uploaded int64) (downBPS, upBPS int64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !t.hasSample {
		t.hasSample = true
		t.lastAt = now
		t.lastDown = downloaded
		t.lastUp = uploaded
		return 0, 0
	}

	dt := now.Sub(t.lastAt)
	if dt < t.minSampleDt {
		return int64(math.Round(t.downEMA)), int64(math.Round(t.upEMA))
	}

	dtSec := dt.Seconds()
	dDown := downloaded - t.lastDown
	if dDown < 0 {
		dDown = 0
	}
	dUp := uploaded - t.lastUp
	if dUp < 0 {
		dUp = 0
	}
	instDown := float64(dDown) / dtSec
	instUp := float64(dUp) / dtSec

	t.lastAt = now
	t.lastDown = downloaded
	t.lastUp = uploaded

	if dDown == 0 && dUp == 0 {
		t.idleTicks++
		if t.idleTicks >= emaZeroHoldTicks {
			t.downEMA = 0
			t.upEMA = 0
		} else if t.hasRate {
			decay := math.Exp(-dtSec / t.tau.Seconds())
			t.downEMA *= decay
			t.upEMA *= decay
		}
		return int64(math.Round(t.downEMA)), int64(math.Round(t.upEMA))
	}

	t.idleTicks = 0
	if !t.hasRate {
		t.downEMA = instDown
		t.upEMA = instUp
		t.hasRate = true
	} else {
		alpha := 1.0 - math.Exp(-dtSec/t.tau.Seconds())
		if alpha > 1 {
			alpha = 1
		}
		if alpha < 0 {
			alpha = 0
		}
		t.downEMA += alpha * (instDown - t.downEMA)
		t.upEMA += alpha * (instUp - t.upEMA)
	}
	return int64(math.Round(t.downEMA)), int64(math.Round(t.upEMA))
}

// Current devolve a última taxa suavizada sem alterar o estado do tracker (read-only).
func (t *emaSpeedTracker) Current() (downBPS, upBPS int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return int64(math.Round(t.downEMA)), int64(math.Round(t.upEMA))
}

// Reset zera a janela EMA (chamado em pausa/retomada).
func (t *emaSpeedTracker) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.hasSample = false
	t.lastAt = time.Time{}
	t.lastDown = 0
	t.lastUp = 0
	t.downEMA = 0
	t.upEMA = 0
	t.hasRate = false
	t.idleTicks = 0
}

// sortedProgresses ordena a telemetria por título (saída estável para a UI).
func sortedProgresses(list []DownloadProgress) {
	sort.Slice(list, func(i, j int) bool { return list[i].Title < list[j].Title })
}
