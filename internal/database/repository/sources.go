package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

var ErrNotFound = errors.New("repository: registro não encontrado")

// SourcesRepository acessa sources e source_items (com busca FTS5).
type SourcesRepository struct{ db *sql.DB }

func NewSources(db *sql.DB) *SourcesRepository { return &SourcesRepository{db: db} }

const sourceColumns = `id, name, url, enabled, items_count, last_synced_at, last_error, etag, last_modified, created_at,
	(SELECT COUNT(*) FROM source_items si WHERE si.source_id = sources.id AND si.steam_app_id IS NOT NULL)`

func scanSource(s *Source, scan func(...any) error) error {
	var enabled int
	var lastSynced, lastError sql.NullString
	if err := scan(&s.ID, &s.Name, &s.URL, &enabled, &s.ItemsCount, &lastSynced, &lastError, &s.ETag, &s.LastModified, &s.CreatedAt, &s.LinkedItems); err != nil {
		return err
	}
	s.Enabled = enabled != 0
	if lastSynced.Valid {
		v := lastSynced.String
		s.LastSyncedAt = &v
	}
	if lastError.Valid {
		v := lastError.String
		s.LastError = &v
	}
	return nil
}

func nullString(p *string) sql.NullString {
	if p == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *p, Valid: true}
}

// Create insere uma fonte. Se ID estiver vazio, gera um UUID v4.
func (r *SourcesRepository) Create(ctx context.Context, s *Source) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	if s.CreatedAt == "" {
		s.CreatedAt = nowUTC()
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO sources(id, name, url, enabled, items_count, last_synced_at, last_error, etag, last_modified, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.Name, s.URL, boolToInt(s.Enabled), s.ItemsCount, nullString(s.LastSyncedAt), nullString(s.LastError), s.ETag, s.LastModified, s.CreatedAt)
	if err != nil {
		return fmt.Errorf("repository: criar source: %w", err)
	}
	return nil
}

