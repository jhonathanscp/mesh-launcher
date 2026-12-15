package savesync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
	"github.com/jhonathanscp/mesh-launcher/internal/serverclient"
)

// EventSynced é emitido após backup/restauração de Cloud Save concluídos.
const EventSynced = "saves:synced"

// EventEmitter é injetado por app.go; internal/ nunca importa o runtime
// do Wails diretamente.
type EventEmitter interface {
	Emit(eventName string, data ...any)
}

// CloudClient é a fatia autenticada do serverclient usada pelo syncer.
type CloudClient interface {
	GetGameSnapshots(ctx context.Context, appID int64) (*serverclient.GameSnapshotsResponse, error)
	UploadSaveZip(ctx context.Context, appID int64, zipPath, note string) (*serverclient.UploadSaveResponse, error)
	DownloadSnapshotZip(ctx context.Context, appID int64, snapshotID, destPath string) error
	// UpsertLibraryGame garante o vínculo do jogo na biblioteca do
	// servidor antes do primeiro upload (PUT /api/v1/library/{appId}).
	UpsertLibraryGame(ctx context.Context, appID int64, playtimeMinutes int64, lastPlayedAt time.Time) (*serverclient.UpsertLibraryGameResponse, error)
}

// SyncEvent é o payload de EventSynced.
type SyncEvent struct {
	AppID      int64  `json:"app_id"`
	SHA256     string `json:"sha256,omitempty"`
	SnapshotID string `json:"snapshot_id,omitempty"`
	Action     string `json:"action"` // uploaded | auto | restored | unchanged
	Message    string `json:"message,omitempty"`
}

// ConflictCheck é o resultado da verificação pré-jogo (modal na UI).
type ConflictCheck struct {
	HasConflict      bool   `json:"has_conflict"`
	Reason           string `json:"reason,omitempty"`
	CloudSHA256      string `json:"cloud_sha256,omitempty"`
	LocalSHA256      string `json:"local_sha256,omitempty"`
	LastSyncedSHA256 string `json:"last_synced_sha256,omitempty"`
	LatestSnapshotID string `json:"latest_snapshot_id,omitempty"`
	LatestNote       string `json:"latest_note,omitempty"`
	LatestCreatedAt  string `json:"latest_created_at,omitempty"`
	SaveDir          string `json:"save_dir,omitempty"`
}

// Syncer orquestra Cloud Saves: resolução de pasta, backup preventivo,
// dedupe por SHA-256 e upload/restauração via serverclient autenticado.
type Syncer struct {
	library   *repository.LibraryRepository
	catalog   *repository.CatalogRepository
	cloud     CloudClient
	emitter   EventEmitter
	backupDir string
	now       func() time.Time
}

type noopEmitter struct{}

func (noopEmitter) Emit(string, ...any) {}

// NewSyncer monta o sincronizador de saves.
func NewSyncer(library *repository.LibraryRepository, catalog *repository.CatalogRepository, cloud CloudClient, emitter EventEmitter) *Syncer {
	if emitter == nil {
		emitter = noopEmitter{}
	}
	return &Syncer{
		library:   library,
		catalog:   catalog,
		cloud:     cloud,
		emitter:   emitter,
		backupDir: defaultBackupDir(),
		now:       time.Now,
	}
}

// WithBackupDir sobrescreve a pasta de backups preventivos (testes).
func (s *Syncer) WithBackupDir(dir string) *Syncer {
	s.backupDir = dir
	return s
}

func defaultBackupDir() string {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "mesh", "backups")
}

func (s *Syncer) emit(evt SyncEvent) {
	s.emitter.Emit(EventSynced, evt)
}

