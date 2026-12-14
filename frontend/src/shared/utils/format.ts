/** Formata bytes como telemetria mono (ex.: "64.2 GB", "512 KB"). */
export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"] as const;
  const exp = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  const value = bytes / 1024 ** exp;
  return `${value.toFixed(exp === 0 ? 0 : 1)} ${units[exp]}`;
}

/** Velocidade instantânea em B/s → "32.4 MB/s". */
export function formatSpeed(bps: number): string {
  return `${formatBytes(bps)}/s`;
}

/** ETA em segundos → "14m 22s" / "2h 05m" / "—" quando desconhecido. */
export function formatETA(seconds: number): string {
  if (seconds < 0) return "—";
  if (seconds < 60) return `${Math.round(seconds)}s`;
  const minutes = Math.floor(seconds / 60);
  const secs = Math.round(seconds % 60);
  if (minutes < 60) return `${minutes}m ${String(secs).padStart(2, "0")}s`;
  const hours = Math.floor(minutes / 60);
  return `${hours}h ${String(minutes % 60).padStart(2, "0")}m`;
}

/** Minutos jogados → "48.5h jogadas" (ou "45min jogadas"). */
export function formatPlaytime(minutes: number): string {
  if (minutes < 60) return `${minutes}min jogadas`;
  return `${(minutes / 60).toFixed(1)}h jogadas`;
}

/** ISO 8601 → "08/12/2026 19:42" (pt-BR). */
export function formatDateTime(iso: string | undefined): string {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleString("pt-BR", {
    day: "2-digit",
    month: "2-digit",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

/** Data curta → "05/12/2026". */
export function formatDate(iso: string | undefined): string {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleDateString("pt-BR");
}

/** Hash SHA-256 longo → forma curta dos mocks ("a8f9c2...7e14"). */
export function shortHash(hash: string): string {
  if (hash.length <= 14) return hash;
  return `${hash.slice(0, 6)}...${hash.slice(-4)}`;
}

/** Parse tolerante de campos JSON do backend (`genres_json`, `uris_json`). */
export function parseStringArray(json: string | undefined): string[] {
  if (!json) return [];
  try {
    const value: unknown = JSON.parse(json);
    if (!Array.isArray(value)) return [];
    return value.filter((item): item is string => typeof item === "string");
  } catch {
    return [];
  }
}

/** URI de fonte classificada por protocolo/host (espelha ClassifyURI do Go). */
export interface ClassifiedURI {
  uri: string;
  protocol: "torrent" | "http";
  label: string;
}

/** Rótulo amigável do hoster de uma URL HTTP(S). */
export function hosterLabel(uri: string): string {
  let host = "";
  try {
    host = new URL(uri).hostname.toLowerCase();
  } catch {
    return "HTTP Direto";
  }
  if (host === "gofile.io" || host.endsWith(".gofile.io")) return "Gofile";
  if (
    host === "buzzheavier.com" ||
    host.endsWith(".buzzheavier.com") ||
    host === "bzzhr.co" ||
    host.endsWith(".bzzhr.co")
  )
    return "Buzzheavier";
  if (host === "pixeldrain.com" || host.endsWith(".pixeldrain.com")) return "Pixeldrain";
  if (host.includes("datanodes")) return "DataNodes";
  if (host.includes("vikingfile")) return "VikingFile";
  if (host === "mediafire.com" || host.endsWith(".mediafire.com")) return "MediaFire";
  return "HTTP Direto";
}

/** Classifica uma URI de fonte: magnet/.torrent → torrent; http(s) → http + hoster. */
export function classifyURI(uri: string): ClassifiedURI {
  const trimmed = uri.trim();
  if (trimmed.toLowerCase().startsWith("magnet:?")) {
    return { uri: trimmed, protocol: "torrent", label: "Torrent" };
  }
  try {
    const parsed = new URL(trimmed);
    if (parsed.pathname.toLowerCase().endsWith(".torrent")) {
      return { uri: trimmed, protocol: "torrent", label: "Torrent" };
    }
  } catch {
    // URL inválida: trata como HTTP direto para o backend validar.
  }
  return { uri: trimmed, protocol: "http", label: `HTTP • ${hosterLabel(trimmed)}` };
}

/** Primeiro magnet válido de um `uris_json`. */
export function firstMagnet(urisJson: string): string | null {
  const found = parseStringArray(urisJson).find((uri) =>
    uri.toLowerCase().startsWith("magnet:?"),
  );
  return found ?? null;
}

/**
 * Reseta o scroll do container único da área de conteúdo (<main id="app-scroll">)
 * e da janela — chamado ao trocar de aba, abrir/fechar detalhes e paginar,
 * para a nova tela nunca abrir "presa" na posição de rolagem anterior.
 */
export function resetMainScroll(): void {
  document.getElementById("app-scroll")?.scrollTo({ top: 0, left: 0, behavior: "instant" as ScrollBehavior });
  window.scrollTo(0, 0);
}

/** Erros do backend podem vir como string ou Error — normaliza para string. */
export function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message;
  return String(error);
}
