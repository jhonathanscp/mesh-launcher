# AGENTS.md — Mesh Launcher (`mesh-launcher`)

Este arquivo define a arquitetura, as regras de isolamento de plataforma, os padrões de segurança e os comandos de verificação obrigatórios para agentes de IA que atuam no repositório **`mesh-launcher`** (`git@github.com:jhonathanscp/mesh-launcher.git`).

---

## 1. Visão Geral e Papel do Repositório

O **`mesh-launcher`** é o cliente desktop multiplataforma (MVP para **Windows 10/11 64-bit**, preparado para **Linux**) do ecossistema **Mesh**, desenvolvido em **Go 1.23+ + Wails v2 + React + TypeScript + Tailwind CSS**.

### Responsabilidades e Fronteiras
* **Local-First para Fontes e Downloads:** URLs de provedores JSON (padrão Hydra) e `magnet links` são baixados, indexados no SQLite local e processados pelo motor BitTorrent exclusivamente na máquina do usuário. **Nunca** envie `magnet links`, `infohashes` ou URLs de fontes para o `mesh-server`.
* **Comunicação com o `mesh-server`:** Conecta-se à instância hospedada em `https://mesh.dinolabz.duckdns.org` (configurável pelo usuário) seguindo estritamente o contrato documentado em `docs/API_CONTRACT.md` — enviando apenas títulos sanitizados em lotes de até 50 itens para `/api/v1/catalog/resolve`, autenticando via JWT e sincronizando biblioteca e *Cloud Saves*.
* **Arquitetura Tray-First:** Minimizar ou fechar a janela mantém o processo Go ativo na bandeja do sistema (*System Tray*) enquanto descarrega a WebView (`about:blank`) para economizar memória RAM.

---

## 2. Estrutura de Diretórios

```text
mesh-launcher/
├── AGENTS.md                       # Este guia de regras e convenções
├── PLANO_ACAO.md                   # Roadmap e checklist de etapas do cliente desktop
├── go.mod                          # [github.com/jhonathanscp/mesh-launcher](https://github.com/jhonathanscp/mesh-launcher) (Go 1.23+)
├── wails.json                      # Configuração do Wails v2
├── main.go                         # Entrypoint, janela frameless, System Tray e ciclo de vida
├── app.go                          # Struct App e bindings Wails expostos para o frontend React
├── docs/
│   ├── API_CONTRACT.md             # Contrato HTTP sincronizado do mesh-server
│   └── design/                     # Referências visuais (se presentes)
├── internal/
│   ├── config/                     # Configurações locais persistidas (os.UserConfigDir)
│   ├── database/
│   │   ├── sqlite.go               # Conexão modernc.org/sqlite (WAL mode, busy_timeout)
│   │   └── migrations/             # SQLs embutidos via embed.FS (incl. tabela virtual FTS5)
│   ├── sources/
│   │   ├── parser.go               # Parser JSON padrão Hydra (name, downloads[].title/uris/size/date)
│   │   ├── sanitizer.go            # Limpeza de tags ([FitGirl], v1.04, MULTi12) -> título base
│   │   └── syncer.go               # Atualização das fontes e resolução em lote via mesh-server
│   ├── serverclient/               # Cliente HTTP para o mesh-server (JWT auto-refresh, offline-safe)
│   ├── downloader/
│   │   ├── provider.go             # Interface DownloadProvider e tipos de telemetria
│   │   ├── torrent.go              # Implementação BitTorrent (anacrolix/torrent)
│   │   └── http_stub.go            # Stub estruturado para downloads diretos HTTP (v2)
│   ├── runner/
│   │   ├── runner.go               # Orquestração de execução e contagem de playtime_minutes
│   │   ├── process_windows.go      # Rastreamento de árvore de PIDs no Windows (//go:build windows)
│   │   └── process_linux.go        # Rastreamento de processos no Linux (//go:build linux)
│   └── savesync/
│       ├── syncer.go               # Compactação ZIP, cálculo SHA-256, backup preventivo e upload/restore
│       ├── paths_windows.go        # Expansão de %APPDATA%, %LOCALAPPDATA%, %USERPROFILE%
│       └── paths_linux.go          # Expansão XDG e prefixos Wine/Proton (compatdata)
└── frontend/                       # SPA React + TypeScript + Tailwind CSS v4
    ├── src/index.css               # Tailwind v4 CSS-first (@theme com os tokens Mesh)
    └── src/
        ├── features/               # explore, library, downloads, sources, settings
        └── shared/                 # Wrappers tipados do Wails, hooks de eventos e UI base
```

---

## 3. Regras Críticas de Engenharia e Segurança (Invioláveis)

