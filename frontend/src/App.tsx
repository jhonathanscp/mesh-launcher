import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { Sidebar, type ViewName } from "./shared/components/Sidebar";
import { TitleBar } from "./shared/components/TitleBar";
import { Explore } from "./features/explore/Explore";
import { GameDetail } from "./features/explore/GameDetail";
import { Library } from "./features/library/Library";
import { Downloads } from "./features/downloads/Downloads";
import { Sources } from "./features/sources/Sources";
import { Settings } from "./features/settings/Settings";
import { AuthGate } from "./features/auth/AuthGate";
import {
  applyPreparedUpdate,
  checkServerHealth,
  getPreparedUpdate,
  getSessionStatus,
  getSyncStatus,
  hasWailsBindings,
  listDownloads,
  onAuthSessionExpired,
  onCatalogSyncFinished,
  onCatalogSyncStarted,
  onDownloadsCompleted,
  onDownloadsProgress,
  onSourcesChanged,
  onSourcesSyncFinished,
  onSourcesSyncProgress,
  onSourcesSyncStarted,
  onUpdaterReady,
  setCurrentRoute,
  type DownloadProgress,
  type PreparedUpdate,
  type ServerHealth,
  type SyncStatus,
  type User,
} from "./shared/wails";
import { errorMessage, resetMainScroll } from "./shared/utils/format";

const VIEW_STORAGE_KEY = "mesh:view";
const VALID_VIEWS: readonly ViewName[] = ["explore", "library", "downloads", "sources", "settings"];

function initialView(): ViewName {
  try {
    const saved = window.localStorage.getItem(VIEW_STORAGE_KEY);
    if (saved && (VALID_VIEWS as readonly string[]).includes(saved)) {
      return saved as ViewName;
    }
  } catch {
    // localStorage indisponível: começa em Explorar.
  }
  return "explore";
}

type SessionState = "checking" | "guest" | "authed";

/**
 * Shell persistente: titlebar frameless + (após o login obrigatório)
 * sidebar 220px + viewport rolável. Sem sessão válida, nenhuma aba interna
 * é montada — somente a tela de Login/Criar Conta. O estado de sincronização
 * de fontes vive aqui (eventos Wails + GetSyncStatus) para sobreviver à
 * troca de aba e continuar visível na sidebar.
 */
