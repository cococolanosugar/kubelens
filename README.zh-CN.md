# Kubelens

[English](README.md) | 简体中文

基于 Go + [mygo](https://github.com/egoist/mygo) **原生 UI** 构建的 Lens 风格 Kubernetes 桌面客户端——单进程 `client-go` 直连集群，无 WebView、无前端构建链。

## 安装与运行

- **Windows**：运行 `kubelens-setup-<version>-amd64.exe`（装至 `%LOCALAPPDATA%\Programs\Kubelens`，含 `Kubelens.exe` 与 `ghostty-vt.dll`）。自签构建需将 `build\signing\kubelens-codesign.cer` 导入「受信任的根证书颁发机构」（或点 **更多信息 → 仍要运行**）。拷贝便携版时请保持 `ghostty-vt.dll` 与 exe 同目录。
- **macOS / Linux**：`.github/workflows/release.yml` 构建通用 `.dmg` 与 Linux 包（**.deb** 为主，另有 `.rpm` / `.tar.gz`）。仓库 Secrets 配齐后可启用 macOS 公证与 Windows 真签——见 [docs/RELEASE.md](docs/RELEASE.md)。
- **依赖**：有效的 `kubeconfig`（`~/.kube/config`、`KUBECONFIG` 或设置页配置）；可选 `helm` CLI（`3.x`）与 Prometheus 地址。
- **首次启动**：在欢迎页选择 context（`Start` / `Skip`）。关闭窗口默认收进系统托盘（通过 `Ctrl+Q` 或托盘 **Quit Kubelens** 退出）。

## 核心功能

- **Catalog、CRD 与 Gateway API**：内置 K8s 资源、**Applications**（`app.kubernetes.io/instance`）、**Gateway API**，以及基于 `additionalPrinterColumns` 的 CRD 自动发现。
- **Hotbar 与分屏**：拖拽或 `Alt+↑`/`↓` 排序固定集群，支持分组、别名与持久化徽标颜色/Emoji；`Ctrl+\` 左右分屏、跨屏拖标签、窄屏按优先级收列。
- **详情与指标**：卡片化 Overview、YAML、Events（双击跳转对象）、Service Routes 与 Prometheus 指标图（`15m`–`24h` + Pod `requests`/`limits` 参考线）。
- **底部 Dock**：多容器 **日志**（正则/高亮、`Previous`、4 万行环形缓冲、`Save…`、选行复制）、内嵌 **Ghostty 终端**（SPDY exec + 本地 Shell）、**Attach** 与 **端口转发**（Pod / Service，监听 `127.0.0.1` 与 `::1`）。
- **安全写操作**：9 种新建模板、YAML 编辑 → 服务端 `dry-run` → diff → 并发**三方合并** → Server-Side Apply（`kubelens`），以及扩缩容 / 重启 / 回滚 / 暂停 / Cordon / 批量删除。
- **Helm 与界面**：CLI 驱动的 Releases、dry-run 升级、回滚、卸载、仓库管理与安装；**命令面板**（`Ctrl+K`）；VS Code **Light/Dark Modern** 主题；英文 / 简体中文 / 繁體中文。

## 常用快捷键

| 快捷键 | 作用 | 快捷键 | 作用 |
|---|---|---|---|
| `Ctrl+K` | 命令面板 | `Ctrl+\` | 切换分屏 |
| `Ctrl+T` / `Ctrl+W` | 新建 / 关闭标签 | `Ctrl+Shift+1` / `2` | 激活左 / 右分屏 |
| `Ctrl+B` / `Ctrl+J` | 切换侧栏 / Dock | `Ctrl+Shift+←` / `→` | 移动标签到另一侧 |
| `Ctrl+F` | 聚焦过滤框 | `Ctrl+L` | 打开 Pod / 应用日志 |
| `Alt+↑` / `Alt+↓` | Hotbar 排序 | `Ctrl+Shift+C` | 复制选中的日志行 |
| `Ctrl+,` | 设置页 | `F5` / `Ctrl+Q` | 重连 / 退出 |

## 配置与日志

- **配置文件**：`%APPDATA%\Kubelens\config.json`（Unix 为 `$XDG_CONFIG_HOME/Kubelens/config.json`，可用 `KUBELENS_CONFIG` 覆盖）。
- **日志目录**：`%LOCALAPPDATA%\Kubelens\logs`（`KUBELENS_LOGS` 覆盖），含轮转的 `kubelens.log` 与帧崩溃报告 `crash-<时间>.log`。
- **自动更新**：基于 `mygo` Ed25519 签名（`mygo.json` 目前为占位更新源，本地可用 `KUBELENS_UPDATE_URL` 验证）。

## 开发者

```sh
mise install     # 安装 Go 1.27.4、helm 3.16.4、just 1.57.0
just dev         # 热重启开发模式
just ci          # gofmt + go vet + mygo vet + go test ./...
just build       # 构建并签名 Windows 安装包（build/）
just build-mcp   # 构建独立的 kubelens-mcp stdio MCP CLI（build/）
```

**MCP CLI（`kubelens-mcp`）**：独立 `stdio` MCP 服务（支持 `--context`、`--kubeconfig`、`--read-only`、`--timeout`），提供 `list_deployments`、`get_deployment` 与 `set_deployment_image`，默认只读复用 Kubelens `config.json`。

文档：[AGENTS.md](docs/zh-CN/AGENTS.md) · [DESIGN.md](docs/zh-CN/DESIGN.md) · [UI.md](docs/zh-CN/UI.md) · [ACCEPTANCE.md](docs/zh-CN/ACCEPTANCE.md)（English：[AGENTS.md](AGENTS.md)）
