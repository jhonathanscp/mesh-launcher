import { useCallback, useEffect, useState } from "react";
import {
  ArrowLeft,
  BookmarkPlus,
  Check,
  Cloud,
  CloudUpload,
  Download,
  FolderOpen,
  HardDrive,
  Network,
  RefreshCw,
  Trash2,
} from "lucide-react";
import {
  addGameToLibrary,
  backupSaveNow,
  getCatalogGameDetails,
  listGameCloudSaves,
  listLibraryGames,
  listSources,
  removeLibraryGame,
  resolveGameSaveDir,
  restoreCloudSave,
  saveLibraryGame,
  selectDirectory,
  startDownload,
  type CatalogGame,
  type GameSnapshotsResponse,
  type LibraryGame,
  type SourceItem,
} from "../../shared/wails";
import { PrimaryButton, SecondaryButton, Switch, TextField } from "../../shared/components/controls";
import { Modal } from "../../shared/components/Modal";
import { ConfirmModal } from "../../shared/components/ConfirmModal";
import {
  classifyURI,
  errorMessage,
  formatBytes,
  formatDate,
  formatDateTime,
  formatPlaytime,
  isNotFoundError,
  parseStringArray,
  resetMainScroll,
  shortHash,
} from "../../shared/utils/format";

export type GameDetailOrigin = "explore" | "library";

