/**
 * Wrappers tipados dos bindings Wails expostos por app.go (Etapas 0–3).
 * Quando o CLI do Wails gerar frontend/wailsjs, estes tipos permanecem
 * compatíveis com as assinaturas geradas (window.go.main.App).
 * Eventos usam window.runtime (EventsOn/EventsOff), sempre com cleanup.
 */

export interface MeshConfig {
  server_url: string;
  default_download_dir: string;
  max_connections_per_torrent: number;
  download_limit_kbps: number;
  upload_limit_kbps: number;
  seed_after_complete: boolean;
  unload_ui_on_tray: boolean;
  access_token: string;
  refresh_token: string;
}

export interface ServerHealth {
  status: string;
  database: string;
  timestamp: string;
}

// --- Etapa 1: fontes e catálogo ---
export interface Source {
  id: string;
  name: string;
  url: string;
  enabled: boolean;
  items_count: number;
  linked_items: number;
  last_synced_at?: string;
  last_error?: string;
  created_at: string;
}

export interface SourceItem {
  id: number;
  source_id: string;
  raw_title: string;
  normalized_title: string;
  steam_app_id?: number;
  uris_json: string;
  file_size: string;
  upload_date: string;
}

export interface SyncResult {
  source_id: string;
  items_count: number;
  cache_hits: number;
  resolved: number;
  unresolved: number;
  resolver_calls: number;
  synced_at: string;
  pending_titles: number;
}

/** Estado autoritativo da sincronização (binding GetSyncStatus). */
export interface SyncStatus {
  running: boolean;
  syncing_all: boolean;
  current_source_id: string;
  current_source_name: string;
  phase: string;
  completed_sources: number;
  total_sources: number;
  items_count: number;
  resolved: number;
  unresolved: number;
  pending_titles: number;
  resolved_titles: number;
  last_error?: string;
  started_at?: string;
  finished_at?: string;
}

/** Payload dos eventos sources:sync-started|sync-progress|sync-finished. */
export interface SyncEvent {
  source_id: string;
  source_name: string;
  syncing_all: boolean;
  phase: string;
  success: boolean;
  items_count: number;
  resolved: number;
  cache_hits: number;
  unresolved: number;
  completed_sources: number;
  total_sources: number;
  pending_titles?: number;
  resolved_titles?: number;
  error?: string;
}

/** Espelho disponível no servidor (GET /api/v1/mirrors) + estado local. */
export interface ServerMirror {
  id: string;
  slug: string;
  name: string;
  mirror_path: string;
  mirror_url: string;
  last_status: string;
  item_count: number;
  file_size_bytes: number;
  last_synced_at?: string | null;
  etag: string;
  enabled: boolean;
  source_id?: string;
  local_items_count: number;
  local_linked_count: number;
}

/** Card do Explorar unificado (binding GetExploreGames, 100% catálogo local). */
export interface ExploreGame {
  steam_app_id: number;
  name: string;
  normalized_name: string;
  cover_url: string;
  header_url: string;
  banner_url: string;
  genres: string[];
  popularity_score: number;
  trending_rank?: number;
  release_year?: number;
  save_paths_win: string[];
  save_paths_linux: string[];
  active_sources: number;
  active_options: number;
  updated_at: string;
}

export interface ExplorePage {
  items: ExploreGame[];
  total: number;
  limit: number;
  offset: number;
}

/** Fonte ativa para o seletor de Fonte do Explorar. */
export interface ExploreSourceOption {
  id: string;
  name: string;
  slug: string;
  game_count: number;
}

/** Payload de catalog:sync-started|finished. */
export interface CatalogSyncEvent {
  phase: string;
  items: number;
  error?: string;
}

/** Estado da sessão para o auth gate (binding GetSessionStatus). */
export interface SessionStatus {
  authenticated: boolean;
  validated: boolean;
  user?: User;
}

export interface CatalogSearchResult {
  steam_app_id?: number;
  normalized_title: string;
  title: string;
  cover_url?: string;
  banner_url?: string;
  genres?: string[];
  release_year?: number;
  repack_count: number;
  items: SourceItem[];
}

