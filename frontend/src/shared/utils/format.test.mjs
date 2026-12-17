// Testes do formatador de mensagens amigáveis (node:test, sem dependências).
// Rodar: npm run test:utils  (requer Node >= 22.6 para --experimental-strip-types)
import { test } from "node:test";
import assert from "node:assert/strict";
import { classifyURI, countActiveExploreFilters, errorMessage, isNotFoundError } from "./format.ts";

test("errorMessage sanitiza erros técnicos crus para PT-BR amigável", () => {
  const cases = [
    // Caixa vermelha do bug report: 404 cru de listagem de saves.
    [
      "serverclient: NOT_FOUND (HTTP 404): save nao encontrado (verifique se você está conectado em Configurações.)",
      "Recurso não encontrado no servidor.",
    ],
    ["serverclient: UNAUTHORIZED (HTTP 401): token expirado", "Sua sessão expirou. Faça login novamente."],
    ["serverclient: HTTP 500: boom", "Erro (HTTP 500): Boom"],
    ["serverclient: HTTP 400: dados inválidos", "Erro (HTTP 400): Dados inválidos"],
    ["serverclient: PAYLOAD_TOO_LARGE (HTTP 413): Request Entity Too Large", "O arquivo de save ultrapassa o tamanho máximo permitido (100 MB)."],
    ["savesync: enviar save: serverclient: PAYLOAD_TOO_LARGE (HTTP 413): Request Entity Too Large", "O arquivo de save ultrapassa o tamanho máximo permitido (100 MB)."],
    ["413 Request Entity Too Large", "O arquivo de save ultrapassa o tamanho máximo permitido (100 MB)."],
    ["serverclient: HTTP 502: bad gateway", "O servidor está temporariamente indisponível. Tente novamente em instantes."],
    ["serverclient: HTTP 503: service unavailable", "O servidor está temporariamente indisponível. Tente novamente em instantes."],
    ["serverclient: HTTP 504: gateway timeout", "O servidor está temporariamente indisponível. Tente novamente em instantes."],
    [
      "Get https://mesh: dial tcp: connection refused",
      "O servidor está temporariamente indisponível. Tente novamente em instantes.",
    ],
    ["sources: fonte X: context deadline exceeded (timeout)", "O servidor está temporariamente indisponível. Tente novamente em instantes."],
    ["sources: fonte https://x respondeu HTTP 403", "Fonte https://x respondeu"],
    ["downloader: download não encontrado", "Recurso não encontrado no servidor."],
    ["savesync: pasta de save não encontrada", "Pasta de save não encontrada"],
    ["runner: já existe um jogo em execução", "Já existe um jogo em execução"],
    ["", "Algo deu errado. Tente novamente."],
  ];
  for (const [raw, want] of cases) {
    const got = errorMessage(new Error(raw));
    if (want === "Fonte https://x respondeu") {
      assert.ok(got.startsWith(want), `${raw} -> ${got}`);
      assert.ok(!got.includes("HTTP 403"), `${raw} não deveria manter HTTP cru: ${got}`);
    } else {
      assert.equal(got, want, `raw=${JSON.stringify(raw)}`);
    }
    // Nunca vaza prefixo de pacote Go.
    assert.ok(!/^[a-z][a-z0-9_]*:/.test(got), `prefixo vazou: ${got}`);
    assert.ok(!got.includes("(verifique se você está conectado"), `frase obsoleta vazou: ${got}`);
  }
});

test("errorMessage preserva letras de drive do Windows", () => {
  const cases = [
    String.raw`C:\Users\dino\AppData\Local\Hk_project\Saved\SaveGames\76561198650056427\Slots\Slot_1\Data.sav não é uma pasta`,
    String.raw`D:\Games\Stray\Save.sav falhou ao compactar`,
  ];
  for (const raw of cases) {
    const got = errorMessage(new Error(raw));
    const drive = raw.slice(0, 2); // "C:" / "D:"
    assert.ok(got.includes(drive), `drive ${drive} removida: ${got}`);
    assert.ok(!/^Users\\/.test(got), `caminho perdeu a drive: ${got}`);
  }
});

test("isNotFoundError reconhece 404/NOT_FOUND crus", () => {
  assert.equal(isNotFoundError(new Error("serverclient: NOT_FOUND (HTTP 404): x")), true);
  assert.equal(isNotFoundError("HTTP 404"), true);
  assert.equal(isNotFoundError(new Error("serverclient: HTTP 500: boom")), false);
});

test("countActiveExploreFilters zera ao voltar aos padrões", () => {
  const defaults = {
    query: "",
    genre: "Todos",
    onlyWithSources: false,
    sourceId: "",
    protocol: "",
    yearRange: "",
    onlyCloudSave: false,
    sortBy: "trending",
  };
  assert.equal(countActiveExploreFilters(defaults), 0);
  assert.equal(countActiveExploreFilters({ ...defaults, sourceId: "src-1" }), 1);
  assert.equal(countActiveExploreFilters({ ...defaults, sourceId: "" }), 0);
  assert.equal(countActiveExploreFilters({ ...defaults, sortBy: "popular" }), 1);
  assert.equal(
    countActiveExploreFilters({
      ...defaults,
      query: "factorio",
      genre: "RPG",
      onlyWithSources: true,
      protocol: "http",
      sortBy: "recent",
    }),
    5,
  );
});

test("classifyURI evita duplicação HTTP • HTTP Direto e reconhece hosters", () => {
  assert.deepEqual(classifyURI("https://example.invalid/game.zip"), {
    uri: "https://example.invalid/game.zip",
    protocol: "http",
    label: "HTTP Direto",
  });
  assert.equal(classifyURI("https://gofile.io/d/abc").label, "HTTP • Gofile");
  assert.equal(classifyURI("https://fuckingfast.co/abc").label, "HTTP • FuckingFast");
  assert.equal(classifyURI("https://rootz.so/d/xyz").label, "HTTP • Rootz");
  assert.equal(classifyURI("magnet:?xt=urn:btih:abc").label, "Torrent");
});
