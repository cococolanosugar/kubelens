# Kubelens 架构设计文档

[English](../../DESIGN.md) | 简体中文

> 单一 Go 进程：`client-go` 在进程内直连 Kubernetes 集群，`mygo` 原生 UI 由 GPU 直接绘制——没有 WebView、没有 IPC 序列化边界、没有前端构建链。

---

## 1. 概述

Kubelens 是对标 Lens / OpenLens 的跨平台 Kubernetes 桌面客户端。去掉 WebView 与前后端 JSON 序列化后，列表数据直接由 `client-go` informer 流入 Go 行模型并由 `ui.Table` 虚拟视口渲染。Windows 发布物为 NSIS 安装包（约 9.9 MiB），内含 `Kubelens.exe`（约 37.6 MiB）与 `ghostty-vt.dll`（约 2.1 MiB）。

---

## 2. 目标与非目标

### 目标
- 多集群 `kubeconfig` 加载（支持 `KUBECONFIG` 路径合并与目录扫描）及进程内认证（client 证书、Bearer token、exec/OIDC 插件）。
- 内置资源、Applications（`app.kubernetes.io/instance`）、Gateway API 与任意 CRD（`additionalPrinterColumns`）的实时 watch 浏览。
- 资源详情（Overview、YAML、Events、Pod 日志、Service Routes、Prometheus 指标）。
- 安全写操作：Delete / Scale / Restart / Rollback / Pause / Cordon、资源模板、YAML 编辑 → 服务端 `dry-run` → diff → 三方合并 → Server-Side Apply（`fieldManager: kubelens`）。
- 底部 Dock：多容器日志、内嵌 Ghostty 终端、Attach、Pod/Service 端口转发。
- Helm CLI 集成（Release 列表、values、history、dry-run 升级、回滚、卸载、仓库管理、安装）。
- 桌面体验：系统托盘、原生菜单与快捷键、Light/Dark Modern 主题、签名自动更新、无窗口视图测试。

### 非目标
- Lens npm/JS 扩展生态（`@k8slens/extensions`）。
- 集群创建、节点系统运维、云厂商安全/计费中心。
- 多人协作后端、服务端审计或内嵌 Helm SDK。

---

## 3. 技术选型与 Native-First 决策

- **框架**：`github.com/egoist/mygo` **v0.10.0**（纯 Go 无 cgo，Metal / Direct3D 11 / OpenGL 渲染），本项目仅使用原生 UI 一侧。
- **为什么用原生 UI 替代 WebView + React**：K8s 客户端高度数据密集与文本密集。去掉 WebView 可消除大列表每帧 JSON 序列化/反序列化 Tax 与百 MB 级浏览器进程，直接复用框架内置的 `ui.Table`、`ui/editor`、`ui/editor.DiffView`、`ui/chart` 与 `plugins/terminal`。
- **权衡**：`mygo` 处于 `0.x` 阶段且锁定在 `v0.10.0`。**根包** `mygo`（窗口、托盘、更新器、桌面 API）收敛在 `internal/shell`；**`internal/app` 合法依赖 `mygo/ui`**（以及 editor/chart/terminal 插件），因为页面是即时模式 UI。升级 `mygo` 因此会同时触及 `shell` **与** `app` 的 UI 调用点，而不是只改 `shell`。在真实升级撞到破坏点之前，不要提前做一层 `uikit`。

---

## 4. 总体架构与主线程模型

```
┌───────────────────────────────────────────────────────────────────┐
│                         单一 Go 进程                               │
│                                                                   │
│  主线程（UI）                       后台 goroutine                  │
│  ┌──────────────────────┐         ┌─────────────────────────────┐ │
│  │ State.View(c)        │         │ internal/kube               │ │
│  │  - flush() 排空结果   │◄────────│  client-go clientset        │ │
│  │    与 Take()         │ results │  LRU informer 池（上限 6）   │ │
│  │  - ui.Table / editor │ + wake  │  discovery / dynamic        │ │
│  │  - ui.chart / term   │         │  SPDY exec / port-forward   │ │
│  └──────────────────────┘         └─────────────────────────────┘ │
└───────────────────────────────────────────────────────────────────┘
                                  │ HTTPS (HTTP/1.1)
                                  ▼
                        Kubernetes API Server
```

