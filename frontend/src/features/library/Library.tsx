import { useCallback, useEffect, useState } from "react";
import {
  AlertTriangle,
  CloudUpload,
  FolderOpen,
  HardDrive,
  Link2,
  Play,
  RefreshCw,
  Trash2,
} from "lucide-react";
import {
  backupSaveNow,
  checkSaveConflict,
  deleteGameCloudSave,
  getCatalogGameDetails,
  getRunningGameAppID,
  launchGame,
  listGameCloudSaves,
  listLibraryGames,
  onGamesState,
  onSavesSynced,
  removeLibraryGame,
  resolveGameSaveDir,
  restoreCloudSave,
  saveLibraryGame,
  searchCatalog,
  searchServerCatalog,
  selectDirectory,
  selectExecutableFile,
  type GameSnapshotsResponse,
  type LibraryGame,
  type SaveConflict,
} from "../../shared/wails";
import { Modal } from "../../shared/components/Modal";
import { ConfirmModal } from "../../shared/components/ConfirmModal";
import {
  DangerButton,
  PrimaryButton,
  SecondaryButton,
  Switch,
  TextField,
} from "../../shared/components/controls";
import {
  errorMessage,
  formatBytes,
  formatDateTime,
  formatPlaytime,
  isNotFoundError,
  shortHash,
} from "../../shared/utils/format";

type Filter = "installed" | "all" | "pending";

/** Capa com fade-in ao carregar (opacity only — sem flash abrupto). */
function FadeCover({ src, alt, className }: { src: string; alt: string; className: string }) {
  const [loaded, setLoaded] = useState(false);
  return (
    <img
      src={src}
      alt={alt}
      loading="lazy"
      onLoad={() => setLoaded(true)}
      onError={() => setLoaded(true)}
      className={`${className} transition-opacity duration-300 ${loaded ? "opacity-100" : "opacity-0"}`}
    />
  );
}

function syncLabel(game: LibraryGame): { text: string; tone: string } {
  if (!game.last_synced_sha256) {
    return { text: "Backup Pendente", tone: "border-warning/40 bg-warning/10 text-warning" };
  }
  return { text: "Nuvem Sincronizada", tone: "border-success/40 bg-success/10 text-success" };
}

