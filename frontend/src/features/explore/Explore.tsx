import { useCallback, useEffect, useRef, useState } from "react";
import {
  ArrowLeft,
  BookmarkPlus,
  Check,
  ChevronLeft,
  ChevronRight,
  Cloud,
  CloudUpload,
  Download,
  FolderOpen,
  HardDrive,
  Network,
  RefreshCw,
  Search,
  Trash2,
} from "lucide-react";
import {
  addGameToLibrary,
  backupSaveNow,
  getCatalogGameDetails,
  getExploreGames,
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
  type ExploreGame,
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
  isNotFoundError,
  parseStringArray,
  resetMainScroll,
  shortHash,
} from "../../shared/utils/format";

const GENRES = ["Todos", "RPG", "Ação", "Aventura", "Indie", "Estratégia", "Simulação", "Esportes"] as const;

/** Janela de páginas numeradas (1 … atual±1 … última) para a paginação. */
function pageWindow(current: number, total: number): Array<number | "…"> {
  if (total <= 7) {
    return Array.from({ length: total }, (_, i) => i + 1);
  }
  const pages = [...new Set([1, total, current - 1, current, current + 1])]
    .filter((p) => p >= 1 && p <= total)
    .sort((a, b) => a - b);
  const out: Array<number | "…"> = [];
  for (let i = 0; i < pages.length; i++) {
    if (i > 0 && pages[i] - pages[i - 1] > 1) out.push("…");
    out.push(pages[i]);
  }
  return out;
}
const PAGE_SIZE = 24;
const numberPtBR = new Intl.NumberFormat("pt-BR");

function CoverImage({ src, title }: { src?: string; title: string }) {
  if (src) {
    return <img src={src} alt={title} className="h-full w-full object-cover" loading="lazy" />;
  }
  return (
    <div className="flex h-full w-full items-center justify-center bg-gradient-to-br from-primary/50 via-surface-elevated to-canvas p-gutter-md">
      <span className="text-center font-display text-display-lg-mobile font-bold text-secondary-soft">
        {title.slice(0, 1).toUpperCase()}
      </span>
    </div>
  );
}

interface ExploreProps {
  /** Incrementa a cada catalog/sources sync-finished: recarrega na hora. */
  refreshTick?: number;
  onGoToSources?: () => void;
  onGoToLibrary?: () => void;
}

/**
 * Explorar unificado Catalog-First: 100% catalog_cache local (popularidade
 * DESC, paginação real), com badge de fontes apenas quando há fonte ativa.
 */
