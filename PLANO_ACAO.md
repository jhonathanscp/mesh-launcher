# Plano de Ação — Mesh Launcher (`mesh-launcher`)

## 1. Visão Geral, Escopo e Invariantes Arquiteturais

O **`mesh-launcher`** (`git@github.com:jhonathanscp/mesh-launcher.git`) é o cliente desktop multiplataforma (MVP para **Windows 10/11 64-bit**, com suporte nativo de desenvolvimento e build para **Linux**) do ecossistema **Mesh**. Construído em **Go 1.23+ + Wails v2 + React 19 + TypeScript + Tailwind CSS**, ele opera em arquitetura **Tray-First** e **Local-First**, conectando-se à instância de produção do servidor em **`https://mesh.dinolabz.duckdns.org`** (configurável pelo usuário).

### Invariantes Arquiteturais (Invioláveis)
1. **Privacidade Total de Fontes e Torrents (Local-First):** Arquivos JSON de provedores (padrão Hydra), URLs de fontes, `magnet links` e `infohashes` são baixados, indexados e processados exclusivamente na máquina do usuário. **Nenhum** dado de fonte ou torrent é enviado ao `mesh-server`.
2. **Comunicação Estrita pelo Contrato HTTP (`docs/API_CONTRACT.md`):** O cliente envia ao servidor apenas títulos já sanitizados em lotes de até **50 itens** (`POST /api/v1/catalog/resolve`), metadados de sessão (`PUT /api/v1/library/{appId}`) e arquivos `.zip` de save (`POST /api/v1/saves/{appId}`).
3. **Arquitetura Tray-First & Economia de RAM:** Fechar ou minimizar a janela não encerra o processo; o app permanece na bandeja do sistema (*System Tray*) e redireciona a WebView para `about:blank` para liberar memória gráfica (~25 MB a 45 MB de RAM total enquanto downloads BitTorrent continuam ativos).
4. **Zero CGO no Banco Local:** Uso exclusivo de `modernc.org/sqlite` (Go puro), garantindo compilação limpa tanto no Linux quanto no cross-compile para Windows (`GOOS=windows GOARCH=amd64`) sem dependência de compilador C.
5. **Resiliência Offline:** Falhas de rede ou indisponibilidade do `mesh-server` nunca bloqueiam a navegação na biblioteca local, o uso de fontes já indexadas, a execução de jogos instalados ou downloads BitTorrent em andamento.
6. **Isolamento por Sistema Operacional:** Código dependente de plataforma (rastreamento de árvore de processos e expansão de diretórios de save) deve ser isolado em `*_windows.go` (`//go:build windows`) e `*_linux.go` (`//go:build linux`).

---

## 2. Stack Tecnológica e Bibliotecas Principais

| Camada | Tecnologia / Pacote | Papel Técnico |
| :--- | :--- | :--- |
| **Linguagem Core** | Go 1.23+ | Concorrência leve, baixo footprint de memória e binário único. |
| **Framework Desktop** | `github.com/wailsapp/wails/v2` | Janela nativa frameless usando WebView2 (Windows) / WebKitGTK (Linux). |
| **System Tray** | `fyne.io/systray` (`systray.Register`) | Ícone e menu nativo na bandeja sem bloquear a thread principal do Wails. |
| **Banco Local & Busca** | `modernc.org/sqlite` + SQLite **FTS5** | Persistência local em modo WAL com busca textual instantânea por título/fonte. |
| **Motor BitTorrent** | `github.com/anacrolix/torrent` + `golang.org/x/time/rate` | Cliente BitTorrent nativo com controle de peers e limitação de banda. |
| **Concorrência & IDs** | `golang.org/x/sync/singleflight` + `github.com/google/uuid` | Deduplicação de chamadas ao catálogo e geração de identificadores locais. |
| **Frontend UI** | React 19 + TypeScript (strict) + Tailwind CSS + Lucide Icons | Interface Dark Mode + Roxo Profundo compartilhando o Design System do portal web. |

---

## 3. Arquitetura Interna e Fluxo de Dados

```text
┌─────────────────────────────────────────────────────────────────────────────┐
│                        MESH LAUNCHER (Desktop Client)                       │
│                                                                             │
│  ┌───────────────────────────────────────────────────────────────────────┐  │
│  │               Frontend SPA (React 19 + TS + Tailwind)                 │  │
│  │   [Explorar]   [Biblioteca]   [Downloads]   [Fontes]   [Configurações] │  │
│  └──────────────────────────┬────────────────────────────▲───────────────┘  │
│        Wails Bindings (app.go)                           │ EventsEmit       │
│  ┌──────────────────────────▼────────────────────────────┴───────────────┐  │
│  │                     Application & Domain Services                     │  │
│  │  ┌─────────────┐  ┌──────────────────┐  ┌──────────┐  ┌────────────┐  │  │
│  │  │   Sources   │  │ DownloadProvider │  │  Runner  │  │  SaveSync  │  │  │
│  │  │ Parser/Sync │  │ Torrent / HTTPv2 │  │ Win/Lin  │  │ ZIP/SHA256 │  │  │
│  │  └──────┬──────┘  └────────┬─────────┘  └────┬─────┘  └─────┬──────┘  │  │
│  └─────────┼──────────────────┼─────────────────┼──────────────┼─────────┘  │
│            │                  │                 │              │            │
│            ▼                  ▼                 ▼              ▼            │
│  ┌───────────────────────────────────┐   ┌───────────────────────────────┐  │
│  │     SQLite Local (WAL + FTS5)     │   │      Sistema Operacional      │  │
│  │  - sources / source_items (+FTS5) │   │  - Disco (Jogos & Saves)      │  │
│  │  - catalog_cache / library_games  │   │  - Processos (.exe / ELF)     │  │
│  │  - downloads / save_sync_history  │   │  - System Tray (systray)      │  │
│  └─────────────────┬─────────────────┘   └───────────────────────────────┘  │
└────────────────────┼────────────────────────────────────────────────────────┘
                     │ HTTPS (Apenas títulos sanitizados, JWT, saves .zip)
                     ▼
┌─────────────────────────────────────────────────────────────────────────────┐
│             MESH SERVER ([https://mesh.dinolabz.duckdns.org/api/v1](https://mesh.dinolabz.duckdns.org/api/v1))          │
│     /health • /auth/* • /catalog/resolve • /games/* • /library/* • /saves/* │
└─────────────────────────────────────────────────────────────────────────────┘
```

