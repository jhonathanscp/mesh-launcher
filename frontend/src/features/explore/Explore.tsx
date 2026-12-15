import { useEffect, useRef, useState } from "react";
import { ChevronLeft, ChevronRight, Cloud, Download, Search } from "lucide-react";
import {
  getExploreGames,
  getExploreSources,
  type ExploreGame,
  type ExploreSourceOption,
} from "../../shared/wails";
import { PrimaryButton, SecondaryButton, Switch } from "../../shared/components/controls";
import { errorMessage, resetMainScroll } from "../../shared/utils/format";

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

/** Faixas de ano do seletor → [yearFrom, yearTo] (0 = sem limite). */
const YEAR_RANGES: Record<string, [number, number]> = {
  "2024-2026": [2024, 2026],
  "2020-2023": [2020, 2023],
  "2015-2019": [2015, 2019],
  "pre-2015": [1, 2014],
};

const selectClass =
  "rounded-control border border-mesh-border bg-surface-variant px-gutter-md py-2 text-label-lg font-semibold text-on-surface-variant outline-none transition-colors focus:border-secondary";

/** Imagem com fade-in ao carregar (opacity only — sem flash abrupto de capa). */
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

interface ExploreProps {
  /** Incrementa a cada catalog/sources sync-finished: recarrega na hora. */
  refreshTick?: number;
  // Estado de navegação elevado pelo App (sobrevive à troca de abas).
  search: string;
  genre: string;
  onlyWithSources: boolean;
  pageIndex: number;
  onSearchChange: (value: string) => void;
  onGenreChange: (value: string) => void;
  onOnlyWithSourcesChange: (value: boolean) => void;
  sourceId: string;
  protocol: string;
  yearRange: string;
  onlyCloudSave: boolean;
  sortBy: string;
  onSourceChange: (value: string) => void;
  onProtocolChange: (value: string) => void;
  onYearRangeChange: (value: string) => void;
  onOnlyCloudSaveChange: (value: boolean) => void;
  onSortByChange: (value: string) => void;
  onResetFilters: () => void;
  onPageChange: (page: number) => void;
  onOpenGame: (appId: number) => void;
}

/**
 * Grade do Explorar unificado Catalog-First: 100% catalog_cache local
 * (popularidade DESC, paginação real). O estado de busca/filtros/página
 * vive no App e chega por props; o painel de detalhes é o GameDetail.
 */