func (r *SourcesRepository) GetByID(ctx context.Context, id string) (*Source, error) {
	var s Source
	err := scanSource(&s, r.db.QueryRowContext(ctx,
		"SELECT "+sourceColumns+" FROM sources WHERE id = ?", id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *SourcesRepository) GetByURL(ctx context.Context, url string) (*Source, error) {
	var s Source
	err := scanSource(&s, r.db.QueryRowContext(ctx,
		"SELECT "+sourceColumns+" FROM sources WHERE url = ?", url).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *SourcesRepository) List(ctx context.Context) ([]Source, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+sourceColumns+" FROM sources ORDER BY name COLLATE NOCASE, created_at")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Source{}
	for rows.Next() {
		var s Source
		if err := scanSource(&s, rows.Scan); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Update grava os campos mutáveis de uma fonte existente.
func (r *SourcesRepository) Update(ctx context.Context, s *Source) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE sources SET name = ?, url = ?, enabled = ?, items_count = ?,
			last_synced_at = ?, last_error = ?, etag = ?, last_modified = ?
		WHERE id = ?`,
		s.Name, s.URL, boolToInt(s.Enabled), s.ItemsCount, nullString(s.LastSyncedAt), nullString(s.LastError), s.ETag, s.LastModified, s.ID)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

func (r *SourcesRepository) Delete(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM sources WHERE id = ?", id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

func requireAffected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- source_items ---

const itemColumns = "id, source_id, raw_title, normalized_title, steam_app_id, uris_json, file_size, upload_date"

func scanItem(it *SourceItem, scan func(...any) error) error {
	var appID sql.NullInt64
	if err := scan(&it.ID, &it.SourceID, &it.RawTitle, &it.NormalizedTitle, &appID, &it.URIsJSON, &it.FileSize, &it.UploadDate); err != nil {
		return err
	}
	if appID.Valid {
		v := appID.Int64
		it.SteamAppID = &v
	}
	return nil
}

// UpsertItems grava itens em uma única transação, resolvendo conflito por
// (source_id, raw_title). IDs gerados são refletidos nos structs.
func (r *SourcesRepository) UpsertItems(ctx context.Context, sourceID string, items []SourceItem) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO source_items(source_id, raw_title, normalized_title, steam_app_id, uris_json, file_size, upload_date)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(source_id, raw_title) DO UPDATE SET
			normalized_title = excluded.normalized_title,
			steam_app_id     = excluded.steam_app_id,
			uris_json        = excluded.uris_json,
			file_size        = excluded.file_size,
			upload_date      = excluded.upload_date`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for i := range items {
		it := &items[i]
		it.SourceID = sourceID
		var appID any
		if it.SteamAppID != nil {
			appID = *it.SteamAppID
		}
		res, err := stmt.ExecContext(ctx, it.SourceID, it.RawTitle, it.NormalizedTitle, appID, it.URIsJSON, it.FileSize, it.UploadDate)
		if err != nil {
			return fmt.Errorf("repository: upsert item %q: %w", it.RawTitle, err)
		}
		if it.ID == 0 {
			if id, err := res.LastInsertId(); err == nil {
				it.ID = id
			}
		} else {
			// ON CONFLICT DO UPDATE não gera LastInsertId confiável; resolve pela chave única.
			var id int64
			err := tx.QueryRowContext(ctx,
				"SELECT id FROM source_items WHERE source_id = ? AND raw_title = ?",
				it.SourceID, it.RawTitle).Scan(&id)
			if err != nil {
				return err
			}
			it.ID = id
		}
	}
	return tx.Commit()
}

// SyncItems persiste os itens da fonte e atualiza items_count,
// last_synced_at e last_error da fonte em uma única transação.
func (r *SourcesRepository) SyncItems(ctx context.Context, sourceID string, items []SourceItem, syncedAt string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO source_items(source_id, raw_title, normalized_title, steam_app_id, uris_json, file_size, upload_date)
		VALUES (?, ?, ?, NULL, ?, ?, ?)
		ON CONFLICT(source_id, raw_title) DO UPDATE SET
			normalized_title = excluded.normalized_title,
			uris_json        = excluded.uris_json,
			file_size        = excluded.file_size,
			upload_date      = excluded.upload_date`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for i := range items {
		it := &items[i]
		if _, err := stmt.ExecContext(ctx, sourceID, it.RawTitle, it.NormalizedTitle, it.URIsJSON, it.FileSize, it.UploadDate); err != nil {
			return fmt.Errorf("repository: sync item %q: %w", it.RawTitle, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE sources
		SET items_count = (SELECT COUNT(*) FROM source_items WHERE source_id = ?),
			last_synced_at = ?, last_error = NULL
		WHERE id = ?`, sourceID, syncedAt, sourceID); err != nil {
		return err
	}
	return tx.Commit()
}

// MarkSyncError grava last_error da fonte sem apagar um last_synced_at válido.
func (r *SourcesRepository) MarkSyncError(ctx context.Context, sourceID, errorMessage string) error {
	res, err := r.db.ExecContext(ctx,
		"UPDATE sources SET last_error = ? WHERE id = ?", errorMessage, sourceID)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// SetSourceETag persiste os validadores HTTP da última resposta 200.
func (r *SourcesRepository) SetSourceETag(ctx context.Context, sourceID, etag, lastModified string) error {
	res, err := r.db.ExecContext(ctx,
		"UPDATE sources SET etag = ?, last_modified = ? WHERE id = ?", etag, lastModified, sourceID)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// MarkSourceSynced marca a fonte como sincronizada agora (usado no 304:
// nada foi baixado, mas a fonte foi verificada com sucesso).
func (r *SourcesRepository) MarkSourceSynced(ctx context.Context, sourceID, syncedAt string) error {
	res, err := r.db.ExecContext(ctx,
		"UPDATE sources SET last_synced_at = ?, last_error = NULL WHERE id = ?", syncedAt, sourceID)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// DistinctNormalizedTitlesWithoutAppID lista os títulos normalizados
// distintos ainda não resolvidos no catálogo (para o syncer da Etapa 1).
func (r *SourcesRepository) DistinctNormalizedTitlesWithoutAppID(ctx context.Context) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT normalized_title FROM source_items
		WHERE steam_app_id IS NULL ORDER BY normalized_title`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// AttemptedTitlesSince devolve o conjunto de títulos já tentados (e não
// resolvidos pelo servidor) desde cutoff (ISO 8601 UTC; comparação
// lexicográfica funciona no formato RFC3339).
func (r *SourcesRepository) AttemptedTitlesSince(ctx context.Context, cutoff string) (map[string]bool, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT normalized_title FROM resolve_attempts WHERE attempted_at >= ?", cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out[t] = true
	}
	return out, rows.Err()
}

// MarkResolveAttempted registra (upsert) títulos que o servidor respondeu
// como não-resolvidos, para o cache negativo local do sincronizador.
func (r *SourcesRepository) MarkResolveAttempted(ctx context.Context, titles []string, attemptedAt string) error {
	if len(titles) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO resolve_attempts(normalized_title, attempted_at) VALUES (?, ?)
		ON CONFLICT(normalized_title) DO UPDATE SET attempted_at = excluded.attempted_at`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, t := range titles {
		if _, err := stmt.ExecContext(ctx, t, attemptedAt); err != nil {
			return fmt.Errorf("repository: registrar tentativa de resolução %q: %w", t, err)
		}
	}
	return tx.Commit()
}

// SetAppIDByRawTitle vincula o item de um título bruto específico de uma
// fonte (usado pelo matcher em camadas, que avalia o título bruto).
func (r *SourcesRepository) SetAppIDByRawTitle(ctx context.Context, sourceID, rawTitle string, steamAppID int64) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		"UPDATE source_items SET steam_app_id = ? WHERE source_id = ? AND raw_title = ? AND steam_app_id IS NULL",
		steamAppID, sourceID, rawTitle)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListAllSourceItems devolve todos os itens (para o re-matching completo
// por versão do matcher, que reavalia o título bruto de cada um).
func (r *SourcesRepository) ListAllSourceItems(ctx context.Context) ([]SourceItem, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+itemColumns+" FROM source_items ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SourceItem{}
	for rows.Next() {
		var it SourceItem
		if err := scanItem(&it, rows.Scan); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// RematchUpdate é uma atualização do re-matching em lote.
type RematchUpdate struct {
	ID              int64
	NormalizedTitle string
	// AppID nil preserva o vínculo atual (item já vinculado só tem o
	// normalized_title renovado pela nova versão do sanitizador).
	AppID *int64
}

// ApplyRematch aplica todas as atualizações de normalized_title/app_id
// em uma única transação.
func (r *SourcesRepository) ApplyRematch(ctx context.Context, updates []RematchUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `
		UPDATE source_items
		SET normalized_title = ?, steam_app_id = COALESCE(?, steam_app_id)
		WHERE id = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, u := range updates {
		var appID any
		if u.AppID != nil {
			appID = *u.AppID
		}
		if _, err := stmt.ExecContext(ctx, u.NormalizedTitle, appID, u.ID); err != nil {
			return fmt.Errorf("repository: rematch item %d: %w", u.ID, err)
		}
	}
	return tx.Commit()
}

// SetAppIDByNormalizedTitle vincula todos os itens de um título normalizado.
func (r *SourcesRepository) SetAppIDByNormalizedTitle(ctx context.Context, normalizedTitle string, steamAppID int64) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		"UPDATE source_items SET steam_app_id = ? WHERE normalized_title = ? AND steam_app_id IS NULL",
		steamAppID, normalizedTitle)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SearchUnified busca via FTS5 agrupando repacks por steam_app_id (quando
// resolvido) ou por normalized_title. Jogos só no catalog_cache (sem itens
// locais) entram com RepackCount 0 quando há query.
func (r *SourcesRepository) SearchUnified(ctx context.Context, query string, limit int) ([]CatalogSearchResult, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	// Busca folgada: um grupo pode ter vários repacks do mesmo jogo.
	items, err := r.SearchItems(ctx, query, limit*4)
	if err != nil {
		return nil, err
	}

	groups := []CatalogSearchResult{}
	index := map[string]int{}
	keyOf := func(it SourceItem) string {
		if it.SteamAppID != nil {
			return fmt.Sprintf("app:%d", *it.SteamAppID)
		}
		return "norm:" + it.NormalizedTitle
	}
	for _, it := range items {
		key := keyOf(it)
		pos, ok := index[key]
		if !ok {
			groups = append(groups, CatalogSearchResult{
				SteamAppID:      it.SteamAppID,
				NormalizedTitle: it.NormalizedTitle,
				Title:           it.NormalizedTitle,
				Items:           []SourceItem{},
			})
			pos = len(groups) - 1
			index[key] = pos
		}
		groups[pos].Items = append(groups[pos].Items, it)
		groups[pos].RepackCount++
	}

	return r.enrichWithCatalog(ctx, groups, query, limit)
}

// enrichWithCatalog preenche título/capas a partir do catalog_cache e
// acrescenta jogos só em cache que casam com a query (sem repacks locais).
func (r *SourcesRepository) enrichWithCatalog(ctx context.Context, groups []CatalogSearchResult, query string, limit int) ([]CatalogSearchResult, error) {
	catalog := NewCatalog(r.db)
	seenApp := map[int64]bool{}
	for i := range groups {
		if groups[i].SteamAppID == nil {
			continue
		}
		seenApp[*groups[i].SteamAppID] = true
		g, err := catalog.GetByAppID(ctx, *groups[i].SteamAppID)
		if err == nil {
			groups[i].Title = g.Title
			groups[i].CoverURL = g.CoverURL
			groups[i].BannerURL = g.BannerURL
			groups[i].ReleaseYear = g.ReleaseYear
			var genres []string
			if jsonErr := json.Unmarshal([]byte(g.GenresJSON), &genres); jsonErr == nil {
				groups[i].Genres = genres
			}
		}
	}

	if strings.TrimSpace(query) == "" {
		if len(groups) > limit {
			groups = groups[:limit]
		}
		return groups, nil
	}

	all, err := catalog.List(ctx, 500, 0)
	if err != nil {
		return nil, err
	}
	terms := ftsFields(query)
	for _, g := range all {
		if seenApp[g.SteamAppID] {
			continue
		}
		key := normalizeKey(g.Title)
		if !strings.Contains(" "+key+" ", " "+strings.Join(terms, " ")+" ") && !containsAllTokens(key, terms) {
			continue
		}
		appID := g.SteamAppID
		var genres []string
		_ = json.Unmarshal([]byte(g.GenresJSON), &genres)
		groups = append(groups, CatalogSearchResult{
			SteamAppID:      &appID,
			NormalizedTitle: key,
			Title:           g.Title,
			CoverURL:        g.CoverURL,
			BannerURL:       g.BannerURL,
			Genres:          genres,
			ReleaseYear:     g.ReleaseYear,
			RepackCount:     0,
			Items:           []SourceItem{},
		})
		if len(groups) >= limit {
			break
		}
	}
	if len(groups) > limit {
		groups = groups[:limit]
	}
	return groups, nil
}

func ftsFields(query string) []string {
	return strings.Fields(strings.ToLower(query))
}

func containsAllTokens(haystack string, terms []string) bool {
	set := map[string]bool{}
	for _, f := range strings.Fields(haystack) {
		set[f] = true
	}
	for _, t := range terms {
		if !set[t] {
			return false
		}
	}
	return len(terms) > 0
}

// ItemsByAppID lista as opções de download de um jogo APENAS de fontes
// ATIVAS, ordenadas pela data de upload/lançamento mais recente primeiro (DESC).
func (r *SourcesRepository) ItemsByAppID(ctx context.Context, steamAppID int64) ([]SourceItem, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT si.id, si.source_id, si.raw_title, si.normalized_title, si.steam_app_id, si.uris_json, si.file_size, si.upload_date
		FROM source_items si
		JOIN sources s ON s.id = si.source_id
		WHERE si.steam_app_id = ? AND s.enabled = 1
		ORDER BY si.normalized_title, si.raw_title`, steamAppID)
	if err != nil {
		return nil, err
	}
	items, err := scanItems(rows)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(items, func(i, j int) bool {
		ti, oki := parseItemUploadDate(items[i].UploadDate)
		tj, okj := parseItemUploadDate(items[j].UploadDate)
		if oki != okj {
			return oki
		}
		if oki && !ti.Equal(tj) {
			return ti.After(tj)
		}
		if items[i].NormalizedTitle != items[j].NormalizedTitle {
			return items[i].NormalizedTitle < items[j].NormalizedTitle
		}
		return items[i].RawTitle < items[j].RawTitle
	})
	return items, nil
}

func parseItemUploadDate(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02",
		"02/01/2006",
		"02-01-2006",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// GetGameDetail monta o detalhe completo: metadados do cache (se houver)
// + todas as opções de download locais vinculadas ao steam_app_id.
func (r *SourcesRepository) GetGameDetail(ctx context.Context, steamAppID int64) (*GameDetail, error) {
	options, err := r.ItemsByAppID(ctx, steamAppID)
	if err != nil {
		return nil, err
	}
	detail := &GameDetail{SteamAppID: steamAppID, Options: options}
	if len(options) > 0 {
		detail.NormalizedTitle = options[0].NormalizedTitle
	}
	g, err := NewCatalog(r.db).GetByAppID(ctx, steamAppID)
	if err == nil {
		detail.Catalog = g
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if detail.Catalog == nil && len(options) == 0 {
		return nil, ErrNotFound
	}
	return detail, nil
}

// SetItemAppID vincula (ou desvincula) um item ao steam_app_id resolvido.
func (r *SourcesRepository) SetItemAppID(ctx context.Context, itemID int64, steamAppID *int64) error {
	var v any
	if steamAppID != nil {
		v = *steamAppID
	}
	res, err := r.db.ExecContext(ctx, "UPDATE source_items SET steam_app_id = ? WHERE id = ?", v, itemID)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// ItemsWithoutAppID lista itens ainda não resolvidos no catálogo (para o syncer da Etapa 1).
func (r *SourcesRepository) ItemsWithoutAppID(ctx context.Context, limit int) ([]SourceItem, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+itemColumns+" FROM source_items WHERE steam_app_id IS NULL ORDER BY id LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	return scanItems(rows)
}

// SearchItems busca texto livre na FTS5 (source_items_fts), com termos em
// prefixo unidos por AND. limit <= 0 usa 50; teto de 500.
func (r *SourcesRepository) SearchItems(ctx context.Context, query string, limit int) ([]SourceItem, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	match := ftsMatchExpression(query)
	if match == "" {
		rows, err := r.db.QueryContext(ctx, `
			SELECT si.id, si.source_id, si.raw_title, si.normalized_title, si.steam_app_id, si.uris_json, si.file_size, si.upload_date
			FROM source_items si
			JOIN sources s ON s.id = si.source_id
			WHERE s.enabled = 1
			ORDER BY si.normalized_title LIMIT ?`, limit)
		if err != nil {
			return nil, err
		}
		return scanItems(rows)
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT si.id, si.source_id, si.raw_title, si.normalized_title, si.steam_app_id, si.uris_json, si.file_size, si.upload_date
		FROM source_items_fts f
		JOIN source_items si ON si.id = f.rowid
		JOIN sources s ON s.id = si.source_id
		WHERE f.source_items_fts MATCH ? AND s.enabled = 1
		ORDER BY f.rank
		LIMIT ?`, match, limit)
	if err != nil {
		return nil, err
	}
	return scanItems(rows)
}

// ftsMatchExpression monta uma consulta FTS5 segura: cada termo vira um
// prefixo entre aspas ("termo"*), unidos por AND. Aspas internas são removidas.
func ftsMatchExpression(query string) string {
	fields := strings.Fields(query)
	terms := make([]string, 0, len(fields))
	for _, f := range fields {
		f = strings.ReplaceAll(f, `"`, "")
		if f == "" {
			continue
		}
		terms = append(terms, `"`+f+`"*`)
	}
	return strings.Join(terms, " AND ")
}

func scanItems(rows *sql.Rows) ([]SourceItem, error) {
	defer rows.Close()
	out := []SourceItem{}
	for rows.Next() {
		var it SourceItem
		if err := scanItem(&it, rows.Scan); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}