---

## 4. Estrutura Completa de Diretórios (`mesh-launcher`)

```text
mesh-launcher/
├── AGENTS.md                       # Regras de arquitetura, build tags e segurança
├── PLANO_ACAO.md                   # Este roadmap detalhado
├── go.mod                          # [github.com/jhonathanscp/mesh-launcher](https://github.com/jhonathanscp/mesh-launcher) (Go 1.23+)
├── wails.json                      # Configuração do Wails v2 (build, frontend, app metadata)
├── main.go                         # Entrypoint, janela frameless, System Tray e lifecycle
├── app.go                          # Struct App e métodos expostos como bindings Wails
├── build/
│   ├── appicon.png                 # Ícone principal da aplicação (1024x1024)
│   └── windows/
│       ├── icon.ico                # Ícone multi-resolução Windows (incl. bandeja)
│       └── installer/              # Customizações NSIS (WebView2 bootstrapper)
├── docs/
│   ├── API_CONTRACT.md             # Contrato HTTP sincronizado do mesh-server
│   └── design/                     # Referências visuais exportadas do Stitch (opcional)
├── internal/
│   ├── config/
│   │   └── config.go               # Persistência atômica em os.UserConfigDir()/mesh/config.json
│   ├── database/
│   │   ├── sqlite.go               # Conexão modernc.org/sqlite (WAL, busy_timeout, FK)
│   │   ├── migrator.go             # Executor de migrations SQL embutidas
│   │   ├── migrations/
│   │   │   └── 000001_initial_schema.sql
│   │   └── repository/             # Repositórios SQLite (Sources, Catalog, Library, Downloads)
│   ├── serverclient/
│   │   ├── client.go               # Cliente HTTP tipado para mesh-server com auto-refresh JWT
│   │   ├── types.go                # DTOs alinhados a docs/API_CONTRACT.md
│   │   └── errors.go               # Erros tipados (ApiError, ErrOffline)
│   ├── sources/
│   │   ├── parser.go               # Parser JSON padrão Hydra
│   │   ├── sanitizer.go            # Pipeline de limpeza de títulos de repacks
│   │   └── syncer.go               # Sincronização local + resolução em lotes de 50 na API
│   ├── downloader/
│   │   ├── provider.go             # Interface DownloadProvider, EventEmitter e telemetria
│   │   ├── torrent.go              # Implementação anacrolix/torrent + persistência de estado
│   │   └── http_stub.go            # Estrutura base para downloads diretos HTTP (v2)
│   ├── runner/
│   │   ├── runner.go               # Orquestração de execução, sessão e playtime_minutes
│   │   ├── process_windows.go      # Monitoramento de árvore de PIDs Windows (//go:build windows)
│   │   └── process_linux.go        # Monitoramento de processos Linux (//go:build linux)
│   └── savesync/
│       ├── syncer.go               # Compactação ZIP, SHA-256, backup preventivo e upload/restore
│       ├── zip_safe.go             # Leitura/extração segura contra Zip Slip
│       ├── paths_windows.go        # Expansão %APPDATA%, %LOCALAPPDATA%, %USERPROFILE%, %PUBLIC%
│       └── paths_linux.go          # Expansão XDG e prefixos Wine/Proton (compatdata)
└── frontend/
    ├── index.html
    ├── package.json
    ├── src/index.css               # Tailwind v4 CSS-first (@theme com os tokens Mesh)
    └── src/
        ├── features/
        │   ├── explore/            # Catálogo unificado + modal/página de detalhes e repacks
        │   ├── library/            # Jogos instalados, botão Jogar, vincular .exe e Cloud Saves
        │   ├── downloads/          # Fila BitTorrent em tempo real (velocidade, peers, ETA)
        │   ├── sources/            # Gerenciador de URLs JSON Hydra
        │   └── settings/           # Conta Mesh Server, URL da API, pastas, banda e bandeja
        └── shared/
            ├── wails/              # Wrappers tipados para window.go.main.App e EventsOn
            ├── theme/              # Tokens e helpers visuais
            └── components/         # UI base (Titlebar customizada, Sidebar, Cards, Modals, Badges)
```

---

## 5. Modelagem do Banco de Dados Local (`SQLite + FTS5`)

