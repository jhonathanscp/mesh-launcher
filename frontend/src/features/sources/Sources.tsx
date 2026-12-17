import { useCallback, useEffect, useRef, useState } from "react";
import { AlertTriangle, Check, CloudDownload, FileJson2, Link2, Plus, RefreshCw, Trash2 } from "lucide-react";
import {
  addSource,
  applySourceChanges,
  hasWailsBindings,
  importLocalSource,
  listServerMirrors,
  listSources,
  removeSource,
  selectJSONFile,
  syncAllSources,
  syncSource,
  type LocalToggleChange,
  type MirrorToggleChange,
  type ServerMirror,
  type Source,
  type SyncStatus,
} from "../../shared/wails";
import { PrimaryButton, SecondaryButton, Switch, TextField } from "../../shared/components/controls";
import { ConfirmModal } from "../../shared/components/ConfirmModal";
import { errorMessage, formatDateTime } from "../../shared/utils/format";

const numberPtBR = new Intl.NumberFormat("pt-BR");

function deriveName(url: string): string {
  try {
    const parsed = new URL(url);
    return parsed.hostname.replace(/^www\./, "");
  } catch {
    return "Nova fonte";
  }
}

/** Texto/badge do estado do espelho NO SERVIDOR. */
function serverStatusBadge(mirror: ServerMirror): { label: string; className: string } {
  switch (mirror.last_status) {
    case "ok":
      return { label: "Pronta", className: "border-success/40 bg-success/10 text-success" };
    case "error":
      return { label: "Erro na sync do servidor", className: "border-error/40 bg-error/10 text-error" };
    case "queued":
    case "syncing":
      return { label: "Sincronizando no servidor", className: "border-primary-glow/40 bg-primary/20 text-secondary-soft" };
    default:
      return {
        label: "Aguardando 1ª sync no servidor",
        className: "border-warning/40 bg-warning/10 text-warning",
      };
  }
}

function isAlreadyRunningError(err: unknown): boolean {
  return errorMessage(err).includes("já está em andamento");
}

/** Skeleton de card de fonte com a mesma estrutura/altura do card real. */
function SourceCardSkeleton() {
  return (
    <div
      className="flex flex-col gap-gutter-md rounded-md border border-mesh-border bg-surface p-gutter-lg"
      aria-hidden="true"
    >
      <div className="flex items-center justify-between gap-gutter-lg">
        <div className="flex items-center gap-gutter-md">
          <div className="h-5 w-24 rounded-sm bg-surface-elevated animate-shimmer" />
          <div className="h-5 w-44 rounded-sm bg-surface-elevated animate-shimmer" />
        </div>
        <div className="h-6 w-11 rounded-full bg-surface-elevated animate-shimmer" />
      </div>
      <div className="h-4 w-2/3 rounded-sm bg-surface-elevated animate-shimmer" />
    </div>
  );
}

interface SourcesProps {
  /** Estado autoritativo da sincronização (shell/App: eventos + GetSyncStatus). */
  syncStatus?: SyncStatus | null;
  /** Incrementa a cada sources:sync-finished: recarrega listas/contadores na hora. */
  refreshTick?: number;
}

