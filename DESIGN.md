# Kubelens 设计文档

> 一个用 Go + mygo **原生 UI** 构建的跨平台 Kubernetes 管理客户端，目标体验对标 Lens / OpenLens。
>
> 版本：**v0.2（native-first 修订）** · 2026-11-25
>
> 修订说明：v0.1 曾采用「系统 webview + React + 类型化 IPC」方案。核实 mygo 原生 UI 的真实能力后改为纯原生 UI，理由与代价见 §3.3。

---

## 1. 一句话概括

**单个 Go 进程：client-go 在进程内直连集群，mygo 原生 UI 由 GPU 绘制，没有 webview、没有 IPC 边界、没有前端构建链，产物是一个几十 MB 的桌面应用（Windows：37 MB exe + 2.1 MB 终端原生库）。**

---

## 2. 目标与非目标

### 2.1 目标（v1）

| 能力 | 说明 |
|---|---|
| 多集群 | 自动读取 kubeconfig（含 `KUBECONFIG` 多文件合并），列出 context 并切换 |
| 资源浏览 | 核心工作负载（Pod / Deployment / StatefulSet / DaemonSet / Job / CronJob / Service / Ingress / ConfigMap / Secret 元数据 / Node / Event），实时 watch 更新 |
| 资源详情 | 概要、YAML、事件、容器状态、关联对象 |
| 写操作 | 删除、扩缩容、滚动重启、回滚到某个 revision、暂停/恢复滚动更新、YAML 编辑后 apply（带 dry-run diff 预览） |
| 日志 | 实时 tail，多容器、关键字过滤、暂停 |
| 容器终端 | 内嵌 Pod shell（Ghostty 终端视图） |
| Port-forward | 建立/停止端口转发，展示本地地址 |
| 通用资源 | discovery + dynamic client 浏览任意 CRD，列由 `additionalPrinterColumns` 驱动 |
| 桌面体验 | 系统托盘、原生菜单与快捷键、深色模式跟随系统、自动更新、视图可测试 |

### 2.2 非目标（v1）

- Lens 扩展生态（npm 扩展包 / `@k8slens/extensions` API）——见 §13 风险 5
- Helm 图形化管理（v1 不做；**v1.1 已用 `helm` CLI 做完**，见 §8.10，不嵌 SDK）
- 集群创建、节点运维
- 多用户协作、审计后端
- 移动端（mygo 支持，但不是本项目重点）

---

## 3. 技术选型

### 3.1 框架

**mygo v0.10.0**（MIT，2026-11-17 发布，6.8k star）——Go 桌面应用框架，纯 Go 无 cgo，原生 UI 用 Metal / Direct3D 11 / OpenGL 绘制，也可选系统 webview 承载网页。

本项目**只用原生 UI 一侧**。

### 3.2 本机已验证（2026-11-25）

| 项 | 结果 |
|---|---|
| 源码 | `D:\work\github\mygo`（--depth 1，3150 文件 / 44.9 MB） |
| 编译验证 | `go build ./examples/counter-native` ✅ 55 秒产出 **16 MB** 单文件 |
| Go 工具链 | 本机 1.26.5，`GOTOOLCHAIN=auto` 自动拉 1.27.3（`GOPROXY=goproxy.cn`）✅ |
| 原生 UI 后端 | Windows 走 Direct3D 11，**不需要 WebView2** ✅ |
| 关键控件 | `ui.Table`（虚拟行）、`ui/editor`（含 YAML/JSON 语言定义）、`ui/editor.DiffView`、`ui/chart`、`ui/tabs`、`ui/markdown`、终端插件 ✅ |
| 实测基准 | 百万行列表稳态帧 **14.5 µs / 0 次分配**（官方基准，M5、Go 1.27.1） |
| 集群工具 | `kubectl` 已装、`~/.kube/config` 存在、Docker 29.9.2 ✅ |

### 3.3 决策记录：为什么从 webview 改为原生

v0.1 的判断建立在错误假设上：以为原生 UI 缺代码编辑器、diff、图表、终端，所以必须上 React。核实后这些都存在，于是重新权衡：

| 维度 | webview + React | **原生 UI** |
|---|---|---|
| 大列表数据路径 | informer → Go 结构体 → JSON → 前端反序列化 → 虚拟表格 | **informer → Go 结构体 → 表格直接渲染** |
| 内存/启动 | webview 进程常驻，百 MB 级 | **无 webview，秒开** |
| 编辑器 / diff / 图表 / 终端 | 各自引 JS 库（Monaco / xterm / ECharts…） | **框架内置，风格统一** |
| 迭代速度 | Vite HMR、DevTools、CSS 快 | 编译后 `mygo dev` 热重启 |
| 生态 | 海量前端库可搭 | 只有框架自带（+ Go 生态） |
| 招聘/上手 | 前端人好找 | 需学一套自研 Go UI API |
| 依赖 | 需 WebView2 Runtime | **零额外运行时** |

**决定性理由是第 1 行和第 2 行**：Kubernetes 管理界面是数据密集 + 文本密集的，web 方案每帧都要为大列表付"序列化 + 反序列化 + 重建"的税，而这正是 Lens 卡的根因之一。原生把这条链路砍到只剩"Go 结构体 → 渲染可视行"。

**代价要认**：

- `ui` 包是 0.x，文档与基准扎实，但真实项目验证少于 "webview + React"
- 自研 Go UI API 有学习曲线，没有 React 经验可迁移
- 拖拽分栏、列宽调整这类复杂交互需要自己实现（框架提供 drag-and-drop、context-menu 等原语）
- 逃生通道：`ui` 支持在原生窗口里嵌 WebView（web 页在菜单/对话框之下），将来真要嵌 HTML 内容不必推翻架构

### 3.4 版本锁定

- mygo 锁 **v0.10.0**，不跟主分支；0.x 阶段 minor 会破坏 API
- 所有 mygo 调用收敛到 `internal/shell` 适配层（§5），升级只改一处
- `mygo.json` 里固定应用元信息；`go.mod` 写 `go 1.27.3`，CI 与本地一致

---

## 4. 总体架构

```
┌───────────────────────────────────────────────────────────────┐
│                      单个 Go 进程                              │
│                                                               │
│  主线程（UI）                       后台 goroutine              │
│  ┌──────────────────────┐         ┌─────────────────────────┐ │
│  │ view(app) → 元素树    │         │ internal/kube           │ │
│  │  - ui.Table          │◄────────│  client-go clientset    │ │
│  │  - ui/editor         │ Window  │  informers（缓存池）      │ │
│  │  - ui/chart          │ .Update │  discovery / dynamic     │ │
│  │  - terminal.View     │ (主线程) │  remotecommand / forward │ │
│  └──────────────────────┘         └─────────────────────────┘ │
│         ▲                                    │                 │
│         │ 帧（输入 / 状态变化 / 动画）          │ watch 事件       │
│         └────────── 更新合并队列 ◄─────────────┘                 │
│                                                               │
│  数据面与 UI 在同一进程：没有序列化、没有 IPC、没有第二个语言       │
└───────────────────────────────────────────────────────────────┘
                                  │ HTTPS（client-go）
                                  ▼
                          Kubernetes API Server
```

### 4.1 主线程纪律（最重要的一条）

- `ui.View(fn)` 的 fn **在主线程**执行，每帧从状态重建界面。
- 后台 goroutine（informer 回调、日志流、port-forward）**绝不直接改视图状态**。
- 变化统一走 `win.Update(func(){ ... })`：在主线程执行函数并重绘一帧。
- 只是状态微调、不必立刻重绘时，用 `mygo.RunOnMain` 改值 + `Invalidate` 标记，合并到下一帧。

### 4.2 更新合并（关键性能设计）

`Window.Update` **每次调用都会重建视图**。informer 在集群抖动时会每秒推上百个事件，逐条 Update 会直接打死 UI。所以：

```
informer 回调（goroutine）
      │ 只做一件事：把变更追加进 model 的 pending 队列（加锁，O(1)）
      ▼
   pending 队列
      │
      ▼
 flusher goroutine（每 16–33 ms，或队列超过阈值时提前触发）
      │ 一次 Update：drain 整个队列 → 应用 → 重建一帧
      ▼
    一帧绘制
```

**规则**：每个资源视图（列表/详情）持有自己的 pending 队列；一个 flusher 服务该视图的窗口；视图销毁时停止 flusher 并释放 informer 订阅。

---

## 5. 目录结构

纯 Go 项目（`mygo init -template native` 生成的骨架 + 我们的分层）：

```
kubelens/
├── main.go                    # 入口：读配置、建窗口、启动数据面
├── mygo.json                  # 应用元信息（native 项目用 JSON，无需 JS 运行时）
├── go.mod / go.sum
├── internal/
│   ├── shell/                 # ⚠️ mygo 适配层：窗口、菜单、托盘、对话框、主题
│   │   ├── window.go
│   │   ├── menu.go
│   │   └── theme.go
│   ├── app/                   # 应用状态与页面结构
│   │   ├── state.go           # 根状态（当前集群、命名空间、当前页、打开的标签）
│   │   ├── router.go          # 页面导航（ui 路由）
│   │   └── pages/             # 各页面视图
│   │       ├── clusters.go
│   │       ├── workloads.go
│   │       ├── resource_table.go
│   │       ├── detail.go
│   │       ├── yaml_editor.go
│   │       ├── logs.go
│   │       ├── terminal.go
│   │       └── metrics.go
│   ├── kube/                  # k8s 领域层（无 UI 依赖）
│   │   ├── cluster.go         # kubeconfig 加载、context、连接
│   │   ├── registry.go        # 资源类型注册表（GVR ↔ 展示元数据）
│   │   ├── cache.go           # informer 缓存池（按需启动 / LRU）
│   │   ├── list.go            # 列表订阅 → 增量回调
│   │   ├── logs.go            # 日志流
│   │   ├── exec.go            # PTY / remotecommand
│   │   ├── portforward.go     # 端口转发会话
│   │   └── apply.go           # YAML 解析、server-side apply、dry-run
│   ├── model/                 # 视图模型（Go 结构体，表格行等）
│   └── store/                 # 本地持久化（偏好、最近集群、热键栏、列设置、Prometheus 地址；JSON 文件）
└── docs/
    └── DESIGN.md              # 本文件
```

**没有 `src/`、没有 `package.json`、没有 `vite.config.ts`、没有生成的 TS 客户端。** 前端构建链整条消失。

---

## 6. UI 层设计

### 6.1 视图即状态的函数

```go
// workloads 是工作负载页的状态。
type workloads struct {
	rows   []Row            // 当前列表
	sel    ui.ListState     // 选择/滚动由框架持有
	filter string
}

func (p *workloads) view(c *ui.Context) {
	ui.Column(c).Fill().Children(func() {
		ui.SearchField(c, &p.filter).Placeholder("Filter pods")
		cols := []ui.TableColumn{
			{Title: "Name"}, {Title: "Ready", Width: 80},
			{Title: "Status", Width: 110}, {Title: "Age", Width: 90, Align: ui.End},
		}
		if ui.Table(c, &p.sel, cols, len(p.rows), func(row, col int) {
			r := p.rows[row]
			switch col {
			case 0: ui.Text(c, r.Name).SingleLine()
			case 1: ui.Text(c, r.Ready).SingleLine()
			case 2: ui.Status(c, r.Status) // 状态色点
			case 3: ui.Text(c, r.Age).SingleLine()
			}
		}).Grow(1).Submitted() {
			app.openDetail(p.rows[p.sel.Selected()])
		}
	})
}
```

要点：

- `ui.Table` **只构建可视行**，1 万行与 10 行的绘制成本同量级
- 视图里不要做重活（每帧执行）：过滤/排序在状态变化时算好
- 持久对象（router、ListState、editor buffer、terminal）放状态里，**不能在 view 里创建**（`mygo vet` 会查）

### 6.2 根状态结构

```go
type App struct {
	clusters   []kube.Cluster
	current    *kube.Cluster         // 当前连接的集群
	namespace  string                // "" = 全部
	page       Page                  // 当前页面（枚举 + 参数）
	tabs       []Tab                 // 资源标签页
	editor     *editor.Buffer        // 当前 YAML 编辑缓冲（nil = 未打开）
	diffView   *editor.DiffView      // apply 预览
	terminal   *terminal.Terminal    // Pod shell 会话
	forwards   []kube.Forward        // 端口转发会话
	pending    *PendingQueue         // 更新合并队列（§4.2）
}
```

### 6.3 组件映射（全部已核实存在）

