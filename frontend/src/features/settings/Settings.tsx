import { useCallback, useEffect, useState } from "react";
import {
  Cloud,
  FolderOpen,
  Gauge,
  LogOut,
  MemoryStick,
  Server,
  UserRound,
  Wifi,
} from "lucide-react";
import {
  checkServerHealth,
  getConfig,
  getCurrentUser,
  login,
  logout,
  register,
  saveConfig,
  selectDirectory,
  type MeshConfig,
  type ServerHealth,
  type User,
} from "../../shared/wails";
import {
  PrimaryButton,
  SecondaryButton,
  Switch,
  TextField,
} from "../../shared/components/controls";
import { errorMessage } from "../../shared/utils/format";

function parseNonNegativeInt(value: string, fallback: number): number {
  const parsed = Number.parseInt(value, 10);
  return Number.isFinite(parsed) && parsed >= 0 ? parsed : fallback;
}

function Section({
  icon,
  title,
  description,
  children,
}: {
  icon: React.ReactNode;
  title: string;
  description: string;
  children: React.ReactNode;
}) {
  return (
    <section className="rounded-md border border-mesh-border bg-surface p-gutter-2xl">
      <h2 className="flex items-center gap-gutter-sm text-headline-md font-bold text-on-surface">
        <span className="text-secondary-soft">{icon}</span> {title}
      </h2>
      <p className="mt-1 max-w-2xl text-body-md text-on-surface-variant">{description}</p>
      <div className="mt-gutter-lg flex flex-col gap-gutter-lg">{children}</div>
    </section>
  );
}

