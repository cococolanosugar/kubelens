# AGENTS.md — Kubelens 开发约定

本文件是给 AI Agent 和人类协作者的共同约定。**架构的唯一事实来源是 [DESIGN.md](DESIGN.md)**：想法与代码冲突时以设计文档为准；要改架构，先改设计文档并单独提交。

界面与功能范围的唯一事实来源是 **[docs/UI.md](docs/UI.md)**：布局、导航树、页面清单、P0/P1/P2 功能优先级、交互与验收清单都在那里。实现界面时先看它。

---

## 1. 这是什么项目

用 Go + mygo **原生 UI** 构建的 Kubernetes 管理客户端，对标 Lens / OpenLens。单进程，client-go 在进程内直连集群；Windows 产物是 `Kubelens.exe` + 运行期加载的 `ghostty-vt.dll`（终端用），安装包把两者一起装。

- **没有 webview，没有前端构建链，没有 IPC 层。** 不要引入 React / Vite / Node / `package.json`。
- 桌面框架是 mygo v0.10.0，只使用其原生 UI 一侧。

---

## 2. 技术栈与版本

| 组件 | 版本 | 由谁管理 |
|---|---|---|
| Go | **1.27.4** | `mise.toml` |
| mygo | **v0.10.0** | `go.mod`（`require` + `tool` 指令） |
| mygo CLI | 随 go.mod 的 `tool github.com/egoist/mygo/cmd/mygo` | 同上，**不要全局安装 mygo-cli** |
| just | 1.57.0 | `mise.toml` |
| helm | **3.16.4** | `mise.toml`（Helm 页用它；窗口运行时按「设置 → 找 PATH → 找 mise 安装目录」的顺序找） |
| make / sh | 系统提供（Windows 上 sh 来自 cygwin） | 操作系统 |
| client-go | 按需引入（`k8s.io/client-go`） | `go.mod` |

**不要在仓库里出现第二个版本来源。** 换 Go 版本 = 改 `mise.toml` + `go.mod` 的 `go` 指令，两处一起改。

---

## 3. 工具链规则

1. `mise.toml` 是版本唯一来源。新工具先加进 `[tools]`，再 `mise install`，不要手工装到 PATH。
2. 项目要 Go 1.27.4；全局 mise 配置里的 Go 版本更旧，**在仓库目录内工作**才会生效（`mise ls --current` 确认）。
3. `just` 和 `make` 是等价的，任选其一；CI 用 `make`（GNU make 到处都有）。
4. Windows 上 `sh.exe` 来自 cygwin，justfile/Makefile 的配方按 POSIX sh 写，**不要写 PowerShell 专有语法**。
5. 不要 `go install` 全局工具来解决依赖问题——加 `tool` 指令或走 mise。
6. 长会话里 PATH 可能固定着旧的 mise 安装（`go version` 显示 1.26.5）。这时用 `mise exec -- go ...`，或重开终端。`GOTOOLCHAIN=auto` 也会自动补到 1.27.x，只是多一次下载。

---

## 4. 常用命令

| 目的 | just | make |
|---|---|---|
| 列出任务 | `just` | `make` |
| 装工具链 | `just toolchain` | `make toolchain` |
| 首次初始化骨架 | `just bootstrap` | `make bootstrap` |
| 开发（热重启） | `just dev` | `make dev` |
| 直接运行 | `just run` | `make run` |
| 构建安装包（→ `build/`） | `just build` | `make build` |
| 环境自检 | `just doctor` | `make doctor` |
| 测试 | `just test` | `make test` |
| 静态检查 | `just vet` | `make vet` |
| 格式化 + 整理依赖 | `just fmt` | `make fmt` |
| 仅检查格式（CI） | `just fmt-check` | `make fmt-check` |
| 提交前全量 | `just ci` | `make ci` |
| 清理产物 | `just clean` | `make clean` |

**新仓库第一次进来：先 `just bootstrap`**（等价 `make bootstrap`），它会跑 `mygo init -template native .` 并把 module 改成 `github.com/xushc/kubelens`。之后 `just dev` / `just build` 才可用。

**安装包验收**（不在 `just ci` 里，它装机、改注册表、要真集群）：`pwsh -File tools\verify-install.ps1`。构建 → 静默装进临时目录（`/S /D=`，检测到本机已装就直接拒绝运行）→ 核对 exe/dll/Uninstall.exe/注册表/快捷方式 → 让装好的那份跑两个自检 → 静默卸载 → 核对全部删干净。两个自检也手跑得到：

```powershell
$env:KUBELENS_SELFTEST='ghostty'; $env:KUBELENS_SELFTEST_OUT="$env:TEMP\st.txt"; <安装目录>\Kubelens.exe
# 读 $env:TEMP\st.txt：ok 表示 exe 旁边的 libghostty-vt 能加载
$env:KUBELENS_SELFTEST='exec'   # 经 SPDY 在 kubelens-test/talker 的 app 容器里跑一条命令
# 可选 KUBELENS_SELFTEST_NAMESPACE / _POD / _CONTAINER 换目标
```

窗口化构建没有 stdout，所以自检把答案写进 `KUBELENS_SELFTEST_OUT`、用退出码表达成败；`KUBELENS_LOGS` 可把窗口日志目录指到别处（测试都靠它，别写用户真实目录）。

**签名与自动更新（1.9.0 起，DESIGN §11.1/§11.2）**

