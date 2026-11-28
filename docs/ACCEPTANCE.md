# Kubelens Verification & Acceptance Ledger

English | [简体中文](zh-CN/ACCEPTANCE.md)

Tracks how each capability has been verified, using three explicit tiers:
- ✅ **Real cluster**: Tested against a live cluster (`docker-desktop`, single-node `v1.36.1`) with `KUBELENS_CLUSTER=1`.
- ⚠️ **Simulated / Synthetic**: Verified with fake API servers, scripted streams, Dockerized Prometheus recording rules, or headless `ui.Tester` (not exercised against production-scale real cluster data).
- ❌ **Not verified / Known gap**: Not built or not tested in that environment.

---

## 1. Current Baseline (`1.11.2` / `1.12`)

- **CI gate (`just ci`)**: `gofmt` check, `go vet ./...`, `go tool mygo vet`, and headless `go test ./...` across all packages.
- **Windows signed build (`tools/build-signed.ps1`)**:
  - `Kubelens.exe`: `39,396,008 B` (`37.6 MiB`)
  - `kubelens-setup-1.11.2-amd64.exe`: `10,354,640 B` (`9.9 MiB`)
  - `ghostty-vt.dll`: `2,181,800 B` (`2.1 MiB`)
  - Signed with self-signed cert (`build/signing/kubelens-codesign.pfx`); thumbprint verified by `Get-AuthenticodeSignature`.
- **Installer verification (`tools/verify-install.ps1`)**: 15/15 checks (silent install → exe/dll/uninstaller/registry/shortcuts → `KUBELENS_SELFTEST=ghostty` & `=exec` → silent uninstall → clean removal).
- **Auto-update verification (`tools/verify-update.ps1`)**: 9/9 checks for valid Ed25519 upgrade (`1.8.0 → 1.9.0` via `tools/feedserver`), and 9/9 checks for wrong-key rejection (`-ExpectFailure`).
- **Memory & Performance**:
  - **Go Heap (`TestMemoryBreakdown`, `KUBELENS_CLUSTER=1 KUBELENS_MEMORY=1`)**: `2.12 MiB` idle → `2.79 MiB` live cluster → `3.00 MiB` detail open → `7.65 MiB` full 40k-line log ring → `7.65 MiB` split panes (budget: **≤ 10 MiB**).
  - **Working Set (`tools/measure-memory.ps1`, 15s)**: Environment-dependent due to GPU backbuffers (`95.1–98.5 MB` on earlier runs; `119.6–119.9 MB` on `1707x1067` virtual display); used for same-environment A/B regression checks only.
  - **10k-row UI benchmark (`KUBELENS_PERF=1`)**: `18–20 ms` first frame, `1.1–6.1 ms` sort, `1.1–1.2 ms` filter, `4.0–4.5 ms` p50 scroll (0 frames >16 ms), `212–213 B/row`.
  - **1k-pod pipeline benchmark (`KUBELENS_PERF=1`)**: `21–26 ms` connect+list+sync, `10`-frame burst absorb (`2.51–4.43 ms` worst flush), `10`-context switch `81–104 ms` with `0` leaked goroutines.

---

## 2. Feature Acceptance Matrix

