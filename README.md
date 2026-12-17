<p align="center">
  <img src="docs/assets/banner.svg" alt="Mesh Launcher — leve, privado e sincronizado na nuvem" width="100%">
</p>

<p align="center">
  <a href="https://github.com/jhonathanscp/mesh-launcher/actions/workflows/release.yml"><img src="https://img.shields.io/github/actions/workflow/status/jhonathanscp/mesh-launcher/release.yml?branch=main&style=for-the-badge&logo=githubactions&logoColor=white&label=Release%20CI" alt="Release CI"></a>
  <img src="https://img.shields.io/badge/Go-1.27%2B-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go 1.27+">
  <img src="https://img.shields.io/badge/Wails-v2-5B21B6?style=for-the-badge&logo=go&logoColor=white" alt="Wails v2">
  <img src="https://img.shields.io/badge/React-19-61DAFB?style=for-the-badge&logo=react&logoColor=09090F" alt="React 19">
  <img src="https://img.shields.io/badge/TypeScript-5.8-3178C6?style=for-the-badge&logo=typescript&logoColor=white" alt="TypeScript 5.8">
  <img src="https://img.shields.io/badge/CGO__ENABLED-0-22C55E?style=for-the-badge" alt="CGO_ENABLED=0">
  <img src="https://img.shields.io/badge/OS-Windows%20%7C%20Linux-1E1B2E?style=for-the-badge" alt="Windows | Linux">
</p>

<p align="center">
  <strong>Launcher Desktop Nativo em Go (Wails v2) + React 19</strong><br>
  Catálogo unificado · Downloads híbridos Torrent/HTTP · Cloud Saves versionados · Tray-first com economia real de RAM
</p>

<p align="center">
  <a href="#quickstart">Quickstart</a> ·
  <a href="#funcionalidades">Funcionalidades</a> ·
  <a href="#arquitetura">Arquitetura</a> ·
  <a href="#atalhos-e-bandeja">Atalhos e bandeja</a> ·
  <a href="#testes-e-build">Testes e build</a> ·
  <a href="docs/API_CONTRACT.md">Contrato da API</a>
</p>

---

<details open>
<summary><strong>Índice</strong></summary>

