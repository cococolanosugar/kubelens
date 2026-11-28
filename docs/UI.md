# Kubelens UI Specification

English | [简体中文](zh-CN/UI.md)

> Companion to [DESIGN.md](../DESIGN.md) (architecture). This document is the source of truth for layout, catalog structure, feature scope, shortcuts, and visual tokens.

---

## 1. Design Principles

1. **Lens-compatible workflow, cleaner visuals**: Zero relearning for Lens users (Hotbar, Catalog, Tabs, Dock), with more breathing room and visual hierarchy.
2. **Information density without crowding**: Spacing and grouping over tiny text.
3. **Keyboard-first**: `Ctrl+K` command palette and shortcuts for all frequent actions.
4. **Live without noise**: Informer-driven updates; status bar communicates connection state instead of manual refresh spam.
5. **Permission-friendly**: RBAC `403`s render explanatory empty states instead of modal error popups.
6. **Two-step destructive actions**: Preview/confirm before Delete, Scale, Restart, Rollback, Cordon, or Apply.
7. **Status beyond color**: Status dots/pills always pair with explicit text labels.
8. **System-native**: Follows system light/dark theme, DPI scaling, fonts, and IME.

---

## 2. Global Layout

Six regions: **Cluster Hotbar (leftmost rail) + Resource Catalog sidebar + Tab bar & Main area (single or split) + Detail drawer (right) + Bottom Dock + Status bar**.

```
┌──────────────────────────────────────────────────────────────────────────────┐
│ ◾ Kubelens        ⌃K Search        ⟳ live        ⚙        🔔                 │ Top bar
├───┬───────────┬──────────────────────────────────────────────────────────────┤
│DD │ prod-east │  Pods · 12   Deployments · 4                    ＋   ⋯       │ Tab strip
│●  │ 10.0.0.1  ├──────────────────────────────────────────────────────────────┤
│   ├───────────┤  Namespace ▾all   🔍 Filter…   Columns ▾   Create   More ▾   │ Filter bar
│🚀 │ ▾ WORKLOAD│├──────────────────────────────────────────────────────────────┤
│●  │  ▸ Pods   │  Name            Ready  Status           Restarts  Age  Node │
│   │  ▸ Deploys│  ▏ api-7d9f-2k   2/2   ● Running         0         2d   w-1  │
│   │  ▸ STS    │  ▏ api-7d9f-9x   1/2   ● CrashLoop       7         3m   w-3  │
│   │ ▸ NETWORK │                                                              │
│   │ ▸ GATEWAY ├──────────────────────────────────────────────────────────────┤
│   │ ▸ CLUSTER │  api-7d9f-9x        [Overview][YAML][Events][Logs]        ✕  │ Detail drawer
│   │ ▸ HELM    │  default · worker-3 · 3m ago                                 │ (~380–400px)
│ ＋│           │  ┌────────────────────────┐ ┌─────────────────────────────┐  │
│ ⊞ │           │  │ container api · 7 rst  │ │ Status  ● CrashLoopBackOff  │  │
├───┴───────────┴──┴────────────────────────┴─┴─────────────────────────────┴──┤
│ ▸ Logs · api-7d9f-9x   ▸ Terminal · bash   ▸ Port forwards 2              ⤢ │ Bottom Dock
├──────────────────────────────────────────────────────────────────────────────┤
│ ● prod-us-east · ns: all · live · 12 Pods · + Shell                          │ Status bar
└──────────────────────────────────────────────────────────────────────────────┘
```