// ResolveSaveDir resolve a pasta de save de um jogo: custom_save_path
// prevalece; senão usa save_paths do catalog_cache para o SO atual,
// expandindo variáveis/curingas e preferindo candidatos existentes.
func (s *Syncer) ResolveSaveDir(ctx context.Context, appID int64) (string, error) {
	if s.library == nil {
		return "", errors.New("savesync: repositório de biblioteca não inicializado")
	}
	game, err := s.library.GetByAppID(ctx, appID)
	if err != nil {
		return "", fmt.Errorf("savesync: jogo %d não vinculado localmente: %w", appID, err)
	}
	if strings.TrimSpace(game.CustomSavePath) != "" {
		expanded := ExpandPath(game.CustomSavePath, appID)
		targets := resolveSaveTargets(expandWildcards(expanded))
		if len(targets) == 0 {
			targets = resolveSaveTargets([]string{expanded})
		}
		for _, target := range targets {
			if isExistingDir(target) {
				return target, nil
			}
		}
		if len(targets) > 0 {
			return targets[0], nil
		}
		if fallback := staticFallbackTarget(expanded); fallback != "" {
			return fallback, nil
		}
		return expanded, nil
	}

	var patterns []string
	if s.catalog != nil {
		if cat, err := s.catalog.GetByAppID(ctx, appID); err == nil && cat != nil {
			raw := cat.SavePathsWinJSON
			if runtime.GOOS != "windows" {
				raw = cat.SavePathsLinuxJSON
			}
			_ = json.Unmarshal([]byte(raw), &patterns)
		}
	}

	// O manifesto do Ludusavi frequentemente registra o caminho de um
	// ARQUIVO (Data.sav) ou um padrão (*.sav) em vez da pasta: normaliza
	// tudo para uma pasta compactável antes de escolher o candidato.
	var resolved []string
	for _, p := range patterns {
		if strings.TrimSpace(p) == "" {
			continue
		}
		resolved = append(resolved, expandWildcards(ExpandPath(p, appID))...)
	}
	candidates := resolveSaveTargets(resolved)
	for _, c := range candidates {
		if isExistingDir(c) {
			return c, nil
		}
	}
	if len(candidates) > 0 {
		return candidates[0], nil
	}
	// Máquina limpa com padrões-curinga: expandWildcards não encontra nada
	// quando a cadeia não existe no disco. Deriva o alvo estático do padrão
	// do catálogo (sem os segmentos curinga) em vez de falhar — a
	// restauração cria a árvore com MkdirAll antes de extrair.
	for _, p := range patterns {
		if strings.TrimSpace(p) == "" {
			continue
		}
		if fallback := staticFallbackTarget(ExpandPath(p, appID)); fallback != "" {
			return fallback, nil
		}
	}
	return "", fmt.Errorf("savesync: nenhum caminho de save conhecido para o jogo %d (vincule uma pasta customizada)", appID)
}

// latestSnapshot devolve o snapshot mais recente (maior CreatedAt;
// em empate, o primeiro da lista do servidor).
func latestSnapshot(resp *serverclient.GameSnapshotsResponse) *serverclient.SaveSnapshot {
	if resp == nil || len(resp.Snapshots) == 0 {
		return nil
	}
	latest := &resp.Snapshots[0]
	for i := range resp.Snapshots {
		if resp.Snapshots[i].CreatedAt.After(latest.CreatedAt) {
			latest = &resp.Snapshots[i]
		}
	}
	return latest
}

func findSnapshot(resp *serverclient.GameSnapshotsResponse, id string) *serverclient.SaveSnapshot {
	if resp == nil {
		return nil
	}
	for i := range resp.Snapshots {
		if resp.Snapshots[i].ID == id {
			return &resp.Snapshots[i]
		}
	}
	return nil
}

// localSaveHash compacta a pasta atual só para hashear (o temporário é
// apagado). Pasta inexistente/vazia → ("", false, nil).
func localSaveHash(dir string) (string, bool, error) {
	if dir == "" || !isExistingDir(dir) {
		return "", false, nil
	}
	zipPath, hash, err := CreateSaveZip(dir)
	if err != nil {
		return "", false, nil // vazia/ilegível: trata como sem save local
	}
	_ = os.Remove(zipPath)
	return hash, true, nil
}