export default function App() {
  const [view, setView] = useState<ViewName>(initialView);
  const [health, setHealth] = useState<ServerHealth | null>(null);
  const [healthError, setHealthError] = useState<string | null>(null);
  const [user, setUser] = useState<User | null>(null);
  const [downloads, setDownloads] = useState<DownloadProgress[]>([]);
  const [sessionState, setSessionState] = useState<SessionState>("checking");
  const [authNotice, setAuthNotice] = useState<string | null>(null);
  const [syncStatus, setSyncStatus] = useState<SyncStatus | null>(null);
  const [sourcesRefreshTick, setSourcesRefreshTick] = useState(0);
  const [catalogSyncing, setCatalogSyncing] = useState(false);
  const [exploreRefreshTick, setExploreRefreshTick] = useState(0);
  const [preparedUpdate, setPreparedUpdate] = useState<PreparedUpdate | null>(null);
  const [applyingUpdate, setApplyingUpdate] = useState(false);
  const [applyUpdateError, setApplyUpdateError] = useState<string | null>(null);

  // Navegação do Explorar elevada: sobrevive à troca de abas (o painel de
  // detalhes aberto continua aberto ao voltar), inclusive ao descarregar
  // a UI leve na bandeja (estado React, não no componente desmontado).
  const [exploreSelectedAppId, setExploreSelectedAppId] = useState<number | null>(null);
  const [explorePage, setExplorePage] = useState(0);
  const [exploreSearch, setExploreSearch] = useState("");
  const [exploreGenre, setExploreGenre] = useState("Todos");
  const [exploreOnlyWithSources, setExploreOnlyWithSources] = useState(false);
  const [exploreSourceId, setExploreSourceId] = useState("");
  const [exploreProtocol, setExploreProtocol] = useState("");
  const [exploreYearRange, setExploreYearRange] = useState("");
  const [exploreOnlyCloudSave, setExploreOnlyCloudSave] = useState(false);
  const [exploreSortBy, setExploreSortBy] = useState("trending");
  // Posição de rolagem do Explorar preservada ao abrir/voltar de GameDetail.
  const exploreScrollTopRef = useRef(0);
  const prevExploreSelectedRef = useRef<number | null>(null);
  const prevViewRef = useRef<ViewName>(view);
  // Metadados locais do card da Biblioteca: título/capa reaproveitados no
  // painel de detalhes quando o cache do catálogo está incompleto.
  const [librarySelected, setLibrarySelected] = useState<{
    appId: number;
    title: string;
    cover?: string;
  } | null>(null);

  const refreshSyncStatus = useCallback(() => {
    if (!hasWailsBindings()) return;
    getSyncStatus()
      .then(setSyncStatus)
      .catch(() => undefined);
  }, []);

  // Sessão (auth gate): valida tokens salvos antes de liberar qualquer aba.
  useEffect(() => {
    if (!hasWailsBindings()) {
      setSessionState("guest");
      return undefined;
    }
    let cancelled = false;
    getSessionStatus()
      .then((status) => {
        if (cancelled) return;
        if (status.authenticated) {
          setSessionState("authed");
          if (status.user) setUser(status.user);
        } else {
          setSessionState("guest");
        }
      })
      .catch(() => {
        if (!cancelled) setSessionState("guest");
      });
    return () => {
      cancelled = true;
    };
  }, []);

  // Eventos globais (assinados UMA vez pelo shell persistente): telemetria
  // de downloads, progresso de sincronização de fontes e sessão expirada.
  useEffect(() => {
    if (!hasWailsBindings()) return undefined;
    let cancelled = false;
    listDownloads()
      .then((list) => {
        if (!cancelled) setDownloads(list);
      })
      .catch(() => undefined);
    getPreparedUpdate()
      .then((prep) => {
        if (!cancelled && prep) setPreparedUpdate(prep);
      })
      .catch(() => undefined);
    refreshSyncStatus();

    const offProgress = onDownloadsProgress((progress) => setDownloads(progress));
    const offCompleted = onDownloadsCompleted(() => {
      void listDownloads()
        .then(setDownloads)
        .catch(() => undefined);
    });
    const offSourcesChanged = onSourcesChanged(() => {
      setExploreRefreshTick((tick) => tick + 1);
      setSourcesRefreshTick((tick) => tick + 1);
    });
    const offSyncStarted = onSourcesSyncStarted(() => refreshSyncStatus());
    const offSyncProgress = onSourcesSyncProgress(() => refreshSyncStatus());
    const offSyncFinished = onSourcesSyncFinished(() => {
      refreshSyncStatus();
      setSourcesRefreshTick((tick) => tick + 1);
      setExploreRefreshTick((tick) => tick + 1);
    });
    const offCatalogStarted = onCatalogSyncStarted(() => setCatalogSyncing(true));
    const offCatalogFinished = onCatalogSyncFinished(() => {
      setCatalogSyncing(false);
      setExploreRefreshTick((tick) => tick + 1);
    });
    const offSessionExpired = onAuthSessionExpired((message) => {
      setUser(null);
      setAuthNotice(message);
      setSessionState("guest");
    });
    const offUpdaterReady = onUpdaterReady((prep) => {
      setPreparedUpdate(prep);
      setApplyUpdateError(null);
    });
    return () => {
      cancelled = true;
      offProgress();
      offCompleted();
      offSourcesChanged();
      offSyncStarted();
      offSyncProgress();
      offSyncFinished();
      offCatalogStarted();
      offCatalogFinished();
      offSessionExpired();
      offUpdaterReady();
    };
  }, [refreshSyncStatus]);

  // Persistência da rota (localStorage + binding para o tray-first do Go)
  // e reset do scroll: trocar de aba sempre abre a nova tela no topo, no
  // container único de scroll (<main id="app-scroll">).
  useEffect(() => {
    if (prevViewRef.current !== view) {
      prevViewRef.current = view;
      if (view !== "explore" || exploreSelectedAppId === null) {
        exploreScrollTopRef.current = 0;
        resetMainScroll();
      }
    }
    try {
      window.localStorage.setItem(VIEW_STORAGE_KEY, view);
    } catch {
      // sem localStorage: a navegação em memória continua funcionando.
    }
    if (hasWailsBindings()) {
      void setCurrentRoute(window.location.href, view).catch(() => undefined);
    }
  }, [view, exploreSelectedAppId]);

  // Saúde do servidor (polling 30s com cleanup).
  useEffect(() => {
    if (!hasWailsBindings()) {
      setHealthError("Fora do Wails");
      return undefined;
    }
    let cancelled = false;
    const poll = async () => {
      try {
        const result = await checkServerHealth();
        if (!cancelled) {
          setHealth(result);
          setHealthError(null);
        }
      } catch (err) {
        if (!cancelled) {
          setHealth(null);
          setHealthError(err instanceof Error ? err.message : String(err));
        }
      }
    };
    void poll();
    const timer = window.setInterval(() => void poll(), 30_000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, []);

  const activeDownloadItems = downloads.filter(
    (item) =>
      item.status === "downloading" ||
      item.status === "resolving" ||
      item.status === "queued" ||
      item.status === "seeding",
  );
  const activeDownloads = activeDownloadItems.length;
  const downloadSpeed = downloads.reduce(
    (acc, item) => acc + (item.status === "downloading" ? item.download_speed_bps : 0),
    0,
  );
  const aggregateTotals = activeDownloadItems.reduce(
    (acc, item) => {
      if (item.status === "downloading" && item.total_bytes > 0) {
        acc.downloaded += Math.max(0, item.downloaded_bytes);
        acc.total += item.total_bytes;
      }
      return acc;
    },
    { downloaded: 0, total: 0 },
  );
  const aggregateProgressPercent =
    aggregateTotals.total > 0
      ? Math.min(100, Math.round((aggregateTotals.downloaded / aggregateTotals.total) * 100))
      : 0;

  const handleUserChange = useCallback((next: User | null) => {
    setUser(next);
    // Login explícito libera; logout explícito volta ao gate. Erros
    // transitivos de carregamento não passam por aqui (ver Settings).
    setSessionState(next ? "authed" : "guest");
  }, []);

  const handleApplyUpdate = useCallback(() => {
    setApplyingUpdate(true);
    setApplyUpdateError(null);
    void applyPreparedUpdate()
      .catch((err: unknown) => {
        setApplyUpdateError(errorMessage(err));
        setApplyingUpdate(false);
      });
  }, []);

  // Ao abrir detalhes (Explorar ou Biblioteca), rola para o topo; ao voltar
  // para a grade do Explorar, restaura exatamente a posição salva.
  useLayoutEffect(() => {
    const prevExplore = prevExploreSelectedRef.current;
    prevExploreSelectedRef.current = exploreSelectedAppId;

    if (exploreSelectedAppId !== null || librarySelected !== null) {
      resetMainScroll();
      return;
    }

    if (view === "explore" && prevExplore !== null) {
      const target = exploreScrollTopRef.current;
      const scroller = document.getElementById("app-scroll");
      if (scroller) {
        scroller.scrollTop = target;
        requestAnimationFrame(() => {
          const el = document.getElementById("app-scroll");
          if (el) el.scrollTop = target;
        });
      }
    }
  }, [view, exploreSelectedAppId, librarySelected]);

  const handleOpenExploreGame = useCallback((appId: number) => {
    const scroller = document.getElementById("app-scroll");
    if (scroller) {
      exploreScrollTopRef.current = scroller.scrollTop;
    }
    setExploreSelectedAppId(appId);
  }, []);

  // O detalhe é renderizado apenas na aba de origem; o estado fica elevado,
  // então voltar para a aba reabre o mesmo jogo (com página/filtros).
  const activeDetail =
    view === "explore" && exploreSelectedAppId !== null
      ? { appId: exploreSelectedAppId, origin: "explore" as const }
      : view === "library" && librarySelected !== null
        ? {
            appId: librarySelected.appId,
            origin: "library" as const,
            fallbackTitle: librarySelected.title,
            fallbackCover: librarySelected.cover,
          }
        : null;
  const closeDetail = useCallback(() => {
    setExploreSelectedAppId(null);
    setLibrarySelected(null);
  }, []);
  // Filtro novo no Explorar volta para a primeira página.
  const handleExploreSearchChange = useCallback((value: string) => {
    setExploreSearch(value);
    setExplorePage(0);
  }, []);
  const handleExploreGenreChange = useCallback((value: string) => {
    setExploreGenre(value);
    setExplorePage(0);
  }, []);
  const handleExploreOnlyWithSourcesChange = useCallback((value: boolean) => {
    setExploreOnlyWithSources(value);
    setExplorePage(0);
  }, []);
  const handleExploreSourceChange = useCallback((value: string) => {
    setExploreSourceId(value);
    setExplorePage(0);
  }, []);
  const handleExploreProtocolChange = useCallback((value: string) => {
    setExploreProtocol(value);
    setExplorePage(0);
  }, []);
  const handleExploreYearRangeChange = useCallback((value: string) => {
    setExploreYearRange(value);
    setExplorePage(0);
  }, []);
  const handleExploreOnlyCloudSaveChange = useCallback((value: boolean) => {
    setExploreOnlyCloudSave(value);
    setExplorePage(0);
  }, []);
  const handleExploreSortByChange = useCallback((value: string) => {
    setExploreSortBy(value);
    setExplorePage(0);
  }, []);
  const handleResetExploreFilters = useCallback(() => {
    setExploreSearch("");
    setExploreGenre("Todos");
    setExploreOnlyWithSources(false);
    setExploreSourceId("");
    setExploreProtocol("");
    setExploreYearRange("");
    setExploreOnlyCloudSave(false);
    setExploreSortBy("trending");
    setExplorePage(0);
  }, []);
  const goToLibraryFromDetail = useCallback(() => {
    setExploreSelectedAppId(null);
    setLibrarySelected(null);
    setView("library");
  }, []);
  const goToSourcesFromDetail = useCallback(() => {
    setExploreSelectedAppId(null);
    setLibrarySelected(null);
    setView("sources");
  }, []);

  const handleAuthSuccess = useCallback(
    (next: User | null) => {
      setUser(next);
      setAuthNotice(null);
      setSessionState("authed");
      refreshSyncStatus();
    },
    [refreshSyncStatus],
  );

  return (
    <div className="flex h-screen flex-col overflow-hidden bg-canvas text-on-background">
      <TitleBar health={health} healthError={healthError} downloadSpeedBPS={downloadSpeed} />
      {sessionState === "checking" ? (
        <div className="flex min-h-0 flex-1 items-center justify-center">
          <p className="text-body-md text-on-surface-variant">Verificando sessão…</p>
        </div>
      ) : sessionState === "guest" ? (
        <AuthGate notice={authNotice} onSuccess={handleAuthSuccess} />
      ) : (
        <div className="flex min-h-0 flex-1">
          <Sidebar
            view={view}
            onNavigate={setView}
            activeDownloads={activeDownloads}
            aggregateSpeedBPS={downloadSpeed}
            aggregateProgressPercent={aggregateProgressPercent}
            user={user}
            syncStatus={syncStatus}
            catalogSyncing={catalogSyncing}
            preparedUpdate={preparedUpdate}
            applyingUpdate={applyingUpdate}
            applyUpdateError={applyUpdateError}
            onApplyUpdate={handleApplyUpdate}
          />
          <main id="app-scroll" className="min-h-0 min-w-0 flex-1 overflow-x-hidden overflow-y-auto bg-canvas p-gutter-2xl">
            {view === "explore" ? (
              <>
                <div className={exploreSelectedAppId !== null ? "hidden" : "animate-view-enter"}>
                  <Explore
                    refreshTick={exploreRefreshTick}
                    search={exploreSearch}
                    genre={exploreGenre}
                    onlyWithSources={exploreOnlyWithSources}
                    pageIndex={explorePage}
                    onSearchChange={handleExploreSearchChange}
                    onGenreChange={handleExploreGenreChange}
                    onOnlyWithSourcesChange={handleExploreOnlyWithSourcesChange}
                    sourceId={exploreSourceId}
                    protocol={exploreProtocol}
                    yearRange={exploreYearRange}
                    onlyCloudSave={exploreOnlyCloudSave}
                    sortBy={exploreSortBy}
                    onSourceChange={handleExploreSourceChange}
                    onProtocolChange={handleExploreProtocolChange}
                    onYearRangeChange={handleExploreYearRangeChange}
                    onOnlyCloudSaveChange={handleExploreOnlyCloudSaveChange}
                    onSortByChange={handleExploreSortByChange}
                    onResetFilters={handleResetExploreFilters}
                    onPageChange={setExplorePage}
                    onOpenGame={handleOpenExploreGame}
                  />
                </div>
                {exploreSelectedAppId !== null && (
                  <div key={`explore:${exploreSelectedAppId}`} className="animate-view-enter">
                    <GameDetail
                      appId={exploreSelectedAppId}
                      origin="explore"
                      onBack={closeDetail}
                      onGoToSources={goToSourcesFromDetail}
                      onGoToLibrary={goToLibraryFromDetail}
                      onSelectGame={(next) => setExploreSelectedAppId(next.appId)}
                    />
                  </div>
                )}
              </>
            ) : (
              <div
                key={`${view}:${activeDetail?.appId ?? ""}`}
                className="animate-view-enter"
              >
                {activeDetail !== null ? (
                  <GameDetail
                    appId={activeDetail.appId}
                    origin={activeDetail.origin}
                    fallbackTitle={activeDetail.fallbackTitle}
                    fallbackCover={activeDetail.fallbackCover}
                    onBack={closeDetail}
                    onGoToSources={goToSourcesFromDetail}
                    onGoToLibrary={goToLibraryFromDetail}
                    onSelectGame={(next) => setLibrarySelected(next)}
                  />
                ) : view === "library" ? (
                  <Library onOpenGame={setLibrarySelected} />
                ) : view === "downloads" ? (
                  <Downloads />
                ) : view === "sources" ? (
                  <Sources syncStatus={syncStatus} refreshTick={sourcesRefreshTick} />
                ) : (
                  <Settings onUserChange={handleUserChange} />
                )}
              </div>
            )}
          </main>
        </div>
      )}
    </div>
  );
}
