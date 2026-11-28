# AGENTS.md — Kubelens Engineering Conventions

English | [简体中文](docs/zh-CN/AGENTS.md)

Shared rules for AI agents and human contributors.
- **Architecture source of truth**: [DESIGN.md](DESIGN.md) — update it in a dedicated commit when changing architecture.
- **UI & scope source of truth**: [docs/UI.md](docs/UI.md) — check layout, catalog tree, shortcuts, and parity rules before editing views.

---

## 1. Project Overview

Kubelens is a cross-platform Kubernetes desktop client built with Go and **mygo native UI** (modeled after Lens / OpenLens). Single process, in-process `client-go`. Windows output is `Kubelens.exe` + `ghostty-vt.dll` (loaded at runtime for the embedded terminal).

- **No WebView, no frontend build chain, no IPC layer.** Never introduce React, Vite, Node, or `package.json`.
- Locked to `mygo` **v0.10.0**, native UI side only.

---

## 2. Stack & Versions

| Component | Version | Managed by |
|---|---|---|
| Go | **1.27.4** | `mise.toml` |
| mygo | **v0.10.0** | `go.mod` (`require` + `tool`) |
| mygo CLI | `tool github.com/egoist/mygo/cmd/mygo` | `go.mod` (**never install globally**) |
| just | **1.57.0** | `mise.toml` |
| helm | **3.16.4** | `mise.toml` (runtime lookup: Settings → `KUBELENS_HELM` → `PATH` → mise dir) |
| make / sh | OS-provided (`sh` via Cygwin on Windows) | OS |
| client-go | `v0.37.2` | `go.mod` |

Keep `mise.toml` and `go.mod` as the single version source. Changing Go version requires updating both together.

---

## 3. Toolchain Rules

1. Add new CLI tools to `mise.toml` `[tools]` and run `mise install`; do not install tools globally or via `go install`.
2. Work inside the repo root so `mise.toml` Go `1.27.4` activates (`mise ls --current`).
3. `just` and `make` are equivalent; CI uses `make ci`.
4. `justfile` and `Makefile` recipes use POSIX `sh` syntax (no PowerShell-specific syntax inside recipes).
5. In long shell sessions where `PATH` caches an older Go, run `mise exec -- go ...` (in `pwsh`, pass `--` via array splatting or `cmd` if flags follow, because bare `--` is parsed by `pwsh`).

---

## 4. Common Commands

| Task | `just` | `make` |
|---|---|---|
| List tasks | `just` | `make` |
| Install toolchain | `just toolchain` | `make toolchain` |
| Dev hot-restart | `just dev` | `make dev` |
| Run directly | `just run` | `make run` |
| Build signed installer (`build/`) | `just build` | `make build` |
| Build standalone MCP CLI (`build/`) | `just build-mcp` | `make build-mcp` |
| Tests | `just test` | `make test` |
| Static checks (`go vet` + `mygo vet`) | `just vet` | `make vet` |
| Format & tidy | `just fmt` | `make fmt` |
| Format check (CI) | `just fmt-check` | `make fmt-check` |
| Full pre-commit check | `just ci` | `make ci` |
| Clean build outputs | `just clean` | `make clean` |