1. **Zero CGO no Banco Local:** Utilize exclusivamente `modernc.org/sqlite` (driver `"sqlite"`) para que o binário compile sem dependências C tanto no Linux quanto no cross-compile para Windows (`GOOS=windows GOARCH=amd64`).
2. **Privacidade das Fontes:** Nenhum payload enviado ao `mesh-server` pode conter URLs de provedores JSON, `magnet links` ou `infohashes`. O endpoint `POST /api/v1/catalog/resolve` deve receber exclusivamente títulos sanitizados (máximo de 50 itens por requisição).
3. **Backup Preventivo e Proteção contra Zip Slip:** Antes de extrair um `.zip` baixado da nuvem sobre a pasta local de save do usuário, crie obrigatoriamente uma cópia de segurança temporária local e valide todas as entradas do arquivo contra *Zip Slip* (`..`, caminhos absolutos ou symlinks).
4. **Isolamento de Sistema Operacional:** Qualquer código que utilize APIs do Windows (`win32`, `tasklist`, variáveis `%APPDATA%`) ou Linux (`procfs`, `XDG`, prefixos Wine/Proton) deve ser isolado em arquivos `*_windows.go` e `*_linux.go` com *build tags* explícitas (`//go:build windows` e `//go:build linux`).
5. **System Tray Compatível com Wails v2:** Ao integrar `fyne.io/systray` com Wails v2, utilize `systray.Register(onReady, onExit)` em vez de `systray.Run(...)` para não bloquear a thread principal exigida pelo `wails.Run(...)`.
6. **Desacoplamento do Runtime Wails:** Os pacotes em `internal/` **não devem importar** `github.com/wailsapp/wails/v2/pkg/runtime`. Para emitir eventos assíncronos (como progresso de torrents ou status de sincronização de saves), defina uma interface `EventEmitter` (`Emit(eventName string, data ...any)`) injetada por `app.go`.

---

## 4. Comandos de Desenvolvimento, Testes e Build

Execute os comandos correspondentes antes de concluir qualquer tarefa:

### Go Core (`/`)
```bash
# Análise estática
go vet ./...

# Testes unitários com detector de race condition (inclui testes SQLite em memória)
go test -race ./...

# Validar compilação cruzada do núcleo Go para Windows 64-bit
GOOS=windows GOARCH=amd64 go vet ./...
```

### Frontend (`/frontend`)
```bash
cd frontend && npm install
cd frontend && npm run lint
cd frontend && npm run typecheck
cd frontend && npm run build
```

### Wails Desktop Build
```bash
# Desenvolvimento local no Arch Linux (ABI webkit2gtk-4.1)
wails dev -tags webkit2_41

# Build de produção Linux
wails build -tags webkit2_41

# Build de produção Windows 64-bit
wails build -platform windows/amd64
```

---

## 5. Convenções Técnicas por Camada

### SQLite Local (`internal/database`)
* **Configuração de Conexão:** Abra o banco configurando `_pragma=journal_mode(WAL)`, `_pragma=busy_timeout(5000)` e `_pragma=foreign_keys(ON)` para evitar erros de *database locked* entre goroutines de download, sincronização de fontes e leitura da UI.
* **Busca Textual:** Utilize a tabela virtual **FTS5** (`source_items_fts`) sincronizada por triggers SQL para consultas instantâneas no catálogo local.

### Cliente HTTP do Servidor (`internal/serverclient`)
* **Endpoint Padrão:** Configure `https://mesh.dinolabz.duckdns.org` como URL padrão do servidor (alterável nas configurações do usuário).
* **Renovação de Sessão:** Intercepte respostas `401 Unauthorized`, renove o par de tokens via `POST /api/v1/auth/refresh` protegido por `sync.Mutex` (evitando múltiplas chamadas simultâneas de refresh) e persista os novos tokens no `config`.
* **Resiliência Offline:** Falhas de rede ou indisponibilidade do servidor não devem travar o uso local da biblioteca, fontes já indexadas ou downloads BitTorrent ativos.
* **Tratamento de Erros:** Parseie o envelope padronizado `{ "error": { "code": "...", "message": "..." } }` definido em `docs/API_CONTRACT.md`.

### Frontend (`frontend/src`)
* **TypeScript Estrito:** Proibido o uso de `any` ou `@ts-ignore`.
* **Design System Oficial Mesh:** Dark Mode com roxo profundo — fundo canvas `#09090F`, superfícies `#11111A` e `#181824`, bordas `rgba(139, 92, 246, 0.16)`, destaque primário `#5B21B6` (hover `#6D28D9`, acento `#7C3AED`), tipografia `Plus Jakarta Sans` para UI e `JetBrains Mono` para velocidades (`MB/s`), tamanhos, hashes `SHA-256`, horas jogadas e caminhos de pasta.
* **Eventos Wails:** Sempre registre listeners `EventsOn` dentro de `useEffect` retornando a função de cleanup (`EventsOff`).

---

## 6. Definition of Done (DoD)

1. Leia `PLANO_ACAO.md` e `docs/API_CONTRACT.md` antes de implementar cada etapa.
2. Escreva testes unitários com mocks/fakes para parsers JSON, sanitizador de títulos, queries SQLite/FTS5, cliente HTTP do servidor, fila de downloads e compactação/validação de saves.
3. Garanta que `go vet ./...`, `go test -race ./...`, `GOOS=windows GOARCH=amd64 go vet ./...` e `cd frontend && npm run lint && npm run typecheck && npm run build` executem sem erros.
4. Marque os itens concluídos (`[x]`) em `PLANO_ACAO.md`.
