-- Cache negativo local da resolução de títulos: títulos que o servidor
-- respondeu explicitamente como não-resolvidos (HTTP 200, fora de
-- "resolved") são registrados com o instante da tentativa. O sincronizador
-- os pula por um TTL (7 dias) em vez de reenviá-los a cada abertura/sync —
-- sem isso, milhares de títulos sem match eram re-resolvidos a cada startup.
CREATE TABLE IF NOT EXISTS resolve_attempts (
    normalized_title TEXT PRIMARY KEY,
    attempted_at     TEXT NOT NULL
);
