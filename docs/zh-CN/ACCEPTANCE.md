# Kubelens 交付与验收清单

[English](../ACCEPTANCE.md) | 简体中文

按三档口径记录各项能力的验收证据：
- ✅ **真集群验证**：在真实集群（`docker-desktop`，单节点 `v1.36.1`）通过 `KUBELENS_CLUSTER=1` 实测。
- ⚠️ **模拟 / 合成验证**：使用假 API server、脚本化流、Docker Prometheus recording rule 或无窗口 `ui.Tester` 验证（未在生产规模真集群验证）。
- ❌ **未验证 / 已知缺口**：尚未在对应环境构建或人工验收。

---

## 1. 当前基线（`mygo.json` 版本 `0.0.1`）

- **应用版本**：`0.0.1`（`mygo.json`）。侧栏约 35 种内置/晋升 kind（工作负载、配置、网络、存储、Helm、访问控制、Applications、Gateway API、Device Resources 等），不再使用旧的「10 种资源」口径。
- **CI 门禁（`just ci` / `.github/workflows/ci.yml`，`main` 与 PR）**：`gofmt`、`go vet ./...`、`go tool mygo vet`、全包离线 `go test ./...`，以及 CI 内 `kubelens-mcp` 编译检查。
- **发布信任链**：`.github/workflows/release.yml` + `docs/RELEASE.md`（更新密钥落盘、可选 Windows/Apple Secrets、跨平台 `kubelens-mcp`）。本基线不要求已配置真实 Secrets / 公证（主人已延后）。
- **历史 Windows 签名构建（当时发货基线 `1.11.2`，`tools/build-signed.ps1`）**——数值按原记录保留，未对 `0.0.1` 重测：
  - `Kubelens.exe`：`39,396,008 B`（`37.6 MiB`）
  - `kubelens-setup-1.11.2-amd64.exe`：`10,354,640 B`（`9.9 MiB`）
  - `ghostty-vt.dll`：`2,181,800 B`（`2.1 MiB`）
  - 使用自签证书（`build/signing/kubelens-codesign.pfx`）签名，并通过 `Get-AuthenticodeSignature` 核对指纹。
- **安装包验收（`tools/verify-install.ps1`）**：15/15 全过（静默安装 → 文件/卸载器/注册表/快捷方式 → `KUBELENS_SELFTEST=ghostty` 与 `=exec` → 静默卸载 → 清空核对）。
- **自动更新验收（`tools/verify-update.ps1`）**：正向 Ed25519 签名升级（`1.8.0 → 1.9.0`，经 `tools/feedserver`）9/9 通过；错私钥拒绝（`-ExpectFailure`）9/9 通过。
- **内存与性能**（历史实测；口径同上）：
  - **Go 堆（`TestMemoryBreakdown`，`KUBELENS_CLUSTER=1 KUBELENS_MEMORY=1`）**：未连 `2.12 MiB` → 连集群 `2.79 MiB` → 详情 `3.00 MiB` → 满 4 万行日志 `7.65 MiB` → 分屏 `7.65 MiB`（预算 **≤ 10 MiB**）。
  - **工作集（`tools/measure-memory.ps1`，15 秒）**：受 GPU 后备缓冲与显示器路径影响较大（早期环境 `95.1–98.5 MB`，`1707x1067` 虚拟显示下 `119.6–119.9 MB`），仅用于同环境前后对比。
  - **1 万行 UI 压测（`KUBELENS_PERF=1`）**：首帧 `18–20 ms`、排序 `1.1–6.1 ms`、过滤 `1.1–1.2 ms`、滚动 p50 `4.0–4.5 ms`（0 帧超 16 ms）、单行 `212–213 B`。
  - **1000 Pod 管线压测（`KUBELENS_PERF=1`）**：连接+list+sync `21–26 ms`、1000 ADDED 突发 10 帧内消化（最坏 flush `2.51–4.43 ms`）、10 context 切换 `81–104 ms` 且零 goroutine 泄漏。

---

## 2. 功能验收矩阵

