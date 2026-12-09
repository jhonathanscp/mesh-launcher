package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// LibraryRepository acessa library_games (jogos instalados nesta máquina).
type LibraryRepository struct{ db *sql.DB }

func NewLibrary(db *sql.DB) *LibraryRepository { return &LibraryRepository{db: db} }

const libraryColumns = `steam_app_id, title, exe_path, launch_args, custom_save_path,
	auto_cloud_save, playtime_minutes, last_played_at, last_synced_sha256, updated_at`

func scanLibrary(g *LibraryGame, scan func(...any) error) error {
	var auto int
	var lastPlayed sql.NullString
	if err := scan(&g.SteamAppID, &g.Title, &g.ExePath, &g.LaunchArgs, &g.CustomSavePath,
		&auto, &g.PlaytimeMinutes, &lastPlayed, &g.LastSyncedSHA256, &g.UpdatedAt); err != nil {
		return err
	}
	g.AutoCloudSave = auto != 0
	if lastPlayed.Valid {
		v := lastPlayed.String
		g.LastPlayedAt = &v
	}
	return nil
}

// Upsert insere ou substitui o vínculo do jogo nesta máquina.
func (r *LibraryRepository) Upsert(ctx context.Context, g *LibraryGame) error {
	if g.UpdatedAt == "" {
		g.UpdatedAt = nowUTC()
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO library_games(steam_app_id, title, exe_path, launch_args, custom_save_path,
			auto_cloud_save, playtime_minutes, last_played_at, last_synced_sha256, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(steam_app_id) DO UPDATE SET
			title = excluded.title, exe_path = excluded.exe_path, launch_args = excluded.launch_args,
			custom_save_path = excluded.custom_save_path, auto_cloud_save = excluded.auto_cloud_save,
			playtime_minutes = excluded.playtime_minutes, last_played_at = excluded.last_played_at,
			last_synced_sha256 = excluded.last_synced_sha256, updated_at = excluded.updated_at`,
		g.SteamAppID, g.Title, g.ExePath, g.LaunchArgs, g.CustomSavePath,
		boolToInt(g.AutoCloudSave), g.PlaytimeMinutes, nullString(g.LastPlayedAt),
		g.LastSyncedSHA256, g.UpdatedAt)
	return err
}

func (r *LibraryRepository) GetByAppID(ctx context.Context, steamAppID int64) (*LibraryGame, error) {
	var g LibraryGame
	err := scanLibrary(&g, r.db.QueryRowContext(ctx,
		"SELECT "+libraryColumns+" FROM library_games WHERE steam_app_id = ?", steamAppID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

func (r *LibraryRepository) List(ctx context.Context) ([]LibraryGame, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+libraryColumns+" FROM library_games ORDER BY title COLLATE NOCASE")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LibraryGame{}
	for rows.Next() {
		var g LibraryGame
		if err := scanLibrary(&g, rows.Scan); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (r *LibraryRepository) Delete(ctx context.Context, steamAppID int64) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM library_games WHERE steam_app_id = ?", steamAppID)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// AddPlaytime soma minutos à sessão e atualiza last_played_at/updated_at
// (usado pelo runner na Etapa 5).
func (r *LibraryRepository) AddPlaytime(ctx context.Context, steamAppID int64, minutes int64, lastPlayedAt time.Time) error {
	if lastPlayedAt.IsZero() {
		lastPlayedAt = time.Now().UTC()
	}
	played := lastPlayedAt.UTC().Format(time.RFC3339)
	res, err := r.db.ExecContext(ctx, `
		UPDATE library_games
		SET playtime_minutes = playtime_minutes + ?, last_played_at = ?, updated_at = ?
		WHERE steam_app_id = ?`, minutes, played, nowUTC(), steamAppID)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// SetSyncedSHA256 registra o hash do último Cloud Save sincronizado.
func (r *LibraryRepository) SetSyncedSHA256(ctx context.Context, steamAppID int64, sha256Hex string) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE library_games SET last_synced_sha256 = ?, updated_at = ? WHERE steam_app_id = ?`,
		sha256Hex, nowUTC(), steamAppID)
	if err != nil {
		return err
	}
	return requireAffected(res)
}
