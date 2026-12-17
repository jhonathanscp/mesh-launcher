# Contrato de API — Mesh (`v1`)

Este documento é a fonte única da verdade para a comunicação HTTP entre o **`mesh-server`** (API Go + Portal Web) e o **`mesh-desktop`** (Cliente Wails). Qualquer alteração de rota, payload ou status HTTP deve ser atualizada aqui antes da implementação nos clientes.

---

## 1. Convenções Gerais

* **Base URL:** `/api/v1` (Healthcheck fora do prefixo: `GET /health`)
* **Content-Type:** `application/json; charset=utf-8` (exceto upload de saves em `multipart/form-data` e download binário em `application/zip`).
* **Autenticação:** Header `Authorization: Bearer <access_token>` nas rotas protegidas. Apenas `GET /health`, `POST /api/v1/auth/{register,login,refresh}`, `GET /api/v1/releases/latest` e os assets estáticos do painel web são públicos; todas as rotas de dados/sincronização (catálogo, jogos, espelhos, biblioteca, saves) exigem JWT válido e respondem `401 UNAUTHORIZED` em JSON quando ausente/inválido/expirado. O launcher exige login na abertura (auth gate) e limpa a sessão local quando o refresh falha com `401`/`403` (`auth:session-expired`).
* **Datas e Horários:** ISO 8601 em UTC (`2026-12-09T04:30:00Z`).
* **Identificadores:**
  * Usuários e Snapshots: `UUID v4` (`string`).
  * Jogos: `steam_app_id` (`integer`, ex.: `1091500`).

### Formato Padrão de Erro
Toda resposta HTTP `4xx` ou `5xx` retorna JSON no formato abaixo:

```json
{
  "error": {
    "code": "INVALID_ZIP_ARCHIVE",
    "message": "O arquivo enviado contém extensões não permitidas."
  }
}
```

#### Códigos de Erro Padronizados
| HTTP Status | `error.code` | Descrição |
| :--- | :--- | :--- |
| `400` | `BAD_REQUEST` | JSON malformado ou parâmetros inválidos. |
| `401` | `UNAUTHORIZED` | Token ausente, inválido ou expirado. |
| `403` | `FORBIDDEN` | Acesso negado ao recurso solicitado. |
| `404` | `NOT_FOUND` | Jogo, usuário ou snapshot não encontrado. |
| `409` | `CONFLICT` | E-mail ou nome de usuário já cadastrado. |
| `413` | `PAYLOAD_TOO_LARGE` | Arquivo `.zip` excede o limite máximo (padrão `100 MB`). |
| `422` | `VALIDATION_ERROR` / `INVALID_ZIP_ARCHIVE` | Falha na validação de campos, *Zip Slip* ou extensão proibida. |
| `429` | `RATE_LIMIT_EXCEEDED` | Limite de requisições atingido. |
| `500` | `INTERNAL_ERROR` | Erro interno inesperado no servidor. |

---

## 2. Sistema & Releases

### `GET /health`
Verifica a disponibilidade da API e da conexão com o PostgreSQL.
* **Auth:** Não

**Response `200 OK`:**
```json
{
  "status": "ok",
  "database": "connected",
  "timestamp": "2026-12-09T04:30:00Z"
}
```

### `GET /api/v1/releases/latest`
Retorna os metadados da versão mais recente do `mesh-desktop` para a página de download e verificação de atualização.
* **Auth:** Não

**Response `200 OK`:**
```json
{
  "version": "1.0.0",
  "tag": "v1.0.0",
  "published_at": "2026-12-09T04:00:00Z",
  "windows": {
    "filename": "Mesh-Setup-1.0.0-amd64.exe",
    "url": "[https://github.com/seu-usuario/mesh-desktop/releases/download/v1.0.0/Mesh-Setup-1.0.0-amd64.exe](https://github.com/seu-usuario/mesh-desktop/releases/download/v1.0.0/Mesh-Setup-1.0.0-amd64.exe)",
    "size_bytes": 19293798,
    "sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
  },
  "requirements": {
    "os": "Windows 10/11 (64-bit)",
    "runtime": "Microsoft Edge WebView2",
    "disk_space_mb": 50
  },
  "changelog": [
    {
      "type": "feature",
      "description": "Motor BitTorrent nativo com execução em segundo plano na bandeja do sistema."
    },
    {
      "type": "security",
      "description": "Backup automático de Cloud Saves com validação SHA-256."
    }
  ]
}
```

