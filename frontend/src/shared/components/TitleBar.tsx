import { useEffect, useState, type CSSProperties } from "react";
import { ArrowDown, Download, Minus, Square, X } from "lucide-react";
import { MeshLogo } from "./Logo";
import {
  checkLauncherUpdate,
  hideToTray,
  openExternal,
  windowMinimize,
  windowToggleMaximize,
  type LauncherUpdate,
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
  const [update, setUpdate] = useState<LauncherUpdate | null>(null);

  // Verificação discreta de atualização no startup (GET /releases/latest).
  useEffect(() => {
    let cancelled = false;
    checkLauncherUpdate()
      .then((info) => {
        if (!cancelled && info.available) setUpdate(info);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, []);

  const online = health?.status === "ok";
  // Texto único e limpo (sem o enum cru "connected"/database anexado).
  const statusText = online
    ? "Servidor conectado"
    : healthError
      ? "Servidor desconectado"
      : "Reconectando...";
  const dotClass = online ? "bg-success" : healthError ? "bg-error" : "bg-warning";

  return (
    <header
      className="flex h-9 shrink-0 select-none items-center justify-between gap-gutter-lg border-b border-mesh-border bg-surface px-gutter-md"
      style={dragRegion}
    >
      <div className="flex min-w-0 items-center gap-gutter-sm">
        <MeshLogo size={22} />
        <span className="text-title-md font-bold tracking-widest text-on-surface">MESH</span>
        <span className="ml-gutter-md hidden items-center gap-gutter-xs rounded-sm border border-mesh-border bg-surface-variant px-2 py-0.5 md:inline-flex">
          <span className={`h-1.5 w-1.5 rounded-full ${dotClass}`} aria-hidden="true" />
          <span className="truncate text-label-sm text-on-surface-variant">{statusText}</span>
        </span>
      </div>

      <div className="flex items-center gap-gutter-md" style={noDragRegion}>
        {update && update.latest_version !== "0.0.0" && (
          <button
            type="button"
            title={`Versão ${update.latest_version} disponível${update.tag ? ` (${update.tag})` : ""}`}
            onClick={() => {
              if (update.url) void openExternal(update.url).catch(() => undefined);
            }}
            className="inline-flex items-center gap-1 rounded-sm border border-primary-glow/50 bg-primary/30 px-2 py-0.5 text-label-sm font-semibold text-secondary-soft transition-colors hover:bg-primary/50"
          >
            <Download size={12} aria-hidden="true" />
            Atualização {update.latest_version}
          </button>
        )}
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