/** Imagem com fade-in ao carregar (opacity only — sem flash abrupto). */
function FadeImg({
  src,
  alt,
  className,
}: {
  src: string;
  alt: string;
  className: string;
}) {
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

function CoverImage({ src, title }: { src?: string; title: string }) {
  if (src) {
    return <FadeImg src={src} alt={title} className="h-full w-full object-cover" />;
  }
  return (
    <div className="flex h-full w-full items-center justify-center bg-gradient-to-br from-primary/50 via-surface-elevated to-canvas p-gutter-md">
      <span className="text-center font-display text-display-lg-mobile font-bold text-secondary-soft">
        {title.slice(0, 1).toUpperCase()}
      </span>
    </div>
  );
}

export function GameDetail({
  appId,
  origin,
  fallbackTitle,
  fallbackCover,
  onBack,
  onGoToSources,
  onGoToLibrary,
}: {
  appId: number;
  origin: GameDetailOrigin;
  /** Metadados locais (Biblioteca) quando o cache do catálogo está incompleto. */
  fallbackTitle?: string;
  fallbackCover?: string;
  onBack: () => void;
  onGoToSources?: () => void;
  onGoToLibrary?: () => void;
}) {
  const [detailCatalog, setDetailCatalog] = useState<CatalogGame | null>(null);
  const [detailOptions, setDetailOptions] = useState<SourceItem[] | null>(null);
  const [sourceNames, setSourceNames] = useState<Map<string, string>>(new Map());
  const [downloadFeedback, setDownloadFeedback] = useState<string | null>(null);
  const [downloadingKey, setDownloadingKey] = useState<string | null>(null);
  const [inLibrary, setInLibrary] = useState<boolean | null>(null);
  const [libraryGame, setLibraryGame] = useState<LibraryGame | null>(null);
  const [libraryBusy, setLibraryBusy] = useState(false);
  const [libraryNotice, setLibraryNotice] = useState<string | null>(null);
  const [showRemoveConfirm, setShowRemoveConfirm] = useState(false);
  const [showSaveConfig, setShowSaveConfig] = useState(false);

  useEffect(() => {
    resetMainScroll();
  }, []);

  useEffect(() => {
    let cancelled = false;
    // Reset completo ao abrir outro jogo (equivalente ao antigo openGame).
    setDetailCatalog(null);
    setDetailOptions(null);
    setDownloadFeedback(null);
    setDownloadingKey(null);
    setInLibrary(null);
    setLibraryGame(null);
    setLibraryNotice(null);
    setShowRemoveConfirm(false);
    setShowSaveConfig(false);
    getCatalogGameDetails(appId)
      .then((detail) => {
        if (cancelled) return;
        setDetailCatalog(detail.catalog ?? null);
        setDetailOptions(detail.options);
      })
      .catch(() => {
        if (!cancelled) setDetailOptions([]);
      });
    listLibraryGames()
      .then((list) => {
        if (cancelled) return;
        const found = list.find((g) => g.steam_app_id === appId) ?? null;
        setLibraryGame(found);
        setInLibrary(Boolean(found));
      })
      .catch(() => {
        if (!cancelled) setInLibrary(false);
      });
    listSources()
      .then((sources) => {
        if (!cancelled) setSourceNames(new Map(sources.map((s) => [s.id, s.name])));
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [appId]);

  const gameName = detailCatalog?.title ?? libraryGame?.title ?? fallbackTitle ?? `Jogo ${appId}`;
  const activeSourcesCount = new Set((detailOptions ?? []).map((o) => o.source_id)).size;
  const handleAddToLibrary = async () => {
    setLibraryBusy(true);
    setLibraryNotice(null);
    try {
      const game = await addGameToLibrary(appId);
      setLibraryGame(game);
      setInLibrary(true);
      setLibraryNotice(`"${gameName}" adicionado à Biblioteca.`);
    } catch (err) {
      setLibraryNotice(errorMessage(err));
    } finally {
      setLibraryBusy(false);
    }
  };

  const handleRemoveFromLibrary = async () => {
    setLibraryBusy(true);
    setLibraryNotice(null);
    try {
      await removeLibraryGame(appId);
      setLibraryGame(null);
      setInLibrary(false);
      setShowRemoveConfirm(false);
      setLibraryNotice(`"${gameName}" removido da Biblioteca.`);
    } catch (err) {
      setLibraryNotice(errorMessage(err));
    } finally {
      setLibraryBusy(false);
    }
  };

  // Configurar Save: sem vínculo local, adiciona à Biblioteca antes de
  // abrir o modal — nunca falha por registro inexistente.
  const handleOpenSaveConfig = async () => {
    setLibraryNotice(null);
    setLibraryBusy(true);
    try {
      let game = libraryGame;
      if (!game) {
        try {
          const list = await listLibraryGames();
          game = list.find((g) => g.steam_app_id === appId) ?? null;
        } catch {
          game = null;
        }
      }
      if (!game) {
        game = await addGameToLibrary(appId);
        setLibraryGame(game);
        setInLibrary(true);
      }
      setShowSaveConfig(true);
    } catch (err) {
      setLibraryNotice(errorMessage(err));
    } finally {
      setLibraryBusy(false);
    }
  };

  const downloadOption = async (item: SourceItem, uri: string) => {
    const info = classifyURI(uri);
    setDownloadingKey(`${item.id}:${uri}`);
    setDownloadFeedback(null);
    try {
      await startDownload(item.raw_title, uri, item.steam_app_id ?? appId);
      setDownloadFeedback(
        info.protocol === "http"
          ? `Download via ${info.label} iniciado. Acompanhe em Downloads.`
          : "Download via Torrent iniciado. Acompanhe em Downloads.",
      );
    } catch (err) {
      setDownloadFeedback(errorMessage(err));
    } finally {
      setDownloadingKey(null);
    }
  };

  const catalog = detailCatalog;
  const savePaths = parseStringArray(catalog?.save_paths_win_json);
  const screenshots = parseStringArray(catalog?.screenshots_json);
  const banner = catalog?.banner_url || catalog?.cover_url || fallbackCover;
  const genres = parseStringArray(catalog?.genres_json);
  const options = detailOptions ?? [];
  return (
      <div className="flex min-w-0 flex-col gap-gutter-2xl">
        <div className="sticky top-0 z-20 flex min-w-0 items-center gap-gutter-md bg-canvas/85 px-2 py-2 backdrop-blur-md">
          <button
            type="button"
            onClick={onBack}
            className="inline-flex shrink-0 items-center gap-gutter-sm text-label-lg font-semibold text-on-surface-variant transition-colors hover:text-on-surface"
          >
            <ArrowLeft size={18} /> {origin === "library" ? "Voltar para Biblioteca" : "Voltar para Explorar"}
          </button>
          <span className="min-w-0 truncate text-title-md font-semibold text-on-surface" title={gameName}>
            {gameName}
          </span>
        </div>

        <section className="relative h-64 w-full overflow-hidden rounded-md border border-mesh-border bg-surface-variant">
          {banner ? (
            <FadeImg key={banner} src={banner} alt={gameName} className="h-full w-full object-cover" />
          ) : (
            <CoverImage title={gameName} />
          )}
          <div className="absolute inset-0 bg-gradient-to-t from-[#0d0b14] via-[#0d0b14]/85 to-[#0d0b14]/35" />
          <div className="absolute inset-0 bg-gradient-to-r from-[#0d0b14]/95 via-[#0d0b14]/70 to-transparent" />
          <div className="absolute inset-y-0 left-0 flex max-w-2xl flex-col justify-end p-section">
            <div className="mb-gutter-sm flex flex-wrap gap-gutter-sm">
              {genres.map((item) => (
                <span
                  key={item}
                  className="rounded-sm border border-mesh-border bg-[#0d0b14]/70 px-2.5 py-0.5 text-label-sm text-on-surface backdrop-blur-md"
                >
                  {item}
                </span>
              ))}
              {activeSourcesCount > 0 && (
                <span className="rounded-sm border border-primary-glow/50 bg-[#0d0b14]/70 px-2.5 py-0.5 font-mono text-mono-sm text-secondary-soft tabular-nums backdrop-blur-md">
                  {options.length} {options.length === 1 ? "opção" : "opções"} em {activeSourcesCount}{" "}
                  {activeSourcesCount === 1 ? "fonte ativa" : "fontes ativas"}
                </span>
              )}
            </div>
            <h1 className="text-shadow-hero text-display-lg font-bold text-on-background">{gameName}</h1>
            {catalog?.description && (
              <p className="mt-gutter-sm line-clamp-3 max-w-prose text-body-md text-on-surface/85">
                {catalog.description}
              </p>
            )}
            <div className="mt-gutter-md flex flex-wrap gap-gutter-md">
              {inLibrary ? (
                <>
                  <PrimaryButton disabled={!onGoToLibrary} onClick={() => onGoToLibrary?.()}>
                    <Check size={17} /> Na Biblioteca ✓
                  </PrimaryButton>
                  <SecondaryButton
                    aria-label={`Remover ${gameName} da biblioteca`}
                    title="Remover da biblioteca"
                    disabled={libraryBusy}
                    onClick={() => setShowRemoveConfirm(true)}
                  >
                    <Trash2 size={16} />
                  </SecondaryButton>
                </>
              ) : (
                <PrimaryButton
                  disabled={libraryBusy || inLibrary === null}
                  onClick={() => void handleAddToLibrary()}
                >
                  <BookmarkPlus size={17} /> {libraryBusy ? "Adicionando…" : "Adicionar à Biblioteca"}
                </PrimaryButton>
              )}
              <SecondaryButton disabled={libraryBusy} onClick={() => void handleOpenSaveConfig()}>
                <Cloud size={17} /> Configurar Save
              </SecondaryButton>
            </div>
          </div>
        </section>

        {downloadFeedback && (
          <p className="rounded-control border border-mesh-border bg-surface-variant px-gutter-lg py-gutter-md text-body-md text-on-surface">
            {downloadFeedback}
          </p>
        )}

        {libraryNotice && (
          <p className="rounded-control border border-success/40 bg-success/10 px-gutter-lg py-gutter-md text-body-md text-success">
            {libraryNotice}
          </p>
        )}

        {showRemoveConfirm && (
          <ConfirmModal
            title={`Remover "${gameName}" da biblioteca?`}
            description="Apenas o vínculo local será removido — os arquivos do jogo e os saves na nuvem não serão apagados."
            confirmLabel="Remover da biblioteca"
            destructive
            busy={libraryBusy}
            onConfirm={() => void handleRemoveFromLibrary()}
            onClose={() => setShowRemoveConfirm(false)}
          />
        )}

        {showSaveConfig && libraryGame && (
          <SaveConfigModal
            game={libraryGame}
            onClose={() => setShowSaveConfig(false)}
            onSaved={(game) => {
              setLibraryGame(game);
              setInLibrary(true);
            }}
          />
        )}

        <div className="grid min-w-0 gap-gutter-2xl lg:grid-cols-[280px_minmax(0,1fr)]">
          <aside className="flex min-w-0 flex-col gap-gutter-lg">
            <div className="rounded-md border border-mesh-border bg-surface p-gutter-lg">
              <h2 className="text-label-sm font-semibold tracking-wider text-text-muted uppercase">Metadados</h2>
              <dl className="mt-gutter-md flex flex-col gap-gutter-md text-body-md">
                <div>
                  <dt className="text-on-surface-variant">Desenvolvedor</dt>
                  <dd className="font-semibold text-on-surface">{catalog?.developer || "—"}</dd>
                </div>
                <div>
                  <dt className="text-on-surface-variant">Ano de lançamento</dt>
                  <dd className="font-semibold text-on-surface tabular-nums">
                    {catalog?.release_year ?? "—"}
                  </dd>
                </div>
                <div>
                  <dt className="text-on-surface-variant">Gêneros</dt>
                  <dd className="font-semibold text-on-surface">
                    {genres.length > 0 ? genres.join(" • ") : "—"}
                  </dd>
                </div>
                {libraryGame && (
                  <div>
                    <dt className="text-on-surface-variant">Tempo jogado</dt>
                    <dd className="font-mono font-semibold text-on-surface tabular-nums">
                      {formatPlaytime(libraryGame.playtime_minutes)}
                    </dd>
                  </div>
                )}
              </dl>
            </div>

            <div className="rounded-md border border-mesh-border bg-surface p-gutter-lg">
              <h2 className="flex items-center gap-gutter-sm text-label-sm font-semibold tracking-wider text-text-muted uppercase">
                <HardDrive size={14} /> Caminhos de save conhecidos
              </h2>
              {savePaths.length > 0 ? (
                <ul className="mt-gutter-md flex flex-col gap-gutter-sm">
                  {savePaths.map((path) => (
                    <li
                      key={path}
                      className="min-w-0 rounded-sm border border-mesh-border bg-surface-variant/60 px-2 py-1"
                    >
                      <span className="block truncate font-mono text-xs text-on-surface-variant" title={path}>
                        {path}
                      </span>
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="mt-gutter-md text-body-sm text-on-surface-variant">
                  Nenhum caminho de save conhecido no catálogo para este jogo.
                </p>
              )}
            </div>

            {screenshots.length > 0 && (
              <div className="rounded-md border border-mesh-border bg-surface p-gutter-lg">
                <h2 className="text-label-sm font-semibold tracking-wider text-text-muted uppercase">Capturas</h2>
                <div className="mt-gutter-md grid grid-cols-2 gap-gutter-sm">
                  {screenshots.slice(0, 4).map((src) => (
                    <FadeImg key={src} src={src} alt="" className="aspect-video w-full rounded-sm object-cover" />
                  ))}
                </div>
              </div>
            )}
          </aside>

          <section id="opcoes-download" className="flex min-w-0 flex-col gap-gutter-md">
            <h2 className="text-headline-md font-bold text-on-surface">
              Opções Disponíveis{" "}
              <span className="text-body-md font-normal text-on-surface-variant">(Fontes Ativas)</span>
            </h2>
            <p className="-mt-gutter-sm font-mono text-mono-sm text-on-surface-variant tabular-nums">
              {detailOptions === null ? "Carregando opções…" : `${options.length} releases indexados`}
            </p>
            {detailOptions !== null && options.length === 0 ? (
              <div className="flex flex-col items-start gap-gutter-md rounded-md border border-mesh-border bg-surface p-gutter-lg">
                <p className="text-body-md text-on-surface-variant">
                  Nenhuma das suas fontes ativas possui este jogo — ative mais fontes na aba Fontes.
                </p>
                {onGoToSources && (
                  <SecondaryButton onClick={onGoToSources}>
                    <Network size={16} /> Ir para Fontes
                  </SecondaryButton>
                )}
              </div>
            ) : (
              options.map((item) => {
                const sourceName = sourceNames.get(item.source_id) ?? "Fonte local";
                const uris = parseStringArray(item.uris_json);
                return (
                  <article
                    key={item.id}
                    className="flex min-w-0 flex-wrap items-center justify-between gap-gutter-lg rounded-md border border-mesh-border bg-surface p-gutter-lg"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-gutter-sm">
                        <span className="rounded-sm border border-primary-glow/40 bg-primary/20 px-2 py-0.5 text-label-sm font-semibold text-secondary-soft">
                          {sourceName}
                        </span>
                        <span className="font-mono text-mono-sm text-on-surface-variant tabular-nums">
                          {item.file_size || "—"} • {formatDate(item.upload_date)}
                        </span>
                        {uris.map((uri) => {
                          const info = classifyURI(uri);
                          return (
                            <span
                              key={uri}
                              className={
                                info.protocol === "http"
                                  ? "rounded-sm border border-secondary/40 bg-primary/20 px-2 py-0.5 text-label-sm font-semibold text-secondary-soft"
                                  : "rounded-sm border border-mesh-border bg-surface-variant px-2 py-0.5 text-label-sm font-semibold text-on-surface-variant"
                              }
                            >
                              {info.label}
                            </span>
                          );
                        })}
                      </div>
                      <h3 className="mt-gutter-xs truncate font-mono text-mono-md text-on-surface" title={item.raw_title}>
                        {item.raw_title}
                      </h3>
                    </div>
                    <div className="flex shrink-0 flex-col gap-gutter-sm">
                      {uris.length === 0 ? (
                        <PrimaryButton disabled>Sem URI válida</PrimaryButton>
                      ) : (
                        uris.map((uri) => {
                          const info = classifyURI(uri);
                          const busy = downloadingKey === `${item.id}:${uri}`;
                          return (
                            <PrimaryButton key={uri} disabled={busy} onClick={() => void downloadOption(item, uri)}>
                              <Download size={16} />{" "}
                              {busy
                                ? "Iniciando…"
                                : info.protocol === "torrent"
                                  ? "Baixar via Torrent"
                                  : `Baixar via ${info.label}`}
                            </PrimaryButton>
                          );
                        })
                      )}
                    </div>
                  </article>
                );
              })
            )}
          </section>
        </div>
      </div>
    );
}

function SaveConfigModal({
  game,
  onClose,
  onSaved,
}: {
  game: LibraryGame;
  onClose: () => void;
  onSaved?: (game: LibraryGame) => void;
}) {
  const [resolvedDir, setResolvedDir] = useState("");
  const [customPath, setCustomPath] = useState(game.custom_save_path);
  // Último caminho persistido no SQLite (evita re-salvar sem mudança e
  // detecta edições ainda não salvas antes de restaurar).
  const [savedPath, setSavedPath] = useState(game.custom_save_path);
  const [autoSave, setAutoSave] = useState(game.auto_cloud_save);
  const [snapshots, setSnapshots] = useState<GameSnapshotsResponse | null>(null);
  const [snapError, setSnapError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  const loadSnapshots = useCallback(async () => {
    try {
      setSnapshots(await listGameCloudSaves(game.steam_app_id));
      setSnapError(null);
    } catch (err) {
      if (isNotFoundError(err)) {
        setSnapshots({ steam_app_id: game.steam_app_id, save_paths_win: [], snapshots: [] });
        setSnapError(null);
      } else {
        setSnapError(errorMessage(err));
      }
    }
  }, [game.steam_app_id]);

  useEffect(() => {
    let cancelled = false;
    resolveGameSaveDir(game.steam_app_id)
      .then((dir) => {
        if (!cancelled) setResolvedDir(dir);
      })
      .catch(() => undefined);
    void loadSnapshots();
    return () => {
      cancelled = true;
    };
  }, [game.steam_app_id, loadSnapshots]);

  const persist = async (patch: { customPath?: string; auto?: boolean }) => {
    const nextCustom = patch.customPath ?? customPath;
    const nextAuto = patch.auto ?? autoSave;
    const saved = await saveLibraryGame({
      steam_app_id: game.steam_app_id,
      title: game.title,
      exe_path: game.exe_path,
      launch_args: game.launch_args,
      custom_save_path: nextCustom,
      auto_cloud_save: nextAuto,
    });
    setCustomPath(saved.custom_save_path);
    setSavedPath(saved.custom_save_path);
    setAutoSave(saved.auto_cloud_save);
    onSaved?.(saved);
    // Atualiza a PASTA DE SAVE RESOLVIDA imediatamente com o valor
    // salvo e, em seguida, com a resolução oficial do backend.
    setResolvedDir(saved.custom_save_path);
    try {
      setResolvedDir(await resolveGameSaveDir(game.steam_app_id));
    } catch {
      setResolvedDir(saved.custom_save_path);
    }
    return saved;
  };

  const handleSavePath = async () => {
    setBusy("save");
    // Limpa qualquer banner de erro anterior do modal antes de salvar.
    setError(null);
    setSnapError(null);
    setNotice(null);
    try {
      await persist({});
      setNotice("Pasta de save salva.");
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(null);
    }
  };

  const handleToggleAuto = async (next: boolean) => {
    setAutoSave(next);
    setBusy("auto");
    setError(null);
    try {
      await persist({ auto: next });
    } catch (err) {
      setAutoSave(!next);
      setError(errorMessage(err));
    } finally {
      setBusy(null);
    }
  };

  const handlePickDir = async () => {
    try {
      const path = await selectDirectory();
      if (path) setCustomPath(path);
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  const handleBackup = async () => {
    setBusy("backup");
    setError(null);
    setNotice(null);
    try {
      await backupSaveNow(game.steam_app_id);
      setNotice("Backup enviado para a nuvem.");
      await loadSnapshots();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(null);
    }
  };

  const handleRestore = async (snapshotID: string) => {
    setBusy(`restore-${snapshotID}`);
    setError(null);
    setNotice(null);
    try {
      // Autosave: caminho digitado no input mas ainda não salvo é
      // persistido antes da restauração (o backend resolve a pasta
      // lendo o SQLite).
      if (customPath.trim() !== "" && customPath !== savedPath) {
        await persist({});
      }
      await restoreCloudSave(game.steam_app_id, snapshotID);
      setNotice("Save restaurado da nuvem (backup preventivo guardado localmente).");
      await loadSnapshots();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(null);
    }
  };

  const shownDir = resolvedDir || customPath;
  const snapshotList = snapshots?.snapshots ?? [];

  return (
    <Modal
      title={`Configurar Save — ${game.title}`}
      subtitle="Pasta de save local e sincronização com a nuvem Mesh."
      wide
      onClose={busy ? () => undefined : onClose}
      footer={
        <>
          <SecondaryButton disabled={Boolean(busy)} onClick={onClose}>
            Fechar
          </SecondaryButton>
          <PrimaryButton disabled={Boolean(busy)} onClick={() => void handleSavePath()}>
            {busy === "save" ? "Salvando…" : "Salvar caminho"}
          </PrimaryButton>
        </>
      }
    >
      <div className="flex min-w-0 flex-col gap-gutter-lg">
        <div className="min-w-0 rounded-control border border-mesh-border bg-surface px-gutter-lg py-gutter-md">
          <p className="text-label-sm font-semibold tracking-wider text-text-muted uppercase">
            Pasta de save resolvida
          </p>
          {shownDir ? (
            <p className="mt-1 truncate font-mono text-mono-md text-on-surface" title={shownDir}>
              {shownDir}
            </p>
          ) : (
            <p className="mt-1 text-body-sm text-on-surface-variant">
              Nenhuma pasta conhecida no catálogo — escolha uma pasta manualmente abaixo.
            </p>
          )}
          {game.custom_save_path && (
            <p className="mt-1 font-mono text-mono-sm text-on-surface-variant tabular-nums">
              Customizada: <span className="text-on-surface">{game.custom_save_path}</span>
            </p>
          )}
        </div>

        <div className="grid min-w-0 gap-gutter-md md:grid-cols-[1fr_auto] md:items-end">
          <TextField
            label="Pasta de save customizada (vazia = detectar pelo catálogo)"
            mono
            placeholder="C:\\Users\\voce\\Saved Games\\MeuJogo"
            value={customPath}
            onChange={(event) => setCustomPath(event.target.value)}
          />
          <SecondaryButton disabled={Boolean(busy)} onClick={() => void handlePickDir()}>
            <FolderOpen size={16} /> Selecionar pasta…
          </SecondaryButton>
        </div>

        <div className="flex items-center justify-between gap-gutter-lg rounded-control border border-mesh-border bg-surface px-gutter-lg py-gutter-md">
          <div className="min-w-0">
            <p className="text-label-lg font-semibold text-on-surface">Backup automático na nuvem</p>
            <p className="text-body-sm text-on-surface-variant">
              Verifica conflito antes de jogar e sincroniza o save ao encerrar a sessão.
            </p>
          </div>
          <Switch
            checked={autoSave}
            disabled={busy === "auto"}
            onChange={(next) => void handleToggleAuto(next)}
            label="Backup automático na nuvem"
          />
        </div>

        {notice && (
          <p className="rounded-control border border-success/40 bg-success/10 px-gutter-lg py-gutter-md text-body-sm text-success">
            {notice}
          </p>
        )}
        {error && (
          <p className="rounded-control border border-error/40 bg-error/10 px-gutter-lg py-gutter-md text-body-sm text-error">
            {error}
          </p>
        )}

        <div className="flex min-w-0 flex-col gap-gutter-sm">
          <div className="flex flex-wrap items-center justify-between gap-gutter-md">
            <h3 className="text-label-sm font-semibold tracking-wider text-text-muted uppercase">
              Cloud Saves na nuvem
            </h3>
            <SecondaryButton disabled={Boolean(busy)} onClick={() => void handleBackup()} className="px-gutter-md py-1.5">
              <CloudUpload size={14} /> {busy === "backup" ? "Enviando…" : "Fazer Backup Agora"}
            </SecondaryButton>
          </div>
          {snapError ? (
            <p className="text-body-sm text-on-surface-variant">
              Não foi possível listar os saves da nuvem ({snapError}). A configuração local acima
              continua funcionando.
            </p>
          ) : snapshotList.length === 0 ? (
            <p className="text-body-sm text-on-surface-variant">
              Nenhum snapshot na nuvem ainda — use “Fazer Backup Agora” para enviar o primeiro save.
            </p>
          ) : (
            <ul className="flex min-w-0 flex-col gap-gutter-sm">
              {snapshotList.map((snapshot) => (
                <li
                  key={snapshot.id}
                  className="flex min-w-0 flex-wrap items-center justify-between gap-gutter-md rounded-control border border-mesh-border bg-surface px-gutter-lg py-gutter-sm"
                >
                  <span className="min-w-0 font-mono text-mono-sm text-on-surface-variant tabular-nums">
                    {formatDateTime(snapshot.created_at)} • {formatBytes(snapshot.size_bytes)} •{" "}
                    {shortHash(snapshot.sha256)}
                    {snapshot.note ? ` • ${snapshot.note}` : ""}
                  </span>
                  <SecondaryButton
                    className="shrink-0 px-gutter-md py-1.5"
                    disabled={Boolean(busy)}
                    onClick={() => void handleRestore(snapshot.id)}
                  >
                    <RefreshCw size={14} /> {busy === `restore-${snapshot.id}` ? "Restaurando…" : "Restaurar"}
                  </SecondaryButton>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </Modal>
  );
}