export interface CatalogGame {
  steam_app_id: number;
  title: string;
  slug: string;
  cover_url: string;
  banner_url: string;
  trailer_url?: string;
  trailer_thumb_url?: string;
  screenshots_json: string;
  description: string;
  developer: string;
  release_year?: number;
  genres_json: string;
  save_paths_win_json: string;
  save_paths_linux_json: string;
  updated_at: string;
}

export interface OptionTaxonomy {
  format?: string;
  format_note?: string;
  language_scope?: string;
  language_note?: string;
  online: boolean;
  online_note?: string;
  hoster_tier?: "recommended" | "standard" | "p2p" | "debrid" | string;
  hoster_note?: string;
  dlc_note?: string;
  trusted_source: boolean;
}

export interface GameDetail {
  steam_app_id: number;
  catalog?: CatalogGame;
  normalized_title?: string;
  options: SourceItem[];
  taxonomies?: Record<string, OptionTaxonomy>;
}

// --- Etapa 2: downloads ---
export interface DownloadProgress {
  infohash: string;
  steam_app_id?: number;
  title: string;
  status: string;
  progress_percent: number;
  downloaded_bytes: number;
  total_bytes: number;
  download_speed_bps: number;
  upload_speed_bps: number;
  peers_connected: number;
  save_dir: string;
  eta_seconds: number;
  has_metadata: boolean;
  error_message?: string;
  protocol: string;
  hoster_label?: string;
  filename?: string;
  source_url?: string;
}

// --- Etapa 3: conta, servidor, biblioteca e cloud saves ---
export interface User {
  id: string;
  username: string;
  email: string;
  created_at: string;
}

export interface AuthResponse {
  access_token: string;
  refresh_token: string;
  expires_in: number;
  user?: User;
}

export interface GameSummary {
  steam_app_id: number;
  title: string;
  slug: string;
  cover_url: string;
  genres: string[];
  release_year?: number;
}

export interface SearchGamesResponse {
  items: GameSummary[];
  total: number;
  limit: number;
  offset: number;
}

export interface LibraryGame {
  steam_app_id: number;
  title: string;
  exe_path: string;
  launch_args: string;
  custom_save_path: string;
  auto_cloud_save: boolean;
  playtime_minutes: number;
  last_played_at?: string;
  last_synced_sha256: string;
  updated_at: string;
}

export interface SaveLibraryGameRequest {
  steam_app_id: number;
  title: string;
  exe_path: string;
  launch_args: string;
  custom_save_path: string;
  auto_cloud_save: boolean;
}

export interface SaveSnapshot {
  id: string;
  sha256: string;
  size_bytes: number;
  note: string;
  created_at: string;
}

export interface GameSnapshotsResponse {
  steam_app_id: number;
  save_paths_win: string[];
  snapshots: SaveSnapshot[];
}