- `just build` 走 `tools/build-signed.ps1`：先确保证书（没有就生成），设 `MYGO_WINDOWS_CERTIFICATE_PASSWORD`（读 `build\signing\password.txt`），把 `C:\Program Files (x86)\Windows Kits\10\App Certification Kit` 前置到 `PATH`（这台机器没有标准 SDK 的 `bin\10.*\signtool.exe`，Kit 里那套可用），构建完核对 `Kubelens.exe` 与安装包的签名者指纹。
- 证书与密钥都在 `build\signing\`（`build/` 不进仓库，**永远不要提交或粘贴它们**）：`kubelens-codesign.pfx` + `password.txt` + `.cer`（同事导入受信任根）+ `thumbprint.txt`；`mygo-update.key` 是更新签名私钥，**丢了已安装客户端就永久收不到更新**。
- 只想看/重建证书：`just signing-cert`（`-Force` 会换证书，之后所有发行版都变成"另一个发布者"）。
- 更新源：`mygo.json` 的 `updates.url` 现在是占位 `https://updates.kubelens.invalid/kubelens`（mygo 要求 https）。本机验证时用 `KUBELENS_UPDATE_URL` 覆盖，`internal/shell` 的 `httpSource` 会把清单里指向别的 host 的归档 URL 重写成同一源下的文件名，所以为公网源构建的包能由本地目录供出。
- 本机链路：`just feed`（`go run ./tools/feedserver -dir build/feed -addr 127.0.0.1:18080`）→ 装旧版 → `KUBELENS_SELFTEST=update` + `KUBELENS_UPDATE_URL` → `KUBELENS_SELFTEST=version` 断言新版本。
- 全自动：`tools/verify-update.ps1 -Baseline <setup.exe> -BaselineVersion 1.8.0 -Feed http://127.0.0.1:18080/kubelens -TargetVersion 1.9.0`；加 `-ExpectFailure` 验「用错私钥签的更新被拒且版本不变」。它同样拒绝在本机已安装 kubelens 时运行。
- 新增自检模式：`KUBELENS_SELFTEST=version`（打印版本）与 `=update`（跑一遍检查→下载→安装）。答案文件里第一行是 `ok`/`failed: ...`，其后是检查自己打印的内容。
- `build/signing-wrong/` 与 `build/feed-wrong/` 只用于 `-ExpectFailure` 的负向用例（用第二把私钥签的 1.9.1），**永远不要用它发版**；正常发版只认 `build/signing/` 那把。

---

## 5. 目录与分层（硬性约束）

```
main.go                 入口：建窗口、启动数据面
internal/shell/         唯一允许 import mygo 根包的地方（窗口、菜单、托盘、对话框、主题）
internal/app/           根状态、路由、pages/ 各页面视图（用 ui 画界面）
internal/kube/          纯数据层：kubeconfig、informer 缓存池、日志/exec/port-forward/apply
internal/model/         纯数据结构（Row 等），无 UI 依赖
internal/store/         本地持久化（JSON 配置）：偏好、最近集群、热键栏、列设置、Prometheus 地址
docs/DESIGN.md          架构事实来源
```

规则：

- `internal/kube` 与 `internal/model` **不得** import `mygo` 或 `ui`。它们必须能在没有窗口的情况下单测。
- `internal/app` 用 `ui` 画视图，但只经 `internal/shell` 接触窗口级能力（`mygo.NewWindow`、菜单、托盘、对话框）。
- `internal/app/pages` 只读状态、触发动作；不做 IO、不建连接。
- 跨层传递用 `internal/model` 的结构体，不要互相引用内部类型。
- 需要新的 mygo 能力时，在 `internal/shell` 加一层封装，页面不直接调框架。

---

## 6. 编码规则

### 基本

- 一律 `gofmt`；提交前 `just ci` 必须通过。
- 错误返回，不 `panic`（`main` 启动失败除外）。错误信息要能定位：带资源种类/命名空间/名字。
- 所有阻塞操作带 `ctx`，由窗口关闭或页面切换取消。
- 用 `context.WithTimeout` 给外部调用兜底，别让 UI 线程等。

### 主线程与视图（最容易犯错的地方）

- `ui.View(fn)` 的 fn **在主线程每帧执行**。里面禁止：IO、锁竞争、排序/过滤大数据、创建持久对象、起 goroutine。
- 持久对象（router、`ui.ListState`、`editor.Buffer`、`terminal.Terminal`）放在应用状态里，**不能在 view 里 new**。`just vet`（`mygo vet`）会检查这个。
- 后台 goroutine 改状态必须：`win.Update(func(){ ... })`（要重绘）或 `mygo.RunOnMain` + `Invalidate`（只改值）。
- **本项目的做法**：后台只把结果送进 `State.results` 通道、并 `wake()` 请求一帧（`internal/shell` 把 wake 接到 `win.Invalidate`）；`View` 开头 `flush()` 排空通道和 informer 的 pending 行，**所有状态写入都发生在主线程的这一处**。没有任何互斥锁，也没有后台直接改 state。
- **informer / 日志 / port-forward 的事件必须进 pending 队列，由 flusher 每帧合并应用**（DESIGN §4.2）。严禁逐条 `Update`——集群抖动时会把 UI 打死。`kube.Connection.Take` 是这一层的实现：事件只置位，帧里取一次。

### 列表点击（M0 的坑，已修正）