---

## 3. Autenticação & Perfil

### `POST /api/v1/auth/register`
Cria uma nova conta de usuário.
* **Auth:** Não

**Request:**
```json
{
  "username": "jhonathan",
  "email": "jhonathan@exemplo.com",
  "password": "SenhaForte123!"
}
```

**Response `201 Created`:**
```json
{
  "access_token": "eyJhbGciOiJIUzI1NiIs...",
  "refresh_token": "dGhpcyBpcyBhIHJlZnJlc2g...",
  "expires_in": 3600,
  "user": {
    "id": "550e8400-e29b-41d4-a716-446655440000",
    "username": "jhonathan",
    "email": "jhonathan@exemplo.com",
    "created_at": "2026-12-09T04:30:00Z"
  }
}
```

### `POST /api/v1/auth/login`
Autentica por e-mail ou username.
* **Auth:** Não

**Request:**
```json
{
  "login": "jhonathan@exemplo.com",
  "password": "SenhaForte123!"
}
```

**Response `200 OK`:** Mesmo payload de `201 Created` do `/register`.

### `POST /api/v1/auth/refresh`
Renova o par de tokens JWT.
* **Auth:** Não

**Request:**
```json
{
  "refresh_token": "dGhpcyBpcyBhIHJlZnJlc2g..."
}
```

**Response `200 OK`:** Mesmo payload de tokens do `/login`.

### `GET /api/v1/auth/me`
Retorna os dados do usuário autenticado.
* **Auth:** Sim (`Bearer`)

**Response `200 OK`:**
```json
{
  "id": "550e8400-e29b-41d4-a716-446655440000",
  "username": "jhonathan",
  "email": "jhonathan@exemplo.com",
  "created_at": "2026-12-09T04:30:00Z"
}
```

### `PATCH /api/v1/auth/password`
Altera a senha do usuário autenticado.
* **Auth:** Sim (`Bearer`)

**Request:**
```json
{
  "current_password": "SenhaForte123!",
  "new_password": "NovaSenhaForte456!"
}
```

**Response `204 No Content`**

---

## 4. Catálogo & Resolução de Metadados

### `POST /api/v1/catalog/resolve`
Recebe um lote de até **50 títulos já sanitizados** pelo cliente desktop (nunca magnet links ou URLs) e retorna os metadados correspondentes da Steam + caminhos de save da PCGamingWiki.
* **Auth:** Sim (`Authorization: Bearer <access_token>` obrigatório; sujeito também a *rate limit* por IP; payload não registrado em logs).

**Request:**
```json
{
  "titles": [
    "cyberpunk 2077",
    "hollow knight",
    "jogo inexistente xyz"
  ]
}
```

**Response `200 OK`:**
```json
{
  "resolved": {
    "cyberpunk 2077": {
      "steam_app_id": 1091500,
      "title": "Cyberpunk 2077",
      "slug": "cyberpunk-2077",
      "cover_url": "[https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/library_600x900.jpg](https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/library_600x900.jpg)",
      "banner_url": "[https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/library_hero.jpg](https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/library_hero.jpg)",
      "genres": ["RPG", "Ação"],
      "release_year": 2020,
      "save_paths_win": [
        "%USERPROFILE%\\Saved Games\\CD Projekt Red\\Cyberpunk 2077"
      ],
      "save_paths_linux": [
        "~/.local/share/Steam/steamapps/compatdata/1091500/pfx/drive_c/users/steamuser/Saved Games/CD Projekt Red/Cyberpunk 2077"
      ]
    },
    "hollow knight": {
      "steam_app_id": 367520,
      "title": "Hollow Knight",
      "slug": "hollow-knight",
      "cover_url": "[https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/367520/library_600x900.jpg](https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/367520/library_600x900.jpg)",
      "banner_url": "[https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/367520/library_hero.jpg](https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/367520/library_hero.jpg)",
      "genres": ["Ação", "Aventura", "Indie"],
      "release_year": 2017,
      "save_paths_win": [
        "%USERPROFILE%\\AppData\\LocalLow\\Team Cherry\\Hollow Knight"
      ],
      "save_paths_linux": [
        "~/.config/unity3d/Team Cherry/Hollow Knight"
      ]
    }
  },
  "unresolved": [
    "jogo inexistente xyz"
  ]
}
```

