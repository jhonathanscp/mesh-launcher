<div align="center">

<img src="./docs/assets/banner.svg" alt="Mesh Launcher Banner" width="100%" />

<br />

[![Release Workflow](https://img.shields.io/github/actions/workflow/status/jhonathanscp/mesh-launcher/release.yml?branch=main&style=for-the-badge&logo=githubactions&logoColor=white&label=Release%20CI&color=6366F1)](https://github.com/jhonathanscp/mesh-launcher/actions/workflows/release.yml)
![Go Version](https://img.shields.io/badge/Go-1.27%2B-00ADD8?style=for-the-badge&logo=go&logoColor=white)
![Wails v2](https://img.shields.io/badge/Wails-v2-DF0000?style=for-the-badge&logo=go&logoColor=white)
![React 19](https://img.shields.io/badge/React-19-20232A?style=for-the-badge&logo=react&logoColor=61DAFB)
![TypeScript](https://img.shields.io/badge/TypeScript-5.8-3178C6?style=for-the-badge&logo=typescript&logoColor=white)
![CGO Zero](https://img.shields.io/badge/CGO__ENABLED-0-22C55E?style=for-the-badge)
![Platforms](https://img.shields.io/badge/OS-Windows%20%7C%20Linux-1E293B?style=for-the-badge&logo=windows&logoColor=white)

<br />

**[Recursos](#-recursos-principais)** • **[Arquitetura](#-arquitetura)** • **[Stack](#-stack-tecnológica)** • **[Atalhos & Bandeja](#-atalhos--bandeja-do-sistema)** • **[Desenvolvimento](#-desenvolvimento-e-build)** • **[Estrutura](#-estrutura-do-projeto)**

</div>

<br />

<img src="./docs/assets/divider.svg" alt="" width="100%" />

## ✨ Visão Geral

O **Mesh Launcher** é um launcher desktop nativo e ultraleve construído em **Go (`CGO_ENABLED=0`) + Wails v2 + React 19 + Tailwind CSS v4**.  
Ele unifica exploração de catálogo, indexação local em SQLite pure-Go, downloads híbridos (BitTorrent + HTTP direto), execução monitorada de jogos, sincronização de saves na nuvem e modo residente na bandeja com consumo reduzido de memória.

---

## 🚀 Recursos Principais

<table>
  <tr>
    <td width="50%" valign="top">
      <h3>🧭 Explorar & Catálogo Inteligente</h3>
      <ul>
        <li><strong>Em Alta esta Semana:</strong> ordenação semanal dinâmica com fallback automático no cache local (<code>catalog_cache</code>).</li>
        <li><strong>Jogos Similares Locais:</strong> recomendações calculadas offline em SQLite por gêneros, desenvolvedor, popularidade e fontes ativas.</li>
        <li><strong>Filtros Combináveis & Preservação de Scroll:</strong> filtragem por fonte, protocolo, ano e cloud saves sem perder a posição da grade ao voltar.</li>
        <li><strong>Cards por Hoster + Ordenação DESC:</strong> cada opção é exibida separadamente e ordenada da liberação mais recente para a mais antiga.</li>
      </ul>
    </td>
    <td width="50%" valign="top">
      <h3>⚡ Motor de Downloads Híbrido</h3>
      <ul>
        <li><strong>BitTorrent + HTTP Roteado:</strong> suporte a torrents (<code>anacrolix/torrent</code>) e hosters HTTP diretos com resolução dedicada.</li>
        <li><strong>ETA & Velocidade Suavizados:</strong> média móvel exponencial (EMA) elimina saltos bruscos no tempo restante exibido.</li>
        <li><strong>Pausa Inteligente ao Jogar:</strong> ao abrir um jogo, downloads ativos são pausados automaticamente e retomados quando a sessão termina.</li>
        <li><strong>Indicador na Sidebar:</strong> contagem e progresso ao vivo acessíveis de qualquer tela.</li>
      </ul>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>🏷️ Taxonomia, Fontes & Mídia</h3>
      <ul>
        <li><strong>Classificação Automática:</strong> identifica <code>Repack</code>, <code>Pré-instalado</code>, <code>Portable</code>, suporte a idiomas, tags <code>Online / Coop</code>, hosters recomendados e dicas de DLCs.</li>
        <li><strong>Fontes sem Travamentos:</strong> estado otimista em lote permite ativar/desativar múltiplas fontes e sincronizar apenas ao aplicar ou sair da tela.</li>
        <li><strong>Trailer & Capturas em Lightbox:</strong> player customizado em modal escuro (barra com buffer, volume, tela cheia e atalhos) e galeria ampliável que fecha no botão, no <code>Esc</code> ou clicando fora.</li>
      </ul>
    </td>
    <td width="50%" valign="top">
      <h3>🪶 Bandeja Moderna, RAM & Auto-Update</h3>
      <ul>
        <li><strong>Popup Nativo Win32:</strong> menu em tema escuro com status ao vivo, ícones vetoriais, badges e <strong>duplo clique no ícone da bandeja</strong> para restaurar o launcher.</li>
        <li><strong>Economia Real na Bandeja:</strong> descarga opcional do WebView2 e redução de working set (<code>EmptyWorkingSet</code>) enquanto minimizado, mantendo downloads e monitoramento ativos.</li>
        <li><strong>Cloud Saves & Playtime:</strong> vínculo por <code>.exe</code>, detecção de conflitos e backup automático pós-sessão.</li>
        <li><strong>Auto-Update Silencioso:</strong> verifica <code>/releases/latest</code> em segundo plano, valida <code>SHA-256</code> por plataforma e aplica ao reiniciar.</li>
      </ul>
    </td>
  </tr>
</table>

<img src="./docs/assets/divider.svg" alt="" width="100%" />

## 🧩 Arquitetura

O launcher mantém uma separação estrita entre a camada de UI (`frontend`), o shell Wails (`main` package) e o núcleo de domínio/infraestrutura em `internal/` (zero dependências de `wails/runtime` dentro de `internal/`).

```mermaid
flowchart LR
    UI["React 19 + TypeScript<br/>Tailwind CSS v4"] <-->|Wails Bindings & Events| APP["Wails App Shell<br/>app.go • tray_menu_windows.go"]
    APP --> DB["SQLite Pure-Go<br/>modernc.org/sqlite + migrations"]
    APP --> SRC["Sources & Taxonomy<br/>Parser • Matcher • Syncer"]
    APP --> DL["Hybrid Downloader<br/>Torrent + HTTP + EMA"]
    APP --> RUN["Game Runner<br/>Process Tree + Playtime"]
    APP --> SAVE["Cloud Save Sync<br/>SHA-256 Dedupe + Conflicts"]
    APP --> UPD["Silent Updater<br/>Release Check + Apply"]
    SRC <-->|HTTPS / JSON| SRV["mesh-server API"]
    SAVE <-->|HTTPS| SRV
    UPD <-->|GET /releases/latest| SRV
```

<img src="./docs/assets/divider.svg" alt="" width="100%" />

## 🛠️ Stack Tecnológica

<div align="center">

| Camada | Tecnologias |
| :--- | :--- |
| **Desktop Host** | `Go 1.27+` • `Wails v2` • `CGO_ENABLED=0` • `fyne.io/systray` • Win32/DWM API (`golang.org/x/sys`) |
| **Interface Web** | `React 19` • `TypeScript 5.8` • `Vite 7` • `Tailwind CSS v4` • `Lucide React` |
| **Persistência** | `modernc.org/sqlite` (Pure-Go) • Migrations SQL embutidas |
| **Rede & Downloads** | `anacrolix/torrent` • `refraction-networking/utls` • HTTP range & multi-hoster resolver |
| **Distribuição** | GitHub Actions • Windows NSIS + WebView2 Bootstrapper • Binário Linux `amd64` • Checksums `SHA-256` |

</div>

<img src="./docs/assets/divider.svg" alt="" width="100%" />

## ⌨️ Atalhos & Bandeja do Sistema

| Contexto | Ação | Comportamento |
| :--- | :--- | :--- |
| **Bandeja (Tray)** | `Duplo clique` no ícone | Restaura e traz a janela do Mesh Launcher para o primeiro plano |
| **Bandeja (Tray)** | `Clique direito` | Abre o menu nativo escuro com versão, status ao vivo, downloads e sair |
| **Player de Trailer** | `Espaço` / `K` | Reproduzir ou pausar o trailer |
| **Player de Trailer** | `←` / `→` | Retroceder ou avançar `5s` |
| **Player de Trailer** | `M` / `F` | Silenciar áudio (`M`) ou alternar tela cheia (`F`) |
| **Trailer & Capturas** | `Esc` ou clique fora | Fecha imediatamente o modal e libera os buffers do vídeo |
| **Galeria de Capturas** | `←` / `→` | Navegar entre as capturas de tela em alta resolução |

<img src="./docs/assets/divider.svg" alt="" width="100%" />

## 💻 Desenvolvimento e Build

### Pré-requisitos

- **Go** `1.27+`
- **Node.js** `20+` e **npm**
- **Wails CLI** v2 compatível com `go.mod` (`go install github.com/wailsapp/wails/v2/cmd/wails@<versão>`)
- *(Windows — opcional para instalador)* **NSIS** (`makensis` no `PATH`)

### Comandos principais (PowerShell)

```powershell
# 1. Instalar dependências do frontend
cd frontend
npm ci
cd ..

# 2. Executar em modo desenvolvimento (hot-reload)
$env:CGO_ENABLED = "0"
wails dev
```

### Testes e validações completas

```powershell
# Backend Go (obrigatório CGO_ENABLED=0)
$env:CGO_ENABLED = "0"
go vet ./...
go test -timeout 30s ./...

# Frontend (lint, typecheck, testes utilitários e build)
cd frontend
npm run lint
npm run typecheck
npm run test:utils
npm run build
cd ..
```

### Build de produção

```powershell
# Windows (NSIS Installer)
$env:CGO_ENABLED = "0"
wails build -platform windows/amd64 -nsis -ldflags "-X main.currentVersion=1.0.0-beta.2"

# Linux (amd64)
$env:CGO_ENABLED = "0"
wails build -platform linux/amd64 -ldflags "-X main.currentVersion=1.0.0-beta.2"
```

<details>
<summary><strong>📁 Estrutura do Projeto</strong></summary>

```text
mesh-launcher/
├── app.go                       # Bindings Wails, ciclo de vida, biblioteca, downloads e bandeja
├── main.go                      # Bootstrap frameless tray-first e instância única
├── tray.go / tray_menu_*.go     # Detector de duplo clique e menu popup nativo da bandeja
├── build/                       # Ícones (PNG/ICO) e template do instalador NSIS
├── docs/
│   ├── API_CONTRACT.md          # Contrato HTTP sincronizado com o mesh-server
│   └── assets/                  # Banner SVG animado e divisores visuais do README
├── frontend/
│   └── src/
│       ├── features/            # Explore (Em Alta, GameDetail, Lightboxes), Library, Downloads, Sources, Settings
│       └── shared/              # TitleBar, Sidebar, Logo, Tooltips, Modais e bindings Wails
└── internal/
    ├── config/                  # Preferências persistidas do launcher
    ├── database/                # SQLite pure-Go, migrations e repositórios
    ├── downloader/              # Engine híbrido Torrent + HTTP com suavização EMA
    ├── runner/                  # Inicialização de .exe, árvore de processos e playtime
    ├── savesync/                # Backup/restore de saves com SHA-256
    ├── serverclient/            # Cliente HTTP tipado para o mesh-server
    ├── sources/                 # Parser, sanitizador, matcher de AppID e taxonomia
    ├── sysmem/                  # Otimização de working set na bandeja
    └── updater/                 # Checagem silenciosa e aplicação de updates
```

</details>

<br />

<div align="center">

<img src="./docs/assets/divider.svg" alt="" width="100%" />

<br />

<sub>Construído com ❤️ para o ecossistema <strong>Mesh</strong> • <a href="https://github.com/jhonathanscp/mesh-launcher/releases">Releases</a> • <a href="https://github.com/jhonathanscp/mesh-server">mesh-server</a></sub>

</div>