| 需求 | 组件 | 备注 |
|---|---|---|
| 资源列表 | `ui.Table` | 列宽、对齐、多选、键盘焦点、只建可视行 |
| 侧边导航 | `ui.Outline` / `list` | 集群、命名空间、资源类型树 |
| 详情页 | `ui.Column` + `ui.Badge` / `status` | 容器状态、条件、事件 |
| YAML 编辑 | `ui/editor` | 语言含 YAML/JSON，折叠、多光标、查找替换 |
| apply diff | `ui/editor.DiffView` | 并排/单侧、词级高亮、变化间折叠 |
| 指标图表 | `ui/chart` | 标尺、坐标轴、堆叠、指针/键盘选择 |
| 容器终端 | `plugins/terminal` | Ghostty 终端视图，Windows 键位已适配 |
| 多标签 | `ui/tabs` | 资源标签页 |
| 帮助/Markdown | `ui/markdown` | 内置文档、变更说明 |
| 菜单 / 托盘 / 快捷键 | `mygo` 桌面 API | 原生菜单栏与全局快捷键 |
| 对话框 | `ui.Dialog` / `AlertDialog` | 删除确认、apply 确认 |
| 右键菜单 | `ui.ContextMenu` | 行操作（日志、终端、删除、编辑） |
| 主题 | `ui` 主题跟随系统 | 深色/浅色自动 |

### 6.4 导航

用框架的页面路由（`ui` 的 pages / history）：

```
Clusters ─► Cluster Home ─┬─► Workloads ─► Detail ─┬─► Logs
                          ├─► Network                ├─► Terminal
                          ├─► Config                 └─► YAML
                          ├─► Storage
                          └─► Custom Resources
```

- 返回/前进用框架的 history 按钮
- 标签页级别保留多个资源视图（每个标签页持有自己的 ListState 与订阅）

### 6.5 主题、无障碍、i18n

- **主题**：`ui` 主题跟随系统深色/浅色，自定义色板在 `internal/app/theme.go` 集中定义
- **无障碍**：框架原生支持屏幕阅读器（标签、角色、播报）；状态点等纯视觉信息要配 `Label`
- **i18n**：框架的 ICU 目录 + 类型化的 Go 消息函数；v1 先中英

### 6.6 视图测试

- `ui.Tester`：**无窗口渲染视图并断言**（框架基准就是这么跑的），列表/详情/错误态都能写测试
- `mygo vet`：检查把构建值存进状态、包变量或 goroutine 的错误
- 数据层（`internal/kube`）不依赖 UI，可独立用 fake clientset 测

---

## 7. K8s 数据层

### 7.1 连接与认证

- 依次读 `KUBECONFIG`（可多路径）→ `~/.kube/config`，合并后枚举 context
- 认证完全交给 client-go：client 证书、bearer token、exec 插件（aws/gcloud/azure/oidc）、auth-provider 开箱可用
- **应用内不保存凭据**：只存"选中的 context"，凭据始终来自 kubeconfig
- 每集群懒加载 `*kubernetes.Clientset` + `dynamic.Interface` + `discovery.DiscoveryInterface`

### 7.2 informer 缓存池

已实现（`internal/kube/pool.go`）：

1. **按需启动**：打开某资源页才启动对应 watch；键是 `(kind, namespace)`，集群级资源命名空间为空。
2. **上限 + LRU**：默认同时保留 **6** 个 watch（`watchLimit`）。超出时停掉最久未用的那个：取消 ctx、丢 informer、清掉对象和行模型，内存真的还回去。窗口正在看的那一个永不淘汰。
3. **切回即出数据**：每个 watch 连行模型一起缓存，切回去只置 `fresh`，下一帧 `Take` 直接把上一次的行交出去，不再白屏等一次 list（真集群实测一帧）。
4. **只给被看见的 watch 发帧**：非当前 watch 收到事件只更新自己的缓存（`active` 原子标记），不 `Invalidate`，避免缓存池把没人在看的表也刷成帧。
5. **命名空间过滤**：选定 ns 就只 watch 该 ns；切命名空间等价于换一个键，旧 watch 留在池里等淘汰。
6. **只存行模型**：`resourceSource` 里的对象供详情面板按需读取，行模型只放展示字符串（DESIGN §7.4）。
7. **标签页共用池**：一个标签页 = 一种资源 + 一个命名空间过滤（`internal/app/view_state.go`），同一 `(kind, namespace)` 只开一个标签、只用一个 watch；切标签就是把连接指向该标签的 kind 与 namespace，池里已有就直接出数据。**后台标签不重绘**（没人看），但它的 watch 若还在池里就一直在收事件，切回来是最新的；被 LRU 淘汰的标签切回时重新 list。当前标签的取数是每帧 `Take()` 一次，与单标签时代完全一致。

### 7.3 增量更新（进程内，无序列化）

```go
// Subscribe 启动或复用一个 informer，把增量送到回调。
// 回调在 informer 的 goroutine 里执行，必须不做 UI 操作。
func (p *Pool) Subscribe(clusterID string, gvr GVR, ns string, fn func(ListEvent)) (cancel func(), err error)
```

- 首次订阅：先 `reset`（全量行），再 `added` / `modified` / `deleted`
- 行以 `uid` 为主键 upsert / remove，天然幂等
- 回调只入队（§4.2），不在 informer goroutine 里排序或渲染

### 7.4 行模型

```go
// Row 是列表的一行，只保留展示所需字段。
type Row struct {
	UID       string
	Namespace string
	Name      string
	CreatedAt time.Time
	Status    string // 归一化：Running / Pending / Failed / CrashLoopBackOff …
	Ready     string // "2/3"
	Cells     []string // CRD additionalPrinterColumns 的原始值
	Obj       any    // 详情页按需再取，列表不持有完整对象
}
```

### 7.5 通用资源（CRD）

已实现（`internal/kube/dynamic.go`）：

- **发现**：`discovery.ServerPreferredResources()` 拿全部 `APIResourceList`，过滤 subresource、不支持 list/watch 的、以及 Kubelens 已有 typed kind 的资源；再用 dynamic client 列一遍 `customresourcedefinitions`（`apiextensions.k8s.io/v1`），**只收 CRD 定义过的资源**——API server 自带的其余资源留给我们自己的分区，不靠 discovery 顺手加，避免侧栏被几十个内部 group 淹掉。
- **列**：`additionalPrinterColumns` → `Kind.Columns`（`Name`/`Type`/`JSONPath`/`Priority`）。取值支持简单 JSONPath：点分字段、`[n]` 下标、`[?(@.field=="v")]` 过滤（kubectl 用的也就这些）。`priority > 0` 默认隐藏在 `Columns` 菜单里可打开；声明里重复的 Name/Age 去重。没有任何列时退化成 Name + Age。
- **行/详情**：`unstructured` → `model.Row`（只存展示字符串）；详情字段来自同一批列，YAML 由 `yamlOf` 输出并去 `metadata.managedFields`。
- **watch**：`Kind.Dynamic` 标记的 kind 用 `dynamic.Interface` 建 `ListWatch`，仍走 `listWatchOf`（显式关掉 watch-list 协议）。
- **写**：`Connection.Resource(kind)` 给出 GVR，apply 与 delete 都按它走 dynamic client，所以 CRD 对象也能 YAML 编辑 → dry run → diff → apply、也能删除。
- **时机**：discovery 在拨号（后台 goroutine）里做，连接成功时目录已经完整——第一帧就能画出整个侧栏，不必在窗口还没起来时再请求一帧（那样会多分配一整块后备缓冲，见 §10）。
- **Gateway API**：`gateway.networking.k8s.io` 里 Kubelens 认识的 kind（标准通道 Gateway、GatewayClass、HTTPRoute、GRPCRoute、ReferenceGrant、BackendTLSPolicy，实验通道 TCPRoute、UDPRoute、TLSRoute、ListenerSet）在 discovery 时改挂到侧栏分组 **Gateway API**，紧挨 Network，不进 Custom Resources。没装或不能 list+watch 的 kind 不出现；重连会重新 discovery。对象仍是 dynamic client 上的 unstructured，watch / YAML / apply / delete 与其它 CRD 相同。列按 Lens 的表手写（Gateway 的 Class、Addresses、Programmed、Listeners 等），不用 CRD 自带的、往往只剩 Age 的 printer columns。同组里不认识的 kind 仍走原来的 API group 分区。另一个 API group 的同名 kind（例如 `gateway.solo.io` 的 Gateway）让出短名字，标准 kind 保留 Lens 的「Gateways」。Service 详情的 Routes 标签用这条连接的 dynamic client 列出把该 Service 当作 backendRef 的路由。
- **Device Resources**：`resource.k8s.io/v1` 是内置组，不是 CRD，discovery 在 CRD 过滤之前单独收下 ResourceClaim、ResourceClaimTemplate、DeviceClass、ResourceSlice，挂到侧栏分组 **Device Resources**，紧挨 Storage。只认稳定 v1（Kubernetes 1.34+）；`v1beta1` / `v1beta2` 即使是 preferred version 也不进目录。discovery 的 verb 只说明 API 支持 list/watch，不代表这次凭据能列，所以每个 kind 再发一次 `Limit: 1` 的 list：Forbidden / Unauthorized 隐藏该 kind，其它错误仍留下（fake client 的 “not registered” 不能把组藏掉）。四个都不可列时整组不出现。列按 Lens 手写。Resource Slice 的 Allocated 不能从切片对象本身读出，打开该表时在后台列出 ResourceClaim，把分配索引放进 kind 上的 `atomic.Pointer`，主线程再让已有 watch 重算行，不为这次 join 多开 watch。Pod 详情在 `spec.resourceClaims` 非空时加 Resource Claims 一节；Node 详情用 ResourceSlice 的当前代（按 driver+pool 的最大 generation）列该节点的设备。重连会重新 discovery，和其它动态 kind 一样。
- **约束**：Secret 不进通用表（值需要专门的安全视图，见 §9）。

### 7.6 本地偏好（internal/store）

已实现（`internal/store/store.go`）：

- **存什么**：上次的 context 与命名空间（按 context 记）、每个 context 的 Hotbar、每个 kind 隐藏的列、Prometheus 地址。`%APPDATA%\Kubelens\config.json`，缩进 JSON 带 `version`，人能读也能改。
- **怎么写**：窗口只把快照交给 store，写由它的 goroutine 做；临时文件 + rename，读的人只会看到旧文件或新文件。连续改动塌缩成最新一份（容量 1 的通道），主线程从不等待磁盘。Windows 上 rename 可能因杀软短暂占用失败，重试 5 次再算失败。
- **怎么坏**：文件缺失 = 第一次运行，不算错误；不是 JSON = 改名成 `config.json.corrupt-<unix>` 留证并退回默认值；写不进去 = 只是这一次会话记不住，`Close` 会报出来但应用照常退出。
- **为什么不是 SQLite**：见 §9 第 2 条——没有历史要查，而 SQLite 要么 cgo 要么几 MB 驱动。换实现只换这一个 package，上层不动。

### 7.7 多集群与会话的生命周期

已实现（`internal/kube/connection.go`、`internal/app/multicluster_test.go`、`real_multicluster_test.go`）：

- **同一时刻只有一个连接**：切 context 就是关掉旧连接（停 watch、还 socket）、再拨新连接。切回来是重新拨号，没有跨集群的连接缓存——这是有意的：缓存十个集群的 informer 与行模型不是桌面客户端的预算。
- **连接自己拥有传输层**：client-go 的 `transport.New` 按 TLS 配置缓存传输层（`tlsCache`），同一集群的连接共用一个，缓存没有上限；Kubelens 每个连接自建一个 `http.Transport`，typed / dynamic / discovery 三个 client 共用它，`Close` 时关掉它的 idle 连接。所以十个集群是十个可回收的池，而不是全局缓存里十个不会释放的条目。
- **不开 HTTP/2（实测结论）**：打开 `ForceAttemptHTTP2` 后，取消 watch 结束的是 h2 的一条 stream 而不是连接，`CloseIdleConnections` 于是留下整条 h2 连接。真集群十个 context 走完多出 **8 个 socket、6 个 goroutine**，五秒内不回落（`http2.ClientConn.readLoop` 挂在读上）。改回 HTTP/1.1（client-go 的默认）后取消 watch 会关闭它的连接，十个 context 走完 goroutine **14→14**、堆 **2820→2893 KiB**，切换耗时不变（81–104 ms）——watch 本来就是长连接，list 很少。
- **标签是窗口的，不是 context 的**：标签记 kind + 命名空间过滤；切 context 时全部清行、重新 list。命名空间按 context 分别记（`savedNS`），Hotbar 按 context 分别存，列设置按 kind 全局。
- **命名空间不跨集群泄漏**：切到一个没有某标签所看命名空间的集群时，那个标签被拨回「所有命名空间」，状态栏说明原因——否则它会向这个集群要一个它没有的命名空间，得到一张空表和一个失败的 watch（`State.dropForeignNamespaces`，有回归测试证明旧行为会挂）。
- **watch 池属于连接**：上限 6 仍是每个连接自己的，切 context 时随连接一起回收，不存在跨 context 的池。

---

## 8. 关键流程

### 8.1 启动 → 连接 → 浏览

