// Package savesync implementa Cloud Saves: compactação ZIP, SHA-256,
// backup preventivo e proteção contra Zip Slip (Etapa 5 do PLANO_ACAO.md).
// A expansão de caminhos por sistema operacional vive em
// paths_windows.go/paths_linux.go com build tags explícitas.
package savesync
