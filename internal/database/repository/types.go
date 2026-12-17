// Package repository implementa o acesso tipado ao SQLite local
// (sources/source_items+FTS5, catalog_cache, library_games, downloads).
package repository

import "time"

// Source é uma fonte JSON Hydra cadastrada pelo usuário.
type Source struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	URL          string  `json:"url"`
	Enabled      bool    `json:"enabled"`
	ItemsCount   int     `json:"items_count"`
	LastSyncedAt *string `json:"last_synced_at,omitempty"`
	LastError    *string `json:"last_error,omitempty"`
	// ETag/LastModified são os validadores HTTP da última resposta 200 da
	// fonte (sync condicional com If-None-Match).
	ETag         string `json:"etag"`
	LastModified string `json:"last_modified"`
	// LinkedItems é a contagem de itens desta fonte já vinculados ao
	// catálogo (steam_app_id NOT NULL), computada nas leituras.
	LinkedItems int    `json:"linked_items"`
	CreatedAt   string `json:"created_at"`
}

// SourceItem é uma entrada extraída de uma fonte (nunca enviada ao servidor).
type SourceItem struct {
	ID              int64  `json:"id"`
	SourceID        string `json:"source_id"`
	RawTitle        string `json:"raw_title"`
	NormalizedTitle string `json:"normalized_title"`
	SteamAppID      *int64 `json:"steam_app_id,omitempty"`
	URIsJSON        string `json:"uris_json"`
	FileSize        string `json:"file_size"`
	UploadDate      string `json:"upload_date"`
}

// CatalogGame é o cache local de metadados vindos do mesh-server.
type CatalogGame struct {
	SteamAppID         int64  `json:"steam_app_id"`
	Title              string `json:"title"`
	Slug               string `json:"slug"`
	CoverURL           string `json:"cover_url"`
	BannerURL          string `json:"banner_url"`
	ScreenshotsJSON    string `json:"screenshots_json"`
	Description        string `json:"description"`
	Developer          string `json:"developer"`
	ReleaseYear        *int64 `json:"release_year,omitempty"`
	GenresJSON         string `json:"genres_json"`
	SavePathsWinJSON   string `json:"save_paths_win_json"`
	SavePathsLinuxJSON string `json:"save_paths_linux_json"`
	// Campos do sync incremental do catálogo (Catalog-First).
	NormalizedName  string  `json:"normalized_name"`
	HeaderURL       string  `json:"header_url"`
	PopularityScore float64 `json:"popularity_score"`
	TrendingRank    int     `json:"trending_rank"`
	TrailerURL      string  `json:"trailer_url"`
	TrailerThumbURL string  `json:"trailer_thumb_url"`
	UpdatedAt       string  `json:"updated_at"`
}

// CatalogTitleRow é a linha mínima do catálogo para o matching local.
type CatalogTitleRow struct {
	SteamAppID      int64   `json:"steam_app_id"`
	Title           string  `json:"title"`
	Slug            string  `json:"slug"`
	NormalizedName  string  `json:"normalized_name"`
	PopularityScore float64 `json:"popularity_score"`
}

// ExploreGame é um card do Explorar unificado (100% catalog_cache), com a
// contagem de fontes ATIVAS que possuem o jogo já baixado neste aparelho.
type ExploreGame struct {
	SteamAppID      int64    `json:"steam_app_id"`
	Name            string   `json:"name"`
	NormalizedName  string   `json:"normalized_name"`
	CoverURL        string   `json:"cover_url"`
	HeaderURL       string   `json:"header_url"`
	BannerURL       string   `json:"banner_url"`
	Genres          []string `json:"genres"`
	PopularityScore float64  `json:"popularity_score"`
	TrendingRank    int      `json:"trending_rank"`
	ReleaseYear     *int64   `json:"release_year,omitempty"`
	SavePathsWin    []string `json:"save_paths_win"`
	SavePathsLinux  []string `json:"save_paths_linux"`
	ActiveSources   int      `json:"active_sources"`
	ActiveOptions   int      `json:"active_options"`
	UpdatedAt       string   `json:"updated_at"`
}

// ExploreQuery filtra a listagem do Explorar.
type ExploreQuery struct {
	Query           string
	Genre           string // "" = todos
	OnlyWithSources bool   // somente jogos com >=1 fonte ativa vinculada
	// SourceID filtra jogos com item vinculado NESSA fonte (enabled=1).
	SourceID string
	// Protocol filtra por tipo de URI das opções ativas: "" | "torrent" | "http".
	Protocol string
	// YearFrom/YearTo filtram por release_year (0 = sem limite).
	YearFrom int
	YearTo   int
	// OnlyCloudSave: somente jogos com save_paths não-vazio no SO atual.
	OnlyCloudSave bool
	// SortBy: "trending" (padrão semanal) | "popular" | "sources" | "recent" | "alpha".
	SortBy string
	Limit  int
	Offset int
}

