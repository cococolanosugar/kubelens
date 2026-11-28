# Kubelens Architecture & Design

English | [简体中文](docs/zh-CN/DESIGN.md)

> Single Go process: `client-go` connects directly to Kubernetes clusters in-process, and `mygo` native UI renders on the GPU without a WebView, IPC boundary, or frontend build chain.

---

## 1. Summary

Kubelens is a cross-platform Kubernetes desktop client modeled after Lens / OpenLens. By bypassing WebView + JSON serialization, list updates flow directly from `client-go` informers into Go row structs rendered by `ui.Table`'s virtual viewport. On Windows, the packaged app ships as `Kubelens.exe` (~37.6 MiB) + `ghostty-vt.dll` (~2.1 MiB) inside an NSIS installer (~9.9 MiB).

---

## 2. Goals & Non-Goals

### Goals
- Multi-cluster `kubeconfig` loading (`KUBECONFIG` path merging + directory scanning), in-process auth (client certs, bearer tokens, exec/OIDC plugins).
- Real-time watch browsing for built-in resources, Applications (`app.kubernetes.io/instance`), Gateway API, and arbitrary CRDs (`additionalPrinterColumns`).
- Resource inspection (Overview, YAML, Events, Pod Logs, Service Routes, Prometheus Metrics).
- Safe mutating workflows: Delete / Scale / Restart / Rollback / Pause / Cordon, resource templates, and YAML Edit → server-side `dry-run` → diff → 3-way merge → Server-Side Apply (`fieldManager: kubelens`).
- Bottom Dock: multi-container Logs, embedded Ghostty Terminal, Attach, and Pod/Service Port-Forwarding.
- Helm CLI integration (releases, values, history, dry-run Upgrade, Rollback, Uninstall, Repositories, Install).
- Desktop integration: system tray, native menus/shortcuts, Light/Dark Modern themes, signed auto-updates, headless UI tests.

### Non-Goals
- Lens npm/JS extension ecosystem (`@k8slens/extensions`).
- Cluster provisioning, node OS management, or cloud-provider SaaS billing/security centers.
- Multi-user server/audit backend or embedded Helm SDK.

---

## 3. Tech Stack & Native-First Decision

- **Framework**: `github.com/egoist/mygo` **v0.10.0** (pure Go, no cgo; Metal / Direct3D 11 / OpenGL native rendering). Kubelens uses only the native UI side.
- **Why native UI over WebView + React**: Kubernetes tools are data- and text-dense. Removing the WebView eliminates per-frame JSON serialization overhead on large tables, cuts idle RAM (no ~150+ MB browser renderer process), removes Node/Vite tooling, and leverages built-in `ui.Table`, `ui/editor`, `ui/editor.DiffView`, `ui/chart`, and `plugins/terminal`.
- **Tradeoff**: `mygo` is `0.x` and pinned to `v0.10.0`. **Root** `mygo` (window, tray, updater, native desktop APIs) is confined to `internal/shell`. **`internal/app` legitimately depends on `mygo/ui`** (and editor/chart/terminal plugins) because pages are immediate-mode UI. Upgrading `mygo` therefore touches `shell` **and** `app` UI call sites—not `shell` alone. Do not invent a premature `uikit` wrapper until a real upgrade forces breakage.

---

## 4. Architecture & Main-Thread Model

```
┌───────────────────────────────────────────────────────────────────┐
│                         Single Go Process                         │
│                                                                   │
│  Main Thread (UI)                  Background Goroutines          │
│  ┌──────────────────────┐         ┌─────────────────────────────┐ │
│  │ State.View(c)        │         │ internal/kube               │ │
│  │  - flush() drains    │◄────────│  client-go clientset        │ │
│  │    results + Take()  │ results │  LRU informer pool (cap 6)  │ │
│  │  - ui.Table / editor │ + wake  │  discovery / dynamic        │ │
│  │  - ui.chart / term   │         │  SPDY exec / port-forward   │ │
│  └──────────────────────┘         └─────────────────────────────┘ │
└───────────────────────────────────────────────────────────────────┘
                                  │ HTTPS (HTTP/1.1)
                                  ▼
                        Kubernetes API Server
```

### 4.1 Single-Writer State Discipline
- `ui.View(fn)` runs on the main thread every frame: no I/O, no locks, no heavy sorting/filtering, and no persistent widget allocation inside `View`.
- Background goroutines **never mutate `State`**. They send results to buffered channels (`State.results`, `logs`, `batches`, etc.) and invoke `wake()` (`win.Invalidate`).
- `flush()` at the start of `View` drains pending results and pulls dirty informer snapshots on the main thread, eliminating data races without mutexes on `State`.

