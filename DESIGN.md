# Kubelens 设计文档

> 一个用 Go + mygo 构建的跨平台 Kubernetes 管理客户端，目标体验对标 Lens / OpenLens。
> 版本：草案 v0.1 · 2026-11-25

---

## 1. 一句话概括

**Go 进程内嵌 client-go 直连集群，用 mygo 的系统 webview 承载 React 前端，通过类型化 IPC 通信，最终产物是一个十几 MB 的单文件桌面应用。**

---

## 2. 目标与非目标

### 2.1 目标（v1）

| 能力 | 说明 |
|---|---|
| 多集群 | 自动读取 kubeconfig（含 `KUBECONFIG` 多文件合并），列出 context 并切换 |
| 资源浏览 | 核心工作负载（Pod / Deployment / StatefulSet / DaemonSet / Job / CronJob / Service / Ingress / ConfigMap / Secret 元数据 / Node / Event），实时 watch 更新 |
| 资源详情 | 概要、YAML（只读）、事件、容器状态、关联对象 |
| 写操作 | 删除、扩缩容、滚动重启、YAML 编辑后 apply（带 dry-run diff 预览） |
| 日志 | 实时 tail，支持多容器、关键字过滤、暂停 |
| 容器终端 | 打开 Pod shell（v1 用原生终端窗口跑 `kubectl exec`） |
| Port-forward | 建立/停止端口转发，展示本地地址 |
| 通用资源 | 通过 discovery + dynamic client 浏览任意 CRD |
| 桌面体验 | 多窗口、系统托盘、原生菜单与快捷键、深色模式、自动更新 |

### 2.2 非目标（v1 明确不做）

- **Lens 扩展生态**（npm 扩展包、`@k8slens/extensions` API）——见 §13 风险 5
- Helm 图形化管理
- 内置集群创建 / 节点运维
- 多用户协作、审计后端
- 移动端（mygo 支持，但不是本项目重点）

---

## 3. 技术选型

### 3.1 为什么是 mygo，而不是 Electron / Tauri

| 维度 | Electron（Lens 所用） | Tauri | **mygo（本项目）** |
|---|---|---|---|
| 后端语言 | Node.js | Rust | **Go** |
| k8s 生态 | 需打包 `kubectl` 二进制或依赖社区库 | Rust 的 k8s client 成熟度一般 | **client-go：官方、进程内、功能最全** |
| 内存占用 | 数百 MB 起 | 低 | 低（原生 UI 窗口 45–70 MB；web 窗口随 webview） |
| 产物 | 上百 MB（打包 Chromium） | 小（用系统 webview） | **十几 MB 单文件（用系统 webview）** |
| 前端自由度 | React/Vue 任意 | 任意 | **任意（默认 Vite + TS）** |
| 学习成本 | 高（Electron 全家桶） | 中（Rust） | 中（Go + TS，无 cgo） |

**核心论据**：Kubernetes 的官方客户端就是 Go。把 client-go 放进同进程，省掉了 Lens 里"Electron 主进程 ↔ Node 插件 ↔ kubectl 子进程"的整条链路，这是本方案最大的结构性优势。

### 3.2 本机已验证（2026-11-25）

| 项 | 结果 |
|---|---|
| mygo 版本 | **v0.10.0**（2026-11-17 发布，MIT，6.8k star） |
| 源码位置 | `D:\work\github\mygo`（--depth 1，3150 文件 / 44.9 MB） |
| 编译验证 | `go build ./examples/counter-native` ✅ 55 秒产出 **16 MB** 单文件 |
| Go 工具链 | 本机 1.26.5，`GOTOOLCHAIN=auto` 自动拉取 1.27.3（`GOPROXY=goproxy.cn`）✅ |
| WebView2 Runtime | 已安装 158.0.4370.33 ✅（Windows 11 家庭版） |
| Bun | 1.4.4 ✅ |
| 集群工具 | `kubectl` 已装、`~/.kube/config` 存在、Docker 29.9.2 ✅（kind 未装，测试集群需自建） |