```
main() ─► shell.NewWindow(Content: ui.View(app.view))
   │
窗口首帧：读 kubeconfig，渲染 context 列表
   │
用户选集群 ─► kube.Connect（goroutine）─► 成功后 win.Update：切到 Cluster Home
   │
进资源页 ─► Pool.Subscribe ─► 增量入队 ─► flusher 每帧批量应用 ─► 表格刷新
```

### 8.2 日志

```
选中 Pod ─► dock 开一个标签 ─► 后台：读容器列表 → client-go GetLogs(Follow,Timestamps,TailLines=300)
                                    │
读协程 ◄────────────────────────────┘  每 128 行或 50ms 一批 → tab.chunks → 主线程 flush 并入环形缓冲
                                                        │
                                              视图：ui.List + FollowEnd 只画可视行
```

- 缓冲上限 **4 万行**（v1.4 从 10 万下调）：实测 119 B/行，装满一个标签 4.5 MiB，装满也在内存预算内；10 万行是 11.6 MiB，装满就顶破 100 MB 的线。真实夹具 pod 每秒一行、已写到 6.6 万行，说明这个上限确实会被碰到，而 4 万行仍是回看 11 小时的量（`TestTheFilledRingCostsWhatItCosts`，`KUBELENS_MEMORY=1` 才跑）
- 超出按批丢弃最旧的；过滤按行号增量维护，新行不重扫缓冲
- 暂停 = 主线程丢弃新行（读协程照常读，不堆积、不阻塞容器）；恢复后只显示之后的行
- 容器切换 = 停旧流、清空缓冲、开新流；`Previous`（上一轮容器日志）**保留**已读的行，在交界处插一条 `── reading the run before this one of <c> ──` 的分隔线；同一容器在流结束后重开也插线（`the stream ended; reading <c> again from now`）
- 过滤有子串 / 正则两种模式（`Regex` 开关）：正则编译失败时保留原有结果并显示原因，不因半截表达式清空整个日志；命中处在行内用底色标出（换行模式下不拆行，避免干扰折行）
- `Save…` 走系统保存对话框（shell 的 `mygo.Dialog.Save`），写当前过滤结果并在文件头注明 pod / 容器 / 过滤条件
- 关标签 / 切集群 / 关窗口 → cancel context → 流关闭；批次交付带 50ms 上限，秒级日志不会卡在批里
- 集群的时间戳总是请求，界面里 `Timestamps` 只控制显示（不重开流）；解析失败的行原样显示
- 集群拒绝（Pod 没起来、`previous` 没有上一轮）原样显示在标签里，带「Try again」
- 未做：字号切换、按容器重启次数自动断流重连（现在由用户 Reconnect）、正则结果的上下文行

### 8.3 容器终端（内嵌）

```
点「Terminal」/ 右键 ─► kube.Exec(ctx, {ns, pod, container, argv})
        │                └─► remotecommand.NewSPDYExecutor → StreamWithContext（TTY: true）
        ▼
Session（io.ReadWriteCloser）─► terminal.Options{Conn: session, ResizeByConn: true}
        │                         └─ 键位/滚屏/alt-screen 由 libghostty-vt 处理
        └─► Resize(cols, rows) ─► TerminalSizeQueue ─► 集群
```

- **不用 kubectl 二进制**：client-go 的 `remotecommand` 直接建 SPDY 通道（M2 定稿，原计划 v1 走 kubectl 作废）
- 会话的四个方向都由 `kube.Session` 承担：程序输出 `Read`、键位 `Write`、窗口大小 `Resize`、结束 `Done/Err`；键位走 256 深的队列，主线程打字不等网络
- `TTY: true`：集群把 stderr 并进 stdout（与 `kubectl -t` 一致）
- 默认命令 `sh`，可改成 `bash`/任意 argv；镜像里没有 shell（scratch/distroless）时把集群的 `OCI runtime exec failed: …` 原样显示在标签里并给「Try again」
- 容器下拉切换 = 停旧会话、清屏、开新会话；「Reconnect」才按新命令重开（打字过程中不重启）
- 关闭标签 / 切集群 / 关窗口 → cancel context → SPDY 流关闭；`Session.Close` 幂等
- 未做（M4 再说）：本地终端标签、会话分离为新窗口、复制粘贴菜单、Attach

### 8.4 Port-forward

```
dock「Port forwards」标签 ─► kube.Forward(ctx, {ns, pod, remote, local})
        │                    ├─ 先探测本地端口占用（占用 → 直接报 "local port N is already in use"）
        │                    └─ client-go tools/portforward + spdy → 绑定 127.0.0.1 与 ::1
        ▼
Forwarder：LocalPort() / Stop() / Done() / Err()
        └─► 标签里一行：目标 :远端 → 127.0.0.1:本地、状态、时长、Stop
```

- 绑定**两个回环**（本机实测 kubectl 与 Docker Desktop 都绑 IPv4+IPv6），地址以裸 IP 传给 portforward，由它加方括号
- 本地端口留空 = 系统分配；填了就先 `net.Listen` 探测，占用时给明确错误，不让用户猜
- Pod 没起来 / 集群拒绝：`ready` 之前 `ForwardPorts` 就返回，把 portforward 自己打印的原因（如 `lost connection to pod`）显示在表单和行里，可重试
- 关闭标签 / 切集群 → `Stop` → 监听关闭、SPDY 流断开
- 未做：Service 转发、右键菜单入口（M3 的菜单一起做）

### 8.5 删除 / 扩缩容 / 重启 / 回滚 / 暂停

```
详情面板「Restart / Scale / History / Pause / Delete」─► 对话框（对象全名 + 命名空间）
        │                                └─ 删除要打一遍名字，按钮才可点
        ▼
goroutine ─► kube.Delete / Scale / Restart / Rollback / SetPaused ─► 结果经 actionResult 回主线程
        │                                    └─ 失败：错误原样留在对话框里，不关
        └─ 成功：关对话框 + 状态栏一句；表格由 watch 自己跟上
```

- 三种操作都走 client-go 的 typed client：删除按 kind 分派；扩缩容先 Get 再写 `Spec.Replicas`；重启给 Pod 模板打 `kubectl.kubernetes.io/restartedAt`（与 `kubectl rollout restart` 同一条路，不解散控制器）
- 「能不能做」由 kind 决定（`CanScale`/`CanRestart`/`CanRollback`/`CanPause`），面板只显示该对象的按钮
- 危险操作的确认不跟随「关掉确认对话框」的设置项（UI.md §4.13）
- 判权失败、冲突、对象已消失：错误字符串原样显示，动词与对象名由我们补在前面

**回滚（Deployment 才有）**：`History` 读 Deployment 拥有的 ReplicaSet，按 `deployment.kubernetes.io/revision` 注解排序，镜像、`kubernetes.io/change-cause`、创建时间一起显示，当前 revision 打 `current` 徽标；页面底部写明 `spec.revisionHistoryLimit`（默认 10）——控制器会删掉更老的 ReplicaSet，那段历史真的不存在，页面不假装是全量。

`Rollback` 与 `kubectl rollout undo --to-revision=N` 同一语义：取目标 ReplicaSet 的 `spec.template` 写回 Deployment，**只换 Pod 模板**（Deployment 自己的 labels/annotations/selector/replicas 都不动），并删掉 Deployment 上的 revision 注解，让控制器把这次回滚记成一个**新** revision（编号继续往上）。目标 revision 的 ReplicaSet 已被清理时直接报错并说明 limit，不会退而求其次回到最近的一版。

**暂停 / 恢复（Deployment 才有）**：patch `spec.paused`。暂停后改 Pod 模板不会产生新 ReplicaSet、不会删已有 Pod；恢复后继续。**不进状态列**：状态列继续按 Available/Progressing 口径说它在做什么，暂停显示在详情面板的 `Rollout: paused` 字段上，菜单与按钮按当前状态只给一个方向。

ReplicaSet 不在 watch 里，所以历史是打开对话框时由后台读一次、经 `rolloutAnswers` 回主线程的（同一套「后台不写 state」的纪律）；rollback / pause 与删除共用 `runAction` 那条结果通道。

### 8.6 新建资源（模板）

```
过滤条「Create」─► createTemplates（9 种：Namespace + 8 种可浏览资源）
        │              └─ 模板是 (name, namespace) → YAML 的纯函数
        ▼
对话框：Kind 下拉 / Name / Namespace / YAML 编辑器（「Use the form」按表单重写模板）
        │
「Preview」─► 与 §8.7 同一条链路：dry run → diff（左边空）→「Write」server-side apply
```

- 模板里只放能跑起来的最小对象（nginx / busybox 之类），名字由表单填
- 集群级模板（Namespace）不显示 Namespace 字段，`namespace` 也不写进对象
- YAML 一旦被手动改过就不再被表单覆盖（按钮是显式的，避免打字时丢编辑）
- 复用 §8.7 的 `ApplyOptions{Resource, Namespace, Object, DryRun}`：Namespace 不在 catalog 里，也要能写，所以 apply 按 `GroupVersionResource` 走而不是按 Kind 名

### 8.7 YAML 编辑 → apply

```
YAML 标签「Edit」 ─► 可编辑 Buffer（内容 = 详情里那份 YAML，带 apiVersion/kind）
    │
「Preview」 ─► 读一次对象现在是什么样（Connection.Object）
    │            ├─ 与编辑开始那份相同（status / managedFields / resourceVersion 不算）
    │            │     └─► kube.Apply(DryRun: [All]) ─► 集群按写库的方式校验
    │            │            ├─ 通过 → DiffView(原 YAML, 编辑后) + Write 可点
    │            │            └─ 拒绝 → 同一个 diff 上显示集群原文，Write 灰
    │            └─ 不同 ─► 「the cluster changed this object」页：列出集群改动的字段
    │                     ├─ Cancel → 编辑不动、不写
    │                     └─ Re-fetch and merge ─► 三方合并（base / 你的编辑 / 集群现在）
    │                           ├─ 无冲突 → 合并结果写回编辑器 → 再走一遍 Preview 这条链
    │                           └─ 有冲突 → 冲突页：每个字段 Keep mine / Take the cluster's
    │                                            └─ 全部决定 → Merge and check → 同上
    ▼
「Write」 ─► 再读一次对象 ─► 与 dry run 通过的那份不同？ ─► 回到「the cluster changed」页（不写）
                            └─ 相同 ─► server-side apply（FieldManager: kubelens）
```

- 对象按 resource 写：`Kind` 自带 `schema.GroupVersionResource`，走 dynamic client 的 `Apply`，不为每种资源写一遍 apply
- 校验与写入是同一份对象：dry run 通过的那份 `map[string]any` 就是随后写进去的
- YAML → JSON 在 Go 侧用 `sigs.k8s.io/yaml`；缺 `metadata.name` / `apiVersion` / `kind` 时在本地就拒绝，不发请求
- `Write` 按钮只在「dry run 通过」且「没有错误」时可点（UI.md：没看过 diff 不给点）
- **冲突不自动强制**：集群说 `conflict with "kubectl" …` 时，diff 上出现一句说明（字段的所有权会转到这次修改，对方写下的值会被替换）+「Take the fields over」按钮；点了才用 `Force` 再 check 一次，check 通过才允许写，写入同样带 `Force`。非冲突的拒绝（字段类型不对、RBAC）不给这个按钮；写完即清掉 `Force`，下一次修改重新由用户决定
- `Force` 走 `ApplyOptions.Force` → `metav1.ApplyOptions.Force`，只有 `takeOverFields` 能置位
- 用 `types.ApplyPatchType`（server-side apply），不用全量 `Update`，避免覆盖他人字段
- `fieldManager` 固定为 `kubelens`，便于审计排查

#### 8.7.1 编辑期间对象变了：三方合并（`internal/kube/merge.go`、`internal/app/merge.go`）

同一份对象在你编辑时被别人改了（kubectl、helm、operator、另一个标签），写下去就是覆盖。这条链路把它变成一次合并：

