---
name: "Mesh Design System"
description: "Dark-first, precision-engineered desktop game launcher design system inspired by Steam Big Picture, Playnite, Raycast, and Linear."
---

## Overview

Mesh is a high-performance, frameless desktop game launcher built for players who value speed, clarity, and total control over their unified catalog, local Hydra JSON sources, BitTorrent downloads, and cloud saves. The visual language rejects noisy "gamer" clichés and excessive neon in favor of deep obsidian surfaces, refined violet accents, crisp typographic hierarchy, and monospace telemetry.

The interface is strictly dark-mode (`#09090F` canvas) with three clear tonal surface tiers, subtle violet hairline borders (`rgba(139, 92, 246, 0.16)`), consistent corner radii (`12px` for cards, `8px` for buttons and inputs), and restrained `backdrop-blur` glassmorphism on floating bars and modal overlays.

## Colors

The palette anchors on a deep obsidian canvas (`#09090F`) paired with a rich deep-violet primary (`#5B21B6`) and crisp violet indicators (`#8B5CF6`, `#A78BFA`). Status colors are strictly semantic: emerald for Cloud Synced / Completed, amber for Paused / Pending Backup, and coral red for Errors.

- **Background & Surfaces:** `#09090F` (Canvas), `#11111A` (Sidebar & Containers), `#181824` (Elevated Cards, Modals, Inputs).
- **Primary & Accents:** `#5B21B6` (Primary Action), `#6D28D9` (Hover), `#7C3AED` (Focus / Subtle Border Glow), `#8B5CF6` & `#A78BFA` (Indicators & Active Highlights).
- **Typography Colors:** `#F4F4F6` (Primary), `#9CA3AF` (Secondary), `#6B7280` (Muted).
- **Semantic Status:** `#10B981` (Success / Synced), `#F59E0B` (Warning / Paused), `#EF4444` (Error).

```yaml
colors:
  background: "#09090F"
  on-background: "#F4F4F6"
  surface: "#11111A"
  on-surface: "#F4F4F6"
  surface-variant: "#181824"
  on-surface-variant: "#9CA3AF"
  surface-elevated: "#202030"
  on-surface-elevated: "#F4F4F6"
  primary: "#5B21B6"
  on-primary: "#F4F4F6"
  primary-hover: "#6D28D9"
  primary-glow: "#7C3AED"
  secondary: "#8B5CF6"
  on-secondary: "#09090F"
  secondary-soft: "#A78BFA"
  outline: "#27223B"
  outline-subtle: "#1E1B2E"
  text-muted: "#6B7280"
  success: "#10B981"
  on-success: "#09090F"
  warning: "#F59E0B"
  on-warning: "#09090F"
  error: "#EF4444"
  on-error: "#09090F"
```

## Typography

Mesh pairs **Plus Jakarta Sans** for geometric, high-legibility UI titles and body copy with **JetBrains Mono** for all technical telemetry: download/upload speeds (`MB/s`), file sizes (`GB`), playtime hours, Windows/Linux save paths, peer counts, and `SHA-256` hashes. All numeric telemetry uses `tabular-nums` so live counters never jitter.

```yaml
typography:
  display-lg:
    fontFamily: "Plus Jakarta Sans"
    fontSize: 36px
    fontWeight: 700
    lineHeight: 42px
    letterSpacing: -0.75px
  display-lg-mobile:
    fontFamily: "Plus Jakarta Sans"
    fontSize: 28px
    fontWeight: 700
    lineHeight: 34px
    letterSpacing: -0.5px
  headline-lg:
    fontFamily: "Plus Jakarta Sans"
    fontSize: 24px
    fontWeight: 700
    lineHeight: 30px
    letterSpacing: -0.4px
  headline-md:
    fontFamily: "Plus Jakarta Sans"
    fontSize: 18px
    fontWeight: 600
    lineHeight: 24px
    letterSpacing: -0.2px
  title-md:
    fontFamily: "Plus Jakarta Sans"
    fontSize: 15px
    fontWeight: 600
    lineHeight: 20px
    letterSpacing: -0.1px
  body-md:
    fontFamily: "Plus Jakarta Sans"
    fontSize: 14px
    fontWeight: 400
    lineHeight: 21px
    letterSpacing: 0px
  body-sm:
    fontFamily: "Plus Jakarta Sans"
    fontSize: 12px
    fontWeight: 400
    lineHeight: 18px
    letterSpacing: 0px
  label-lg:
    fontFamily: "Plus Jakarta Sans"
    fontSize: 13px
    fontWeight: 600
    lineHeight: 18px
    letterSpacing: 0.1px
  label-sm:
    fontFamily: "Plus Jakarta Sans"
    fontSize: 11px
    fontWeight: 600
    lineHeight: 14px
    letterSpacing: 0.25px
  mono-md:
    fontFamily: "JetBrains Mono"
    fontSize: 13px
    fontWeight: 500
    lineHeight: 18px
    letterSpacing: 0px
  mono-sm:
    fontFamily: "JetBrains Mono"
    fontSize: 11px
    fontWeight: 500
    lineHeight: 16px
    letterSpacing: 0px
```