### 3.3 版本锁定

- mygo **锁 `v0.10.0`**，不要跟主分支。0.x 阶段 minor 版本会破坏 API。
- 所有 mygo 调用收敛到 `internal/shell` 适配层（见 §5），升级只改一处。
- Go 版本写进 `go.mod`（`go 1.27.3`），CI 与本地一致。

---

## 4. 总体架构

```
┌──────────────────────────────────────────────────────────────┐
│                    单个 Go 进程（无 Node 运行时）              │
│                                                              │
│  ┌────────────────────────────┐   ┌────────────────────────┐ │
│  │  WebView2 / WKWebView      │   │   Go 核心 (goroutine)   │ │
│  │  ┌──────────────────────┐  │   │                        │ │
│  │  │ React + TS (Vite)    │  │   │  ┌──────────────────┐  │ │
│  │  │  - 资源表格/详情      │  │   │  │ internal/kube    │  │ │
│  │  │  - Monaco / xterm    │◄─┼───┼─►│  client-go       │  │ │
│  │  │  - zustand 状态       │  │   │  │  informers 缓存   │  │ │
│  │  └──────────────────────┘  │   │  │  discovery       │  │ │
│  │           ▲                │   │  │  dynamic client  │  │ │
│  │           │ 类型化 IPC      │   │  │  remotecommand   │  │ │
│  │           │ (bindings +    │   │  │  portforward     │  │ │
│  │           │  Channel/Event)│   │  └──────────────────┘  │ │
│  └───────────┼────────────────┘   │  ┌──────────────────┐  │ │
│              │                    │  │ internal/bridge  │  │ │
│  ┌───────────▼────────────────┐   │  │  绑定服务 + 事件  │  │ │
│  │ 原生 UI 窗口（可选）         │   │  └──────────────────┘  │ │
│  │  - Pod shell 终端（Ghostty）│   │  ┌──────────────────┐  │ │
│  │  - 设置 / 关于               │   │  │ internal/store   │  │ │
│  └────────────────────────────┘   │  │  偏好/SQLite/密钥 │  │ │
│                                    │  └──────────────────┘  │ │
└────────────────────────────────────┴────────────────────────┘
                                    │ HTTPS (client-go)
                                    ▼
                             Kubernetes API Server
```

要点：

1. **前端不直连集群**。所有 kube 访问都在 Go 侧，网页只与应用绑定通信。这是安全边界（§10）。
2. **原生 UI 与网页窗口可混用**（mygo 原生支持）。v1 用原生终端窗口实现 Pod shell，成本最低。
3. **单二进制**：`mygo build` 把前端产物内嵌进可执行文件。

---

## 5. 目录结构

基于 mygo 的 web 模板（`cmd/mygo/template/web`）扩展：