interface WailsAppBindings {
  // Etapa 0 — configuração e saúde
  GetConfig(): Promise<MeshConfig>;
  SaveConfig(config: MeshConfig): Promise<void>;
  CheckServerHealth(): Promise<ServerHealth>;
  // Etapa 1 — fontes e catálogo
  AddSource(name: string, url: string): Promise<Source>;
  ListSources(): Promise<Source[]>;
  ToggleSource(id: string, enabled: boolean): Promise<void>;
  RemoveSource(id: string): Promise<void>;
  SyncSource(id: string): Promise<SyncResult>;
  SyncAllSources(): Promise<SyncResult[]>;
  GetSyncStatus(): Promise<SyncStatus>;
  SyncCatalog(): Promise<number>;
  GetExploreGames(
    query: string,
    genre: string,
    onlyWithSources: boolean,
    sourceID: string,
    protocol: string,
    yearFrom: number,
    yearTo: number,
    onlyCloudSave: boolean,
    sortBy: string,
    limit: number,
    offset: number,
  ): Promise<ExplorePage>;
  GetExploreSources(): Promise<ExploreSourceOption[]>;
  ListServerMirrors(): Promise<ServerMirror[]>;
  SetServerMirrorEnabled(
    slug: string,
    name: string,
    mirrorURL: string,
    enabled: boolean,
  ): Promise<Source>;
  ApplySourceChanges(
    mirrors: MirrorToggleChange[],
    locals: LocalToggleChange[],
  ): Promise<void>;
  SelectJSONFile(): Promise<string>;
  ImportLocalSource(name: string, filePath: string): Promise<Source>;
  SearchCatalog(query: string): Promise<CatalogSearchResult[]>;
  GetCatalogGameDetails(steamAppID: number): Promise<GameDetail>;
  GetSimilarGames(steamAppID: number, limit: number): Promise<ExploreGame[]>;
  // Etapa 2 — downloads
  StartDownload(
    title: string,
    uri: string,
    steamAppID?: number,
    saveDir?: string,
  ): Promise<string>;
  StartMagnetDownload(
    title: string,
    magnetURI: string,
    steamAppID?: number,
    saveDir?: string,
  ): Promise<string>;
  PauseDownload(infohash: string): Promise<void>;
  ResumeDownload(infohash: string): Promise<void>;
  RemoveDownload(infohash: string, deleteFiles: boolean): Promise<void>;
  ListDownloads(): Promise<DownloadProgress[]>;
  // Etapa 3 — janela e bandeja
  WindowMinimize(): Promise<void>;
  WindowToggleMaximize(): Promise<void>;
  HideToTray(): Promise<void>;
  QuitApp(): Promise<void>;
  SetCurrentRoute(url: string, view: string): Promise<void>;
  // Etapa 3 — conta
  Login(login: string, password: string): Promise<AuthResponse>;
  Register(username: string, email: string, password: string): Promise<AuthResponse>;
  Logout(): Promise<void>;
  GetCurrentUser(): Promise<User | null>;
  GetSessionStatus(): Promise<SessionStatus>;
  // Etapa 3 — catálogo do servidor e biblioteca
  SearchServerCatalog(
    query: string,
    genre: string,
    limit: number,
    offset: number,
  ): Promise<SearchGamesResponse>;
  ListLibraryGames(): Promise<LibraryGame[]>;
  AddGameToLibrary(appID: number): Promise<LibraryGame>;
  SaveLibraryGame(req: SaveLibraryGameRequest): Promise<LibraryGame>;
  RemoveLibraryGame(appID: number): Promise<void>;
  SelectExecutableFile(): Promise<string>;
  SelectDirectory(): Promise<string>;
  // Etapa 3 — downloads em lote
  PauseAllDownloads(): Promise<void>;
  ResumeAllDownloads(): Promise<void>;
  // Etapa 5 — cloud saves e game runner
  ListGameCloudSaves(appID: number): Promise<GameSnapshotsResponse>;
  DeleteGameCloudSave(appID: number, snapshotID: string): Promise<void>;
  LaunchGame(appID: number): Promise<void>;
  GetRunningGameAppID(): Promise<number>;
  CheckSaveConflict(appID: number): Promise<SaveConflict>;
  ResolveGameSaveDir(appID: number): Promise<string>;
  BackupSaveNow(appID: number): Promise<void>;
  RestoreCloudSave(appID: number, snapshotID: string): Promise<void>;
  // Etapa 6 — atualização do launcher
  CheckLauncherUpdate(): Promise<LauncherUpdate>;
  GetPreparedUpdate(): Promise<PreparedUpdate | null>;
  ApplyPreparedUpdate(): Promise<void>;
}

export interface SaveConflict {
  has_conflict: boolean;
  reason?: string;
  cloud_sha256?: string;
  local_sha256?: string;
  last_synced_sha256?: string;
  latest_snapshot_id?: string;
  latest_note?: string;
  latest_created_at?: string;
  save_dir?: string;
}

export interface LauncherUpdate {
  available: boolean;
  current_version: string;
  latest_version: string;
  tag: string;
  url?: string;
  changelog?: Array<{ type: string; description: string }>;
}