- `ui.List`/`ui.Table` 会吃掉行上的 `OnClick`。**正确做法是行内容调 `RowClicked()` / `RowDoubleClicked()`**：它把点击留给列表（列表继续管选中和键盘），只把"点到了"报给行；`OnClick` 则会把点击抢走。
- **拖拽行有两条 v0.10.0 的坑**（v1.5 实测）：① `ListState.Reorder` 只在列表贴着窗口原点时正确，列表有偏移（比如侧栏底部的 Hotbar）落点坐标就算错——测试里同一张表放顶部能重排、放底部静默不触发；② `ui.List` 的行拿不到自己的 press，行上挂 `Drag` 不生效。要让一行可拖动重排就**别用 ui.List**：用 `ui.Column` 铺行，行元素自己 `.Drag(v)`，目标行用 `ui.Drop[T]` / `ui.DragOver[T]` 接收（包级泛型函数，不是方法）。不同来源的拖拽要用**各自的自定义类型**（如 `pinDrag`、`tabDragIndex`），引擎按值类型匹配 drop，否则标签拖到 Hotbar 上会被当成 pin。
- 行上还要响应键盘移动选中时，配合检测 `*Selected` 变化（`internal/app/view.go` 的 clusters 列表两种都接了）。

### 数据层

- 列表只存 `model.Row`（展示字段），完整对象不要长期持有。
- informer 按需启动 + LRU 回收 + 命名空间过滤（DESIGN §7.2）。
- 写操作用 server-side apply（`types.ApplyPatchType`，`fieldManager: kubelens`），不要全量 `Update`。

---

## 7. 测试

- **视图**：用 `ui.Tester` 无窗口渲染并断言（空态、有数据、错误态各一个）。
- **数据层**：`fake.Clientset` / `fake dynamic`，覆盖 informer 增量合并、LRU 回收、apply 的 dry-run 分支。
- 每个页面上线时至少带一个视图测试。
- 本地跑 `just test`；提交前 `just ci`。

### 真实集群（可选，不进 CI）

本机（Windows + Docker Desktop）有可用的单节点集群：`kubectl config current-context` = `docker-desktop`（v1.36.1，带 `zadig` 等业务命名空间）。**表格口径以 `kubectl` 的输出为准**，有真集群时优先用它验收，不要只靠 fake。

```sh
# 每种资源的表格 → build/cluster/<kind>.tsv；加 KUBELENS_SHOT 还会渲染每类一张截图
KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterDump -v
KUBELENS_CLUSTER=1 KUBELENS_CLUSTER_KIND=Services KUBELENS_SHOT=build/real.png mise exec -- go test ./internal/app -run TestRealClusterDump -v
# 活体：在临时命名空间建 Deployment → 扩到 3 → 删除，验证 watch 让表格自己跟着变
KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterFollowsChanges -v
# 活体：建两容器 Pod → 读 app 日志并跟随 → 切 sidecar → 试 previous（应被集群拒绝）
KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real-logs.png mise exec -- go test ./internal/app -run TestRealClusterLogs -v
# 活体：SPDY exec 进容器 → 读输出 → Resize → Close（不建窗口，失败能分清是集群还是界面）
KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterTerminal -v
# 活体 + 截图：真终端控件 + 真会话，窗口里能看到 shell 的回显
KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real-term.png mise exec -- go test ./internal/app -run TestRealClusterTerminalShot -v
# 活体 + 截图：真 port-forward，127.0.0.1 与 ::1 都穿过去取 HTTP 页面，再测端口占用与停止
KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real-pf.png mise exec -- go test ./internal/app -run TestRealClusterPortForward -v
# 活体 + 截图：建 Deployment → 面板扩到 2 → 重启（看 annotation）→ 删除（打名字确认）→ 表格自己变
KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real-act.png mise exec -- go test ./internal/app -run TestRealClusterActions -v
# 活体 + 截图：改真对象 YAML → dry run → diff → server-side apply（核对集群上的 label），再来一次被拒的编辑
KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real-apply.png mise exec -- go test ./internal/app -run TestRealClusterApply -v
# 活体 + 截图：模板对话框建 Namespace（集群级）与 Pod（带 namespace），dry run → diff → 写，表格跟着出现
KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real-create.png mise exec -- go test ./internal/app -run TestRealClusterCreate -v
# 活体 + 截图：装一个带 additionalPrinterColumns 的 CRD → 侧栏自动出现该 kind → 列与 kubectl 对齐 →
# 动态对象详情/YAML → dry run → apply（结束删掉 CRD 与命名空间）
KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real-crd.png mise exec -- go test ./internal/app -run TestRealClusterDiscovery -v
# 活体 + 截图：造一个拉不到镜像的 Pod 让 kubelet 写 Warning → 事件页按类型过滤（数量对 kubectl）→
# 双击该事件跳到它说的那个 Pod（命名空间与被选中的行都要对）
KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real-events.png mise exec -- go test ./internal/app -run TestRealClusterEvents -v
# 活体 + 截图：Docker 起真 Prometheus（扫自己 + recording rule 造出 Pod 两容器/网络/Node/allocatable）→
# 详情面板 Metrics 页与集群指标页经 HTTP 取 range query → 画曲线、requests/limits 参考线、切窗口、
# 集群 Top Pod / 节点榜、不可达地址的错误页（本机集群没有 kubelet 指标，这就是「指标图有数据」的验收方式；
# 没有 Docker 会自动 skip）。整轮约 66 s（其中 60 s 等 recording rule 攒够采样点）
KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/deep mise exec -- go test ./internal/app -run TestRealClusterMetricsWindows -v
# 活体 + 截图：真 helm 在自建命名空间装本地 chart → 表格 revision 1 → 面板读到 values → 坏 values 的 dry run 被拒
# （显示 helm 原话）→ 好 values 的 dry run 渲染出 ConfigMap → 写（集群里变绿、revision 2）→ history →
# 回滚到 1（revision 3、变蓝）→ 打错名字不放行 → 打对卸载 → 表格与 helm list 都空。只碰自己装的 release
KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real-helm.png mise exec -- go test ./internal/app -run TestRealClusterHelm -v
# 活体 + 截图：自己造一个 chart 仓库（两版本，进程内 httptest 提供）→ Repos 页加入（隔离的 HELM_REPOSITORY_CONFIG，
# 不碰本机 helm）→ 搜索到两版本 → Install 页装 0.1.0（dry run 渲染绿色 ConfigMap，集群里真绿）→
# 用仓库版本升到 0.2.0（revision 2）→ 卸载 → 删仓库 → helm repo list 空
KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real-helm-repo.png mise exec -- go test ./internal/app -run TestRealClusterHelmRepo -v
# 活体 + 截图：建一个带 selector 的 Service（targetPort 用名字）→ 经它转发的 127.0.0.1 与 ::1 都取到 Pod 的页面 →
# 停止后端口不再应答 → 一个没有后端的 Service 说出「no pod matches its selector」
KUBELENS_CLUSTER=1 KUBELENS_SHOT=build/real-svc.png mise exec -- go test ./internal/app -run TestRealClusterServiceForward -v
# 活体：对 desktop-control-plane cordon → 表格变成 Ready,SchedulingDisabled → 再 uncordon 回来（cleanup 兜底，
# 中途失败也会把节点恢复成可调度）
KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterCordon -v
# 活体：attach 到 talker 的 app 容器读它写的内容 → Detach（Close）→ 容器仍 Running 且日志继续增长
KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealClusterAttach -v
```