Todas as tabelas abaixo são criadas na migration inicial `internal/database/migrations/000001_initial_schema.sql` usando `PRAGMA journal_mode=WAL;`, `PRAGMA busy_timeout=5000;` e `PRAGMA foreign_keys=ON;`:

1. **`sources` (Fontes JSON Hydra cadastradas pelo usuário):**
   * `id TEXT PRIMARY KEY` (UUID v4)
   * `name TEXT NOT NULL`
   * `url TEXT NOT NULL UNIQUE`
   * `enabled INTEGER NOT NULL DEFAULT 1` (`1` = ativa, `0` = pausada)
   * `items_count INTEGER NOT NULL DEFAULT 0`
   * `last_synced_at TEXT` (ISO 8601 UTC, anulável)
   * `last_error TEXT` (anulável)
   * `created_at TEXT NOT NULL`

2. **`source_items` (Entradas extraídas dos JSONs locais):**
   * `id INTEGER PRIMARY KEY AUTOINCREMENT`
   * `source_id TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE`
   * `raw_title TEXT NOT NULL` (ex.: `"Cyberpunk 2077 [v2.12 + All DLCs] [FitGirl Repack]"`)
   * `normalized_title TEXT NOT NULL` (ex.: `"cyberpunk 2077"`)
   * `steam_app_id INTEGER` (anulável; preenchido após `/catalog/resolve`)
   * `uris_json TEXT NOT NULL` (array JSON contendo apenas URIs `magnet:` válidas)
   * `file_size TEXT NOT NULL DEFAULT ''`
   * `upload_date TEXT NOT NULL DEFAULT ''`
   * `UNIQUE(source_id, raw_title)` + índices em `normalized_title` e `steam_app_id`.

3. **`source_items_fts` (Tabela Virtual FTS5 para Busca Instantânea):**
   * `CREATE VIRTUAL TABLE source_items_fts USING fts5(raw_title, normalized_title, content='source_items', content_rowid='id', tokenize='unicode61 remove_diacritics 2');`
   * Triggers `AFTER INSERT`, `AFTER UPDATE` e `AFTER DELETE` em `source_items` mantendo o índice FTS5 sempre sincronizado.

4. **`catalog_cache` (Cache Local de Metadados do `mesh-server`):**
   * `steam_app_id INTEGER PRIMARY KEY`
   * `title TEXT NOT NULL`
   * `slug TEXT NOT NULL`
   * `cover_url TEXT NOT NULL DEFAULT ''`
   * `banner_url TEXT NOT NULL DEFAULT ''`
   * `screenshots_json TEXT NOT NULL DEFAULT '[]'`
   * `description TEXT NOT NULL DEFAULT ''`
   * `developer TEXT NOT NULL DEFAULT ''`
   * `release_year INTEGER`
   * `genres_json TEXT NOT NULL DEFAULT '[]'`
   * `save_paths_win_json TEXT NOT NULL DEFAULT '[]'`
   * `save_paths_linux_json TEXT NOT NULL DEFAULT '[]'`
   * `updated_at TEXT NOT NULL`

5. **`library_games` (Jogos Instalados / Vinculados na Máquina):**
   * `steam_app_id INTEGER PRIMARY KEY`
   * `title TEXT NOT NULL`
   * `exe_path TEXT NOT NULL DEFAULT ''`
   * `launch_args TEXT NOT NULL DEFAULT ''`
   * `custom_save_path TEXT NOT NULL DEFAULT ''` (sobrescreve o path automático da PCGamingWiki se definido)
   * `auto_cloud_save INTEGER NOT NULL DEFAULT 1`
   * `playtime_minutes INTEGER NOT NULL DEFAULT 0`
   * `last_played_at TEXT`
   * `last_synced_sha256 TEXT NOT NULL DEFAULT ''`
   * `updated_at TEXT NOT NULL`

6. **`downloads` (Fila Persistente do Motor BitTorrent):**
   * `infohash TEXT PRIMARY KEY` (hex minúsculo de 40 caracteres)
   * `steam_app_id INTEGER` (anulável)
   * `title TEXT NOT NULL`
   * `magnet_uri TEXT NOT NULL`
   * `save_dir TEXT NOT NULL`
   * `status TEXT NOT NULL` (`queued`, `downloading`, `paused`, `seeding`, `completed`, `error`)
   * `total_bytes INTEGER NOT NULL DEFAULT 0`
   * `downloaded_bytes INTEGER NOT NULL DEFAULT 0`
   * `error_message TEXT NOT NULL DEFAULT ''`
   * `created_at TEXT NOT NULL`
   * `updated_at TEXT NOT NULL`

---

## 6. Cronograma Detalhado de Implementação

### Etapa 0: Fundação Wails v2, Config Local, SQLite FTS5 e `serverclient`
*Objetivo: Criar a base arquitetural completa, o banco SQLite puro em Go e o cliente HTTP do servidor.*