export interface PreparedUpdate {
  version: string;
  tag: string;
  file_path: string;
  sha256: string;
  mandatory?: boolean;
  changelog?: Array<{ type: string; description: string }>;
}

export interface GameStateEvent {
  app_id: number;
  state: string;
  pid?: number;
  started_at?: string;
}

export interface SaveSyncEvent {
  app_id: number;
  sha256?: string;
  snapshot_id?: string;
  action: string;
  message?: string;
}

interface MeshWindow {
  go?: {
    main?: {
      App?: WailsAppBindings;
    };
  };
  runtime?: {
    EventsOn(eventName: string, callback: (data: unknown) => void): void;
    EventsOff(eventName: string): void;
    BrowserOpenURL(url: string): void;
  };
}

function getBindings(): WailsAppBindings {
  const wailsWindow = window as unknown as MeshWindow;
  const bindings = wailsWindow.go?.main?.App;
  if (!bindings) {
    throw new Error(
      "Bindings do Wails indisponíveis (execute via `wails dev`, não pelo navegador).",
    );
  }
  return bindings;
}

export function hasWailsBindings(): boolean {
  const wailsWindow = window as unknown as MeshWindow;
  return Boolean(wailsWindow.go?.main?.App);
}

// --- Etapa 0 ---
export async function getConfig(): Promise<MeshConfig> {
  return getBindings().GetConfig();
}

export async function saveConfig(config: MeshConfig): Promise<void> {
  return getBindings().SaveConfig(config);
}

export async function checkServerHealth(): Promise<ServerHealth> {
  return getBindings().CheckServerHealth();
}

// --- Etapa 1 ---
export async function addSource(name: string, url: string): Promise<Source> {
  return getBindings().AddSource(name, url);
}

export async function listSources(): Promise<Source[]> {
  return getBindings().ListSources();
}

export async function toggleSource(id: string, enabled: boolean): Promise<void> {
  return getBindings().ToggleSource(id, enabled);
}

export async function removeSource(id: string): Promise<void> {
  return getBindings().RemoveSource(id);
}

export async function syncSource(id: string): Promise<SyncResult> {
  return getBindings().SyncSource(id);
}

export async function syncAllSources(): Promise<SyncResult[]> {
  return getBindings().SyncAllSources();
}

export async function getSyncStatus(): Promise<SyncStatus> {
  return getBindings().GetSyncStatus();
}

export async function syncCatalog(): Promise<number> {
  return getBindings().SyncCatalog();
}

export async function getExploreGames(
  query: string,
  genre: string,
  onlyWithSources: boolean,
  sourceID: string,
  protocol: string,
  yearFrom: number,
  yearTo: number,
  onlyCloudSave: boolean,
  sortBy: string,
  limit: number,
  offset: number,
): Promise<ExplorePage> {
  return getBindings().GetExploreGames(
    query,
    genre,
    onlyWithSources,
    sourceID,
    protocol,
    yearFrom,
    yearTo,
    onlyCloudSave,
    sortBy,
    limit,
    offset,
  );
}

export async function getExploreSources(): Promise<ExploreSourceOption[]> {
  return getBindings().GetExploreSources();
}

export async function listServerMirrors(): Promise<ServerMirror[]> {
  return getBindings().ListServerMirrors();
}

export interface MirrorToggleChange {
  slug: string;
  name: string;
  mirror_url: string;
  enabled: boolean;
}

export interface LocalToggleChange {
  id: string;
  enabled: boolean;
}

export async function setServerMirrorEnabled(
  slug: string,
  name: string,
  mirrorURL: string,
  enabled: boolean,
): Promise<Source> {
  return getBindings().SetServerMirrorEnabled(slug, name, mirrorURL, enabled);
}

