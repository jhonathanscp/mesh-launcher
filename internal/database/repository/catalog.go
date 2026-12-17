package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"unicode"
)

// CatalogRepository acessa catalog_cache (metadados do mesh-server).
type CatalogRepository struct{ db *sql.DB }

func NewCatalog(db *sql.DB) *CatalogRepository { return &CatalogRepository{db: db} }

const catalogColumns = `steam_app_id, title, slug, cover_url, banner_url, screenshots_json,
	description, developer, release_year, genres_json, save_paths_win_json, save_paths_linux_json,
	normalized_name, header_url, popularity_score, trending_rank, trailer_url, trailer_thumb_url, updated_at`

func scanCatalog(g *CatalogGame, scan func(...any) error) error {
	var year sql.NullInt64
	if err := scan(&g.SteamAppID, &g.Title, &g.Slug, &g.CoverURL, &g.BannerURL, &g.ScreenshotsJSON,
		&g.Description, &g.Developer, &year, &g.GenresJSON, &g.SavePathsWinJSON, &g.SavePathsLinuxJSON,
		&g.NormalizedName, &g.HeaderURL, &g.PopularityScore, &g.TrendingRank, &g.TrailerURL, &g.TrailerThumbURL, &g.UpdatedAt); err != nil {
		return err
	}
	if year.Valid {
		v := year.Int64
		g.ReleaseYear = &v
	}
	return nil
}

func nullInt64(p *int64) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *p, Valid: true}
}

// Upsert insere ou substitui o jogo inteiro (resolução em lote da Etapa 1).
func (r *CatalogRepository) Upsert(ctx context.Context, g *CatalogGame) error {
	if g.UpdatedAt == "" {
		g.UpdatedAt = nowUTC()
	}
	if g.ScreenshotsJSON == "" {
		g.ScreenshotsJSON = "[]"
	}
	if g.GenresJSON == "" {
		g.GenresJSON = "[]"
	}
	if g.SavePathsWinJSON == "" {
		g.SavePathsWinJSON = "[]"
	}
	if g.SavePathsLinuxJSON == "" {
		g.SavePathsLinuxJSON = "[]"
	}
	_, err := r.db.ExecContext(ctx, catalogUpsertQuery,
		g.SteamAppID, g.Title, g.Slug, g.CoverURL, g.BannerURL, g.ScreenshotsJSON,
		g.Description, g.Developer, nullInt64(g.ReleaseYear), g.GenresJSON,
		g.SavePathsWinJSON, g.SavePathsLinuxJSON, g.NormalizedName, g.HeaderURL,
		g.PopularityScore, g.TrendingRank, g.TrailerURL, g.TrailerThumbURL, g.UpdatedAt)
	if err != nil {
		return fmt.Errorf("repository: upsert catalog %d: %w", g.SteamAppID, err)
	}
	return nil
}

// catalogUpsertQuery grava a linha inteira, mas PRESERVA descrição e
// screenshots locais quando os valores novos vêm vazios (sync incremental
// do catálogo não os carrega; eles só chegam via detalhe sob demanda).
const catalogUpsertQuery = `
		INSERT INTO catalog_cache(steam_app_id, title, slug, cover_url, banner_url, screenshots_json,
			description, developer, release_year, genres_json, save_paths_win_json, save_paths_linux_json,
			normalized_name, header_url, popularity_score, trending_rank, trailer_url, trailer_thumb_url, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(steam_app_id) DO UPDATE SET
			title = excluded.title, slug = excluded.slug, cover_url = excluded.cover_url,
			banner_url = excluded.banner_url,
			screenshots_json = CASE WHEN excluded.screenshots_json <> '[]' THEN excluded.screenshots_json ELSE catalog_cache.screenshots_json END,
			description = CASE WHEN excluded.description <> '' THEN excluded.description ELSE catalog_cache.description END,
			developer = CASE WHEN excluded.developer <> '' THEN excluded.developer ELSE catalog_cache.developer END,
			release_year = excluded.release_year, genres_json = excluded.genres_json,
			save_paths_win_json = excluded.save_paths_win_json,
			save_paths_linux_json = excluded.save_paths_linux_json,
			normalized_name = excluded.normalized_name, header_url = excluded.header_url,
			popularity_score = excluded.popularity_score, trending_rank = excluded.trending_rank,
			trailer_url = CASE WHEN excluded.trailer_url <> '' THEN excluded.trailer_url ELSE catalog_cache.trailer_url END,
			trailer_thumb_url = CASE WHEN excluded.trailer_thumb_url <> '' THEN excluded.trailer_thumb_url ELSE catalog_cache.trailer_thumb_url END,
			updated_at = excluded.updated_at`