- [x] Inicializar módulo Go `github.com/jhonathanscp/mesh-launcher` (Go 1.23+) e estrutura Wails v2 (`wails.json`, `main.go`, `app.go`).
- [x] Configurar `frontend/` com Vite + React 19 + TypeScript estrito (`"strict": true`) + Tailwind CSS aplicando o Design System oficial Mesh (`#09090F`, `#11111A`, `#181824`, `#5B21B6`, `#7C3AED`, fontes `Plus Jakarta Sans` e `JetBrains Mono`) e scripts `dev`, `build`, `lint`, `typecheck`.
- [x] Implementar `internal/config` salvando de forma atômica (arquivo temporário + `os.Rename`) em `os.UserConfigDir()/mesh/config.json`:
  - `server_url` (padrão `"https://mesh.dinolabz.duckdns.org"`)
  - `default_download_dir` (padrão `~/Games/Mesh` ou `%USERPROFILE%\Games\Mesh`)
  - `max_connections_per_torrent` (padrão `60`)
  - `download_limit_kbps` / `upload_limit_kbps` (`0` = ilimitado)
  - `seed_after_complete` (padrão `false` — para economizar banda após concluir)
  - `unload_ui_on_tray` (padrão `true`)
  - `access_token` e `refresh_token`
- [x] Implementar `internal/database` com `modernc.org/sqlite` (zero CGO), WAL mode, executor de migrations embutidas (`embed.FS`) e repositórios iniciais.
- [x] Implementar `internal/serverclient` cobrindo todas as rotas de `docs/API_CONTRACT.md`:
  - `Health`, `GetLatestRelease`
  - `Register`, `Login`, `RefreshToken` (interceptor automático em `401` protegido por `sync.Mutex` salvando novos tokens no `config`), `GetMe`
  - `ResolveTitles` (validando lote máximo de 50 títulos antes da requisição), `SearchGames`, `GetGameDetails`
  - `GetLibrary`, `UpsertLibraryGame`
  - `GetSavesOverview`, `GetGameSnapshots`, `UploadSaveZip`, `DownloadSnapshotZip`, `DeleteSnapshot`
- [x] Escrever testes unitários para `config`, `database` (migrations + FTS5) e `serverclient` (`httptest.NewServer` com auto-refresh e erro offline).

> **Nota da Etapa 0 (2026-12-09):** toolchain local Go 1.27.4 + Wails v2.17.2 + gcc 16.2.0 (WinLibs POSIX UCRT). DoD completo verde: `go vet ./...`, `GOOS=windows GOARCH=amd64 go vet ./...` e `go test -race ./...` (com `CGO_ENABLED=1` e o `mingw64/bin` do WinLibs no PATH). Tailwind v4 CSS-first (`@theme` em `frontend/src/index.css`); `main.go` mínimo (frameless/systray/`about:blank` ficam para a Etapa 3); `serverclient` inclui `ChangePassword`.

---

### Etapa 1: Parser de Fontes Hydra, Sanitizador de Títulos & Sincronizador
*Objetivo: Baixar fontes JSON localmente, limpar nomes de repacks e agrupar múltiplas opções sob o mesmo `steam_app_id`.*

- [x] Implementar `internal/sources/parser.go`:
  - Suportar o esquema JSON padrão Hydra:
    ```json
    {
      "name": "Nome da Fonte",
      "downloads": [
        {
          "title": "Nome do Release",
          "uris": ["magnet:?xt=urn:btih:..."],
          "uploadDate": "2026-12-01T00:00:00.000Z",
          "fileSize": "45.2 GB"
        }
      ]
    }
    ```
  - Preservar URIs `magnet:?` e URLs `http://`/`https://` válidas (classificadas por protocolo/hoster), ignorando esquemas não suportados.
- [x] Implementar `internal/sources/sanitizer.go`:
  - Pipeline determinístico para extrair o título base do jogo a partir de nomes sujos de releases:
    1. Remover blocos entre colchetes `[...]` e parênteses `(...)` (ex.: `[FitGirl Repack]`, `[DODI Repack]`, `(v1.04 + DLCs)`).
    2. Remover sufixos após separadores comuns de repack (` - FitGirl`, ` - DODI`, ` - ElAmigos`, ` - KaOs`, ` - Empress`, ` - Rune`, ` - Goldberg`, ` - InsaneRamZes`, ` - Portable`).
    3. Remover tokens de versão/build (`v1.0.4`, `Build 12345`, `Update 3`, `Repack`, `MULTi12`, `MULTi14`, `x64`, `x86`, `GOG`, `Steam Rip`, `GOTY Edition` quando acompanhado de tags de repack).
    4. Normalizar espaços, pontuação e caixa (`strings.ToLower`, alinhado ao `NormalizeTitle` do `mesh-server`).
- [x] Implementar `internal/sources/syncer.go`:
  - Baixar o JSON da URL da fonte com timeout HTTP (`30s`) e limite de tamanho (`50 MB`).
  - Persistir os `source_items` no SQLite dentro de uma única transação (atualizando `items_count` e `last_synced_at`).
  - Identificar todos os `normalized_title` ainda sem `steam_app_id` vinculado, consultar `catalog_cache` local e dividir os pendentes em lotes de até **50 títulos** para chamar `serverclient.ResolveTitles`.
  - Salvar os metadados retornados em `catalog_cache` e atualizar `steam_app_id` em `source_items`.
- [x] Escrever bateria de testes unitários no `sanitizer.go` com pelo menos 30 casos reais de repacks (incluindo jogos com números no nome como `Cyberpunk 2077`, `Resident Evil 4`, `Nier Automata`, ` Witcher 3`).

---

### Etapa 2: Motor BitTorrent & Abstração de Downloads
*Objetivo: Implementar downloads BitTorrent leves, persistentes e com telemetria em tempo real para a UI.*

