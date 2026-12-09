import { useEffect, useRef, useState } from "react";
import {
  ArrowLeft,
  BookmarkPlus,
  Cloud,
  Download,
  HardDrive,
  Search,
} from "lucide-react";
import {
  getCatalogGameDetails,
  listSources,
  searchCatalog,
  searchServerCatalog,
  startMagnetDownload,
  type CatalogGame,
  type CatalogSearchResult,
  type GameSummary,
  type SourceItem,
} from "../../shared/wails";
import { PrimaryButton, SecondaryButton } from "../../shared/components/controls";
import {
  errorMessage,
  firstMagnet,
  formatDate,
  parseStringArray,
} from "../../shared/utils/format";

type Mode = "local" | "server";

interface SelectedGame {
  appID?: number;
  title: string;
  coverURL?: string;
  bannerURL?: string;
  genres: string[];
  releaseYear?: number;
  normalizedTitle: string;
  localOptions: SourceItem[];
}

const GENRES = ["Todos", "RPG", "Ação", "Aventura", "Indie", "Estratégia", "Simulação", "Esportes"] as const;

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

export function Explore() {
  const [mode, setMode] = useState<Mode>("local");
  const [query, setQuery] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  const [genre, setGenre] = useState<string>("Todos");
  const [localResults, setLocalResults] = useState<CatalogSearchResult[]>([]);
  const [serverResults, setServerResults] = useState<GameSummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [selected, setSelected] = useState<SelectedGame | null>(null);
  const [detailCatalog, setDetailCatalog] = useState<CatalogGame | null>(null);
  const [sourceNames, setSourceNames] = useState<Map<string, string>>(new Map());
  const [downloadFeedback, setDownloadFeedback] = useState<string | null>(null);
  const [downloadingRawTitle, setDownloadingRawTitle] = useState<string | null>(null);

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
  }, []);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    const request =
      mode === "local"
        ? searchCatalog(debouncedQuery).then((groups) =>
            genre === "Todos"
              ? groups
              : groups.filter((g) =>
                  (g.genres ?? []).some((item) => item.toLowerCase() === genre.toLowerCase()),
                ),
          )
        : searchServerCatalog(debouncedQuery, genre === "Todos" ? "" : genre, 24, 0).then(
            (response) => response.items,
          );
    request
      .then((items) => {
        if (cancelled) return;
        if (mode === "local") setLocalResults(items as CatalogSearchResult[]);
        else setServerResults(items as GameSummary[]);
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
  }, [debouncedQuery, genre, mode]);

  const openLocal = (group: CatalogSearchResult) => {
    setSelected({
      appID: group.steam_app_id,
      title: group.title,
      coverURL: group.cover_url,
      bannerURL: group.banner_url,
      genres: group.genres ?? [],
      releaseYear: group.release_year,
      normalizedTitle: group.normalized_title,
      localOptions: group.items,
    });
    setDetailCatalog(null);
    setDownloadFeedback(null);
    if (group.steam_app_id) {
      getCatalogGameDetails(group.steam_app_id)
        .then((detail) => {
          if (detail.catalog) setDetailCatalog(detail.catalog);
        })
        .catch(() => undefined);
    }
  };

  const openServer = (game: GameSummary) => {
    setSelected({
      appID: game.steam_app_id,
      title: game.title,
      coverURL: game.cover_url,
      genres: game.genres ?? [],
      releaseYear: game.release_year,
      normalizedTitle: game.title.toLowerCase(),
      localOptions: [],
    });
    setDetailCatalog(null);
    setDownloadFeedback(null);
    getCatalogGameDetails(game.steam_app_id)
      .then((detail) => {
        if (detail.catalog) setDetailCatalog(detail.catalog);
        setSelected((current) =>
          current ? { ...current, localOptions: detail.options, bannerURL: detail.catalog?.banner_url } : current,
        );
      })
      .catch(() => undefined);
  };

  const downloadOption = async (item: SourceItem) => {
    const magnet = firstMagnet(item.uris_json);
    if (!magnet) {
      setDownloadFeedback("Este release não possui magnet válido.");
      return;
    }
    setDownloadingRawTitle(item.raw_title);
    setDownloadFeedback(null);
    try {
      const hash = await startMagnetDownload(item.raw_title, magnet, item.steam_app_id ?? selected?.appID);
      setDownloadFeedback(`Download iniciado (${hash.slice(0, 8)}…). Acompanhe em Downloads.`);
    } catch (err) {
      setDownloadFeedback(errorMessage(err));
    } finally {
      setDownloadingRawTitle(null);
    }
  };

  if (selected) {
    const catalog = detailCatalog;
    const savePaths = parseStringArray(catalog?.save_paths_win_json);
    const screenshots = parseStringArray(catalog?.screenshots_json);
    return (
      <div className="flex flex-col gap-gutter-2xl">
        <button
          type="button"
          onClick={() => setSelected(null)}
          className="inline-flex items-center gap-gutter-sm self-start text-label-lg font-semibold text-on-surface-variant transition-colors hover:text-on-surface"
        >
          <ArrowLeft size={18} /> Explorar
        </button>

        <section className="relative h-64 w-full overflow-hidden rounded-md border border-mesh-border bg-surface-variant">
          {selected.bannerURL || selected.coverURL ? (
            <img
              src={selected.bannerURL ?? selected.coverURL}
              alt={selected.title}
              className="h-full w-full object-cover"
            />
          ) : (
            <CoverImage title={selected.title} />
          )}
          <div className="absolute inset-0 bg-gradient-to-r from-background via-background/80 to-transparent" />
          <div className="absolute inset-0 bg-gradient-to-t from-background/90 via-transparent to-transparent" />
          <div className="absolute inset-y-0 left-0 flex max-w-2xl flex-col justify-end p-section">
            <div className="mb-gutter-sm flex flex-wrap gap-gutter-sm">
              {selected.genres.map((item) => (
                <span
                  key={item}
                  className="rounded-sm border border-mesh-border bg-surface-variant/80 px-2.5 py-0.5 text-label-sm text-on-surface-variant backdrop-blur-md"
                >
                  {item}
                </span>
              ))}
              <span className="rounded-sm border border-primary-glow/50 bg-primary/30 px-2.5 py-0.5 font-mono text-mono-sm text-secondary-soft tabular-nums">
                {selected.localOptions.length}{" "}
                {selected.localOptions.length === 1 ? "opção local" : "opções locais"}
              </span>
            </div>
            <h1 className="text-display-lg font-bold text-on-background">{selected.title}</h1>
            {catalog?.description && (
              <p className="mt-gutter-sm line-clamp-3 max-w-prose text-body-md text-on-surface-variant">
                {catalog.description}
              </p>
            )}
            <div className="mt-gutter-md flex flex-wrap gap-gutter-md">
              <PrimaryButton onClick={() => document.getElementById("opcoes-download")?.scrollIntoView({ behavior: "smooth" })}>
                <Download size={17} /> Ver Opções de Download
              </PrimaryButton>
              <SecondaryButton>
                <BookmarkPlus size={17} /> Adicionar à Biblioteca
              </SecondaryButton>
              <SecondaryButton>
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

        <div className="grid gap-gutter-2xl lg:grid-cols-[280px_1fr]">
          <aside className="flex flex-col gap-gutter-lg">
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
                    {selected.releaseYear ?? catalog?.release_year ?? "—"}
                  </dd>
                </div>
                <div>
                  <dt className="text-on-surface-variant">Gêneros</dt>
                  <dd className="font-semibold text-on-surface">
                    {selected.genres.length > 0 ? selected.genres.join(" • ") : "—"}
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
                    <li key={path} className="font-mono text-mono-sm break-all text-on-surface-variant">
                      {path}
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="mt-gutter-md text-body-sm text-on-surface-variant">
                  Nenhum caminho conhecido ainda — será detectado na Etapa 5.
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

          <section id="opcoes-download" className="flex flex-col gap-gutter-md">
            <h2 className="text-headline-md font-bold text-on-surface">
              Opções Disponíveis{" "}
              <span className="text-body-md font-normal text-on-surface-variant">(Fontes Locais)</span>
            </h2>
            <p className="-mt-gutter-sm font-mono text-mono-sm text-on-surface-variant tabular-nums">
              {selected.localOptions.length} releases indexados
            </p>
            {selected.localOptions.length === 0 ? (
              <p className="rounded-md border border-mesh-border bg-surface p-gutter-lg text-body-md text-on-surface-variant">
                Nenhum repack nas suas fontes para este jogo ainda. Sincronize uma fonte na aba
                Fontes ou baixe manualmente.
              </p>
            ) : (
              selected.localOptions.map((item) => {
                const sourceName = sourceNames.get(item.source_id) ?? "Fonte local";
                const busy = downloadingRawTitle === item.raw_title;
                return (
                  <article
                    key={item.id}
                    className="flex flex-wrap items-center justify-between gap-gutter-lg rounded-md border border-mesh-border bg-surface p-gutter-lg"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-gutter-sm">
                        <span className="rounded-sm border border-primary-glow/40 bg-primary/20 px-2 py-0.5 text-label-sm font-semibold text-secondary-soft">
                          {sourceName}
                        </span>
                        <span className="font-mono text-mono-sm text-on-surface-variant tabular-nums">
                          {item.file_size || "—"} • {formatDate(item.upload_date)}
                        </span>
                      </div>
                      <h3 className="mt-gutter-xs truncate font-mono text-mono-md text-on-surface" title={item.raw_title}>
                        {item.raw_title}
                      </h3>
                    </div>
                    <PrimaryButton disabled={busy || !firstMagnet(item.uris_json)} onClick={() => void downloadOption(item)}>
                      <Download size={16} /> {busy ? "Iniciando…" : "Baixar via Torrent"}
                    </PrimaryButton>
                  </article>
                );
              })
            )}
          </section>
        </div>
      </div>
    );
  }

  const featured = mode === "local" ? localResults[0] : undefined;

  return (
    <div className="flex flex-col gap-gutter-2xl">
      <div className="flex flex-wrap items-end justify-between gap-gutter-lg">
        <div>
          <h1 className="text-headline-lg font-bold text-on-surface">Explorar</h1>
          <p className="mt-1 text-body-md text-on-surface-variant">
            {mode === "local"
              ? "Catálogo unificado das suas fontes locais (busca instantânea FTS5)."
              : "Catálogo público indexado no mesh-server."}
          </p>
        </div>

        <div className="flex items-center gap-gutter-md">
          <div className="flex rounded-control border border-mesh-border bg-surface p-1" role="tablist" aria-label="Origem do catálogo">
            <button
              type="button"
              role="tab"
              aria-selected={mode === "local"}
              onClick={() => setMode("local")}
              className={`rounded-sm px-gutter-md py-1.5 text-label-lg font-semibold transition-colors ${mode === "local" ? "bg-primary text-on-primary" : "text-on-surface-variant hover:text-on-surface"}`}
            >
              Disponíveis nas Minhas Fontes
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={mode === "server"}
              onClick={() => setMode("server")}
              className={`rounded-sm px-gutter-md py-1.5 text-label-lg font-semibold transition-colors ${mode === "server" ? "bg-primary text-on-primary" : "text-on-surface-variant hover:text-on-surface"}`}
            >
              Catálogo do Servidor
            </button>
          </div>
        </div>
      </div>

      <label className="relative block max-w-xl">
        <Search size={18} className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-on-surface-variant" aria-hidden="true" />
        <input
          ref={searchRef}
          type="search"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          placeholder="Buscar jogos, repacks ou fontes..."
          className="w-full rounded-control border border-mesh-border bg-surface-variant py-2.5 pr-16 pl-10 text-body-md text-on-surface outline-none placeholder:text-on-surface-variant focus:border-secondary focus:ring-1 focus:ring-secondary"
        />
        <kbd className="absolute top-1/2 right-2.5 -translate-y-1/2 rounded-sm border border-mesh-border bg-surface px-1.5 py-0.5 font-mono text-mono-sm text-on-surface-variant">
          Ctrl + K
        </kbd>
      </label>

      {!debouncedQuery && featured?.banner_url && (
        <section className="relative h-[300px] w-full overflow-hidden rounded-md border border-mesh-border bg-surface-variant">
          <img src={featured.banner_url} alt={featured.title} className="h-full w-full object-cover" />
          <div className="absolute inset-0 bg-gradient-to-r from-background via-background/85 to-transparent" />
          <div className="absolute inset-0 bg-gradient-to-t from-background/90 via-transparent to-transparent" />
          <div className="absolute inset-y-0 left-0 flex max-w-xl flex-col justify-end gap-gutter-md p-section">
            <div className="flex flex-wrap gap-gutter-sm">
              {(featured.genres ?? []).slice(0, 3).map((item) => (
                <span key={item} className="rounded-sm border border-primary-glow/50 bg-primary/30 px-2.5 py-0.5 text-label-sm text-secondary-soft">
                  {item}
                </span>
              ))}
              <span className="rounded-sm border border-mesh-border bg-surface-variant/80 px-2.5 py-0.5 font-mono text-mono-sm text-on-surface tabular-nums">
                {featured.repack_count} fontes locais
              </span>
            </div>
            <h2 className="text-display-lg font-bold text-on-background">{featured.title}</h2>
            <div>
              <PrimaryButton onClick={() => openLocal(featured)}>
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
      ) : mode === "local" && localResults.length === 0 ? (
        <p className="rounded-md border border-mesh-border bg-surface p-section text-center text-body-md text-on-surface-variant">
          Nenhum jogo nas suas fontes para esta busca. Adicione e sincronize uma fonte na aba Fontes.
        </p>
      ) : mode === "server" && serverResults.length === 0 ? (
        <p className="rounded-md border border-mesh-border bg-surface p-section text-center text-body-md text-on-surface-variant">
          Nenhum jogo no catálogo do servidor para esta busca.
        </p>
      ) : (
        <section aria-label="Jogos" className="grid grid-cols-2 gap-gutter-xl md:grid-cols-3 lg:grid-cols-5">
          {mode === "local"
            ? localResults.map((group) => (
                <button
                  key={`${group.steam_app_id ?? group.normalized_title}`}
                  type="button"
                  onClick={() => openLocal(group)}
                  className="group flex h-full flex-col overflow-hidden rounded-md border border-mesh-border bg-surface-variant text-left transition-all duration-150 hover:-translate-y-1 hover:border-primary-glow"
                >
                  <div className="relative aspect-[2/3] w-full bg-surface-elevated">
                    <CoverImage src={group.cover_url} title={group.title} />
                    <span className="absolute top-2.5 right-2.5 rounded-sm border border-mesh-border bg-background/85 px-2 py-0.5 font-mono text-mono-sm text-secondary-soft tabular-nums backdrop-blur-md">
                      {group.repack_count} {group.repack_count === 1 ? "fonte" : "fontes"}
                    </span>
                  </div>
                  <div className="flex flex-1 flex-col justify-between p-gutter-md">
                    <h2 className="text-title-md font-semibold text-on-surface transition-colors group-hover:text-secondary-soft">
                      {group.title}
                    </h2>
                    <p className="mt-1 truncate text-body-sm text-on-surface-variant">
                      {[...(group.genres ?? []), group.release_year ? String(group.release_year) : null]
                        .filter(Boolean)
                        .join(" • ") || "—"}
                    </p>
                  </div>
                </button>
              ))
            : serverResults.map((game) => (
                <button
                  key={game.steam_app_id}
                  type="button"
                  onClick={() => openServer(game)}
                  className="group flex h-full flex-col overflow-hidden rounded-md border border-mesh-border bg-surface-variant text-left transition-all duration-150 hover:-translate-y-1 hover:border-primary-glow"
                >
                  <div className="relative aspect-[2/3] w-full bg-surface-elevated">
                    <CoverImage src={game.cover_url} title={game.title} />
                  </div>
                  <div className="flex flex-1 flex-col justify-between p-gutter-md">
                    <h2 className="text-title-md font-semibold text-on-surface transition-colors group-hover:text-secondary-soft">
                      {game.title}
                    </h2>
                    <p className="mt-1 truncate text-body-sm text-on-surface-variant">
                      {[...(game.genres ?? []), game.release_year ? String(game.release_year) : null]
                        .filter(Boolean)
                        .join(" • ") || "—"}
                    </p>
                  </div>
                </button>
              ))}
        </section>
      )}
    </div>
  );
}