export async function applySourceChanges(
  mirrors: MirrorToggleChange[],
  locals: LocalToggleChange[],
): Promise<void> {
  const bindings = getBindings();
  if (typeof bindings.ApplySourceChanges === "function") {
    return bindings.ApplySourceChanges(mirrors, locals);
  }
  for (const m of mirrors) {
    await bindings.SetServerMirrorEnabled(m.slug, m.name, m.mirror_url, m.enabled);
  }
  for (const l of locals) {
    await bindings.ToggleSource(l.id, l.enabled);
  }
}

export async function selectJSONFile(): Promise<string> {
  return getBindings().SelectJSONFile();
}

export async function importLocalSource(name: string, filePath: string): Promise<Source> {
  return getBindings().ImportLocalSource(name, filePath);
}

export async function searchCatalog(query: string): Promise<CatalogSearchResult[]> {
  return getBindings().SearchCatalog(query);
}

export async function getCatalogGameDetails(steamAppID: number): Promise<GameDetail> {
  return getBindings().GetCatalogGameDetails(steamAppID);
}

export async function getSimilarGames(steamAppID: number, limit = 6): Promise<ExploreGame[]> {
  const bindings = getBindings();
  if (typeof bindings.GetSimilarGames !== "function") {
    return [];
  }
  return bindings.GetSimilarGames(steamAppID, limit);
}

// --- Etapa 2 ---
export async function startDownload(
  title: string,
  uri: string,
  steamAppID?: number,
  saveDir?: string,
): Promise<string> {
  const bindings = getBindings();
  const fn = bindings.StartDownload ?? bindings.StartMagnetDownload;
  return fn(title, uri, steamAppID, saveDir);
}

export async function startMagnetDownload(
  title: string,
  magnetURI: string,
  steamAppID?: number,
  saveDir?: string,
): Promise<string> {
  return getBindings().StartMagnetDownload(title, magnetURI, steamAppID, saveDir);
}

export async function pauseDownload(infohash: string): Promise<void> {
  return getBindings().PauseDownload(infohash);
}

export async function resumeDownload(infohash: string): Promise<void> {
  return getBindings().ResumeDownload(infohash);
}

export async function removeDownload(infohash: string, deleteFiles: boolean): Promise<void> {
  return getBindings().RemoveDownload(infohash, deleteFiles);
}

export async function listDownloads(): Promise<DownloadProgress[]> {
  return getBindings().ListDownloads();
}

/** Abre uma URL no navegador padrão do usuário (runtime Wails). */
export async function openExternal(url: string): Promise<void> {
  const wailsWindow = window as unknown as MeshWindow;
  if (!wailsWindow.runtime?.BrowserOpenURL) {
    throw new Error("Runtime do Wails indisponível para abrir o navegador.");
  }
  wailsWindow.runtime.BrowserOpenURL(url);
}

// --- Etapa 3: janela, conta, biblioteca, lote e cloud saves ---
export async function windowMinimize(): Promise<void> {
  return getBindings().WindowMinimize();
}

export async function windowToggleMaximize(): Promise<void> {
  return getBindings().WindowToggleMaximize();
}

export async function hideToTray(): Promise<void> {
  return getBindings().HideToTray();
}

export async function quitApp(): Promise<void> {
  return getBindings().QuitApp();
}

export async function setCurrentRoute(url: string, view: string): Promise<void> {
  if (!hasWailsBindings()) return;
  return getBindings().SetCurrentRoute(url, view);
}

export async function login(loginValue: string, password: string): Promise<AuthResponse> {
  return getBindings().Login(loginValue, password);
}

export async function register(
  username: string,
  email: string,
  password: string,
): Promise<AuthResponse> {
  return getBindings().Register(username, email, password);
}

export async function logout(): Promise<void> {
  return getBindings().Logout();
}

export async function getCurrentUser(): Promise<User | null> {
  return getBindings().GetCurrentUser();
}

export async function getSessionStatus(): Promise<SessionStatus> {
  return getBindings().GetSessionStatus();
}

export async function searchServerCatalog(
  query: string,
  genre: string,
  limit: number,
  offset: number,
): Promise<SearchGamesResponse> {
  return getBindings().SearchServerCatalog(query, genre, limit, offset);
}