- 指标页的 Prometheus 地址存 `%APPDATA%\Kubelens\config.json` 的 `prometheusUrl`；调试时也可以 `KUBELENS_PROMETHEUS=http://127.0.0.1:9090` 覆盖一次运行。
- 终端测试要先有 libghostty-vt：`go tool mygo build` 会把它下载到 `build/windows-amd64/ghostty-vt.dll`，测试时 `MYGO_GHOSTTY_VT` 指过去即可（`go test` 的临时目录里没有它，不会自己去下载）。

- 三个测试都只在 `KUBELENS_CLUSTER` 非空时跑，平时 `just ci` 不需要集群。- `TestRealClusterFollowsChanges` **会真的写集群**（建 `kubelens-e2e-<n>` 命名空间、2 副本 Deployment、扩缩容、删除，最后删命名空间）。`TestRealClusterLogs` 与两个终端测试共用 `startTalker`：建 `kubelens-talker-<n>` 命名空间和两容器 Pod（busybox，两个容器都能 exec 出 `sh`），测完删掉。运行前确认当前 context 是测试集群。
- 本机另有一个常驻的 `kubelens-test` 命名空间和 `talker` Pod（app + sidecar，每秒各写一行），给终端/多容器联调用，不是测试依赖，删了不影响 CI。
- 导出的 TSV 拿来和 `kubectl get <res> -A` 逐格对照；发现口径差异（例如 NodePort 要写成 `80:30080/TCP`）先修代码再更新这里。
- 桌面截屏在本机是全黑的，看界面只能靠 `KUBELENS_SHOT` + `ui.Render`。

---

## 8. Git 规范

- Conventional Commits：`feat:` `fix:` `docs:` `refactor:` `test:` `chore:`。
- 一个提交只做一件事；架构变更必须同时更新 `DESIGN.md`。
- 提交信息中英不限，但同一个仓库保持一致。
- **不要提交**：`build/`、`.mygo/`、`*.syso`、`kubeconfig`、任何 token/证书、个人 IDE 配置。

---

## 9. 安全

- 凭据（token、client 证书、exec 插件凭据）只存在于内存的 `rest.Config`，**不写日志、不进错误提示、不落盘**。
- 本地 JSON 配置（`%APPDATA%\Kubelens\config.json`）只存非敏感偏好：最近集群与命名空间、热键栏、列设置、Prometheus 地址。**不用 SQLite**（见 DESIGN §9 第 2 条），也不存任何凭据。
- 容器终端命令用**参数数组**传给 `kubectl`，不拼 shell 字符串；ns/pod 名先做合法性校验。
- 写操作（apply/delete/scale/restart）记本地操作日志：谁、何时、哪个对象、fieldManager。
- Secret 详情默认只列 key，值需显式展开。

---

## 10. 框架资料（改 mygo 用法前必读）