- [x] Definir `DownloadProvider` e `EventEmitter` em `internal/downloader/provider.go`:
  - Métodos: `Start(ctx)`, `AddMagnet(ctx, req AddDownloadRequest)`, `Pause(ctx, infohash)`, `Resume(ctx, infohash)`, `Remove(ctx, infohash, deleteFiles bool)`, `List(ctx)`, `ApplyLimits(downloadKBps, uploadKBps, maxConns int)`, `Close()`.
  - Estrutura de telemetria (`DownloadProgress`): `infohash`, `steam_app_id`, `title`, `status`, `progress_percent`, `downloaded_bytes`, `total_bytes`, `download_speed_bps`, `upload_speed_bps`, `peers_connected`, `eta_seconds`.
- [x] Implementar `TorrentProvider` em `internal/downloader/torrent.go` usando `github.com/anacrolix/torrent`:
  - Ao iniciar (`Start`), ler todos os registros da tabela `downloads` no SQLite e restaurar torrents em andamento (iniciando downloads ativos e mantendo `paused` sem baixar dados).
  - Calcular velocidade instantânea (média móvel de 3s para evitar oscilação brusca na UI) e tempo estimado (`ETA`).
  - Emitir evento `downloads:progress` a cada `1s` via `EventEmitter` enquanto houver downloads ativos.
  - Ao atingir `100%`, atualizar status para `completed` (ou `seeding` se `seed_after_complete` estiver ativo) e emitir evento `downloads:completed`.
- [x] Implementar `HTTPProvider` real (`http_provider.go` + `http_resolvers.go`: Pixeldrain/Gofile/Buzzheavier/direto, pause/resume com Range, guarda anti-HTML) integrado à fila unificada via `RoutedProvider` — substitui o stub HTTP original.
- [x] Escrever testes unitários validando parsing de `magnet:`/`infohash`, transição de estados (`downloading` -> `paused` -> `resumed` -> `removed`) e cálculo de ETA/velocidade.

---

### Etapa 3: System Tray, Economia de RAM & Shell UI Base
*Objetivo: Configurar janela frameless, bandeja do sistema nativa e layout principal do aplicativo.*

- [x] Configurar `main.go` com opções do Wails v2:
  - `Frameless: true` (com barra de título customizada no React suportando arrastar janela `data-wails-drag`, minimizar, maximizar e fechar).
  - `HideWindowOnClose: true` para interceptar o clique no `X` e esconder a janela em vez de matar o processo.
- [x] Integrar `fyne.io/systray` usando `systray.Register(onReady, onExit)` (compatível com o loop principal do Wails):
  - Itens do menu: **Abrir Mesh**, **Pausar Todos os Downloads**, **Retomar Downloads** e **Sair** (encerramento limpo fechando torrents e banco SQLite).
- [x] Implementar mecanismo de economia de RAM ao esconder para a bandeja:
  - Quando `unload_ui_on_tray == true` e a janela for ocultada, salvar a rota atual do React e navegar a WebView para `about:blank` (liberando memória do processo WebView2/WebKit).
  - Ao clicar em **Abrir Mesh** na bandeja, restaurar a janela e recarregar a aplicação na rota salva.
- [x] Construir o Shell UI em `frontend/src/`:
  - Barra de título customizada (`36px`) com logo geométrico **MESH**, indicador discreto de status do `mesh-server` (online/offline) e controles de janela.
  - Sidebar esquerda (`220px`) com navegação: **Explorar**, **Biblioteca**, **Downloads** (com badge de downloads ativos), **Fontes** e **Configurações**.

---

### Etapa 4: Telas Completas do Frontend (`frontend/src/features/`)
*Objetivo: Implementar todas as interfaces de usuário conectadas aos bindings Go do `app.go`.*

- [x] **Explorar (`features/explore`):**
  - Barra de busca instantânea conectada ao SQLite FTS5 (`SearchLocalCatalog`), filtro por gênero e alternância entre *Catálogo Disponível nas Minhas Fontes* e *Catálogo Geral do Servidor*.
  - Grid de cards com capa vertical `600x900`, título, ano, gêneros e badge indicando quantas opções de repack estão disponíveis nas fontes locais.
  - **Drawer / Página de Detalhes do Jogo:** Banner `library_hero`, screenshots, sinopse, desenvolvedor, caminhos de save suportados e lista agrupada de todos os repacks encontrados nas fontes do usuário (mostrando fonte de origem, nome do release, tamanho, data e botão **Baixar via Torrent**).
  - **Painel de detalhes reutilizável (`GameDetail`):** componente único para Explorar e Biblioteca; no Explorar, busca/filtros/página e o jogo aberto vivem no `App` e sobrevivem à troca de abas (voltar reabre o mesmo jogo no mesmo ponto, com “← Voltar para Explorar”).
- [x] **Fontes (`features/sources`):**
  - Formulário para adicionar nova URL JSON Hydra (com botão rápido para colar URL).
  - Lista de fontes cadastradas com switch ativo/inativo, contador de jogos indexados, data da última sincronização, botão **Sincronizar Agora** (com feedback de progresso) e botão **Remover**.
- [x] **Downloads (`features/downloads`):**
  - Painel superior com velocidade total de download/upload em `JetBrains Mono` e botões globais (*Pausar Todos* / *Retomar Todos*).
  - Lista de torrents com barra de progresso roxa (`#7C3AED`), tamanho baixado/total, velocidade, peers conectados, ETA e ações (*Pausar/Retomar*, *Abrir Pasta*, *Remover* com opção de apagar arquivos).
