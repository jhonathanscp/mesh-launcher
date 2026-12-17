package main

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"fyne.io/systray"
	"github.com/jhonathanscp/mesh-launcher/internal/downloader"
)

const trayDoubleClickWindow = 500 * time.Millisecond

// doubleClickDetector detecta dois cliques consecutivos dentro da janela
// configurada (ex.: 500 ms) para restaurar o launcher ao dar duplo clique na bandeja.
type doubleClickDetector struct {
	mu      sync.Mutex
	lastTap time.Time
	window  time.Duration
	now     func() time.Time
}

func (d *doubleClickDetector) Tap() bool {
	nowFn := d.now
	if nowFn == nil {
		nowFn = time.Now
	}
	window := d.window
	if window <= 0 {
		window = trayDoubleClickWindow
	}

	now := nowFn()

	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.lastTap.IsZero() && now.Sub(d.lastTap) <= window {
		d.lastTap = time.Time{}
		return true
	}
	d.lastTap = now
	return false
}

type trayStatusKind int

const (
	trayStatusIdle trayStatusKind = iota
	trayStatusPlaying
	trayStatusDownloading
	trayStatusPaused
)

// trayStatus resume o estado ao vivo exibido no cabeçalho do menu da bandeja.
type trayStatus struct {
	Version          string
	RunningGameTitle string
	ActiveDownloads  int
	PausedDownloads  int
	TotalSpeedBPS    int64
}

func formatTrayStatus(s trayStatus) (string, trayStatusKind) {
	if title := strings.TrimSpace(s.RunningGameTitle); title != "" {
		return "Jogando: " + title, trayStatusPlaying
	}
	if s.ActiveDownloads > 0 {
		if s.TotalSpeedBPS > 0 {
			return fmt.Sprintf("Baixando (%d) • %s", s.ActiveDownloads, formatTraySpeed(s.TotalSpeedBPS)), trayStatusDownloading
		}
		return fmt.Sprintf("Baixando (%d) • preparando...", s.ActiveDownloads), trayStatusDownloading
	}
	if s.PausedDownloads == 1 {
		return "1 download pausado", trayStatusPaused
	}
	if s.PausedDownloads > 1 {
		return fmt.Sprintf("%d downloads pausados", s.PausedDownloads), trayStatusPaused
	}
	return "Em segundo plano", trayStatusIdle
}

func formatTraySpeed(bps int64) string {
	if bps <= 0 {
		return "0 KB/s"
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case bps >= gb:
		return fmt.Sprintf("%.2f GB/s", float64(bps)/float64(gb))
	case bps >= mb:
		return fmt.Sprintf("%.1f MB/s", float64(bps)/float64(mb))
	default:
		kbs := float64(bps) / float64(kb)
		if kbs < 1 {
			kbs = 1
		}
		return fmt.Sprintf("%.0f KB/s", kbs)
	}
}

// computePopupRect calcula a posição do popup acima/à esquerda do cursor,
// mantendo uma margem segura dentro da área útil do monitor (sem sobrepor a taskbar).
func computePopupRect(cursorX, cursorY, popupW, popupH, workLeft, workTop, workRight, workBottom int32) (int32, int32) {
	const (
		cursorGap = int32(6)
		margin    = int32(8)
	)

	x := cursorX - popupW + cursorGap
	y := cursorY - popupH - cursorGap

	// Se não couber acima do cursor (ex.: taskbar no topo), abre logo abaixo.
	if y < workTop+margin {
		y = cursorY + cursorGap
	}

	minX := workLeft + margin
	maxX := workRight - popupW - margin
	if maxX < minX {
		x = workLeft + (workRight-workLeft-popupW)/2
	} else {
		if x < minX {
			x = minX
		} else if x > maxX {
			x = maxX
		}
	}

	minY := workTop + margin
	maxY := workBottom - popupH - margin
	if maxY < minY {
		y = workTop + (workBottom-workTop-popupH)/2
	} else {
		if y < minY {
			y = minY
		} else if y > maxY {
			y = maxY
		}
	}

	return x, y
}

func formattedLauncherVersion() string {
	v := strings.TrimSpace(currentVersion)
	if v == "" {
		return "v1.0.0"
	}
	if strings.HasPrefix(v, "v") || strings.HasPrefix(v, "V") {
		return "v" + v[1:]
	}
	return "v" + v
}

func (a *App) buildTrayStatus() trayStatus {
	status := trayStatus{
		Version: formattedLauncherVersion(),
	}
	if a == nil {
		return status
	}

	if runningID := a.GetRunningGameAppID(); runningID > 0 {
		status.RunningGameTitle = "Jogo em execução"
		if a.library != nil {
			if game, err := a.library.GetByAppID(a.appCtx(), runningID); err == nil {
				if title := strings.TrimSpace(game.Title); title != "" {
					status.RunningGameTitle = title
				}
			}
		}
	}

	if items, err := a.ListDownloads(); err == nil {
		for _, item := range items {
			switch item.Status {
			case downloader.StatusDownloading, downloader.StatusResolving, downloader.StatusQueued, downloader.StatusSeeding:
				status.ActiveDownloads++
				if item.DownloadSpeedBPS > 0 {
					status.TotalSpeedBPS += item.DownloadSpeedBPS
				}
			case downloader.StatusPaused:
				status.PausedDownloads++
			}
		}
	}

	return status
}

// setupTray registra a bandeja via systray.Register (compatível com o loop
// principal do Wails — nunca bloqueia a thread da wails.Run).
func setupTray(app *App) {
	dbl := &doubleClickDetector{window: trayDoubleClickWindow}
	systray.Register(func() {
		if len(trayIconBytes) == 0 {
			log.Printf("mesh-launcher: ícone da bandeja vazio (build/windows/icon.ico ou build/appicon.png)")
		} else {
			// Windows: .ICO válido via trayicon_windows.go; Linux: PNG.
			systray.SetIcon(trayIconBytes)
		}
		systray.SetTitle("Mesh Launcher")
		systray.SetTooltip("Mesh Launcher • Duplo clique para abrir")

		initPlatformTray(app, dbl)
	}, func() {
		closePlatformTray()
	})
}

func watchTrayItem(item *systray.MenuItem, fn func()) {
	go func() {
		for range item.ClickedCh {
			fn()
		}
	}()
}