export function Explore({ refreshTick = 0, onGoToSources, onGoToLibrary }: ExploreProps) {
  const [query, setQuery] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  const [genre, setGenre] = useState<string>("Todos");
  const [onlyWithSources, setOnlyWithSources] = useState(false);
  const [pageIndex, setPageIndex] = useState(0);
  const [items, setItems] = useState<ExploreGame[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [selected, setSelected] = useState<ExploreGame | null>(null);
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

  const searchRef = useRef<HTMLInputElement>(null);

  // Debounce da busca (250ms) + atalho Ctrl+K.
  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQuery(query), 250);
    return () => window.clearTimeout(timer);
  }, [query]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        searchRef.current?.focus();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  useEffect(() => {
    let cancelled = false;
    listSources()
      .then((sources) => {
        if (!cancelled) setSourceNames(new Map(sources.map((s) => [s.id, s.name])));
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [refreshTick]);

  // Filtro novo volta para a primeira página.
  useEffect(() => {
    setPageIndex(0);
  }, [debouncedQuery, genre, onlyWithSources]);

  // Abrir/fechar detalhes ou trocar de página sempre volta ao topo do
  // container único de scroll.
  useEffect(() => {
    resetMainScroll();
  }, [selected, pageIndex]);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    getExploreGames(
      debouncedQuery,
      genre === "Todos" ? "" : genre,
      onlyWithSources,
      PAGE_SIZE,
      pageIndex * PAGE_SIZE,
    )
      .then((page) => {
        if (cancelled) return;
        setItems(page.items);
        setTotal(page.total);
        setError(null);
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(errorMessage(err));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [debouncedQuery, genre, onlyWithSources, pageIndex, refreshTick]);

  const openGame = (game: ExploreGame) => {
    setSelected(game);
    setDetailCatalog(null);
    setDetailOptions(null);
    setDownloadFeedback(null);
    setInLibrary(null);
    setLibraryGame(null);
    setLibraryNotice(null);
    setShowRemoveConfirm(false);
    setShowSaveConfig(false);
    listLibraryGames()
      .then((list) => {
        const found = list.find((g) => g.steam_app_id === game.steam_app_id) ?? null;
        setLibraryGame(found);
        setInLibrary(Boolean(found));
      })
      .catch(() => setInLibrary(false));
    getCatalogGameDetails(game.steam_app_id)
      .then((detail) => {
        setDetailCatalog(detail.catalog ?? null);
        setDetailOptions(detail.options);
      })
      .catch(() => {
        setDetailOptions([]);
      });
  };

  const handleAddToLibrary = async () => {
    if (!selected) return;
    setLibraryBusy(true);
    setLibraryNotice(null);
    try {
      const game = await addGameToLibrary(selected.steam_app_id);
      setLibraryGame(game);
      setInLibrary(true);
      setLibraryNotice(`"${selected.name}" adicionado à Biblioteca.`);
    } catch (err) {
      setLibraryNotice(errorMessage(err));
    } finally {
      setLibraryBusy(false);
    }
  };

  const handleRemoveFromLibrary = async () => {
    if (!selected) return;
    setLibraryBusy(true);
    setLibraryNotice(null);
    try {
      await removeLibraryGame(selected.steam_app_id);
      setLibraryGame(null);
      setInLibrary(false);
      setShowRemoveConfirm(false);
      setLibraryNotice(`"${selected.name}" removido da Biblioteca.`);
    } catch (err) {
      setLibraryNotice(errorMessage(err));
    } finally {
      setLibraryBusy(false);
    }
  };

  // Configurar Save: sem vínculo local, adiciona à Biblioteca antes de
  // abrir o modal — nunca falha por registro inexistente.
  const handleOpenSaveConfig = async () => {
    if (!selected) return;
    setLibraryNotice(null);
    setLibraryBusy(true);
    try {
      let game = libraryGame;
      if (!game) {
        try {
          const list = await listLibraryGames();
          game = list.find((g) => g.steam_app_id === selected.steam_app_id) ?? null;
        } catch {
          game = null;
        }
      }
      if (!game) {
        game = await addGameToLibrary(selected.steam_app_id);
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
      await startDownload(item.raw_title, uri, item.steam_app_id ?? selected?.steam_app_id);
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

  if (selected) {
    const catalog = detailCatalog;
    const savePaths = parseStringArray(catalog?.save_paths_win_json);
    const screenshots = parseStringArray(catalog?.screenshots_json);
    const banner = catalog?.banner_url || selected.header_url || selected.banner_url || selected.cover_url;
    const genres = selected.genres.length > 0 ? selected.genres : parseStringArray(catalog?.genres_json);
    const options = detailOptions ?? [];
    return (
      <div className="flex min-w-0 flex-col gap-gutter-2xl">
        <div className="sticky top-0 z-20 flex min-w-0 items-center gap-gutter-md bg-canvas/85 px-2 py-2 backdrop-blur-md">
          <button
            type="button"
            onClick={() => setSelected(null)}
            className="inline-flex shrink-0 items-center gap-gutter-sm text-label-lg font-semibold text-on-surface-variant transition-colors hover:text-on-surface"
          >
            <ArrowLeft size={18} /> Voltar para Explorar
          </button>
          <span className="min-w-0 truncate text-title-md font-semibold text-on-surface" title={selected.name}>
            {selected.name}
          </span>
        </div>

        <section className="relative h-64 w-full overflow-hidden rounded-md border border-mesh-border bg-surface-variant">
          {banner ? (
            <img src={banner} alt={selected.name} className="h-full w-full object-cover" />
          ) : (
            <CoverImage title={selected.name} />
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
              {selected.active_sources > 0 && (
                <span className="rounded-sm border border-primary-glow/50 bg-[#0d0b14]/70 px-2.5 py-0.5 font-mono text-mono-sm text-secondary-soft tabular-nums backdrop-blur-md">
                  {options.length} {options.length === 1 ? "opção" : "opções"} em {selected.active_sources}{" "}
                  {selected.active_sources === 1 ? "fonte ativa" : "fontes ativas"}
                </span>
              )}
            </div>
            <h1 className="text-display-lg font-bold text-on-background">{selected.name}</h1>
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
                    aria-label={`Remover ${selected.name} da biblioteca`}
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
            title={`Remover "${selected.name}" da biblioteca?`}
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
                    {selected.release_year ?? catalog?.release_year ?? "—"}
                  </dd>
                </div>
                <div>
                  <dt className="text-on-surface-variant">Gêneros</dt>
                  <dd className="font-semibold text-on-surface">
                    {genres.length > 0 ? genres.join(" • ") : "—"}
                  </dd>
                </div>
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
                    <img key={src} src={src} alt="" className="aspect-video w-full rounded-sm object-cover" loading="lazy" />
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

  const featured = items.find((item) => item.header_url || item.banner_url);
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE));

  return (
    <div className="flex flex-col gap-gutter-2xl">
      <div>
        <h1 className="text-headline-lg font-bold text-on-surface">Explorar</h1>
        <p className="mt-1 text-body-md text-on-surface-variant">
          Catálogo oficial do Mesh sincronizado neste aparelho — busca instantânea, sem esperar rede.
        </p>
      </div>

      <div className="flex flex-wrap items-end justify-between gap-gutter-lg">
        <label className="relative block w-full max-w-xl">
          <Search size={18} className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-on-surface-variant" aria-hidden="true" />
          <input
            ref={searchRef}
            type="search"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="Buscar jogos no catálogo..."
            className="w-full rounded-control border border-mesh-border bg-surface-variant py-2.5 pr-16 pl-10 text-body-md text-on-surface outline-none placeholder:text-on-surface-variant focus:border-secondary focus:ring-1 focus:ring-secondary"
          />
          <kbd className="absolute top-1/2 right-2.5 -translate-y-1/2 rounded-sm border border-mesh-border bg-surface px-1.5 py-0.5 font-mono text-mono-sm text-on-surface-variant">
            Ctrl + K
          </kbd>
        </label>
        <div className="flex items-center gap-gutter-md">
          <span className="text-label-lg font-semibold text-on-surface-variant">Somente com fontes ativas</span>
          <Switch
            checked={onlyWithSources}
            onChange={setOnlyWithSources}
            label="Somente jogos com fontes ativas"
          />
        </div>
      </div>

      {!debouncedQuery && pageIndex === 0 && featured && (
        <section className="relative h-[300px] w-full overflow-hidden rounded-md border border-mesh-border bg-surface-variant">
          <img src={featured.header_url || featured.banner_url} alt={featured.name} className="h-full w-full object-cover" />
          <div className="absolute inset-0 bg-gradient-to-r from-background via-background/85 to-transparent" />
          <div className="absolute inset-0 bg-gradient-to-t from-background/90 via-transparent to-transparent" />
          <div className="absolute inset-y-0 left-0 flex max-w-xl flex-col justify-end gap-gutter-md p-section">
            <div className="flex flex-wrap gap-gutter-sm">
              {featured.genres.slice(0, 3).map((item) => (
                <span key={item} className="rounded-sm border border-primary-glow/50 bg-primary/30 px-2.5 py-0.5 text-label-sm text-secondary-soft">
                  {item}
                </span>
              ))}
              {featured.active_sources > 0 && (
                <span className="rounded-sm border border-mesh-border bg-surface-variant/80 px-2.5 py-0.5 font-mono text-mono-sm text-on-surface tabular-nums">
                  {featured.active_sources} {featured.active_sources === 1 ? "fonte ativa" : "fontes ativas"}
                </span>
              )}
            </div>
            <h2 className="text-display-lg font-bold text-on-background">{featured.name}</h2>
            <div>
              <PrimaryButton onClick={() => openGame(featured)}>
                <Download size={17} /> Ver Opções de Download
              </PrimaryButton>
            </div>
          </div>
        </section>
      )}

      <section className="flex flex-wrap items-center gap-gutter-sm" role="tablist" aria-label="Filtrar por gênero">
        {GENRES.map((item) => (
          <button
            key={item}
            type="button"
            role="tab"
            aria-selected={genre === item}
            onClick={() => setGenre(item)}
            className={`rounded-control px-gutter-lg py-1.5 text-label-lg font-semibold transition-colors ${
              genre === item
                ? "border border-primary-glow/50 bg-primary text-on-primary"
                : "border border-mesh-border bg-surface-variant text-on-surface-variant hover:bg-surface-elevated hover:text-on-surface"
            }`}
          >
            {item}
          </button>
        ))}
      </section>

      {error && (
        <p className="rounded-control border border-error/40 bg-error/10 px-gutter-lg py-gutter-md text-body-md text-error">
          Não foi possível carregar o catálogo: {error}
        </p>
      )}

      {loading ? (
        <p className="py-section text-center text-body-md text-on-surface-variant">Carregando catálogo…</p>
      ) : items.length === 0 ? (
        <p className="rounded-md border border-mesh-border bg-surface p-section text-center text-body-md text-on-surface-variant">
          {onlyWithSources
            ? "Nenhum jogo do catálogo está nas suas fontes ativas para esta busca. Ative mais fontes na aba Fontes."
            : "Nenhum jogo no catálogo local para esta busca. Sincronize o catálogo na aba Fontes (Sincronizar Tudo)."}
        </p>
      ) : (
        <>
          <section aria-label="Jogos" className="grid grid-cols-2 gap-gutter-xl md:grid-cols-3 lg:grid-cols-5">
            {items.map((game) => (
              <button
                key={game.steam_app_id}
                type="button"
                onClick={() => openGame(game)}
                className="group flex h-full flex-col overflow-hidden rounded-md border border-mesh-border bg-surface-variant text-left transition-all duration-150 hover:-translate-y-1 hover:border-primary-glow"
              >
                <div className="relative aspect-[2/3] w-full bg-surface-elevated">
                  <CoverImage src={game.cover_url} title={game.name} />
                  {game.active_sources > 0 && (
                    <span className="absolute top-2.5 right-2.5 rounded-sm border border-mesh-border bg-background/85 px-2 py-0.5 font-mono text-mono-sm text-secondary-soft tabular-nums backdrop-blur-md">
                      {game.active_sources} {game.active_sources === 1 ? "fonte" : "fontes"}
                    </span>
                  )}
                </div>
                <div className="flex flex-1 flex-col justify-between p-gutter-md">
                  <h2 className="text-title-md font-semibold text-on-surface transition-colors group-hover:text-secondary-soft">
                    {game.name}
                  </h2>
                  <p className="mt-1 truncate text-body-sm text-on-surface-variant">
                    {[...game.genres.slice(0, 2), game.release_year ? String(game.release_year) : null]
                      .filter(Boolean)
                      .join(" • ") || "—"}
                  </p>
                </div>
              </button>
            ))}
          </section>

          <div className="flex flex-wrap items-center justify-between gap-gutter-md">
            <p className="font-mono text-mono-md text-on-surface-variant tabular-nums">
              Mostrando {total === 0 ? 0 : pageIndex * PAGE_SIZE + 1}–
              {Math.min(total, (pageIndex + 1) * PAGE_SIZE)} de {numberPtBR.format(total)} jogos • Página{" "}
              {pageIndex + 1} de {totalPages}
            </p>
            <div className="flex flex-wrap items-center gap-gutter-sm" role="navigation" aria-label="Paginação do catálogo">
              <SecondaryButton disabled={pageIndex <= 0 || loading} onClick={() => setPageIndex((p) => Math.max(0, p - 1))}>
                <ChevronLeft size={16} /> Anterior
              </SecondaryButton>
              {pageWindow(pageIndex + 1, totalPages).map((page, i) =>
                page === "…" ? (
                  <span key={`gap-${i}`} className="px-1 text-on-surface-variant" aria-hidden="true">
                    …
                  </span>
                ) : (
                  <button
                    key={page}
                    type="button"
                    aria-current={page === pageIndex + 1 ? "page" : undefined}
                    disabled={loading}
                    onClick={() => setPageIndex(page - 1)}
                    className={
                      page === pageIndex + 1
                        ? "inline-flex h-9 min-w-9 items-center justify-center rounded-control border border-primary-glow/50 bg-primary px-2 font-mono text-mono-md font-bold text-on-primary tabular-nums"
                        : "inline-flex h-9 min-w-9 items-center justify-center rounded-control border border-mesh-border bg-surface-variant px-2 font-mono text-mono-md text-on-surface-variant tabular-nums transition-colors hover:border-primary-glow hover:text-on-surface"
                    }
                  >
                    {page}
                  </button>
                ),
              )}
              <SecondaryButton
                disabled={pageIndex + 1 >= totalPages || loading}
                onClick={() => setPageIndex((p) => p + 1)}
              >
                Próxima <ChevronRight size={16} />
              </SecondaryButton>
            </div>
          </div>
        </>
      )}
    </div>
  );
}

// --- Modal: Configurar Save (pasta resolvida, custom path, Cloud Saves) ---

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
    setAutoSave(saved.auto_cloud_save);
    onSaved?.(saved);
    try {
      setResolvedDir(await resolveGameSaveDir(game.steam_app_id));
    } catch {
      setResolvedDir(saved.custom_save_path);
    }
    return saved;
  };

  const handleSavePath = async () => {
    setBusy("save");
    setError(null);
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
