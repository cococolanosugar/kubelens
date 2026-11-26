# Kubelens

Lens 风格的 Kubernetes 桌面客户端：Go + [mygo](https://github.com/egoist/mygo) 原生 UI，单进程直连集群，没有 webview、没有前端构建链。

![主界面：Pods 表格与详情面板](docs/images/main.png)

---

## 安装

**Windows（当前唯一打包平台）**

1. 运行 `kubelens-setup-1.0.0-amd64.exe`。
2. SmartScreen 可能提示"Windows 已保护你的电脑"——安装包**没有代码签名**。点「更多信息」→「仍要运行」。
3. 安装到 `%LOCALAPPDATA%\Programs\Kubelens`，装完可选创建桌面快捷方式；卸载走「设置 → 应用」。

安装包会把 `Kubelens.exe` 和终端依赖的 `ghostty-vt.dll` 一起装进同一目录。**如果你只想拷贝裸 exe**，必须把 `ghostty-vt.dll` 放在它旁边，否则终端功能打不开（其余功能照常）。

## 第一次启动

首次启动是一个欢迎页：选一个 kubeconfig 里的 context，可选填 Prometheus 地址，然后 `Start`；不想填任何东西点 `Skip` 也行，这些随时能在设置页（`Ctrl+,`）里改。

关闭窗口默认**收进系统托盘**（托盘菜单里有 `Show Kubelens` / `Quit Kubelens`）；桌面不支持托盘时会退回"关窗即退出"。

## 运行需要什么

| 依赖 | 必需？ | 缺了会怎样 |
|---|---|---|
| kubeconfig（`~/.kube/config`，或环境变量/设置里的多路径） | **必需** | 侧栏没有 context，窗口会用 `F5` 提示重连 |
| 集群访问权限 | **必需** | 连接被拒/TLS 失败会显示 `Could not reach <context>` 并可重试；命名空间 403 会解释权限不足 |
| `helm` CLI | 可选 | Helm 分区提示找不到 helm 并给安装指引，其他功能不受影响 |
| Prometheus | 可选 | 指标页显示"未配置 Prometheus"，不假装没数据 |

Helm 的查找顺序：设置页里填的路径 → `KUBELENS_HELM` → `PATH` → mise 安装目录（从桌面启动的窗口看不到 mise 的 shims，必要时在设置里填绝对路径）。

## 功能地图

- **侧栏 Catalog**：内置 10 种资源（Pods / Deployments / StatefulSets / DaemonSets / Jobs / CronJobs / Services / Ingresses / Nodes / Events），另外自动列出**集群自己定义的任何 CRD**（列名来自 `additionalPrinterColumns`，`priority>0` 的列默认隐藏，和 `kubectl -o wide` 一个口径）。
- **标签页**：一个标签 = 一种资源 + 一个命名空间，各自记着自己的过滤、排序和详情；`Ctrl+T` 把键盘送进 Catalog 选新标签。
- **分屏**：`Ctrl+\` 把窗口分成并排两个 pane，各看各的资源（也可以同一种资源两个过滤）；拖动中间的分隔条改比例，`Ctrl+Shift+1` / `Ctrl+Shift+2` 决定键盘和动作作用于哪边。窄的 pane 会按重要性收起放不下的列（不再把每列压成 `R…`），把标签拖到另一侧就移过去，左右两侧各自的资源与命名空间会记住，重启还在。
- **过滤条**：名称/命名空间过滤、列设置、排序点表头；多选时这里换成批量操作条。
- **Hotbar**：把常用资源+命名空间钉在底部，一键切过去。拖一条到另一条上就重排（拖到列表下方空白处放最后），顺序会记住；键盘用 `Alt+↑/↓`。
- **详情面板**：Overview / YAML（只读）；Pod 与 Node 还有 **Metrics** 页（CPU / 内存 / 网络，可切 15m / 1h / 6h / 24h，Pod 图上画 requests 与 limits 参考线）。
- **Dock**（底部）：日志、终端、Attach、端口转发，都是标签，可以并存。日志支持关键字与正则两种过滤、命中高亮、上一轮容器日志的分隔线、`Save…` 存到文件（缓冲保留最近 4 万行），选中行可以用 `Ctrl+Shift+C` 复制；标签条上的标签能拖动重排、中键关闭。分屏时每个 Dock 标签前有一个圆点（左 pane 强调色、右 pane 警示色），点它会把那个 pane 切回前台。
- **右键菜单**：行上是查看/编辑/日志/终端/转发/扩缩容/重启/回滚历史/暂停或恢复/删除/复制，标签上能关，Catalog 上能钉到 Hotbar，空白处能刷新/新建/改列/切命名空间/开设置。`Shift+F10` 或菜单键等效。
- **命令面板**（`Ctrl+K`）：跳资源、切 context/命名空间、开日志/终端/转发、刷新、开设置。模糊匹配按相关性排序，空输入时先列最近用过的十二条。
- **事件页**：按类型/原因过滤，双击事件跳到它说的那个对象。
- **集群指标**（侧栏 CLUSTER → Cluster metrics）：集群 CPU/内存用量与 allocatable 对照、Top 8 Pod（CPU 与内存各一张）、各节点 CPU 条形榜。

- **Helm**：release 列表、values、Upgrade（dry run → 确认 → 写）、Rollback、History、Uninstall，以及 chart 仓库管理和从仓库安装新 release。全部走 `helm` CLI，不嵌 SDK。
- **写操作**：删除、扩缩容、滚动重启、回到某个 revision（`Rollout history` → `Roll back…`）、暂停/恢复滚动更新、cordon/uncordon、YAML 编辑 → dry run → diff → server-side apply；另外可以从模板新建 9 种资源。每个都有确认对话框，删除和卸载要打名字。编辑期间对象如果被别人（kubectl / helm / operator）改过，写之前会先停下来做三方合并：你的改动和别人的改动都保留，同一个字段两边都改了就逐字段让你选边；字段所有权冲突（409）可以显式接管。

## 快捷键

| 键 | 作用 |
|---|---|
| `Ctrl+K` | 命令面板 |
| `Ctrl+Tab` / `Ctrl+Shift+Tab`（或 `Ctrl+PageDown/PageUp`） | 下一个 / 上一个标签 |
| `Ctrl+\` | 开分屏 / 合回一个 pane |
| `Ctrl+Shift+1` / `Ctrl+Shift+2` | 左边 / 右边的 pane 接收键盘与动作 |
| `Ctrl+Shift+←` / `Ctrl+Shift+→` | 把当前标签移到另一个 pane（分屏时） |
| `Ctrl+1` … `Ctrl+9` | 跳到第 N 个标签 |
| `Ctrl+T` | 键盘进 Catalog，选中哪种就开哪个标签 |
| `Ctrl+W` | 关当前标签（窗口至少留一个） |
| `Ctrl+F` | 聚焦当前标签的过滤框 |
| `Ctrl+L` | 看选中 Pod 的日志（`Ctrl+Shift+L` 也可） |
| `Ctrl+J` | 收起/展开 Dock |
| `Ctrl+Shift+C` | 复制日志里选中的行（终端标签下归终端自己） |
| `Alt+↑` / `Alt+↓` | 把当前标签对应的 Hotbar 那条上移 / 下移 |
| `Ctrl+,` | 设置页 |
| `Shift+F10` / 菜单键 | 选中行的右键菜单 |
| `F5` | 重连当前 context |
| `Ctrl+Q` | 退出 |
| `Esc` | 关详情/对话框 |

选中行时 `Enter` 开详情、`Ctrl` 点选/`Shift` 连选/`Ctrl+A` 全选当前过滤结果。

## 配置文件

`%APPDATA%\Kubelens\config.json`（其他平台是 `$XDG_CONFIG_HOME/kubelens/config.json`；`KUBELENS_CONFIG` 可覆盖路径）。文件缺失或损坏不会让应用起不来——退回默认值，损坏的文件会被改名留证。

| 字段 | 含义 |
|---|---|
| `version` | 配置格式版本 |
| `lastContext` | 上次用的 context |
| `namespaces` | 每个 context 上次选的命名空间 |
| `pins` | 每个 context 的 Hotbar 固定项（`kind` + `namespace`） |
| `hiddenColumns` | 每种 kind 隐藏了哪些列 |
| `prometheusUrl` | Prometheus 地址（指标页用） |
| `helmBin` | helm 可执行文件路径（可选覆盖） |
| `kubeconfigs` | kubeconfig 路径列表（有序，合并语义同 kubectl） |
| `onboarded` | 是否已经过欢迎页 |

## 日志与崩溃

`%LOCALAPPDATA%\Kubelens\logs`（`KUBELENS_LOGS` 可覆盖）：

- `kubelens.log`：界面上显示过的错误事件，1 MB 轮转、保留 3 份；
- `crash-<时间>.log`：绘制帧 panic 时写，含版本、失败步骤、panic 值和全部 goroutine 栈；窗口会切到一页崩溃说明，能复制路径、打开日志目录、重画。

设置页的 LOGS 段可以一键打开这个目录。

## 更新与签名

**Windows 构建是签名的**。`just build` 会用 `build\signing\kubelens-codesign.pfx` 签 `Kubelens.exe`、`ghostty-vt.dll`、安装包和卸载器，签完核对签名者指纹。这张证书是**自签**的，所以：

- 同事的 Windows 会显示"未知发布者"。把 `build\signing\kubelens-codesign.cer` 导入「受信任的根证书颁发机构」就不再显示——每台机器一次，手工步骤。
- 自签证书没有信誉积累，SmartScreen 仍可能提示（「更多信息 → 仍要运行」）。
- 要彻底没有提示，得买商业代码签名证书：把 `mygo.json` 的 `windows.certificate` 指向它，密码放 `MYGO_WINDOWS_CERTIFICATE_PASSWORD`。应用侧不用改。

**应用能自己更新**，用 mygo 的 Ed25519 签名更新：

- 更新包与清单由 `mygo build` 用 `build\signing\mygo-update.key` 签；安装版只接受与它内置公钥配对的签名。**这把私钥丢了，已安装的客户端就再也收不到更新**，务必备份（`build\signing\` 不进仓库）。
- `mygo.json` 的 `updates.url` 现在是占位值 `https://updates.kubelens.invalid/kubelens`（不存在的主机）：装好的副本检查更新会失败，直到换成真实地址，或改用 `updates.github` 走 GitHub Releases。
- 设置页（`Ctrl+,`）的 UPDATES 段能检查更新、看版本与 release notes、下载安装、重启生效；命令面板里也有 `Check for updates…`。
- 本机试整条链路：`just feed` 起本地源（`build/feed`），装旧版后带 `KUBELENS_UPDATE_URL=http://127.0.0.1:18080/kubelens` 启动。`tools/verify-update.ps1` 自动跑「装旧版 → 更新 → 校验版本与签名 → 卸载」。
- 发新版：`just build` 产出签名安装包，以及 `update-windows-amd64.json` 和 `kubelens-<版本>-windows-amd64.tar.gz`；把这两个放进 feed 对应的目录即可。

## 已知限制

- 代码签名用的是自签证书，见上：不导入根证书就会显示"未知发布者"。
- 更新源还是占位地址，公开渠道（GitHub Releases 或自建 HTTPS）没接；接上之前自动更新只在本机链路里验过。
- 只在 Windows 上打包验证过，macOS/Linux 没打包。
- 托盘图标是否真的出现在通知区，自动化只能验到"关窗后进程还在、窗口不可见"，需要人眼看一眼。
- 指标依赖 Prometheus：集群里没有 Prometheus 就没有图；requests/limits 参考线读自 Pod spec，Node 的 allocatable 线需要 kube-state-metrics。
- Attach 没有 TTY，`vi`/`top` 这类程序不会像在终端里那样重绘（这是 attach 的固有语义）。
- 新建 release 用编辑器填 values，没有 chart values schema 表单。
- Helm 的仓库认证/secret 配置未进界面（沿用 helm 自己的配置语义）。
- 端口转发只走 TCP；Service 转发是转到后端 Pod 端口，不是 nodePort。
- 批量操作顺序执行，没有中途取消按钮（关掉对话框后运行会继续，结束后状态栏报结果）。

## 故障排查

| 症状 | 看这里 |
|---|---|
| 连不上集群 | 状态栏显示 `Could not reach <context>`，`F5` 重试；确认 kubeconfig 与网络/代理 |
| 命名空间列表为空 | 可能是 RBAC 不允许 list namespaces，侧栏会说明；Pod 等资源仍可看（如果允许） |
| Helm 分区说找不到 helm | 设置页 HELM 段填绝对路径，或把 helm 放进 `PATH` |
| 端口转发失败 | 本地端口被占用会明确报出来；Pod 未就绪/Service 没有就绪后端会分别说明 |
| 指标页空 | 没配 Prometheus 就是空的；配了还空看错误原文（超时/不可达会原样显示） |
| 应用没响应/崩溃过 | 看 `%LOCALAPPDATA%\Kubelens\logs` 里的 `crash-*.log` |
| 想从头开始 | 关掉应用，删除或改名 `%APPDATA%\Kubelens\config.json` |

## 给开发者

- 项目约定：[AGENTS.md](AGENTS.md)；架构与决策：[DESIGN.md](DESIGN.md)；界面事实来源：[docs/UI.md](docs/UI.md)；验收清单：[docs/ACCEPTANCE.md](docs/ACCEPTANCE.md)。
- 工具链用 mise：`mise install`；开发 `just dev`；校验 `just ci`（gofmt / go vet / mygo vet / 测试）；构建 `just build`。
- 真集群测试要显式开关：`KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealCluster -v`。
- 安装包验收：`pwsh -File tools\verify-install.ps1`（装到临时目录、核对 exe/dll/注册表/快捷方式、跑自检、再卸载）。


