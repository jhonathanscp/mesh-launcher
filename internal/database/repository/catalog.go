package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// CatalogRepository acessa catalog_cache (metadados do mesh-server).
type CatalogRepository struct{ db *sql.DB }

func NewCatalog(db *sql.DB) *CatalogRepository { return &CatalogRepository{db: db} }

const catalogColumns = `steam_app_id, title, slug, cover_url, banner_url, screenshots_json,
	description, developer, release_year, genres_json, save_paths_win_json, save_paths_linux_json, updated_at`

func scanCatalog(g *CatalogGame, scan func(...any) error) error {
	var year sql.NullInt64
	if err := scan(&g.SteamAppID, &g.Title, &g.Slug, &g.CoverURL, &g.BannerURL, &g.ScreenshotsJSON,
		&g.Description, &g.Developer, &year, &g.GenresJSON, &g.SavePathsWinJSON, &g.SavePathsLinuxJSON, &g.UpdatedAt); err != nil {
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
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO catalog_cache(steam_app_id, title, slug, cover_url, banner_url, screenshots_json,
			description, developer, release_year, genres_json, save_paths_win_json, save_paths_linux_json, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(steam_app_id) DO UPDATE SET
			title = excluded.title, slug = excluded.slug, cover_url = excluded.cover_url,
			banner_url = excluded.banner_url, screenshots_json = excluded.screenshots_json,
			description = excluded.description, developer = excluded.developer,
			release_year = excluded.release_year, genres_json = excluded.genres_json,
			save_paths_win_json = excluded.save_paths_win_json,
			save_paths_linux_json = excluded.save_paths_linux_json, updated_at = excluded.updated_at`,
		g.SteamAppID, g.Title, g.Slug, g.CoverURL, g.BannerURL, g.ScreenshotsJSON,
		g.Description, g.Developer, nullInt64(g.ReleaseYear), g.GenresJSON,
		g.SavePathsWinJSON, g.SavePathsLinuxJSON, g.UpdatedAt)
	if err != nil {
		return fmt.Errorf("repository: upsert catalog %d: %w", g.SteamAppID, err)
	}
	return nil
}

const catalogUpsertQuery = `
		INSERT INTO catalog_cache(steam_app_id, title, slug, cover_url, banner_url, screenshots_json,
			description, developer, release_year, genres_json, save_paths_win_json, save_paths_linux_json, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(steam_app_id) DO UPDATE SET
			title = excluded.title, slug = excluded.slug, cover_url = excluded.cover_url,
			banner_url = excluded.banner_url, screenshots_json = excluded.screenshots_json,
			description = excluded.description, developer = excluded.developer,
			release_year = excluded.release_year, genres_json = excluded.genres_json,
			save_paths_win_json = excluded.save_paths_win_json,
			save_paths_linux_json = excluded.save_paths_linux_json, updated_at = excluded.updated_at`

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
		g.SavePathsWinJSON, g.SavePathsLinuxJSON, g.UpdatedAt}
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
	rows, err := r.db.QueryContext(ctx, "SELECT steam_app_id, title, slug FROM catalog_cache")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var appID int64
		var title, slug string
		if err := rows.Scan(&appID, &title, &slug); err != nil {
			return nil, err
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
