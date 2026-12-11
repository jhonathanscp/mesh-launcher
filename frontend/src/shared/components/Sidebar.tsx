import type { ReactNode } from "react";
import { Compass, Download, Gamepad2, Network, RefreshCw, Settings, UserRound } from "lucide-react";
import { MeshLogo } from "./Logo";
import type { SyncStatus, User } from "../wails";

export type ViewName = "explore" | "library" | "downloads" | "sources" | "settings";

interface SidebarProps {
  view: ViewName;
  onNavigate: (view: ViewName) => void;
  activeDownloads: number;
  user: User | null;
  serverOnline: boolean | null;
  syncStatus?: SyncStatus | null;
  catalogSyncing?: boolean;
}

function syncIndicatorText(status: SyncStatus): string {
  const titlesTotal = status.resolved_titles + status.pending_titles;
  if (titlesTotal > 0) {
    return `Sincronizando: ${status.resolved_titles}/${titlesTotal} títulos…`;
  }
  if (status.syncing_all && status.total_sources > 0) {
    return `Sincronizando ${status.completed_sources}/${status.total_sources}…`;
  }
  if (status.current_source_name) {
    return `Sincronizando ${status.current_source_name}…`;
  }
  return "Sincronizando fontes…";
}

interface NavItemProps {
  active: boolean;
  onClick: () => void;
  icon: ReactNode;
  label: string;
  badge?: number;
}

function NavItem({ active, onClick, icon, label, badge }: NavItemProps) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-current={active ? "page" : undefined}
      className={`flex w-full items-center justify-between rounded-control px-gutter-md py-2.5 text-left transition-colors duration-150 ${
        active
          ? "border border-primary-glow/40 bg-primary/20 text-on-surface"
          : "border border-transparent text-on-surface-variant hover:bg-surface-variant hover:text-on-surface"
      }`}
    >
      <span className="flex items-center gap-gutter-md">
        <span className={active ? "text-secondary-soft" : undefined}>{icon}</span>
        <span className="text-label-lg font-semibold">{label}</span>
      </span>
      {badge !== undefined && badge > 0 && (
        <span className="inline-flex h-5 min-w-5 items-center justify-center rounded-full border border-primary-glow/40 bg-primary px-1.5 font-mono text-mono-sm text-on-primary tabular-nums">
          {badge}
        </span>
      )}
    </button>
  );
}

/** Sidebar persistente (220px, #11111A) com navegação e conta resumida. */
export function Sidebar({ view, onNavigate, activeDownloads, user, serverOnline, syncStatus, catalogSyncing }: SidebarProps) {
  return (
    <aside className="flex w-[220px] shrink-0 flex-col justify-between border-r border-mesh-border bg-surface">
      <div>
        <div className="flex items-center gap-gutter-md px-gutter-lg pt-gutter-xl pb-gutter-lg">
          <MeshLogo size={32} />
          <span className="text-headline-md font-bold tracking-wider text-on-surface">MESH</span>
        </div>

        <nav aria-label="Menu principal" className="mt-2 flex flex-col gap-1 px-gutter-md">
          <NavItem
            active={view === "explore"}
            onClick={() => onNavigate("explore")}
            icon={<Compass size={20} />}
            label="Explorar"
          />
          <NavItem
            active={view === "library"}
            onClick={() => onNavigate("library")}
            icon={<Gamepad2 size={20} />}
            label="Biblioteca"
          />
          <NavItem
            active={view === "downloads"}
            onClick={() => onNavigate("downloads")}
            icon={<Download size={20} />}
            label="Downloads"
            badge={activeDownloads}
          />
          <NavItem
            active={view === "sources"}
            onClick={() => onNavigate("sources")}
            icon={<Network size={20} />}
            label="Fontes"
          />
          {catalogSyncing && !syncStatus?.running && (
            <p className="flex items-center gap-gutter-sm px-gutter-md pt-1 text-body-sm text-on-surface-variant" role="status">
              <RefreshCw size={13} className="shrink-0 animate-spin text-secondary-soft" aria-hidden="true" />
              <span className="truncate">Atualizando catálogo…</span>
            </p>
          )}
          {syncStatus?.running && (
            <p className="flex items-center gap-gutter-sm px-gutter-md pt-1 text-body-sm text-on-surface-variant" role="status">
              <RefreshCw size={13} className="shrink-0 animate-spin text-secondary-soft" aria-hidden="true" />
              <span className="truncate">{syncIndicatorText(syncStatus)}</span>
            </p>
          )}
        </nav>
      </div>

      <div className="flex flex-col gap-gutter-md border-t border-mesh-border p-gutter-md">
        <div className="flex items-center gap-gutter-sm rounded-control border border-mesh-border bg-surface-variant px-gutter-sm py-2">
          <span
            className={`h-2 w-2 shrink-0 rounded-full ${serverOnline ? "bg-success" : "bg-warning"}`}
            aria-hidden="true"
          />
          <span className="truncate text-body-sm text-on-surface-variant">
            {serverOnline === null
              ? "Verificando servidor…"
              : serverOnline
                ? "Servidor Conectado • Cloud Sync"
                : "Servidor offline • modo local"}
          </span>
        </div>

        <div className="flex items-center justify-between gap-gutter-sm px-1">
          <div className="flex min-w-0 items-center gap-gutter-sm">
            <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full border border-mesh-border bg-surface-variant text-secondary-soft">
              <UserRound size={16} aria-hidden="true" />
            </span>
            <div className="min-w-0">
              <p className="truncate text-label-lg font-semibold text-on-surface">
                {user ? user.username : "Não conectado"}
              </p>
              <p className="truncate font-mono text-mono-sm text-on-surface-variant">
                {user ? user.email : "Entrar no Mesh"}
              </p>
            </div>
          </div>
          <button
            type="button"
            aria-label="Configurações"
            title="Configurações"
            onClick={() => onNavigate("settings")}
            className={`inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-control border transition-colors ${
              view === "settings"
                ? "border-primary-glow/40 bg-primary/20 text-secondary-soft"
                : "border-mesh-border bg-surface-variant text-on-surface-variant hover:text-on-surface"
            }`}
          >
            <Settings size={17} />
          </button>
        </div>
      </div>
    </aside>
  );
}