| Area | Verification & Evidence | Tier |
|---|---|---|
| Resource browsing & live watch | `TestRealClusterDump` (10 built-in kinds matched cell-for-cell against `kubectl get -A`), `TestRealClusterFollowsChanges` | ✅ |
| CRDs & Gateway API | `TestRealClusterDiscovery` (`widgets.kubelens.test` + `additionalPrinterColumns` vs `kubectl -o wide`, YAML edit/apply/delete); Gateway API unit + discovery tests | ✅ |
| Watch LRU pool & multi-cluster | `TestRealClusterWatchPool` (caps at 6 watches), `TestRealClusterTenContexts`, `TestRealClusterKubeconfigList`, `TestRealClusterReconnect` | ✅ |
| Logs | `TestRealClusterLogs` (multi-container switch + `Previous` error verbatim), regex/highlight/save/40k-ring unit tests | ✅ / ⚠️ (highlight visuals & native Save dialog untested by automation) |
| Embedded Terminal & Attach | `TestRealClusterTerminal` (SPDY exec + resize + exit code), `TestRealClusterAttach` (stream read + `Detach` leaves container running) | ✅ |
| Port-Forward (Pod & Service) | `TestRealClusterPortForward`, `TestRealClusterServiceForward` (`127.0.0.1` + `::1` HTTP fetch, named `targetPort`, missing backend error) | ✅ |
| Mutating actions & Rollouts | `TestRealClusterActions`, `TestRealClusterRollout` (history, rollback to new revision, pause/resume), `TestRealClusterCordon`, `TestRealClusterBatchDelete` | ✅ |
| Create & YAML Edit / 3-Way Merge | `TestRealClusterCreate`, `TestRealClusterApply`, `TestRealClusterTakesTheFieldsOver` (`409` takeover), `TestRealClusterMergesAChangeThatArrivedDuringTheEdit` | ✅ |
| Helm CLI & Repositories | `TestRealClusterHelm`, `TestRealClusterHelmRepo` (install, values, dry-run rejection/approval, upgrade, history, rollback, uninstall, repo add/search/remove) | ✅ |
| Events & Prometheus Metrics | `TestRealClusterEvents` (Warning filter + jump to Pod), `TestRealClusterMetricsWindows` (Docker `prom/prometheus:v3.6.0` + recording rules, `15m`→`1h`, Pod `requests`/`limits`, Cluster & Node views, unreachable error) | ✅ / ⚠️ (synthetic metric time series via recording rules) |
| Tabs, Split Panes & Column Budgets | `TestRealClusterSplitPanes`, `tabs_drag_test.go`, `columns_spread_test.go`, `TestANarrowWindowDropsColumns`, `TestATabDraggedToTheOtherPaneMovesThere` | ✅ |
| Hotbar, Themes, Menus & Empty States | `hotbar_drag_test.go`, `phase3_test.go` (profiles + badge color/emoji + Random), `theme_test.go` (Light/Dark Modern + legacy map), `TestRealClusterMenus`, `empty_states_test.go` | ✅ / ⚠️ (UI layout verified via `ui.Tester` & `KUBELENS_SHOT` renders) |
| Catalog folding & Selection theme | `TestCatalogStartsFolded`, `TestTheCatalogHeadsEveryGroupOnce`, `TestFullScreenShot` (verified focused/unfocused selection tint & folded sidebar screenshots) | ✅ |
| Crash recovery & logs | Offline panic recovery tests (`kubelens.log` rotation, `crash-<ts>.log`, read-only fallback to stderr, `TestCrashPageShot`) | ⚠️ |
| Installer & Self-update | `tools/verify-install.ps1` (15/15), `tools/verify-update.ps1` (9/9 positive + 9/9 wrong-key failure) | ✅ (local HTTP feed) |

---

## 3. Unverified / Known Gaps (❌)

| Item | Reason / Status |
|---|---|
| Public auto-update feed | `mygo.json` uses placeholder `https://updates.kubelens.invalid/kubelens`; only verified via local `tools/feedserver` (`KUBELENS_UPDATE_URL`). |
| Commercial code signing | Uses self-signed cert (`CN=Kubelens Dev`); teammates must import `.cer` or expect an "Unknown publisher" / SmartScreen prompt. |
| macOS & Linux builds | Workflow exists in `.github/workflows/release.yml`, not yet built/verified on macOS or Linux hardware. |
| Real-display system tray icon | Desktop capture renders black on the test host; verified process stays alive on `WM_CLOSE` with window hidden, visual tray icon needs human glance. |
| `ui.Table` header font/color styling | No public API in `mygo v0.10.0` (`HeaderCell` only appends after title). |
| Helm chart schema forms & repo auth UI | Values edited as YAML; repo credentials rely on existing Helm config. |