### 4.2 Update Coalescing
- Informer callbacks only mark dirty flags and update in-memory maps/slices inside `kube.Connection` (`O(1)`).
- `Connection.Take()` coalesces bursts of watch events into at most one UI rebuild per rendered frame. Background/inactive watches update their cache entries silently (`active` atomic flag) without triggering `Invalidate`.

---

## 5. Package Structure

| Package | Responsibility |
|---|---|
| `main.go` | Startup, selftest CLI dispatch, window bootstrap |
| `cmd/kubelens-mcp/` | Standalone stdio MCP CLI; **zero** `mygo`/`ui`; reuses `kube` (+ read-only `store`) via the light path below |
| `internal/shell/` | **Only** package importing **root** `mygo`: window lifecycle, menus, tray, file dialogs, theme sync, updater, selftests |
| `internal/app/` | `State`, routing/tabs/split panes, Hotbar, command palette, all UI pages & headless `ui.Tester` tests; **uses `mygo/ui`** |
| `internal/kube/` | Pure K8s layer: kubeconfig loading, `Connection`, LRU watch pool, typed kinds, dynamic CRD discovery, logs, SPDY exec/attach, port-forward, SSA & 3-way merge; also `NewTypedClient` for MCP |
| `internal/model/` | Pure display structs (`Row`, `Schema`, `Detail`, `Link`) |
| `internal/store/` | Async atomic JSON persistence (`config.json`) |
| `internal/helm/` | Subprocess `helm` CLI runner (`-o json`) |
| `internal/metrics/` | Direct HTTP `/api/v1/query_range` Prometheus client |
| `internal/crashlog/` | Rotating `kubelens.log` + frame-panic `crash-<ts>.log` |

### 5.1 GUI vs `kubelens-mcp` reuse boundary
- The desktop app may open a full `Connection` (discovery, informer pool, watches).
- **`kubelens-mcp` must keep using `kube.NewTypedClient`**: a lightweight clientset **without** cluster-wide CRD discovery or watch streams. Refactors of `internal/kube` must not force MCP onto the GUI connect path.
- MCP may read Kubelens `config.json` through `store` **read-only** (preferences such as kubeconfig paths / last context). It must never call `Store.Save` or otherwise mutate user settings.

---

## 6. UI Architecture

- **Immediate-mode from `State`**: Persistent states (`ui.ListState`, `editor.Buffer`, `editor.DiffView`, `terminal.Terminal`) live on `State` / tab structs, never constructed inside `View`.
- **Split Panes (`ui.SplitPercent`)**: Two panes share one `State` by swapping `{views, tabIdx}` in `drawPane` and deferring pane switches/tab moves (`pendingPane` / `pendingMove`) to frame boundaries so a single frame never renders mixed pane state.
- **Responsive Column Budgets**: Both split panes and narrow single windows compute available `columnBudget`, select columns by `Priority` (`fitColumns`), distribute spare width (`spreadColumns`), and collapse toolbar buttons into a `More` menu below 1000 DIP.
- **Selection Theme & Folded Catalog**: Because `mygo v0.10.0` fills selected table rows with `Theme.Accent`, tables render inside `ui.Themed` with a tinted accent (`selectionTint = 0.20` / `0.26` blend) and a 2px real-accent bar in the Name column. Catalog groups start folded by default (`expandedGroups` in `config.json`), displaying `GROUP · ActiveKind` when a folded group's kind is active.

---

## 7. Kubernetes Data Layer