### 4.1 单写者状态纪律
- `ui.View(fn)` 每帧在主线程执行：禁止 IO、锁、重排序/过滤与新建持久控件。
- 后台 goroutine **绝不直接改 `State`**，只向缓冲通道（`State.results`、`logs`、`batches` 等）投递结果并触发 `wake()`（`win.Invalidate`）。
- `View` 入口处的 `flush()` 在主线程排空通道并拉取 informer 快照，无需对 `State` 加互斥锁。

### 4.2 更新合并
- informer 回调仅在 `kube.Connection` 内部置位脏标记并更新内存状态（`O(1)`）。
- `Connection.Take()` 将一帧内积压的 watch 事件合并为一次界面重建；非当前活跃 watch 静默更新缓存（`active` 原子标记），不发 `Invalidate`。

---

## 5. 目录与分层

| 包 | 职责 |
|---|---|
| `main.go` | 入口、自检参数分发、启动主窗口 |
| `cmd/kubelens-mcp/` | 独立 stdio MCP CLI；**零** `mygo`/`ui`；经下方轻量路径复用 `kube`（以及对 `store` 的只读） |
| `internal/shell/` | **唯一**允许引入 **根包** `mygo` 的层：窗口、菜单、托盘、文件对话框、主题同步、更新器、自检 |
| `internal/app/` | `State`、标签页与分屏路由、Hotbar、命令面板、所有页面及 `ui.Tester` 视图测试；**使用 `mygo/ui`** |
| `internal/kube/` | 纯 K8s 数据层：kubeconfig、`Connection`、LRU 池、typed/dynamic 资源、日志、SPDY exec/attach、端口转发、SSA 与三方合并；另含供 MCP 使用的 `NewTypedClient` |
| `internal/model/` | 纯展示模型（`Row`、`Schema`、`Detail`、`Link`） |
| `internal/store/` | 异步原子 JSON 持久化（`config.json`） |
| `internal/helm/` | `helm` CLI 子进程封装（`-o json`） |
| `internal/metrics/` | Prometheus `/api/v1/query_range` 直连 HTTP 客户端 |
| `internal/crashlog/` | 轮转错误日志 `kubelens.log` 与帧崩溃报告 `crash-<ts>.log` |

### 5.1 GUI 与 `kubelens-mcp` 复用边界
- 桌面应用可打开完整 `Connection`（discovery、informer 池、watch）。
- **`kubelens-mcp` 必须继续使用 `kube.NewTypedClient`**：轻量 clientset，**不做**集群级 CRD discovery，也**不**开 watch 流。重构 `internal/kube` 时不得把 MCP 逼上 GUI 的 connect 路径。
- MCP 可通过 `store` **只读**读取 Kubelens `config.json`（如 kubeconfig 路径 / 上次 context），禁止调用 `Store.Save` 或改写用户设置。

---

## 6. UI 层设计

- **状态驱动的即时模式**：持久对象（`ui.ListState`、`editor.Buffer`、`editor.DiffView`、`terminal.Terminal`）挂在 `State` 或标签结构体上，绝不在 `View` 中创建。
- **分屏（`ui.SplitPercent`）**：两个 pane 共用一份 `State`，在 `drawPane` 中切换 `{views, tabIdx}` 并把切换/移标签动作延迟到帧边界（`pendingPane` / `pendingMove`），确保同一帧不会混用两个 pane 的行状态。
- **响应式列预算**：分屏与单窗窄屏共用一套 `columnBudget` 计算，按列优先级 `Priority` 裁剪（`fitColumns`）并分配剩余宽度（`spreadColumns`），宽度小于 1000 DIP 时将工具栏按钮折叠进 `More` 菜单。
- **选中行主题与折叠目录**：因 `mygo v0.10.0` 用 `Theme.Accent` 整行填充选中态，表格渲染在淡化版 `ui.Themed` 子树内（`selectionTint = 0.20`），并在 Name 列左侧绘制 2px 真实强调色竖条。Catalog 分组默认折叠（`expandedGroups` 持久化），折叠时标题显示为 `GROUP · ActiveKind`。