**Installer & Update Verification** (not in `just ci`; mutates temp install dir/registry and requires a cluster for `exec`):
- `pwsh -File tools\verify-install.ps1` — builds, silent-installs to temp dir, checks exe/dll/uninstaller/registry/shortcuts, runs `KUBELENS_SELFTEST=ghostty` & `=exec`, uninstalls, and verifies cleanup.
- `just feed` + `tools/verify-update.ps1` — tests end-to-end signed self-update (`KUBELENS_SELFTEST=update` / `=version`) and wrong-key rejection (`-ExpectFailure`).
- `KUBELENS_LOGS` redirects log output away from user AppData; `KUBELENS_CONFIG` isolates `config.json`.
- Signing & update keys live in `build\signing\` (gitignored; **never commit or paste keys**). Losing `build\signing\mygo-update.key` permanently breaks updates for installed clients. Tag release trust chain / secrets: [docs/RELEASE.md](docs/RELEASE.md).

---

## 5. Layering & Package Boundaries (Strict)

```
main.go            Entrypoint: create window, start data plane
cmd/kubelens-mcp/  Standalone stdio MCP CLI (Deployments read + image update; zero UI/mygo deps)
internal/shell/    ONLY package allowed to import root `mygo` (window, menu, tray, dialogs, updater, selftest)
internal/app/      Root state, routing, views/pages (uses `mygo/ui` + plugins; not root `mygo`)
internal/kube/     Pure K8s data layer: kubeconfig, informer pool, logs/exec/port-forward/apply/merge; NewTypedClient for MCP
internal/model/    Pure data types (`Row`, `Schema`, `Detail`, etc.), zero UI dependencies
internal/store/    Local JSON persistence (`config.json`)
internal/helm/     Helm CLI wrapper
internal/metrics/  Direct Prometheus HTTP client
internal/crashlog/ Rotating error & frame-panic crash logs
```

Rules:
- `internal/kube`, `internal/model`, `internal/store`, `internal/helm`, and `internal/metrics` **must not** import `mygo` or `ui`.
- `internal/app` may import `mygo/ui` (and editor/chart/terminal plugins). It reaches window/OS capabilities only via `internal/shell`.
- Cross-layer payloads use `internal/model` structs.
- **`cmd/kubelens-mcp` reuse red lines**: keep `kube.NewTypedClient` (no CRD discovery / watch pool). Treat `store` as **read-only**. Do not route MCP through the GUI `Connection` dial path when refactoring `kube`.
- **`internal/app` domain placement**: new UI/features go next to their domain files (`hotbar_*.go`, `helm_*.go`, `dock`/`logs`/`terminal`/`forward`, catalog/gateway/dra, edit/yaml/merge, …). Do not keep piling unrelated fields and flush branches into a monolithic `state.go` / single `flush()`—prefer domain-scoped helpers (`flushHelm`, …) while preserving the `view_state` / `split` pane-swap contract.
- **New catalog / API domain checklist** (prefer registration + tests over scattered `if kind ==`):
  1. **kube**: discovery styling, columns, row/detail readers (see `gateway.go` / `dra.go` in `internal/kube`).
  2. **app `kind_caps.go`**: `kindCapabilityByName` and/or `catalogGroupRules` (GroupOrder, icon id, static flags like `ServiceRoutes` / `DRA`) and `detailAPIKindByName` when the detail Overview needs a fixed section.
  3. **Domain file** (`gateway.go` / `dra.go` / …): async `tick*` / flush only — do not re-hardcode group names for catalog presence when a registry helper exists (`catalogOffersServiceRoutes`, `catalogHasDRAKind`, …).
  4. **Tests**: catalog placement + existing domain tests must stay green; add a registry unit test for the new rule.

---

## 6. Coding Rules

### Basics
- Always `gofmt`; `just ci` must pass before committing.
- Return contextual errors (include kind / namespace / name); never `panic` outside `main` startup.
- Thread `ctx` through all blocking I/O; guard external calls with `context.WithTimeout`.

### Main Thread & `ui.View` Discipline
- `ui.View(fn)` runs on the **main thread every frame**. Inside `View`: no I/O, no locks, no sorting/filtering large slices, no allocating persistent objects (`ListState`, `editor.Buffer`, `terminal.Terminal`), no spawning goroutines (`mygo vet` checks this).
- **Single-writer state model**: Background goroutines send results into `State.results` (and specialized channels) and call `wake()` (`win.Invalidate`). `flush()` at the start of `View` drains channels and `kube.Connection.Take()` on the main thread. Never mutate `State` from background goroutines or add mutexes around `State`.
- Coalesce informer/log/port-forward bursts in pending queues; never call `win.Update` per watch event.

### `mygo v0.10.0` UI Pitfalls (Verified)
- **List/Table clicks**: `ui.List`/`ui.Table` swallow `OnClick` on rows. Use `RowClicked()` / `RowDoubleClicked()` for list/table rows; plain `ui.Row` elements outside `List`/`Table` use `row.Clicked()`.
- **Drag-to-reorder**: `ListState.Reorder` miscalculates drop targets when offset from window origin, and `ui.List` rows swallow presses. Use `ui.Column` with `.Drag(T)` + `ui.Drop[T]`/`ui.DragOver[T]`, using distinct value types per drag source (`pinDrag` vs `tabDragIndex`).
- **Split panes & table widths**: `ui.SplitPercent` inside `ui.Row` needs `.Grow(1).FillHeight()`. When a `ui.Table` has any unsized column (`Width == 0`), flex layout lets it push trailing columns off-screen under tight budgets — compute explicit per-column widths when `columnBudget > 0` (`fitColumns` + `spreadColumns`), reserving `tableColumnChrome + tableEdgeInset`.
- **v0.10.0 lock**: Always verify against the pinned `v0.10.0` module rather than newer upstream `mygo` docs.

### Data Layer
- Store `model.Row` display strings (schema-indexed `[]string`) in lists; avoid retaining full objects in UI tables.
- Keep informer pool bounded (LRU, 6 slots) and namespace-scoped.
- **Keep HTTP/1.1 on `http.Transport`** (do not enable `ForceAttemptHTTP2`): HTTP/2 watch cancellation leaves streams/sockets open on `CloseIdleConnections`.
- Use Server-Side Apply (`types.ApplyPatchType`, `fieldManager: kubelens`) without `resourceVersion`; never overwrite blindly with full `Update`.

---

## 7. Testing

- **Views**: Headless `ui.NewTester` covering empty, populated, and error states.
- **Data layer**: `fake.Clientset` / fake dynamic / `httptest` covering incremental informers, LRU eviction, dry-run/apply, and 3-way merge.
- **Real cluster tests** (`KUBELENS_CLUSTER=1`, skipped in `just ci`):
  ```sh
  KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealCluster -v
  ```
  - Tests create and clean up temporary `kubelens-*` namespaces; ensure current context is a disposable cluster (e.g. `docker-desktop`).
  - `KUBELENS_SHOT=build/<name>.png` renders screenshots via `ui.Render` without a display.
  - `KUBELENS_PERF=1` runs 10k-row / 1k-pod benchmarks; `KUBELENS_MEMORY=1` runs Go heap breakdown (`TestMemoryBreakdown`).
  - `TestMain` isolates `KUBELENS_CONFIG` to a temp directory; never touch real user `%APPDATA%` in tests.

---

## 8. Git Conventions

- Conventional Commits: `feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:`.
- One logical change per commit; architecture changes update `DESIGN.md` in the same or dedicated commit.
- **Never commit**: `build/`, `.mygo/`, `*.syso`, `kubeconfig`, tokens, certificates, or personal IDE settings.

---

## 9. Security

- Keep credentials (`token`, client certs, exec auth) strictly in in-memory `rest.Config`; never log, display in errors, or write to disk.
- `config.json` stores non-sensitive preferences only (**never SQLite**, no credentials).
- Validate namespace/pod names; pass container commands as `argv` slices (no shell string concatenation).
- Mask `Secret` values by default in Detail view (explicit per-key reveal).

---

## 10. Framework Docs & Upgrading `mygo`

- `.agents/skills/` contains `mygo-maintenance` and `mygo-native-modules` generated by `bootstrap`.
- **Upgrade workflow**:
  1. Bump `mygo` in `go.mod` (and Go in `mise.toml` + `go.mod` if needed).
  2. Adapt **root** `mygo` usage in `internal/shell`, and **`mygo/ui` (etc.) call sites in `internal/app`** where APIs changed. Do not assume “shell-only”.
  3. Run `just ci`, verify table scrolling, YAML editor, and terminal input, then update `DESIGN.md` and §2 above.
  4. Extract a thin shared wrapper **only** when a concrete upgrade forces repeated mechanical edits—not ahead of time.

---

## 11. Current State

- Architecture: v0.2 native-first; current app version `0.0.1` (`mygo.json`), VS Code Light/Dark Modern themes.
- Core browser, CRDs, Gateway API, Applications, Tabs & Split Panes, Cluster Hotbar (profiles + badge color/emoji), Detail Drawer + Prometheus Metrics, Dock (Logs / Ghostty Terminal / Attach / Pod+Service Port-Forward), Safe YAML Edit (3-way merge + SSA), Helm CLI integration, Crash logs, Windows code signing, and signed auto-update pipeline are implemented. See [DESIGN.md](DESIGN.md) for architecture details and [docs/ACCEPTANCE.md](docs/ACCEPTANCE.md) for verification evidence.