func catalogArgs(g *CatalogGame) []any {
	if g.UpdatedAt == "" {
		g.UpdatedAt = nowUTC()
	}
	if g.ScreenshotsJSON == "" {
		g.ScreenshotsJSON = "[]"
	}
	if g.GenresJSON == "" {
		g.GenresJSON = "[]"
	}
	if g.SavePathsWinJSON == "" {
		g.SavePathsWinJSON = "[]"
	}
	if g.SavePathsLinuxJSON == "" {
		g.SavePathsLinuxJSON = "[]"
	}
	return []any{g.SteamAppID, g.Title, g.Slug, g.CoverURL, g.BannerURL, g.ScreenshotsJSON,
		g.Description, g.Developer, nullInt64(g.ReleaseYear), g.GenresJSON,
		g.SavePathsWinJSON, g.SavePathsLinuxJSON, g.NormalizedName, g.HeaderURL,
		g.PopularityScore, g.TrendingRank, g.TrailerURL, g.TrailerThumbURL, g.UpdatedAt}
}

// UpsertBatch grava vários jogos em uma única transação (resolução em lote).
func (r *CatalogRepository) UpsertBatch(ctx context.Context, games []CatalogGame) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i := range games {
		if _, err := tx.ExecContext(ctx, catalogUpsertQuery, catalogArgs(&games[i])...); err != nil {
			return fmt.Errorf("repository: upsert catalog em lote %d: %w", games[i].SteamAppID, err)
		}
	}
	return tx.Commit()
}

// GetByNormalizedTitle procura no cache um jogo cujo título/slug corresponda
// ao título já normalizado pelo sanitizador (cache hit local do syncer).
func (r *CatalogRepository) GetByNormalizedTitle(ctx context.Context, normalizedTitle string) (*CatalogGame, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT steam_app_id, title, slug FROM catalog_cache")
	if err != nil {
		return nil, err
	}
	type row struct {
		appID       int64
		title, slug string
	}
	var found *row
	for rows.Next() {
		var r0 row
		if err := rows.Scan(&r0.appID, &r0.title, &r0.slug); err != nil {
			rows.Close()
			return nil, err
		}
		if normalizeKey(r0.title) == normalizedTitle ||
			strings.ReplaceAll(r0.slug, "-", " ") == normalizedTitle {
			cp := r0
			found = &cp
			break
		}
	}
	rowsErr := rows.Err()
	// Fecha ANTES da próxima query: o pool tem 1 conexão (sqlite local).
	if err := rows.Close(); err != nil && rowsErr == nil {
		rowsErr = err
	}
	if rowsErr != nil {
		return nil, rowsErr
	}
	if found == nil {
		return nil, ErrNotFound
	}
	return r.GetByAppID(ctx, found.appID)
}