## Layout & Spacing

Designed around a native `1440x900` frameless desktop window:
- **Persistent Shell:** Fixed `220px` left sidebar (`#11111A`) + `64px` topbar (`#09090F` / `backdrop-blur`) + fluid main content viewport (`1220px` wide) with `24px` outer padding.
- **Grid:** 5-column responsive game grid (`gap: 20px`) on Explorar and Biblioteca; 2-column asymmetric layout (`280px` left metadata + `1fr` right details) on Detalhes do Jogo; 3-column summary metrics on Downloads.
- **Scale:** Strict `4px` base grid (`4px`, `8px`, `12px`, `16px`, `20px`, `24px`, `32px`).

```yaml
spacing:
  gutter-xs: 4px
  gutter-sm: 8px
  gutter-md: 12px
  gutter-lg: 16px
  gutter-xl: 20px
  gutter-2xl: 24px
  section: 32px
```

## Elevation & Depth

Depth is achieved primarily through tonal surface stepping (`#09090F` → `#11111A` → `#181824`) and crisp `1px` hairline borders (`rgba(139, 92, 246, 0.16)` via `border-secondary/15` or `border-outline`), rather than heavy drop shadows. Interactive game cards elevate on hover with a subtle upward translation (`-translate-y-1`), a `#7C3AED` (`border-primary-glow`) hairline border, and a soft diffused dark shadow. Floating topbars, hero overlays, and modals use `backdrop-blur-md` with translucent dark surfaces.

## Shapes

Consistent, precision-machined corners across the entire application:
- `12px` (`rounded-md`) for game cards, metric cards, modal containers, and hero banners.
- `8px` (`rounded`) for buttons, inputs, search bars, and sidebar navigation items.
- `6px` (`rounded-sm`) for compact badges, genre pills, and source tags.
- `9999px` (`rounded-full`) for status dots, avatars, and toggle switches.

```yaml
rounded:
  sm: 6px
  DEFAULT: 8px
  md: 12px
  lg: 16px
  full: 9999px
```

## Motion & Micro-interaction

Interactions feel immediate and tactile, like a native desktop tool (Raycast/Linear):
- Button and card hover transitions complete in `120ms` (`ease-out`), animating only `transform`, `opacity`, `border-color`, and `background-color`.
- Modal overlays and drawers enter in `180ms` with a subtle scale-and-fade deceleration.
- No decorative looping animations; progress bars and live telemetry update cleanly.

```yaml
motion:
  state-change:
    duration: 120ms
    delay: 0ms
    timingFunction: ease-out
  surface-enter:
    duration: 180ms
    delay: 0ms
    timingFunction: cubic-bezier(0.2, 0, 0, 1)
```

## Voice & Content Strategy

All UI copy is in **Brazilian Portuguese**, written in a direct, technical, and player-respectful tone:
- **Capitalisation:** Sentence case for headings, labels, and descriptions; concise verb-first action labels (`Baixar via Torrent`, `Ver Opções de Download`, `Restaurar Versão`, `Adicionar Fonte`).
- **Telemetry:** Always use `tabular-nums` and `JetBrains Mono` for speeds (`32.4 MB/s`), sizes (`64.2 GB`), playtime (`48.5h jogadas`), paths (`%APPDATA%\Cyberpunk2077\Saves`), and short SHA-256 hashes (`a8f9c2...7e14`).
- **No filler:** Never use generic gamer hype or marketing buzzwords. Every badge, button, and metric serves an immediate user action.

## Components

Component implementations live as individual HTML sticker sheet files in
`components/`. Each file contains the canonical, styled HTML components with
`<!-- COMPONENT: name -->` comment markers. Read each file before use.

- **Badge** → `@components/badge.html` — `badge-numeric`, `badge-dot`
- **Button** → `@components/button.html` — `button-primary`, `button-icon`, `button-with-icon`
- **Card** → `@components/card.html` — `card-elevated`, `card-action`, `card-interactive`, `card-interactive-2`
- **Input Field** → `@components/input-field.html` — `input-field-text`, `input-field-icon`
- **Modal** → `@components/modal.html` — `modal-standard`, `modal-alert`, `modal-drawer`
- **Table** → `@components/table.html` — `table-standard`, `table-interactive`, `table-selectable`
- **Toggle** → `@components/toggle.html` — `toggle-standard`, `toggle-label`, `toggle-description`
