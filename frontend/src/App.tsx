import { useCallback, useEffect, useState } from "react";
import { Sidebar, type ViewName } from "./shared/components/Sidebar";
import { TitleBar } from "./shared/components/TitleBar";
import { Explore } from "./features/explore/Explore";
import { Library } from "./features/library/Library";
import { Downloads } from "./features/downloads/Downloads";
import { Sources } from "./features/sources/Sources";
import { Settings } from "./features/settings/Settings";
import { AuthGate } from "./features/auth/AuthGate";
import {
  checkServerHealth,
  getSessionStatus,
  getSyncStatus,
  hasWailsBindings,
  listDownloads,
  onAuthSessionExpired,
  onCatalogSyncFinished,
  onCatalogSyncStarted,
  onDownloadsCompleted,
  onDownloadsProgress,
  onSourcesSyncFinished,
  onSourcesSyncProgress,
  onSourcesSyncStarted,
  setCurrentRoute,
  type DownloadProgress,
  type ServerHealth,
  type SyncStatus,
  type User,
} from "./shared/wails";
import { resetMainScroll } from "./shared/utils/format";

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
    refreshSyncStatus();

    const offProgress = onDownloadsProgress((progress) => setDownloads(progress));
    const offCompleted = onDownloadsCompleted(() => {
      void listDownloads()
        .then(setDownloads)
        .catch(() => undefined);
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
    return () => {
      cancelled = true;
      offProgress();
      offCompleted();
      offSyncStarted();
      offSyncProgress();
      offSyncFinished();
      offCatalogStarted();
      offCatalogFinished();
      offSessionExpired();
    };
  }, [refreshSyncStatus]);

  // Persistência da rota (localStorage + binding para o tray-first do Go)
  // e reset do scroll: trocar de aba sempre abre a nova tela no topo, no
  // container único de scroll (<main id="app-scroll">).
  useEffect(() => {
    resetMainScroll();
    try {
      window.localStorage.setItem(VIEW_STORAGE_KEY, view);
    } catch {
      // sem localStorage: a navegação em memória continua funcionando.
    }
    if (hasWailsBindings()) {
      void setCurrentRoute(window.location.href, view).catch(() => undefined);
    }
  }, [view]);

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

  const activeDownloads = downloads.filter(
    (item) => item.status === "downloading" || item.status === "seeding",
  ).length;
  const downloadSpeed = downloads.reduce(
    (acc, item) => acc + (item.status === "downloading" ? item.download_speed_bps : 0),
    0,
  );

  const handleUserChange = useCallback((next: User | null) => {
    setUser(next);
    // Login explícito libera; logout explícito volta ao gate. Erros
    // transitivos de carregamento não passam por aqui (ver Settings).
    setSessionState(next ? "authed" : "guest");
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
            user={user}
            serverOnline={health ? health.status === "ok" : null}
            syncStatus={syncStatus}
            catalogSyncing={catalogSyncing}
          />
          <main id="app-scroll" className="min-h-0 min-w-0 flex-1 overflow-x-hidden overflow-y-auto bg-canvas p-gutter-2xl">
            {view === "explore" && (
              <Explore
                refreshTick={exploreRefreshTick}
                onGoToSources={() => setView("sources")}
                onGoToLibrary={() => setView("library")}
              />
            )}
            {view === "library" && <Library />}
            {view === "downloads" && <Downloads />}
            {view === "sources" && <Sources syncStatus={syncStatus} refreshTick={sourcesRefreshTick} />}
            {view === "settings" && <Settings onUserChange={handleUserChange} />}
          </main>
        </div>
      )}
    </div>
  );
}
