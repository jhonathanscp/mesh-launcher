import { useEffect, useRef, useState } from "react";
import { ChevronLeft, ChevronRight, Download, Search } from "lucide-react";
import { getExploreGames, type ExploreGame } from "../../shared/wails";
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
  onPageChange,
  onOpenGame,
}: ExploreProps) {
  const [debouncedQuery, setDebouncedQuery] = useState(query);
  const [items, setItems] = useState<ExploreGame[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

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

  // Trocar de página sempre volta ao topo do container único de scroll.
  useEffect(() => {
    resetMainScroll();
  }, [pageIndex]);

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
    onOpenGame(game.steam_app_id);
  };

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

      {!debouncedQuery && pageIndex === 0 && featured && (
        <section className="relative h-[300px] w-full overflow-hidden rounded-md border border-mesh-border bg-surface-variant">
          <FadeImg
            key={featured.steam_app_id}
            src={featured.header_url || featured.banner_url}
            alt={featured.name}
            className="h-full w-full object-cover"
          />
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