export async function listLibraryGames(): Promise<LibraryGame[]> {
  return getBindings().ListLibraryGames();
}

export async function addGameToLibrary(appID: number): Promise<LibraryGame> {
  return getBindings().AddGameToLibrary(appID);
}

export async function saveLibraryGame(req: SaveLibraryGameRequest): Promise<LibraryGame> {
  return getBindings().SaveLibraryGame(req);
}

export async function removeLibraryGame(appID: number): Promise<void> {
  return getBindings().RemoveLibraryGame(appID);
}

export async function selectExecutableFile(): Promise<string> {
  return getBindings().SelectExecutableFile();
}

export async function selectDirectory(): Promise<string> {
  return getBindings().SelectDirectory();
}

export async function pauseAllDownloads(): Promise<void> {
  return getBindings().PauseAllDownloads();
}

export async function resumeAllDownloads(): Promise<void> {
  return getBindings().ResumeAllDownloads();
}

export async function listGameCloudSaves(appID: number): Promise<GameSnapshotsResponse> {
  return getBindings().ListGameCloudSaves(appID);
}

export async function deleteGameCloudSave(appID: number, snapshotID: string): Promise<void> {
  return getBindings().DeleteGameCloudSave(appID, snapshotID);
}

export async function launchGame(appID: number): Promise<void> {
  return getBindings().LaunchGame(appID);
}

export async function backupSaveNow(appID: number): Promise<void> {
  return getBindings().BackupSaveNow(appID);
}

export async function restoreCloudSave(appID: number, snapshotID: string): Promise<void> {
  return getBindings().RestoreCloudSave(appID, snapshotID);
}

export async function getRunningGameAppID(): Promise<number> {
  return getBindings().GetRunningGameAppID();
}

export async function checkSaveConflict(appID: number): Promise<SaveConflict> {
  return getBindings().CheckSaveConflict(appID);
}

export async function resolveGameSaveDir(appID: number): Promise<string> {
  return getBindings().ResolveGameSaveDir(appID);
}

export async function checkLauncherUpdate(): Promise<LauncherUpdate> {
  return getBindings().CheckLauncherUpdate();
}

export async function getPreparedUpdate(): Promise<PreparedUpdate | null> {
  const bindings = getBindings();
  if (typeof bindings.GetPreparedUpdate !== "function") {
    return null;
  }
  return bindings.GetPreparedUpdate();
}

export async function applyPreparedUpdate(): Promise<void> {
  return getBindings().ApplyPreparedUpdate();
}

// --- Eventos (downloads) — sempre via useEffect com cleanup (EventsOff) ---
export const DOWNLOADS_PROGRESS_EVENT = "downloads:progress";
export const DOWNLOADS_COMPLETED_EVENT = "downloads:completed";
export const DOWNLOADS_UPDATED_EVENT = "downloads:updated";

function onWailsEvent(eventName: string, callback: (data: unknown) => void): () => void {
  const wailsWindow = window as unknown as MeshWindow;
  if (!wailsWindow.runtime) return () => undefined;
  wailsWindow.runtime.EventsOn(eventName, callback);
  return () => {
    wailsWindow.runtime?.EventsOff(eventName);
  };
}

/** Inscreve em `downloads:progress` (payload: DownloadProgress[]). Retorna a função de cleanup. */
export function onDownloadsProgress(callback: (progress: DownloadProgress[]) => void): () => void {
  return onWailsEvent(DOWNLOADS_PROGRESS_EVENT, (data) => {
    callback(data as DownloadProgress[]);
  });
}

/** Inscreve em `downloads:updated` (payload: DownloadProgress). Retorna a função de cleanup. */
export function onDownloadsUpdated(callback: (progress: DownloadProgress) => void): () => void {
  return onWailsEvent(DOWNLOADS_UPDATED_EVENT, (data) => {
    callback(data as DownloadProgress);
  });
}

export const GAMES_STATE_EVENT = "games:state";
export const SAVES_SYNCED_EVENT = "saves:synced";