```
kubelens/
├── main.go                    # 入口：注册服务、创建窗口
├── mygo.config.ts             # 应用元信息 / 前端构建 / 打包配置
├── go.mod / go.sum
├── package.json               # 前端依赖（vite, react, @mygo-runtime）
├── tsconfig.json / vite.config.ts
├── index.html
├── internal/
│   ├── shell/                 # ⚠️ mygo 适配层：窗口、菜单、托盘、对话框、对话框调用
│   ├── kube/                  # k8s 领域层
│   │   ├── cluster.go         # 集群连接、Context 管理、kubeconfig 加载
│   │   ├── registry.go        # 资源类型注册表（GVR ↔ 显示元数据）
│   │   ├── cache.go           # informer 缓存池（按需启动 / LRU 回收）
│   │   ├── list.go            # 列表 + watch → 增量事件
│   │   ├── logs.go            # 日志流
│   │   ├── exec.go            # exec / attach（v1: kubectl；v2: remotecommand）
│   │   ├── portforward.go     # 端口转发会话管理
│   │   └── apply.go           # YAML 解析、server-side apply、dry-run diff
│   ├── bridge/                # 暴露给前端的绑定服务（IPC 契约实现）
│   │   ├── cluster.go         # ClusterService
│   │   ├── resource.go        # ResourceService
│   │   ├── logs.go            # LogService
│   │   ├── terminal.go        # TerminalService
│   │   ├── forward.go         # PortForwardService
│   │   └── events.go          # 全局事件定义（连接状态、错误提示）
│   └── store/                 # 本地持久化（偏好、最近集群、热键栏）
├── src/                       # 前端
│   ├── main.ts
│   ├── mygo.ts                # ⚠️ 生成物，勿手改（`mygo generate`）
│   ├── api/                   # bindings 封装：hooks（useResourceList / useCluster）
│   ├── stores/                # zustand
│   ├── components/            # 表格、详情、Monaco 编辑器、终端
│   └── styles/
└── docs/                      # 本文件 + 后续 ADR
```

---

## 6. IPC 契约

### 6.1 约定

- 方法签名统一为 `func (s *X) M(ctx context.Context, 参数...) (返回, error)`；`ctx` 不暴露给 TS，页面取消调用即取消 ctx。
- 返回值必须 JSON 可编码；`*T` → `T | null`，`[]T` 为 nil 时到前端是 `[]`。
- **单向流用 `*mygo.Channel[T]`**（Go → 页面，一次调用一条流，方法返回即关闭）。
- **页面 → Go 的连续输入**（如终端 stdin）用带 `sessionId` 的普通方法调用，**不要**试图用 Channel 双向通信（Channel 是单向的）。
- **全局状态变更用 Event**（`mygo.NewEvent[T]` + `Emit/Broadcast`），页面可长期订阅。
- 错误统一为 `error`，前端拿到 `CallError`（含方法名）；需要结构化错误时返回 `{code, message, details}`，不要靠字符串匹配。

**为什么不用 SSE / 长连接 HTTP**：mygo 文档明确说明 Windows 上 WebView2 的自定义协议处理器必须返回后才能把响应交给页面，SSE / long-poll 会被卡住。所有流式数据必须走 Channel 或 Event。

### 6.2 核心 Go 类型

```go
// Cluster 描述一个可连接的集群上下文。
type Cluster struct {
	ID       string `json:"id"`        // 稳定标识（kubeconfig 路径 + context）
	Context  string `json:"context"`   // kubeconfig context 名
	Server   string `json:"server"`
	Version  string `json:"version"`   // API Server 版本（连接后填充）
	Status   string `json:"status"`    // disconnected | connecting | connected | error
	Error    string `json:"error,omitempty"`
	IsCurrent bool  `json:"isCurrent"`
}

// GVR 是资源类型的稳定标识。
type GVR struct {
	Group    string `json:"group"`
	Version  string `json:"version"`
	Resource string `json:"resource"` // 复数，如 pods
}

// ResourceType 是推给前端的展示元数据。
type ResourceType struct {
	GVR        GVR    `json:"gvr"`
	Kind       string `json:"kind"`
	Singular   string `json:"singular"`
	Namespaced bool   `json:"namespaced"`
	Categories []string `json:"categories,omitempty"`
	ShortNames []string `json:"shortNames,omitempty"`
	Columns    []Column `json:"columns,omitempty"` // 从 CRD additionalPrinterColumns 解析
}

// ResourceSummary 是列表项的轻量视图（不是完整对象）。
type ResourceSummary struct {
	UID       string            `json:"uid"`
	Namespace string            `json:"namespace,omitempty"`
	Name      string            `json:"name"`
	CreatedAt time.Time         `json:"createdAt"`
	Labels    map[string]string `json:"labels,omitempty"`
	// 以下为类型相关字段，按 ResourceType.Columns 渲染
	Cells     []Cell            `json:"cells,omitempty"`
	Status    string            `json:"status,omitempty"` // 归一化状态：Running/Pending/Failed…
	Ready     string            `json:"ready,omitempty"`  // 如 2/3
}

// ListEvent 是 watch 增量。
type ListEvent struct {
	Type   string          `json:"type"` // added | modified | deleted | reset
	Object *ResourceSummary `json:"object,omitempty"`
}
```