export function Settings({ onUserChange }: { onUserChange?: (user: User | null) => void }) {
  const [config, setConfig] = useState<MeshConfig | null>(null);
  const [user, setUser] = useState<User | null>(null);
  const [authMode, setAuthMode] = useState<"login" | "register">("login");
  const [username, setUsername] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [health, setHealth] = useState<ServerHealth | null>(null);
  const [busy, setBusy] = useState(false);

  const loadUser = useCallback(async () => {
    try {
      const current = await getCurrentUser();
      setUser(current);
      onUserChange?.(current);
    } catch {
      // Erro transitivo (ex.: servidor offline) só limpa o resumo local;
      // NÃO propaga null ao shell — o auth gate só fecha em logout explícito
      // ou evento auth:session-expired do backend.
      setUser(null);
    }
  }, [onUserChange]);

  useEffect(() => {
    let cancelled = false;
    getConfig()
      .then((loaded) => {
        if (!cancelled) setConfig(loaded);
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(errorMessage(err));
      });
    void loadUser();
    return () => {
      cancelled = true;
    };
  }, [loadUser]);

  if (!config) {
    return (
      <div className="flex flex-col gap-gutter-2xl">
        <h1 className="text-headline-lg font-bold text-on-surface">Configurações</h1>
        <p className="text-body-md text-on-surface-variant">
          {error ?? "Carregando configurações…"}
        </p>
      </div>
    );
  }

  const update = (patch: Partial<MeshConfig>) => setConfig((prev) => (prev ? { ...prev, ...patch } : prev));

  const persist = async (next: MeshConfig): Promise<boolean> => {
    try {
      await saveConfig(next);
      setConfig(next);
      setError(null);
      return true;
    } catch (err) {
      setError(errorMessage(err));
      return false;
    }
  };

  const handleSave = async () => {
    setBusy(true);
    setNotice(null);
    if (await persist(config)) setNotice("Configurações salvas.");
    setBusy(false);
  };

  const handleTestConnection = async () => {
    setBusy(true);
    setError(null);
    setHealth(null);
    // Testar usa a URL digitada: salva o formulário atual e consulta /health.
    if (await persist(config)) {
      try {
        setHealth(await checkServerHealth());
      } catch (err) {
        setError(errorMessage(err));
      }
    }
    setBusy(false);
  };

  const handleAuth = async () => {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      if (authMode === "login") {
        await login(email, password);
        setNotice("Login realizado. Cloud Sync ativado.");
      } else {
        await register(username, email, password);
        setNotice("Conta criada e conectada. Cloud Sync ativado.");
      }
      setPassword("");
      await loadUser();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const handleLogout = async () => {
    setBusy(true);
    try {
      await logout();
      setUser(null);
      onUserChange?.(null);
      setNotice("Sessão encerrada neste dispositivo.");
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const pickDownloadDir = async () => {
    try {
      const path = await selectDirectory();
      if (path) update({ default_download_dir: path });
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  return (
    <div className="flex flex-col gap-gutter-2xl">
      <div>
        <h1 className="text-headline-lg font-bold text-on-surface">Configurações</h1>
        <p className="mt-1 text-body-md text-on-surface-variant">
          Preferências do sistema: bandeja, motor BitTorrent, servidor e conta Mesh.
        </p>
      </div>

      {notice && (
        <p className="rounded-control border border-success/40 bg-success/10 px-gutter-lg py-gutter-md text-body-md text-success">
          {notice}
        </p>
      )}
      {error && (
        <p className="rounded-control border border-error/40 bg-error/10 px-gutter-lg py-gutter-md text-body-md text-error">
          {error}
        </p>
      )}

      <Section
        icon={<UserRound size={20} />}
        title="Conta Mesh"
        description="Login e Cloud Saves ficam vinculados à sua conta no servidor Mesh."
      >
        {user ? (
          <div className="flex flex-wrap items-center justify-between gap-gutter-lg rounded-control border border-mesh-border bg-surface-variant px-gutter-lg py-gutter-md">
            <div className="flex items-center gap-gutter-md">
              <span className="flex h-10 w-10 items-center justify-center rounded-full border border-primary-glow/40 bg-primary/25 text-secondary-soft">
                <Cloud size={19} />
              </span>
              <div>
                <p className="text-title-md font-semibold text-on-surface">{user.username}</p>
                <p className="font-mono text-mono-sm text-on-surface-variant">
                  Sessão ativa • {user.email}
                </p>
              </div>
            </div>
            <SecondaryButton disabled={busy} onClick={() => void handleLogout()}>
              <LogOut size={16} /> Desconectar
            </SecondaryButton>
          </div>
        ) : (
          <>
            <div className="flex w-fit gap-1 rounded-control border border-mesh-border bg-surface p-1">
              {(["login", "register"] as const).map((item) => (
                <button
                  key={item}
                  type="button"
                  aria-pressed={authMode === item}
                  onClick={() => setAuthMode(item)}
                  className={`rounded-sm px-gutter-lg py-1.5 text-label-lg font-semibold transition-colors ${authMode === item ? "bg-primary text-on-primary" : "text-on-surface-variant hover:text-on-surface"}`}
                >
                  {item === "login" ? "Entrar" : "Criar Conta"}
                </button>
              ))}
            </div>
            <div className="grid gap-gutter-md md:grid-cols-2">
              {authMode === "register" && (
                <TextField
                  label="Nome de usuário"
                  autoComplete="username"
                  placeholder="jogador"
                  value={username}
                  onChange={(event) => setUsername(event.target.value)}
                />
              )}
              <TextField
                label={authMode === "login" ? "E-mail ou usuário" : "E-mail"}
                type="email"
                autoComplete={authMode === "login" ? "username" : "email"}
                placeholder="voce@exemplo.com"
                value={email}
                onChange={(event) => setEmail(event.target.value)}
              />
              <TextField
                label="Senha"
                type="password"
                autoComplete={authMode === "login" ? "current-password" : "new-password"}
                placeholder="••••••••"
                value={password}
                onChange={(event) => setPassword(event.target.value)}
              />
            </div>
            <div>
              <PrimaryButton disabled={busy || !email.trim() || !password} onClick={() => void handleAuth()}>
                {authMode === "login" ? "Entrar" : "Criar Conta e Entrar"}
              </PrimaryButton>
            </div>
          </>
        )}
      </Section>

      <Section
        icon={<Server size={20} />}
        title="Servidor"
        description="URL do mesh-server usada para login, catálogo e Cloud Saves."
      >
        <div className="grid items-end gap-gutter-md md:grid-cols-[1fr_auto]">
          <TextField
            label="URL do Servidor"
            mono
            placeholder="https://mesh.dinolabz.duckdns.org"
            value={config.server_url}
            onChange={(event) => update({ server_url: event.target.value })}
          />
          <SecondaryButton disabled={busy} onClick={() => void handleTestConnection()}>
            <Wifi size={16} /> Testar Conexão
          </SecondaryButton>
        </div>
        {health && (
          <p className="font-mono text-mono-md text-on-surface-variant tabular-nums">
            <span className="text-success">{health.status}</span> • banco {health.database} •{" "}
            {health.timestamp}
          </p>
        )}
      </Section>

      <Section
        icon={<Gauge size={20} />}
        title="Downloads & Rede"
        description="Pasta padrão, limites de banda e comportamento de seed do motor BitTorrent."
      >
        <div className="grid items-end gap-gutter-md md:grid-cols-[1fr_auto]">
          <TextField
            label="Pasta padrão de downloads"
            mono
            value={config.default_download_dir}
            onChange={(event) => update({ default_download_dir: event.target.value })}
          />
          <SecondaryButton onClick={() => void pickDownloadDir()}>
            <FolderOpen size={16} /> Selecionar pasta…
          </SecondaryButton>
        </div>
        <div className="grid gap-gutter-md md:grid-cols-3">
          <TextField
            label="Limite de download (KB/s, 0 = ilimitado)"
            type="number"
            min={0}
            mono
            value={String(config.download_limit_kbps)}
            onChange={(event) =>
              update({ download_limit_kbps: parseNonNegativeInt(event.target.value, config.download_limit_kbps) })
            }
          />
          <TextField
            label="Limite de upload (KB/s, 0 = ilimitado)"
            type="number"
            min={0}
            mono
            value={String(config.upload_limit_kbps)}
            onChange={(event) =>
              update({ upload_limit_kbps: parseNonNegativeInt(event.target.value, config.upload_limit_kbps) })
            }
          />
          <TextField
            label="Máx. de conexões por torrent"
            type="number"
            min={1}
            mono
            value={String(config.max_connections_per_torrent)}
            onChange={(event) =>
              update({
                max_connections_per_torrent: Math.max(
                  1,
                  parseNonNegativeInt(event.target.value, config.max_connections_per_torrent),
                ),
              })
            }
          />
        </div>
        <div className="flex items-center justify-between gap-gutter-lg rounded-control border border-mesh-border bg-surface-variant px-gutter-lg py-gutter-md">
          <div>
            <p className="text-label-lg font-semibold text-on-surface">Semear após concluir</p>
            <p className="text-body-sm text-on-surface-variant">
              Manter o upload depois dos 100%. Desligado por padrão para economizar banda.
            </p>
          </div>
          <Switch
            checked={config.seed_after_complete}
            onChange={(checked) => update({ seed_after_complete: checked })}
            label="Semear após concluir"
          />
        </div>
      </Section>

      <Section
        icon={<MemoryStick size={20} />}
        title="Sistema & Memória"
        description="Comportamento na bandeja do sistema ao fechar ou minimizar."
      >
        <div className="flex items-center justify-between gap-gutter-lg rounded-control border border-mesh-border bg-surface-variant px-gutter-lg py-gutter-md">
          <div>
            <p className="text-label-lg font-semibold text-on-surface">
              Descarregar interface na bandeja para economizar RAM
            </p>
            <p className="text-body-sm text-on-surface-variant">
              Ao ir para a bandeja, a WebView navega para about:blank e recarrega na rota salva ao
              restaurar; downloads seguem em segundo plano.
            </p>
          </div>
          <Switch
            checked={config.unload_ui_on_tray}
            onChange={(checked) => update({ unload_ui_on_tray: checked })}
            label="Descarregar interface na bandeja"
          />
        </div>
        <p className="text-body-sm text-on-surface-variant">
          Fechar a janela (X) sempre minimiza para a bandeja; use “Sair” no menu da bandeja para
          encerrar o processo.
        </p>
      </Section>

      <div className="flex justify-end">
        <PrimaryButton disabled={busy} onClick={() => void handleSave()}>
          {busy ? "Salvando…" : "Salvar Configurações"}
        </PrimaryButton>
      </div>
    </div>
  );
}