- **什么叫「变了」**：`kube.SameObject` 比较的是去掉 `status`、`metadata.managedFields`、`metadata.resourceVersion` 之后的对象——这三样是集群的账（status 每次探针都在动，RV 随之跳），不是编辑的字段。所以「只有 status 变了」不会误报。
- **何时问**：`Preview`（dry run 之前）和 `Write`（写之前）各读一次对象。dry run 之前比的是「编辑开始的那份」，Write 之前比的是「dry run 通过的那份」——中间有人改，同样停下来问。
- **合并语义（kubectl 的三方合并）**：只由一方改的字段取那一方；两边改成一样的算共享；两边改成不一样的算冲突。内置 kind 用 schema 里的 merge key（containers 按 `name`、ports 按 `containerPort`、env 按 `name`…），所以「你改镜像、别人加环境变量」在同一列表里互不影响；集群自定义的 kind（CRD）没有 schema，只按 map 键合并，列表整体当一个值，两边都改就是冲突。
- **冲突路径可读且可回填**：冲突用同一套走查得出，路径写成 `spec.template.spec.containers[name=web].image`，`MergeStep` 记下怎么走回去，用户选边时按路径写回 `ours` 再合并。
- **不自动选边**：冲突页逐字段给 `Keep mine` / `Take the cluster's`，全部决定才允许 `Merge and check`；有未决定的字段时合并按钮是灰的，且什么都不写。
- **合并结果必须再过一遍 dry run + diff**：合并只改编辑器里的文本，不碰集群；`Merge and check` 之后走的就是上面那条 Preview 链路。
- **合并后 base 换成集群那一版**：`editBase = 集群现在的对象`，所以下一次比较以它为基准，不会反复报同一个变化。
- **status 保留编辑里的那份**：合并结果不带集群的新 status（那是集群自己写的），避免把我们没读过的状态写回去。
- **写出去的对象不带 `resourceVersion`**：apply 写的是字段而不是版本；带上旧 RV，对象只要被探针更新过就会被当成 stale 拒绝（真集群上实测到 `Operation cannot be fulfilled … the object has been modified`）。「有没有变」由上面的比较负责，不由 RV 负责。
- **测试**：`internal/kube` 8 个合并单测（只集群改 / 只我改 / 同字段双方改 / 列表按 key 合并 / 双方加同名 key / CRD 只合 map / 双方删除 / ChangedFields），`internal/app` 4 个流程测试（变化页、冲突两种选择、写前又变），真集群 `TestRealClusterMergesAChangeThatArrivedDuringTheEdit`（改标签被 kubectl 抢先 → 合并后两个标签都在；同一标签双方写 → 冲突 → 选集群侧 → 集群确实是集群的值）。

### 8.8 事件页

```
Events 标签 ─► 表格（按最后发生时间倒序）
    ├─ 过滤条：Type（All / Normal / Warning）· Reason（行里出现过的原因）· 名称/命名空间搜索
    └─ Enter / 双击 ─► 跳到事件涉及的对象
                        ├─ kind 在目录里（KindName + API group 匹配）─► 该 kind 的标签页、对象的命名空间、
                        │                                              行到达后按 namespace/name 选中
                        └─ 不在目录里（如 ReplicaSet）─► 打开事件本身 + 状态栏说明为什么
```

- 事件行除了展示用的 `Kind/Name`，还带 `objectkind` / `objectapi` / `objectname` / `objectnamespace`，跳转不解析显示字符串
- Reason 菜单来自当前行里出现过的原因（排序、去重），不是写死的清单；选中的原因随事件过期消失时退回「All reasons」，而不是留一张空表
- 等待选中的对象最多 5 秒（对象可能在事件之后被删掉），超时给出「不在列表里」而不是永远等待
- 事件在集群里会过期（默认约 1 小时），所以真集群测试自己造一个拉不到镜像的 Pod 来产生 Warning

### 8.9 指标图（Prometheus）

```
详情面板 ─► Metrics 标签（只有 Pod 与 Node 有）        侧栏 CLUSTER ─► Cluster metrics 标签
    │                                                      │
    ├─ 没配 Prometheus ─► 说明 + 配置文件路径 + KUBELENS_PROMETHEUS（两个页面都是）
    ├─ 窗口 15m / 1h / 6h / 24h（存 config.json 的 metricsWindow，两个页面共用）
    └─ 按窗口自己的节奏问（15m→30s、1h→1m、6h→2m、24h→5m），面板可见时才问
         └─ POST 一串 query_range ─► 后台 goroutine ─► channel ─► flush 主线程
              └─ 失败 ─► 每张图说自己那张的原话，全部失败才整页报错 + Try again
```

- **自己说 HTTP**（`internal/metrics`）：`/api/v1/query_range` 的 JSON，一个 5 秒超时的 `http.Client`，不进任何 Prometheus 客户端库——二进制已经 37 MB 了
- **时间窗决定两件事**：采样步长（15m→15s、1h→1m、6h→5m、24h→15m，保证每张图几十个点）和刷新间隔（同上表）。`rate()` 的区间取 `max(2m, step)`：比步长还短的窗口会把同一次采样算两遍
- PromQL（kubelet / node-exporter / kube-state-metrics 的指标名，与 Lens 同源）：
  - Pod CPU `sum by (container) (rate(container_cpu_usage_seconds_total{namespace=…,pod=…,container!=""}[rate]))`
  - Pod 内存 `sum by (container) (container_memory_working_set_bytes{…})`
  - Pod 网络 `sum(rate(container_network_{receive,transmit}_bytes_total{…}[rate]))`
  - Node CPU `sum by (instance) (rate(node_cpu_seconds_total{mode!="idle",instance=~"<node>.*"}[rate]))`（核数，不是比例：这样才和 allocatable 同一把尺）
  - Node 内存 `node_memory_MemTotal_bytes - node_memory_MemAvailable_bytes`
  - Node 网络 `sum by (instance) (rate(node_network_*_bytes_total{…,device!~"lo|veth.*|docker.*|br-.*|cni.*"}[rate]))`
  - 参考线：`kube_node_status_allocatable{resource="cpu"|"memory"}`（没有 kube-state-metrics 时就没有这条线，不是画在 0 上）
- **requests / limits**：从 Pod 自己的 spec 读（`Connection.PodContainers` 顺带带出 `resources`，按容器求和），CPU 统一换成核、内存换成字节；容器没写就是 0，也就是不画线——「没要求」和「要求为 0」不是一回事
- **多容器**：每个容器一条线（图例就是容器名），超过一个容器再加一条 `pod` 汇总线（客户端按时间戳把各容器相加；步长相同所以时间戳对得齐）
- 集群页（`kindClusterMetrics`，和 Helm 一样是 catalog 里没有 watch 的 kind）：集群 CPU/内存总量与 allocatable 参考线、Top 8 Pod（CPU 与内存各一张条形榜）、各节点 CPU 条形榜；条形用 Painter 画（`p.Fill` + 比例宽度），不引入新控件。**它永远问整集群**——哪怕标签是从一个带命名空间的 pin 打开的，过滤条那行也写着 cluster-wide，两者不能打架（`TestTheClusterPageIsAlwaysClusterWide`）
- **参考线超出用量 20 倍**时只写进图例（`allocatable (above this chart) 8.000 cores`）而不进纵轴：否则 0.037 核的线会被 8 核的线压成贴在坐标轴上的一条，看不清等于没画
- 一次只问一个请求，面板关掉就停；答案回来时若对象、窗口或集群已换，直接丢弃，`busy` 复位，不会卡住
- 画图用 `ui/chart` 的 `Plot` + `Line` + `StrokePath`，纵轴 `Nice(4)` 的圆整刻度并按单位格式化（cores / MiB / B·s⁻¹），横轴覆盖**实际返回的采样**而不是请求的窗口——Prometheus 只保留最近几分钟时不会画出一条贴在右边缘的线
- 空结果按面板说「no CPU samples for this pod」之类的具体话，不画一条 0 线；Prometheus 的 `warnings` 原样列在页面底部（一条缺失的线是因为集群不保留这个指标，不是因为它等于 0）
- 地址存 `internal/store`；`KUBELENS_PROMETHEUS` 环境变量优先，方便一次运行指向临时 Prometheus
- 真集群验收（`TestRealClusterMetricsWindows`，`build/deep-*.png`）：Docker 起真 `prom/prometheus:v3.6.0`，用 recording rule 造出 Pod 两个容器、网络、Node、allocatable 的序列，走真 HTTP 验证 Pod 页（两容器 + 汇总线 + requests/limits 读自 spec）、切窗口到 1h（步长与跨度都变）、集群页（容量 8 核 / 16 GiB、Top Pod、节点榜）、Node 页、以及指向一个不可达地址时的错误页。HTTP、PromQL、解析、画图全是真的，只有数值来源是造出来的序列（本机集群没有 kubelet/cAdvisor 指标）


### 8.10 Helm（v1.1）

```
侧栏 HELM ─► Helm 标签（Name / Revision / Updated / Status / Chart / App version）
    │           ├─ 不是 watch：标签切过来、点 Refresh、改完之后各读一次 `helm list`
    │           └─ 过滤条：Refresh / Install / Repos / Columns
    ├─ 详情面板 ─► Overview：chart / revision / app version / updated；YAML：`helm get values`（用户提供值）
    ├─ 右键菜单 ─► Upgrade… / Rollback… / History / Get values / Copy / Uninstall…
    ├─ Install 页 ─► 仓库 → chart → 版本 → release 名与命名空间 → values → dry run → 装
    └─ Repos 页 ─► `helm repo list/add/remove/update`
```

**只跑 helm 命令行，不嵌 SDK**（这是既定决策，理由：helm SDK 会把整个 helm 与 chart 依赖树拖进二进制，而窗口已经 37 MB；命令行也是用户自己装的那份 helm，仓库与插件都跟着它）。

- 每条命令都带 `--kube-context <窗口的 context>`：kubeconfig 的 current 不一定是窗口在看的那个。带命名空间的命令用 `-n`，跨命名空间的 `helm list` 用 `--all-namespaces`。
- 能 `-o json` 的一律解析 JSON（`list` / `history` / `status` / `upgrade -o json` 的 `manifest`），不解析人类可读表格。`helm list` 的 `revision` 是字符串、`updated` 是 `2006-01-02 15:04:05.999999999 -0700 MST` 这种带时区名的格式；`helm history` 的 `revision` 是数字、时间是 RFC 3339——两种都实测过。
- 失败时把 helm 的 stderr **原样**带回（`helm.Error`）：从 chart 找不到到 values 类型不对，答案都在 stderr 里；超时单独说（list 30s、upgrade/rollback/uninstall 2min）。
- helm 的查找顺序：设置页填的路径 → `KUBELENS_HELM` → PATH → mise 的安装目录（从桌面启动的窗口看不到 mise 的 shims，这是实测过的坑）。`.cmd`/`.bat` 包装器经 `cmd.exe /c` 启动。
- **没有 watch**：`helm list` 是命令行调用，所以这个标签在切过来时读、点 Refresh 读、每次 upgrade/rollback/uninstall 之后读。刷新用 `(kind, namespace)` 之外的状态：`helmListedFor` 记住上次读的命名空间，`helmFreshness`（10s）内不重复读。表格行来自缓存而不是 watch——`flush` 在 Helm 标签里**不取** `src.Take()`，否则会把上一个 kind 的行写进 Helm 表。
- **Upgrade**：
  - 打开时用 `helm get values` 的用户提供值填编辑器（没有就写明「这个 release 没有用户值，用 chart 默认」）。
  - **chart 必须填写**：`helm upgrade` 需要 chart 参数，而 release 不记录 chart 来自哪个仓库。所以在页面上填路径（`./chart`）或 `repo/chart`，或者用页面上的仓库选择器挑一个版本，它会自动填成 `repo/chart --version X`。
  - 先 `Check (dry run)`：`--dry-run=server -o json`，让集群校验对象但不写；把 `info.description`、`manifest` 原样显示在页面上。**只有检查通过、且页面内容（chart、版本、values）与检查时一致，才允许写**（内容变了按钮就灰，并提示再检查一次）。检查页签记的是这三样的签名，不是只有 values。
  - 写的时候用同一份 values（`-f`），不传 `--reuse-values`：编辑器里就是这次要用的全部用户值，删掉的键回落到 chart 默认——这是重新渲染的语义。helm 的 `--reuse-values` 会把上一版算出来的值一并保留，删键不生效，容易和编辑器打架。
- **Rollback**：`helm history -o json` 列出所有 revision，选一个后要确认（说明会回到那一版、历史仍保留），确认才 `helm rollback`。
- **Uninstall**：必须打 release 名字（沿用删除对象的规则），成功后刷新表格。
- **权限与边界**：所有操作都作用在窗体上下文里；测试只碰自己在临时命名空间装的 release，集群里别人的 release（例如 zadig）一个都不动。
- **仓库与安装（v1.2）**：
  - `helm repo list -o json` 读仓库（没有仓库时 helm 自己答 `[]`，退出码 0；而 `helm search repo` 没仓库时答 `Error: no repositories configured`，退出码 1——两种都实测过，页面按 helm 的原话显示）。
  - Repos 页：列 → 加（`helm repo add NAME URL`，helm 会读一次 index，地址不合法在 add 就失败）→ 删（要确认，说明已装的东西不受影响）→ `helm repo update` 更新所有 index（3 分钟上限）。
  - Install 页：仓库 → chart（`helm search repo <repo> -o json`，每个 chart 一条最新版本）→ 版本（`helm search repo <repo>/<chart> -o json --versions`，新的在前）→ release 名与命名空间（默认取当前命名空间过滤，`default` 兜底）→ values 编辑器（留空即 chart 默认）→ `Check (dry run)`（`helm install --dry-run=server -o json`，与 upgrade 同一条渲染语义）→ `Install`。命名空间必须已存在：窗口不替用户建命名空间。
  - 只有一个仓库时页面直接选它，不用先做一次选择；chart 只有一个时同一逻辑。
  - `TestRealClusterHelmRepo`（真集群 + 真 helm + 本机进程内 `httptest` 起的 chart 仓库）：`HELM_REPOSITORY_CONFIG` / `HELM_REPOSITORY_CACHE` 指向临时目录，所以**不碰本机 helm 的仓库列表**；两版本 chart 打包 → `helm repo index` → 页面加仓库 → 搜索两版本 → 装 0.1.0（dry run 渲染绿色 ConfigMap）→ 集群里真的绿色 → 页面用仓库版本把它升到 0.2.0（revision 2、chart 0.2.0）→ 卸载 → 删仓库 → `helm repo list` 空。3.2 秒跑完。
