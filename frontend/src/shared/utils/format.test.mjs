// Testes do formatador de mensagens amigáveis (node:test, sem dependências).
// Rodar: npm run test:utils  (requer Node >= 22.6 para --experimental-strip-types)
import { test } from "node:test";
import assert from "node:assert/strict";
import { errorMessage, isNotFoundError } from "./format.ts";

test("errorMessage sanitiza erros técnicos crus para PT-BR amigável", () => {
  const cases = [
    // Caixa vermelha do bug report: 404 cru de listagem de saves.
    [
      "serverclient: NOT_FOUND (HTTP 404): save nao encontrado (verifique se você está conectado em Configurações.)",
      "Recurso não encontrado no servidor.",
    ],
    ["serverclient: UNAUTHORIZED (HTTP 401): token expirado", "Sua sessão expirou. Faça login novamente."],
    ["serverclient: HTTP 500: boom", "O servidor está temporariamente indisponível. Tente novamente em instantes."],
    ["serverclient: HTTP 502: bad gateway", "O servidor está temporariamente indisponível. Tente novamente em instantes."],
    [
      "Get https://mesh: dial tcp: connection refused",
      "Não foi possível conectar ao servidor. Verifique sua internet.",
    ],
    ["sources: fonte X: context deadline exceeded (timeout)", "Não foi possível conectar ao servidor. Verifique sua internet."],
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

test("isNotFoundError reconhece 404/NOT_FOUND crus", () => {
  assert.equal(isNotFoundError(new Error("serverclient: NOT_FOUND (HTTP 404): x")), true);
  assert.equal(isNotFoundError("HTTP 404"), true);
  assert.equal(isNotFoundError(new Error("serverclient: HTTP 500: boom")), false);
});