---

## 7. Kubernetes 数据层

### 7.1 连接与多集群生命周期
- 通过 `clientcmd` 读取 `KUBECONFIG` 或 `~/.kube/config`，支持目录扫描与单集群 `InsecureSkipTLS` / `ProxyURL`。
- **单活连接（产品决策）**：切换 context 时关闭旧连接（停 watch、回收 socket），不跨集群常驻缓存多个集群的 informer。这是防止 socket/goroutine 泄漏、以及闲置集群静默弹出 exec 认证的主防线。
- **近季路线图**：在打包信任链（真代码签名、更新源、macOS/Linux 实机验证）落地之前，**不做**后台多集群探活或第二套 live informer 缓存。若将来做探活，也只能停留在 version/health，不得走全量 watch 路径。
- **独立 `http.Transport` 与 HTTP/1.1**：每个连接自建一个 `http.Transport` 供 typed / dynamic / discovery 共用（绕开 `client-go` 无上限的全局 `tlsCache`）。刻意**关闭 `ForceAttemptHTTP2`**：HTTP/2 下取消 watch 只关闭单条 stream，导致 `CloseIdleConnections` 无法释放连接（实测会残留 socket 与 `readLoop` goroutine）；HTTP/1.1 下切换 10 个 context 后 goroutine 维持 `14→14` 无泄漏。
- **命名空间隔离**：切到缺少某标签所看命名空间的集群时，自动将其回退到 `All namespaces`（`dropForeignNamespaces`）。

### 7.2 Informer 缓存池（`internal/kube/pool.go`）
- 以 `(kind, namespace)` 为键，**LRU 上限 6 条 watch**（当前可见标签永不淘汰）。
- 切回池内已有缓存时只置位 `fresh`，下一帧 `Take()` 直接出数据。
- `ListWatch` 显式关闭 `client-go` v0.37 默认启用的 watch-list 协议（`WatchListClient`），兼容老版本集群。

### 7.3 行模型（`internal/model`）
- `model.Row` 存 `UID`、`Namespace`、`Name`、`CreatedAt`、`Status` 与按 `Schema` 排列的 `Cells []string`（212 B/行，相比 map 的 465 B/行减半以上）；详情页按需拉取完整对象。

### 7.4 CRD 发现、Gateway API 与 Device Resources（`internal/kube/dynamic.go`、`dra.go`）
- 在连接后台 goroutine 内同步完成 discovery（之后执行一次 `debug.FreeOSMemory()`），首帧即可绘出完整侧栏。
- 将 `APIResourceList` 与 `customresourcedefinitions` 交集（排除 `Secret` 与内置资源），解析 `additionalPrinterColumns`（`priority > 0` 默认隐藏）。
- 识别 `gateway.networking.k8s.io` CRD 归入独立的 **Gateway API** 分组并使用 Lens 口径列定义，同时为 Service 详情提供 **Routes** 标签。
- **Device Resources（`resource.k8s.io/v1`，Kubernetes 1.34+）**：内置组（非 CRD），仅收稳定 `v1` 的 `ResourceClaim`、`ResourceClaimTemplate`、`DeviceClass`、`ResourceSlice` 放入 Storage 旁的 **Device Resources** 分组（忽略 `v1beta1`/`v1beta2`）。每个 kind 发一次 `Limit: 1` list，遇 `Forbidden`/`Unauthorized` 隐藏；`ResourceSlice` 的 `Allocated` 通过 `atomic.Pointer` 索引按需关联而不额外开 watch，并在 Pod（**Resource Claims**）与 Node（**Devices**）详情中展示。