### 6.3 绑定服务

```go
// ClusterService 管理 kubeconfig 与集群连接。
type ClusterService struct{ /* ... */ }

// List 返回 kubeconfig 中所有 context。
func (s *ClusterService) List(ctx context.Context) ([]Cluster, error)

// Connect 建立连接并返回资源发现结果；cancel 由 ctx 驱动。
func (s *ClusterService) Connect(ctx context.Context, clusterID string) (Cluster, error)

// Current 返回当前活动集群。
func (s *ClusterService) Current(ctx context.Context) (Cluster, error)

// Disconnect 释放该集群的全部 informer 与连接。
func (s *ClusterService) Disconnect(ctx context.Context, clusterID string) error


// ResourceService 负责资源列表与详情。
type ResourceService struct{ /* ... */ }

// Discover 返回该集群支持的资源类型（含 CRD）。
func (s *ResourceService) Discover(ctx context.Context, clusterID string) ([]ResourceType, error)

// Watch 流式推送某个资源列表的增量：先发 reset（全量），再发 added/modified/deleted。
// 页面停止迭代时，ctx 被取消，informer 订阅释放。
func (s *ResourceService) Watch(
	ctx context.Context,
	clusterID string,
	gvr GVR,
	namespace string, // "" = 全部命名空间
	events *mygo.Channel[ListEvent],
) error

// Get 返回单个对象的完整 YAML（JSON 序列化后由前端转 YAML，避免两侧格式漂移）。
func (s *ResourceService) Get(ctx context.Context, clusterID string, gvr GVR, namespace, name string) (string, error)

// Apply 执行 server-side apply；dryRun=true 时只做服务端试算，用于 diff 预览。
func (s *ResourceService) Apply(ctx context.Context, req ApplyRequest) (ApplyResult, error)

// Delete / Scale / Restart 等写操作，均需明确的资源引用。
func (s *ResourceService) Delete(ctx context.Context, ref ResourceRef) error
func (s *ResourceService) Scale(ctx context.Context, ref ResourceRef, replicas int32) error
func (s *ResourceService) Restart(ctx context.Context, ref ResourceRef) error


// LogService 流式返回日志行。
type LogService struct{ /* ... */ }

// Tail 流式推送日志；返回即结束，ctx 取消即停止并关闭容器侧流。
func (s *LogService) Tail(ctx context.Context, req LogRequest, lines *mygo.Channel[string]) error


// TerminalService 打开 Pod shell（v1：原生终端窗口跑 kubectl exec）。
type TerminalService struct{ /* ... */ }

// Open 打开一个原生终端窗口，返回窗口标识。
func (s *TerminalService) Open(ctx context.Context, req ExecRequest) (string, error)


// PortForwardService 管理本地端口转发。
type PortForwardService struct{ /* ... */ }

func (s *PortForwardService) Start(ctx context.Context, req ForwardRequest) (Forward, error)
func (s *PortForwardService) Stop(ctx context.Context, id string) error
func (s *PortForwardService) List(ctx context.Context) ([]Forward, error)
```

### 6.4 事件

```go
// ClusterStatus 在集群连接状态变化时广播。
var ClusterStatus = mygo.NewEvent[ClusterStatusPayload]("cluster:status")

// Toast 用于非阻塞错误提示。
var Toast = mygo.NewEvent[ToastPayload]("ui:toast")
```

前端：

```ts
import { events } from "./mygo";

const off = events.clusterStatus.on(({ clusterId, status }) => { /* ... */ });
```