- [x] **Biblioteca (`features/library`):**
  - Grid/lista dos jogos instalados localmente com tempo total jogado (`JetBrains Mono`), status do último Cloud Save e botão principal **Jogar** (que muda para **Em Execução** enquanto o jogo estiver aberto).
  - Modal **Adicionar / Vincular Jogo Local**: permite selecionar um `.exe` no computador e associá-lo a um `steam_app_id` do catálogo (para jogos já instalados antes do Mesh ou baixados externamente).
  - Drawer de **Cloud Saves do Jogo**: exibe pasta de save detectada (com botão para personalizar pasta), histórico das últimas 5 versões na nuvem (`GET /api/v1/saves/{appId}`) e botões **Fazer Backup Agora** e **Restaurar Versão**.
  - **Card abre o detalhe:** clicar na capa, no título ou na área livre do card abre o `GameDetail` com “← Voltar para Biblioteca” (título/capa locais como fallback quando o cache do catálogo está incompleto); **Jogar**, **Cloud Saves** e **Remover** usam `stopPropagation`.
- [x] **Configurações (`features/settings`):**
  - **Conta Mesh:** Login / Criar Conta diretamente no launcher (`POST /api/v1/auth/login` / `register`), exibindo usuário conectado, cota de saves usada e botão *Desconectar*.
  - **Servidor:** Campo editável de URL do servidor (padrão `https://mesh.dinolabz.duckdns.org`) com botão *Testar Conexão* (`GET /health`).
  - **Downloads & Rede:** Seletor nativo de pasta padrão (`runtime.OpenDirectoryDialog`), limite de velocidade download/upload (`KB/s`), máximo de conexões por torrent e toggle *Semear após concluir*.
  - **Sistema & Memória:** Toggle *Minimizar para a bandeja ao fechar* e *Descarregar interface na bandeja para economizar RAM*.

---

### Etapa 5: Game Runner Multi-OS & Automação de Cloud Save
*Objetivo: Rastrear sessões de jogo com precisão e automatizar backup/restauração de saves com segurança.*

- [x] Implementar `internal/runner`:
  - `process_windows.go` (`//go:build windows`): iniciar o processo via `exec.Command` (configurando `Dir` como o diretório do `.exe`) e monitorar não apenas o PID principal, mas toda a árvore de processos filhos (evitando falso encerramento quando jogos abrem via launcher intermediário).
  - `process_linux.go` (`//go:build linux`): iniciar executável nativo ou via Wine/Proton configurado e monitorar grupo de processos via `/proc`.
  - Ao encerrar o jogo, calcular a duração da sessão em minutos, somar ao `playtime_minutes` no SQLite e chamar `serverclient.UpsertLibraryGame` em background (enfileirando retry local caso esteja offline).
- [x] Implementar `internal/savesync`:
  - `paths_windows.go` (`//go:build windows`): resolver variáveis estilo Windows (`%APPDATA%`, `%LOCALAPPDATA%`, `%USERPROFILE%`, `%PUBLIC%`, `%PROGRAMDATA%`, `%DOCUMENTS%`) e curingas de ID de usuário (ex.: pastas numéricas do Steam/Ubisoft) para localizar a pasta real no disco.
  - `paths_linux.go` (`//go:build linux`): resolver caminhos XDG (`~/.config`, `~/.local/share`) e prefixos Wine/Proton (`~/.local/share/Steam/steamapps/compatdata/{appId}/pfx/drive_c/...`).
  - `zip_safe.go`: compactar recursivamente a pasta de save em `.zip` temporário, calcular `SHA-256` em hex minúsculo e validar extrações contra *Zip Slip* (`..`, caminhos absolutos, symlinks).
  - **Fluxo Pré-Jogo (`SyncBeforeLaunch`):** Se o usuário estiver logado e `auto_cloud_save` estiver ativo, consultar `GET /api/v1/saves/{appId}`; se o snapshot mais recente na nuvem diferir do `last_synced_sha256` local, emitir evento para a UI perguntar se deseja restaurar antes de abrir o jogo (criando obrigatoriamente um backup `.zip` preventivo local antes de sobrescrever).
  - **Fluxo Pós-Jogo (`SyncAfterExit`):** Compactar a pasta de save, calcular `SHA-256` e, se for diferente de `last_synced_sha256`, enviar automaticamente via `POST /api/v1/saves/{appId}` com nota `"Auto-sync pós-sessão"`, atualizando `last_synced_sha256` no SQLite.
- [x] Escrever testes unitários para expansão de variáveis `%APPDATA%`/`%USERPROFILE%`, compactação/extração segura contra *Zip Slip*, backup preventivo local e detecção de alteração por `SHA-256`.

> **Nota da Etapa 5 (2026-12-13):** `savesync` completo (`zip_safe.go` com validação pré-extração contra Zip Slip/symlinks/drive letters, `paths_windows/linux` com XDG e Wine/Proton, `syncer.go` com `ResolveSaveDir`/`CheckBeforeLaunch`/`RestoreSnapshot` com backup preventivo obrigatório/`BackupNow`/`SyncAfterExit` com dedupe por SHA-256 e evento `saves:synced`) e `runner` completo (trava de um jogo por vez, árvore de processos via Toolhelp32 no Windows e `/proc` no Linux, `games:state`, playtime/`last_played_at` no SQLite, `UpsertLibraryGame` e `SyncAfterExit` ao encerrar). Bindings `LaunchGame`/`GetRunningGameAppID`/`CheckSaveConflict`/`ResolveGameSaveDir`/`BackupSaveNow`/`RestoreCloudSave` reais; Biblioteca com modal pré-jogo de conflito, indicador “Em Execução” e drawer reativo a `saves:synced`.