// NormalizedTitleIndex constrói, em uma única varredura, o mapa de títulos
// normalizados (e slugs com espaços) → steam_app_id do cache local. O
// sincronizador o usa para resolver pendentes em O(1) por título, em vez de
// varrer a tabela inteira para cada título pendente (O(pendentes × cache)).
func (r *CatalogRepository) NormalizedTitleIndex(ctx context.Context) (map[string]int64, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT steam_app_id, title, slug, normalized_name FROM catalog_cache")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var appID int64
		var title, slug, normalizedName string
		if err := rows.Scan(&appID, &title, &slug, &normalizedName); err != nil {
			return nil, err
		}
		if normalizedName != "" {
			if _, exists := out[normalizedName]; !exists {
				out[normalizedName] = appID
			}
		}
		if key := normalizeKey(title); key != "" {
			if _, exists := out[key]; !exists {
				out[key] = appID
			}
		}
		if key := strings.ReplaceAll(slug, "-", " "); key != "" {
			if _, exists := out[key]; !exists {
				out[key] = appID
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// normalizeKey aplica a mesma redução usada na comparação de títulos:
// minúsculas, pontuação vira espaço, espaços colapsados.
func normalizeKey(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func (r *CatalogRepository) GetByAppID(ctx context.Context, steamAppID int64) (*CatalogGame, error) {
	var g CatalogGame
	err := scanCatalog(&g, r.db.QueryRowContext(ctx,
		"SELECT "+catalogColumns+" FROM catalog_cache WHERE steam_app_id = ?", steamAppID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

// List retorna o cache paginado, ordenado por título.
func (r *CatalogRepository) List(ctx context.Context, limit, offset int) ([]CatalogGame, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+catalogColumns+" FROM catalog_cache ORDER BY title COLLATE NOCASE LIMIT ? OFFSET ?", limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CatalogGame{}
	for rows.Next() {
		var g CatalogGame
		if err := scanCatalog(&g, rows.Scan); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (r *CatalogRepository) Delete(ctx context.Context, steamAppID int64) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM catalog_cache WHERE steam_app_id = ?", steamAppID)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// GetCatalogMeta lê um valor da tabela catalog_meta (watermarks do sync).
func (r *CatalogRepository) GetCatalogMeta(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := r.db.QueryRowContext(ctx, "SELECT value FROM catalog_meta WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

// SetCatalogMeta grava (upsert) um valor em catalog_meta.
func (r *CatalogRepository) SetCatalogMeta(ctx context.Context, key, value string) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO catalog_meta(key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// ListCatalogTitleRows devolve as linhas mínimas do catálogo para o
// matching local em memória do sincronizador de fontes.
func (r *CatalogRepository) ListCatalogTitleRows(ctx context.Context) ([]CatalogTitleRow, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT steam_app_id, title, slug, normalized_name, popularity_score FROM catalog_cache ORDER BY steam_app_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CatalogTitleRow{}
	for rows.Next() {
		var row CatalogTitleRow
		if err := rows.Scan(&row.SteamAppID, &row.Title, &row.Slug, &row.NormalizedName, &row.PopularityScore); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// UpdateCatalogDetails salva descrição, screenshots e trailer carregados
// sob demanda (GET /catalog/{appId}) no cache local.
func (r *CatalogRepository) UpdateCatalogDetails(ctx context.Context, steamAppID int64, description, screenshotsJSON, trailerURL, trailerThumbURL string) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE catalog_cache
		SET description = ?,
			screenshots_json = ?,
			trailer_url = CASE WHEN ? <> '' THEN ? ELSE trailer_url END,
			trailer_thumb_url = CASE WHEN ? <> '' THEN ? ELSE trailer_thumb_url END
		WHERE steam_app_id = ?`,
		description, screenshotsJSON, trailerURL, trailerURL, trailerThumbURL, trailerThumbURL, steamAppID)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// exploreOrderBy devolve a cláusula ORDER BY (estática) do sort selecionado;
// padrão (vazio ou "trending") ordena pelos destaques semanais com fallback
// natural para popularidade; valores desconhecidos caem para "popular".
func exploreOrderBy(sortBy string) string {
	switch sortBy {
	case "trending", "":
		return "CASE WHEN g.trending_rank > 0 THEN 0 ELSE 1 END ASC, g.trending_rank ASC, " +
			"g.popularity_score DESC, active_sources_count DESC, " +
			"CASE WHEN g.cover_url <> '' THEN 1 ELSE 0 END DESC, g.title COLLATE NOCASE ASC"
	case "sources":
		return "active_sources_count DESC, g.popularity_score DESC, g.title COLLATE NOCASE ASC"
	case "recent":
		return "g.release_year DESC, g.popularity_score DESC, g.title COLLATE NOCASE ASC"
	case "alpha":
		return "g.title COLLATE NOCASE ASC"
	default: // "popular"
		return "g.popularity_score DESC, active_sources_count DESC, " +
			"CASE WHEN g.cover_url <> '' THEN 1 ELSE 0 END DESC, g.title COLLATE NOCASE ASC"
	}
}

// ListActiveSourcesForExplore lista as fontes ATIVAS com a contagem de jogos
// distintos do catálogo já vinculados a elas (dropdown de Fonte do Explorar).
func (r *CatalogRepository) ListActiveSourcesForExplore(ctx context.Context) ([]ExploreSourceOption, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT s.id, s.name, COUNT(DISTINCT si.steam_app_id)
		FROM sources s
		LEFT JOIN source_items si ON si.source_id = s.id AND si.steam_app_id IS NOT NULL
		WHERE s.enabled = 1
		GROUP BY s.id, s.name
		ORDER BY s.name COLLATE NOCASE ASC`)
	if err != nil {
		return nil, fmt.Errorf("repository: listar fontes do explorar: %w", err)
	}
	defer rows.Close()
	out := []ExploreSourceOption{}
	for rows.Next() {
		var opt ExploreSourceOption
		if err := rows.Scan(&opt.ID, &opt.Name, &opt.GameCount); err != nil {
			return nil, err
		}
		opt.Slug = exploreSourceSlug(opt.Name)
		out = append(out, opt)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func exploreSourceSlug(name string) string {
	var b strings.Builder
	lastDash := true // evita hífen inicial/duplicado
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash {
				b.WriteRune('-')
				lastDash = true
			}
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

// ListExplore consulta o Explorar unificado: 100% catalog_cache, ordenado
// por popularidade, com busca FTS5, filtro de gênero, filtro "somente com
// fontes ativas" e contagem de fontes ATIVAS por jogo.
func (r *CatalogRepository) ListExplore(ctx context.Context, q ExploreQuery) (ExplorePage, error) {
	if q.Limit <= 0 {
		q.Limit = 24
	}
	if q.Limit > 100 {
		q.Limit = 100
	}
	if q.Offset < 0 {
		q.Offset = 0
	}

	where := []string{"1 = 1"}
	args := []any{}
	joinFTS := ""
	if strings.TrimSpace(q.Query) != "" {
		match := ftsMatchExpression(q.Query)
		if match == "" {
			where = append(where, "1 = 0")
		} else {
			joinFTS = "JOIN catalog_cache_fts f ON f.rowid = g.steam_app_id"
			where = append(where, "f.catalog_cache_fts MATCH ?")
			args = append(args, match)
		}
	}
	if strings.TrimSpace(q.Genre) != "" {
		where = append(where, "g.genres_json LIKE ?")
		args = append(args, `%"`+strings.ReplaceAll(q.Genre, `"`, "")+`"%`)
	}
	if q.OnlyWithSources {
		where = append(where, `EXISTS (
			SELECT 1 FROM source_items si
			JOIN sources s ON s.id = si.source_id
			WHERE si.steam_app_id = g.steam_app_id AND s.enabled = 1)`)
	}
	// Fonte + protocolo combinados exigem o MESMO item (daquela fonte, com
	// URI daquele protocolo); sozinhos, cada um tem seu próprio EXISTS.
	protocolLike := ""
	switch q.Protocol {
	case "torrent":
		protocolLike = "si.uris_json LIKE ?"
	case "http":
		protocolLike = "(si.uris_json LIKE ? OR si.uris_json LIKE ?)"
	}
	if q.SourceID != "" && protocolLike != "" {
		where = append(where, `EXISTS (
			SELECT 1 FROM source_items si
			JOIN sources s ON s.id = si.source_id
			WHERE si.steam_app_id = g.steam_app_id AND s.enabled = 1 AND si.source_id = ?
			AND `+protocolLike+`)`)
		args = append(args, q.SourceID)
		if q.Protocol == "http" {
			args = append(args, "%https://%", "%http://%")
		} else {
			args = append(args, "%magnet:%")
		}
	} else {
		if q.SourceID != "" {
			where = append(where, `EXISTS (
				SELECT 1 FROM source_items si
				JOIN sources s ON s.id = si.source_id
				WHERE si.steam_app_id = g.steam_app_id AND s.enabled = 1 AND si.source_id = ?)`)
			args = append(args, q.SourceID)
		}
		if protocolLike != "" {
			where = append(where, `EXISTS (
				SELECT 1 FROM source_items si
				JOIN sources s ON s.id = si.source_id
				WHERE si.steam_app_id = g.steam_app_id AND s.enabled = 1
				AND `+protocolLike+`)`)
			if q.Protocol == "http" {
				args = append(args, "%https://%", "%http://%")
			} else {
				args = append(args, "%magnet:%")
			}
		}
	}
	if q.YearFrom > 0 {
		where = append(where, "g.release_year >= ?")
		args = append(args, q.YearFrom)
	}
	if q.YearTo > 0 {
		where = append(where, "g.release_year <= ?")
		args = append(args, q.YearTo)
	}
	if q.OnlyCloudSave {
		col := "save_paths_linux_json"
		if runtime.GOOS == "windows" {
			col = "save_paths_win_json"
		}
		where = append(where, "g."+col+" <> '' AND g."+col+" <> '[]'")
	}
	whereSQL := strings.Join(where, " AND ")

	var total int
	countSQL := "SELECT COUNT(*) FROM catalog_cache g " + joinFTS + " WHERE " + whereSQL
	if err := r.db.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return ExplorePage{}, fmt.Errorf("repository: contar explorar: %w", err)
	}

	// Ordenação por sort_by (cláusulas estáticas, sem interpolação de input):
	// - "popular" (padrão): popularidade, fontes ativas, capa válida, nome;
	// - demais valores têm sua própria ordem (ver exploreOrderBy);
	// - com busca textual E sort padrão: faixa exato (normalized_name = termo)
	//   > faixa prefixo (normalized_name LIKE termo%) > frase/FTS; dentro de
	//   cada faixa, popularidade DESC, fontes ativas DESC, BM25 ASC, nome ASC.
	orderSQL := "ORDER BY " + exploreOrderBy(q.SortBy)
	var orderArgs []any
	if strings.TrimSpace(q.Query) != "" && joinFTS != "" && (q.SortBy == "" || q.SortBy == "popular" || q.SortBy == "trending") {
		norm := normalizeKey(q.Query)
		orderSQL = `ORDER BY
			CASE WHEN g.normalized_name = ? THEN 0
			     WHEN g.normalized_name LIKE ? THEN 1
			     ELSE 2 END,
			g.popularity_score DESC, active_sources_count DESC,
			bm25(catalog_cache_fts) ASC, g.title COLLATE NOCASE ASC`
		orderArgs = []any{norm, norm + "%"}
	}

	listSQL := `
		SELECT g.steam_app_id, g.title, g.normalized_name, g.cover_url, g.header_url, g.banner_url,
			g.genres_json, g.popularity_score, g.trending_rank, g.release_year, g.save_paths_win_json, g.save_paths_linux_json, g.updated_at,
			(SELECT COUNT(DISTINCT si.source_id) FROM source_items si JOIN sources s ON s.id = si.source_id
				WHERE si.steam_app_id = g.steam_app_id AND s.enabled = 1) AS active_sources_count,
			(SELECT COUNT(*) FROM source_items si JOIN sources s ON s.id = si.source_id
				WHERE si.steam_app_id = g.steam_app_id AND s.enabled = 1) AS active_options_count
		FROM catalog_cache g ` + joinFTS + ` WHERE ` + whereSQL + ` ` + orderSQL + `
		LIMIT ? OFFSET ?`
	listArgs := append(append([]any{}, args...), orderArgs...)
	listArgs = append(listArgs, q.Limit, q.Offset)
	rows, err := r.db.QueryContext(ctx, listSQL, listArgs...)
	if err != nil {
		return ExplorePage{}, fmt.Errorf("repository: listar explorar: %w", err)
	}
	defer rows.Close()

	items := []ExploreGame{}
	for rows.Next() {
		var g ExploreGame
		var year sql.NullInt64
		var genresJSON, winJSON, linuxJSON string
		if err := rows.Scan(&g.SteamAppID, &g.Name, &g.NormalizedName, &g.CoverURL, &g.HeaderURL, &g.BannerURL,
			&genresJSON, &g.PopularityScore, &g.TrendingRank, &year, &winJSON, &linuxJSON, &g.UpdatedAt,
			&g.ActiveSources, &g.ActiveOptions); err != nil {
			return ExplorePage{}, err
		}
		if year.Valid {
			v := year.Int64
			g.ReleaseYear = &v
		}
		g.Genres = decodeStringArray(genresJSON)
		g.SavePathsWin = decodeStringArray(winJSON)
		g.SavePathsLinux = decodeStringArray(linuxJSON)
		items = append(items, g)
	}
	if err := rows.Err(); err != nil {
		return ExplorePage{}, err
	}
	return ExplorePage{Items: items, Total: total, Limit: q.Limit, Offset: q.Offset}, nil
}

func decodeStringArray(jsonText string) []string {
	var out []string
	if err := json.Unmarshal([]byte(jsonText), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

// SimilarGames calcula recomendações locais em catalog_cache por gêneros,
// desenvolvedor, disponibilidade em fontes ativas e ano próximo (sem rede).
func (r *CatalogRepository) SimilarGames(ctx context.Context, appID int64, limit int) ([]ExploreGame, error) {
	if appID == 0 {
		return []ExploreGame{}, nil
	}
	if limit <= 0 {
		limit = 6
	}
	if limit > 12 {
		limit = 12
	}

	target, err := r.GetByAppID(ctx, appID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return []ExploreGame{}, nil
		}
		return nil, fmt.Errorf("repository: jogo base similares %d: %w", appID, err)
	}

	targetGenres := map[string]bool{}
	for _, g := range decodeStringArray(target.GenresJSON) {
		if norm := strings.ToLower(strings.TrimSpace(g)); norm != "" {
			targetGenres[norm] = true
		}
	}
	targetDev := strings.ToLower(strings.TrimSpace(target.Developer))

	// Contagem de fontes/opções ativas em uma query agregada única.
	type srcStats struct {
		sources int
		options int
	}
	statsByApp := map[int64]srcStats{}
	statRows, err := r.db.QueryContext(ctx, `
		SELECT si.steam_app_id, COUNT(DISTINCT si.source_id), COUNT(*)
		FROM source_items si
		JOIN sources s ON s.id = si.source_id
		WHERE si.steam_app_id IS NOT NULL AND s.enabled = 1
		GROUP BY si.steam_app_id`)
	if err != nil {
		return nil, fmt.Errorf("repository: fontes para similares: %w", err)
	}
	for statRows.Next() {
		var id int64
		var st srcStats
		if err := statRows.Scan(&id, &st.sources, &st.options); err != nil {
			statRows.Close()
			return nil, err
		}
		statsByApp[id] = st
	}
	if err := statRows.Err(); err != nil {
		statRows.Close()
		return nil, err
	}
	statRows.Close()

	rows, err := r.db.QueryContext(ctx, `
		SELECT steam_app_id, title, normalized_name, cover_url, header_url, banner_url,
			genres_json, popularity_score, trending_rank, release_year, developer, updated_at
		FROM catalog_cache
		WHERE steam_app_id <> ?`, appID)
	if err != nil {
		return nil, fmt.Errorf("repository: listar candidatos similares: %w", err)
	}
	defer rows.Close()

	type scoredCandidate struct {
		game  ExploreGame
		score int
	}
	candidates := []scoredCandidate{}
	hasAffinityBasis := len(targetGenres) > 0 || targetDev != ""

	for rows.Next() {
		var g ExploreGame
		var year sql.NullInt64
		var genresJSON, dev string
		if err := rows.Scan(&g.SteamAppID, &g.Name, &g.NormalizedName, &g.CoverURL, &g.HeaderURL, &g.BannerURL,
			&genresJSON, &g.PopularityScore, &g.TrendingRank, &year, &dev, &g.UpdatedAt); err != nil {
			return nil, err
		}
		if year.Valid {
			v := year.Int64
			g.ReleaseYear = &v
		}
		g.Genres = decodeStringArray(genresJSON)
		g.SavePathsWin = []string{}
		g.SavePathsLinux = []string{}
		if st, ok := statsByApp[g.SteamAppID]; ok {
			g.ActiveSources = st.sources
			g.ActiveOptions = st.options
		}

		affinity := 0
		for _, genre := range g.Genres {
			if targetGenres[strings.ToLower(strings.TrimSpace(genre))] {
				affinity += 3
			}
		}
		if targetDev != "" && strings.ToLower(strings.TrimSpace(dev)) == targetDev {
			affinity += 4
		}
		if hasAffinityBasis && affinity == 0 {
			continue
		}

		totalScore := affinity
		if g.ActiveSources > 0 {
			totalScore += 2
		}
		if target.ReleaseYear != nil && g.ReleaseYear != nil {
			diff := *target.ReleaseYear - *g.ReleaseYear
			if diff >= -4 && diff <= 4 {
				totalScore += 1
			}
		}
		candidates = append(candidates, scoredCandidate{game: g, score: totalScore})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		if candidates[i].game.PopularityScore != candidates[j].game.PopularityScore {
			return candidates[i].game.PopularityScore > candidates[j].game.PopularityScore
		}
		return strings.ToLower(candidates[i].game.Name) < strings.ToLower(candidates[j].game.Name)
	})

	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	out := make([]ExploreGame, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, c.game)
	}
	return out, nil
}