| Region | Behavior |
|---|---|
| **Hotbar** (56px rail) | **Clusters only**: badge tiles (two-letter monogram or emoji + custom/auto color) + status dot; drag-and-drop or `Alt+↑`/`↓` reorder; named Hotbar profiles; `+` pin/import kubeconfig; `⊞` Cluster Manager; right-click for Reconnect/Disconnect/Badge color/Badge emoji (with Random)/Cluster settings/Remove. |
| **Catalog Sidebar** (~220px) | Compact active cluster header + collapsible resource groups (`expandedGroups` persisted). |
| **Tab Strip** | One tab = one `(kind, namespace)`; drag to reorder or move across split panes; middle-click to close. |
| **Main Area** | Resource table, Cluster Overview, Applications, Helm views, or split panes (`Ctrl+\`). |
| **Detail Drawer** | Opens on double-click / `Enter` (not single-click); updates live in place; `Esc` / `×` closes. |
| **Bottom Dock** | Collapsible (`Ctrl+J`) / expandable tabbed area for Logs, Terminal, Attach, Port-Forwards. |
| **Status Bar** | Connection health, namespace, object count, notifications, quick `+ Shell`. |

---

## 3. Information Architecture

```
<cluster>
├─ Overview
├─ Applications          (grouped by app.kubernetes.io/instance)
├─ ▸ WORKLOADS           Pods · Deployments · StatefulSets · DaemonSets · ReplicaSets · Jobs · CronJobs
├─ ▸ CONFIG              ConfigMaps · Secrets · ResourceQuotas · LimitRanges · HPAs · PDBs
├─ ▸ NETWORK             Services · Endpoints · EndpointSlices · Ingresses · NetworkPolicies · Port Forwarding
├─ ▸ GATEWAY API         (shown when gateway.networking.k8s.io CRDs are present & watchable)
├─ ▸ STORAGE             PVCs · PVs · StorageClasses
├─ ▸ DEVICE RESOURCES    Resource Claims · Resource Claim Templates · Device Classes · Resource Slices (when resource.k8s.io/v1 is listable)
├─ ▸ ACCESS CONTROL      ServiceAccounts · ClusterRoles · Roles · ClusterRoleBindings · RoleBindings
├─ ▸ CLUSTER             Cluster metrics · Nodes · Namespaces · Events
├─ ▸ HELM                Helm (Releases)
└─ ▸ <api group>         Custom Resources (discovered CRDs with list+watch)
```

- **Default folded groups**: All catalog sections except `CLUSTERS` and `HOTBAR` start folded (`expandedGroups` persists user choices). Folded sections do not build `ui.List` widgets (omitted from keyboard tab order) and display `GROUP · ActiveKind` when an active tab belongs inside them. `Ctrl+T` temporarily unfolds groups for keyboard selection without writing to config.
- **Unique headings**: App-added entries (`Cluster metrics`, `Helm`) merge into existing groups (`CLUSTER`, `HELM`) rather than creating duplicate headings.
- **Gateway API & Device Resources**: Standard and experimental `gateway.networking.k8s.io` kinds appear in **Gateway API** next to `NETWORK` (with a Service **Routes** detail tab). Stable `resource.k8s.io/v1` DRA kinds (Kubernetes 1.34+) appear in **Device Resources** next to `STORAGE` when permitted by RBAC (with **Resource Claims** on Pods and **Devices** on Nodes).

---

## 4. Page & Feature Specifications

### 4.1 Welcome / Cluster Manager
- First run (`!onboarded`) opens Welcome modal (`Start` / `Skip`, both persisting `onboarded: true`).
- Cluster Manager lists all kubeconfig contexts (status, server, version), supports import/paste kubeconfig, Hotbar profiles, and per-cluster **Cluster settings** (alias, badge color/emoji + Random, Prometheus override, default namespace, RBAC accessible namespaces CSV, local terminal shell, HTTP proxy, insecure-skip-TLS).

### 4.2 Cluster Overview & Applications
- **Cluster Overview**: Node readiness, Pod status breakdown, recent Warning events, unhealthy workload summary, and resource counts.
- **Applications**: Aggregates Deployments, StatefulSets, DaemonSets, Pods, Services (plus active Jobs/CronJobs/ReplicaSets) by `app.kubernetes.io/instance` (falling back to `app.kubernetes.io/name`). Shows `Managed by` (Helm, etc.), `Version`, `Health`, and `Age`; detail panel links to member objects and opens logs for the first Pod. (No Security Center.)

### 4.3 Resource Tables & Multi-Select
- **Filter bar**: Namespace selector, text search, `Columns` toggle (per-kind persisted; `Name` always visible), `Create`, and kind-specific actions. Below 1000 DIP table width (including when split or drawer is open), collapses into a compact bar with a `More` menu.
- **Sorting**: Click headers (numeric for counts/ratios, chronological for `Age`/`Last Seen`; Events default descending by `Last Seen`).
- **Multi-select**: `Ctrl+click`, `Shift+click`, `Ctrl+A` replace the filter bar's right-side buttons in-place with `N chosen` + `Delete…` / `Cordon…` / `Copy names` / `Clear` (inline replacement avoids stealing table keyboard focus). Batch delete requires typing `delete` and runs sequentially with progress & per-item errors.

### 4.4 Detail Drawer
- Tabs: **Overview / YAML** (all kinds), plus **Metrics** (Pod, Node), **Logs / Events** (Pod), **Routes** (Service when Gateway API routes exist).
- Card-based Overview: 2-column metadata grid, bordered container cards (ready dot, restart badge, monospace image), condition status dots, monospace `key = value` labels, and clickable owner/Node/Service links. Secret values are masked by default with per-key reveal.

### 4.5 Create & YAML Edit (`dry-run` → Diff → 3-Way Merge → Apply)
- **Create**: 9 built-in templates (`Namespace`, `Pod`, `Deployment`, `StatefulSet`, `DaemonSet`, `Job`, `CronJob`, `Service`, `Ingress`) → `Preview` (`dry-run`) → diff → `Write`.
- **Edit YAML**: `Edit` → `Preview` (`dry-run=All`) → side-by-side `DiffView` → `Write` (`types.ApplyPatchType`, `fieldManager: kubelens`, `resourceVersion` omitted).
- **Concurrent edit protection**: Before dry-run and before write, re-fetches and compares via `kube.SameObject` (ignoring `status`, `managedFields`, `resourceVersion`). Remote changes trigger a **3-way merge** (strategic merge keys for built-in resources, map keys for CRDs) with per-field `Keep mine` / `Take the cluster's` conflict resolution, then re-verify via dry-run + diff. `409` ownership conflicts offer explicit `Take the fields over`.

### 4.6 Dock: Logs, Terminal, Attach & Port-Forward
- **Logs**: Container selector (init containers first), `Follow`, `Pause` (drops incoming lines without blocking container), `Timestamps`, `Wrap`, `Previous` (with run divider lines), substring/regex filter with inline highlights, 40k-line ring buffer, `Ctrl+Shift+C` / `Copy N` selection copy, `Save…`.
- **Terminal**: SPDY exec (`remotecommand`, default `sh`, editable command, resize via `TerminalSizeQueue`), `libghostty-vt` rendering, copy-on-select, `Ctrl+Shift+C/V` (`Cmd+C/V` on macOS), and local host shell tab (`+ Shell`).
- **Attach**: Attaches to running container stdout/stderr without TTY; `Detach` closes stream without stopping the container.
- **Port-Forward**: Pod and `svc/ns/name` (resolves selector → Ready Pod + named/numeric `targetPort`) bound on `127.0.0.1` + `::1`, with saved rules under `Network → Port Forwarding`.

### 4.7 Dangerous Actions
- Delete (typed name confirmation), Scale, Restart (`restartedAt` annotation), Deployment Rollout History / Rollback (creates a new revision from target ReplicaSet template, honoring `revisionHistoryLimit`), Deployment Pause / Resume (`Rollout: paused` in detail panel), and Node Cordon / Uncordon. Errors stay in the modal for retry.

### 4.8 Events, Metrics, Settings, Crash Recovery & Helm
- **Events**: `Type` (`All`/`Normal`/`Warning`) + dynamic `Reason` filter; `Enter` / double-click jumps to target object tab/namespace and selects it (waits up to 5s).
- **Metrics**: Prometheus `/api/v1/query_range` across `15m`/`1h`/`6h`/`24h` windows on Pod, Node, and **Cluster metrics** (allocatable lines, Top 8 Pods, Node CPU bars). Reference lines >20x usage move to legend. Clear setup prompts when unconfigured.
- **Settings (`Ctrl+,`)**: Appearance (`Light` / `Dark` + `Follow system`), Language (`English` / `简体中文` / `繁體中文`), Prometheus URL (`Test connection` + `Save`), Helm path, Kubeconfig ordered list + directory scan + `Browse…`, Updates (`Check for updates…`), Config/Log folder actions, Shortcut reference, About.
- **Crash recovery**: `State.View` recovers frame panics, writes `crash-<ts>.log`, and shows path/copy/open-folder/`Draw again` (capped at 5 consecutive panics).
- **Helm**: Subprocess `helm` CLI (`--kube-context`, `-o json`) for Releases table, values, history, dry-run Upgrade, Rollback, Uninstall (typed confirmation), Repositories (`add`/`remove`/`update`), and Chart Install.

---

## 5. Lens Parity Matrix

| Capability | Status | Notes |
|---|---|---|
| Catalog + CRDs + Gateway API + Applications | ✅ | Folded groups, `app.kubernetes.io/instance` aggregation, `additionalPrinterColumns` |
| Cluster Hotbar | ✅ | Drag + `Alt+↑↓`, profiles, aliases, custom/random badge color & emoji |
| Multi-tab & Split Panes | ✅ | Drag/keyboard move across panes, per-pane persistence, priority column hiding |
| Bottom Dock (Logs / Terminal / Attach / Port-Forward) | ✅ | Regex logs, 40k ring, Ghostty SPDY terminal, Pod & Service TCP forwards |
| Safe Apply (Create + YAML Edit + Diff + 3-Way Merge) | ✅ | Exceeds Lens with mandatory dry-run diff + 3-way merge |
| Prometheus Metrics | ✅ | Pod, Node, Cluster metrics (`15m`–`24h` + `requests`/`limits`) |
| Helm Management | ✅ | CLI-based Releases, Upgrade, Rollback, Uninstall, Repos, Install |
| Lens Extensions / Cloud Sync / AI / Security Center | ❌ | Out of scope |

---

## 6. Interaction Summary

- **Shortcuts**: See [README.md](../README.md#keyboard-shortcuts) or [shortcuts.go](file:///D:/work/dev/kubelens/internal/app/shortcuts.go).
- **6.2 Context Menus**: Act on the right-clicked row (never stale selection), executed between frames. Covers kind-specific resource rows, Event rows (`Go to <kind>`), Helm releases, Dock/view tabs, Catalog kinds (`Pin to the hotbar`), and table whitespace (`Refresh`, `Create…`, `Columns`, `Namespace`, `Settings…`).
- **6.4 Live Status**: `live` (green), `reconnecting` (yellow, exponential backoff ≤30s), `degraded` (yellow, partial watch error), `offline` (gray, snapshot kept).
- **6.7 System Tray**: Closing the window hides to tray keeping watches/logs/terminals/forwards alive; exits via tray `Quit Kubelens` or `Ctrl+Q` (falls back to quit-on-close if OS rejects tray).

---

## 7. Visual Design & Themes (v1.12 · VS Code Modern)

Two presets in [theme.go](file:///D:/work/dev/kubelens/internal/app/theme.go) (`Light Modern` and `Dark Modern`), applied via `c.SetTheme`. Legacy config values (`paper`, `graphite`, `slate`, `midnight`) map to `light` / `dark`.

| Token | Light Modern | Dark Modern |
|---|---|---|
| Background | `#F3F3F3` | `#181818` |
| Surface | `#FFFFFF` | `#1F1F1F` |
| SurfaceHover | `#E8E8E8` | `#2A2A2A` |
| Border | `#E5E5E5` | `#2B2B2B` |
| Text | `#3B3B3B` | `#CCCCCC` |
| TextMuted | `#616161` | `#9D9D9D` |
| Accent | `#005FB8` | `#0078D4` |
| Danger / Warning / Success | `#C72E0F` / `#9D6D00` / `#388A34` | `#F14C4C` / `#CCA700` / `#89D185` |
| Radius | `4` | `4` |

- **Table selection**: Uses `ui.Themed` with a tinted accent (`selectionTint = 0.20`) and `Text` for `AccentText`, plus a 2px real-accent bar in the Name column (no horizontal text shift). Unfocused windows dim the tint further. Note: `ui.Table` in `v0.10.0` exposes `ListState.RowHeight` (`30` DIP) and `RoundRows`, but has no public API to restyle header text size/color.
- **Unified empty states**: Title + explanation + single primary recovery action (`Create one`, `Clear the filter`, `Open settings`, `Install a chart…`, `Forward a port…`, `Reconnect`).
- **Terminal theme**: Syncs `terminal.LightTheme()` / `DarkTheme()` with the active window theme.

---

## 8. `mygo` Component Mapping

- Sidebar / Hotbar: `ui.Column` + `ui.Drag` / `ui.Drop[T]`, `ui.List`
- Resource Tables: `ui.Table` (virtual rows, `RowHeight = 30`, `RoundRows`)
- Split & Tabs: `ui.SplitPercent`, `ui.Tabs` / custom tab strip
- YAML & Diff: `ui/editor`, `ui/editor.DiffView`
- Charts: `ui/chart` (`Plot`, `Line`, `StrokePath`)
- Terminal: `plugins/terminal`
- Modals / Menus / Tray: `ui.Dialog`, `ui.ContextMenu`, `mygo` tray/dialog APIs via `internal/shell`