// CheckBeforeLaunch compara nuvem × last_synced × pasta local e indica
// conflito quando a nuvem tem um snapshot diferente do último sync
// local E o save local atual também difere do da nuvem (restaurar a
// nuvem sobrescreveria progresso local não sincronizado — e vice-versa).
func (s *Syncer) CheckBeforeLaunch(ctx context.Context, appID int64) (*ConflictCheck, error) {
	game, err := s.library.GetByAppID(ctx, appID)
	if err != nil {
		return nil, fmt.Errorf("savesync: jogo %d não vinculado localmente: %w", appID, err)
	}
	res := &ConflictCheck{LastSyncedSHA256: game.LastSyncedSHA256}
	dir, derr := s.ResolveSaveDir(ctx, appID)
	if derr == nil {
		res.SaveDir = dir
	}
	if !game.AutoCloudSave {
		res.Reason = "backup automático desativado para este jogo"
		return res, nil
	}
	if s.cloud == nil {
		res.Reason = "cliente do servidor indisponível"
		return res, nil
	}
	resp, err := s.cloud.GetGameSnapshots(ctx, appID)
	if err != nil {
		return nil, fmt.Errorf("savesync: consultar saves na nuvem: %w", err)
	}
	latest := latestSnapshot(resp)
	if latest == nil {
		res.Reason = "nenhum snapshot na nuvem"
		return res, nil
	}
	res.CloudSHA256 = latest.SHA256
	res.LatestSnapshotID = latest.ID
	res.LatestNote = latest.Note
	if !latest.CreatedAt.IsZero() {
		res.LatestCreatedAt = latest.CreatedAt.UTC().Format(time.RFC3339)
	}
	if hash, ok, _ := localSaveHash(dir); ok {
		res.LocalSHA256 = hash
	}

	if latest.SHA256 != "" && latest.SHA256 == game.LastSyncedSHA256 {
		res.Reason = "nuvem já está sincronizada com este aparelho"
		return res, nil
	}
	if res.LocalSHA256 != "" && res.LocalSHA256 == latest.SHA256 {
		// O save local já é o da nuvem: só o marcador precisa acompanhar.
		if latest.SHA256 != "" {
			_ = s.library.SetSyncedSHA256(ctx, appID, latest.SHA256)
			res.LastSyncedSHA256 = latest.SHA256
		}
		res.Reason = "save local já corresponde ao da nuvem"
		return res, nil
	}
	res.HasConflict = true
	res.Reason = "a nuvem possui um save mais recente (de outro dispositivo) que difere do save local atual"
	return res, nil
}

// RestoreSnapshot baixa o snapshot, cria SEMPRE um backup preventivo local
// da pasta atual em backups/{appID}/ (quando há save local) e só então
// extrai com proteção Zip Slip, marcando o hash restaurado como sincronizado.
func (s *Syncer) RestoreSnapshot(ctx context.Context, appID int64, snapshotID string) error {
	if s.cloud == nil {
		return errors.New("savesync: cliente do servidor indisponível")
	}
	dir, err := s.ResolveSaveDir(ctx, appID)
	if err != nil {
		return err
	}

	var targetSHA string
	// Lista para resolver o SHA do alvo (e o mais recente se ID vazio).
	if resp, lerr := s.cloud.GetGameSnapshots(ctx, appID); lerr == nil {
		var snap *serverclient.SaveSnapshot
		if snapshotID != "" {
			snap = findSnapshot(resp, snapshotID)
		} else if latest := latestSnapshot(resp); latest != nil {
			snap = latest
			snapshotID = latest.ID
		}
		if snap != nil {
			targetSHA = snap.SHA256
		}
	}
	if snapshotID == "" {
		return fmt.Errorf("savesync: nenhum snapshot na nuvem para o jogo %d", appID)
	}

	tmpDownload, err := os.CreateTemp("", "mesh-restore-*.zip")
	if err != nil {
		return fmt.Errorf("savesync: criar arquivo temporário de restauração: %w", err)
	}
	tmpPath := tmpDownload.Name()
	_ = tmpDownload.Close()
	defer os.Remove(tmpPath)
	if err := s.cloud.DownloadSnapshotZip(ctx, appID, snapshotID, tmpPath); err != nil {
		return fmt.Errorf("savesync: baixar snapshot %s: %w", snapshotID, err)
	}

	// Backup preventivo obrigatório ANTES de sobrescrever qualquer coisa.
	if isExistingDir(dir) {
		if err := s.createPreventiveBackup(appID, dir); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("savesync: criar pasta de save: %w", err)
	}
	if err := ExtractZipSafe(tmpPath, dir); err != nil {
		return err
	}
	if targetSHA != "" {
		_ = s.library.SetSyncedSHA256(ctx, appID, targetSHA)
	}
	s.emit(SyncEvent{AppID: appID, SHA256: targetSHA, SnapshotID: snapshotID, Action: "restored",
		Message: "Save restaurado da nuvem (backup preventivo guardado localmente)."})
	return nil
}

