//go:build !windows

package main

import (
	"fmt"

	"fyne.io/systray"
)

func initPlatformTray(app *App, dbl *doubleClickDetector) {
	systray.SetOnTapped(func() {
		if dbl != nil && dbl.Tap() {
			go app.showFromTray()
		}
	})

	header := systray.AddMenuItem(fmt.Sprintf("Mesh Launcher (%s)", formattedLauncherVersion()), "Estado do Mesh Launcher")
	header.Disable()
	systray.AddSeparator()

	mOpen := systray.AddMenuItem("Abrir Mesh", "Mostrar a janela do Mesh Launcher (2× clique)")
	mPauseAll := systray.AddMenuItem("Pausar downloads", "Pausar downloads ativos")
	mResumeAll := systray.AddMenuItem("Retomar downloads", "Retomar downloads pausados")
	systray.AddSeparator()
	mQuit := systray.AddMenuItem("Sair do Mesh", "Encerrar o Mesh Launcher")

	watchTrayItem(mOpen, app.showFromTray)
	watchTrayItem(mPauseAll, func() { _ = app.PauseAllDownloads() })
	watchTrayItem(mResumeAll, func() { _ = app.ResumeAllDownloads() })
	watchTrayItem(mQuit, app.QuitApp)
}

func closePlatformTray() {}
