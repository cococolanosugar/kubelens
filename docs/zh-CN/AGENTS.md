# AGENTS.md — Kubelens 开发约定

[English](../../AGENTS.md) | 简体中文

AI Agent 与人类协作者共同遵守的工程约定：
- **架构唯一事实来源**：[DESIGN.md](DESIGN.md)（[英文版](../../DESIGN.md)）——变更架构时需同步更新并单独提交。
- **界面与功能唯一事实来源**：[UI.md](UI.md)（[英文版](../UI.md)）——修改界面前先查阅布局、Catalog、快捷键与交互约定。

---

## 1. 项目概述

Kubelens 是基于 Go + **mygo 原生 UI** 构建的跨平台 Kubernetes 桌面客户端（对标 Lens / OpenLens）。单进程，`client-go` 在进程内直连集群；Windows 产物为 `Kubelens.exe` + 运行期加载的 `ghostty-vt.dll`（终端用）。

- **无 WebView、无前端构建链、无 IPC 层。** 严禁引入 React / Vite / Node / `package.json`。
- 框架锁定在 `mygo` **v0.10.0**，仅使用原生 UI 一侧。

---

## 2. 技术栈与版本

| 组件 | 版本 | 管理方式 |
|---|---|---|
| Go | **1.27.4** | `mise.toml` |
| mygo | **v0.10.0** | `go.mod`（`require` + `tool`） |
| mygo CLI | `tool github.com/egoist/mygo/cmd/mygo` | `go.mod`（**不要全局安装**） |
| just | **1.57.0** | `mise.toml` |
| helm | **3.16.4** | `mise.toml`（运行时按：设置 → `KUBELENS_HELM` → `PATH` → mise 目录查找） |
| make / sh | 系统提供（Windows 上为 cygwin `sh`） | OS |
| client-go | `v0.37.2` | `go.mod` |

`mise.toml` 与 `go.mod` 是版本唯一来源；升级 Go 需同步修改两处。

---

## 3. 工具链规则

1. 新 CLI 工具先写入 `mise.toml` `[tools]` 再 `mise install`，不要全局安装或随意 `go install`。
2. 在仓库根目录工作以激活 Go `1.27.4`（用 `mise ls --current` 确认）。
3. `just` 与 `make` 等价；CI 统一使用 `make ci`。
4. `justfile` 与 `Makefile` 配方使用 POSIX `sh` 语法，不要写 PowerShell 专有语法。
5. 长会话中若 `PATH` 固定了旧版 Go，用 `mise exec -- go ...`（在 `pwsh` 中传 `--` 后带 `-run` 等参数时需使用数组展开或 `cmd`，避免被 `pwsh` 吞掉 `--`）。

---

## 4. 常用命令

| 用途 | `just` | `make` |
|---|---|---|
| 列出任务 | `just` | `make` |
| 安装工具链 | `just toolchain` | `make toolchain` |
| 热重启开发 | `just dev` | `make dev` |
| 直接运行 | `just run` | `make run` |
| 构建签名安装包（→ `build/`） | `just build` | `make build` |
| 构建独立 MCP CLI（→ `build/`） | `just build-mcp` | `make build-mcp` |
| 全部测试 | `just test` | `make test` |
| 静态检查（`go vet` + `mygo vet`） | `just vet` | `make vet` |
| 格式化并整理依赖 | `just fmt` | `make fmt` |
| 格式检查（CI） | `just fmt-check` | `make fmt-check` |
| 提交前全量检查 | `just ci` | `make ci` |
| 清理产物 | `just clean` | `make clean` |