### `GET /api/v1/games`
Lista jogos já indexados no cache do catálogo.
* **Auth:** Sim (`Bearer`)
* **Query Params:**
  * `q` (`string`, opcional): Busca textual por título.
  * `genre` (`string`, opcional): Filtro por gênero.
  * `limit` (`int`, opcional, padrão `24`, máx `100`).
  * `offset` (`int`, opcional, padrão `0`).

**Response `200 OK`:**
```json
{
  "items": [
    {
      "steam_app_id": 1091500,
      "title": "Cyberpunk 2077",
      "slug": "cyberpunk-2077",
      "cover_url": "[https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/library_600x900.jpg](https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/library_600x900.jpg)",
      "genres": ["RPG", "Ação"],
      "release_year": 2020
    }
  ],
  "total": 142,
  "limit": 24,
  "offset": 0
}
```

### `GET /api/v1/games/{appId}`
Retorna os detalhes completos de um jogo específico.
* **Auth:** Sim (`Bearer`)

**Response `200 OK`:**
```json
{
  "steam_app_id": 1091500,
  "title": "Cyberpunk 2077",
  "slug": "cyberpunk-2077",
  "cover_url": "[https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/library_600x900.jpg](https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/library_600x900.jpg)",
  "banner_url": "[https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/library_hero.jpg](https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/library_hero.jpg)",
  "trailer_url": "[https://video.akamai.steamstatic.com/store_trailers/256812115/movie480_vp9.webm](https://video.akamai.steamstatic.com/store_trailers/256812115/movie480_vp9.webm)",
  "trailer_thumb_url": "[https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/movie.293x165.jpg](https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/movie.293x165.jpg)",
  "screenshots": [
    "[https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/ss_1.jpg](https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/ss_1.jpg)"
  ],
  "description": "Cyberpunk 2077 é um RPG de ação e aventura em mundo aberto...",
  "developer": "CD PROJEKT RED",
  "release_year": 2020,
  "genres": ["RPG", "Ação"],
  "save_paths_win": [
    "%USERPROFILE%\\Saved Games\\CD Projekt Red\\Cyberpunk 2077"
  ],
  "save_paths_linux": [
    "~/.local/share/Steam/steamapps/compatdata/1091500/pfx/drive_c/users/steamuser/Saved Games/CD Projekt Red/Cyberpunk 2077"
  ],
  "updated_at": "2026-12-09T04:30:00Z"
}
```

---

## 5. Biblioteca Sincronizada

### `GET /api/v1/library`
Retorna a biblioteca sincronizada do usuário autenticado junto ao status resumido de backups.
* **Auth:** Sim (`Bearer`)

**Response `200 OK`:**
```json
{
  "total_games": 2,
  "total_playtime_minutes": 3180,
  "items": [
    {
      "steam_app_id": 1091500,
      "title": "Cyberpunk 2077",
      "cover_url": "[https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/library_600x900.jpg](https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/library_600x900.jpg)",
      "playtime_minutes": 2910,
      "last_played_at": "2026-12-08T23:45:00Z",
      "snapshots_count": 3,
      "last_backup_at": "2026-12-08T23:45:12Z"
    }
  ]
}
```

### `PUT /api/v1/library/{appId}`
Cria ou atualiza o registro do jogo na biblioteca do usuário (chamado pelo launcher ao vincular um jogo ou encerrar uma sessão).
* **Auth:** Sim (`Bearer`)

