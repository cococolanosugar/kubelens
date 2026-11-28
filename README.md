# Kubelens

English | [简体中文](README.zh-CN.md)

A fast, Lens-style Kubernetes desktop client built with Go and [mygo](https://github.com/egoist/mygo) **native UI** — single process, in-process `client-go`, no WebView, no frontend build chain.

## Install & Run

- **Windows**: Run `kubelens-setup-<version>-amd64.exe` (installs `Kubelens.exe` + `ghostty-vt.dll` to `%LOCALAPPDATA%\Programs\Kubelens`). Self-signed builds require importing `build\signing\kubelens-codesign.cer` into Trusted Root CAs (or clicking **More info → Run anyway**). Keep `ghostty-vt.dll` next to `Kubelens.exe` for portable runs.
- **macOS / Linux**: `.github/workflows/release.yml` builds universal `.dmg` and Linux packages (**.deb** primary, plus `.rpm` / `.tar.gz`). macOS notarization and Windows publisher signing activate when repository secrets are set — see [docs/RELEASE.md](docs/RELEASE.md).
- **Requirements**: A valid `kubeconfig` (`~/.kube/config`, `KUBECONFIG`, or Settings). Optional: `helm` CLI (`3.x`) for Helm views, Prometheus URL for Metrics charts.
- **First run**: Pick a context on the Welcome screen (`Start` / `Skip`). Closing the window minimizes to the system tray (`Ctrl+Q` or tray **Quit Kubelens** exits).

## Features

- **Catalog, CRDs & Gateway API**: Built-in K8s kinds, **Applications** (`app.kubernetes.io/instance`), **Gateway API**, and dynamic CRD discovery via `additionalPrinterColumns`.
- **Hotbar & Split Panes**: Pin/reorder clusters (`Alt+↑`/`↓` or drag) with profiles, aliases, and custom/random badge colors & emojis; split panes side-by-side (`Ctrl+\`) with drag-across tabs and adaptive column hiding.
- **Inspect & Metrics**: Card-based Overview, YAML, Events (double-click jumps to object), Service Routes, and Prometheus charts (`15m`–`24h` + Pod `requests`/`limits`).
- **Dock**: Multi-container **Logs** (regex + highlights, `Previous`, 40k-line ring, `Save…`, line copy), embedded **Ghostty Terminal** (SPDY exec + local shell), **Attach**, and **Port-Forward** (Pod & Service on `127.0.0.1` / `::1`).
- **Safe Writes**: 9 Create templates, YAML edit → server `dry-run` → diff → **3-way merge** on concurrent edits → Server-Side Apply (`kubelens`), plus Scale / Restart / Rollback / Pause / Cordon / Batch Delete.
- **Helm & UI**: CLI-backed Releases, Upgrade (dry-run diff), Rollback, Uninstall, Repos & Install; **Command Palette** (`Ctrl+K`); VS Code **Light/Dark Modern** themes; English / 简体中文 / 繁體中文.

## Key Shortcuts

| Shortcut | Action | Shortcut | Action |
|---|---|---|---|
| `Ctrl+K` | Command palette | `Ctrl+\` | Toggle split panes |
| `Ctrl+T` / `Ctrl+W` | New / close tab | `Ctrl+Shift+1` / `2` | Focus left / right pane |
| `Ctrl+B` / `Ctrl+J` | Toggle sidebar / Dock | `Ctrl+Shift+←` / `→` | Move tab across panes |
| `Ctrl+F` | Focus filter | `Ctrl+L` | Open Pod / App logs |
| `Alt+↑` / `Alt+↓` | Reorder cluster in Hotbar | `Ctrl+Shift+C` | Copy selected log lines |
| `Ctrl+,` | Settings | `F5` / `Ctrl+Q` | Reconnect / Quit |

## Config & Logs

- **Config**: `%APPDATA%\Kubelens\config.json` (`$XDG_CONFIG_HOME/Kubelens/config.json` on Unix; override via `KUBELENS_CONFIG`).
- **Logs**: `%LOCALAPPDATA%\Kubelens\logs` (`KUBELENS_LOGS` override) — rotating `kubelens.log` and frame-panic `crash-<timestamp>.log`.
- **Auto-updates**: Ed25519-signed via `mygo` (`mygo.json` currently uses a placeholder feed URL; test locally with `KUBELENS_UPDATE_URL`).

## Development

```sh
mise install     # Go 1.27.4, helm 3.16.4, just 1.57.0
just dev         # Hot-restart native UI dev mode
just ci          # gofmt + go vet + mygo vet + go test ./...
just build       # Signed Windows installer (build/)
just build-mcp   # Standalone kubelens-mcp stdio MCP CLI (build/)
```

**MCP CLI (`kubelens-mcp`)**: Standalone `stdio` MCP server (`--context`, `--kubeconfig`, `--read-only`, `--timeout`) exposing `list_deployments`, `get_deployment`, and `set_deployment_image`. Reads Kubelens `config.json` read-only by default.

Docs: [AGENTS.md](AGENTS.md) · [DESIGN.md](DESIGN.md) · [docs/UI.md](docs/UI.md) · [docs/ACCEPTANCE.md](docs/ACCEPTANCE.md) (中文：[docs/zh-CN/](docs/zh-CN/AGENTS.md))