### 7.1 Connections & Multi-Cluster Lifecycle
- Reads `KUBECONFIG` paths or `~/.kube/config` via `clientcmd`, plus optional directory scanning and per-cluster `InsecureSkipTLS` / `ProxyURL`.
- **Single active connection (product decision)**: Switching contexts closes the previous connection (stops watches, closes idle HTTP sockets) rather than caching live informers across 10+ clusters. This is the primary defense against socket/goroutine leaks and against silent exec-auth prompts from idle clusters.
- **Near-term roadmap**: do **not** add background multi-cluster health probes or secondary live informer caches until packaging trust (real codesign, update feed, macOS/Linux verification) is solid. If probing is ever added, it must stay off the full watch path (version/health only).
- **Per-connection `http.Transport` with HTTP/1.1**: Each connection owns one `http.Transport` shared by typed, dynamic, and discovery clients (avoiding `client-go`'s unbounded global `tlsCache`). `ForceAttemptHTTP2` is intentionally **disabled**: under HTTP/2, watch cancellation only closes a stream and `CloseIdleConnections` leaves sockets/readLoops hanging; HTTP/1.1 cleanly returns sockets on context switch (`goroutine 14→14` across 10 switches).
- **Namespace isolation**: Switching to a cluster that lacks a tab's saved namespace resets that tab to `All namespaces` (`dropForeignNamespaces`).

### 7.2 Informer Cache Pool (`internal/kube/pool.go`)
- Keyed by `(kind, namespace)` with an **LRU cap of 6 active watches** (active tab watch is never evicted).
- Switching back to a cached `(kind, namespace)` marks it `fresh` so `Take()` renders cached rows in one frame without waiting for a fresh list.
- ListWatches explicitly disable `client-go` v0.37's default watch-list protocol (`WatchListClient`) so older clusters work cleanly with standard `list + watch`.

### 7.3 Row Model (`internal/model`)
- `model.Row` stores `UID`, `Namespace`, `Name`, `CreatedAt`, `Status`, and schema-indexed `Cells []string` (212 B/row vs 465 B/row with maps). Full K8s objects are read on demand for the Detail drawer.

### 7.4 Discovery, CRDs, Gateway API & Device Resources (`internal/kube/dynamic.go`, `dra.go`)
- Runs synchronously in the connect goroutine before the first connected frame (followed by `debug.FreeOSMemory()`).
- Discovers `APIResourceList` intersected with `customresourcedefinitions` (excluding `Secret`s and built-in kinds), parsing `additionalPrinterColumns` (`priority > 0` hidden by default).
- Recognizes `gateway.networking.k8s.io` CRDs (`Gateway`, `GatewayClass`, `HTTPRoute`, `GRPCRoute`, `ReferenceGrant`, `BackendTLSPolicy`, and experimental TCP/UDP/TLS/ListenerSet) into a dedicated **Gateway API** catalog group with Lens-aligned columns and a Service **Routes** detail tab.
- **Device Resources (`resource.k8s.io/v1`, Kubernetes 1.34+)**: Built-in group (not a CRD) collecting stable `ResourceClaim`, `ResourceClaimTemplate`, `DeviceClass`, and `ResourceSlice` into a **Device Resources** group next to Storage (`v1beta1`/`v1beta2` ignored). Probes each kind with a `Limit: 1` list so RBAC-forbidden kinds are hidden individually; joins `ResourceSlice` `Allocated` counts via an `atomic.Pointer` index without adding a watch, and enriches Pod (**Resource Claims**) and Node (**Devices**) details.

### 7.5 Local Preferences (`internal/store/store.go`)
- Stores non-sensitive settings in `%APPDATA%\Kubelens\config.json` (`$XDG_CONFIG_HOME/Kubelens/config.json` elsewhere, `KUBELENS_CONFIG` override).
- Uses a background writer with a size-1 coalescing channel and atomic temp-file + rename (5 retries on Windows AV locks); corrupt JSON is moved aside as `*.corrupt-<unix>`.
- **Why JSON instead of SQLite**: No historical queries are needed, avoiding cgo or multi-MB pure-Go SQLite drivers.

---

## 8. Key Workflows

- **Logs**: Streams `GetLogs(Follow, Timestamps, TailLines=300)` in 128-line / 50ms batches into a **40k-line ring buffer** (~119 B/line ≈ 4.5 MiB max; lowered from 100k to stay well within heap budget). Supports pause (drops incoming lines without blocking container), container switching, `Previous` run divider lines, substring/regex filter with inline highlights, line-number-stable selection copy, and `Save…`.
- **Terminal & Attach**: Embedded `plugins/terminal` (`libghostty-vt`) backed by `client-go` `remotecommand.NewSPDYExecutor` (`TTY: true`, `TerminalSizeQueue`, 256-entry non-blocking key queue) — no `kubectl` dependency. Attach connects without TTY and supports `Detach` without killing the container process.
- **Port-Forward**: Binds both `127.0.0.1` and `::1`, probes port availability up front (`net.Listen`), and resolves `svc/ns/name` selectors to a Ready Pod + named/numbered `targetPort`.
- **YAML Edit, 3-Way Merge & Apply**:
  - `Preview` and `Write` re-fetch the live object and compare via `kube.SameObject` (ignoring `status`, `managedFields`, `resourceVersion`).
  - If modified remotely, triggers a kubectl-style **3-way merge** (`internal/kube/merge.go`) using strategic merge keys for built-in types (e.g. `containers[name=...]`) and map keys for CRDs, with explicit per-field `Keep mine` / `Take the cluster's` conflict resolution before re-running dry-run + diff.
  - Writes via Server-Side Apply (`types.ApplyPatchType`, `fieldManager: kubelens`, `resourceVersion` stripped). `409` field-manager conflicts require explicit user confirmation via `Take the fields over` (`Force: true`, cleared after write).
- **Metrics (`internal/metrics`)**: Direct `POST /api/v1/query_range` with 5s timeout (`15m/1h/6h/24h` windows → `15s/1m/5m/15m` steps, `30s/1m/2m/5m` refresh). Reference lines >20x current usage move to the legend so curves aren't flattened.
- **Helm (`internal/helm`)**: Subprocess `helm` CLI (`-o json`, `--kube-context`), avoiding multi-MB SDK bloat and honoring user repo/plugin configs. Upgrade/Install require a passing `--dry-run=server` check matching the current form inputs.

---

## 9. Security Model

- No WebView means no JS/DOM-to-Go trust boundary.
- Credentials (`rest.Config`) stay strictly in memory — never logged, persisted, or exposed in error messages.
- Terminal commands are passed as `argv` slices; namespace/pod inputs are validated.
- Mutating actions log locally (actor/timestamp/target/fieldManager); Secret values require explicit per-key reveal.

---

## 10. Performance & Memory Budgets

### 10.1 Memory Calibration (v1.11.2)
OS Working Set includes GPU backbuffers and compositor shared memory that vary by >20 MB across display scales and drivers (e.g. `97.8 MB` vs `119.8 MB` for the same code on different displays). Therefore Kubelens tracks three reproducible metrics:

| Metric | Budget | How measured |
|---|---|---|
| **Go Heap** | **≤ 10 MiB** (live cluster + detail + 40k log ring) | `KUBELENS_CLUSTER=1 KUBELENS_MEMORY=1 mise exec -- go test ./internal/app -run TestMemoryBreakdown -v` (measured **7.65 MiB**: 2.12 idle → 2.79 live → 3.00 detail → 7.65 full 40k logs → 7.65 split) |
| **Working Set** | Same-environment A/B comparison only (≤ 5 MB variance) | `pwsh -NoProfile -File tools\measure-memory.ps1` |
| **Log Ring** | 40,000 lines (~4.7 MiB @ 119 B/line) | `TestMemoryBreakdown` / `TestTheFilledRingCostsWhatItCosts` |

Key memory rules:
- Run `debug.FreeOSMemory()` once after initial CRD discovery.
- Never `Invalidate` before the first frame completes (avoids allocating an extra ~20 MB 1440×900@2x backbuffer).

### 10.2 Benchmarks (10k Rows & 1k Pods)
- **10,000 rows (`ui.NewTester`, 1440×900)**: First frame **19–20 ms**, header sort **1.1–5.9 ms**, keystroke filter **1.2 ms avg**, 1000-frame scroll **4.00 ms p50 / 11.41 ms max** (0 frames >16 ms), row footprint **212 B/row**.
- **1,000 Pods (fake HTTP API server + real client-go informer)**: Connect+list+sync **21.4 ms**, 1000-ADDED burst absorbed in **10 frames** (worst flush **2.51 ms**), 10-context switch **81–104 ms/switch** with zero goroutine leaks (`14→14`).

### 10.3 Binary Size
- Windows output (`-s -w -trimpath`): `Kubelens.exe` **37.6 MiB** (`39.4 MB`), `ghostty-vt.dll` **2.1 MiB**, NSIS installer **9.9 MiB** (`< 10 MB` target met).
- `< 30 MB` exe size is unreachable with typed `client-go`: `k8s.io/api/*` contributes **7.32 MB** of symbols because every generated typed client imports `k8s.io/client-go/kubernetes/scheme`, registering all API groups (splitting typed clients saved only 0.7 MiB and was reverted).

---

## 11. Packaging, Signing & Auto-Updates

- **Code signing**: `tools/new-signing-cert.ps1` mints a self-signed cert in `build/signing/`; `tools/build-signed.ps1` signs `Kubelens.exe`, `ghostty-vt.dll`, installer, and uninstaller (`NSIS ≥ 3.08`), verifying thumbprints via `Get-AuthenticodeSignature`. CI can inject a real Authenticode PFX via `WINDOWS_CODESIGN_*` secrets (`tools/ci-prepare-windows-codesign.ps1`).
- **Auto-updates**: `mygo` Ed25519 signed archives (`build/signing/mygo-update.key` + `updates.publicKey`). CI materializes the key from `MYGO_UPDATER_PRIVATE_KEY` (`tools/ci-prepare-update-key.*`). `updates.url` in `mygo.json` is a placeholder until a live feed is configured — see [docs/RELEASE.md](docs/RELEASE.md). `internal/shell/update.go` wraps `mygo.Updater` and supports `KUBELENS_UPDATE_URL` overrides (`tools/feedserver` + `tools/verify-update.ps1` including `-ExpectFailure`).
- **Selftests**: Windowed Windows builds have no stdout, so `KUBELENS_SELFTEST={ghostty,exec,version,update}` writes results to `KUBELENS_SELFTEST_OUT` and exits with status codes (`tools/verify-install.ps1`).
