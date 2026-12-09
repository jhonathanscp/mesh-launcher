// Package downloader define a interface DownloadProvider e a implementação
// BitTorrent (anacrolix/torrent) com telemetria (Etapa 2 do PLANO_ACAO.md).
// Eventos são emitidos via interface EventEmitter injetada por app.go;
// este pacote nunca importa o runtime do Wails.
package downloader
