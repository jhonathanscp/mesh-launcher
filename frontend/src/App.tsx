import { useCallback, useEffect, useState } from "react";
import { Sidebar, type ViewName } from "./shared/components/Sidebar";
import { TitleBar } from "./shared/components/TitleBar";
import { Explore } from "./features/explore/Explore";
import { Library } from "./features/library/Library";
import { Downloads } from "./features/downloads/Downloads";
import { Sources } from "./features/sources/Sources";
import { Settings } from "./features/settings/Settings";
import {
  checkServerHealth,
  getCurrentUser,
  hasWailsBindings,
  listDownloads,
  onDownloadsCompleted,
  onDownloadsProgress,
  setCurrentRoute,
  type DownloadProgress,
  type ServerHealth,
  type User,
} from "./shared/wails";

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

/**
 * Shell persistente (Etapas 3–4): titlebar frameless + sidebar 220px +
 * viewport rolável. A rota atual é salva em localStorage e reportada ao Go
 * (SetCurrentRoute) para a restauração após descarga na bandeja.
 */
export default function App() {
  const [view, setView] = useState<ViewName>(initialView);
  const [health, setHealth] = useState<ServerHealth | null>(null);
  const [healthError, setHealthError] = useState<string | null>(null);
  const [user, setUser] = useState<User | null>(null);
  const [downloads, setDownloads] = useState<DownloadProgress[]>([]);

  // Persistência da rota (localStorage + binding para o tray-first do Go).
  useEffect(() => {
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

  // Usuário conectado (resumo na sidebar) + telemetria global de downloads.
  useEffect(() => {
    if (!hasWailsBindings()) return undefined;
    let cancelled = false;
    getCurrentUser()
      .then((current) => {
        if (!cancelled) setUser(current);
      })
      .catch(() => undefined);
    listDownloads()
      .then((list) => {
        if (!cancelled) setDownloads(list);
      })
      .catch(() => undefined);

    const offProgress = onDownloadsProgress((progress) => setDownloads(progress));
    const offCompleted = onDownloadsCompleted(() => {
      void listDownloads()
        .then(setDownloads)
        .catch(() => undefined);
    });
    return () => {
      cancelled = true;
      offProgress();
      offCompleted();
    };
  }, []);

  const activeDownloads = downloads.filter(
    (item) => item.status === "downloading" || item.status === "seeding",
  ).length;
  const downloadSpeed = downloads.reduce(
    (acc, item) => acc + (item.status === "downloading" ? item.download_speed_bps : 0),
    0,
  );

  const handleUserChange = useCallback((next: User | null) => setUser(next), []);

  return (
    <div className="flex h-full flex-col bg-canvas text-on-background">
      <TitleBar health={health} healthError={healthError} downloadSpeedBPS={downloadSpeed} />
      <div className="flex min-h-0 flex-1">
        <Sidebar
          view={view}
          onNavigate={setView}
          activeDownloads={activeDownloads}
          user={user}
          serverOnline={health ? health.status === "ok" : null}
        />
        <main className="min-w-0 flex-1 overflow-y-auto bg-canvas p-gutter-2xl">
          {view === "explore" && <Explore />}
          {view === "library" && <Library />}
          {view === "downloads" && <Downloads />}
          {view === "sources" && <Sources />}
          {view === "settings" && <Settings onUserChange={handleUserChange} />}
        </main>
      </div>
    </div>
  );
}
