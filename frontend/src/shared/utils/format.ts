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
  if (host.includes("fuckingfast")) return "FuckingFast";
  if (host.includes("rootz")) return "Rootz";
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
  const hoster = hosterLabel(trimmed);
  return {
    uri: trimmed,
    protocol: "http",
    label: hoster === "HTTP Direto" ? "HTTP Direto" : `HTTP • ${hoster}`,
  };
}

/** Primeiro magnet válido de um `uris_json`. */
export function firstMagnet(urisJson: string): string | null {
  const found = parseStringArray(urisJson).find((uri) =>
    uri.toLowerCase().startsWith("magnet:?"),
  );
  return found ?? null;
}

export interface ExploreFilterCountsInput {
  query: string;
  genre: string;
  onlyWithSources: boolean;
  sourceId: string;
  protocol: string;
  yearRange: string;
  onlyCloudSave: boolean;
  sortBy: string;
  defaultSortBy?: string;
}

/** Conta quantos filtros ativos diferem do estado padrão no Explorar. */
export function countActiveExploreFilters({
  query,
  genre,
  onlyWithSources,
  sourceId,
  protocol,
  yearRange,
  onlyCloudSave,
  sortBy,
  defaultSortBy = "trending",
}: ExploreFilterCountsInput): number {
  return [
    query.trim() !== "",
    genre !== "Todos",
    onlyWithSources,
    sourceId !== "",
    protocol !== "",
    yearRange !== "",
    onlyCloudSave,
    sortBy !== defaultSortBy,
  ].filter(Boolean).length;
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

/** True quando o erro cru indica 404/NOT_FOUND (ex.: lista vazia no servidor antigo). */
export function isNotFoundError(error: unknown): boolean {
  const raw = error instanceof Error ? error.message : String(error);
  return /404|not[_\s-]*found|não encontrado/i.test(raw);
}

/**
 * Mensagem amigável para exibição: NUNCA devolve strings internas cruas
 * do Go (prefixos `serverclient:`, `sources:`, códigos `NOT_FOUND
 * (HTTP 404):`, etc.). Erros conhecidos viram frases curtas em PT-BR;
 * o fallback limpa prefixos técnicos de pacote antes de mostrar.
 */
export function errorMessage(error: unknown): string {
  const raw = (error instanceof Error ? error.message : String(error)).trim();
  if (!raw) return "Algo deu errado. Tente novamente.";

  // Status HTTP explícito (formato do ApiError Go: "CODE (HTTP nnn): msg",
  // ou texto puro "HTTP 413 ..."). Ele tem prioridade sobre palavras
  // soltas na mensagem, que podem mascarar o diagnóstico real.
  const statusMatch = raw.match(/\bHTTP\s*(\d{3})\b/i) ?? raw.match(/^\s*(\d{3})\b/);
  const status = statusMatch ? Number(statusMatch[1]) : 0;

  // 413 (inclusive resposta HTML do Traefik convertida pelo cliente Go):
  // nunca mascarar como servidor offline.
  if (status === 413 || /payload[_ ]too[_ ]large|request entity too large/i.test(raw)) {
    return "O arquivo de save ultrapassa o tamanho máximo permitido (100 MB).";
  }
  if (status === 401 || /unauthori[sz]ed|forbidden|sessão expirada|session expired|n[aã]o autenticado|token.*(expir|inv[aá]lid)|credenciais inv[aá]lidas/i.test(raw)) {
    return "Sua sessão expirou. Faça login novamente.";
  }
  // "Temporariamente indisponível" é reservado para 502/503/504 e
  // falhas reais de rede (timeout, connection refused, no such host).
  if (status === 502 || status === 503 || status === 504) {
    return "O servidor está temporariamente indisponível. Tente novamente em instantes.";
  }
  if (status === 404 || /not[_\s-]*found|n[aã]o encontrado/i.test(raw)) {
    return "Recurso não encontrado no servidor.";
  }
  if (/connection refused|no such host|timeout|timed out|econnrefused|enotfound|network|offline|tls handshake|failed to fetch|load failed|sem conex[aã]o/i.test(raw)) {
    return "O servidor está temporariamente indisponível. Tente novamente em instantes.";
  }
  if (/bad gateway|service unavailable|gateway timeout/i.test(raw)) {
    return "O servidor está temporariamente indisponível. Tente novamente em instantes.";
  }

  let msg = raw;
  // Frase obsoleta que alguns textos antigos ainda anexam.
  msg = msg.replace(/\s*\(verifique se você está conectado em Configurações\.\)/gi, " ");
  // "(HTTP 404)" e similares, com ou sem ":" em seguida.
  msg = msg.replace(/\s*\(HTTP\s*\d{3}\)\s*:?/gi, " ");
  // Prefixos técnicos repetidos: "serverclient: NOT_FOUND: sources: ...".
  // NUNCA remove letras de drive do Windows (C:\ / D:/): o padrão de
  // código em maiúsculas exige >= 3 caracteres e o de pacote usa apenas
  // a allowlist de pacotes internos conhecidos.
  const internalPrefix = /^(serverclient|savesync|downloader|sources|runner|storage|config|database|library|explore|mesh-launcher)\s*:\s*/i;
  for (let i = 0; i < 4; i++) {
    const trimmed = msg.trim();
    const next = trimmed
      .replace(/^[A-Z][A-Z0-9_]{2,}\s*:\s*/, "")
      .replace(/^HTTP\s*\d{3}\s*:\s*/i, "")
      .replace(internalPrefix, "");
    if (next === trimmed) {
      msg = trimmed;
      break;
    }
    msg = next;
  }
  // Prefixos de pacotes internos remanescentes no meio da mensagem
  // (ex.: "savesync: enviar save: serverclient: boom").
  msg = msg.replace(/\b(serverclient|savesync|downloader|sources|runner|storage)\s*:\s*/gi, "");
  msg = msg
    .trim()
    .replace(/\s+/g, " ")
    .replace(/\s+HTTP\s*\d{3}\s*$/i, "")
    .replace(/[\s:]+$/, "");
  if (!msg) return "Algo deu errado. Tente novamente.";
  if (msg.length > 240) msg = `${msg.slice(0, 237)}…`;
  const first = msg.charAt(0);
  const cleaned = first === first.toLowerCase() ? first.toUpperCase() + msg.slice(1) : msg;
  // 400/500: mostre o status junto da mensagem sanitizada da API —
  // nunca disfarce erro do servidor como "offline".
  if (status === 400 || status === 500) {
    return `Erro (HTTP ${status}): ${cleaned}`;
  }
  return cleaned;
}