### 6.5 前端用法示例

```ts
import { Channel } from "mygo-runtime";
import { ResourceService } from "../mygo";

export function watchPods(clusterId: string, namespace = "") {
  const stream = new Channel<ListEvent>();
  const done = ResourceService.watch(clusterId, PODS, namespace, stream);
  (async () => {
    for await (const ev of stream) applyToListStore(ev);
  })();
  return () => stream.close(); // 停止 watch
}
```

---

## 7. K8s 数据层设计

### 7.1 连接与认证

- 依次读取 `KUBECONFIG`（可多个路径）→ `~/.kube/config`，合并后枚举 context。
- 认证直接交给 client-go：client 证书、bearer token、exec 插件（aws/gcloud/azure/oidc）、auth-provider 全部开箱可用。
- **不在应用内保存凭据**：只保存"选中的 context"，凭据始终来自 kubeconfig。
- 每集群一个 `*kubernetes.Clientset` + `dynamic.Interface` + `discovery.DiscoveryInterface`，懒加载。

### 7.2 informer 缓存池

大集群不能全量开 informer。策略：

1. **按需启动**：前端打开某个资源页才启动对应 informer。
2. **LRU 回收**：保持最近 N（默认 8）个活跃 informer；超出时停止最久未用的。
3. **命名空间过滤**：选择了命名空间就只 watch 该 ns，减少内存与 API 压力。
4. **只读摘要**：informer 回调里把对象压缩成 `ResourceSummary`，不放完整对象进缓存，前端也不收完整对象。

### 7.3 增量协议

```
Watch() 调用
   │
   ├─► reset: 一次全量（分批发，前端清空后重建）
   ├─► added / modified / deleted：后续增量
   └─► 关窗口 / 切资源 → ctx 取消 → 释放订阅
```

- 每条增量带 `resourceVersion`（可选字段），前端据此判断是否需要重新全量。
- 前端的列表 store 以 `uid` 为主键做 upsert / remove，天然幂等。
- Channel 自带 1 MiB 背压，Go 侧不会因为前端慢而 OOM。

### 7.4 通用资源（CRD）

- `Discover()` 用 `discovery` 拿全部 `APIResourceList`，过滤掉 subresource（含 `/` 的）。
- CRD 的 `additionalPrinterColumns` 转成 `ResourceType.Columns`，列表列由服务端声明，前端动态渲染——**这是对标 Lens 通用性的关键**。
- 详情/编辑统一走 `dynamic.Interface`，无需为每个 CRD 写代码。

---

## 8. 关键流程

### 8.1 启动 → 连接 → 浏览

```
main()  ──► mygo.Bind(...) ──► App.WhenReady ──► NewWindow(URL:"/")
   │
前端加载 ──► ClusterService.list() ──► 渲染集群选择
   │
用户选集群 ──► ClusterService.connect() ──► 返回 Cluster(含版本)
   │
进入资源页 ──► ResourceService.watch(gvr, ns) ──► Channel 流式刷新表格
```

### 8.2 日志

`LogService.Tail` → client-go `GetLogs(Follow:true)` → 逐行 `lines.Send(string)` → 前端 append 到虚拟滚动区。用户暂停时前端停止读取（背压自动生效），恢复后继续；上下文取消即关闭容器侧流。

### 8.3 Pod shell（v1）

`TerminalService.Open` → 新建 mygo 原生窗口 → 挂载 `plugins/terminal` 的 `terminal.View` → 在其中运行：

```
kubectl --context <ctx> -n <ns> exec -it <pod> [-c <container>] -- <shell>
```

> v1 依赖本机 `kubectl`（文档中标注为可选依赖）。
> v2 用 client-go `remotecommand` 在 Go 侧建立 SPDY 通道，xterm.js 渲染在网页里，通过 `sessionId + Write()` 回传 stdin，彻底去掉 kubectl 依赖。

