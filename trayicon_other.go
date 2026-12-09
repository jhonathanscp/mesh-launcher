//go:build !windows && !linux

package main

import _ "embed"

// Demais plataformas: PNG direto.
//
//go:embed build/appicon.png
var trayIconBytes []byte
