import { useCallback, useEffect, useState } from "react";
import { AlertTriangle, FileJson2, Link2, Plus, RefreshCw, ShieldAlert, Trash2 } from "lucide-react";
import {
  addSource,
  importLocalSource,
  listSources,
  onSourceBrowserStatus,
  removeSource,
  selectJSONFile,
  syncAllSources,
  syncSource,
  toggleSource,
  type Source,
} from "../../shared/wails";
import { PrimaryButton, SecondaryButton, Switch, TextField } from "../../shared/components/controls";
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

export function Sources() {
  const [sources, setSources] = useState<Source[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [url, setUrl] = useState("");
  const [adding, setAdding] = useState(false);
  const [syncing, setSyncing] = useState<Record<string, boolean>>({});
  const [syncingAll, setSyncingAll] = useState(false);
  const [browserStatus, setBrowserStatus] = useState<string | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setSources(await listSources());
      setError(null);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  // A janela WebView2 de verificação do Cloudflare emite progresso da
  // sincronização (aguardando desafio, concluído ou erro).
  useEffect(() => {
    const offStatus = onSourceBrowserStatus((status) => {
      if (status.phase === "challenge") {
        setBrowserStatus(status.url);
      } else {
        setBrowserStatus(null);
      }
    });
    return offStatus;
  }, []);

  const totalItems = sources.reduce((acc, source) => acc + source.items_count, 0);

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
    }
  };

  const handleToggle = async (source: Source, enabled: boolean) => {
    setSources((prev) => prev.map((item) => (item.id === source.id ? { ...item, enabled } : item)));
    try {
      await toggleSource(source.id, enabled);
    } catch (err) {
      setError(errorMessage(err));
      await load();
    }
  };

  const handleSync = async (source: Source) => {
    setSyncing((prev) => ({ ...prev, [source.id]: true }));
    setBrowserStatus(null);
    setNotice(null);
    setError(null);
    try {
      const result = await syncSource(source.id);
      setNotice(
        `Fonte "${source.name}" sincronizada: ${result.items_count} itens, ${result.resolved} resolvidos, ${result.cache_hits} do cache local.`,
      );
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setSyncing((prev) => ({ ...prev, [source.id]: false }));
      setBrowserStatus(null);
      await load();
    }
  };

  const handleSyncAll = async () => {
    setSyncingAll(true);
    setBrowserStatus(null);
    setNotice(null);
    setError(null);
    try {
      const results = await syncAllSources();
      const total = results.reduce((acc, item) => acc + item.items_count, 0);
      setNotice(`${results.length} fontes sincronizadas (${numberPtBR.format(total)} itens no total).`);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setSyncingAll(false);
      setBrowserStatus(null);
      await load();
    }
  };

  const handleRemove = async (source: Source) => {
    if (
      !window.confirm(
        `Remover a fonte "${source.name}"? Os itens indexados dela serão apagados do catálogo local.`,
      )
    ) {
      return;
    }
    try {
      await removeSource(source.id);
      await load();
    } catch (err) {
      setError(errorMessage(err));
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
        <PrimaryButton disabled={syncingAll} onClick={() => void handleSyncAll()}>
          <RefreshCw size={16} className={syncingAll ? "animate-spin" : undefined} />
          {syncingAll ? "Sincronizando…" : "Sincronizar Todas"}
        </PrimaryButton>
      </div>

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
          <SecondaryButton onClick={() => void handleImportLocal()}>
            <FileJson2 size={16} /> Importar JSON Local
          </SecondaryButton>
        </div>
      </section>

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

      {browserStatus && (
        <p
          className="flex items-start gap-gutter-sm rounded-control border border-secondary/40 bg-secondary/10 px-gutter-lg py-gutter-md text-body-md text-secondary-soft"
          role="status"
        >
          <ShieldAlert size={18} className="mt-0.5 shrink-0" />
          <span>
            <strong>Verificação do Cloudflare necessária:</strong> conclua o desafio na janela
            “Verificação da fonte — Mesh” que foi aberta
            {browserStatus ? (
              <>
                {" "}
                para <span className="font-mono text-mono-md">{browserStatus}</span>
              </>
            ) : null}
            . A sincronização continuará automaticamente assim que o JSON da fonte for validado.
          </span>
        </p>
      )}

      <section className="flex flex-col gap-gutter-md" aria-label="Fontes cadastradas">
        <div className="flex flex-wrap items-baseline justify-between gap-gutter-md">
          <h2 className="text-headline-md font-bold text-on-surface">
            Fontes Cadastradas ({sources.length})
          </h2>
          <p className="font-mono text-mono-md text-on-surface-variant tabular-nums">
            {numberPtBR.format(totalItems)} itens indexados
          </p>
        </div>

        {loading ? (
          <p className="py-section text-center text-body-md text-on-surface-variant">Carregando fontes…</p>
        ) : sources.length === 0 ? (
          <p className="rounded-md border border-mesh-border bg-surface p-section text-center text-body-md text-on-surface-variant">
            Nenhuma fonte cadastrada. Adicione a URL de um JSON Hydra acima para começar.
          </p>
        ) : (
          sources.map((source) => (
            <article
              key={source.id}
              className="flex flex-col gap-gutter-md rounded-md border border-mesh-border bg-surface p-gutter-lg transition-colors hover:border-primary-glow/60"
            >
              <div className="flex flex-wrap items-center justify-between gap-gutter-lg">
                <div className="flex min-w-0 flex-wrap items-center gap-gutter-md">
                  <span
                    className={`rounded-sm border px-2 py-0.5 text-label-sm font-semibold ${
                      source.enabled
                        ? "border-success/40 bg-success/10 text-success"
                        : "border-mesh-border bg-surface-variant text-on-surface-variant"
                    }`}
                  >
                    {source.enabled ? "Ativa" : "Inativa"}
                  </span>
                  <h3 className="truncate text-title-md font-semibold text-on-surface">{source.name}</h3>
                </div>
                <div className="flex items-center gap-gutter-md">
                  <Switch
                    checked={source.enabled}
                    onChange={(checked) => void handleToggle(source, checked)}
                    label={source.enabled ? "Pausar fonte" : "Ativar fonte"}
                  />
                </div>
              </div>

              <p className="truncate font-mono text-mono-md text-on-surface-variant" title={source.url}>
                {source.url}
              </p>

              <div className="flex flex-wrap items-center justify-between gap-gutter-md">
                <p className="text-body-sm text-on-surface-variant tabular-nums">
                  <span className="font-mono text-mono-md text-on-surface">
                    {numberPtBR.format(source.items_count)} itens
                  </span>{" "}
                  • {source.last_synced_at ? `Sincronizado em ${formatDateTime(source.last_synced_at)}` : "Nunca sincronizada"}
                </p>
                <div className="flex gap-gutter-sm">
                  <SecondaryButton
                    className="px-gutter-md py-1.5"
                    disabled={syncing[source.id]}
                    onClick={() => void handleSync(source)}
                  >
                    <RefreshCw size={14} className={syncing[source.id] ? "animate-spin" : undefined} />
                    {syncing[source.id] ? "Sincronizando…" : "Sincronizar"}
                  </SecondaryButton>
                  <SecondaryButton
                    className="px-gutter-md py-1.5 hover:border-error/50 hover:bg-error/15 hover:text-error"
                    onClick={() => void handleRemove(source)}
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
          ))
        )}
      </section>
    </div>
  );
}