### 8.4 Port-forward

`PortForwardService.Start` → `client-go/tools/portforward` + `spdy` → 本地 `127.0.0.1:<port>` → 返回给前端展示；`Stop` 时关闭监听并清理会话。

### 8.5 YAML 编辑 → apply

```
前端编辑 YAML
   │
   ├─► Apply(dryRun=true) ──► 服务端试算 ──► 返回 diff 供用户确认
   │
   └─► Apply(dryRun=false) ──► server-side apply（fieldManager: kubelens）
                                 └─► 冲突（409）时展示 resourceVersion 冲突，要求用户重新拉取
```

- 使用 `types.ApplyPatchType` + `PATCH`，而不是全量 `Update`，避免覆盖他人字段。
- `fieldManager` 固定为 `kubelens`，便于审计与排查。

---

## 9. 前端设计

| 关注点 | 选择 | 理由 |
|---|---|---|
| 框架 | React 19 + TypeScript | 生态、组件库、招聘面 |
| 构建 | Vite | mygo 默认模板即 Vite，dev 时热更新直接进应用窗口 |
| 服务端状态 | TanStack Query | 缓存、重试、失效语义清晰 |
| 客户端状态 | zustand | 轻量，适合选中的集群/命名空间/当前视图 |
| 表格 | TanStack Table + 虚拟滚动 | 大列表（数千 Pod）必须虚拟化 |
| YAML 编辑器 | Monaco | 已经是 VSCode 同款，schema 校验可接 |
| 图表 | Recharts（或 uPlot） | 指标页 |
| 终端（v2） | xterm.js | 与 Go 侧 remotecommand 对接 |

**数据流约定**：组件不直接调 `mygo.ts`，统一经 `src/api/hooks.ts` 封装成 hooks，方便后续替换传输层与做 mock。

---

## 10. 安全模型

1. **信任边界**：网页只能通过绑定方法访问 Go。mygo 明确"非应用自身的页面不能调用 Go 方法"，前端产物内嵌在应用内，`LoadURL` 加载外部站点时自然失去调用能力。
2. **凭据不出 Go**：token / client 证书 / exec 插件凭据全部留在 Go 进程；前端只拿展示字段。
3. **最小暴露**：绑定服务只暴露必要方法；`exec` 只允许在白名单内打开（Pod/容器必须属于当前集群的可见对象）。
4. **命令注入**：v1 的终端通过参数数组传给 `kubectl`（不经 shell 拼接）；命名空间/名称先做合法性校验。
5. **不落盘敏感数据**：本地 SQLite 只存偏好、最近集群、热键栏；不存 token。
6. **审计**：写操作（apply/delete/scale/restart）记录本地操作日志，便于回溯。

---

## 11. 打包与分发

- `mygo build` 产出各平台单二进制（Windows 用 `windows` 段配置安装包与签名）。
- 窗口都为 web 窗口时需要 **WebView2 Runtime**；Windows 11 自带。可用 `mygo.WebViewAvailable()` 检测，缺失时给出引导（或降级为原生 UI 窗口）。
- 自动更新：mygo 内置签名更新（支持 delta），更新源可放 GitHub Releases。
- 签名：Windows 代码签名证书后续再定（见 §14 开放问题）。

---

## 12. 里程碑

> 估算基于"1 名熟练 Go + TS 开发者全职"，仅作量级参考。

### M0 · 骨架打通（1–2 天）
- [ ] `mygo init` 生成 web 项目，接入 React + Vite
- [ ] 第一个绑定服务 `ClusterService.List` 打通，前端渲染 context 列表
- [ ] `mygo dev` 热更新可用，`mygo build` 出单文件
- **验收**：应用能启动，读到本机 kubeconfig 并列出 context

