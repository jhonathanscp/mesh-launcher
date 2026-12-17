package serverclient

import "time"

// DTOs espelham docs/API_CONTRACT.md (v1). Datas em ISO 8601 UTC.

// HealthResponse — GET /health.
type HealthResponse struct {
	Status    string    `json:"status"`
	Database  string    `json:"database"`
	Timestamp time.Time `json:"timestamp"`
}

// LatestRelease — GET /api/v1/releases/latest.
type LatestRelease struct {
	Version      string               `json:"version"`
	Tag          string               `json:"tag"`
	PublishedAt  time.Time            `json:"published_at"`
	Windows      *ReleaseAsset        `json:"windows,omitempty"`
	Linux        *ReleaseAsset        `json:"linux,omitempty"`
	Mandatory    bool                 `json:"mandatory,omitempty"`
	Requirements *ReleaseRequirements `json:"requirements,omitempty"`
	Changelog    []ChangelogEntry     `json:"changelog"`
}

type ReleaseAsset struct {
	Filename  string `json:"filename"`
	URL       string `json:"url"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}

type ReleaseRequirements struct {
	OS          string `json:"os"`
	Runtime     string `json:"runtime"`
	DiskSpaceMB int64  `json:"disk_space_mb"`
}

type ChangelogEntry struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

// User — perfil retornado por /auth/me e /auth/login|register.
type User struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

// AuthResponse — resposta de login, registro e refresh.
type AuthResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	User         *User  `json:"user,omitempty"`
}

// ResolvedGame — um item de "resolved" em POST /catalog/resolve.
type ResolvedGame struct {
	SteamAppID     int64    `json:"steam_app_id"`
	Title          string   `json:"title"`
	Slug           string   `json:"slug"`
	CoverURL       string   `json:"cover_url"`
	BannerURL      string   `json:"banner_url"`
	Genres         []string `json:"genres"`
	ReleaseYear    *int64   `json:"release_year,omitempty"`
	SavePathsWin   []string `json:"save_paths_win"`
	SavePathsLinux []string `json:"save_paths_linux"`
}

// ResolveResponse — POST /api/v1/catalog/resolve.
type ResolveResponse struct {
	Resolved   map[string]ResolvedGame `json:"resolved"`
	Unresolved []string                `json:"unresolved"`
}

// GameSummary — item de GET /api/v1/games.
type GameSummary struct {
	SteamAppID  int64    `json:"steam_app_id"`
	Title       string   `json:"title"`
	Slug        string   `json:"slug"`
	CoverURL    string   `json:"cover_url"`
	Genres      []string `json:"genres"`
	ReleaseYear *int64   `json:"release_year,omitempty"`
}

// SearchGamesResponse — GET /api/v1/games.
type SearchGamesResponse struct {
	Items  []GameSummary `json:"items"`
	Total  int           `json:"total"`
	Limit  int           `json:"limit"`
	Offset int           `json:"offset"`
}

// GameDetails — GET /api/v1/games/{appId}.
type GameDetails struct {
	SteamAppID     int64     `json:"steam_app_id"`
	Title          string    `json:"title"`
	Slug           string    `json:"slug"`
	CoverURL        string    `json:"cover_url"`
	BannerURL       string    `json:"banner_url"`
	TrailerURL      string    `json:"trailer_url"`
	TrailerThumbURL string    `json:"trailer_thumb_url"`
	Screenshots     []string  `json:"screenshots"`
	Description    string    `json:"description"`
	Developer      string    `json:"developer"`
	ReleaseYear    *int64    `json:"release_year,omitempty"`
	Genres         []string  `json:"genres"`
	SavePathsWin   []string  `json:"save_paths_win"`
	SavePathsLinux []string  `json:"save_paths_linux"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// CatalogSyncItem — um item leve de GET /api/v1/catalog/sync.
type CatalogSyncItem struct {
	AppID           int64    `json:"app_id"`
	Name            string   `json:"name"`
	NormalizedName  string   `json:"normalized_name"`
	CoverURL        string   `json:"cover_url"`
	HeaderURL       string   `json:"header_url"`
	Genres          []string `json:"genres"`
	PopularityScore float64  `json:"popularity_score"`
	TrendingRank    int      `json:"trending_rank"`
	ReleaseYear     *int64   `json:"release_year"`
	SavePathsWin    []string `json:"save_paths_win"`
	SavePathsLinux  []string `json:"save_paths_linux"`
	UpdatedAt       string   `json:"updated_at"`
}

// CatalogSyncPage — resposta de GET /api/v1/catalog/sync (200).
type CatalogSyncPage struct {
	Items       []CatalogSyncItem `json:"items"`
	HasMore     bool              `json:"has_more"`
	NextAfterID int64             `json:"next_after_id"`
	ServerTime  string            `json:"server_time"`
}

// CatalogSyncResult é o resultado de SyncCatalog já com ETag/304 resolvidos.
type CatalogSyncResult struct {
	Items       []CatalogSyncItem
	HasMore     bool
	NextAfterID int64
	ServerTime  string
	ETag        string
	NotModified bool
}

// LibraryItem — item de GET /api/v1/library.
type LibraryItem struct {
	SteamAppID      int64      `json:"steam_app_id"`
	Title           string     `json:"title"`
	CoverURL        string     `json:"cover_url"`
	PlaytimeMinutes int64      `json:"playtime_minutes"`
	LastPlayedAt    *time.Time `json:"last_played_at,omitempty"`
	SnapshotsCount  int        `json:"snapshots_count"`
	LastBackupAt    *time.Time `json:"last_backup_at,omitempty"`
}

// LibraryResponse — GET /api/v1/library.
type LibraryResponse struct {
	TotalGames           int           `json:"total_games"`
	TotalPlaytimeMinutes int64         `json:"total_playtime_minutes"`
	Items                []LibraryItem `json:"items"`
}

// UpsertLibraryGameResponse — PUT /api/v1/library/{appId}.
type UpsertLibraryGameResponse struct {
	SteamAppID      int64      `json:"steam_app_id"`
	PlaytimeMinutes int64      `json:"playtime_minutes"`
	LastPlayedAt    *time.Time `json:"last_played_at,omitempty"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// SaveSnapshot — um snapshot em GET/POST /saves/{appId}.
type SaveSnapshot struct {
	ID        string    `json:"id"`
	SHA256    string    `json:"sha256"`
	SizeBytes int64     `json:"size_bytes"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

// SaveOverviewGame — item de "games" em GET /api/v1/saves.
type SaveOverviewGame struct {
	SteamAppID       int64      `json:"steam_app_id"`
	Title            string     `json:"title"`
	CoverURL         string     `json:"cover_url"`
	SavePathsWin     []string   `json:"save_paths_win"`
	SnapshotsCount   int        `json:"snapshots_count"`
	TotalSizeBytes   int64      `json:"total_size_bytes"`
	LatestSnapshotAt *time.Time `json:"latest_snapshot_at,omitempty"`
}

// SavesOverview — GET /api/v1/saves.
type SavesOverview struct {
	TotalSnapshots      int                `json:"total_snapshots"`
	UsedBytes           int64              `json:"used_bytes"`
	MaxSnapshotsPerGame int                `json:"max_snapshots_per_game"`
	Games               []SaveOverviewGame `json:"games"`
}

// GameSnapshotsResponse — GET /api/v1/saves/{appId}.
type GameSnapshotsResponse struct {
	SteamAppID   int64          `json:"steam_app_id"`
	SavePathsWin []string       `json:"save_paths_win"`
	Snapshots    []SaveSnapshot `json:"snapshots"`
}

// AvailableMirror — um item de GET /api/v1/mirrors (fontes espelhadas
// disponíveis no servidor; apenas metadados seguros, nunca upstream_url).
type AvailableMirror struct {
	ID            string     `json:"id"`
	Slug          string     `json:"slug"`
	Name          string     `json:"name"`
	MirrorPath    string     `json:"mirror_path"`
	LastStatus    string     `json:"last_status"`
	ItemCount     int        `json:"item_count"`
	FileSizeBytes int64      `json:"file_size_bytes"`
	LastSyncedAt  *time.Time `json:"last_synced_at"`
	ETag          string     `json:"etag"`
}

// AvailableMirrorsResponse — GET /api/v1/mirrors.
type AvailableMirrorsResponse struct {
	Mirrors []AvailableMirror `json:"mirrors"`
}

// UploadSaveResponse — POST /api/v1/saves/{appId} (200 deduplicado | 201 novo).
type UploadSaveResponse struct {
	Deduplicated bool         `json:"deduplicated"`
	Snapshot     SaveSnapshot `json:"snapshot"`
}