**安装包与自更新验收**（不在 `just ci` 内）：
- `pwsh -File tools\verify-install.ps1`：构建 → 静默装入临时目录 → 校验文件/注册表/快捷方式 → 跑 `KUBELENS_SELFTEST=ghostty` 与 `=exec` → 静默卸载 → 校验清空。
- `just feed` + `tools/verify-update.ps1`：端到端测试签名自更新（`KUBELENS_SELFTEST=update` / `=version`）及错私钥拒绝（`-ExpectFailure`）。
- 测试用 `KUBELENS_LOGS` 与 `KUBELENS_CONFIG` 隔离真实用户目录。
- 签名证书与更新密钥位于 `build\signing\`（已 gitignore，**严禁提交或粘贴**）；丢失 `mygo-update.key` 会导致已安装客户端永久无法更新。Tag 发布信任链 / Secrets：[docs/RELEASE.md](../RELEASE.md)。

---

## 5. 目录与分层边界（硬约束）

```
main.go            入口：创建窗口、启动数据面
cmd/kubelens-mcp/  独立 stdio MCP CLI（仅 Deployment 查看与改镜像，零 UI/mygo 依赖）
internal/shell/    唯一允许 import mygo 根包的层（窗口、菜单、托盘、对话框、更新器、自检）
internal/app/      根状态、路由、页面视图（使用 mygo/ui 与插件；不用根包 mygo）
internal/kube/     纯 K8s 数据层：kubeconfig、informer 池、日志/exec/端口转发/apply/合并；MCP 用 NewTypedClient
internal/model/    纯数据结构（Row、Schema、Detail 等），零 UI 依赖
internal/store/    本地 JSON 持久化（config.json）
internal/helm/     Helm CLI 封装
internal/metrics/  Prometheus HTTP 客户端
internal/crashlog/ 错误日志与帧级崩溃报告
```

规则：
- `internal/kube`、`internal/model`、`internal/store`、`internal/helm`、`internal/metrics` **不得** import `mygo` 或 `ui`。
- `internal/app` 可以使用 `mygo/ui`（以及 editor/chart/terminal 插件）；窗口/系统级能力只能经 `internal/shell`。
- 跨层传递统一用 `internal/model` 结构体。
- **`cmd/kubelens-mcp` 复用红线**：保持 `kube.NewTypedClient`（不做 CRD discovery / watch 池）；对 `store` **只读**；重构 `kube` 时不要把 MCP 接到 GUI 的 `Connection` dial 路径。
- **`internal/app` 域落点**：新 UI/功能落到对应域文件旁（`hotbar_*.go`、`helm_*.go`、dock/logs/terminal/forward、catalog/gateway/dra、edit/yaml/merge…）。不要继续把无关字段与 flush 分支堆进单体 `state.go` / 单一 `flush()`——优先域助手（如 `flushHelm`），并保住 `view_state` / `split` 的分屏交换契约。
- **新 catalog / API 域接入清单**（优先 registration + 测试，少散落 `if kind ==`）：
  1. **kube**：discovery 样式、列、row/detail 读取（参见 `internal/kube` 的 `gateway.go` / `dra.go`）。
  2. **app `kind_caps.go`**：`kindCapabilityByName` 与/或 `catalogGroupRules`（GroupOrder、图标 id、`ServiceRoutes` / `DRA` 等静态标志），详情 Overview 固定段写入 `detailAPIKindByName`。
  3. **域文件**（`gateway.go` / `dra.go` / …）：只放异步 `tick*` / flush——组存在性等用注册表助手（`catalogOffersServiceRoutes`、`catalogHasDRAKind`…），不要再硬编码组名。
  4. **测试**：catalog 位次与既有域测试保持绿；为新 rule 补一条注册表单测。

---

## 6. 编码规范

### 基本原则
- 保持 `gofmt`，提交前必须通过 `just ci`。
- 错误逐层返回，不在 `main` 之外 `panic`；错误信息带资源种类/命名空间/名称。
- 阻塞操作透传 `ctx`，外部调用加 `context.WithTimeout`。

### 主线程与 `ui.View` 纪律
- `ui.View(fn)` 每帧在**主线程**执行。内部禁止：IO、锁竞争、大数据排序/过滤、新建持久对象（`ListState`、`editor.Buffer`、`terminal.Terminal`）、起 goroutine（`mygo vet` 会拦截）。
- **单写者状态模型**：后台 goroutine 只向 `State.results` 等通道发送结果并调用 `wake()`（`win.Invalidate`）；`View` 开头的 `flush()` 在主线程排空通道与 `kube.Connection.Take()`。严禁在后台改 `State` 或给 `State` 加互斥锁。
- informer/日志/端口转发事件必须进 pending 队列合并，禁止逐条触发 `win.Update`。

### `mygo v0.10.0` 实测注意事项
- **列表点击**：`ui.List`/`ui.Table` 会吞掉行上的 `OnClick`，列表行需使用 `RowClicked()` / `RowDoubleClicked()`；容器外自行铺设的 `ui.Row` 使用 `row.Clicked()`。
- **拖拽重排**：`ListState.Reorder` 在列表偏离窗口原点时落点计算错误，且 `ui.List` 行拿不到 press。改用 `ui.Column` + `.Drag(T)` + `ui.Drop[T]`/`ui.DragOver[T]`，不同拖拽来源使用独立类型（如 `pinDrag` 与 `tabDragIndex`）。
- **分屏与列宽**：`ui.Row` 里的 `ui.SplitPercent` 必须显式 `.Grow(1).FillHeight()`。`ui.Table` 只要存在 `Width == 0` 的列就会按 flex 布局把末尾列挤出窄窗，因此有 `columnBudget` 时必须为每一列指定确定宽度（`fitColumns` + `spreadColumns`），并预留 `tableColumnChrome + tableEdgeInset`。
- **锁定版本**：一切 API 以实际锁定的 `v0.10.0` 为准，勿照搬更新的主干文档。

### 数据层
- 列表只存按 `model.Schema` 排列的 `[]string`（`model.Row`），避免在表格中长期持有完整 K8s 对象。
- informer 池采用 6 槽 LRU 回收并按命名空间过滤。
- **保持 `http.Transport` 使用 HTTP/1.1**（不要开启 `ForceAttemptHTTP2`）：HTTP/2 下取消 watch 只关 stream，会导致 `CloseIdleConnections` 无法回收 socket/goroutine。
- 写操作统一使用 Server-Side Apply（`types.ApplyPatchType`，`fieldManager: kubelens`）且不带 `resourceVersion`。

---

## 7. 测试

- **视图**：使用无窗口 `ui.NewTester` 覆盖空态、有数据态与错误态。
- **数据层**：使用 `fake.Clientset` / fake dynamic / `httptest` 覆盖 informer 合并、LRU 回收、dry-run/apply 与三方合并。
- **真集群测试**（`KUBELENS_CLUSTER=1`，平时 `just ci` 跳过）：
  ```sh
  KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealCluster -v
  ```
  - 测试会建并清理临时 `kubelens-*` 命名空间，运行前确认当前 context 为测试集群（如 `docker-desktop`）。
  - `KUBELENS_SHOT=build/<name>.png` 可无显示器渲染截图；`KUBELENS_PERF=1` 跑性能夹具；`KUBELENS_MEMORY=1` 跑 Go 堆分解（`TestMemoryBreakdown`）。
  - `TestMain` 已将 `KUBELENS_CONFIG` 隔离到临时目录，测试不得读写用户真实的 `%APPDATA%`。

---

## 8. Git 规范

- Conventional Commits：`feat:`、`fix:`、`docs:`、`refactor:`、`test:`、`chore:`。
- 架构变更须同步更新 `DESIGN.md`。
- **禁止提交**：`build/`、`.mygo/`、`*.syso`、`kubeconfig`、任何 token/证书与个人 IDE 配置。

---

## 9. 安全

- 凭据（token、client 证书、exec 凭据）仅存于内存 `rest.Config`，不写日志、不进错误提示、不落盘。
- `config.json` 仅存非敏感偏好（**不用 SQLite**）。
- 校验 namespace/pod 名称，容器终端命令以参数数组传递。
- Secret 详情默认脱敏隐藏值，需按 key 显式展开。

---

## 10. 框架资料与升级 `mygo`

- `bootstrap` 生成的 `.agents/skills/`（`mygo-maintenance`、`mygo-native-modules`）包含内部细节。
- **升级步骤**：
  1. 修改 `go.mod` 中的 `mygo` 版本（必要时同步 `mise.toml` 与 `go.mod` 的 Go 版本）。
  2. 在 `internal/shell` 适配**根包** `mygo`，并在 `internal/app` 适配 **`mygo/ui` 等**调用点变化；不要假设「只改 shell」。
  3. 跑通 `just ci` 并手工验证表格滚动、YAML 编辑器与终端输入，随后更新 `DESIGN.md` 与本文 §2。
  4. 仅当真实升级迫使重复机械改动时，再抽薄封装——不要提前做。

---

## 11. 当前状态

- 架构为 v0.2 native-first；当前应用版本 `0.0.1`（`mygo.json`），主题为 VS Code Light/Dark Modern。
- 浏览、CRD、Gateway API、Applications、多标签与分屏、集群 Hotbar（分组与徽标颜色/Emoji）、详情与 Prometheus 指标、Dock（日志/Ghostty 终端/Attach/Pod 与 Service 端口转发）、安全 YAML 编辑（三方合并 + SSA）、Helm CLI、崩溃日志、Windows 代码签名与自更新链路均已实现。详情见 [DESIGN.md](DESIGN.md) 与 [ACCEPTANCE.md](ACCEPTANCE.md)。