export function Sources({ syncStatus = null, refreshTick = 0 }: SourcesProps) {
  const [sources, setSources] = useState<Source[]>([]);
  const [serverMirrors, setServerMirrors] = useState<ServerMirror[]>([]);
  const [loading, setLoading] = useState(true);
  const [serverLoading, setServerLoading] = useState(true);
  const [serverError, setServerError] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [url, setUrl] = useState("");
  const [adding, setAdding] = useState(false);
  const [importing, setImporting] = useState(false);
  const [syncing, setSyncing] = useState<Record<string, boolean>>({});
  const [syncingAll, setSyncingAll] = useState(false);
  const [applyingPending, setApplyingPending] = useState(false);
  const [pendingMirrors, setPendingMirrors] = useState<Record<string, MirrorToggleChange>>({});
  const [pendingLocals, setPendingLocals] = useState<Record<string, boolean>>({});
  const pendingMirrorsRef = useRef<Record<string, MirrorToggleChange>>({});
  const pendingLocalsRef = useRef<Record<string, boolean>>({});
  const [removeTarget, setRemoveTarget] = useState<Source | null>(null);
  const [removing, setRemoving] = useState(false);

  useEffect(() => {
    pendingMirrorsRef.current = pendingMirrors;
  }, [pendingMirrors]);

  useEffect(() => {
    pendingLocalsRef.current = pendingLocals;
  }, [pendingLocals]);

  const load = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    try {
      setSources(await listSources());
      setError(null);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      if (!silent) setLoading(false);
    }
  }, []);

  const loadServerMirrors = useCallback(async (silent = false) => {
    if (!silent) setServerLoading(true);
    try {
      setServerMirrors(await listServerMirrors());
      setServerError(null);
    } catch (err) {
      setServerError(errorMessage(err));
    } finally {
      if (!silent) setServerLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
    void loadServerMirrors();
  }, [load, loadServerMirrors]);

  // Cada fonte terminada (sucesso ou erro) recarrega contadores e listas
  // silenciosamente — sem substituir cards por skeletons nem piscar a tela.
  useEffect(() => {
    if (refreshTick > 0) {
      void load(true);
      void loadServerMirrors(true);
    }
  }, [refreshTick, load, loadServerMirrors]);

  // Ao sair da aba Fontes com toggles pendentes, aplica em lote em background.
  useEffect(() => {
    return () => {
      if (!hasWailsBindings()) return;
      const mirrors = Object.values(pendingMirrorsRef.current);
      const locals: LocalToggleChange[] = Object.entries(pendingLocalsRef.current).map(([id, enabled]) => ({
        id,
        enabled,
      }));
      if (mirrors.length === 0 && locals.length === 0) return;
      void applySourceChanges(mirrors, locals).catch(() => undefined);
    };
  }, []);

  // Fontes do próprio servidor aparecem SOMENTE na seção do servidor.
  const serverURLs = new Set(serverMirrors.map((m) => m.mirror_url.replace(/\/$/, "").toLowerCase()));
  const manualSources = sources.filter((s) => !serverURLs.has(s.url.replace(/\/$/, "").toLowerCase()));
  const manualItems = manualSources.reduce((acc, source) => acc + source.items_count, 0);

  const statusRunning = syncStatus?.running ?? false;
  const anySyncing = statusRunning || syncingAll || Object.values(syncing).some(Boolean);
  const isSyncingSource = (id: string) =>
    Boolean(syncing[id]) || (statusRunning && syncStatus?.current_source_id === id);
  const titlesTotal = syncStatus ? syncStatus.resolved_titles + syncStatus.pending_titles : 0;
  const syncAllLabel = statusRunning
    ? titlesTotal > 0
      ? `Sincronizando ${syncStatus?.resolved_titles}/${titlesTotal} títulos…`
      : syncStatus?.syncing_all && (syncStatus.total_sources ?? 0) > 0
        ? `Sincronizando ${syncStatus.completed_sources}/${syncStatus.total_sources}…`
        : "Sincronizando…"
    : syncingAll
      ? "Sincronizando…"
      : "Sincronizar Tudo";

  const handleAdd = async () => {
    const trimmedURL = url.trim();
    if (!trimmedURL) return;
    setAdding(true);
    setError(null);
    setNotice(null);
    try {
      await addSource(name.trim() || deriveName(trimmedURL), trimmedURL);
      setName("");
      setUrl("");
      await load();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setAdding(false);
    }
  };

  const handleImportLocal = async () => {
    setImporting(true);
    setError(null);
    setNotice(null);
    try {
      const path = await selectJSONFile();
      if (!path) return; // diálogo cancelado
      const created = await importLocalSource("", path);
      setNotice(`Fonte local "${created.name}" importada e sincronizada.`);
      await load();
    } catch (err) {
      setError(errorMessage(err));
      await load();
    } finally {
      setImporting(false);
    }
  };

  const handleToggle = (source: Source, enabled: boolean) => {
    setError(null);
    setPendingLocals((prev) => {
      const next = { ...prev };
      if (enabled === source.enabled) {
        delete next[source.id];
      } else {
        next[source.id] = enabled;
      }
      return next;
    });
  };

  const handleServerToggle = (mirror: ServerMirror, enabled: boolean) => {
    setError(null);
    setNotice(null);
    setPendingMirrors((prev) => {
      const next = { ...prev };
      if (enabled === mirror.enabled) {
        delete next[mirror.slug];
      } else {
        next[mirror.slug] = {
          slug: mirror.slug,
          name: mirror.name,
          mirror_url: mirror.mirror_url,
          enabled,
        };
      }
      return next;
    });
  };

  const pendingMirrorsList = Object.values(pendingMirrors);
  const pendingLocalsList: LocalToggleChange[] = Object.entries(pendingLocals).map(([id, enabled]) => ({
    id,
    enabled,
  }));
  const pendingCount = pendingMirrorsList.length + pendingLocalsList.length;

  const handleDiscardPending = () => {
    setPendingMirrors({});
    setPendingLocals({});
  };

  const handleApplyPending = async () => {
    if (pendingCount === 0) return;
    setApplyingPending(true);
    setError(null);
    setNotice(null);
    try {
      await applySourceChanges(pendingMirrorsList, pendingLocalsList);
      const activatingCount =
        pendingMirrorsList.filter((m) => m.enabled).length +
        pendingLocalsList.filter((l) => l.enabled).length;
      setPendingMirrors({});
      setPendingLocals({});
      await load(true);
      await loadServerMirrors(true);
      setNotice(
        activatingCount > 0
          ? "Alterações aplicadas — fontes ativadas sincronizando em segundo plano."
          : "Alterações de fontes aplicadas.",
      );
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setApplyingPending(false);
    }
  };

  const handleSync = async (source: Source) => {
    setSyncing((prev) => ({ ...prev, [source.id]: true }));
    setNotice(null);
    setError(null);
    try {
      const result = await syncSource(source.id);
      setNotice(
        `Fonte "${source.name}" sincronizada: ${result.items_count} itens, ${result.resolved} títulos vinculados ao catálogo local.`,
      );
    } catch (err) {
      if (isAlreadyRunningError(err)) {
        setNotice("Já existe uma sincronização em andamento — acompanhe o progresso na tela.");
      } else {
        setError(errorMessage(err));
      }
    } finally {
      setSyncing((prev) => ({ ...prev, [source.id]: false }));
      await load(true);
    }
  };

  const handleSyncAll = async () => {
    setSyncingAll(true);
    setNotice(null);
    setError(null);
    try {
      const results = await syncAllSources();
      const total = results.reduce((acc, item) => acc + item.items_count, 0);
      setNotice(`${results.length} fontes sincronizadas (${numberPtBR.format(total)} itens no total).`);
    } catch (err) {
      if (isAlreadyRunningError(err)) {
        setNotice("Sincronização já em andamento — o progresso é exibido em tempo real.");
      } else {
        setError(errorMessage(err));
      }
    } finally {
      setSyncingAll(false);
      await load(true);
      await loadServerMirrors(true);
    }
  };

  const handleRemoveConfirmed = async () => {
    if (!removeTarget) return;
    setRemoving(true);
    try {
      await removeSource(removeTarget.id);
      setRemoveTarget(null);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setRemoving(false);
    }
  };

  return (
    <div className="flex flex-col gap-gutter-2xl">
      <div className="flex flex-wrap items-end justify-between gap-gutter-lg">
        <div>
          <h1 className="text-headline-lg font-bold text-on-surface">Fontes JSON Hydra</h1>
          <p className="mt-1 text-body-md text-on-surface-variant">
            URLs de fontes e magnets nunca saem desta máquina — só títulos sanitizados vão ao servidor.
          </p>
        </div>
        <PrimaryButton disabled={anySyncing} onClick={() => void handleSyncAll()}>
          <RefreshCw size={16} className={anySyncing ? "animate-spin" : undefined} />
          {syncAllLabel}
        </PrimaryButton>
      </div>

      {statusRunning && titlesTotal > 0 && syncStatus && (
        <div
          className="h-1 overflow-hidden rounded-full bg-surface-variant"
          role="progressbar"
          aria-valuemin={0}
          aria-valuemax={titlesTotal}
          aria-valuenow={syncStatus.resolved_titles}
          aria-label="Progresso da sincronização"
        >
          <div
            className="h-full rounded-full bg-primary-glow transition-all duration-300 ease-out"
            style={{ width: `${Math.min(100, (syncStatus.resolved_titles / titlesTotal) * 100)}%` }}
          />
        </div>
      )}

      {notice && (
        <p className="rounded-control border border-success/40 bg-success/10 px-gutter-lg py-gutter-md text-body-md text-success">
          {notice}
        </p>
      )}
      {error && (
        <p className="rounded-control border border-error/40 bg-error/10 px-gutter-lg py-gutter-md text-body-md text-error">
          {error}
        </p>
      )}

      <section className="flex flex-col gap-gutter-md" aria-label="Fontes disponíveis no servidor">
        <div className="flex flex-wrap items-baseline justify-between gap-gutter-md">
          <h2 className="flex items-center gap-gutter-sm text-headline-md font-bold text-on-surface">
            <CloudDownload size={19} className="text-secondary-soft" />
            Fontes Disponíveis no Servidor ({serverMirrors.length})
          </h2>
          <p className="text-body-sm text-on-surface-variant">
            Ative ou desative com um toque — a sincronização roda em segundo plano.
          </p>
        </div>

        {serverLoading ? (
          <div className="flex flex-col gap-gutter-md" aria-label="Carregando fontes do servidor">
            <SourceCardSkeleton />
            <SourceCardSkeleton />
          </div>
        ) : serverError ? (
          <div className="flex flex-col items-center gap-gutter-md rounded-md border border-mesh-border bg-surface p-section text-center">
            <p className="text-body-md text-error">Não foi possível carregar as fontes do servidor: {serverError}</p>
            <SecondaryButton onClick={() => void loadServerMirrors()}>
              <RefreshCw size={14} /> Tentar novamente
            </SecondaryButton>
          </div>
        ) : serverMirrors.length === 0 ? (
          <p className="rounded-md border border-mesh-border bg-surface p-section text-center text-body-md text-on-surface-variant">
            Nenhuma fonte disponível no servidor no momento.
          </p>
        ) : (
          serverMirrors.map((mirror, index) => {
            const badge = serverStatusBadge(mirror);
            const effectiveEnabled = pendingMirrors[mirror.slug]?.enabled ?? mirror.enabled;
            const isDirty = Object.prototype.hasOwnProperty.call(pendingMirrors, mirror.slug);
            const mirrorSyncing = Boolean(mirror.source_id) && isSyncingSource(mirror.source_id ?? "");
            return (
              <article
                key={mirror.slug}
                style={{ animationDelay: `${Math.min(index * 35, 240)}ms` }}
                className={`animate-card-enter flex flex-col gap-gutter-md rounded-md border bg-surface p-gutter-lg transition-colors hover:border-primary-glow/60 ${
                  isDirty ? "border-secondary/60" : "border-mesh-border"
                }`}
              >
                <div className="flex flex-wrap items-center justify-between gap-gutter-lg">
                  <div className="flex min-w-0 flex-wrap items-center gap-gutter-md">
                    <span
                      className={`rounded-sm border px-2 py-0.5 text-label-sm font-semibold ${badge.className} ${mirrorSyncing ? "animate-pulse" : ""}`}
                    >
                      {badge.label}
                    </span>
                    <h3 className="truncate text-title-md font-semibold text-on-surface">{mirror.name}</h3>
                    {isDirty && (
                      <span className="rounded-sm border border-secondary/40 bg-primary/20 px-2 py-0.5 text-label-sm font-semibold text-secondary-soft">
                        Pendente
                      </span>
                    )}
                  </div>
                  <Switch
                    checked={effectiveEnabled}
                    disabled={applyingPending}
                    onChange={(checked) => handleServerToggle(mirror, checked)}
                    label={effectiveEnabled ? `Desativar fonte ${mirror.name}` : `Ativar fonte ${mirror.name}`}
                  />
                </div>
                <p className="text-body-sm text-on-surface-variant tabular-nums">
                  <span className="font-mono text-mono-md text-on-surface">
                    {numberPtBR.format(mirror.item_count)} jogos
                  </span>{" "}
                  no servidor •{" "}
                  {mirror.last_synced_at
                    ? `Atualizado em ${formatDateTime(mirror.last_synced_at)}`
                    : "Nunca atualizada no servidor"}
                  {mirror.source_id
                    ? ` • ${numberPtBR.format(mirror.local_linked_count)} vinculados de ${numberPtBR.format(mirror.local_items_count)} itens neste aparelho`
                    : ""}
                </p>
              </article>
            );
          })
        )}
      </section>

      <section className="rounded-md border border-mesh-border bg-surface p-gutter-2xl">
        <h2 className="flex items-center gap-gutter-sm text-headline-md font-bold text-on-surface">
          <Link2 size={19} className="text-secondary-soft" /> Adicionar Nova Fonte JSON (Hydra)
        </h2>
        <p className="mt-1 max-w-2xl text-body-md text-on-surface-variant">
          Cole a URL de um repositório JSON compatível para indexar repacks e releases diretamente
          no catálogo.
        </p>
        <div className="mt-gutter-lg grid gap-gutter-md lg:grid-cols-[260px_1fr_auto_auto] lg:items-end">
          <TextField
            label="Nome (opcional)"
            placeholder="FitGirl Repacks"
            value={name}
            onChange={(event) => setName(event.target.value)}
          />
          <TextField
            label="URL JSON da fonte"
            mono
            placeholder="https://exemplo.com/sources/fonte.json"
            value={url}
            onChange={(event) => setUrl(event.target.value)}
          />
          <PrimaryButton disabled={adding || !url.trim()} onClick={() => void handleAdd()}>
            <Plus size={16} /> {adding ? "Adicionando…" : "Adicionar Fonte"}
          </PrimaryButton>
          <SecondaryButton disabled={importing} onClick={() => void handleImportLocal()}>
            <FileJson2 size={16} /> {importing ? "Importando…" : "Importar JSON Local"}
          </SecondaryButton>
        </div>
      </section>

      <section className="flex flex-col gap-gutter-md" aria-label="Fontes personalizadas">
        <div className="flex flex-wrap items-baseline justify-between gap-gutter-md">
          <h2 className="text-headline-md font-bold text-on-surface">
            Fontes Personalizadas (Manual / JSON Local) ({manualSources.length})
          </h2>
          <p className="font-mono text-mono-md text-on-surface-variant tabular-nums">
            {numberPtBR.format(manualItems)} itens indexados
          </p>
        </div>

        {loading ? (
          <div className="flex flex-col gap-gutter-md" aria-label="Carregando fontes personalizadas">
            <SourceCardSkeleton />
            <SourceCardSkeleton />
          </div>
        ) : manualSources.length === 0 ? (
          <p className="rounded-md border border-mesh-border bg-surface p-section text-center text-body-md text-on-surface-variant">
            Nenhuma fonte personalizada. Adicione a URL de um JSON Hydra acima, importe um arquivo
            local ou ative uma fonte disponível no servidor.
          </p>
        ) : (
          manualSources.map((source, index) => {
            const effectiveEnabled = pendingLocals[source.id] ?? source.enabled;
            const isDirty = Object.prototype.hasOwnProperty.call(pendingLocals, source.id);
            return (
            <article
              key={source.id}
              style={{ animationDelay: `${Math.min(index * 35, 240)}ms` }}
              className={`animate-card-enter flex flex-col gap-gutter-md rounded-md border bg-surface p-gutter-lg transition-colors hover:border-primary-glow/60 ${
                isDirty ? "border-secondary/60" : "border-mesh-border"
              }`}
            >
              <div className="flex flex-wrap items-center justify-between gap-gutter-lg">
                <div className="flex min-w-0 flex-wrap items-center gap-gutter-md">
                  <span
                    className={`rounded-sm border px-2 py-0.5 text-label-sm font-semibold ${
                      effectiveEnabled
                        ? "border-success/40 bg-success/10 text-success"
                        : "border-mesh-border bg-surface-variant text-on-surface-variant"
                    } ${isSyncingSource(source.id) ? "animate-pulse" : ""}`}
                  >
                    {effectiveEnabled ? "Ativa" : "Inativa"}
                  </span>
                  <h3 className="truncate text-title-md font-semibold text-on-surface">{source.name}</h3>
                  {isDirty && (
                    <span className="rounded-sm border border-secondary/40 bg-primary/20 px-2 py-0.5 text-label-sm font-semibold text-secondary-soft">
                      Pendente
                    </span>
                  )}
                </div>
                <div className="flex items-center gap-gutter-md">
                  <Switch
                    checked={effectiveEnabled}
                    disabled={applyingPending}
                    onChange={(checked) => handleToggle(source, checked)}
                    label={effectiveEnabled ? "Pausar fonte" : "Ativar fonte"}
                  />
                </div>
              </div>

              <p className="truncate font-mono text-mono-md text-on-surface-variant" title={source.url}>
                {source.url}
              </p>

              <div className="flex flex-wrap items-center justify-between gap-gutter-md">
                <p className="text-body-sm text-on-surface-variant tabular-nums">
                  <span className="font-mono text-mono-md text-on-surface">
                    {numberPtBR.format(source.linked_items)} vinculados de{" "}
                    {numberPtBR.format(source.items_count)} itens
                  </span>{" "}
                  • {source.last_synced_at ? `Sincronizado em ${formatDateTime(source.last_synced_at)}` : "Nunca sincronizada"}
                </p>
                <div className="flex gap-gutter-sm">
                  <SecondaryButton
                    className="px-gutter-md py-1.5"
                    disabled={anySyncing || isSyncingSource(source.id)}
                    onClick={() => void handleSync(source)}
                  >
                    <RefreshCw size={14} className={isSyncingSource(source.id) ? "animate-spin" : undefined} />
                    {isSyncingSource(source.id) ? "Sincronizando…" : "Sincronizar"}
                  </SecondaryButton>
                  <SecondaryButton
                    className="px-gutter-md py-1.5 hover:border-error/50 hover:bg-error/15 hover:text-error"
                    onClick={() => setRemoveTarget(source)}
                  >
                    <Trash2 size={14} /> Remover
                  </SecondaryButton>
                </div>
              </div>

              {source.last_error && (
                <p className="flex items-start gap-gutter-sm rounded-control border border-error/40 bg-error/10 px-gutter-md py-gutter-sm text-body-sm text-error">
                  <AlertTriangle size={15} className="mt-0.5 shrink-0" />
                  <span className="min-w-0">
                    <strong>Último erro:</strong> {source.last_error}
                  </span>
                </p>
              )}
            </article>
            );
          })
        )}
      </section>

      {pendingCount > 0 && (
        <div
          className="sticky bottom-0 z-20 flex flex-wrap items-center justify-between gap-gutter-md rounded-md border border-secondary/50 bg-surface-variant/95 px-gutter-lg py-gutter-md shadow-2xl backdrop-blur-md"
          role="status"
          aria-live="polite"
        >
          <p className="text-body-md text-on-surface">
            <strong className="font-mono text-secondary-soft">{pendingCount}</strong>{" "}
            {pendingCount === 1 ? "alteração pendente" : "alterações pendentes"} — será aplicada automaticamente ao sair da tela.
          </p>
          <div className="flex items-center gap-gutter-sm">
            <SecondaryButton disabled={applyingPending} onClick={handleDiscardPending}>
              Descartar
            </SecondaryButton>
            <PrimaryButton disabled={applyingPending} onClick={() => void handleApplyPending()}>
              <Check size={15} /> {applyingPending ? "Aplicando…" : "Aplicar agora"}
            </PrimaryButton>
          </div>
        </div>
      )}

      {removeTarget && (
        <ConfirmModal
          title={`Remover a fonte "${removeTarget.name}"?`}
          description="Os itens indexados dela serão apagados do catálogo local. Esta ação não pode ser desfeita."
          confirmLabel="Remover fonte"
          destructive
          busy={removing}
          onConfirm={() => void handleRemoveConfirmed()}
          onClose={() => setRemoveTarget(null)}
        />
      )}
    </div>
  );
}
