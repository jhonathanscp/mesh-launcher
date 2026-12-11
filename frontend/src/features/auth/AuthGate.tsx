import { useEffect, useState } from "react";
import { Server, Wifi } from "lucide-react";
import { MeshLogo } from "../../shared/components/Logo";
import { PrimaryButton, SecondaryButton, TextField } from "../../shared/components/controls";
import {
  getConfig,
  getCurrentUser,
  login,
  register,
  saveConfig,
  type User,
} from "../../shared/wails";
import { errorMessage } from "../../shared/utils/format";

interface AuthGateProps {
  /** Aviso vindo de fora (ex.: sessão expirada). */
  notice?: string | null;
  onSuccess: (user: User | null) => void;
}

/**
 * Tela de acesso obrigatório: enquanto deslogado, nenhuma aba interna é
 * montada. Fica sob a TitleBar frameless (renderizada pelo App), então os
 * controles de janela continuam funcionando normalmente.
 */
export function AuthGate({ notice, onSuccess }: AuthGateProps) {
  const [mode, setMode] = useState<"login" | "register">("login");
  const [loginValue, setLoginValue] = useState("");
  const [username, setUsername] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [localNotice, setLocalNotice] = useState<string | null>(null);
  const [showServer, setShowServer] = useState(false);
  const [serverURL, setServerURL] = useState("");
  const [savingServer, setSavingServer] = useState(false);

  useEffect(() => {
    let cancelled = false;
    getConfig()
      .then((cfg) => {
        if (!cancelled) setServerURL(cfg.server_url);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, []);

  const handleServerSave = async () => {
    const trimmed = serverURL.trim();
    if (!trimmed) return;
    setSavingServer(true);
    setError(null);
    setLocalNotice(null);
    try {
      const cfg = await getConfig();
      await saveConfig({ ...cfg, server_url: trimmed });
      setServerURL(trimmed);
      setLocalNotice("URL do servidor salva.");
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setSavingServer(false);
    }
  };

  const handleSubmit = async () => {
    setBusy(true);
    setError(null);
    setLocalNotice(null);
    try {
      const auth =
        mode === "login"
          ? await login(loginValue.trim(), password)
          : await register(username.trim(), email.trim(), password);
      setPassword("");
      if (!auth.access_token) {
        // Cadastro em modo de aprovação: conta criada sem sessão.
        setLocalNotice("Conta criada aguardando aprovação do administrador. Faça login quando ela for ativada.");
        return;
      }
      let user: User | null = auth.user ?? null;
      try {
        user = (await getCurrentUser()) ?? user;
      } catch {
        // Mantém auth.user; o gate libera pela sessão recém-criada.
      }
      onSuccess(user);
    } catch (err) {
      setPassword("");
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const tabClass = (active: boolean) =>
    `flex-1 rounded-control px-gutter-md py-2 text-label-lg font-semibold transition-colors ${
      active
        ? "border border-primary-glow/40 bg-primary/20 text-on-surface"
        : "border border-transparent text-on-surface-variant hover:text-on-surface"
    }`;

  return (
    <div className="flex min-h-0 flex-1 items-center justify-center overflow-y-auto bg-canvas p-gutter-2xl">
      <section className="w-full max-w-md rounded-md border border-mesh-border bg-surface p-section shadow-lg">
        <div className="flex flex-col items-center gap-gutter-md text-center">
          <MeshLogo size={48} />
          <div>
            <h1 className="text-headline-lg font-bold text-on-surface">Entrar no Mesh</h1>
            <p className="mt-1 text-body-md text-on-surface-variant">
              Faça login ou crie sua conta para acessar Explorar, Biblioteca, Downloads e Fontes.
            </p>
          </div>
        </div>

        <div className="mt-gutter-xl flex gap-gutter-sm" role="tablist" aria-label="Modo de acesso">
          <button type="button" role="tab" aria-selected={mode === "login"} className={tabClass(mode === "login")} onClick={() => setMode("login")}>
            Login
          </button>
          <button type="button" role="tab" aria-selected={mode === "register"} className={tabClass(mode === "register")} onClick={() => setMode("register")}>
            Criar Conta
          </button>
        </div>

        <div className="mt-gutter-lg flex flex-col gap-gutter-md">
          {mode === "login" ? (
            <TextField
              label="E-mail ou usuário"
              autoComplete="username"
              placeholder="voce@exemplo.com"
              value={loginValue}
              onChange={(event) => setLoginValue(event.target.value)}
            />
          ) : (
            <>
              <TextField
                label="Usuário"
                autoComplete="username"
                placeholder="jogador"
                value={username}
                onChange={(event) => setUsername(event.target.value)}
              />
              <TextField
                label="E-mail"
                type="email"
                autoComplete="email"
                placeholder="voce@exemplo.com"
                value={email}
                onChange={(event) => setEmail(event.target.value)}
              />
            </>
          )}
          <TextField
            label="Senha"
            type="password"
            autoComplete={mode === "login" ? "current-password" : "new-password"}
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Enter" && !busy) void handleSubmit();
            }}
          />
        </div>

        {(notice ?? localNotice) && (
          <p className="mt-gutter-lg rounded-control border border-success/40 bg-success/10 px-gutter-lg py-gutter-md text-body-md text-success">
            {notice ?? localNotice}
          </p>
        )}
        {error && (
          <p className="mt-gutter-lg rounded-control border border-error/40 bg-error/10 px-gutter-lg py-gutter-md text-body-md text-error">
            {error}
          </p>
        )}

        <PrimaryButton
          className="mt-gutter-xl w-full"
          disabled={busy || (mode === "login" ? !loginValue.trim() || !password : !username.trim() || !email.trim() || !password)}
          onClick={() => void handleSubmit()}
        >
          <Wifi size={16} />
          {busy ? "Conectando…" : mode === "login" ? "Entrar" : "Criar Conta"}
        </PrimaryButton>

        <div className="mt-gutter-xl border-t border-mesh-border pt-gutter-lg">
          <button
            type="button"
            className="flex items-center gap-gutter-sm text-body-sm text-on-surface-variant transition-colors hover:text-on-surface"
            onClick={() => setShowServer((prev) => !prev)}
            aria-expanded={showServer}
          >
            <Server size={15} />
            URL do servidor{serverURL ? `: ${serverURL}` : ""} {showServer ? "▲" : "▼"}
          </button>
          {showServer && (
            <div className="mt-gutter-md grid gap-gutter-md sm:grid-cols-[1fr_auto] sm:items-end">
              <TextField
                label="URL do servidor"
                mono
                placeholder="https://mesh.dinolabz.duckdns.org"
                value={serverURL}
                onChange={(event) => setServerURL(event.target.value)}
              />
              <SecondaryButton disabled={savingServer || !serverURL.trim()} onClick={() => void handleServerSave()}>
                {savingServer ? "Salvando…" : "Salvar URL"}
              </SecondaryButton>
            </div>
          )}
        </div>
      </section>
    </div>
  );
}
