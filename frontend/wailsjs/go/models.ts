export namespace config {
	
	export class Config {
	    server_url: string;
	    default_download_dir: string;
	    max_connections_per_torrent: number;
	    download_limit_kbps: number;
	    upload_limit_kbps: number;
	    seed_after_complete: boolean;
	    unload_ui_on_tray: boolean;
	    access_token: string;
	    refresh_token: string;
	
	    static createFrom(source: any = {}) {
	        return new Config(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.server_url = source["server_url"];
	        this.default_download_dir = source["default_download_dir"];
	        this.max_connections_per_torrent = source["max_connections_per_torrent"];
	        this.download_limit_kbps = source["download_limit_kbps"];
	        this.upload_limit_kbps = source["upload_limit_kbps"];
	        this.seed_after_complete = source["seed_after_complete"];
	        this.unload_ui_on_tray = source["unload_ui_on_tray"];
	        this.access_token = source["access_token"];
	        this.refresh_token = source["refresh_token"];
	    }
	}

}

export namespace downloader {
	
	export class DownloadProgress {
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
	    has_metadata: boolean;
	    error_message?: string;
	    protocol: string;
	    hoster_label?: string;
	    filename?: string;
	    source_url?: string;
	    eta_seconds: number;
	
	    static createFrom(source: any = {}) {
	        return new DownloadProgress(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.infohash = source["infohash"];
	        this.steam_app_id = source["steam_app_id"];
	        this.title = source["title"];
	        this.status = source["status"];
	        this.progress_percent = source["progress_percent"];
	        this.downloaded_bytes = source["downloaded_bytes"];
	        this.total_bytes = source["total_bytes"];
	        this.download_speed_bps = source["download_speed_bps"];
	        this.upload_speed_bps = source["upload_speed_bps"];
	        this.peers_connected = source["peers_connected"];
	        this.save_dir = source["save_dir"];
	        this.has_metadata = source["has_metadata"];
	        this.error_message = source["error_message"];
	        this.protocol = source["protocol"];
	        this.hoster_label = source["hoster_label"];
	        this.filename = source["filename"];
	        this.source_url = source["source_url"];
	        this.eta_seconds = source["eta_seconds"];
	    }
	}

}

export namespace main {
	
	export class CatalogGameDetail {
	    steam_app_id: number;
	    // Go type: repository
	    catalog?: any;
	    normalized_title?: string;
	    options: repository.SourceItem[];
	    taxonomies?: Record<string, sources.OptionTaxonomy>;
	
	    static createFrom(source: any = {}) {
	        return new CatalogGameDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.steam_app_id = source["steam_app_id"];
	        this.catalog = this.convertValues(source["catalog"], null);
	        this.normalized_title = source["normalized_title"];
	        this.options = this.convertValues(source["options"], repository.SourceItem);
	        this.taxonomies = this.convertValues(source["taxonomies"], sources.OptionTaxonomy, true);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LauncherUpdate {
	    available: boolean;
	    current_version: string;
	    latest_version: string;
	    tag: string;
	    url?: string;
	    changelog?: serverclient.ChangelogEntry[];
	
	    static createFrom(source: any = {}) {
	        return new LauncherUpdate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.current_version = source["current_version"];
	        this.latest_version = source["latest_version"];
	        this.tag = source["tag"];
	        this.url = source["url"];
	        this.changelog = this.convertValues(source["changelog"], serverclient.ChangelogEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LocalToggleChange {
	    id: string;
	    enabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LocalToggleChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.enabled = source["enabled"];
	    }
	}
	export class MirrorToggleChange {
	    slug: string;
	    name: string;
	    mirror_url: string;
	    enabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MirrorToggleChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.slug = source["slug"];
	        this.name = source["name"];
	        this.mirror_url = source["mirror_url"];
	        this.enabled = source["enabled"];
	    }
	}
	export class SaveLibraryGameRequest {
	    steam_app_id: number;
	    title: string;
	    exe_path: string;
	    launch_args: string;
	    custom_save_path: string;
	    auto_cloud_save: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SaveLibraryGameRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.steam_app_id = source["steam_app_id"];
	        this.title = source["title"];
	        this.exe_path = source["exe_path"];
	        this.launch_args = source["launch_args"];
	        this.custom_save_path = source["custom_save_path"];
	        this.auto_cloud_save = source["auto_cloud_save"];
	    }
	}
	export class ServerMirror {
	    id: string;
	    slug: string;
	    name: string;
	    mirror_path: string;
	    mirror_url: string;
	    last_status: string;
	    item_count: number;
	    file_size_bytes: number;
	    last_synced_at?: string;
	    etag: string;
	    enabled: boolean;
	    source_id?: string;
	    local_items_count: number;
	    local_linked_count: number;
	
	    static createFrom(source: any = {}) {
	        return new ServerMirror(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.slug = source["slug"];
	        this.name = source["name"];
	        this.mirror_path = source["mirror_path"];
	        this.mirror_url = source["mirror_url"];
	        this.last_status = source["last_status"];
	        this.item_count = source["item_count"];
	        this.file_size_bytes = source["file_size_bytes"];
	        this.last_synced_at = source["last_synced_at"];
	        this.etag = source["etag"];
	        this.enabled = source["enabled"];
	        this.source_id = source["source_id"];
	        this.local_items_count = source["local_items_count"];
	        this.local_linked_count = source["local_linked_count"];
	    }
	}
	export class SessionStatus {
	    authenticated: boolean;
	    validated: boolean;
	    user?: serverclient.User;
	
	    static createFrom(source: any = {}) {
	        return new SessionStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.authenticated = source["authenticated"];
	        this.validated = source["validated"];
	        this.user = this.convertValues(source["user"], serverclient.User);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class instanceLock {
	
	
	    static createFrom(source: any = {}) {
	        return new instanceLock(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	
	    }
	}

}

export namespace repository {
	
	export class SourceItem {
	    id: number;
	    source_id: string;
	    raw_title: string;
	    normalized_title: string;
	    steam_app_id?: number;
	    uris_json: string;
	    file_size: string;
	    upload_date: string;
	
	    static createFrom(source: any = {}) {
	        return new SourceItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.source_id = source["source_id"];
	        this.raw_title = source["raw_title"];
	        this.normalized_title = source["normalized_title"];
	        this.steam_app_id = source["steam_app_id"];
	        this.uris_json = source["uris_json"];
	        this.file_size = source["file_size"];
	        this.upload_date = source["upload_date"];
	    }
	}
	export class CatalogSearchResult {
	    steam_app_id?: number;
	    normalized_title: string;
	    title: string;
	    cover_url?: string;
	    banner_url?: string;
	    genres?: string[];
	    release_year?: number;
	    repack_count: number;
	    items: SourceItem[];
	
	    static createFrom(source: any = {}) {
	        return new CatalogSearchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.steam_app_id = source["steam_app_id"];
	        this.normalized_title = source["normalized_title"];
	        this.title = source["title"];
	        this.cover_url = source["cover_url"];
	        this.banner_url = source["banner_url"];
	        this.genres = source["genres"];
	        this.release_year = source["release_year"];
	        this.repack_count = source["repack_count"];
	        this.items = this.convertValues(source["items"], SourceItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ExploreGame {
	    steam_app_id: number;
	    name: string;
	    normalized_name: string;
	    cover_url: string;
	    header_url: string;
	    banner_url: string;
	    genres: string[];
	    popularity_score: number;
	    trending_rank: number;
	    release_year?: number;
	    save_paths_win: string[];
	    save_paths_linux: string[];
	    active_sources: number;
	    active_options: number;
	    updated_at: string;
	
	    static createFrom(source: any = {}) {
	        return new ExploreGame(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.steam_app_id = source["steam_app_id"];
	        this.name = source["name"];
	        this.normalized_name = source["normalized_name"];
	        this.cover_url = source["cover_url"];
	        this.header_url = source["header_url"];
	        this.banner_url = source["banner_url"];
	        this.genres = source["genres"];
	        this.popularity_score = source["popularity_score"];
	        this.trending_rank = source["trending_rank"];
	        this.release_year = source["release_year"];
	        this.save_paths_win = source["save_paths_win"];
	        this.save_paths_linux = source["save_paths_linux"];
	        this.active_sources = source["active_sources"];
	        this.active_options = source["active_options"];
	        this.updated_at = source["updated_at"];
	    }
	}
	export class ExplorePage {
	    items: ExploreGame[];
	    total: number;
	    limit: number;
	    offset: number;
	
	    static createFrom(source: any = {}) {
	        return new ExplorePage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], ExploreGame);
	        this.total = source["total"];
	        this.limit = source["limit"];
	        this.offset = source["offset"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ExploreSourceOption {
	    id: string;
	    name: string;
	    slug: string;
	    game_count: number;
	
	    static createFrom(source: any = {}) {
	        return new ExploreSourceOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.slug = source["slug"];
	        this.game_count = source["game_count"];
	    }
	}
	export class LibraryGame {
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
	
	    static createFrom(source: any = {}) {
	        return new LibraryGame(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.steam_app_id = source["steam_app_id"];
	        this.title = source["title"];
	        this.exe_path = source["exe_path"];
	        this.launch_args = source["launch_args"];
	        this.custom_save_path = source["custom_save_path"];
	        this.auto_cloud_save = source["auto_cloud_save"];
	        this.playtime_minutes = source["playtime_minutes"];
	        this.last_played_at = source["last_played_at"];
	        this.last_synced_sha256 = source["last_synced_sha256"];
	        this.updated_at = source["updated_at"];
	    }
	}
	export class Source {
	    id: string;
	    name: string;
	    url: string;
	    enabled: boolean;
	    items_count: number;
	    last_synced_at?: string;
	    last_error?: string;
	    etag: string;
	    last_modified: string;
	    linked_items: number;
	    created_at: string;
	
	    static createFrom(source: any = {}) {
	        return new Source(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.url = source["url"];
	        this.enabled = source["enabled"];
	        this.items_count = source["items_count"];
	        this.last_synced_at = source["last_synced_at"];
	        this.last_error = source["last_error"];
	        this.etag = source["etag"];
	        this.last_modified = source["last_modified"];
	        this.linked_items = source["linked_items"];
	        this.created_at = source["created_at"];
	    }
	}

}

export namespace savesync {
	
	export class ConflictCheck {
	    has_conflict: boolean;
	    reason?: string;
	    cloud_sha256?: string;
	    local_sha256?: string;
	    last_synced_sha256?: string;
	    latest_snapshot_id?: string;
	    latest_note?: string;
	    latest_created_at?: string;
	    save_dir?: string;
	
	    static createFrom(source: any = {}) {
	        return new ConflictCheck(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.has_conflict = source["has_conflict"];
	        this.reason = source["reason"];
	        this.cloud_sha256 = source["cloud_sha256"];
	        this.local_sha256 = source["local_sha256"];
	        this.last_synced_sha256 = source["last_synced_sha256"];
	        this.latest_snapshot_id = source["latest_snapshot_id"];
	        this.latest_note = source["latest_note"];
	        this.latest_created_at = source["latest_created_at"];
	        this.save_dir = source["save_dir"];
	    }
	}

}

export namespace serverclient {
	
	export class User {
	    id: string;
	    username: string;
	    email: string;
	    // Go type: time
	    created_at: any;
	
	    static createFrom(source: any = {}) {
	        return new User(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.username = source["username"];
	        this.email = source["email"];
	        this.created_at = this.convertValues(source["created_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AuthResponse {
	    access_token: string;
	    refresh_token: string;
	    expires_in: number;
	    user?: User;
	
	    static createFrom(source: any = {}) {
	        return new AuthResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.access_token = source["access_token"];
	        this.refresh_token = source["refresh_token"];
	        this.expires_in = source["expires_in"];
	        this.user = this.convertValues(source["user"], User);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ChangelogEntry {
	    type: string;
	    description: string;
	
	    static createFrom(source: any = {}) {
	        return new ChangelogEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.type = source["type"];
	        this.description = source["description"];
	    }
	}
	export class SaveSnapshot {
	    id: string;
	    sha256: string;
	    size_bytes: number;
	    note: string;
	    // Go type: time
	    created_at: any;
	
	    static createFrom(source: any = {}) {
	        return new SaveSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.sha256 = source["sha256"];
	        this.size_bytes = source["size_bytes"];
	        this.note = source["note"];
	        this.created_at = this.convertValues(source["created_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class GameSnapshotsResponse {
	    steam_app_id: number;
	    save_paths_win: string[];
	    snapshots: SaveSnapshot[];
	
	    static createFrom(source: any = {}) {
	        return new GameSnapshotsResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.steam_app_id = source["steam_app_id"];
	        this.save_paths_win = source["save_paths_win"];
	        this.snapshots = this.convertValues(source["snapshots"], SaveSnapshot);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class GameSummary {
	    steam_app_id: number;
	    title: string;
	    slug: string;
	    cover_url: string;
	    genres: string[];
	    release_year?: number;
	
	    static createFrom(source: any = {}) {
	        return new GameSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.steam_app_id = source["steam_app_id"];
	        this.title = source["title"];
	        this.slug = source["slug"];
	        this.cover_url = source["cover_url"];
	        this.genres = source["genres"];
	        this.release_year = source["release_year"];
	    }
	}
	export class HealthResponse {
	    status: string;
	    database: string;
	    // Go type: time
	    timestamp: any;
	
	    static createFrom(source: any = {}) {
	        return new HealthResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.database = source["database"];
	        this.timestamp = this.convertValues(source["timestamp"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class SearchGamesResponse {
	    items: GameSummary[];
	    total: number;
	    limit: number;
	    offset: number;
	
	    static createFrom(source: any = {}) {
	        return new SearchGamesResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], GameSummary);
	        this.total = source["total"];
	        this.limit = source["limit"];
	        this.offset = source["offset"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace sources {
	
	export class OptionTaxonomy {
	    format?: string;
	    format_note?: string;
	    language_scope?: string;
	    language_note?: string;
	    online: boolean;
	    online_note?: string;
	    hoster_tier?: string;
	    hoster_note?: string;
	    dlc_note?: string;
	    trusted_source: boolean;
	
	    static createFrom(source: any = {}) {
	        return new OptionTaxonomy(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.format = source["format"];
	        this.format_note = source["format_note"];
	        this.language_scope = source["language_scope"];
	        this.language_note = source["language_note"];
	        this.online = source["online"];
	        this.online_note = source["online_note"];
	        this.hoster_tier = source["hoster_tier"];
	        this.hoster_note = source["hoster_note"];
	        this.dlc_note = source["dlc_note"];
	        this.trusted_source = source["trusted_source"];
	    }
	}
	export class SyncResult {
	    source_id: string;
	    items_count: number;
	    cache_hits: number;
	    resolved: number;
	    unresolved: number;
	    resolver_calls: number;
	    synced_at: string;
	    pending_titles: number;
	
	    static createFrom(source: any = {}) {
	        return new SyncResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source_id = source["source_id"];
	        this.items_count = source["items_count"];
	        this.cache_hits = source["cache_hits"];
	        this.resolved = source["resolved"];
	        this.unresolved = source["unresolved"];
	        this.resolver_calls = source["resolver_calls"];
	        this.synced_at = source["synced_at"];
	        this.pending_titles = source["pending_titles"];
	    }
	}
	export class SyncStatus {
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
	
	    static createFrom(source: any = {}) {
	        return new SyncStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.running = source["running"];
	        this.syncing_all = source["syncing_all"];
	        this.current_source_id = source["current_source_id"];
	        this.current_source_name = source["current_source_name"];
	        this.phase = source["phase"];
	        this.completed_sources = source["completed_sources"];
	        this.total_sources = source["total_sources"];
	        this.items_count = source["items_count"];
	        this.resolved = source["resolved"];
	        this.unresolved = source["unresolved"];
	        this.pending_titles = source["pending_titles"];
	        this.resolved_titles = source["resolved_titles"];
	        this.last_error = source["last_error"];
	        this.started_at = source["started_at"];
	        this.finished_at = source["finished_at"];
	    }
	}

}

export namespace updater {
	
	export class PreparedUpdate {
	    version: string;
	    tag: string;
	    file_path: string;
	    sha256: string;
	    mandatory?: boolean;
	    changelog?: serverclient.ChangelogEntry[];
	
	    static createFrom(source: any = {}) {
	        return new PreparedUpdate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.tag = source["tag"];
	        this.file_path = source["file_path"];
	        this.sha256 = source["sha256"];
	        this.mandatory = source["mandatory"];
	        this.changelog = this.convertValues(source["changelog"], serverclient.ChangelogEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