### 7.5 本地持久化（`internal/store/store.go`）
- 非敏感偏好存 `%APPDATA%\Kubelens\config.json`（其他平台为 `$XDG_CONFIG_HOME/Kubelens/config.json`，支持 `KUBELENS_CONFIG` 覆盖）。
- 后台协程通过容量为 1 的通道塌缩连续写入，并以临时文件 + 原子重命名落盘（针对 Windows 杀软占用重试 5 次）；损坏文件改名为 `*.corrupt-<unix>`。
- **不用 SQLite**：无历史查询需求，避免引入 cgo 或数 MB 纯 Go 驱动。

---

## 8. 关键流程

- **日志**：以 128 行或 50 ms 一批读取 `GetLogs(Follow, Timestamps, TailLines=300)`，写入 **4 万行环形缓冲**（约 119 B/行，满载约 4.5 MiB）。支持暂停丢行不阻塞容器、切容器、上一轮 `Previous` 分隔线、子串/正则过滤与行内高亮、按行号稳定的选行复制及 `Save…`。
- **终端与 Attach**：`plugins/terminal`（`libghostty-vt`）配合 `client-go` `remotecommand.NewSPDYExecutor`（`TTY: true`、`TerminalSizeQueue`、256 深度非阻塞按键队列），不依赖 `kubectl`。Attach 无 TTY，支持 `Detach` 而不终止容器进程。
- **端口转发**：同时绑定 `127.0.0.1` 与 `::1`，提前做 `net.Listen` 占用探测，支持将 `svc/ns/name` 解析到就绪 Pod 及具名/数字 `targetPort`。
- **YAML 编辑、三方合并与 Apply**：
  - `Preview` 与 `Write` 前各重拉一次集群对象并用 `kube.SameObject`（忽略 `status`、`managedFields`、`resourceVersion`）比对。
  - 若期间被外部修改，触发 kubectl 风格**三方合并**（内置资源按 merge key 合并列表，CRD 按 map 键合并），冲突字段逐项提供 `Keep mine` / `Take the cluster's`，合并后再走一次 dry-run + diff。
  - 写入使用 Server-Side Apply（`types.ApplyPatchType`，`fieldManager: kubelens`，剥离 `resourceVersion`）；`409` 字段所有权冲突需用户显式点击 `Take the fields over`（`Force: true`，写完立即清零）。
- **指标（`internal/metrics`）**：直连 `POST /api/v1/query_range`（5 秒超时，`15m/1h/6h/24h` 分别对应 `15s/1m/5m/15m` 步长与 `30s/1m/2m/5m` 刷新）。参考线超出用量 20 倍时仅写入图例，避免压扁折线。
- **Helm（`internal/helm`）**：调用本机 `helm` CLI（`-o json`、`--kube-context`），避免内嵌 SDK 导致体积暴涨并沿用用户既有仓库与插件配置。Upgrade / Install 强制与当前表单内容匹配的 `--dry-run=server` 校验通过后方可写入。

---

## 9. 安全模型

- 无 WebView 即不存在 JS/DOM 到 Go 的跨边界信任问题。
- 凭据（`rest.Config`）仅驻留内存，不写日志、不落盘、不进报错文本。
- 终端命令以参数数组传递并校验 namespace/pod 名。
- 写操作写本地操作日志；Secret 值默认隐藏，需按 key 显式查看。

---

## 10. 性能与内存预算

### 10.1 内存口径（v1.11.2 定标）
系统工作集受 GPU 后备缓冲与显示缩放路径影响（同一份代码在不同显示环境下可相差 20 MB 以上），因此采用三条可复现口径：