func (s *Syncer) createPreventiveBackup(appID int64, dir string) error {
	zipTmp, _, err := CreateSaveZip(dir)
	if err != nil {
		// Pasta vazia/ilegível: nada a preservar, restauração prossegue.
		return nil
	}
	defer os.Remove(zipTmp)
	destDir := filepath.Join(s.backupDir, fmt.Sprint(appID))
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return fmt.Errorf("savesync: criar pasta de backups preventivos: %w", err)
	}
	stamp := s.now().Format("20060102-150405")
	dest := filepath.Join(destDir, "pre-restore-"+stamp+".zip")
	if err := copyFile(zipTmp, dest); err != nil {
		return fmt.Errorf("savesync: gravar backup preventivo em %s: %w", dest, err)
	}
	return nil
}

func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// BackupNow faz upload manual imediato (dedupe: se o SHA-256 local é o
// mesmo do último sync, nenhum upload é enviado).
func (s *Syncer) BackupNow(ctx context.Context, appID int64) error {
	return s.uploadCurrent(ctx, appID, "Backup manual via launcher", "uploaded", false)
}

// SyncAfterExit envia o save ao fechar o jogo quando auto_cloud_save está
// ativo e o SHA-256 mudou desde o último sync.
func (s *Syncer) SyncAfterExit(ctx context.Context, appID int64) error {
	game, err := s.library.GetByAppID(ctx, appID)
	if err != nil {
		return err
	}
	if !game.AutoCloudSave {
		return nil
	}
	return s.uploadCurrent(ctx, appID, "Auto-sync pós-sessão", "auto", true)
}

func (s *Syncer) uploadCurrent(ctx context.Context, appID int64, note, action string, auto bool) error {
	game, err := s.library.GetByAppID(ctx, appID)
	if err != nil {
		return fmt.Errorf("savesync: jogo %d não vinculado localmente: %w", appID, err)
	}
	if auto && !game.AutoCloudSave {
		return nil
	}
	if s.cloud == nil {
		return errors.New("savesync: cliente do servidor indisponível")
	}
	dir, err := s.ResolveSaveDir(ctx, appID)
	if err != nil {
		return err
	}
	zipPath, hash, err := CreateSaveZip(dir)
	if err != nil {
		return err
	}
	defer os.Remove(zipPath)

	if hash == game.LastSyncedSHA256 && game.LastSyncedSHA256 != "" {
		s.emit(SyncEvent{AppID: appID, SHA256: hash, Action: "unchanged",
			Message: "Save local já está sincronizado com a nuvem."})
		return nil
	}
	// Pré-vínculo: garanta o jogo na biblioteca do servidor antes de
	// enviar o .zip, para o primeiro backup nunca falhar por falta de
	// vínculo remoto (o servidor também auto-vincula ao receber).
	var lastPlayed time.Time
	if game.LastPlayedAt != nil && strings.TrimSpace(*game.LastPlayedAt) != "" {
		if parsed, perr := time.Parse(time.RFC3339, strings.TrimSpace(*game.LastPlayedAt)); perr == nil {
			lastPlayed = parsed
		}
	}
	if _, err := s.cloud.UpsertLibraryGame(ctx, appID, game.PlaytimeMinutes, lastPlayed); err != nil {
		return fmt.Errorf("savesync: vincular jogo na biblioteca do servidor: %w", err)
	}
	resp, err := s.cloud.UploadSaveZip(ctx, appID, zipPath, note)
	if err != nil {
		return fmt.Errorf("savesync: enviar save do jogo %d: %w", appID, err)
	}
	sha := hash
	snapshotID := ""
	if resp != nil {
		snapshotID = resp.Snapshot.ID
		if resp.Snapshot.SHA256 != "" {
			sha = resp.Snapshot.SHA256
		}
	}
	_ = s.library.SetSyncedSHA256(ctx, appID, sha)
	s.emit(SyncEvent{AppID: appID, SHA256: sha, SnapshotID: snapshotID, Action: action,
		Message: "Save enviado para a nuvem."})
	return nil
}