- 源码与文档：`D:\work\github\mygo\docs\`
  - 原生 UI 总览 `docs/ui/README.md`
  - 视图与主线程 `docs/ui/views.md`（`Window.Update` / `RunOnMain`）
  - 表格 `docs/ui/table.md`｜编辑器 `docs/ui/code-editor.md`｜Diff `docs/ui/diff-viewer.md`｜图表 `docs/ui/chart.md`｜标签页 `docs/ui/tabs.md`
  - 终端插件 `docs/plugins/terminal.md`
  - 性能基准 `docs/ui/performance.md`
- `bootstrap` 会生成 `.agents/skills/`（`mygo-maintenance`、`mygo-native-modules`），涉及框架内部或原生模块时先读。

---

## 11. 升级 mygo 的流程

1. 改 `go.mod` 里的 mygo 版本（必要时同步 `mise.toml` 的 Go 版本）。
2. **只改 `internal/shell`**——页面层不应感知框架版本。
3. 跑 `just ci`，再手工验收三项：表格滚动、YAML 编辑器光标/折叠、终端输入。
4. 在 `DESIGN.md` §3 和本文件 §2 记录新版本，单独提交。

---

## 12. 当前状态

- 架构：v0.2 native-first（commit `6a45ce7`）；界面与功能范围见 `docs/UI.md`。
- **M0 已完成**：mygo 原生骨架 + 三个包——`internal/shell`（唯一接触 mygo 的一层）、`internal/kube`（kubeconfig 读取，可注入脚本测试）、`internal/app`（根状态、上下文列表、占位 Pod 表格、状态栏）。`just test`、`just vet`、`just fmt-check` 全过；`go tool mygo build` 产出 `Kubelens.exe` 14.7 MB 与安装包 4.7 MB。
- **M1a 已完成（真实数据）**：
  - `internal/kube/connection.go`：`Connect` 用 kubeconfig 建 client，读命名空间，按命名空间起 pod informer；`Take()` 把一帧里积压的事件合成一次重建；`podListWatch` 显式关闭 client-go 0.37 默认开启的 watch-list 协议（老集群不认识它），走 list+watch。
  - `internal/kube/pods.go`：`podSource`（事件只置位）+ kubectl 口径的行（Ready/Restarts/Status 优先取 waiting reason/Age 用 `duration.HumanDuration`）。
  - `internal/app`：后台拨号 + `flush()` 主线程合并；命名空间下拉、名称过滤、点表头排序、连接中/失败/未同步/空态四类空态；状态栏 live/reconnecting 语义。
  - 连接语义：命名空间列表 403/401 → 仍然连上（走全命名空间）并解释原因；连不上（connection refused/TLS/超时 8s）→ 显示 "Could not reach"，带重试按钮。
- **测试**：`internal/app/live_test.go` 起一个假 API server，把 `kubeconfig 文件 → client-go HTTP → informer → 行 → 表格` 整条链真跑一遍（离线、无需集群）；`KUBELENS_SHOT=<file.png>` 时把窗口渲染成 PNG（`ui.Render`），不用显示器也能看界面。
- 交互约定：列表行的点击用 `RowClicked()` / `RowDoubleClicked()`（见 §6）。
- **M1b 已完成（详情 / Hotbar / 列设置）**：
  - 详情抽屉：双击或 Enter 打开（单选只选行，按 `docs/UI.md` §7），`Esc` 或 `×` 关闭；`Overview` 显示节点/IP/QoS/ServiceAccount/容器/条件/标签，`YAML` 用 `ui/editor` 只读渲染（`apiVersion`/`kind` 由我们补，typed client 不带）；对象变化时原地刷新。
  - Hotbar：每个集群一份 pin（kind + 命名空间），`+` 固定当前命名空间，`×` 取消，点 pin 切换命名空间过滤。**已持久化**（`internal/store`，M3d）。
  - 列设置：`Columns` 菜单按列勾选，Name 不可隐藏；隐藏当前排序列时排序回落到 Name。**已持久化**，按 kind 记忆。
  - 默认窗口从 1280×800 调到 **1440×900**：开抽屉时 380 宽的面板 + 表格才都放得下。
- **框架版本注意**：仓库锁 mygo **v0.10.0**（`go.mod`），而 `D:\work\github\mygo` 的源码比这个 tag 新（有 `SplitSecond`、`ui.Split(...).SplitSecond()` 等）。写代码时**以 v0.10.0 实际编译结果为准**，不要照抄本地源码的文档；例如可分栏宽度目前只能给固定宽度，抽屉做不了拖拽（升级 mygo 后再做）。
- **M1c 已完成（10 种资源）**：`internal/kube/kinds.go` 是一张 kind 表——每种资源声明 `Object`（informer 解码用）、`Watch`（typed client 的 list/watch）、`Row`（表格行）和 `Detail`（面板）；`internal/app` 的侧栏 Catalog 按 `Workloads / Network / Cluster` 分组渲染，切 kind 即切 watch。
  - 已接：Pods、Deployments、StatefulSets、DaemonSets、Jobs、CronJobs、Services、Ingresses、Nodes（cluster-scoped，无命名空间过滤）、Events（按最后发生时间排序）。
  - 列定义在 `internal/app/state.go` 的 `columnsByKind`，每种资源一套；列设置按 kind 分别记忆（仍在内存里）。
  - 详情面板是通用的：`model.Detail` = 头部（kind/状态/年龄）+ `Fields`（每种资源自己给的标签值）+ 容器/条件（Pod 专有）+ 标签 + YAML。
  - 排序是通用的：数字、"ready/total" 比例按数值排，`age`/`lastseen` 按创建（事件是最后发生）时间排，其余按文本。
- **M2 已完成**：日志 Dock（多容器 / previous / 过滤 / 暂停 / 10 万行环形缓冲）、内嵌终端（libghostty-vt + `remotecommand` SPDY + resize）、port-forward 会话、删除 / 扩缩容 / 滚动重启（都带确认）、YAML 编辑 → dry run → `editor.DiffView` → server-side apply、9 种新建模板。细节见 DESIGN §8 与 §12。
- **M3a 已完成（通用资源）**：`internal/kube/dynamic.go` —— discovery + dynamic client 把 **CRD 定义的资源**接进侧栏，一个 API group 一个分区；列取 `additionalPrinterColumns`（JSONPath 支持下标与等值过滤，`priority>0` 默认隐藏、可经 `Columns` 打开，无声明时退化为 Name/Age）；行、详情、YAML、apply、delete 全走 unstructured。只有 CRD 定义的资源会加进来（Secret 排除，见 DESIGN §9）。
  - discovery 在**拨号 goroutine 里同步做完**，第一帧就有完整目录；启动后一次 `debug.FreeOSMemory()`。这两条是内存纪律，见 DESIGN §10，别改回去。
  - 侧栏目录现在整体在 `ui.Scroll` 里，装多少 CRD 都不会把 Hotbar 顶掉。
- **M3b 已完成（informer 缓存池）**：`internal/kube/pool.go` —— 键 `(kind, namespace)`，默认同时保留 **6** 个 watch，超出淘汰最久未用的（真的 stop + 丢对象和行），窗口正在看的不淘汰；切回去靠缓存的行一帧出数据，`fresh` 标记保证不会白屏等 list。非当前 watch 的事件只更新自己的缓存，不发 `Invalidate`（`active` 原子标记）。
- **v1.1 Helm 已完成**（DESIGN §8.10）：`internal/helm` 跑 `helm` 命令行（`list` / `get values` / `history` / `upgrade --dry-run=server` / `rollback` / `uninstall`），透传 `--kube-context` 与 `-n`/`--all-namespaces`，`-o json` 解析；`internal/app/helm.go` 是 Helm 标签（不是 watch：切过来/Refresh/改完之后各读一次）、详情面板的 values、Upgrade 页（chart + values 编辑器 → 检查 → 写）、History/Rollback 页、Uninstall 确认（要打名字）。
  - 找 helm：设置里的路径 → `KUBELENS_HELM` → PATH → mise 安装目录（从桌面起的窗口看不到 mise shims，这是实测的坑）；`.cmd/.bat` 走 `cmd.exe /c`。
  - `helm upgrade` **必须给 chart**（release 不记录 chart 来源），所以 Upgrade 页有 chart 输入框，也可以用页面上的仓库选择器（`repo/chart` + `--version`）。chart 仓库与从仓库新建 release 在 v1.2 已做（Repos 页 / Install 页）。
  - 表格行来自 helm 的缓存而不是 watch：`flush` 在 Helm 标签里不取 `src.Take()`，否则会把上一个 kind 的行写进 Helm 表。
- **M4c 已完成（崩溃日志 / 安装验证 / 视图测试）**：见 §4 的自检命令与下方实测。  - `internal/crashlog`：`kubelens.log` 记窗口显示过的错误（按 1 MB 轮转、留 3 份），`crash-<时间>.log` 记每次绘制失败（版本/时间/步骤/panic/全 goroutine 栈）。目录 = mygo 的 `PathLogs`，`KUBELENS_LOGS` 可覆盖。
  - `State.View` 包了 recover：失败不杀窗口，改画崩溃页（报告路径、复制、打开日志目录、`Draw again`，连续 5 次后不再提供）。窗口里说过的错误（连接、命名空间 403、apply 被拒、日志流断、exec 出错、转发失败、Prometheus 不可达）同时写日志——**只记错误事件，不要逐行日志**。
  - 安装包实测：`tools/verify-install.ps1` 15 项全过（装到临时目录、核对 exe/dll/Uninstall/注册表/快捷方式、装好的那份跑 `ghostty` 与 `exec` 两个自检、静默卸载后核对全部清除）。
  - 视图测试：app 覆盖率 81.7%，没有低于 60% 的函数；本轮补了崩溃页/日志/selftest 的测试。Dock、终端、转发、删除确认、菜单分发原本就有测试，不要重复造。
- 下一步（M4 收尾）：托盘图标是否真出现在 Windows 通知区需要人肉瞄一眼（本机桌面截屏全黑，只能验到「关窗后进程活着、窗口不可见」）；自动更新与代码签名依赖发布渠道，等用户决定；其余 M4 项（引导、设置页、右键菜单、压测、崩溃日志、安装验证）已完成。
- **M3 已完成（通用化）**：M3a CRD 通用表 + `additionalPrinterColumns`；M3b informer 缓存池（6 槽 LRU）；M3c 多标签页 / 托盘 / 快捷键 / 关窗进托盘；M3d 本地偏好（`internal/store`）、事件页（类型/原因过滤 + 跳到对象）、指标图（`internal/metrics` 直连 Prometheus HTTP API + `ui/chart`）。
  - `internal/store`：`%APPDATA%\Kubelens\config.json`，异步原子写、塌缩快照、坏文件改名留证；**不用 SQLite**（DESIGN §9 第 2 条）。
  - 事件页：行的 `objectkind/objectapi/objectname/objectnamespace` 供跳转；kind 不在目录里（如 ReplicaSet）就打开事件本身并说明；等对象最多 5 秒。
  - 指标：Pod / Node 的对象页（CPU、内存、网络；Pod 图另有 requests/limits 虚线，读自 Pod spec）+ 侧栏 CLUSTER 下的 Cluster metrics 页（用量 vs allocatable、Top Pod、节点榜）。窗口 15m/1h/6h/24h 存 `metricsWindow`，步长与刷新间隔随窗口走（15m→15s/30s、1h→1m/1m、6h→5m/2m、24h→15m/5m）；面板可见时才问，关了就不问；空数据按面板说具体话、不画 0 线；参考线超过用量 20 倍时只写图例不进纵轴；地址 `prometheusUrl` 或 `KUBELENS_PROMETHEUS`。
- **实测**（M4a 后，2026-11-26）：
  - 包体：`go tool mygo build` → `Kubelens.exe` **39,075,840 B（37.3 MiB）** + 安装包 **10,165,580 B（9.7 MiB）** + `ghostty-vt.dll` 2.1 MiB。`mygo build` 已带 `-s -w -trimpath`（未裁剪的构建 55.1 MB）。到不了 <30 MB 的原因见 DESIGN §10.2：`k8s.io/api` 符号 7.32 MB，而我们只用到 core/apps/batch/networking/autoscaling 共 2.88 MB。**v1.1 试过分组 typed client，只省 0.7 MiB 且所有 API 组仍在**——client-go 的每个生成 client 自己 import `kubernetes/scheme`，那会把每个组都注册进来；已回退，别再试这条路。
  - 内存：**口径见 DESIGN §10.1d，不要把工作集当硬指标**。Go 堆（代码能控的那部分）用 `KUBELENS_CLUSTER=1 KUBELENS_MEMORY=1 mise exec -- go test ./internal/app -run TestMemoryBreakdown -v` 量，预算 **≤ 10 MiB**（2026-11-27 现测 7.65 MiB，其中 4 万行日志环占 4.64）；工作集用 `pwsh -NoProfile -File tools\measure-memory.ps1`（同一构建、可见窗口、15 秒采样、三次），只做同环境对比：2026-11-27 在 display 1707x1067 / GPU `GameViewer Virtual Display Adapter` 上测 119.6–119.9 MB，而 v1.11 同一份代码记 97.8 MB、v1.11.1 记 106.1–106.8 MB——差异来自显示与 GPU 合成路径，不是代码。历史数字（M4a 连集群 95.5 MB、无集群 90.9 MB、`GOGC=50/20` 无效、后备缓冲 19.8 MB 固有）只作参考，别拿它们当门槛。
  - 1 万行（离线，`ui.Tester`）：首帧 19–20 ms、排序 1.1–5.9 ms、逐键过滤平均 1.2 ms、滚动 1000 帧 p50 4.0 ms / 最差 11.4 ms / 超过 16 ms 的帧 0。行内存 **212 B/行**（v1.1 前 465 B，单元格按 `model.Schema` 排成 `[]string`；表格 + 一帧 867 B/行，其中 518 B 是帧缓冲）。真集群：watch→表格 5–6 ms，200 个 Pod 同时出现时单帧 flush 最慢 2.2 ms。
  - 行内存的测量要分两个测试：`TestTenThousandRowBytes`（只建行）与 `TestTenThousandCosts`（首帧/排序/过滤/滚动）。把前者塞进后者会改掉后面帧的堆布局，滚动最差帧会被抬到 17 ms——那是测量自己的分配历史，不是代码。`KUBELENS_PERF=1 go test ./internal/app -run 'TestTenThousand' -v`。
  - 测试入口：`KUBELENS_PERF=1 go test ./internal/app -run TestTenThousandCosts -v`、`KUBELENS_PERF_OUT=build/perf` 可落盘；`KUBELENS_CLUSTER=1 go test ./internal/app -run TestRealClusterWatchLatency -v`（会在临时命名空间建 200 个 Pod，跑完删掉）。
- **实测**（M4c 后，2026-11-26）：真窗口连 `docker-desktop`，8 秒后工作集 **95.6–96.1 MB**（三次），与 M4a 的 95.5 MB 一致；冷启动的第一次曾测得 99.7 MB，复测没有复现（记在这里，免得下次误判成回归）。`just ci` 全绿（含新包 `internal/crashlog`）；`KUBELENS_CLUSTER=1` 真集群套件 141 秒全过；安装验证 15/15。
- **测试不碰你本机的设置**：`internal/app/main_test.go` 的 `TestMain` 把 `KUBELENS_CONFIG` 指到临时目录，`realClusterSkip` 给每个真集群测试一份自己的配置；`store.Path()` 认这个环境变量（也可用来跑一个独立 profile）。别在测试里直接写 `%APPDATA%`。
- **实测**（v1.2 后，2026-11-26，DESIGN §7.7 / §10.3）：
  - 1000 个 Pod（假 API server，真的 client-go HTTP + informer + 表格）：连接+list+synced **21.4 ms**、首帧 **17.2 ms**、管线内存 **3512 B/Pod**（其中行 212 B，其余是 informer 里的对象）、画第一帧新增 4789 KiB 帧缓冲；1000 行排序 ≤0.5 ms、逐键过滤平均 0.4 ms；突发 1000 个 ADDED 用 10 帧消化完，最坏单帧 **2.51 ms**。入口：`KUBELENS_PERF=1 go test ./internal/app -run TestThousandPodsCosts -v`。
  - 10 个 context（真集群，同一个后端十个名字）：每次切换 **81–104 ms**，走完 goroutine **14→14**、堆 2820→2893 KiB，单 context 看 8 种资源后 watch 池仍是 6；切回来会重新拨号（没有跨 context 缓存）。入口：`KUBELENS_CLUSTER=1 go test ./internal/app -run TestRealClusterTenContexts -v`。
  - **别在连接自己的 `http.Transport` 上开 `ForceAttemptHTTP2`**：h2 下取消 watch 只结束一条 stream，`CloseIdleConnections` 会留下整条连接——十个 context 走完多 8 个 socket、6 个 goroutine，五秒不回落。client-go 默认的 HTTP/1.1 取消 watch 就关连接，切 context 时 socket 真的还回去。这条用 `internal/kube/connection_idle_test.go` 的计数服务器盯着。
  - 连接自建 transport 而不是用 client-go 的 `transport.New`（它按 TLS 配置缓存、没有上限）：每个连接一个池，`Close` 关 idle 连接，十个集群就是十个可回收的池。
- **v1.0.0 交付（2026-11-26）**：`mygo.json` 版本 0.1.0 → **1.0.0**。逐项验收证据在 `docs/ACCEPTANCE.md`（✅ 真集群 / ⚠️ 模拟数据 / ❌ 未验 三档），用户文档在 `README.md`（安装、首次启动、功能地图、快捷键、配置字段、日志位置、已知限制、故障排查）。
  - 最终验收实测：离线 `go test ./...` **296 通过 / 33 跳过 / 0 失败**；`KUBELENS_CLUSTER=1` 真集群 **25 通过 / 3 跳过（截图门控）/ 0 失败，168.6 s**；`just fmt-check vet` exit 0。
  - 构建 20.5 s：`Kubelens.exe` 38,762,496 B、`kubelens-setup-1.0.0-amd64.exe` 10,133,256 B、`ghostty-vt.dll` 2,173,952 B；SHA-256 写在 ACCEPTANCE §1.1。安装验证 15/15。真窗口连集群工作集 **96.2 MB**（6/10/15 秒）。
  - 仍然要人拍板的三件：代码签名（要证书）、自动更新（要发布渠道）、macOS/Linux 打包。托盘图标是否真出现在通知区仍需人眼看一次。
- 本机 `~/.kube/config` 里只有 `docker-desktop`（127.0.0.1:52327，Docker Desktop 没起时连不上），联调时注意；不要提交。


- **分屏用 `ui.SplitPercent`，但三件事要自己补**（v1.6 实测）：① 它一直存在（另有 `Split`、`SplitVertical`、`SplitVerticalPercent`、`SplitReset`、`SplitSecond`）；当初 M1 卡的是 `SplitSecond`，不是 `Split`。② 挂在 `ui.Row` 里时必须显式 `.Grow(1).FillHeight()`，否则它按内容高度居中、窗口上方留一大块空白。③ pane 里的表格列宽是固定值，两个半宽的 pane 会把 `Split` 撑出窗口（实测两 pane 各 738 DIP、分隔条跑到 979、右 pane 被裁）：分屏时把列宽按比例缩、过滤条换紧凑版，别指望布局自己收。

- **普通行不认 `RowClicked`**（v1.7 实测）：`RowClicked` 只对 `ui.List` / `ui.Table` 的行说话（它的注释写着"while a row of a List or a Table builds"）。Dock 那种自己铺出来的 `ui.Row` 用 `RowClicked` 永远收不到点击，要改用 `row.Clicked()`；行里的子控件（比如 `×`）先拿到点击，不会被行再抢一次。
- **分屏 pane 的可用宽度要自己算**（v1.7）：`c.Size()` 给的是整窗内容宽，不是 pane 的。`ui.SplitPercent` 的 pane 宽 ≈ `(窗口宽 − 侧栏 240 − 两条分隔线) × 比例`，详情面板打开再减抽屉宽。按这个预算选列（`internal/app` 的 `noteTableWidth` / `columnBudget` / `fitColumns`），别再把列宽乘个系数糊过去——半窗宽下那样做表头会碎、最后一列会出界。
- **`ui.Table` 里只要有一列没有 `Width`，整张表就按 flex 布局**（v1.8 实测）：那一列（通常是 Name，`Grow(1)`）会抢走剩余宽度，把末尾的列顶到表格外——窄窗 900 DIP 时 `Restarts` 被切一半、`Age` 完全看不见，而按宽度算的预算明明还有余。**有预算时给每一列都定死宽度**（名字列拿「预算 − 其它列」），表格才按条带布局、最后一列才落在预算内。另外 `ui.Table` 不会替你留出滚动条与窗口边缘的位置：容器右边要留 `tableColumnChrome(12) + tableEdgeInset(10)`，否则最后一个值贴着窗口边、读起来像被截断。
- **单 pane 也要算列预算**（v1.8）：窗口被拖窄和分屏半宽是同一件事，`columnBudget` 不要再用 `if !s.split` 直接返回 0——那样只有分屏时才收列，单 pane 窄窗照样溢出。

- **`ui.Table` 的行高与行角可调，表头样式不可调**（v1.11 实测）：`ListState.RowHeight`（>0 时每行固定为该高度，表头仍用主题高度）与 `ListState.RoundRows`（按主题圆角画选中/悬停行）是公开 API，所以行高能加、圆角能做；但表头的字号与颜色**没有**公开入口——`ListState.HeaderCell` 只是「在标题与排序箭头之后追加内容」，改不了标题本身。要更小的表头字只能改主题或等上游 API，别自己画假表头。
- **表格的宽度余量要自己分**（v1.11）：`fitColumns` 只决定「哪些列留下」，留下的列各自拿到多少宽度得再算一遍（`spreadColumns`）——名字列先长、其余列分剩下的、剩下的回给名字列。只把名字列设成 `Width: 0` 会让它吞掉全部余量，看起来像最后一列之后还有一大片空。
