-- 000004_source_etag.sql — ETag/Last-Modified por fonte para sync
-- condicional (If-None-Match): espelhos inalterados respondem 304 e a
-- sincronização termina sem baixar nem reprocessar o JSON.

ALTER TABLE sources ADD COLUMN etag TEXT NOT NULL DEFAULT '';
ALTER TABLE sources ADD COLUMN last_modified TEXT NOT NULL DEFAULT '';
