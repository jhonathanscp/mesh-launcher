//go:build linux

package main

import _ "embed"

// No Linux o systray aceita PNG diretamente.
//
//go:embed build/appicon.png
var trayIconBytes []byte
