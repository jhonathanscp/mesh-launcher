-- 000005_http_downloads.sql — downloads HTTP/HTTPS na mesma fila dos torrents.
-- protocol: 'torrent' (magnet/.torrent) | 'http' (hoster/link direto).
-- resolved_url: URL direta resolvida pelo hoster (vazia até resolver).
-- filename: nome real do arquivo (Content-Disposition/hoster), sanitizado.
ALTER TABLE downloads ADD COLUMN protocol TEXT NOT NULL DEFAULT 'torrent';
ALTER TABLE downloads ADD COLUMN resolved_url TEXT NOT NULL DEFAULT '';
ALTER TABLE downloads ADD COLUMN filename TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_downloads_protocol ON downloads(protocol);
