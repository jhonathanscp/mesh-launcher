import { useCallback, useEffect, useState } from "react";
import {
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
  deleteGameCloudSave,
  getCatalogGameDetails,
  launchGame,
  listGameCloudSaves,
  listLibraryGames,
  removeLibraryGame,
  restoreCloudSave,
  saveLibraryGame,
  searchCatalog,
  searchServerCatalog,
  selectDirectory,
  selectExecutableFile,
  type GameSnapshotsResponse,
  type LibraryGame,
} from "../../shared/wails";
import { Modal } from "../../shared/components/Modal";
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
  shortHash,
} from "../../shared/utils/format";

type Filter = "installed" | "all" | "pending";

function syncLabel(game: LibraryGame): { text: string; tone: string } {
  if (!game.last_synced_sha256) {
    return { text: "Backup Pendente", tone: "border-warning/40 bg-warning/10 text-warning" };
  }
  return { text: "Nuvem Sincronizada", tone: "border-success/40 bg-success/10 text-success" };
}

export function Library() {
  const [games, setGames] = useState<LibraryGame[]>([]);
  const [covers, setCovers] = useState<Map<number, string>>(new Map());
  const [filter, setFilter] = useState<Filter>("all");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [linkOpen, setLinkOpen] = useState(false);
  const [savesGame, setSavesGame] = useState<LibraryGame | null>(null);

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

  const filtered = games.filter((game) => {
    if (filter === "installed") return game.exe_path.trim() !== "";
    if (filter === "pending") return !game.last_synced_sha256;
    return true;
  });
  const installedCount = games.filter((g) => g.exe_path.trim() !== "").length;
  const pendingCount = games.filter((g) => !g.last_synced_sha256).length;

  const handlePlay = async (game: LibraryGame) => {
    setNotice(null);
    try {
      await launchGame(game.steam_app_id);
    } catch (err) {
      setNotice(errorMessage(err));
    }
  };

  const handleRemove = async (game: LibraryGame) => {
    if (!window.confirm(`Remover "${game.title}" da biblioteca local? Os arquivos do jogo não serão apagados.`)) {
      return;
    }
    try {
      await removeLibraryGame(game.steam_app_id);
      await load();
    } catch (err) {
      setNotice(errorMessage(err));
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
        <p className="py-section text-center text-body-md text-on-surface-variant">Carregando biblioteca…</p>
      ) : filtered.length === 0 ? (
        <p className="rounded-md border border-mesh-border bg-surface p-section text-center text-body-md text-on-surface-variant">
          Nenhum jogo aqui ainda. Use “Vincular Jogo Existente (.exe)” para adicionar um título
          já instalado.
        </p>
      ) : (
        <section className="grid gap-gutter-xl md:grid-cols-2" aria-label="Jogos vinculados">
          {filtered.map((game) => {
            const sync = syncLabel(game);
            const cover = covers.get(game.steam_app_id);
            return (
              <article
                key={game.steam_app_id}
                className="flex gap-gutter-lg overflow-hidden rounded-md border border-mesh-border bg-surface p-gutter-md transition-colors hover:border-primary-glow/60"
              >
                <div className="relative aspect-[2/3] w-24 shrink-0 overflow-hidden rounded-sm bg-surface-elevated">
                  {cover ? (
                    <img src={cover} alt={game.title} className="h-full w-full object-cover" loading="lazy" />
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
                    <PrimaryButton onClick={() => void handlePlay(game)}>
                      <Play size={16} /> Jogar
                    </PrimaryButton>
                    <SecondaryButton onClick={() => setSavesGame(game)}>
                      <CloudUpload size={16} /> Cloud Saves
                    </SecondaryButton>
                    <DangerButton aria-label={`Remover ${game.title}`} title="Remover da biblioteca" onClick={() => void handleRemove(game)}>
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
      {savesGame && <CloudSavesModal game={savesGame} onClose={() => setSavesGame(null)} />}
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
                    <img src={candidate.coverURL} alt="" className="h-10 w-7 rounded-sm object-cover" loading="lazy" />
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
              Sincroniza o save ao iniciar/encerrar a sessão (Etapa 5).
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

function CloudSavesModal({ game, onClose }: { game: LibraryGame; onClose: () => void }) {
  const [data, setData] = useState<GameSnapshotsResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setData(await listGameCloudSaves(game.steam_app_id));
      setError(null);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, [game.steam_app_id]);

  useEffect(() => {
    void load();
  }, [load]);

  const saveDir =
    game.custom_save_path || data?.save_paths_win[0] || "Detectada automaticamente na Etapa 5";

  const handleRestore = async (snapshotID: string) => {
    setNotice(null);
    try {
      await restoreCloudSave(game.steam_app_id, snapshotID);
    } catch (err) {
      setNotice(errorMessage(err));
    }
  };

  const handleBackup = async () => {
    setNotice(null);
    try {
      await backupSaveNow(game.steam_app_id);
    } catch (err) {
      setNotice(errorMessage(err));
    }
  };

  const handleDelete = async (snapshotID: string) => {
    if (!window.confirm("Excluir esta versão do Cloud Save? Esta ação não pode ser desfeita.")) return;
    setNotice(null);
    try {
      await deleteGameCloudSave(game.steam_app_id, snapshotID);
      await load();
    } catch (err) {
      setNotice(errorMessage(err));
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
          <p className="mt-1.5 font-mono text-mono-md break-all text-on-surface">{saveDir}</p>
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
            Não foi possível carregar os saves: {error} (verifique se você está conectado em
            Configurações.)
          </p>
        )}

        {loading ? (
          <p className="py-gutter-xl text-center text-body-md text-on-surface-variant">
            Carregando histórico…
          </p>
        ) : !data || data.snapshots.length === 0 ? (
          <p className="text-body-md text-on-surface-variant">
            Nenhum snapshot na nuvem ainda. Fazer Backup Agora será ativado na Etapa 5.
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
                        <DangerButton className="px-gutter-md py-1.5" onClick={() => void handleDelete(snapshot.id)}>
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
    </Modal>
  );
}
