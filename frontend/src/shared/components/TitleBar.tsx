import type { CSSProperties } from "react";
import { ArrowDown, Minus, Square, X } from "lucide-react";
import { MeshLogo } from "./Logo";
import {
  hideToTray,
  windowMinimize,
  windowToggleMaximize,
  type ServerHealth,
} from "../wails";
import { formatSpeed } from "../utils/format";

const dragRegion: CSSProperties = { ["--wails-draggable" as string]: "drag" } as CSSProperties;
const noDragRegion: CSSProperties = {
  ["--wails-draggable" as string]: "no-drag",
} as CSSProperties;

interface TitleBarProps {
  health: ServerHealth | null;
  healthError: string | null;
  downloadSpeedBPS: number;
}

/**
 * Barra de título frameless (36px): área arrastável, logo, status do
 * servidor em tempo real, velocidade agregada e controles de janela.
 */
export function TitleBar({ health, healthError, downloadSpeedBPS }: TitleBarProps) {
  const online = health?.status === "ok";
  const statusText = healthError
    ? "Servidor offline"
    : online
      ? `Servidor conectado • ${health.database}`
      : "Verificando servidor…";

  return (
    <header
      className="flex h-9 shrink-0 select-none items-center justify-between gap-gutter-lg border-b border-mesh-border bg-surface px-gutter-md"
      style={dragRegion}
    >
      <div className="flex min-w-0 items-center gap-gutter-sm">
        <MeshLogo size={22} />
        <span className="text-title-md font-bold tracking-widest text-on-surface">MESH</span>
        <span
          className="ml-gutter-md hidden items-center gap-gutter-xs rounded-sm border border-mesh-border bg-surface-variant px-2 py-0.5 md:inline-flex"
          title={healthError ?? undefined}
        >
          <span
            className={`h-1.5 w-1.5 rounded-full ${online ? "bg-success" : "bg-warning"}`}
            aria-hidden="true"
          />
          <span className="truncate text-label-sm text-on-surface-variant">{statusText}</span>
        </span>
      </div>

      <div className="flex items-center gap-gutter-md" style={noDragRegion}>
        {downloadSpeedBPS > 0 && (
          <span className="hidden items-center gap-1 rounded-sm border border-mesh-border bg-surface-variant px-2 py-0.5 font-mono text-mono-sm text-secondary-soft tabular-nums sm:inline-flex">
            <ArrowDown size={12} aria-hidden="true" />
            {formatSpeed(downloadSpeedBPS)}
          </span>
        )}
        <button
          type="button"
          aria-label="Minimizar"
          title="Minimizar"
          onClick={() => void windowMinimize().catch(() => undefined)}
          className="inline-flex h-7 w-9 items-center justify-center rounded-sm text-on-surface-variant transition-colors hover:bg-surface-variant hover:text-on-surface"
        >
          <Minus size={14} />
        </button>
        <button
          type="button"
          aria-label="Maximizar / restaurar"
          title="Maximizar / restaurar"
          onClick={() => void windowToggleMaximize().catch(() => undefined)}
          className="inline-flex h-7 w-9 items-center justify-center rounded-sm text-on-surface-variant transition-colors hover:bg-surface-variant hover:text-on-surface"
        >
          <Square size={12} />
        </button>
        <button
          type="button"
          aria-label="Esconder na bandeja"
          title="Esconder na bandeja"
          onClick={() => void hideToTray().catch(() => undefined)}
          className="inline-flex h-7 w-9 items-center justify-center rounded-sm text-on-surface-variant transition-colors hover:bg-error/20 hover:text-error"
        >
          <X size={15} />
        </button>
      </div>
    </header>
  );
}