**Request:**
```json
{
  "playtime_minutes": 2945,
  "last_played_at": "2026-12-09T01:10:00Z"
}
```

**Response `200 OK`:**
```json
{
  "steam_app_id": 1091500,
  "playtime_minutes": 2945,
  "last_played_at": "2026-12-09T01:10:00Z",
  "updated_at": "2026-12-09T01:10:02Z"
}
```

---

## 6. Cloud Saves (Web Vault & Sync)

### `GET /api/v1/saves`
Retorna a visão consolidada de armazenamento e todos os jogos que possuem snapshots na conta (utilizado pelo painel web).
* **Auth:** Sim (`Bearer`)

**Response `200 OK`:**
```json
{
  "total_snapshots": 8,
  "used_bytes": 148897792,
  "max_snapshots_per_game": 5,
  "games": [
    {
      "steam_app_id": 1091500,
      "title": "Cyberpunk 2077",
      "cover_url": "[https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/library_600x900.jpg](https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/1091500/library_600x900.jpg)",
      "save_paths_win": [
        "%USERPROFILE%\\Saved Games\\CD Projekt Red\\Cyberpunk 2077"
      ],
      "snapshots_count": 3,
      "total_size_bytes": 44669337,
      "latest_snapshot_at": "2026-12-08T23:45:12Z"
    }
  ]
}
```

### `GET /api/v1/saves/{appId}`
Lista o histórico de snapshots (até 5 versões, ordenados do mais recente para o mais antigo) de um jogo específico do usuário.
* **Auth:** Sim (`Bearer`)

**Response `200 OK`:**
```json
{
  "steam_app_id": 1091500,
  "save_paths_win": [
    "%USERPROFILE%\\Saved Games\\CD Projekt Red\\Cyberpunk 2077"
  ],
  "snapshots": [
    {
      "id": "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d",
      "sha256": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
      "size_bytes": 14889779,
      "note": "Auto-sync pós-sessão",
      "created_at": "2026-12-08T23:45:12Z"
    }
  ]
}
```

### `POST /api/v1/saves/{appId}`
Envia um novo arquivo `.zip` compactado da pasta de save.
* **Auth:** Sim (`Bearer`)
* **Content-Type:** `multipart/form-data`
* **Campos do Formulário:**
  * `file` (obrigatório): Arquivo `.zip` (máximo `100 MB`, sem arquivos executáveis nem *Zip Slip*).
  * `note` (opcional, `string` até 140 chars): Descrição curta do backup.
* **Comportamento de Deduplicação e Retenção:**
  * Se o snapshot mais recente já tiver o mesmo `sha256`, retorna `200 OK` com o snapshot existente sem criar duplicata.
  * Caso seja um save inédito, grava o arquivo, aplica retenção máxima de **5 snapshots** (removendo os mais antigos) e retorna `201 Created`.

**Response `201 Created` (ou `200 OK` se deduplicado):**
```json
{
  "deduplicated": false,
  "snapshot": {
    "id": "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d",
    "sha256": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
    "size_bytes": 14889779,
    "note": "Auto-sync pós-sessão",
    "created_at": "2026-12-08T23:45:12Z"
  }
}
```

### `GET /api/v1/saves/{appId}/{snapshotId}/download`
Faz o download binário do arquivo `.zip` de um snapshot do usuário autenticado.
* **Auth:** Sim (`Bearer`)

**Response `200 OK`:**
* **Headers:**
  * `Content-Type: application/zip`
  * `Content-Disposition: attachment; filename="mesh-save-1091500-20261208T234512Z.zip"`
  * `X-Checksum-SHA256: e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`
* **Body:** Stream binário `.zip`.

### `DELETE /api/v1/saves/{appId}/{snapshotId}`
Remove permanentemente um snapshot específico do banco e do disco.
* **Auth:** Sim (`Bearer`)

**Response `204 No Content`**

---

## 7. Espelhos Estáticos de Fontes (`/api/v1/mirrors` + `/mirrors/{slug}.json`)