- 真集群验收（`TestRealClusterHelm`）：自建命名空间 + 本地最小 chart（Chart.yaml + 一个 ConfigMap 模板）→ `helm install` → 表格 revision 1 → 面板读到 `color: blue` → 坏 values 的 dry run 被拒（显示 helm 原话）→ 好 values 的 dry run 渲染出 `color: "green"` → 写 → 集群里 ConfigMap 变绿、revision 2 → history 两条 → 回滚到 1 → revision 3、ConfigMap 变蓝 → 打错名字不放行 → 打对卸载 → 表格空、`helm list` 空。2.2 秒跑完。

### 8.11 多选批量、命令面板、重连、kubeconfig 多路径（v1.2）

- **多选**：用 mygo v0.10.0 自带的 `ui.Selection[string]`（`ListState.Selection` + 行 `Key`），Ctrl 点选、Shift 连选、Ctrl+A 全选过滤结果都由列表自己处理，窗口只读它的内容；行键是 `Row.ID()`，所以对象走了、被过滤掉了，选择会跟着消失。
- **批量动作条放在过滤条里，不另起一行**：表格上方插入一行会让表格丢掉键盘焦点（实测：之后 `Enter` 不再打开选中行）。所以选择超过一行时，过滤条自己的按钮（Columns/Create/Logs/…）让位，换成 `N chosen` + Delete… / Cordon… / Copy names / Clear。
- **批量删除**：一个 goroutine 顺序执行（一次一个，别向 API server 一次倒出几十个删除），每步经 `batches` 通道回主线程；对话框显示 `n of m done: <对象>`，失败项结束时逐条列出集群原话并保持打开，全成功才关闭并写状态栏。要求输入 `delete`——与单对象删除要打名字同一条规则。批量 cordon 可逆，只确认一次；全部已 cordon 时按钮变 Uncordon。
- **命令面板（Ctrl+K）**：命令每次从 state 现算（所有 kind、context、namespace、日志/终端/转发、刷新、创建、设置、关标签），所以每条跑的都是点击跑的那段代码。输入即过滤，`Enter` 跑第一个匹配。**方向键要向搜索框本身要**（`field.Shortcut`，与 mygo 的 Combobox 同一手法）：单行输入框会把上下键当成光标移动吃掉，窗口级的 `c.Shortcut` 拿不到。
- **v1.4 的排序**：每条命令有一个稳定 id（`kind:Pods`、`ctx:prod`、`action:settings`），面板按「模糊分 + 最近使用」排序——字符按序命中，连续命中与词首命中加权，标题前缀额外加分，hint 只作降级匹配；空输入时按最近使用排（设置文件里 `recentCommands`，最多 12 条，重启还在）。
- **重连（F5）**：清空各标签的行、重新拨号、重新列命名空间并起 watch。状态栏显示 `connecting Ns` / `syncing` / `live` / `offline`：client-go 的 `Connect` 把「拨号 + 列命名空间 + 起 informer」做完才返回，所以窗口只说它真能观测到的两个阶段（拨号中、watch 还没列完），不编造更细的步骤。
- **kubeconfig 多路径**：设置里存一份有序列表，按 `os.PathListSeparator` 拼成 `KUBECONFIG` 交给 client-go：合并语义（先出现的文件里的同名 context 胜出）由 clientcmd 保证，窗口不自己实现一遍。改动立即重读 context 列表并重连原来那个 context（列表里还有它时）。读不了的文件逐条列出原因——client-go 会跳过它，窗口不隐瞒这一点。空列表不动环境变量（用户自己设的 `KUBECONFIG` 仍然有效）。v1.4 加了 `Browse…`，用 `mygo.Dialog.Open`（shell 里实现，app 只拿回调）：对话框会阻塞，所以它在自己的 goroutine 里开，结果走 channel 回主线程，窗口永远只有一个写 state 的地方。
- **验收**：`TestRealClusterBatchDelete`（真集群 5 个 Pod 里选 3 删除，集群确实剩 2）、`TestF5StartsTheConnectionOver`（假 dial 先拒后通，看得见 connecting 与 offline）、`TestRealClusterReconnect`（真连接重连后行回来）、`TestRealClusterKubeconfigList`（两个文件合并出两个 context，用第二个连上真集群取到 28 个 Pod）。
- **内存**：连集群的真窗口工作集 95.5 / 95.8 / 95.8 MB（6 / 10 / 15 秒），与 v1.2 之前一致。

---

### 8.12 拖拽重排与复制日志行（v1.5）

```
Hotbar ─► Column 铺行，每行自己 .Drag(pinDrag(i))；目标行 ui.Drop[pinDrag]/ui.DragOver[pinDrag]
    ├─ 落在某条上 → 插到它前面；落在列表下方空白 → 放最后
    ├─ Alt+↑ / Alt+↓ → 移动当前标签对应的那条（键盘等价物）
    └─ 顺序写回 internal/store（按 context），重启还在
标签条 ─► 每个标签 Row.Drag(tabDragIndex(i))，同一个 Row 接收 drop；左侧竖线标落点
    ├─ 落在某标签上 → 插到它前面；落在 + 之后的空处 → 放最后
    ├─ 中键按下 → 关掉该标签（最后一个不关）
    └─ 顺序只在运行时：标签本身不持久化，所以顺序也不持久化
```

- **两处 v0.10.0 的坑**（详见 `AGENTS.md` §6）：`ListState.Reorder` 只在列表贴着窗口原点时算对落点（Hotbar 在侧栏底部，实测静默不触发）；`ui.List` 的行拿不到自己的 press，行上挂 `Drag` 不生效。所以 Hotbar 从 `ui.List` 改成 `ui.Column` 铺行，行自己当拖拽源。代价是 Hotbar 失去列表的键盘导航，用 `Alt+↑↓` 补上。
- **不同来源用不同类型**：引擎按值类型匹配 drop，`pinDrag` 与 `tabDragIndex` 分开，否则拖标签经过侧栏会被当成在挪 pin。
- **中键关标签是按下即关**，不是松开才关：v0.10.0 只在按住期间告诉按的是哪个键（`PressedButton`），没有"松开"的元素级查询；按下即关是这个 API 下唯一确定的行为。
- **复制日志行**：选择按环形缓冲里的行号记（不是行下标），新行追加或旧行丢弃都不会让选择指到别的行；复制按表格顺序、行首时间戳跟 `Timestamps` 开关走、自己插的分隔线不复制。`Ctrl+Shift+C` 只在 Dock 当前标签是日志时生效——终端标签下这个键归终端自己（选中即复制）。
- 测试：`hotbar_drag_test.go`（拖拽重排 + 持久化 + Alt 键盘 + 未固定的提示）、`tabs_drag_test.go`（拖拽重排 + Ctrl+数字跟新顺序 + 中键关闭 + 最后一个不关）、`logs_copy_test.go`（顺序/时间戳开关/无选择/行被丢弃/跳过自带标记）。拖拽过程拍不到截图，`build/v15-arranged.png` 是重排后的结果。

### 8.13 分屏（v1.6）

**两个 pane，一份实时状态。** 窗口可以并排显示两组标签（`Ctrl+\` 开关，分隔条拖动改比例，双击回 50%）。真正贵的地方不是那个控件——`ui.Split` v0.10.0 一直有，当初卡住 M1 的是另一个 API `ui.SplitSecond`——而是**根状态**：视图代码在 100 多处读 `s.kind`/`s.rows`/`s.shown`。所以 pane 之间不复制这套状态，而是**换着用**：

```
State          views/tabIdx/viewState  ← 窗口正在作用的那个 pane（视图代码照旧读这几个）
panes[2]       {views, tabIdx}         ← 另一个 pane 的标签停在这里
drawPane(i)    i 是当前 pane → 直接画
               i 不是 → 把当前 pane 的标签存进 panes[active]，载入 pane i，画，再换回来
