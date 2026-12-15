import { useCallback, useEffect, useState } from "react";
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  Gauge,
  HardDrive,
  Pause,
  Play,
  Trash2,
  X,
} from "lucide-react";
import {
  listDownloads,
  onDownloadsCompleted,
  onDownloadsProgress,
  onDownloadsUpdated,
  openExternal,
  pauseAllDownloads,
  pauseDownload,
  removeDownload,
  resumeAllDownloads,
  resumeDownload,
  type DownloadProgress,
} from "../../shared/wails";
import { DangerButton, PrimaryButton, SecondaryButton } from "../../shared/components/controls";
import {
  errorMessage,
  formatBytes,
  formatETA,
  formatSpeed,
} from "../../shared/utils/format";

function statusBadge(status: string): { label: string; className: string } {
  switch (status) {
    case "completed":
      return { label: "Concluído", className: "border-success/40 bg-success/10 text-success" };
    case "seeding":
      return { label: "Semeando", className: "border-secondary/40 bg-primary/20 text-secondary-soft" };
    case "paused":
      return { label: "Pausado", className: "border-warning/40 bg-warning/10 text-warning" };
    case "error":
      return { label: "Erro", className: "border-error/40 bg-error/10 text-error" };
    case "queued":
      return { label: "Na fila", className: "border-mesh-border bg-surface text-on-surface-variant" };
    case "resolving":
      return { label: "Resolvendo hoster…", className: "border-secondary/40 bg-primary/20 text-secondary-soft" };
    default:
      return { label: "Baixando", className: "border-secondary/40 bg-primary/20 text-secondary-soft" };
  }
}

