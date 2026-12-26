# Spiel UI Browser Smoke Verification Matrix

Optional manual or Playwright browser checks to verify responsive layout, accessibility, and per-game bespoke themes against a running `spiel serve` instance.

## Prerequisites

1. Start PostgreSQL 17 and Redis 7 (`docker compose up -d postgres redis`).
2. Build and start Spiel (`CGO_ENABLED=0 go build -o spiel ./cmd/spiel && ./spiel serve`).
3. Provision two test accounts via CLI (`spiel user add --username alice`, `spiel user add --username bob`).
4. Keep browser DevTools Console and Network tabs open to verify zero CSP violations, zero external asset fetches, and zero WebSocket errors.

## Mobile Viewport (`375x667`)

| Check | Scope | Expected Behavior |
| --- | --- | --- |
| Viewport sizing (`100dvh`) | Hub, Lobby, all 4 games | Layout fills `100dvh` with no vertical page scroll clipping timers, prompts, or submit buttons. |
| Soft keyboard open | Krillion, Word Bomb | Autofocused native input keeps prompt, fuse/sonar timer, and Enter/Go submit action visible above the soft keyboard. |
| Built-in touch keyboard | Wordle | Custom on-screen keyboard renders cleanly, suppresses the OS keyboard, and all keys/buttons remain tappable. |
| Tap target sizing (`>= 44px`) | Hub, Lobby, all 4 games | Primary actions (login, ready, start, submit, higher/lower buttons, mute, drawer toggles) measure at least `44px x 44px`. |
| Bottom-sheet drawers | Lobby, in-match | Room settings and session scoreboards open in bottom-sheet drawers without blocking active play controls or leaking scroll. |
| Opponent feeds | Wordle, Krillion, Word Bomb, Higher/Lower | Compact horizontal strips or stacked cards show spoiler-free opponent progress without horizontal overflow. |

## Desktop Viewport (`1440x900`)

| Check | Scope | Expected Behavior |
| --- | --- | --- |
| Centered play stage + live sidebars | All 4 games | Active stage stays centered alongside live opponent sidebars (miniature color-only Wordle grids, Krillion depth meters, Word Bomb player ring, Higher/Lower pick indicators). |
| Keyboard ergonomics | All 4 games | Direct typing works for Wordle, Krillion, and Word Bomb; `Enter` submits; `Esc` closes modals/drawers; `ArrowUp`/`ArrowDown` (or arrow keys) pick Higher/Lower. |
| Colorblind palette toggle | Wordle | Toggling high-contrast colorblind mode updates tile and keycap colors immediately without reloading or losing board state. |
| Bespoke theme switching | Hub + all 4 games | Entering each game sets `data-game="<slug>"` and loads `/games/<slug>/theme.css` cleanly (`style-src 'self'` compliant). |
| Reduced motion (`prefers-reduced-motion: reduce`) | Hub + all 4 games | Emulating reduced motion disables or flattens tile flips, heartbeat fuse scaling, sonar pulse animations, and odometer rolls. |
| Zero secret disclosure | Krillion (DevTools + WS inspector) | Inspecting DOM nodes, network responses, and WebSocket frames during and after a round shows zero canonical answers, aliases, canonical IDs, or other players' raw inputs. |
| CSP & zero external fetches | All surfaces | Zero requests leave the configured `SPIEL_BASE_URL` origin; zero inline style or script CSP errors appear in Console. |