- [Visão geral](#visao-geral)
- [Funcionalidades](#funcionalidades)
- [Arquitetura](#arquitetura)
- [Atalhos e bandeja](#atalhos-e-bandeja)
- [Quickstart](#quickstart)
- [Testes e build](#testes-e-build)
- [Estrutura do repositório](#estrutura-do-repositorio)

</details>

<a id="visao-geral"></a>

## Visão geral

O **Mesh Launcher** é o cliente desktop oficial do ecossistema **Mesh**: um launcher frameless **tray-first** construído em **Go (`CGO_ENABLED=0`) + Wails v2 + React 19 + Tailwind CSS v4**, projetado para ser leve em execução e quase nulo em memória ao permanecer na bandeja do sistema.

O que ele faz:

- **Sincroniza e indexa fontes JSON localmente** no SQLite pure-Go (`modernc.org/sqlite`), aplicando sanitização de títulos, matching de AppID, taxonomia detalhada e ordenação em tempo real.
- **Gerencia downloads híbridos** (BitTorrent via `anacrolix/torrent` + HTTP direto multi-hoster), com suavização de velocidade/ETA (EMA) e pausa/retomada automática ao iniciar ou fechar um jogo.
- **Integra biblioteca, tempo de jogo e Cloud Saves** com o `mesh-server`, incluindo detecção de conflitos, backup pós-sessão deduplicado por `SHA-256` e auto-update silencioso.

> **Limite inviolável de privacidade:** fontes JSON, magnet links, infohashes e links de hosters permanecem 100% locais no PC do usuário. O launcher envia ao servidor apenas títulos já sanitizados para resolução de catálogo e saves compactados.

<a id="funcionalidades"></a>

## Funcionalidades

| Área | Destaques |
|---|---|
| **Explorar & Catálogo** | Tela inicial com **Em Alta esta Semana** (fallback local offline), preservação da posição de scroll ao voltar dos detalhes, filtros combináveis (fonte, protocolo, ano e cloud saves) e seção **Jogos Similares** calculada localmente no SQLite |
| **Opções de Download** | Um card separado por opção/hoster ordenado do mais recente para o mais antigo (`DESC`), com badges de **Formato** (`Repack`, `Pré-instalado`, `Portable`), **Idiomas**, **Online/Multiplayer**, qualidade do hoster e notas de DLCs |
| **Motor Híbrido** | BitTorrent (`anacrolix/torrent`) e HTTP direto roteado na mesma fila, com média móvel exponencial (EMA) para estabilizar velocidade/ETA e indicador ativo na barra lateral |
| **Mídia Integrada** | Card do **Trailer principal** abrindo um player customizado em modal escuro (controles auto-hide, barra com buffer, volume e tela cheia) e galeria de capturas clicável — ambos com botão fechar, `Esc` e clique fora |
| **Fontes Otimizadas** | Ativação/desativação em lote com estado local otimista: você alterna várias fontes seguidas sem recarregar a tela a cada clique, sincronizando apenas ao aplicar ou sair da aba |
| **Biblioteca & Sessão** | Vínculo de executável `.exe`, monitoramento da árvore de processos e playtime, pausa automática de downloads + ida para a bandeja ao jogar, e retomada apenas do que foi pausado automaticamente ao encerrar o jogo |
| **Bandeja & Economia de RAM** | Menu popup Win32 nativo em tema escuro com versão, status ao vivo e **duplo clique no ícone da bandeja** para restaurar a janela; descarga do WebView2 e `EmptyWorkingSet` enquanto minimizado |
| **Auto-Update Silencioso** | Checagem em segundo plano via `GET /releases/latest`, download e validação `SHA-256` por plataforma (Windows NSIS e Linux) com aviso discreto para aplicar ao reiniciar |

<a id="arquitetura"></a>

## Arquitetura

Separação estrita entre UI Web, camada Wails (`package main`) e núcleo Go em `internal/` (nenhum pacote em `internal/` importa `wails/runtime`):

```mermaid
flowchart LR
    UI["React 19 + TypeScript<br/>Tailwind CSS v4"] <-->|Wails Bindings & Events| Shell["App Shell (main package)<br/>app.go · tray_menu_windows.go"]
    Shell --> DB["SQLite Pure-Go<br/>modernc.org/sqlite + migrations"]
    Shell --> Sources["Sources & Taxonomy<br/>Parser · Matcher · Syncer"]
    Shell --> DL["Hybrid Downloader<br/>Torrent + HTTP + EMA"]
    Shell --> Runner["Game Runner<br/>Process Tree · Playtime"]
    Shell --> SaveSync["Cloud Save Sync<br/>SHA-256 Dedupe · Conflicts"]
    Shell --> Updater["Silent Updater<br/>Release Check · Apply"]
    Sources <-->|HTTPS / JSON| Server["mesh-server API"]
    SaveSync <-->|HTTPS| Server
    Updater <-->|GET /releases/latest| Server
```

<a id="atalhos-e-bandeja"></a>

## Atalhos e bandeja

| Contexto | Ação | Comportamento |
|---|---|---|
| **Bandeja (Tray)** | `Duplo clique` no ícone | Restaura a janela do launcher para o primeiro plano |
| **Bandeja (Tray)** | `Clique direito` | Abre o menu nativo escuro com status ao vivo, controle de downloads e sair |
| **Player de Trailer** | `Espaço` / `K` | Reproduzir ou pausar |
| **Player de Trailer** | `←` / `→` | Retroceder ou avançar `5s` |
| **Player de Trailer** | `M` / `F` | Silenciar áudio (`M`) ou alternar tela cheia (`F`) |
| **Trailer & Capturas** | `Esc` ou clique fora | Fecha o modal e libera imediatamente os buffers de mídia |
| **Galeria de Capturas** | `←` / `→` | Navegar entre as capturas de tela |

<a id="quickstart"></a>

## Quickstart

### Pré-requisitos

- **Go ≥ 1.27** (`CGO_ENABLED=0`)
- **Node ≥ 20 + npm**
- **Wails CLI v2** compatível com `go.mod`:
  ```powershell
  go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.2
  ```
- *(Windows — opcional para gerar instalador)* **NSIS** (`makensis` no `PATH`)

### Desenvolvimento local

```powershell
git clone git@github.com:jhonathanscp/mesh-launcher.git
cd mesh-launcher

# Instalar dependências do frontend
cd frontend
npm ci
cd ..

# Iniciar com hot-reload (obrigatório CGO_ENABLED=0)
$env:CGO_ENABLED = "0"
wails dev
```

<a id="testes-e-build"></a>

## Testes e build

```powershell
# Backend Go (sem CGO)
$env:CGO_ENABLED = "0"
go vet ./...
go test -timeout 30s ./...

# Frontend (lint, typecheck, testes utilitários e bundle)
cd frontend
npm run lint
npm run typecheck
npm run test:utils
npm run build
cd ..
```

```powershell
# Build de produção — Windows (NSIS Installer)
$env:CGO_ENABLED = "0"
wails build -platform windows/amd64 -nsis -ldflags "-X main.currentVersion=1.0.0-beta.2"

# Build de produção — Linux (amd64)
$env:CGO_ENABLED = "0"
wails build -platform linux/amd64 -ldflags "-X main.currentVersion=1.0.0-beta.2"
```

<a id="estrutura-do-repositorio"></a>

## Estrutura do repositório

<details>
<summary><strong>Ver árvore de pastas</strong></summary>

```text
mesh-launcher/
├── app.go                       # Bindings Wails, ciclo de vida, biblioteca, downloads e bandeja
├── main.go                      # Bootstrap frameless tray-first e instância única
├── tray.go / tray_menu_*.go     # Detector de duplo clique e popup nativo da bandeja
├── build/                       # Ícones (PNG/ICO) e script do instalador NSIS
├── docs/
│   ├── API_CONTRACT.md          # Contrato HTTP alinhado com o mesh-server
│   └── assets/                  # Banner e divisor SVG do README
├── frontend/
│   └── src/
│       ├── features/            # Explore (Em Alta, GameDetail, Lightboxes), Library, Downloads, Sources, Settings
│       └── shared/              # TitleBar, Sidebar, Logo, Tooltips, Modais e camada Wails
└── internal/
    ├── config/                  # Preferências locais do launcher
    ├── database/                # SQLite pure-Go, migrations e repositórios
    ├── downloader/              # Engine híbrido Torrent + HTTP com EMA
    ├── runner/                  # Execução de jogos, árvore de processos e playtime
    ├── savesync/                # Backup/restauração de saves com SHA-256
    ├── serverclient/            # Cliente HTTP tipado para o mesh-server
    ├── sources/                 # Parser, sanitizador, matcher de AppID e taxonomia
    ├── sysmem/                  # Otimização de working set na bandeja
    └── updater/                 # Auto-update silencioso com verificação SHA-256
```

</details>

---

<p align="center">
  <img src="docs/assets/divider.svg" alt="Mesh" width="100%">
</p>

<p align="center">
  <sub>Ecossistema <strong>Mesh</strong> · <a href="https://github.com/jhonathanscp/mesh-launcher/releases">Releases</a> · <a href="https://github.com/jhonathanscp/mesh-server">mesh-server</a></sub>
</p>
