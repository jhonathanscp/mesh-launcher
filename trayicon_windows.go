//go:build windows

package main

import _ "embed"

// No Windows, o systray.SetIcon exige um .ICO válido (CreateIconFromResourceEx
// não aceita PNG solto). O mesmo arquivo serve de ícone do executável no
// build do Wails (build/windows/icon.ico).
//
//go:embed build/windows/icon.ico
var trayIconBytes []byte