### `GET /api/v1/mirrors`
Catálogo de fontes espelhadas disponíveis no servidor para usuários autenticados: todas as fontes com `enabled = true`, ordenadas por `name ASC`, apenas metadados seguros (nunca `upstream_url` — URLs de fontes manuais do usuário jamais são enviadas ao servidor).
* **Auth:** Sim (`Bearer` obrigatório — `401 UNAUTHORIZED` sem token válido)

**Response `200 OK`:**
```json
{
  "mirrors": [
    {
      "id": "550e8400-e29b-41d4-a716-446655440000",
      "slug": "fitgirl",
      "name": "FitGirl Repacks",
      "mirror_path": "/mirrors/fitgirl.json",
      "last_status": "ok",
      "item_count": 12345,
      "file_size_bytes": 6789012,
      "last_synced_at": "2026-12-10T12:00:00Z",
      "etag": "abc123..."
    }
  ]
}
```
`last_status` ∈ `pending`/`queued`/`syncing`/`ok`/`error`; `last_synced_at` é `null` antes da primeira sync no servidor. O launcher usa este endpoint na abertura (após login validado) e na tela de Fontes, onde cada item pode ser ativado/desativado localmente (cria/reativa a fonte local apontando para `{server}/mirrors/{slug}.json` e sincroniza em background; desativar apenas marca `enabled=false` no SQLite local).

### `GET /api/v1/catalog/sync`
Sincronização incremental do catálogo oficial para o SQLite local (Catalog-First — o launcher **não** usa mais `POST /catalog/resolve` ao sincronizar fontes; o matching título→jogo é 100% local contra este catálogo).
* **Auth:** Sim (`Bearer` obrigatório — `401 UNAUTHORIZED` sem token válido)
* **Query params:** `since` (RFC3339 opcional, `updated_at > since`), `after_id` (cursor int64, padrão `0`), `limit` (padrão `2000`, máx `5000`), ordenado por `app_id ASC`.
* **Response `200 OK`:** `{ "items": [...], "has_more": bool, "next_after_id": int64, "server_time": RFC3339 }` com itens leves: `app_id`, `name`, `normalized_name`, `cover_url`, `header_url`, `genres`, `popularity_score`, `trending_rank` (inteiro `>= 0`; `1..100` = ranking semanal em alta, `0` = fora do top semanal), `release_year`, `save_paths_win`, `save_paths_linux`, `updated_at` (sem descrição/screenshots).
* **ETag/304:** `ETag` derivado de contagem total + maior `updated_at` + parâmetros da página; `If-None-Match` coincidente → `304 Not Modified`. O launcher guarda `catalog_last_synced_at`/`catalog_etag` em `catalog_meta` e só avança o watermark para o maior `updated_at` recebido (reutilizando o par no próximo 304).
* **gzip:** suportado via `Accept-Encoding: gzip`.
* **Detalhes sob demanda:** `GET /api/v1/catalog/{appId}` (alias de `GET /api/v1/games/{appId}`) traz descrição/screenshots na abertura da página do jogo; o launcher persiste no SQLite após o primeiro acesso.

### `GET /mirrors/{slug}.json`
Arquivo espelhado (JSON Hydra) consumido pelo launcher, fora do prefixo `/api/v1`.
* **Auth:** `Authorization: Bearer <access_token>` válido por padrão (`source_mirrors.public_access = false` no servidor); nenhuma apenas quando um admin ativa o acesso público no painel. Token ausente/inválido/expirado → `401 UNAUTHORIZED`.
* **Comportamento do launcher:** o JWT é anexado **somente** quando o host da URL coincide com o `server_url` configurado, com retry automático após refresh em `401`. URLs de fontes manuais/customizadas (domínios de terceiros e `file://`) nunca recebem o JWT.
* **Response `200 OK`:** corpo = JSON Hydra; headers `ETag: "<sha256-hex>"` (`304` com `If-None-Match`), `Cache-Control: private, max-age=300` no modo JWT (público quando `public_access=true`), gzip quando aceito.