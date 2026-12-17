-- 000006_trending_and_trailers.sql — ranking semanal em alta e trailer principal por jogo.
ALTER TABLE catalog_cache ADD COLUMN trending_rank INTEGER NOT NULL DEFAULT 0;
ALTER TABLE catalog_cache ADD COLUMN trailer_url TEXT NOT NULL DEFAULT '';
ALTER TABLE catalog_cache ADD COLUMN trailer_thumb_url TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_catalog_cache_trending_rank ON catalog_cache(trending_rank);
