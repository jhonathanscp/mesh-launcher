package repository

import (
	"context"
	"database/sql"
	"errors"
)

// DownloadsRepository acessa a fila persistente de downloads (Etapa 2).
type DownloadsRepository struct{ db *sql.DB }

func NewDownloads(db *sql.DB) *DownloadsRepository { return &DownloadsRepository{db: db} }

const downloadColumns = `infohash, steam_app_id, title, magnet_uri, save_dir, status,
	total_bytes, downloaded_bytes, error_message, pause_reason, protocol, resolved_url, filename, created_at, updated_at`

func scanDownload(d *Download, scan func(...any) error) error {
	var appID sql.NullInt64
	if err := scan(&d.Infohash, &appID, &d.Title, &d.MagnetURI, &d.SaveDir, &d.Status,
		&d.TotalBytes, &d.DownloadedBytes, &d.ErrorMessage, &d.PauseReason, &d.Protocol, &d.ResolvedURL, &d.Filename, &d.CreatedAt, &d.UpdatedAt); err != nil {
		return err
	}
	if d.Protocol == "" {
		d.Protocol = ProtocolTorrent
	}
	if appID.Valid {
		v := appID.Int64
		d.SteamAppID = &v
	}
	return nil
}

// Create insere um download; falha se o infohash já existir.
func (r *DownloadsRepository) Create(ctx context.Context, d *Download) error {
	if d.CreatedAt == "" {
		d.CreatedAt = nowUTC()
	}
	d.UpdatedAt = d.CreatedAt
	if d.Status == "" {
		d.Status = StatusQueued
	}
	if d.Protocol == "" {
		d.Protocol = ProtocolTorrent
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO downloads(infohash, steam_app_id, title, magnet_uri, save_dir, status,
			total_bytes, downloaded_bytes, error_message, pause_reason, protocol, resolved_url, filename, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.Infohash, nullInt64(d.SteamAppID), d.Title, d.MagnetURI, d.SaveDir, d.Status,
		d.TotalBytes, d.DownloadedBytes, d.ErrorMessage, d.PauseReason, d.Protocol, d.ResolvedURL, d.Filename, d.CreatedAt, d.UpdatedAt)
	return err
}

func (r *DownloadsRepository) GetByInfohash(ctx context.Context, infohash string) (*Download, error) {
	var d Download
	err := scanDownload(&d, r.db.QueryRowContext(ctx,
		"SELECT "+downloadColumns+" FROM downloads WHERE infohash = ?", infohash).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// List retorna os downloads mais recentes primeiro.
func (r *DownloadsRepository) List(ctx context.Context) ([]Download, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+downloadColumns+" FROM downloads ORDER BY created_at DESC, infohash")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Download{}
	for rows.Next() {
		var d Download
		if err := scanDownload(&d, rows.Scan); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ListByStatus retorna downloads em um status específico (ex.: restaurar ativos no boot).
func (r *DownloadsRepository) ListByStatus(ctx context.Context, status string) ([]Download, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+downloadColumns+" FROM downloads WHERE status = ? ORDER BY created_at", status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Download{}
	for rows.Next() {
		var d Download
		if err := scanDownload(&d, rows.Scan); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// UpdateStatus altera status e mensagem de erro, limpando pause_reason se saiu de paused.
func (r *DownloadsRepository) UpdateStatus(ctx context.Context, infohash, status, errorMessage string) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE downloads
		SET status = ?, error_message = ?,
			pause_reason = CASE WHEN ? = 'paused' THEN pause_reason ELSE '' END,
			updated_at = ?
		WHERE infohash = ?`,
		status, errorMessage, status, nowUTC(), infohash)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// UpdatePauseState altera status, motivo de pausa ("user" | "game" | "") e erro.
func (r *DownloadsRepository) UpdatePauseState(ctx context.Context, infohash, status, pauseReason, errorMessage string) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE downloads SET status = ?, pause_reason = ?, error_message = ?, updated_at = ? WHERE infohash = ?`,
		status, pauseReason, errorMessage, nowUTC(), infohash)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// ListAutoPaused retorna downloads pausados automaticamente ao iniciar jogo.
func (r *DownloadsRepository) ListAutoPaused(ctx context.Context) ([]Download, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+downloadColumns+" FROM downloads WHERE status = ? AND pause_reason = ? ORDER BY created_at",
		StatusPaused, PauseReasonGame)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Download{}
	for rows.Next() {
		var d Download
		if err := scanDownload(&d, rows.Scan); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// UpdateProgress grava o progresso em bytes (downloaded/total).
func (r *DownloadsRepository) UpdateProgress(ctx context.Context, infohash string, downloadedBytes, totalBytes int64) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE downloads SET downloaded_bytes = ?, total_bytes = ?, updated_at = ? WHERE infohash = ?`,
		downloadedBytes, totalBytes, nowUTC(), infohash)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// UpdateDownloadState grava status, progresso e metadados de um download
// HTTP (resolved_url/filename) em uma única atualização. Usado pelo
// HTTPProvider a cada emissão de telemetria e nas transições de estado.
func (r *DownloadsRepository) UpdateDownloadState(ctx context.Context, infohash, status string, downloadedBytes, totalBytes int64, errorMessage, resolvedURL, filename string) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE downloads
		SET status = ?, downloaded_bytes = ?, total_bytes = ?, error_message = ?,
			pause_reason = CASE WHEN ? = 'paused' THEN pause_reason ELSE '' END,
			resolved_url = ?, filename = ?, updated_at = ?
		WHERE infohash = ?`,
		status, downloadedBytes, totalBytes, errorMessage, status, resolvedURL, filename, nowUTC(), infohash)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

func (r *DownloadsRepository) Delete(ctx context.Context, infohash string) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM downloads WHERE infohash = ?", infohash)
	if err != nil {
		return err
	}
	return requireAffected(res)
}