---

### Etapa 6: Empacotamento Windows, Build Linux & Release
*Objetivo: Gerar o instalador de produção para Windows, validar o binário Linux e preparar distribuição.*

- [x] Configurar `build/windows/installer/` (NSIS) garantindo detecção/instalação automática do **Microsoft Edge WebView2 Runtime** caso ausente no Windows do usuário.
- [x] Validar compilação e empacotamento em ambos os alvos:
  - Linux nativo: `wails build -tags webkit2_41`
  - Windows 64-bit: `wails build -platform windows/amd64 -nsis`
- [x] Implementar verificação discreta de atualização no startup (`GET /api/v1/releases/latest`) exibindo um banner na barra superior quando houver versão mais nova disponível no `mesh-server`.
- [x] Configurar workflow opcional de GitHub Actions (`.github/workflows/release.yml`) em runner `windows-latest` para gerar automaticamente o instalador `Mesh-Setup-<versao>-amd64.exe` e imprimir seu hash `SHA-256` para cadastro no `DESKTOP_RELEASE_JSON` do `mesh-server`.

> **Nota da Etapa 6 (2026-12-13):** `build/windows/installer/project.nsi` (template oficial Wails v2 com `wails.webview2runtime`: detecta o runtime pelo registro e instala o bootstrapper silenciosamente; instalador validado localmente com NSIS 3.13 gerando `mesh-launcher-amd64-installer.exe`); `CheckLauncherUpdate` + badge “Atualização” na `TitleBar`; `.github/workflows/release.yml` em tags `v*` com jobs Windows (NSIS, `Mesh-Setup-<versao>-amd64.exe` + SHA-256 no summary) e Linux (`webkit2_41`) publicando checksums na GitHub Release. O build Linux é validado no CI (requer WebKitGTK nativo); localmente valida-se `GOOS=linux go vet ./internal/...`.
>
> **Nota da Beta 1.0 (2026-12-15):** versão `1.0.0-beta.1` com `currentVersion` injetável no CI via `-ldflags "-X main.currentVersion=<tag sem v>"` (fallback local `1.0.0-beta.1`); comparação SemVer com pré-lançamento (`1.0.0-beta.1 < 1.0.0`, prefixo `v` normalizado) para não acender badge falso na própria release; NSIS usa `VIProductVersion`/`VIFileVersion`/`FileVersion` numéricos `1.0.0.0` (makensis rejeita `-beta.1` nesses campos), mantendo `1.0.0-beta.1` nos textos visíveis (`ProductVersion`, `DisplayVersion`) e no nome do instalador; workflow consolida `checksums-sha256.txt` e anexa instalador Windows, binário Linux e checksums na GitHub Release.

---

### Etapa 7: Login obrigatório (auth gate), catálogo de espelhos do servidor & sync confiável

- [x] **Auth gate na UI:** abertura valida a sessão (`GetSessionStatus`) antes de montar Explorar/Biblioteca/Downloads/Fontes; sem sessão válida (sem token salvo, revogada com `401`/`403` ou após Sair) exibe apenas a tela de Login/Criar Conta (dark Mesh, titlebar frameless ativa, URL do servidor ajustável de forma discreta). Evento `auth:session-expired` (refresh falhou com `401`/`403`) limpa os tokens e volta ao gate imediatamente.
- [x] **Backend estrito:** bindings dependentes do servidor (`SyncSource`, `SyncAllSources`, importação com resolução, `ListServerMirrors`, `SetServerMirrorEnabled`, busca no servidor, cloud saves) exigem sessão (`requireAuth`); `POST /catalog/resolve` e `GET /games*` do `serverclient` passaram a enviar JWT com auto-refresh.
- [x] **Correção do “Sincronizar” infinito — causa raiz:** a promise do Wails nunca assentava porque `ResolveTitles` era chamado com o contexto de vida inteira do app e um `http.Client` sem timeout (resposta travada = pendente para sempre), sem eventos de progresso nem consulta de estado, e a conclusão global de títulos a cada fonte amplificava a espera. Correção: timeouts finitos por requisição/lote (cliente do servidor + 180s por lote de resolve), índice O(1) de cache local, eventos `sources:sync-started/progress/finished` via `EventEmitter`, binding `GetSyncStatus()` como fonte autoritativa, single-flight no `Syncer` e término garantido do estado em `defer` (sucesso ou erro) com recarga imediata de contadores na UI.
- [x] **Catálogo padrão de fontes do servidor:** `ListAvailableMirrors` (`GET /api/v1/mirrors`) + bindings `ListServerMirrors()`/`SetServerMirrorEnabled(slug, name, mirrorURL, enabled)`; ativar cria/reativa a fonte local `{server}/mirrors/{slug}.json` (sem duplicar pela URL) e sincroniza em background; desativar marca `enabled=false`. UI: seção em destaque “Fontes Disponíveis no Servidor” com toggle direto, acima de “Fontes Personalizadas (Manual / JSON Local)” (URLs manuais e importação preservadas; fontes do servidor não duplicam na lista manual).
- [x] **Download autenticado de espelhos próprios:** com host igual ao `server_url`, o `syncer` anexa `Authorization: Bearer` (lido do `serverclient`) e faz retry único após refresh em `401`; JWT nunca é enviado a domínios de terceiros.
- [x] **Sync automática + botão “Sincronizar Tudo”:** sessão validada no startup ou login/cadastro recém-concluído dispara `SyncAll` em goroutine (UI abre/entra sem esperar a rede); clique concorrente apenas acompanha a execução única (progresso `Sincronizando 1/3…` na tela de Fontes e indicador discreto na sidebar), sem segunda rotina paralela.
- [x] **Progresso por título + cache negativo (correção de follow-up):** em fontes grandes a 1ª resolução leva horas no servidor (lotes frios com rate-limit da Steam), então `SyncStatus` passou a expor `pending_titles`/`resolved_titles` atualizados por lote (sidebar e botão mostram `X/total títulos`) e títulos que o servidor respondeu como não-resolvidos são registrados em `resolve_attempts` (migration `000002`, TTL de 7 dias) para não serem reenviados a cada abertura. Contadores da seção de fontes pessoais somam apenas fontes manuais; itens de espelhos do servidor são exibidos por espelho como “itens neste aparelho”.
- [x] **Instância única + passada de resolução limitada:** baixar/indexar o JSON é rápido, mas enriquecer milhares de títulos frios é limitado pelo rate-limit da Steam no servidor (~20 títulos/min frios). A passada de resolução por sync tem orçamento (2 min) retomável — a sincronização termina com `pending_titles` restante e a próxima retoma sem refazer o que já foi resolvido. O app ganhou trava de instância única (`instance.lock` com PID): como fechar só esconde na bandeja, uma segunda abertura encerrava-se duplicando syncs no mesmo SQLite/servidor; agora a segunda instância encerra na hora.

