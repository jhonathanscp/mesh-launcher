-- 000003_catalog_first.sql — Catalog-First: catalog_cache sincronizado do
-- servidor (campos leves), watermark em catalog_meta e FTS5 do catálogo
-- para a busca instantânea do Explorar. Apenas URLs — nunca binários.

ALTER TABLE catalog_cache ADD COLUMN normalized_name TEXT NOT NULL DEFAULT '';
ALTER TABLE catalog_cache ADD COLUMN header_url TEXT NOT NULL DEFAULT '';
ALTER TABLE catalog_cache ADD COLUMN popularity_score REAL NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS catalog_meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- Busca textual do catálogo (external-content, triggers como no 000001).
-- Os nomes das colunas FTS precisam coincidir com os da tabela de conteúdo.
CREATE VIRTUAL TABLE IF NOT EXISTS catalog_cache_fts USING fts5(
    title,
    normalized_name,
    content='catalog_cache',
    content_rowid='steam_app_id',
    tokenize='unicode61 remove_diacritics 2'
);

-- Popula o índice com as linhas já existentes no cache.
INSERT INTO catalog_cache_fts(catalog_cache_fts) VALUES ('rebuild');

DROP TRIGGER IF EXISTS catalog_cache_ai;
CREATE TRIGGER catalog_cache_ai
AFTER INSERT ON catalog_cache
BEGIN
    INSERT INTO catalog_cache_fts(rowid, title, normalized_name)
    VALUES (new.steam_app_id, new.title, new.normalized_name);
END;

DROP TRIGGER IF EXISTS catalog_cache_ad;
CREATE TRIGGER catalog_cache_ad
AFTER DELETE ON catalog_cache
BEGIN
    INSERT INTO catalog_cache_fts(catalog_cache_fts, rowid, title, normalized_name)
    VALUES ('delete', old.steam_app_id, old.title, old.normalized_name);
END;

DROP TRIGGER IF EXISTS catalog_cache_au;
CREATE TRIGGER catalog_cache_au
AFTER UPDATE ON catalog_cache
BEGIN
    INSERT INTO catalog_cache_fts(catalog_cache_fts, rowid, title, normalized_name)
    VALUES ('delete', old.steam_app_id, old.title, old.normalized_name);
    INSERT INTO catalog_cache_fts(rowid, title, normalized_name)
    VALUES (new.steam_app_id, new.title, new.normalized_name);
END;