```

- **换 pane 不在帧中间做**：一帧里一半画 A 一半画 B 会让 `s.rows` 指向错的行。点击只记 `pendingPane`，下一帧开头（`runPending` 之前）或对话框绘制之前换。打开对话框的那次点击也在 `applyPendingPane` 里先换 pane，所以对话框画的是点到它的那个 pane 的状态。
- **焦点跟着控件走**：mygo 的焦点是元素级的，pane 不拦截键盘。哪个 pane 的表格拿到焦点、或哪一行被点了（`rowIdx` 变了），那个 pane 就成为 active；`Ctrl+Shift+1/2` 是显式版本。窗口级 action（`Ctrl+W`、日志、删除确认）都作用于 active pane。
- **两个 pane 各自读集群**：`Connection` 的 watch 池本来就是按 `(kind, namespace)` 存的，v1.6 加了 `Warm(kind, ns)`（确保池里有这条 watch，但不把它变成窗口读的那条）和 `TakeOf(kind, ns)`（取不是当前 watch 的行）。同一资源同一命名空间的两个 pane 共用一条 watch，行是同一份切片；不同资源就各读各的，池上限 6 条照旧。inactive pane 每帧 `Warm` + `TakeOf`，有变化就标脏，切过去不白屏。
- **关分屏不丢标签**：右侧标签并到左侧，同 kind + 同 namespace 的重复标签只留一个。分屏开关与比例写进 `settings.split` / `splitPct`，重启还在。
- **窄 pane 按优先级选列（v1.7）**：v1.6 把列宽乘 0.7，表头被截成 `R…`、最后一列还会跑出 pane。现在每种 kind 给每列一个优先级（`columnDef.Priority`：0 名字必留、1 是扫状态用的 Status/Ready/Desired、往后是细节），pane 每帧量出自己实际的宽度（`noteTableWidth`：窗口宽减侧栏与两条分隔线，再乘比例，开着详情面板再减抽屉），`fitColumns` 按优先级把放得下的列装进去，放不下的整列收起来，而不是把每列压窄。列集按「kind + 命名空间 + 隐藏列代数 + 取整后的宽度预算」缓存，拖动分隔条会重算；用户手动隐藏的列永远不出现。整窗不分屏时预算为 0，行为与以前一样（全列、自然宽度）。
- **两条路都在**：宽屏保持原列宽，窄 pane 用窄版列集，来回切分屏不会改动用户的列设置（自动收起只是这次显示的选择，不写进设置）。
- **标签可以拖到另一个 pane（v1.7）**：拖拽值带上是哪个 pane 的哪个标签（`tabDragIndex{pane,index}`），落在另一侧标签条上就移过去，落在某个标签上就插到它前面。两个 pane 的标签不是视图代码正在读的那一份，所以移动和切 pane 一样推迟到帧结束（`pendingMove` → `applyPendingMove`）。目标 pane 已经显示同一 kind + 同一命名空间时，拖过去的标签并进那个标签（和 `openView` 的「同一资源只有一个标签」一致），不会并排出现两个一模一样的标签。源 pane 最后一个标签被拖走时它没东西可显示，窗口自动退出分屏、保留其余标签（`collapseToPane`）。
- **每个 pane 记住自己显示什么（v1.7）**：`settings.panes` 存左右两个 pane 各自的 kind 与命名空间，重启后左右回到各自资源；老配置没有这一段时右侧仍按窗口当前 kind 打开；文件里是一个本版本已经没有的 kind 时同样退回。别的集群留下的命名空间对两个 pane 的标签都做清理（`dropForeignNamespaces` 现在遍历两条标签条）。
- **按需读的页（v1.7）**：集群指标页读的是整个集群，两个 pane 的数字一样，所以 inactive pane 直接画它。Helm 表是一个命名空间的 release、由窗口为 active pane 读的，只有 namespace 相同时才在另一侧显示，否则给一页说明「为什么现在是空的、怎么让它读」（`Ctrl+Shift+N` 或按钮），而不是一张空表或一句像错误的提示。
- **Dock 是窗口级的**：日志/终端/转发的标签不跟 pane 走。分屏时标签前有一个圆点，左 pane 是强调色、右 pane 是警示色，鼠标悬停说明它来自哪个 pane；点该标签会把那个 pane 变成 active，于是窗口回到开这个日志的表格。
- **窄窗一条规则（v1.8）**：列优先级不再只用于分屏。`columnBudget` 在单 pane 时也算（窗口宽减侧栏与一条分隔线、开着详情面板再减抽屉），宽回来的结果与以前完全一致；`noteTableWidth` 两种形态都量，所以「窗口被拖窄」和「分屏半宽」是同一件事。
  - 光有预算还不够：`ui.Table` 里有一条没有宽度的列时，整张表按 **flex** 布局，名字列会抢走余量、把最后几列顶出窗口（实测窄窗 900 DIP 时 Restarts 被切、Age 完全看不见）。所以有预算时**给每一列都定死宽度**：名字列拿「预算减其它列」的剩余，其余按各自宽度。
  - 表格右边留 `tableColumnChrome + tableEdgeInset`（12 + 10 DIP）的边距，最后一列落在窗口内侧而不是贴着边——贴边的值读起来像被截断。
  - 动态列（CRD）`priority > 0` 的列在最窄时最先让位（kubectl 只在 `-o wide` 打它们），名字与命名空间最先保留。列顺序菜单里调优先级没做（成本大于收益）。
- **键盘移动标签（v1.8）**：`Ctrl+Shift+←/→` 把当前标签移到另一个 pane 的末尾，等价于拖到对侧标签条（含「目标已有同资源就合并」「源 pane 变空就合回一个 pane」）；单 pane 时状态栏说明要先 `Ctrl+\`。命令面板里有同名命令（`action:movetab`），只在分屏时出现。
- 实测：`TestRealClusterSplitPanes`（Pods 与 Deployments 各一 pane，行数与 client-go 直接列出来的相同、池里 2–4 条 watch、过滤互不影响）；分屏启动工作集 **95.5 MB**（与不分屏时同级）；截图 `build/v16-split.png`、`build/v17-narrow.png`、`build/v18-narrow.png`（900 DIP 单 pane：六列完整）、`build/v18-narrow-wide.png`（1440：七列）、`build/v18-narrow-move.png`（键盘移标签后的两个 pane）。

### 8.14 选中行的淡底与可折叠的 Catalog（v1.11.1）

**表格的选中行为什么不直接改控件。** `ui.Table` / `ui.List` 用 `ui.Selected` 把选中行整块填成主题 Accent，v0.10.0 没有 per-row 的样式钩子（`CellsStyle` 只在 `CellSelect` 下生效，那会把行点击改成单元格游标，窗口的多选、Enter 开详情都会跟着变）。所以整张表在 `ui.Themed(c, selectionTheme(c.Theme()))` 的子树里构建：那份主题把 `Accent` 换成它自己的 tint（26%）、`AccentText` 换成正文色、`InactiveAccent` 换成更淡的 tint（约 12%），`Focus` 保留真强调色。于是

- 选中行 = 淡底 + 正文色文字，不再是整块饱和色，也不会整行反白；
- 名字列前面另画 2px 真实强调色竖条：每行都留出这个位置，选中才上色，所以选中不会让文字左右跳；
- 窗口失焦时用更淡的 tint，仍然看得清（`TestFullScreenShot` 出 `paper-full-unfocused.png` 作证据）。

**代价写清楚**：表头的排序箭头与列宽拖拽边也读 Accent，在这份子树里一起变淡；`ui.Themed` 的 `Background` 若是不透明色会多一层合成层，用 `ui.Transparent` 避开。这两条都是 v0.10.0 单 Accent 字段的限制，不是可以绕过的实现细节。

**Catalog 默认折叠。** 分组（WORKLOADS / NETWORK / CLUSTER / HELM 与每个 CRD group）打开时只显示标题与 ▾/▸；CLUSTERS 与 HOTBAR 不折叠。展开状态按分组名存 `settings.expandedGroups`（默认空 = 全折）。实现要点：

- 折叠时**不构建**该分组的 `ui.List`，键盘焦点顺序里也就没有它（不是画出来再隐藏）；
- 标题是一个可点的 `ui.Row`（`OnClick` 切换），`Label` 给无障碍与测试用；
- 从 Hotbar / 命令面板 / 标签切到某个 kind 时**不强开**它所在的分组，而是把标题显示成 `WORKLOADS · Deployments`——不改变用户折叠过的状态，也让人知道窗口现在在哪个分组里（选 (b) 的理由：强开会把「我折起来了」这个决定反复推翻）；
- `Ctrl+T` 的键盘走查是例外：它会临时打开全部分组（`catalogWalk`，不写回设置），因为键盘只能走已经打开的列表；选中一个 kind 后这次走查结束。



## 9. 安全模型

没有 webview，也就**没有页面与进程之间的信任边界问题**——UI 与数据在同一个进程里。剩下的约束：

1. **凭据不出内存**：token / client 证书 / exec 插件凭据只存在于 client-go 的 rest.Config 中，不写日志、不落盘、不进错误提示
2. **本地只存非敏感数据**：配置存 `%APPDATA%\Kubelens\config.json`（异步原子写），只有偏好、最近集群、热键栏、列设置、Prometheus 地址。**不用 SQLite**：这些数据没有要查询的历史，而 SQLite 要么带 cgo 要么为纯 Go 驱动多背几 MB，对不到 30 MB 的包体不划算；等真需要操作日志/历史查询时再评估（届时只换 `internal/store` 的实现，上层不动）
3. **命令注入**：终端命令以参数数组传给 `kubectl`，不经 shell 拼接；ns/pod 名先校验合法性
4. **写操作留痕**：apply / delete / scale / restart 记本地操作日志（谁、何时、哪个对象、fieldManager）
5. **可选的敏感信息遮蔽**：Secret 详情默认只显示 key 列表，值需显式点开

---

## 10. 性能设计

目标（Windows / 1k Pod 集群）：

| 指标 | 目标 | 依据 |
|---|---|---|
| 冷启动到窗口可见 | < 1 s | 无 webview；counter 示例即时 |
| 内存 | Go 堆 ≤ 10 MiB（连集群 + 详情 + 4 万行日志环）；工作集只在同一显示环境下横向比 | 见 §10.1d：工作集含 GPU 后备缓冲，随显示环境可差 20 MB |
| 空闲 CPU | ≈ 0% | 框架"settled window 不请求帧、不设定时器" |
| 1 万行列表滚动 | 60 fps | 官方基准：百万行列表 14.5 µs/帧、0 分配 |
| 每秒 500 个 watch 事件 | 不掉帧 | 更新合并（§4.2）把 N 次 Update 压成 1 次/帧 |
| 明细包体 | v1：安装包 < 10 MB；v1.1：裸包 < 30 MB | 16 MB 示例 + client-go；实测构成见 §10.2 |

纪律：视图里不做重活；列表只存行模型；日志用环形缓冲；informer 用 LRU。

**启动内存（M3a 实测，M3 起每步都要量）**：空窗口连上 `docker-desktop` 后工作集 **95–96 MB**（M2 收尾时 94.7–95.0 MB）。两个坑，已处理：

1. **启动后要一次性 `debug.FreeOSMemory()`**（拨号 goroutine 里发完结果后）。discovery 会读全部的 APIResourceList 与 CRD 定义，临时堆活下来后 Go 的 GC 目标（GOGC=100）会把常驻堆抬到两倍，空闲工作集就从 95 涨到 105–125 MB。把这段突发用完的页还给系统后回到 95–96 MB。
2. **不要在第一帧之前 `Invalidate`**。窗口刚起来时从后台请求一帧会多分配一整块后备缓冲（1440×900@2x ≈ 20 MB），之后不回收。所以 discovery 放在拨号里同步做完，而不是连上后再异步补一帧。

### 10.1 M4 实测：一万行、watch 与内存的构成

口径：`KUBELENS_PERF=1 go test ./internal/app -run TestTenThousandCosts`（离线，`ui.NewTester` 无窗口渲染，scale 1，1440×900）、`KUBELENS_CLUSTER=1 go test ./internal/app -run TestRealClusterWatchLatency`（真集群 `docker-desktop`）。数字是这台机器（Windows / Docker Desktop 单节点）的实测值，不是估算。

| 项目 | 实测 | 说明 |
|---|---|---|
| 1 万行首帧 | **19–20 ms** | 含布局与绘制；只有可见行进绘制 |
| 排序（点表头） | 名字 1.1 / 命名空间 3.6 / 状态 3.2 / Ready 5.9 / 重启 2.7 / 年龄 5.2 ms | 一次性，不在帧路径上 |
| 过滤（逐键输入） | 平均 **1.2 ms**，最差 3.6 ms | 每次键击一次全表过滤 + 排序 |
| 滚动 1000 帧 | p50 **4.00** / p95 7.50 / p99 9.71 / 最差 **11.41** ms，超过 16 ms 的帧 **0** | 1000 帧全部重绘（用帧指纹确认不是空转） |
| 行内存（v1.1 前） | **465 B/行**（1 万行 ≈ 4.5 MiB） | `Row` 带一个 7 项 `map[string]string`，name/namespace/status 还各存两遍 |
| 行内存（v1.1 后） | **212 B/行**（1 万行 ≈ 2.1 MiB） | 单元格按 kind 的 `Schema` 排成 `[]string`，共享部分只存字段 |
| 表格 + 一帧的堆 | 1102 → **867 B/行** | 其中 518 B/行是 1440×900 的帧缓冲，不是行 |
| watch → 表格 | **5–6 ms**（建一个 Pod 到行出现，三次） | 200 个 Pod 同时出现：表格 8.9 s 内到齐（瓶颈在调度），单帧 flush 最慢 **2.2 ms** |
| 工作集 | 连上集群 **95.5 MB**；无集群（空 kubeconfig）**90.9 MB** | 差 4.6 MB 是 client-go + discovery + 缓存行 |
| GOGC 20 / 50 | 95.8 / 95.9 MB | 调 GC 没用：内存是常驻结构，不是垃圾 |

结论与纪律：

- **十万行以内不需要为性能改架构**。排序与过滤都在「变脏才做」的路径上（`State.refresh` 按 `rowsDirty`/query/sort 记账），视图每帧只画可见行。
- 视图里唯一的每帧分配是表格列切片，已改为按 `(kind, namespace, 隐藏列代数)` 缓存（`State.columns`），并有测试盯着「同一张表不许建两次」。
- 剩余 4.5 MB 余量不建议再挤：后备缓冲 19.8 MB 是 GPU 表面的固有开销，调 GOGC 无效。要再降只能动 mygo 的渲染层，不属于本项目范围。
- **行内存已按 v1.1 的重写落地**：`Row` 不再带 map，单元格按 `model.Schema` 的顺序存在 `[]string` 里；`name`/`namespace`/`status` 只存字段，`Value` 先答这三个再查 schema。一行 465 → **212 B**（−54%），排序与滚动帧时间持平或更好。
- **量法本身要小心**：把「只建行」的内存测量塞进 `TestTenThousandCosts` 开头时，滚动最差帧从 11.4 ms 变成 17.0 ms（可复现）——那是这段测量自己的分配历史改了后面帧的堆布局，不是行结构变慢。所以它现在是独立的 `TestTenThousandRowBytes`，两个测试互不影响。

### 10.1c 内存构成（v1.11.1，现测）

`KUBELENS_CLUSTER=1 KUBELENS_MEMORY=1 go test ./internal/app -run TestMemoryBreakdown -v` 只读堆、不画帧（离屏一帧自己就要约 6 MiB 的帧缓冲，会把每一步都淹掉），在真集群上得到：

| 窗口的状态 | 堆 | 相对上一步 |
|---|---|---|
| 还没连集群 | 2.11 MiB | — |
| 连上（informer + 行模型 + 列缓存） | 2.75 MiB | +0.64 |
| 详情面板打开 | 2.96 MiB | +0.21 |
| 日志环形缓冲装满 4 万行 | 7.59 MiB | +4.63 |
| 分屏（第二组标签） | 7.60 MiB | +0.01 |

结论：**日志缓冲是唯一按使用量增长的常驻项**（约 119 B/行，4 万行 ≈ 4.7 MiB），分屏本身几乎不额外占堆（同一份行切片，两个 pane 共用 watch）。OS 层的工作集另有约 20 MiB 的 1440×900@2x 帧缓冲，加上 client-go 的传输缓冲与 GC 余量。

同一窗口在同一台机器上现测工作集 **106.1 MB**（改动前）／**106.8 MB**（本次改动后，A/B 各构建一次），都高于 100 MB 的目标线；这与 v1.11 记录的 97.8 MB 相差约 9 MB，最可能是显示缩放/GPU 合成路径不同（工作集含 GPU 共享内存）。所以：**这条线的结论要么按同一测量环境重新标定，要么先做真正的内存优化再谈 100 MB**，不要拿两次不同环境下的数字互相证明。

### 10.1d 内存口径（v1.11.2 定标）

工作集不是代码能直接控制的量：它含 GPU 后备缓冲、驱动与合成层的共享内存，随分辨率、缩放与显卡路径变化。同一份代码在两种显示环境下可以差 13 MB（v1.11.2 现测 119.6–119.9 MB，v1.11.1 记 106.1–106.8 MB，v1.11 记 97.8 MB），谁也不比谁“更真”。所以目标改成三条可复现的口径：

| 口径 | 预算 | 怎么量 | 为什么是它 |
|---|---|---|---|
| **Go 堆** | 连集群 + 详情面板 + 4 万行日志环 **≤ 10 MiB** | `KUBELENS_CLUSTER=1 KUBELENS_MEMORY=1 mise exec -- go test ./internal/app -run TestMemoryBreakdown -v` | 代码唯一能直接控制的量；现测 **7.65 MiB**，余量 2.35 MiB |
| **工作集** | 不做绝对阈值；同一环境下三次波动 ≤ 5 MB，改动前后同环境对比不涨 | `pwsh -NoProfile -File tools\measure-memory.ps1`（同一构建、可见窗口、15 秒采样、三次） | 只能横向比；跨环境比会把 GPU 差异当成回归 |
| **日志环** | 4 万行上限（约 4.7 MiB，119 B/行） | 同 `TestMemoryBreakdown` | 唯一随使用增长且无上限（除它自己）的常驻项 |

判断规则：

- Go 堆超预算，或比上一次同口径高 10% 以上＝**回归**，必须解释或回退。
- 工作集差异超过 5 MB 时，先确认测量环境一致（分辨率、`LogPixels`、显卡、窗口是否可见、采样时刻），再当回归；不一致就重测，不要下结论。
- 不再把「工作集 < 100 MB」当硬指标：这台机器的显示环境本身就会让它过线，写死数字只会制造假警报。

v1.11.2 现测（同一构建、同一窗口、三次，`display 1707x1067`、GPU `GameViewer Virtual Display Adapter`、15 秒采样）：

| 运行 | 工作集 | 私有字节 |
|---|---|---|
| 1 | 119.6 MB | 128.3 MB |
| 2 | 119.9 MB | 129.0 MB |
| 3 | 119.8 MB | 128.9 MB |

Go 堆（同一构建）：未连接 **2.12** / 连集群 **2.79**（+0.67）/ 开详情 **3.00**（+0.21）/ 4 万行日志环 **7.65**（+4.64）/ 分屏 **7.65**（+0.00）MiB。结论与 v1.11.1 一致：日志环是唯一按使用量增长的常驻项，分屏不额外占堆。


### 10.1b v1.4 内存余量审计（日志环形缓冲）

真窗口连集群的空闲工作集：**95.0 / 95.0 / 95.1 MB**（8/12/16 秒，`build/windows-amd64/Kubelens.exe`，临时 `KUBELENS_CONFIG`）。离 100 MB 只剩 5 MB，所以这一轮量了唯一会随使用无限长起来的东西——日志环形缓冲：

| 项目 | 实测 | 结论 |
|---|---|---|
| 每行成本 | **119–122 B/行**（含字符串头、行数据与 `shown` 下标） | `TestTheFilledRingCostsWhatItCosts`，`KUBELENS_MEMORY=1` 才跑 |
| 10 万行上限 | **11.6 MiB** | 装满一个日志标签：95 + 11.6 ≈ 106.6 MB，顶破预算 |
| 4 万行上限（采用） | **4.5 MiB** | 装满仍在预算内；真实夹具 pod 每秒一行、已写 6.6 万行，说明上限确实会被碰到，而 4 万行仍是 11 小时的量 |

同时核对过的其它常驻结构：watch 池 6 条（超出按 LRU 真关）、表格列缓存按 kind、指标面板每页只留当前窗口的序列、命令面板最近记录 12 条——都没有随使用无限增长。结论：**这一轮唯一的便宜省法是下调日志上限，做了；其余没有便宜的能省，不加戏**。

### 10.2 包体的构成（到不了 30 MB 的原因，v1.1 复核）

`go tool nm -size` 对**未加 `-s -w` 的调试构建**（55.1 MB）按符号归类，`T/R/D` 段合计约 34 MB。发布构建 `mygo build` 默认已带 `-s -w -trimpath`，去掉的调试信息约 16.5 MB。v1.1 收尾时的产物：`Kubelens.exe` **39,075,840 B（37.3 MiB）**、安装包 **10,165,580 B（9.7 MiB）**、`ghostty-vt.dll` 2.1 MiB。

调试构建里最大的几块：`runtime.pclntab` 10.06 MB、类型元数据（`type:*`）4.49 MB、`go:func.*` 1.86 MB、`go:string.*` 0.93 MB、`runtime.rodata` 0.93 MB、mygo 的代码 3.32 MB、`k8s.io/api/*` 的符号合计 **7.32 MB**、client-go/apimachinery 的代码 1.39 MB。

`k8s.io/api` 的 7.32 MB 按组拆开（MB）：

| 组 | 大小 | 组 | 大小 |
|---|---|---|---|
| core | 1.72 | extensions | 0.26 |
| resource（DRA，3 个版本） | 1.08 | rbac | 0.23 |
| admissionregistration | 0.58 | certificates | 0.21 |
| apps | 0.54 | authorization | 0.18 |
| flowcontrol | 0.46 | autoscaling | 0.17 |
| storage | 0.38 | batch | 0.15 |
| scheduling | 0.33 | 其余（authentication/discovery/node/coordination/lifecycle/policy/events/…） | 0.5 上下 |
| networking | 0.30 | | |

窗口真正用到的组是 core + apps + batch + networking + autoscaling，合计 **2.88 MB**；其余 **4.44 MB** 是链接进来却从不发请求的类型。

**v1.1 试过的那条路：换成分组 typed client。结论：不行，已撤回。**

把 `kubernetes.Interface` 换成 `k8s.io/client-go/kubernetes/typed/{core,apps,batch,networking}/v1` 四个 typed client（并把 exec/attach 的参数编码换成自己注册的 core/v1 scheme），构建从 37.3 MiB 降到 **36.6 MiB（−0.7）**，但 `go list -deps` 里 **所有 API 组仍在**。原因：client-go 的每个生成 client（`typed/core/v1/core_client.go` 等）自己在包级 import 了 `k8s.io/client-go/kubernetes/scheme`，而那个包把每个 API 组都注册一遍——只要用到任一生成 client，全部类型就被链进来。−0.7 MB 省掉的是 clientset 那个包的代码，不是类型。既然目标（砍掉没用到的组）达不到，这层改动就只为 1.9% 的包体增加一个抽象，已回退。

剩下能走的路线与代价：

| 路线 | 收益 | 代价 | 结论 |
|---|---|---|---|
| 手写 REST 客户端（`rest.Interface` 直接拼资源 URL，绕开生成 client 的 scheme） | ≤4.4 MB + 一部分类型元数据 | 10 种资源的 list/watch/delete/patch/logs/exec/forward 全部自己拼 URL 与解码，丢掉生成代码的正确性，200 多个测试要重验；只是为体积换正确性 | 不做，除非将来有硬性体积指标 |
| 内置资源全改 dynamic client | 约 7 MB | 丢编译期类型检查、行模型手写字段提取、informer 换 unstructured（内存更高） | M4 已否决 |
| UPX 压缩 exe | 约 60–70%（~12 MB） | 杀软误报、启动解压、delta 更新失效 | 不采用 |
| 安装包再压 | — | 已经是 NSIS lzma，9.7 MiB | 已达标 |

因此：**在保留类型安全和现有架构的前提下，30 MB 不可达**。v1 的包体验收是「安装包 < 10 MB + 装出来的 exe 与 dll 能跑完整功能」，这条已经做到（见 §11 的安装验证）。

- **术语更正**：产物不是「单文件」——`Kubelens.exe` + `ghostty-vt.dll`（终端用的原生库，运行期从 exe 旁边加载）。安装包会把两者都装到同一目录（mygo 打包 stage 目录下所有文件），裸 exe 单独拷走则需要 dll 在旁边。DESIGN 里旧的「单文件/单二进制」说法已按此修正。

### 10.3 规模与多集群（v1.2 补测）

口径：`KUBELENS_PERF=1 go test ./internal/app -run TestThousandPodsCosts`（1000 个 Pod、假 API server、真的 client-go HTTP + informer + 表格）、`KUBELENS_CLUSTER=1 go test ./internal/app -run TestRealClusterTenContexts`（真集群、10 个 context）。

| 项目 | 实测 | 说明 |
|---|---|---|
| 1000 Pod：连接 + list + synced | **21.4 ms** | 走真 HTTP、真 informer |
| 1000 Pod 首帧 | **17.2 ms** | 与 1 万行的 19 ms 同一量级 |
| 管线内存（informer 解码对象 + 行模型） | **3512 B/Pod**（1000 个共 3.4 MiB） | 行本身 212 B，其余是 client-go 缓存里的对象 |
| 画第一帧新增 | **4789 KiB** | 1440×900 的帧缓冲等，与行数无关 |
| 排序（1000 行） | **≤0.5 ms** | 六列全试 |
| 过滤（逐键） | 平均 **0.4 ms**、最差 **0.5 ms** | |
| 突发 1000 个 ADDED | **10 帧**消化完，最坏单帧 **2.51 ms** | 每帧一次重建，与事件数无关 |
| 10 个 context 依次切换 | **81–104 ms/次** | 含 discovery |
| 10 个 context 走完 | goroutine **14→14**、堆 **2820→2893 KiB** | 不随切换增长 |
| 单 context 看 8 种资源后 | watch 池 **6** | 上限生效 |
| 切回第一个 context | 重新拨号（无跨 context 缓存） | 有意为之 |

这段有三件事说清楚：

1. **1k Pod 是假 API server 上的**（真的 client-go HTTP 与 informer，假的是对象来源）。本机单节点能真实调度的是 200 个 Pod（§10.1），再多就是在压调度器而不是压我们，所以这条不往真集群上加。
2. **10 个 context 都指向同一个集群**：量的是窗口自己的连接churn、标签语义与 watch 池，不是十个真实集群同时在线的带宽与内存。
3. **这次顺带查出一个真 bug**：HTTP/2 下每个被离开的 context 留下一条连接与一个 goroutine（上面写的 8 socket / 6 goroutine），五秒不回落；改成 HTTP/1.1 后归零。修法与理由见 §7.7。

---

## 11. 打包与分发

- `mygo build` 产出各平台的应用文件：Windows 上是 `Kubelens.exe` 加运行期加载的原生库 `ghostty-vt.dll`（终端用），安装包把两者一起装；**web 窗口才需要 WebView2，我们用原生 UI，不依赖**任何额外运行时

### 11.1 代码签名（1.9.0）

- 证书：`tools/new-signing-cert.ps1` 生成自签 CodeSigning 证书（CN=Kubelens Dev，3 年），导出 `build\signing\kubelens-codesign.pfx`（密码在 `password.txt`）、`kubelens-codesign.cer`（给同事导入受信任根）与 `thumbprint.txt`。**这些都不进仓库**（`build/` 已忽略）。
- 构建：`tools/build-signed.ps1` 先确保证书存在，把 `MYGO_WINDOWS_CERTIFICATE_PASSWORD` 设好，把 App Certification Kit 目录前置到 `PATH`（这台机器没有标准 Windows SDK 的 `bin\10.*\signtool.exe`，Kit 里那套可用），然后 `go tool mygo build`，最后用 `Get-AuthenticodeSignature` 核对 `Kubelens.exe` 与安装包的签名者指纹与证书一致。
- `mygo build` 会连 `ghostty-vt.dll` 与 `Uninstall.exe` 一起签（NSIS ≥3.08）。
- 自签证书未导入根时签名状态是 `UnknownError`，所以脚本判据是「有签名 + 指纹一致」，不是 `Status == Valid`。要没有"未知发布者"，要么导入 `.cer`，要么换成商业证书（只需改 `mygo.json` 的 `windows.certificate` 与密码环境变量）。

### 11.2 自动更新（1.9.0）

- 机制是 mygo 的 Ed25519 签名更新：`mygo keygen` 出密钥对，`updates.publicKey` 编进应用，`updates.privateKey`（`build/signing/mygo-update.key`）在构建时签归档与清单；安装版只接受配对签名的更新。**私钥丢失 = 已安装客户端永久收不到更新**。
- 应用侧：`internal/app/update.go` 只认一个 `Updater` 接口（Environment/CurrentVersion/Check/Relaunch + `PendingUpdate.Install`），`internal/shell/update.go` 是唯一实现（mygo 的 `Updater`/`App.Relaunch`）。设置页 UPDATES 段与命令面板 `Check for updates…` 是入口；启动后后台查一次，失败只写日志不抢状态栏。
- 源：`updates.url` 目前是占位值 `https://updates.kubelens.invalid/kubelens`（mygo 要求 https）。`KUBELENS_UPDATE_URL` 覆盖一次运行，`internal/shell` 的 `httpSource` 实现 mygo 的 `UpdateSource`：取 `update-<target>.json`，并把清单里指向别的 host 的归档 URL 重写成同一源下的文件名，所以为公网源构建的包可由本地目录供出。
- 测试工具：`tools/feedserver` 是 HTTP 文件服务器；`tools/verify-update.ps1` 装旧版 → 带 `KUBELENS_UPDATE_URL` 跑 `KUBELENS_SELFTEST=update` → `KUBELENS_SELFTEST=version` 断言新版本 → 核对签名 → 卸载，另有 `-ExpectFailure` 模式验「用错私钥签的更新会被拒」。
- 自检为什么写在 main 里：窗口化构建没有 stdout，答案写进 `KUBELENS_SELFTEST_OUT`，退出码表达成败；`version`/`update` 两个模式就是为此加的。

**安装包实测（M4c，`tools/verify-install.ps1`，15 项检查 0 失败）**：脚本先构建，然后静默装进一个临时目录（`/S /D=<临时目录>`，不动本机已装的那份，检测到已有安装就直接拒绝运行），装完核对 `Kubelens.exe`、`ghostty-vt.dll`、`Uninstall.exe`、`HKCU\...\Uninstall\com.example.kubelens` 与开始菜单快捷方式；接着让**装好的那份**回答两个只有它能回答的问题——`KUBELENS_SELFTEST=ghostty` 加载 exe 旁边的 libghostty-vt、`KUBELENS_SELFTEST=exec` 经 SPDY 在 `kubelens-test/talker` 容器里真跑一条命令；最后静默卸载，核对目录、注册表项、快捷方式全部消失。

自检为什么要有：窗口化构建没有 stdout，GUI 进程里谁也看不到打印；把答案写进 `KUBELENS_SELFTEST_OUT` 指定的文件、用退出码表达成败，脚本才读得到。这也顺手证明了「dll 在安装目录里能加载」这条以前只能靠推理的结论。

---

## 12. 里程碑

> 估算基于"1 名熟练 Go 开发者全职"，量级参考。

### M0 · 骨架打通（1 天）
- [ ] `mygo init -template native` 初始化，`mygo.json` 配应用名/标识/版本
- [ ] 根状态 + 路由 + 一页假数据表格跑起来（验证 `ui.Table` 手感）
- [ ] `internal/shell` 适配层 + `internal/kube` 空壳
- **验收**：`mygo dev` 热重启可用，`mygo build` 出单文件，应用能列出本机 kubeconfig 的 context

### M1 · 只读浏览（1–2 周）
- [ ] 多集群连接、命名空间切换
- [ ] 核心资源表格（Pod/Deploy/STS/DS/Job/CronJob/Service/Ingress/Node/Event）
- [ ] informer 缓存池 + 更新合并 + 搜索过滤 + 排序
- [ ] 详情页 + 只读 YAML（`ui/editor` 只读模式）
- [ ] Hotbar（固定资源/命名空间，可自定义图标与颜色，拖拽排序）
- [ ] 表格列设置（按资源类型记忆）
- **验收**：真实集群下 Pod 列表秒级刷新，1 万行滚动不卡

### M2 · 操作与流（完成）
- [x] 日志 tail（多容器、init 容器、子串与正则过滤、命中高亮、暂停、环形缓冲 4 万行、安静容器即时出线、上一轮日志分隔线、存盘）
- [x] 内嵌容器终端（**libghostty-vt** + `remotecommand` SPDY，不经 kubectl；resize 走 `TerminalSizeQueue`）
- [x] Port-forward 会话管理（`tools/portforward`，绑 127.0.0.1 与 ::1，端口占用先说）
- [x] 删除 / 扩缩容 / 滚动重启（都带对话框；删除要打名字）
- [x] YAML 编辑 → dry run（`DryRun: [All]`）→ `editor.DiffView` → server-side apply（`kubelens`）
- [x] 新建资源（9 种模板，走同一条 dry run → diff → apply）
- **验收**：排障闭环（看 Pod → 日志 → 进容器 → 转发端口）全在应用内完成 ✅（真集群 docker-desktop 上逐项跑过）

### M3 · 通用化（完成）
- [x] discovery + dynamic client 支持任意 CRD
- [x] `additionalPrinterColumns` 动态列
- [x] 事件页 + 指标图表（`internal/app/events.go` / `metrics_view.go` + `internal/metrics` + `ui/chart` + Prometheus HTTP API）
- [x] 多标签页、系统托盘、快捷键（`internal/app/tabs.go` / `shortcuts.go` / `internal/shell/tray.go`；关窗收进托盘，`Ctrl+Q` 或托盘菜单退出）
- [x] informer 缓存池 + LRU（6 个槽，按 (kind, namespace) 缓存，切回一帧出数据）
- [x] 本地偏好（`internal/store`：Hotbar、列设置、上次 context/命名空间、Prometheus 地址）
- **验收**：装个 CRD 不改代码就能浏览（`widgets.kubelens.test` 实测）✅；指标图有数据 ✅（Docker 里的真 Prometheus 3.6.0，`build/m3d-metrics.png`）；事件页跳到对象 ✅（kubelet 的 Failed 事件 → 那个 Pod，`build/m3d-jump.png`）

### M4 · 可发布（1–2 周）
- [x] 安装包与崩溃日志（安装包已装真机实测：`tools/verify-install.ps1` 15/15；崩溃日志见 §4.15 与 `internal/crashlog`。**自动更新与代码签名仍缺**：需要凭证与发布渠道，见 §14）
- [x] 首次启动引导、设置页（`internal/app/pages.go`：欢迎页按 `onboarded` 标记出现；设置页 Ctrl+,，Prometheus 地址 + `Test connection` + 保存，配置文件路径、日志目录与打开、重置、快捷键一览）
- [x] 右键菜单（`internal/app/menus.go`：表格行按 kind、事件行、标签、Catalog、表格空白处；菜单键/Shift+F10 同样可用；菜单动作在帧之间执行）
- [x] 压测（1 万行合成数据 + 200 Pod 真集群；结果见 §10.1、§10.2）
- [x] 视图测试补齐（`ui.Tester`）+ `mygo vet` 进 CI（`mygo vet` 已在 `just ci`；`internal/app` 覆盖率 81.7%，没有低于 60% 的函数，见 AGENTS §12）
- [ ] 包体 < 30 MB：**v1.1 复核后确认不可达**（§10.2：`k8s.io/api` 7.32 MB 里只有 2.88 MB 是我们用到的组，但生成 client 必然经过 `kubernetes/scheme`，换分组 typed client 只省 0.7 MiB 且已回退；手写 REST 或全 dynamic 的代价更大）。裸包 37.3 MiB + `ghostty-vt.dll` 2.1 MiB，安装包 9.7 MiB。v1 的包体验收是「安装包 < 10 MB，装出来的 exe + dll 能跑完整功能」，已达标
- **验收**：可发给同事日常使用（安装包已装真机验证过终端与卸载；仍缺的是人在真桌面瞄一眼托盘图标——本机截屏全黑，只能验到关窗后进程存活、窗口不可见）

**合计：约 9–12 周**产出可用 v1（比原 7–10 周多约 1.5–2 周：按 `docs/UI.md` §5 对齐 Lens 开源核心，新增 Hotbar、表格列设置、新建资源、状态栏与指标页；分屏不做）。

**v1 之后（P1）**：对象级指标增强；chart 仓库管理与新建 release 已在 v1.2 做掉（§8.10）。

### v1.1 · 运维闭环（完成）

- **验收**：Helm 装/升/滚/卸、Service 转发、Node cordon、Attach 都在真集群（`docker-desktop`）上逐项跑过；`KUBELENS_CLUSTER=1` 的 20 个活体用例全过；`just ci` 离线全绿。行内存 465 → 212 B/行之后，滚动帧时间没有退步（p99 10.5 → 9.7 ms）。

- [x] **Helm 管理**（§8.10）：releases 表、详情与 values、Upgrade（dry run → 确认 → 写）、Rollback、History、Uninstall；只跑 `helm` CLI，透传 `--kube-context` 与 `-n`/`--all-namespaces`；真集群装/升/滚/卸全验过
- [x] Service 的 port-forward：client-go 只能连 Pod，所以先读 service 的 selector、挑一个 Running 且 Ready 的 Pod，再把 service port（按号或按名）解析到该 Pod 的容器端口（`targetPort` 是名字时在容器端口定义里查）。Pod 没匹配、没就绪、端口是 UDP 都给明确原话；Dock 里显示 `svc ns/name:port` 并注明 `via pod …`
- [x] Node cordon / uncordon：patch `spec.unschedulable`，对话框按当前状态只说一个方向，状态栏与表格状态（`Ready,SchedulingDisabled`）跟着 watch 变；真集群上对 `desktop-control-plane` cordon 再 uncordon，测试用 cleanup 保证一定恢复
- [x] Attach 到运行中的容器：`remotecommand` 的 attach 子资源（无 TTY，stdout/stderr 合流），Dock 标签 `Attach · pod/container`；没有命令输入框，Detach 只丢流不结束容器（真集群验：Detach 后容器仍 Running、日志继续增长）
- [x] 行内存减半：`Row` 的 `map[string]string` 换成按 kind `Schema` 排列的 `[]string` + 共享字段，465 → **212 B/行**（1 万行 4.5 → 2.1 MiB），排序/过滤/滚动帧时间持平或更好（§10.1）
- [x] 包体 30 MB（可选，§10.2）：**复核后不做**。分组 typed client 只省 0.7 MiB（生成 client 必经 `kubernetes/scheme`），手写 REST 或全 dynamic 的代价大于 4.4 MB 收益；结论、每组的数字与四条备选路线的代价都记在 §10.2
- 边界：Helm 表格没有 watch，靠切标签/Refresh/操作后刷新；Service 转发只走 TCP（kubectl 同样只支持 TCP）；chart 仓库与新建 release 已在 v1.2（§8.10）

---

## 13. 风险与对策

| # | 风险 | 影响 | 对策 |
|---|---|---|---|
| 1 | **`ui` 包 0.x 成熟度** | API 变更、边界 bug | 锁 v0.10.0；调用收敛到 `internal/shell`；先用 gallery 示例跑通全部关键控件再开工 |
| 2 | **自研 Go UI API 的学习曲线** | 前两周边际产出低 | M0 用 1 天做手感验证；表格/编辑器/终端三个组件优先打通 |
| 3 | **复杂交互要自己写**（拖拽分栏、列宽调整、多选操作栏） | 体验打磨慢 | v1 简化布局（固定分栏 + 可折叠侧边）；框架有 drag-and-drop / context-menu 原语 |
| 4 | **需要嵌 HTML 内容时** | 限制 | 逃生通道：`ui` 支持原生窗口里嵌 WebView（在菜单/对话框之下） |
| 5 | **Lens 扩展生态无法平替** | 迁移意愿 | v1 不承诺；后续评估 JS 沙箱（Worker/QuickJS）或干脆不做 |
| 6 | **大集群 informer 内存** | 卡顿/OOM | 按需 + LRU + ns 过滤 + 只存行模型 |
| 7 | **v1 的 exec 依赖 kubectl** | 部署摩擦 | 文档标注；M3 后用 remotecommand 内建 |
| 8 | 跨平台字体/输入法/DPI 细节 | 观感差异 | Windows 为一等公民做验收；macOS/Linux 在 M3–M4 补 |
| 9 | 代码签名证书与更新基础设施成本 | 分发体验 | 先未签名 + 手动更新，用户量起来再投入 |

---

## 14. 待决策（Open Questions）

1. **扩展**：是否兼容 Lens 扩展？需要的话排 v2 还是 v1.5？
2. **目标规模**：面向个人小集群，还是企业多集群（数千节点）？决定缓存与权限模型复杂度。
3. **开源与商业化**：仓库是否开源？影响许可证与签名投入。
4. **平台优先级**：Windows + macOS 先做，Linux 跟随？（建议）

已定：Helm 走 `helm` CLI、v1 之后启动；分屏 v1 不做（均见 `docs/UI.md` §5）。

---

## 15. 参考

- mygo 源码与文档：`D:\work\github\mygo\`
  - 原生 UI 总览：`docs/ui/README.md`
  - 视图模型与主线程：`docs/ui/views.md`（`Window.Update` / `RunOnMain`）
  - 表格：`docs/ui/table.md`｜编辑器：`docs/ui/code-editor.md`｜Diff：`docs/ui/diff-viewer.md`
  - 图表：`docs/ui/chart.md`｜标签页：`docs/ui/tabs.md`
  - 终端插件：`docs/plugins/terminal.md`
  - 配置（`mygo.json`）：`docs/configuration.md`
  - 性能基准：`docs/ui/performance.md`
- client-go：`k8s.io/client-go`
- 对标产品：Lens（MIT）、OpenLens、k9s（终端形态参考）