export function Library({
  onOpenGame,
}: {
  /** Abre o painel de detalhes reaproveitando os metadados locais do card. */
  onOpenGame?: (game: { appId: number; title: string; cover?: string }) => void;
}) {
  const [games, setGames] = useState<LibraryGame[]>([]);
  const [covers, setCovers] = useState<Map<number, string>>(new Map());
  const [filter, setFilter] = useState<Filter>("all");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [linkOpen, setLinkOpen] = useState(false);
  const [savesGame, setSavesGame] = useState<LibraryGame | null>(null);
  const [runningAppID, setRunningAppID] = useState(0);
  const [launchBusy, setLaunchBusy] = useState(false);
  const [conflict, setConflict] = useState<{ game: LibraryGame; check: SaveConflict } | null>(null);
  const [removeGameTarget, setRemoveGameTarget] = useState<LibraryGame | null>(null);
  const [removingGame, setRemovingGame] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const list = await listLibraryGames();
      setGames(list);
      setError(null);
      const coverEntries = await Promise.all(
        list.map(async (game) => {
          try {
            const detail = await getCatalogGameDetails(game.steam_app_id);
            return [game.steam_app_id, detail.catalog?.cover_url ?? ""] as const;
          } catch {
            return [game.steam_app_id, ""] as const;
          }
        }),
      );
      setCovers(new Map(coverEntries));
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  // Estado "Em Execução" em tempo real (games:state do runner).
  useEffect(() => {
    let cancelled = false;
    getRunningGameAppID()
      .then((id) => {
        if (!cancelled) setRunningAppID(id);
      })
      .catch(() => undefined);
    const offState = onGamesState((event) => {
      setRunningAppID(event.state === "running" ? event.app_id : 0);
      if (event.state === "stopped") void load();
    });
    const offSynced = onSavesSynced(() => {
      void listLibraryGames()
        .then(setGames)
        .catch(() => undefined);
    });
    return () => {
      cancelled = true;
      offState();
      offSynced();
    };
  }, [load]);

  const filtered = games.filter((game) => {
    if (filter === "installed") return game.exe_path.trim() !== "";
    if (filter === "pending") return !game.last_synced_sha256;
    return true;
  });
  const installedCount = games.filter((g) => g.exe_path.trim() !== "").length;
  const pendingCount = games.filter((g) => !g.last_synced_sha256).length;

  const doLaunch = async (game: LibraryGame) => {
    setLaunchBusy(true);
    try {
      await launchGame(game.steam_app_id);
      setRunningAppID(game.steam_app_id);
    } catch (err) {
      setNotice(errorMessage(err));
    } finally {
      setLaunchBusy(false);
    }
  };

  const handlePlay = async (game: LibraryGame) => {
    setNotice(null);
    if (runningAppID !== 0) {
      setNotice(
        runningAppID === game.steam_app_id
          ? "Este jogo já está em execução."
          : "Já existe um jogo em execução — feche-o antes de abrir outro.",
      );
      return;
    }
    // Conflito pré-jogo: nuvem divergente do save local. Sem sessão ou
    // offline, joga direto do save local (nunca bloqueia o jogo).
    try {
      const check = await checkSaveConflict(game.steam_app_id);
      if (check.has_conflict) {
        setConflict({ game, check });
        return;
      }
    } catch {
      // sem sessão/offline: segue para o lançamento local
    }
    await doLaunch(game);
  };

  const handleRestoreAndLaunch = async () => {
    if (!conflict) return;
    const { game, check } = conflict;
    setLaunchBusy(true);
    try {
      await restoreCloudSave(game.steam_app_id, check.latest_snapshot_id ?? "");
      setConflict(null);
      await doLaunch(game);
    } catch (err) {
      setNotice(errorMessage(err));
    } finally {
      setLaunchBusy(false);
    }
  };

  const handleRemoveConfirmed = async () => {
    if (!removeGameTarget) return;
    setRemovingGame(true);
    setNotice(null);
    try {
      await removeLibraryGame(removeGameTarget.steam_app_id);
      setRemoveGameTarget(null);
      await load();
    } catch (err) {
      setNotice(errorMessage(err));
    } finally {
      setRemovingGame(false);
    }
  };

  const tabs: Array<{ id: Filter; label: string; count: number }> = [
    { id: "installed", label: "Instalados", count: installedCount },
    { id: "all", label: "Todos", count: games.length },
    { id: "pending", label: "Backup Pendente", count: pendingCount },
  ];

  return (
    <div className="flex flex-col gap-gutter-2xl">
      <div className="flex flex-wrap items-end justify-between gap-gutter-lg">
        <div>
          <h1 className="text-headline-lg font-bold text-on-surface">Minha Biblioteca</h1>
          <p className="mt-1 text-body-md text-on-surface-variant">
            {games.length} títulos vinculados nesta máquina, com backup automático na nuvem.
          </p>
        </div>
        <PrimaryButton onClick={() => setLinkOpen(true)}>
          <Link2 size={17} /> Vincular Jogo Existente (.exe)
        </PrimaryButton>
      </div>

      <div className="flex flex-wrap gap-gutter-sm" role="tablist" aria-label="Filtrar biblioteca">
        {tabs.map((tab) => (
          <button
            key={tab.id}
            type="button"
            role="tab"
            aria-selected={filter === tab.id}
            onClick={() => setFilter(tab.id)}
            className={`rounded-control px-gutter-lg py-1.5 text-label-lg font-semibold transition-colors ${
              filter === tab.id
                ? "border border-primary-glow/50 bg-primary text-on-primary"
                : "border border-mesh-border bg-surface-variant text-on-surface-variant hover:bg-surface-elevated hover:text-on-surface"
            }`}
          >
            {tab.label} ({tab.count})
          </button>
        ))}
      </div>

      {notice && (
        <p className="rounded-control border border-warning/40 bg-warning/10 px-gutter-lg py-gutter-md text-body-md text-warning">
          {notice}
        </p>
      )}
      {error && (
        <p className="rounded-control border border-error/40 bg-error/10 px-gutter-lg py-gutter-md text-body-md text-error">
          Não foi possível carregar a biblioteca: {error}
        </p>
      )}

      {loading ? (
        <section className="grid gap-gutter-xl md:grid-cols-2" aria-label="Carregando biblioteca">
          {Array.from({ length: 4 }).map((_, i) => (
            <div
              key={i}
              className="flex gap-gutter-lg overflow-hidden rounded-md border border-mesh-border bg-surface p-gutter-md"
              aria-hidden="true"
            >
              <div className="aspect-[2/3] w-24 shrink-0 rounded-sm bg-surface-elevated animate-shimmer" />
              <div className="flex min-w-0 flex-1 flex-col gap-gutter-sm">
                <div className="h-5 w-2/3 rounded-sm bg-surface-elevated animate-shimmer" />
                <div className="h-4 w-1/3 rounded-sm bg-surface-elevated animate-shimmer" />
                <div className="h-3 w-1/2 rounded-sm bg-surface-elevated animate-shimmer" />
              </div>
            </div>
          ))}
        </section>
      ) : filtered.length === 0 ? (
        <p className="rounded-md border border-mesh-border bg-surface p-section text-center text-body-md text-on-surface-variant">
          Nenhum jogo aqui ainda. Use “Vincular Jogo Existente (.exe)” para adicionar um título
          já instalado.
        </p>
      ) : (
        <section className="grid gap-gutter-xl md:grid-cols-2" aria-label="Jogos vinculados">
          {filtered.map((game, index) => {
            const sync = syncLabel(game);
            const cover = covers.get(game.steam_app_id);
            const openDetail = onOpenGame
              ? () =>
                  onOpenGame({
                    appId: game.steam_app_id,
                    title: game.title,
                    cover: cover || undefined,
                  })
              : undefined;
            return (
              <article
                key={game.steam_app_id}
                onClick={openDetail}
                onKeyDown={
                  openDetail
                    ? (event) => {
                        if (event.key === "Enter" || event.key === " ") {
                          event.preventDefault();
                          openDetail();
                        }
                      }
                    : undefined
                }
                role={openDetail ? "button" : undefined}
                tabIndex={openDetail ? 0 : undefined}
                title={openDetail ? `Ver detalhes de ${game.title}` : undefined}
                style={{ animationDelay: `${Math.min(index * 35, 240)}ms` }}
                className={`animate-card-enter flex gap-gutter-lg overflow-hidden rounded-md border border-mesh-border bg-surface p-gutter-md transition-[transform,border-color] duration-200 hover:-translate-y-0.5 hover:border-primary-glow/60 focus-visible:border-primary-glow focus-visible:outline-none ${
                  openDetail ? "cursor-pointer" : ""
                }`}
              >
                <div className="relative aspect-[2/3] w-24 shrink-0 overflow-hidden rounded-sm bg-surface-elevated">
                  {cover ? (
                    <FadeCover src={cover} alt={game.title} className="h-full w-full object-cover" />
                  ) : (
                    <div className="flex h-full w-full items-center justify-center bg-gradient-to-br from-primary/50 to-canvas text-display-lg-mobile font-bold text-secondary-soft">
                      {game.title.slice(0, 1).toUpperCase()}
                    </div>
                  )}
                </div>
                <div className="flex min-w-0 flex-1 flex-col">
                  <div className="flex items-start justify-between gap-gutter-md">
                    <h2 className="truncate text-title-md font-semibold text-on-surface">{game.title}</h2>
                    <span className={`shrink-0 rounded-sm border px-2 py-0.5 text-label-sm font-semibold ${sync.tone}`}>
                      {sync.text}
                    </span>
                  </div>
                  <p className="mt-1 font-mono text-mono-md text-on-surface-variant tabular-nums">
                    {formatPlaytime(game.playtime_minutes)}
                  </p>
                  <p className="truncate text-body-sm text-on-surface-variant">
                    Último acesso: {game.last_played_at ? formatDateTime(game.last_played_at) : "—"}
                  </p>
                  {game.exe_path && (
                    <p className="mt-1 truncate font-mono text-mono-sm text-text-muted" title={game.exe_path}>
                      {game.exe_path}
                    </p>
                  )}
                  <div className="mt-auto flex flex-wrap gap-gutter-sm pt-gutter-md">
                    <PrimaryButton
                      disabled={launchBusy || runningAppID !== 0}
                      onClick={(e) => {
                        e.stopPropagation();
                        void handlePlay(game);
                      }}
                    >
                      <Play size={16} /> {runningAppID === game.steam_app_id ? "Em Execução" : "Jogar"}
                    </PrimaryButton>
                    <SecondaryButton
                      onClick={(e) => {
                        e.stopPropagation();
                        setSavesGame(game);
                      }}
                    >
                      <CloudUpload size={16} /> Cloud Saves
                    </SecondaryButton>
                    <DangerButton
                      aria-label={`Remover ${game.title}`}
                      title="Remover da biblioteca"
                      onClick={(e) => {
                        e.stopPropagation();
                        setRemoveGameTarget(game);
                      }}
                    >
                      <Trash2 size={16} />
                    </DangerButton>
                  </div>
                </div>
              </article>
            );
          })}
        </section>
      )}

      {linkOpen && (
        <LinkGameModal
          onClose={() => setLinkOpen(false)}
          onSaved={() => {
            setLinkOpen(false);
            void load();
          }}
        />
      )}
      {savesGame && (
        <CloudSavesModal
          game={savesGame}
          onClose={() => setSavesGame(null)}
          onChanged={() =>
            void listLibraryGames()
              .then(setGames)
              .catch(() => undefined)
          }
        />
      )}

      {removeGameTarget && (
        <ConfirmModal
          title={`Remover "${removeGameTarget.title}" da biblioteca?`}
          description="Apenas o vínculo local será removido — os arquivos do jogo não serão apagados."
          confirmLabel="Remover da biblioteca"
          destructive
          busy={removingGame}
          onConfirm={() => void handleRemoveConfirmed()}
          onClose={() => setRemoveGameTarget(null)}
        />
      )}

      {conflict && (
        <Modal
          title="Conflito de Cloud Save"
          subtitle={`${conflict.game.title} possui um save na nuvem diferente do save local atual.`}
          onClose={() => setConflict(null)}
          footer={
            <>
              <SecondaryButton disabled={launchBusy} onClick={() => setConflict(null)}>
                Cancelar
              </SecondaryButton>
              <SecondaryButton
                disabled={launchBusy}
                onClick={() => {
                  const game = conflict.game;
                  setConflict(null);
                  void doLaunch(game);
                }}
              >
                Jogar sem restaurar
              </SecondaryButton>
              <PrimaryButton disabled={launchBusy} onClick={() => void handleRestoreAndLaunch()}>
                <CloudUpload size={16} /> {launchBusy ? "Restaurando…" : "Restaurar da nuvem e jogar"}
              </PrimaryButton>
            </>
          }
        >
          <div className="flex flex-col gap-gutter-md text-body-md text-on-surface-variant">
            <p className="flex items-start gap-gutter-sm rounded-control border border-warning/40 bg-warning/10 px-gutter-lg py-gutter-md text-warning">
              <AlertTriangle size={16} className="mt-0.5 shrink-0" />
              <span>
                Restaurar substitui o save local pelo snapshot da nuvem. Um backup preventivo do
                save atual é guardado automaticamente na pasta de backups do Mesh antes de
                substituir qualquer arquivo.
              </span>
            </p>
            <dl className="grid grid-cols-[110px_1fr] gap-gutter-sm font-mono text-mono-sm tabular-nums">
              <dt className="text-on-surface-variant">Nuvem</dt>
              <dd className="text-on-surface">
                {conflict.check.latest_snapshot_id ? shortHash(conflict.check.cloud_sha256 ?? "") : "—"}
                {conflict.check.latest_created_at
                  ? ` • ${formatDateTime(conflict.check.latest_created_at)}`
                  : ""}
                {conflict.check.latest_note ? ` • ${conflict.check.latest_note}` : ""}
              </dd>
              <dt className="text-on-surface-variant">Local</dt>
              <dd className="text-on-surface">
                {conflict.check.local_sha256 ? shortHash(conflict.check.local_sha256) : "sem save local"}
              </dd>
              {conflict.check.save_dir && (
                <>
                  <dt className="text-on-surface-variant">Pasta</dt>
                  <dd className="break-all text-on-surface" title={conflict.check.save_dir}>
                    {conflict.check.save_dir}
                  </dd>
                </>
              )}
            </dl>
          </div>
        </Modal>
      )}
    </div>
  );
}