export function Downloads() {
  const [list, setList] = useState<DownloadProgress[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [deleteFiles, setDeleteFiles] = useState<Record<string, boolean>>({});
  const [busy, setBusy] = useState<string | null>(null);

  const reload = useCallback(async () => {
    try {
      setList(await listDownloads());
      setError(null);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void reload();
    // Cleanup obrigatório: EventsOff ao desmontar (AGENTS.md §5).
    const offProgress = onDownloadsProgress((progress) => setList(progress));
    const offCompleted = onDownloadsCompleted(() => {
      void reload();
    });
    const offUpdated = onDownloadsUpdated(() => {
      void reload();
    });
    return () => {
      offProgress();
      offCompleted();
      offUpdated();
    };
  }, [reload]);

  const actives = list.filter(
    (item) =>
      item.status === "downloading" ||
      item.status === "seeding" ||
      item.status === "queued" ||
      item.status === "resolving",
  );
  const paused = list.filter((item) => item.status === "paused");
  const completed = list.filter(
    (item) => item.status === "completed" || item.status === "error",
  );
  const totalDown = list.reduce(
    (acc, item) => acc + (item.status === "downloading" ? item.download_speed_bps : 0),
    0,
  );
  const totalUp = list.reduce(
    (acc, item) =>
      acc +
      (item.status === "downloading" || item.status === "seeding" ? item.upload_speed_bps : 0),
    0,
  );

  const run = async (infohash: string, action: () => Promise<void>) => {
    setBusy(infohash);
    try {
      await action();
      await reload();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(null);
    }
  };

  const runAll = async (action: () => Promise<void>) => {
    try {
      await action();
      await reload();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  const renderCard = (item: DownloadProgress) => {
    const badge = statusBadge(item.status);
    const isHTTP = item.protocol === "http";
    const isPausedLike = item.status === "paused" || item.status === "queued";
    const percent = Math.min(100, Math.max(0, item.progress_percent));
    const obtainingMetadata =
      !isHTTP && !item.has_metadata && (item.status === "downloading" || item.status === "queued");
    return (
      <article
        key={item.infohash}
        className="rounded-md border border-mesh-border bg-surface p-gutter-lg transition-colors hover:border-primary-glow/60"
      >
        <div className="flex flex-wrap items-start justify-between gap-gutter-md">
          <div className="min-w-0">
            <h2 className="truncate text-title-md font-semibold text-on-surface">{item.title}</h2>
            <p className="mt-0.5 truncate font-mono text-mono-sm text-text-muted" title={item.save_dir}>
              {item.save_dir || "—"}
            </p>
            {isHTTP && item.filename && (
              <p className="mt-0.5 truncate font-mono text-mono-sm text-on-surface-variant" title={item.filename}>
                {item.filename}
              </p>
            )}
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-gutter-sm">
            <span
              className={
                isHTTP
                  ? "rounded-sm border border-secondary/40 bg-primary/20 px-2 py-0.5 text-label-sm font-semibold text-secondary-soft"
                  : "rounded-sm border border-mesh-border bg-surface-variant px-2 py-0.5 text-label-sm font-semibold text-on-surface-variant"
              }
            >
              {isHTTP ? `HTTP • ${item.hoster_label || "Direto"}` : "Torrent"}
            </span>
            <span className={`rounded-sm border px-2 py-0.5 text-label-sm font-semibold ${badge.className}`}>
              {obtainingMetadata ? "Obtendo metadados..." : badge.label}
            </span>
          </div>
        </div>

        {obtainingMetadata ? (
          <p className="mt-gutter-md flex flex-wrap items-center gap-gutter-xl font-mono text-mono-md text-on-surface-variant tabular-nums">
            <span>Obtendo metadados...</span>
            <span>{item.peers_connected} peers</span>
          </p>
        ) : isHTTP ? (
          <div className="mt-gutter-md flex flex-wrap gap-gutter-xl font-mono text-mono-md text-on-surface-variant tabular-nums">
            <span className="text-secondary-soft">{formatSpeed(item.download_speed_bps)}</span>
            <span>{item.hoster_label || "HTTP Direto"}</span>
            <span>ETA {formatETA(item.eta_seconds)}</span>
          </div>
        ) : (
          <div className="mt-gutter-md flex flex-wrap gap-gutter-xl font-mono text-mono-md text-on-surface-variant tabular-nums">
            <span className="text-secondary-soft">{formatSpeed(item.download_speed_bps)}</span>
            <span>{item.peers_connected} peers</span>
            <span>ETA {formatETA(item.eta_seconds)}</span>
          </div>
        )}

        {item.error_message && (
          <>
            <p className="mt-gutter-md flex items-start gap-gutter-sm rounded-control border border-error/40 bg-error/10 px-gutter-md py-gutter-sm text-body-sm text-error">
              <AlertTriangle size={15} className="mt-0.5 shrink-0" />
              <span className="min-w-0 break-all">{item.error_message}</span>
            </p>
            {isHTTP && item.status === "error" && item.source_url && (
              <div className="mt-gutter-sm">
                <SecondaryButton
                  className="px-gutter-md py-1.5"
                  disabled={busy === item.infohash}
                  onClick={() => void run(item.infohash, async () => openExternal(item.source_url ?? ""))}
                >
                  Abrir no Navegador
                </SecondaryButton>
              </div>
            )}
          </>
        )}

        <div
          className="mt-gutter-md h-2 overflow-hidden rounded-full bg-surface-variant"
          role="progressbar"
          aria-valuenow={Math.round(percent)}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-label={`Progresso de ${item.title}`}
        >
          <div
            className="h-full rounded-full bg-primary-glow transition-[width] duration-300 ease-out"
            style={{ width: `${percent}%` }}
          />
        </div>
        {obtainingMetadata ? (
          <p className="mt-gutter-xs font-mono text-mono-sm text-on-surface-variant tabular-nums">
            Tamanho desconhecido até os metadados chegarem
          </p>
        ) : (
          <div className="mt-gutter-xs flex items-center justify-between font-mono text-mono-sm text-on-surface-variant tabular-nums">
            <span>
              {formatBytes(item.downloaded_bytes)} / {item.total_bytes > 0 ? formatBytes(item.total_bytes) : "…"}
            </span>
            <span className="text-secondary-soft">{percent.toFixed(1)}%</span>
          </div>
        )}

        <div className="mt-gutter-md flex flex-wrap items-center justify-between gap-gutter-md">
          <label className="flex cursor-pointer items-center gap-gutter-sm text-body-sm text-on-surface-variant">
            <input
              type="checkbox"
              checked={deleteFiles[item.infohash] ?? false}
              onChange={(event) =>
                setDeleteFiles((prev) => ({ ...prev, [item.infohash]: event.target.checked }))
              }
              className="h-4 w-4 rounded-sm border-mesh-border bg-surface accent-primary"
            />
            Excluir arquivos do disco ao remover
          </label>
          <div className="flex gap-gutter-sm">
            {isPausedLike ? (
              <PrimaryButton
                className="px-gutter-md py-1.5"
                disabled={busy === item.infohash}
                onClick={() => void run(item.infohash, () => resumeDownload(item.infohash))}
              >
                <Play size={15} /> Retomar
              </PrimaryButton>
            ) : (
              <SecondaryButton
                className="px-gutter-md py-1.5"
                disabled={busy === item.infohash || item.status === "completed"}
                onClick={() => void run(item.infohash, () => pauseDownload(item.infohash))}
              >
                <Pause size={15} /> Pausar
              </SecondaryButton>
            )}
            <DangerButton
              disabled={busy === item.infohash}
              onClick={() =>
                void run(item.infohash, () =>
                  removeDownload(item.infohash, deleteFiles[item.infohash] ?? false),
                )
              }
            >
              <Trash2 size={15} /> Remover
            </DangerButton>
          </div>
        </div>
      </article>
    );
  };

  return (
    <div className="flex flex-col gap-gutter-2xl">
      <div className="flex flex-wrap items-end justify-between gap-gutter-lg">
        <div>
          <h1 className="text-headline-lg font-bold text-on-surface">Downloads</h1>
          <p className="mt-1 text-body-md text-on-surface-variant">Downloads via Torrent e HTTP, em tempo real.</p>
        </div>
        <div className="flex gap-gutter-md">
          <SecondaryButton onClick={() => void runAll(pauseAllDownloads)}>
            <Pause size={16} /> Pausar Todos
          </SecondaryButton>
          <PrimaryButton onClick={() => void runAll(resumeAllDownloads)}>
            <Play size={16} /> Retomar Todos
          </PrimaryButton>
        </div>
      </div>

      <section className="grid gap-gutter-xl md:grid-cols-3" aria-label="Resumo de velocidade">
        <div className="rounded-md border border-mesh-border bg-surface p-gutter-lg">
          <p className="flex items-center gap-gutter-sm text-label-sm font-semibold tracking-wider text-text-muted uppercase">
            <ArrowDown size={14} className="text-secondary-soft" /> Velocidade Total de Download
          </p>
          <p className="mt-gutter-sm font-mono text-headline-md font-bold text-on-surface tabular-nums">
            {formatSpeed(totalDown)}
          </p>
          <p className="mt-1 text-body-sm text-on-surface-variant tabular-nums">
            {actives.length} transferências ativas
          </p>
        </div>
        <div className="rounded-md border border-mesh-border bg-surface p-gutter-lg">
          <p className="flex items-center gap-gutter-sm text-label-sm font-semibold tracking-wider text-text-muted uppercase">
            <ArrowUp size={14} className="text-secondary-soft" /> Velocidade de Upload
          </p>
          <p className="mt-gutter-sm font-mono text-headline-md font-bold text-on-surface tabular-nums">
            {formatSpeed(totalUp)}
          </p>
          <p className="mt-1 text-body-sm text-on-surface-variant">
            {list.some((item) => item.status === "seeding") ? "Semeando concluídos" : "Sem semear (padrão)"}
          </p>
        </div>
        <div className="rounded-md border border-mesh-border bg-surface p-gutter-lg">
          <p className="flex items-center gap-gutter-sm text-label-sm font-semibold tracking-wider text-text-muted uppercase">
            <HardDrive size={14} className="text-secondary-soft" /> Fila Persistente
          </p>
          <p className="mt-gutter-sm font-mono text-headline-md font-bold text-on-surface tabular-nums">
            {list.length} downloads
          </p>
          <p className="mt-1 text-body-sm text-on-surface-variant">
            {paused.length} pausados • {completed.length} concluídos
          </p>
        </div>
      </section>

      {error && (
        <p className="flex items-center gap-gutter-sm rounded-control border border-error/40 bg-error/10 px-gutter-lg py-gutter-md text-body-md text-error">
          <X size={16} /> {error}
        </p>
      )}

      {loading ? (
        <p className="py-section text-center text-body-md text-on-surface-variant">Carregando downloads…</p>
      ) : list.length === 0 ? (
        <p className="rounded-md border border-mesh-border bg-surface p-section text-center text-body-md text-on-surface-variant">
          Nenhum download ainda. Abra um jogo em Explorar e escolha uma opção de Torrent ou HTTP.
        </p>
      ) : (
        <>
          <section className="flex flex-col gap-gutter-md" aria-label="Downloads ativos">
            <h2 className="flex items-center gap-gutter-sm text-headline-md font-bold text-on-surface">
              <Gauge size={19} className="text-secondary-soft" /> Downloads Ativos ({actives.length + paused.length})
            </h2>
            {[...actives, ...paused].map(renderCard)}
          </section>

          {completed.length > 0 && (
            <section className="flex flex-col gap-gutter-md" aria-label="Concluídos">
              <h2 className="text-headline-md font-bold text-on-surface">
                Concluídos Recentemente ({completed.length})
              </h2>
              {completed.map(renderCard)}
            </section>
          )}
        </>
      )}
    </div>
  );
}
