package main

import (
	"context"
	"embed"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"

	"fyne.io/systray"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var assets embed.FS

// setupFileLogger grava o log de inicialização/crash em
// os.UserConfigDir()/mesh/launcher.log (além de stderr). Essencial no
// binário Windows (-H windowsgui), onde stdout/stderr são suprimidos e
// qualquer falha seria silenciosa.
func setupFileLogger() *os.File {
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil
	}
	logPath := filepath.Join(dir, "mesh", "launcher.log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return nil
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil
	}
	// Arquivo PRIMEIRO: no binário windowsgui o stderr é inválido e um
	// MultiWriter para no primeiro erro — stderr primeiro impediria
	// qualquer escrita no arquivo de log.
	log.SetOutput(io.MultiWriter(f, os.Stderr))
	return f
}

// main é o ponto de entrada: janela frameless tray-first (Etapa 3).
// Fechar/esconder mantém o processo vivo na bandeja; "Sair" encerra tudo.
func main() {
	if logFile := setupFileLogger(); logFile != nil {
		defer logFile.Close()
	}
	// Panics na goroutine principal viram registro em arquivo (nunca silenciosos).
	// Panics em outras goroutines (ex.: OnStartup do Wails) são recuperados
	// no próprio startup — ver app.go.
	defer func() {
		if r := recover(); r != nil {
			log.Printf("PANIC na main: %v\n%s", r, debug.Stack())
			os.Exit(2)
		}
	}()

	log.Printf("mesh-launcher iniciando (pid %d)", os.Getpid())

	// Instância única: como fechar/esconder mantém o processo na bandeja,
	// abrir o exe de novo NÃO pode criar um segundo processo disputando o
	// mesmo SQLite/servidor. A segunda instância encerra na hora (a que
	// já roda continua na bandeja; use "Abrir Mesh" nela).
	lock, acquired := acquireInstanceLock()
	if !acquired {
		log.Printf("mesh-launcher: outra instância já está em execução (bandeja); encerrando esta")
		return
	}
	defer lock.Release()

	app := NewApp()

	setupTray(app)
	defer systray.Quit()

	err := wails.Run(&options.App{
		Title:     "Mesh Launcher",
		Width:     1280,
		Height:    800,
		Frameless: true,
		// Fechar (X) esconde na bandeja em vez de encerrar o processo.
		HideWindowOnClose: true,
		OnBeforeClose: func(ctx context.Context) bool {
			// Aplica a economia de RAM (about:blank) ao ocultar para a bandeja.
			app.handleWindowHide()
			return false
		},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		log.Printf("wails.Run encerrou com erro: %v", err)
		os.Exit(1)
	}
	log.Printf("mesh-launcher encerrado normalmente")
}

// setupTray registra a bandeja via systray.Register (compatível com o loop
// principal do Wails — nunca bloqueia a thread da wails.Run).
func setupTray(app *App) {
	systray.Register(func() {
		if len(trayIconBytes) == 0 {
			log.Printf("mesh-launcher: ícone da bandeja vazio (build/windows/icon.ico ou build/appicon.png)")
		} else {
			// Windows: .ICO válido via trayicon_windows.go; Linux: PNG.
			systray.SetIcon(trayIconBytes)
		}
		systray.SetTitle("Mesh Launcher")
		systray.SetTooltip("Mesh Launcher")

		mOpen := systray.AddMenuItem("Abrir Mesh", "Mostrar a janela do Mesh Launcher")
		mPauseAll := systray.AddMenuItem("Pausar Todos os Downloads", "Pausar downloads ativos")
		mResumeAll := systray.AddMenuItem("Retomar Downloads", "Retomar downloads pausados")
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("Sair", "Encerrar o Mesh Launcher")

		watchTrayItem(mOpen, app.showFromTray)
		watchTrayItem(mPauseAll, func() { _ = app.PauseAllDownloads() })
		watchTrayItem(mResumeAll, func() { _ = app.ResumeAllDownloads() })
		watchTrayItem(mQuit, app.QuitApp)
	}, func() {
		// onExit da bandeja: os recursos já foram encerrados por QuitApp
		// ou pelo OnShutdown do Wails (closeResources é idempotente).
	})
}

func watchTrayItem(item *systray.MenuItem, fn func()) {
	go func() {
		for range item.ClickedCh {
			fn()
		}
	}()
}