// --- Modal: vincular jogo local ---

interface LinkCandidate {
  appID: number;
  title: string;
  coverURL?: string;
}

function LinkGameModal({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const [query, setQuery] = useState("");
  const [mode, setMode] = useState<"local" | "server">("local");
  const [results, setResults] = useState<LinkCandidate[]>([]);
  const [selected, setSelected] = useState<LinkCandidate | null>(null);
  const [exePath, setExePath] = useState("");
  const [savePath, setSavePath] = useState("");
  const [launchArgs, setLaunchArgs] = useState("");
  const [autoCloud, setAutoCloud] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    const trimmed = query.trim();
    const load = async () => {
      try {
        if (mode === "local") {
          const groups = await searchCatalog(trimmed);
          if (!cancelled) {
            setResults(
              groups
                .filter((g) => g.steam_app_id !== undefined)
                .map((g) => ({ appID: g.steam_app_id ?? 0, title: g.title, coverURL: g.cover_url })),
            );
          }
        } else {
          const response = await searchServerCatalog(trimmed, "", 24, 0);
          if (!cancelled) {
            setResults(response.items.map((g) => ({ appID: g.steam_app_id, title: g.title, coverURL: g.cover_url })));
          }
        }
      } catch {
        if (!cancelled) setResults([]);
      }
    };
    void load();
    return () => {
      cancelled = true;
    };
  }, [query, mode]);

  const pickExecutable = async () => {
    try {
      const path = await selectExecutableFile();
      if (path) setExePath(path);
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  const pickSaveDir = async () => {
    try {
      const path = await selectDirectory();
      if (path) setSavePath(path);
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  const submit = async () => {
    if (!selected) {
      setError("Selecione um jogo do catálogo antes de salvar.");
      return;
    }
    setBusy(true);
    setError(null);
    try {
      await saveLibraryGame({
        steam_app_id: selected.appID,
        title: selected.title,
        exe_path: exePath,
        launch_args: launchArgs,
        custom_save_path: savePath,
        auto_cloud_save: autoCloud,
      });
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title="Adicionar / Vincular Jogo Local"
      subtitle="Associe um executável já instalado a um jogo do catálogo."
      onClose={onClose}
      wide
      footer={
        <>
          <SecondaryButton onClick={onClose}>Cancelar</SecondaryButton>
          <PrimaryButton disabled={busy || !selected} onClick={() => void submit()}>
            <Link2 size={16} /> {busy ? "Salvando…" : "Salvar vínculo"}
          </PrimaryButton>
        </>
      }
    >
      <div className="flex flex-col gap-gutter-lg">
        <div className="flex flex-wrap gap-gutter-md">
          <div className="min-w-56 flex-1">
            <TextField
              label="Buscar no catálogo"
              placeholder="Nome do jogo…"
              value={query}
              onChange={(event) => setQuery(event.target.value)}
            />
          </div>
          <div className="flex items-end gap-1 self-start rounded-control border border-mesh-border bg-surface p-1">
            {(["local", "server"] as const).map((item) => (
              <button
                key={item}
                type="button"
                onClick={() => setMode(item)}
                className={`rounded-sm px-gutter-md py-1.5 text-label-lg font-semibold transition-colors ${mode === item ? "bg-primary text-on-primary" : "text-on-surface-variant hover:text-on-surface"}`}
              >
                {item === "local" ? "Minhas Fontes" : "Servidor"}
              </button>
            ))}
          </div>
        </div>

        <ul className="max-h-52 overflow-y-auto rounded-control border border-mesh-border bg-surface">
          {results.length === 0 ? (
            <li className="px-gutter-lg py-gutter-md text-body-md text-on-surface-variant">
              Nenhum jogo encontrado para esta busca.
            </li>
          ) : (
            results.map((candidate) => (
              <li key={candidate.appID}>
                <button
                  type="button"
                  onClick={() => setSelected(candidate)}
                  className={`flex w-full items-center gap-gutter-md px-gutter-lg py-gutter-sm text-left transition-colors hover:bg-surface-variant ${
                    selected?.appID === candidate.appID ? "bg-primary/15" : ""
                  }`}
                >
                  {candidate.coverURL ? (
                    <FadeCover src={candidate.coverURL} alt="" className="h-10 w-7 rounded-sm object-cover" />
                  ) : (
                    <span className="flex h-10 w-7 items-center justify-center rounded-sm bg-surface-elevated text-title-md font-bold text-secondary-soft">
                      {candidate.title.slice(0, 1).toUpperCase()}
                    </span>
                  )}
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-body-md font-semibold text-on-surface">{candidate.title}</span>
                    <span className="block font-mono text-mono-sm text-on-surface-variant tabular-nums">
                      appID {candidate.appID}
                    </span>
                  </span>
                  {selected?.appID === candidate.appID && (
                    <span className="text-label-sm font-semibold text-secondary-soft">Selecionado</span>
                  )}
                </button>
              </li>
            ))
          )}
        </ul>

        <div className="grid gap-gutter-md md:grid-cols-[1fr_auto] md:items-end">
          <TextField
            label="Executável (.exe)"
            mono
            placeholder="C:\\Jogos\\MeuJogo\\game.exe"
            value={exePath}
            onChange={(event) => setExePath(event.target.value)}
          />
          <SecondaryButton onClick={() => void pickExecutable()}>
            <FolderOpen size={16} /> Selecionar…
          </SecondaryButton>
        </div>

        <div className="grid gap-gutter-md md:grid-cols-[1fr_auto] md:items-end">
          <TextField
            label="Pasta de save customizada (opcional)"
            mono
            placeholder="%APPDATA%\\MeuJogo\\Saves"
            value={savePath}
            onChange={(event) => setSavePath(event.target.value)}
          />
          <SecondaryButton onClick={() => void pickSaveDir()}>
            <FolderOpen size={16} /> Selecionar pasta…
          </SecondaryButton>
        </div>

        <TextField
          label="Argumentos de inicialização (opcional)"
          mono
          placeholder="-windowed -dx11"
          value={launchArgs}
          onChange={(event) => setLaunchArgs(event.target.value)}
        />

        <div className="flex items-center justify-between gap-gutter-lg rounded-control border border-mesh-border bg-surface px-gutter-lg py-gutter-md">
          <div>
            <p className="text-label-lg font-semibold text-on-surface">Backup automático na nuvem</p>
            <p className="text-body-sm text-on-surface-variant">
              Sincroniza o save ao encerrar a sessão e verifica conflitos antes de jogar.
            </p>
          </div>
          <Switch checked={autoCloud} onChange={setAutoCloud} label="Backup automático na nuvem" />
        </div>

        {error && <p className="text-body-md text-error">{error}</p>}
      </div>
    </Modal>
  );
}

// --- Modal/Drawer: histórico de Cloud Saves ---

function CloudSavesModal({
  game,
  onClose,
  onChanged,
}: {
  game: LibraryGame;
  onClose: () => void;
  onChanged?: () => void;
}) {
  const [data, setData] = useState<GameSnapshotsResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [resolvedDir, setResolvedDir] = useState<string>("");
  const [pendingDeleteID, setPendingDeleteID] = useState<string | null>(null);
  const [deletingSnapshot, setDeletingSnapshot] = useState(false);
  const [changingDir, setChangingDir] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setData(await listGameCloudSaves(game.steam_app_id));
      setError(null);
    } catch (err) {
      if (isNotFoundError(err)) {
        // Sem snapshots ainda: estado vazio normal, sem banner de erro
        // (servidores antigos respondiam 404 para a lista vazia).
        setData({ steam_app_id: game.steam_app_id, save_paths_win: [], snapshots: [] });
        setError(null);
      } else {
        setError(errorMessage(err));
      }
    } finally {
      setLoading(false);
    }
  }, [game.steam_app_id]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    let cancelled = false;
    resolveGameSaveDir(game.steam_app_id)
      .then((dir) => {
        if (!cancelled) setResolvedDir(dir);
      })
      .catch(() => undefined);
    const offSynced = onSavesSynced((event) => {
      if (event.app_id === game.steam_app_id) void load();
    });
    return () => {
      cancelled = true;
      offSynced();
    };
  }, [game.steam_app_id, load]);

  const saveDir =
    resolvedDir ||
    game.custom_save_path ||
    data?.save_paths_win[0] ||
    "Nenhuma pasta conhecida — vincule uma pasta customizada no jogo ou sincronize o catálogo.";

  const handleChangeDir = async () => {
    setChangingDir(true);
    setError(null);
    setNotice(null);
    try {
      const path = await selectDirectory();
      if (!path) return;
      await saveLibraryGame({
        steam_app_id: game.steam_app_id,
        title: game.title,
        exe_path: game.exe_path,
        launch_args: game.launch_args,
        custom_save_path: path,
        auto_cloud_save: game.auto_cloud_save,
      });
      setResolvedDir(path);
      setNotice("Pasta de save atualizada.");
      onChanged?.();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setChangingDir(false);
    }
  };

  const handleRestore = async (snapshotID: string) => {
    setNotice(null);
    try {
      await restoreCloudSave(game.steam_app_id, snapshotID);
      setNotice("Save restaurado da nuvem (backup preventivo do save anterior guardado localmente).");
      await load();
    } catch (err) {
      setNotice(errorMessage(err));
    }
  };

  const handleBackup = async () => {
    setNotice(null);
    try {
      await backupSaveNow(game.steam_app_id);
      setNotice("Backup enviado para a nuvem.");
      await load();
    } catch (err) {
      setNotice(errorMessage(err));
    }
  };

  const handleDeleteConfirmed = async () => {
    if (!pendingDeleteID) return;
    setDeletingSnapshot(true);
    setNotice(null);
    try {
      await deleteGameCloudSave(game.steam_app_id, pendingDeleteID);
      setPendingDeleteID(null);
      await load();
    } catch (err) {
      setNotice(errorMessage(err));
    } finally {
      setDeletingSnapshot(false);
    }
  };

  return (
    <Modal
      title={`Histórico de Cloud Saves — ${game.title}`}
      subtitle="Últimas 5 versões na nuvem da sua conta Mesh."
      onClose={onClose}
      wide
      footer={
        <>
          <SecondaryButton onClick={onClose}>Fechar</SecondaryButton>
          <PrimaryButton onClick={() => void handleBackup()}>
            <CloudUpload size={16} /> Fazer Backup Agora
          </PrimaryButton>
        </>
      }
    >
      <div className="flex flex-col gap-gutter-lg">
        <div className="rounded-control border border-mesh-border bg-surface px-gutter-lg py-gutter-md">
          <p className="flex items-center gap-gutter-sm text-label-sm font-semibold tracking-wider text-text-muted uppercase">
            <HardDrive size={14} /> Pasta de Save Detectada (Windows)
          </p>
          <div className="mt-1.5 flex min-w-0 items-center gap-gutter-md">
            <p className="min-w-0 flex-1 truncate font-mono text-mono-md text-on-surface" title={saveDir}>
              {saveDir}
            </p>
            <SecondaryButton
              className="shrink-0 px-gutter-md py-1.5"
              disabled={changingDir}
              onClick={() => void handleChangeDir()}
            >
              <FolderOpen size={14} /> {changingDir ? "Salvando…" : "Alterar Pasta"}
            </SecondaryButton>
          </div>
          <p className="mt-1 text-body-sm text-on-surface-variant">
            Monitoramento {game.auto_cloud_save ? "ativo" : "pausado para este jogo"} • Última
            sincronização local:{" "}
            <span className="font-mono text-mono-sm tabular-nums">
              {game.last_synced_sha256 ? shortHash(game.last_synced_sha256) : "nunca"}
            </span>
          </p>
        </div>

        {notice && (
          <p className="rounded-control border border-warning/40 bg-warning/10 px-gutter-lg py-gutter-md text-body-md text-warning">
            {notice}
          </p>
        )}
        {error && (
          <p className="rounded-control border border-error/40 bg-error/10 px-gutter-lg py-gutter-md text-body-md text-error">
            Não foi possível carregar os saves: {error}
          </p>
        )}

        {loading ? (
          <p className="py-gutter-xl text-center text-body-md text-on-surface-variant">
            Carregando histórico…
          </p>
        ) : !data || data.snapshots.length === 0 ? (
          <p className="text-body-md text-on-surface-variant">
            Nenhum snapshot na nuvem ainda. Use “Fazer Backup Agora” para enviar o primeiro save.
          </p>
        ) : (
          <div className="overflow-hidden rounded-control border border-mesh-border">
            <table className="w-full text-left">
              <thead>
                <tr className="border-b border-mesh-border bg-surface text-label-sm tracking-wider text-text-muted uppercase">
                  <th className="px-gutter-lg py-gutter-sm font-semibold">Data / Hora</th>
                  <th className="px-gutter-lg py-gutter-sm font-semibold">Tamanho</th>
                  <th className="px-gutter-lg py-gutter-sm font-semibold">Hash SHA-256</th>
                  <th className="px-gutter-lg py-gutter-sm text-right font-semibold">Ação</th>
                </tr>
              </thead>
              <tbody>
                {data.snapshots.map((snapshot) => (
                  <tr key={snapshot.id} className="border-b border-mesh-border/60 last:border-0">
                    <td className="px-gutter-lg py-gutter-md font-mono text-mono-md text-on-surface tabular-nums">
                      {formatDateTime(snapshot.created_at)}
                    </td>
                    <td className="px-gutter-lg py-gutter-md font-mono text-mono-md text-on-surface-variant tabular-nums">
                      {formatBytes(snapshot.size_bytes)}
                    </td>
                    <td className="px-gutter-lg py-gutter-md font-mono text-mono-md text-secondary-soft tabular-nums">
                      {shortHash(snapshot.sha256)}
                    </td>
                    <td className="px-gutter-lg py-gutter-md">
                      <div className="flex justify-end gap-gutter-sm">
                        <SecondaryButton className="px-gutter-md py-1.5" onClick={() => void handleRestore(snapshot.id)}>
                          <RefreshCw size={14} /> Restaurar Versão
                        </SecondaryButton>
                        <DangerButton className="px-gutter-md py-1.5" onClick={() => setPendingDeleteID(snapshot.id)}>
                          <Trash2 size={14} /> Excluir
                        </DangerButton>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
      {pendingDeleteID && (
        <ConfirmModal
          title="Excluir esta versão do Cloud Save?"
          description="Esta ação não pode ser desfeita."
          confirmLabel="Excluir versão"
          destructive
          busy={deletingSnapshot}
          onConfirm={() => void handleDeleteConfirmed()}
          onClose={() => setPendingDeleteID(null)}
        />
      )}
    </Modal>
  );
}