| 领域 | 验证方法与证据 | 结论 |
|---|---|---|
| 资源浏览与实时 watch | `TestRealClusterDump`（内置资源逐格对齐 `kubectl get -A`；该次基线集群历史上记为 10 种）、`TestRealClusterFollowsChanges` | ✅ |
| CRD 与 Gateway API | `TestRealClusterDiscovery`（`widgets.kubelens.test` + `additionalPrinterColumns` 对齐 `kubectl -o wide`，支持 YAML 编辑/应用/删除）；Gateway API 单测与发现测试 | ✅ |
| Applications 聚合 | 目录项与空态/列表/下钻 UI 测试（`applications_test.go`）；按 `app.kubernetes.io/instance` 分组 | ⚠️ |
| Device Resources（DRA） | `internal/kube` 发现/详情 + `internal/app` DRA tick/详情单测（`dra_test.go`、kube DRA 测试） | ⚠️ |
| `kubelens-mcp` stdio CLI | `cmd/kubelens-mcp` 包测试；Release 矩阵交叉编译；CI 编译 CLI | ✅ / ⚠️（尚无真集群 MCP 验收） |
| Kind / catalog 注册表 | `kind_caps.go` 与测试；Gateway API / Device Resources 的 GroupOrder | ⚠️ |
| watch LRU 池与多集群 | `TestRealClusterWatchPool`（稳定 6 槽）、`TestRealClusterTenContexts`、`TestRealClusterKubeconfigList`、`TestRealClusterReconnect` | ✅ |
| 日志 | `TestRealClusterLogs`（多容器切换 + `Previous` 原文报错），正则/高亮/存盘/4 万行环单测 | ✅ / ⚠️（高亮渲染与系统保存框未自动化点按） |
| 内嵌终端与 Attach | `TestRealClusterTerminal`（SPDY exec + resize + exit code）、`TestRealClusterAttach`（读输出 + `Detach` 不停容器） | ✅ |
| 端口转发（Pod 与 Service） | `TestRealClusterPortForward`、`TestRealClusterServiceForward`（`127.0.0.1` 与 `::1` HTTP 拉取、具名 `targetPort`、无后端报错） | ✅ |
| 危险操作与发布控制 | `TestRealClusterActions`、`TestRealClusterRollout`（history、回滚生成新 revision、pause/resume）、`TestRealClusterCordon`、`TestRealClusterBatchDelete` | ✅ |
| 新建、YAML 编辑与三方合并 | `TestRealClusterCreate`、`TestRealClusterApply`、`TestRealClusterTakesTheFieldsOver`（`409` 接管）、`TestRealClusterMergesAChangeThatArrivedDuringTheEdit` | ✅ |
| Helm CLI 与仓库 | `TestRealClusterHelm`、`TestRealClusterHelmRepo`（安装、values、dry-run 拦截与放行、升级、history、回滚、卸载、仓库增删搜） | ✅ |
| 事件页与 Prometheus 指标 | `TestRealClusterEvents`（Warning 过滤 + 跳到 Pod）、`TestRealClusterMetricsWindows`（Docker `prom/prometheus:v3.6.0` + recording rules，`15m`→`1h`、Pod `requests`/`limits`、集群与节点视图、不可达提示） | ✅ / ⚠️（指标数值来自 recording rule 合成序列） |
| 标签页、分屏与列预算 | `TestRealClusterSplitPanes`、`tabs_drag_test.go`、`columns_spread_test.go`、`TestANarrowWindowDropsColumns`、`TestATabDraggedToTheOtherPaneMovesThere` | ✅ |
| Hotbar、主题、右键菜单与空态 | `hotbar_drag_test.go`、`phase3_test.go`（分组 + 徽标颜色/Emoji + Random）、`theme_test.go`（Light/Dark Modern 与旧名映射）、`TestRealClusterMenus`、`empty_states_test.go` | ✅ / ⚠️（界面通过 `ui.Tester` 与 `KUBELENS_SHOT` 渲染检验） |
| 目录折叠与选中淡底 | `TestCatalogStartsFolded`、`TestTheCatalogHeadsEveryGroupOnce`、`TestFullScreenShot`（聚焦/失焦选中态与折叠侧栏截图） | ✅ |
| 崩溃恢复与日志 | 离线 panic 恢复单测（`kubelens.log` 轮转、`crash-<ts>.log`、只读目录回退 stderr、`TestCrashPageShot`） | ⚠️ |
| 安装器与自更新 | `tools/verify-install.ps1`（15/15）、`tools/verify-update.ps1`（9/9 正向 + 9/9 错私钥拒绝） | ✅（本地 HTTP 源） |

---

## 3. 未验证与已知缺口（❌）

| 项目 | 原因 / 当前状态 |
|---|---|
| 公开自动更新源 | `mygo.json` 仍使用占位地址 `https://updates.kubelens.invalid/kubelens`（主人选择等真实 feed 再改），目前仅经本地 `tools/feedserver`（`KUBELENS_UPDATE_URL`）验证。 |
| 商业代码签名 / Apple 公证 | Windows 默认自签；CI 可选 `WINDOWS_CODESIGN_*` / `APPLE_*` Secrets——本基线未配置。 |
| macOS 与 Linux 实机验证 | `.github/workflows/release.yml` 会产出制品，尚未在主人 macOS / Linux 实机验收。 |
| GitHub Actions 上 PR/`main` CI 绿 | 已加 `.github/workflows/ci.yml`；合入后首次绿跑仍待确认。 |
| 系统托盘图标视觉确认 | 测试机桌面截屏全黑，自动化仅验证关窗后进程存活且窗口隐藏，托盘图标外观需人眼确认。 |
| `ui.Table` 表头字体/颜色定制 | `mygo v0.10.0` 无对应公开 API（`HeaderCell` 仅能在标题后追加元素）。 |
| Helm Values Schema 表单与仓库认证 UI | Values 使用 YAML 编辑器填写，仓库认证沿用本机 Helm 配置。 |
