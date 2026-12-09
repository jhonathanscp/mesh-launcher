-- 000001_initial_schema.sql — esquema inicial do SQLite local do Mesh Launcher.
-- Aplicada por internal/database (migrator.go) via embed.FS.
-- PRAGMAs (WAL, busy_timeout, foreign_keys) são configurados na abertura da conexão.

CREATE TABLE IF NOT EXISTS sources (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    url           TEXT NOT NULL UNIQUE,
    enabled       INTEGER NOT NULL DEFAULT 1,
    items_count   INTEGER NOT NULL DEFAULT 0,
    last_synced_at TEXT,
    last_error    TEXT,
    created_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS source_items (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    source_id       TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    raw_title       TEXT NOT NULL,
    normalized_title TEXT NOT NULL,
    steam_app_id    INTEGER,
    uris_json       TEXT NOT NULL,
    file_size       TEXT NOT NULL DEFAULT '',
    upload_date     TEXT NOT NULL DEFAULT '',
    UNIQUE(source_id, raw_title)
);

CREATE INDEX IF NOT EXISTS idx_source_items_normalized_title ON source_items(normalized_title);
CREATE INDEX IF NOT EXISTS idx_source_items_steam_app_id ON source_items(steam_app_id);
CREATE INDEX IF NOT EXISTS idx_source_items_source_id ON source_items(source_id);

-- Busca textual instantânea (FTS5, external-content) sincronizada por triggers.
CREATE VIRTUAL TABLE IF NOT EXISTS source_items_fts USING fts5(
    raw_title,
    normalized_title,
    content='source_items',
    content_rowid='id',
    tokenize='unicode61 remove_diacritics 2'
);

DROP TRIGGER IF EXISTS source_items_ai;
CREATE TRIGGER source_items_ai
AFTER INSERT ON source_items
BEGIN
    INSERT INTO source_items_fts(rowid, raw_title, normalized_title)
    VALUES (new.id, new.raw_title, new.normalized_title);
END;

DROP TRIGGER IF EXISTS source_items_ad;
CREATE TRIGGER source_items_ad
AFTER DELETE ON source_items
BEGIN
    INSERT INTO source_items_fts(source_items_fts, rowid, raw_title, normalized_title)
    VALUES ('delete', old.id, old.raw_title, old.normalized_title);
END;

DROP TRIGGER IF EXISTS source_items_au;
CREATE TRIGGER source_items_au
AFTER UPDATE ON source_items
BEGIN
    INSERT INTO source_items_fts(source_items_fts, rowid, raw_title, normalized_title)
    VALUES ('delete', old.id, old.raw_title, old.normalized_title);
    INSERT INTO source_items_fts(rowid, raw_title, normalized_title)
    VALUES (new.id, new.raw_title, new.normalized_title);
END;

CREATE TABLE IF NOT EXISTS catalog_cache (
    steam_app_id        INTEGER PRIMARY KEY,
    title               TEXT NOT NULL,
    slug                TEXT NOT NULL,
    cover_url           TEXT NOT NULL DEFAULT '',
    banner_url          TEXT NOT NULL DEFAULT '',
    screenshots_json    TEXT NOT NULL DEFAULT '[]',
    description         TEXT NOT NULL DEFAULT '',
    developer           TEXT NOT NULL DEFAULT '',
    release_year        INTEGER,
    genres_json         TEXT NOT NULL DEFAULT '[]',
    save_paths_win_json TEXT NOT NULL DEFAULT '[]',
    save_paths_linux_json TEXT NOT NULL DEFAULT '[]',
    updated_at          TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS library_games (
    steam_app_id        INTEGER PRIMARY KEY,
    title               TEXT NOT NULL,
    exe_path            TEXT NOT NULL DEFAULT '',
    launch_args         TEXT NOT NULL DEFAULT '',
    custom_save_path    TEXT NOT NULL DEFAULT '',
    auto_cloud_save     INTEGER NOT NULL DEFAULT 1,
    playtime_minutes    INTEGER NOT NULL DEFAULT 0,
    last_played_at      TEXT,
    last_synced_sha256  TEXT NOT NULL DEFAULT '',
    updated_at          TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS downloads (
    infohash          TEXT PRIMARY KEY,
    steam_app_id      INTEGER,
    title             TEXT NOT NULL,
    magnet_uri        TEXT NOT NULL,
    save_dir          TEXT NOT NULL,
    status            TEXT NOT NULL,
    total_bytes       INTEGER NOT NULL DEFAULT 0,
    downloaded_bytes  INTEGER NOT NULL DEFAULT 0,
    error_message     TEXT NOT NULL DEFAULT '',
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_downloads_status ON downloads(status);
CREATE INDEX IF NOT EXISTS idx_library_games_last_played_at ON library_games(last_played_at);