| 指标 | 预算 | 测量方式 |
|---|---|---|
| **Go 堆** | **≤ 10 MiB**（连集群 + 详情 + 4 万行日志环） | `KUBELENS_CLUSTER=1 KUBELENS_MEMORY=1 mise exec -- go test ./internal/app -run TestMemoryBreakdown -v`（实测 **7.65 MiB**：未连 2.12 → 连集群 2.79 → 详情 3.00 → 满日志 7.65 → 分屏 7.65） |
| **工作集** | 仅同环境 A/B 对比（波动 ≤ 5 MB） | `pwsh -NoProfile -File tools\measure-memory.ps1` |
| **日志环** | 40,000 行上限（约 4.7 MiB @ 119 B/行） | `TestMemoryBreakdown` / `TestTheFilledRingCostsWhatItCosts` |

内存纪律：
- 首次 CRD discovery 完成后执行一次 `debug.FreeOSMemory()`。
- 首帧绘制完成前禁止后台 `Invalidate`（避免额外分配约 20 MB 的 1440×900@2x 后备缓冲）。

### 10.2 基准实测（1 万行 & 1000 Pod）
- **1 万行表格（`ui.NewTester`，1440×900）**：首帧 **19–20 ms**，排序 **1.1–5.9 ms**，逐键过滤平均 **1.2 ms**，1000 帧滚动 **p50 4.00 ms / 最差 11.41 ms**（超 16 ms 帧为 0），单行 **212 B**。
- **1000 Pod（假 HTTP API server + 真 client-go informer）**：连接+list+sync **21.4 ms**，1000 个 ADDED 突发在 **10 帧**内消化（最坏单帧 **2.51 ms**），连续切换 10 个 context 耗时 **81–104 ms/次** 且无 goroutine 泄漏（`14→14`）。

### 10.3 包体构成
- Windows 发布构建（`-s -w -trimpath`）：`Kubelens.exe` **37.6 MiB**（`39.4 MB`）、`ghostty-vt.dll` **2.1 MiB**、NSIS 安装包 **9.9 MiB**（已满足 `< 10 MB` 目标）。
- 在保留强类型 `client-go` 的前提下 `< 30 MB` 不可达：`k8s.io/api/*` 贡献了 **7.32 MB** 符号（因所有生成的 typed client 均在包级引入 `kubernetes/scheme` 全量注册所有 API 组，拆分尝试仅省 0.7 MiB 后已回退）。

---

## 11. 打包、签名与自动更新

- **代码签名**：`tools/new-signing-cert.ps1` 在 `build/signing/` 生成自签代码签名证书；`tools/build-signed.ps1` 为 `Kubelens.exe`、`ghostty-vt.dll`、安装包与卸载器签名（`NSIS ≥ 3.08`）并核对证书指纹。CI 可通过 `WINDOWS_CODESIGN_*` Secrets 注入真签 PFX（`tools/ci-prepare-windows-codesign.ps1`）。
- **自动更新**：使用 `mygo` 的 Ed25519 签名归档（`build/signing/mygo-update.key` + `updates.publicKey`）。CI 从 `MYGO_UPDATER_PRIVATE_KEY` 落盘密钥（`tools/ci-prepare-update-key.*`）。`mygo.json` 里的 `updates.url` 在真实 feed 就绪前是占位符——见 [docs/RELEASE.md](../RELEASE.md)。`internal/shell/update.go` 封装 `mygo.Updater` 并支持 `KUBELENS_UPDATE_URL` 覆盖（配合 `tools/feedserver` 与 `tools/verify-update.ps1` 验证正/负向更新）。
- **无窗口自检**：由于 `windowsgui` 无 stdout，通过 `KUBELENS_SELFTEST={ghostty,exec,version,update}` 将结果写入 `KUBELENS_SELFTEST_OUT` 并以退出码表示成败（`tools/verify-install.ps1`）。
