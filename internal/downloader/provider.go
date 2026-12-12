package downloader

import (
	"context"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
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

// --- velocidade média móvel (janela de 3s) ---

type speedSample struct {
	at         time.Time
	downloaded int64
	uploaded   int64
}

// speedTracker mantém amostras dos últimos 3s e calcula a média pela janela.
type speedTracker struct {
	mu      sync.Mutex
	window  time.Duration
	samples []speedSample
}

func newSpeedTracker(window time.Duration) *speedTracker {
	return &speedTracker{window: window}
}

// Add registra uma amostra (totais acumulados) e devolve download/upload B/s.
func (t *speedTracker) Add(now time.Time, downloaded, uploaded int64) (downBPS, upBPS int64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.samples = append(t.samples, speedSample{at: now, downloaded: downloaded, uploaded: uploaded})
	cutoff := now.Add(-t.window)
	// Descarta amostras fora da janela, mantendo ao menos duas para a média.
	drop := len(t.samples) - 2
	kept := t.samples[:0]
	for i, smp := range t.samples {
		if i >= drop || !smp.at.Before(cutoff) {
			kept = append(kept, smp)
		}
	}
	t.samples = kept

	if len(t.samples) < 2 {
		return 0, 0
	}
	first := t.samples[0]
	last := t.samples[len(t.samples)-1]
	secs := last.at.Sub(first.at).Seconds()
	if secs <= 0 {
		return 0, 0
	}
	down := last.downloaded - first.downloaded
	up := last.uploaded - first.uploaded
	if down < 0 {
		down = 0
	}
	if up < 0 {
		up = 0
	}
	return int64(float64(down) / secs), int64(float64(up) / secs)
}

// sortedProgresses ordena a telemetria por título (saída estável para a UI).
func sortedProgresses(list []DownloadProgress) {
	sort.Slice(list, func(i, j int) bool { return list[i].Title < list[j].Title })
}