---

### Etapa 8: Catalog-First — catálogo incremental local + matching 100% local

- [x] **Sync incremental do catálogo:** `SyncCatalog` consome `GET /api/v1/catalog/sync` (`since` + cursor `after_id`, `ETag`/`304`, gzip transportado, refresh em 401), com upsert em lote por página em transação única no `catalog_cache` (novas colunas `normalized_name`/`header_url`/`popularity_score`, migration `000003`), FTS5 do catálogo (`catalog_cache_fts`) para busca instantânea e watermark (`catalog_last_synced_at`/`catalog_etag`) em `catalog_meta`. Detalhe completo sob demanda via `GET /catalog/{appId}` (`GetCatalogGameDetails`), persistido após o primeiro acesso.
- [x] **Matching 100% local (sem `/catalog/resolve`):** a sincronização de fontes parou de enviar lotes de 50 títulos ao vivo — removidos o `TitleResolver`, o cache negativo de tentativas e o aviso de “títulos aguardando metadados”. Após parsear o Hydra, cruza-se em memória `normalized_name (servidor) | NormalizeTitle(nome) | slug` → `app_id` do `catalog_cache` e vincula `source_items` na mesma passada; sem match fica `app_id NULL` sem bloquear nada. `RematchUnlinked` religa pendentes sempre que o catálogo atualiza.
- [x] **ETag por fonte:** colunas `etag`/`last_modified` em `sources` (migration `000004`); sync HTTP envia `If-None-Match` e um `304` encerra a fonte como sucesso atualizando `last_synced_at` (sem baixar/reprocessar).
- [x] **Ativar/desativar/remover:** desativar preserva fonte e itens no SQLite (pula syncs automáticas) e filtra `sources.enabled = 1` em todas as contagens/opções/Explorar — as opções somem na hora e voltam ao reativar (com verificação leve via ETag); remover fonte manual apaga fonte + itens em cascata.
- [x] **Explorar unificado:** uma tela só sobre `catalog_cache` (popularidade DESC, paginação 24/página, hero do catálogo, busca FTS5 Ctrl+K, chips de gênero e toggle “Somente com fontes ativas”); badge de fontes só quando há fonte ativa; detalhe sem fonte ativa mostra a página completa com o estado “Nenhuma das suas fontes ativas possui este jogo” + atalho para Fontes. Acabaram as abas “Minhas Fontes” vs “Servidor” e os cards crus sem capa.
- [x] **Fluxo de abertura:** login/startup e “Sincronizar Tudo” executam em goroutine única (single-flight): `SyncCatalog` → rematch → lista de espelhos → sync das fontes habilitadas, emitindo `catalog:sync-started/finished` e `sources:sync-*`; Fontes e Explorar atualizam na hora via eventos (sem trocar de tela).

---

## 7. Definition of Done (DoD) por Etapa

Antes de concluir qualquer etapa no `mesh-launcher`:
1. **Isolamento Verificado:** Confirmar que `internal/` não importa `wails/v2/pkg/runtime` e que nenhum código de plataforma vaza sem *build tag* (`_windows.go` / `_linux.go`).
2. **Testes & Análise Estática Verdes:**
   ```bash
   go vet ./...
   GOOS=windows GOARCH=amd64 go vet ./...
   go test -race ./...
   cd frontend && npm run lint && npm run typecheck && npm run build
   ```
3. **Progresso Atualizado:** Marcar os itens concluídos (`[x]`) neste arquivo `PLANO_ACAO.md`.