### M1 · 只读浏览（1–2 周）
- [ ] 多集群连接、命名空间切换
- [ ] 核心资源表格（Pod/Deploy/STS/DS/Job/CronJob/Service/Ingress/Node/Event）
- [ ] watch 实时刷新 + 搜索过滤 + 排序
- [ ] 详情页 + 只读 YAML
- **验收**：接真实集群，Pod 列表随集群变化秒级刷新

### M2 · 操作与流（2–3 周）
- [ ] 日志 tail（多容器、过滤、暂停）
- [ ] Pod shell（原生终端窗口）
- [ ] Port-forward 会话管理
- [ ] 删除 / 扩缩容 / 滚动重启
- [ ] YAML apply（dry-run diff → 确认 → 应用）
- **验收**：日常排障闭环（看 Pod → 看日志 → 进容器 → 转发端口）全部在应用内完成

### M3 · 通用化（2–3 周）
- [ ] discovery + dynamic client 支持任意 CRD
- [ ] CRD `additionalPrinterColumns` 动态列
- [ ] 事件页、指标图表（Prometheus）
- [ ] 多窗口、系统托盘、快捷键
- **验收**：安装一个 CRD 后无需改代码即可浏览

### M4 · 可发布（1–2 周）
- [ ] 安装包、自动更新、错误上报
- [ ] 首次启动引导、设置页
- [ ] 性能压测（1k Pod / 10 集群）
- **验收**：可发给同事日常使用

**合计：约 8–12 周**产出可用 v1（不含扩展开发生态）。

---

## 13. 风险与对策

| # | 风险 | 影响 | 对策 |
|---|---|---|---|
| 1 | **mygo 仍为 0.x**，minor 版本可能破坏 API | 升级成本 | 锁 v0.10.0；全部调用收敛到 `internal/shell`；每季度评估一次升级 |
| 2 | **"类似 Lens" 范围无边界** | 工期失控 | 严格按 §2.2 非目标执行；每个里程碑有明确验收 |
| 3 | **Windows 上自定义协议不支持 SSE/长连接** | 若用错架构要返工 | 实时数据一律走 `Channel` / `Event`（已在契约中固定） |
| 4 | **大集群内存**（数万对象） | 卡顿/OOM | 按需 informer + LRU + 命名空间过滤 + 只存摘要 |
| 5 | **Lens 扩展生态无法平替** | 用户迁移意愿 | v1 不承诺扩展；后续评估两种路线：(a) Web Worker + JS 沙箱，(b) 嵌入 QuickJS/Deno 跑扩展脚本 |
| 6 | **v1 的 exec 依赖本机 kubectl** | 部署摩擦 | 文档标注；M3 后用 remotecommand 内建实现 |
| 7 | 代码签名证书与更新基础设施成本 | 分发体验 | 先用未签名 + 手动更新；用户量起来再投入 |
| 8 | 框架文档/示例以 macOS 为主 | 平台细节踩坑 | 本地以 Windows 为一等公民做验收；关键路径写平台无关封装 |

---

## 14. 待决策（Open Questions）

1. **扩展**：是否需要兼容 Lens 扩展？如果需要，优先级排到 v2 还是 v1.5？
2. **目标规模**：主要面向个人开发者小集群，还是企业多集群（数千节点）？这决定缓存与权限模型复杂度。
3. **Helm**：是否列入路线图？
4. **开源与商业化**：仓库是否开源？这影响许可证选择与代码签名投入。
5. **Windows 优先还是三平台同步**：建议 Windows + macOS 优先，Linux 跟随。

---

## 15. 附录：参考

- mygo 文档：`D:\work\github\mygo\docs\`
  - 前端与自定义协议：`docs/frontend.md`
  - 绑定 / Channel / 事件：`docs/bindings.md`
  - 配置：`docs/configuration.md`
  - 架构：`docs/architecture.md`
- client-go：`k8s.io/client-go`
- 对标产品：Lens（MIT）、OpenLens（Lens 的开源构建）、k9s（终端形态参考）
