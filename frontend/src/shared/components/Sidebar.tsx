import type { ReactNode } from "react";
import { Compass, Download, Gamepad2, Network, RefreshCw, RotateCw, Settings, UserRound } from "lucide-react";
import { MeshLogo } from "./Logo";
import { formatSpeed } from "../utils/format";
import type { PreparedUpdate, SyncStatus, User } from "../wails";

export type ViewName = "explore" | "library" | "downloads" | "sources" | "settings";

interface SidebarProps {
  view: ViewName;
  onNavigate: (view: ViewName) => void;
  activeDownloads: number;
  aggregateSpeedBPS?: number;
  aggregateProgressPercent?: number;
  user: User | null;
  syncStatus?: SyncStatus | null;
  catalogSyncing?: boolean;
  preparedUpdate?: PreparedUpdate | null;
  applyingUpdate?: boolean;
  applyUpdateError?: string | null;
  onApplyUpdate?: () => void;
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
  pulsing?: boolean;
  sublabel?: string;
  progressPercent?: number;
}

function NavItem({ active, onClick, icon, label, badge, pulsing, sublabel, progressPercent }: NavItemProps) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-current={active ? "page" : undefined}
      className={`relative flex w-full flex-col overflow-hidden rounded-control px-gutter-md py-2.5 text-left transition-colors duration-150 active:scale-[0.98] ${
        active
          ? "border border-primary-glow/40 bg-primary/20 text-on-surface"
          : "border border-transparent text-on-surface-variant hover:bg-surface-variant hover:text-on-surface"
      }`}
    >
      <div className="flex w-full items-center justify-between gap-2">
        <span className="flex items-center gap-gutter-md">
          <span className={`relative ${active ? "text-secondary-soft" : ""}`}>
            {icon}
            {pulsing && (
              <span
                aria-hidden="true"
                className="absolute -top-0.5 -right-0.5 h-2 w-2 animate-pulse rounded-full bg-success ring-2 ring-surface"
              />
            )}
          </span>
          <span className="text-label-lg font-semibold">{label}</span>
        </span>
        {badge !== undefined && badge > 0 && (
          <span className="inline-flex h-5 min-w-5 items-center justify-center rounded-full border border-primary-glow/40 bg-primary px-1.5 font-mono text-mono-sm text-on-primary tabular-nums">
            {badge}
          </span>
        )}
      </div>
      {sublabel && (
        <span className="mt-1 pl-8 font-mono text-[11px] leading-none text-secondary-soft tabular-nums">
          {sublabel}
        </span>
      )}
      {progressPercent !== undefined && progressPercent > 0 && (
        <span
          aria-hidden="true"
          className="absolute right-0 bottom-0 left-0 h-0.5 bg-surface-elevated"
        >
          <span
            className="block h-full bg-primary-glow transition-all duration-300"
            style={{ width: `${Math.min(100, Math.max(2, progressPercent))}%` }}
          />
        </span>
      )}
    </button>
  );
}

/** Sidebar persistente (220px, #11111A) com navegação e conta resumida. */
export function Sidebar({
  view,
  onNavigate,
  activeDownloads,
  aggregateSpeedBPS = 0,
  aggregateProgressPercent = 0,
  user,
  syncStatus,
  catalogSyncing,
  preparedUpdate,
  applyingUpdate = false,
  applyUpdateError,
  onApplyUpdate,
}: SidebarProps) {
  const downloadSublabel =
    activeDownloads > 0
      ? aggregateSpeedBPS > 0
        ? `${formatSpeed(aggregateSpeedBPS)}${aggregateProgressPercent > 0 ? ` • ${aggregateProgressPercent}%` : ""}`
        : aggregateProgressPercent > 0
          ? `${aggregateProgressPercent}% concluído`
          : "Transferência ativa"
      : undefined;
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
            pulsing={activeDownloads > 0}
            sublabel={downloadSublabel}
            progressPercent={activeDownloads > 0 ? aggregateProgressPercent : 0}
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
        {preparedUpdate && (
          <div
            role="status"
            className="flex flex-col gap-1.5 rounded-control border border-primary-glow/40 bg-primary/15 p-2.5"
          >
            <p className="text-label-sm font-semibold text-on-surface">
              Nova versão {preparedUpdate.tag || `v${preparedUpdate.version}`} pronta
            </p>
            <p className="text-[11px] leading-snug text-on-surface-variant">
              Instalador baixado e verificado. Reinicie para aplicar.
            </p>
            {applyUpdateError && (
              <p className="text-[11px] leading-snug text-error">{applyUpdateError}</p>
            )}
            <button
              type="button"
              disabled={applyingUpdate}
              onClick={onApplyUpdate}
              className="mt-0.5 inline-flex items-center justify-center gap-1.5 rounded-sm border border-primary-glow/50 bg-primary px-2.5 py-1.5 text-label-sm font-semibold text-on-primary transition-colors hover:bg-primary-glow disabled:opacity-60"
            >
              <RotateCw size={13} className={applyingUpdate ? "animate-spin" : undefined} aria-hidden="true" />
              {applyingUpdate ? "Reiniciando…" : "Reiniciar agora"}
            </button>
          </div>
        )}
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