// ExploreSourceOption é uma fonte ativa para o seletor do Explorar, com a
// contagem de jogos distintos do catálogo já vinculados a ela.
type ExploreSourceOption struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	GameCount int    `json:"game_count"`
}

// ExplorePage é uma página do Explorar com o total para paginação.
type ExplorePage struct {
	Items  []ExploreGame `json:"items"`
	Total  int           `json:"total"`
	Limit  int           `json:"limit"`
	Offset int           `json:"offset"`
}

// LibraryGame é um jogo instalado/vinculado nesta máquina.
type LibraryGame struct {
	SteamAppID       int64   `json:"steam_app_id"`
	Title            string  `json:"title"`
	ExePath          string  `json:"exe_path"`
	LaunchArgs       string  `json:"launch_args"`
	CustomSavePath   string  `json:"custom_save_path"`
	AutoCloudSave    bool    `json:"auto_cloud_save"`
	PlaytimeMinutes  int64   `json:"playtime_minutes"`
	LastPlayedAt     *string `json:"last_played_at,omitempty"`
	LastSyncedSHA256 string  `json:"last_synced_sha256"`
	UpdatedAt        string  `json:"updated_at"`
}

// Protocolos persistidos na fila de downloads.
const (
	ProtocolTorrent = "torrent" // magnet: / .torrent
	ProtocolHTTP    = "http"    // http:// ou https:// (hoster ou direto)
)

// Download é um registro persistente da fila do motor de downloads.
// Para protocol="http", Infohash guarda o ID sintético "http-<sha256(url)>"
// e MagnetURI guarda a URL original escolhida pelo usuário.
type Download struct {
	Infohash        string `json:"infohash"`
	SteamAppID      *int64 `json:"steam_app_id,omitempty"`
	Title           string `json:"title"`
	MagnetURI       string `json:"magnet_uri"`
	SaveDir         string `json:"save_dir"`
	Status          string `json:"status"` // queued|resolving|downloading|paused|seeding|completed|error
	TotalBytes      int64  `json:"total_bytes"`
	DownloadedBytes int64  `json:"downloaded_bytes"`
	ErrorMessage    string `json:"error_message"`
	PauseReason     string `json:"pause_reason,omitempty"` // "" | "user" | "game"
	Protocol        string `json:"protocol"`               // torrent | http
	ResolvedURL     string `json:"resolved_url"`           // URL direta após o resolvedor do hoster
	Filename        string `json:"filename"`               // nome real do arquivo sendo baixado
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

// Motivos de pausa persistidos em downloads.pause_reason.
const (
	PauseReasonNone = ""
	PauseReasonUser = "user"
	PauseReasonGame = "game"
)

// CatalogSearchResult é um grupo da busca unificada: um jogo (por
// steam_app_id ou, sem resolução, por normalized_title) com todos os
// repacks encontrados nas fontes locais.
type CatalogSearchResult struct {
	SteamAppID      *int64       `json:"steam_app_id,omitempty"`
	NormalizedTitle string       `json:"normalized_title"`
	Title           string       `json:"title"`
	CoverURL        string       `json:"cover_url,omitempty"`
	BannerURL       string       `json:"banner_url,omitempty"`
	Genres          []string     `json:"genres,omitempty"`
	ReleaseYear     *int64       `json:"release_year,omitempty"`
	RepackCount     int          `json:"repack_count"`
	Items           []SourceItem `json:"items"`
}

// GameDetail reúne os metadados do catálogo (se houver) e as opções de
// download locais de um jogo para a tela de detalhes (Etapas 1/4).
type GameDetail struct {
	SteamAppID      int64        `json:"steam_app_id"`
	Catalog         *CatalogGame `json:"catalog,omitempty"`
	NormalizedTitle string       `json:"normalized_title,omitempty"`
	Options         []SourceItem `json:"options"`
}

// Status de download reconhecidos (ver PLANO_ACAO.md §5).
const (
	StatusQueued      = "queued"
	StatusDownloading = "downloading"
	StatusPaused      = "paused"
	StatusSeeding     = "seeding"
	StatusCompleted   = "completed"
	StatusError       = "error"
)

func nowUTC() string { return time.Now().UTC().Format(time.RFC3339) }

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