/** Inscreve em `games:state` (payload: GameStateEvent). Retorna a função de cleanup. */
export function onGamesState(callback: (event: GameStateEvent) => void): () => void {
  return onWailsEvent(GAMES_STATE_EVENT, (data) => {
    callback(data as GameStateEvent);
  });
}

/** Inscreve em `saves:synced` (payload: SaveSyncEvent). Retorna a função de cleanup. */
export function onSavesSynced(callback: (event: SaveSyncEvent) => void): () => void {
  return onWailsEvent(SAVES_SYNCED_EVENT, (data) => {
    callback(data as SaveSyncEvent);
  });
}

/** Inscreve em `downloads:completed` (payload: DownloadProgress). Retorna a função de cleanup. */
export function onDownloadsCompleted(callback: (progress: DownloadProgress) => void): () => void {
  return onWailsEvent(DOWNLOADS_COMPLETED_EVENT, (data) => {
    callback(data as DownloadProgress);
  });
}

// --- Eventos de sincronização de fontes e de sessão ---
// ATENÇÃO: o cleanup via EventsOff remove TODOS os listeners do nome do
// evento. Por isso quem assina é o App (shell persistente) — componentes de
// tela recebem o estado por props e não assinam estes eventos.
export const SOURCES_SYNC_STARTED_EVENT = "sources:sync-started";
export const SOURCES_SYNC_PROGRESS_EVENT = "sources:sync-progress";
export const SOURCES_SYNC_FINISHED_EVENT = "sources:sync-finished";
export const SOURCES_CHANGED_EVENT = "sources:changed";
export const AUTH_SESSION_EXPIRED_EVENT = "auth:session-expired";

export function onSourcesChanged(callback: () => void): () => void {
  return onWailsEvent(SOURCES_CHANGED_EVENT, () => callback());
}

export function onSourcesSyncStarted(callback: (event: SyncEvent) => void): () => void {
  return onWailsEvent(SOURCES_SYNC_STARTED_EVENT, (data) => callback(data as SyncEvent));
}

export function onSourcesSyncProgress(callback: (event: SyncEvent) => void): () => void {
  return onWailsEvent(SOURCES_SYNC_PROGRESS_EVENT, (data) => callback(data as SyncEvent));
}

export function onSourcesSyncFinished(callback: (event: SyncEvent) => void): () => void {
  return onWailsEvent(SOURCES_SYNC_FINISHED_EVENT, (data) => callback(data as SyncEvent));
}

export const CATALOG_SYNC_STARTED_EVENT = "catalog:sync-started";
export const CATALOG_SYNC_FINISHED_EVENT = "catalog:sync-finished";
export const UPDATER_READY_EVENT = "updater:ready";

export function onUpdaterReady(callback: (update: PreparedUpdate) => void): () => void {
  return onWailsEvent(UPDATER_READY_EVENT, (data) => {
    if (data && typeof data === "object") {
      callback(data as PreparedUpdate);
    }
  });
}

export function onCatalogSyncStarted(callback: (event: CatalogSyncEvent) => void): () => void {
  return onWailsEvent(CATALOG_SYNC_STARTED_EVENT, (data) => callback(data as CatalogSyncEvent));
}

export function onCatalogSyncFinished(callback: (event: CatalogSyncEvent) => void): () => void {
  return onWailsEvent(CATALOG_SYNC_FINISHED_EVENT, (data) => callback(data as CatalogSyncEvent));
}

/** Sessão expirada/revogada (401/403 no refresh): voltar ao login. */
export function onAuthSessionExpired(callback: (message: string) => void): () => void {
  return onWailsEvent(AUTH_SESSION_EXPIRED_EVENT, (data) => {
    if (typeof data === "string" && data !== "") {
      callback(data);
    } else if (data !== null && typeof data === "object" && "message" in data) {
      const message = (data as { message?: unknown }).message;
      callback(typeof message === "string" && message !== "" ? message : "Sua sessão expirou. Faça login novamente.");
    } else {
      callback("Sua sessão expirou. Faça login novamente.");
    }
  });
}