export function Explore({
  refreshTick = 0,
  search: query,
  genre,
  onlyWithSources,
  pageIndex,
  onSearchChange,
  onGenreChange,
  onOnlyWithSourcesChange,
  sourceId,
  protocol,
  yearRange,
  onlyCloudSave,
  sortBy,
  onSourceChange,
  onProtocolChange,
  onYearRangeChange,
  onOnlyCloudSaveChange,
  onSortByChange,
  onResetFilters,
  onPageChange,
  onOpenGame,
}: ExploreProps) {
  const [debouncedQuery, setDebouncedQuery] = useState(query);
  const [items, setItems] = useState<ExploreGame[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [sourceOptions, setSourceOptions] = useState<ExploreSourceOption[]>([]);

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

  // Trocar de página ou de qualquer filtro volta ao topo do container único.
  useEffect(() => {
    resetMainScroll();
  }, [pageIndex, debouncedQuery, genre, onlyWithSources, sourceId, protocol, yearRange, onlyCloudSave, sortBy]);

  // Fontes ativas para o seletor (recarrega após syncs via refreshTick).
  useEffect(() => {
    let cancelled = false;
    getExploreSources()
      .then((opts) => {
        if (!cancelled) setSourceOptions(opts);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [refreshTick]);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    const [yearFrom, yearTo] = YEAR_RANGES[yearRange] ?? [0, 0];
    getExploreGames(
      debouncedQuery,
      genre === "Todos" ? "" : genre,
      onlyWithSources,
      sourceId,
      protocol,
      yearFrom,
      yearTo,
      onlyCloudSave,
      sortBy,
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
  }, [debouncedQuery, genre, onlyWithSources, sourceId, protocol, yearRange, onlyCloudSave, sortBy, pageIndex, refreshTick]);

  const openGame = (game: ExploreGame) => {
    onOpenGame(game.steam_app_id);
  };

  const featured = items.find((item) => item.header_url || item.banner_url);
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE));
  const hasRestrictiveFilters =
    sourceId !== "" ||
    protocol !== "" ||
    yearRange !== "" ||
    onlyCloudSave ||
    onlyWithSources ||
    genre !== "Todos";
  const activeFilterCount = [
    debouncedQuery.trim() !== "",
    genre !== "Todos",
    onlyWithSources,
    sourceId !== "",
    protocol !== "",
    yearRange !== "",
    onlyCloudSave,
    sortBy !== "popular",
  ].filter(Boolean).length;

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
            onChange={(event) => onSearchChange(event.target.value)}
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
            onChange={onOnlyWithSourcesChange}
            label="Somente jogos com fontes ativas"
          />
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-2.5" aria-label="Filtros do catálogo">
        <select
          value={sourceId}
          onChange={(event) => onSourceChange(event.target.value)}
          className={selectClass}
          aria-label="Fonte"
        >
          <option value="">Todas as fontes</option>
          {sourceOptions.map((option) => (
            <option key={option.id} value={option.id}>
              {option.name} ({numberPtBR.format(option.game_count)})
            </option>
          ))}
        </select>

        <select
          value={protocol}
          onChange={(event) => onProtocolChange(event.target.value)}
          className={selectClass}
          aria-label="Protocolo de download"
        >
          <option value="">Qualquer download</option>
          <option value="torrent">Torrent</option>
          <option value="http">HTTP Direto</option>
        </select>

        <select
          value={yearRange}
          onChange={(event) => onYearRangeChange(event.target.value)}
          className={selectClass}
          aria-label="Período de lançamento"
        >
          <option value="">Qualquer ano</option>
          <option value="2024-2026">2024 – 2026</option>
          <option value="2020-2023">2020 – 2023</option>
          <option value="2015-2019">2015 – 2019</option>
          <option value="pre-2015">Clássicos (&lt; 2015)</option>
        </select>

        <select
          value={sortBy}
          onChange={(event) => onSortByChange(event.target.value)}
          className={selectClass}
          aria-label="Ordenação"
        >
          <option value="popular">Mais populares</option>
          <option value="sources">Mais fontes</option>
          <option value="recent">Mais recentes</option>
          <option value="alpha">A – Z</option>
        </select>

        <button
          type="button"
          aria-pressed={onlyCloudSave}
          onClick={() => onOnlyCloudSaveChange(!onlyCloudSave)}
          className={`inline-flex items-center gap-gutter-sm rounded-control px-gutter-lg py-2 text-label-lg font-semibold transition-colors ${
            onlyCloudSave
              ? "border border-primary-glow/50 bg-primary text-on-primary"
              : "border border-mesh-border bg-surface-variant text-on-surface-variant hover:bg-surface-elevated hover:text-on-surface"
          }`}
        >
          <Cloud size={15} /> Com Cloud Save
        </button>

        {activeFilterCount > 0 && (
          <span className="ml-auto flex items-center gap-gutter-sm">
            <span className="rounded-full border border-primary-glow/50 bg-primary/20 px-2.5 py-0.5 font-mono text-mono-sm text-secondary-soft tabular-nums">
              {activeFilterCount} {activeFilterCount === 1 ? "filtro ativo" : "filtros ativos"}
            </span>
            <button
              type="button"
              onClick={onResetFilters}
              className="text-label-lg font-semibold text-on-surface-variant underline-offset-2 transition-colors hover:text-on-surface hover:underline"
            >
              Limpar filtros
            </button>
          </span>
        )}
      </div>

      {!debouncedQuery && !hasRestrictiveFilters && pageIndex === 0 && featured && (
        <section className="relative h-[300px] w-full overflow-hidden rounded-md border border-mesh-border bg-surface-variant">
          <FadeImg
            key={featured.steam_app_id}
            src={featured.header_url || featured.banner_url}
            alt={featured.name}
            className="h-full w-full object-cover"
          />
          <div className="absolute inset-0 bg-gradient-to-r from-canvas via-canvas/75 to-transparent" />
          <div className="absolute inset-0 bg-gradient-to-t from-canvas/95 via-canvas/45 to-transparent" />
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
            <h2 className="text-shadow-hero text-display-lg font-bold text-on-background">{featured.name}</h2>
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
            onClick={() => onGenreChange(item)}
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
        <section
          aria-label="Carregando catálogo"
          className="grid grid-cols-2 gap-gutter-xl md:grid-cols-3 lg:grid-cols-5"
        >
          {Array.from({ length: 10 }).map((_, i) => (
            <div
              key={i}
              className="flex flex-col overflow-hidden rounded-md border border-mesh-border bg-surface-variant"
              aria-hidden="true"
            >
              <div className="aspect-[2/3] w-full bg-surface-elevated animate-shimmer" />
              <div className="flex flex-col gap-gutter-sm p-gutter-md">
                <div className="h-4 w-3/4 rounded-sm bg-surface-elevated animate-shimmer" />
                <div className="h-3 w-1/2 rounded-sm bg-surface-elevated animate-shimmer" />
              </div>
            </div>
          ))}
        </section>
      ) : items.length === 0 ? (
        <p className="rounded-md border border-mesh-border bg-surface p-section text-center text-body-md text-on-surface-variant">
          {onlyWithSources
            ? "Nenhum jogo do catálogo está nas suas fontes ativas para esta busca. Ative mais fontes na aba Fontes."
            : "Nenhum jogo no catálogo local para esta busca. Sincronize o catálogo na aba Fontes (Sincronizar Tudo)."}
        </p>
      ) : (
        <>
          <section aria-label="Jogos" className="grid grid-cols-2 gap-gutter-xl md:grid-cols-3 lg:grid-cols-5">
            {items.map((game, index) => (
              <button
                key={game.steam_app_id}
                type="button"
                style={{ animationDelay: `${Math.min(index * 35, 240)}ms` }}
                onClick={() => openGame(game)}
                className="animate-card-enter group flex h-full flex-col overflow-hidden rounded-md border border-mesh-border bg-surface-variant text-left transition-transform duration-200 hover:-translate-y-0.5 hover:border-primary-glow"
              >
                <div className="relative aspect-[2/3] w-full bg-surface-elevated">
                  <CoverImage src={game.cover_url} title={game.name} />
                  {game.active_sources > 0 && (
                    <span className="absolute top-2.5 right-2.5 rounded-sm border border-mesh-border bg-canvas/85 px-2 py-0.5 font-mono text-mono-sm text-secondary-soft tabular-nums backdrop-blur-md">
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
              <SecondaryButton disabled={pageIndex <= 0 || loading} onClick={() => onPageChange(Math.max(0, pageIndex - 1))}>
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
                    onClick={() => onPageChange(page - 1)}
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
                onClick={() => onPageChange(pageIndex + 1)}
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

