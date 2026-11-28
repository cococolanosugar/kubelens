# Kubelens 界面规格

> 配套文档：[DESIGN.md](../DESIGN.md) 管架构，本文件管界面与功能范围。
> 版本：**v0.2（Lens 对齐 + 视觉升级）** · 2026-11-25
>
> v0.1 采用"够用的排障工具"定位；v0.2 按用户要求**尽量对齐 Lens 的工作流**，并在视觉上做得更克制、更精致。

---

## 1. 设计原则

1. **对齐 Lens 的工作流，不照抄它的像素**：用户从 Lens 过来应该零学习成本（Catalog、Hotbar、Dock、标签页），但视觉更干净。
2. **信息密度优先**，但不拥挤：Lens 的问题是"什么都挤在一起"，我们用留白和层级解决，不靠缩小字号。
3. **键盘可达**：`Ctrl+K` 命令面板；高频操作全部有快捷键。
4. **实时但不吵**：watch 驱动，无刷新按钮；用状态栏和细指示说话。
5. **权限友好**：RBAC 拒绝是解释性空态，不是错误弹窗。
6. **危险操作两步**：删除/apply/重启必须预览 + 确认。
7. **状态不只靠颜色**：胶囊 + 文字 + 图标形状。
8. **跟随系统**：深/浅色、DPI、字体、输入法。

---

## 2. 全局布局

六区：**最左集群 Hotbar 竖栏 + 集群资源侧栏 + 主区（标签页）+ 右侧详情 + 底部 Dock + 状态栏**。

```
┌──────────────────────────────────────────────────────────────────────────────┐
│ ◾ Kubelens      ⌃K 搜索      ⟳ live      ⚙       🔔                          │ 标题栏/工具条
├───┬───────────┬──────────────────────────────────────────────────────────────┤
│DD │ prod-east │  Pods · 12   Deployments · 4                    ＋   ⋯         │ 标签页条
│●  │ 10.0.0.1  ├──────────────────────────────────────────────────────────────┤
│   ├───────────┤  Namespace ▾all   🔍 Filter…   Status ▾   Columns ▾   ⌘F      │ 过滤条
│PR │ ▾ WORKLOAD│├──────────────────────────────────────────────────────────────┤
│●  │  ▸ Pods   │  Name            Ready  Status           Restarts  Age   Node │
│   │  ▸ Deploys│  ● api-7d9f-2k   2/2   ⬤ Running       0         2d    w-1  │
│ST │  ▸ STS    │  ● api-7d9f-9x   1/2   ⬤ CrashLoop     7         3m    w-3  │
│●  │ ▸ CONFIG  │  ● worker-5c8f   1/1   ⬤ Running       0         5d    w-2  │
│   │ ▸ NETWORK │  …                                                           │
│   │ ▸ STORAGE │                                                              │
│   │ ▸ ACCESS  ├──────────────────────────────────────────────────────────────┤
│   │ ▸ CLUSTER │  api-7d9f-9x        [Overview][YAML][Events][Logs]        ✕  │ 右侧详情
│   │           │  default · worker-3 · 3 分钟前                                │ 400px
│   │           │  ┌────────────────────────┐ ┌─────────────────────────────┐  │
│ ＋│           │  │ 容器 api   7 次重启     │ │ 状态  ⬤ CrashLoopBackOff    │  │
│ ⊞ │           │  │ [日志] [终端] [重启]    │ │ 镜像  api:1.4.2             │  │
├───┴───────────┴──┴────────────────────────────────────────────────────────────┤
│ ▸ 日志 · api-7d9f-9x   ▸ 终端 · bash   ▸ 端口转发 2                        ⤢ │ 底部 Dock
├──────────────────────────────────────────────────────────────────────────────┤
│ ● 已连接 prod-us-east   ·   ns: all   ·   live   ·   12 Pods   ·   Terminal │ 状态栏
└──────────────────────────────────────────────────────────────────────────────┘
```

| 区域 | 尺寸 | 行为 |
|---|---|---|
| 最左 Hotbar | 56px | 竖向集群快捷栏（**只放集群**）：方块头像 + 状态圆点，点击切换，拖拽/Alt+↑↓ 排序，`＋` 固定集群 / 导入 kubeconfig，`⊞` 打开集群管理 |
| 资源侧栏 | 220px | 顶部紧凑显示当前集群名与快速切换菜单，下方为可折叠的资源 Catalog 树 |
| 标签页条 | 32px | 一个标签 = 一种资源 + 命名空间过滤；点击切换，`×` 关闭，`+` 再开一个；同 kind+同 namespace 已开则切过去。**拖拽可重排**，**中键关闭** |
| 主区 | 自适应 | 表格/详情页/编辑器 |
| 右侧详情 | 400px | 选中行出现；`Esc` 关闭 |
| 底部 Dock | 可拖分隔条 / 折叠 / 全屏（`Ctrl+J`） | 标签式：日志、容器终端、本地 Shell 终端、端口转发 |
| 状态栏 | 24px | 连接状态、命名空间、live、对象计数、本地终端入口 |

**为什么保留 Lens 这套四区**：这已经是 k8s 工具的事实标准（Lens / k9s 用户都熟）。差异化放在视觉与细节，不在推翻布局。

---

## 3. 信息架构

```
<cluster>
├─ Overview
├─ Applications
├─ Cluster metrics
├─ Nodes
├─ ▸ WORKLOADS       Overview · Pods · Deployments · Daemon Sets · Stateful Sets · Replica Sets · Jobs · Cron Jobs
├─ ▸ CONFIG          ConfigMaps · Secrets · Resource Quotas · Limit Ranges · Horizontal Pod Autoscalers · Pod Disruption Budgets
├─ ▸ NETWORK         Services · Endpoints · Endpoint Slices · Ingresses · Network Policies
├─ ▸ GATEWAY API     Gateways · Gateway Classes · HTTP Routes · gRPC Routes · TCP Routes · UDP Routes · TLS Routes · Listener Sets · Reference Grants · Backend TLS Policies
├─ ▸ STORAGE         Persistent Volume Claims · Persistent Volumes · Storage Classes
├─ ▸ DEVICE RESOURCES  Resource Claims · Resource Claim Templates · Device Classes · Resource Slices
├─ Namespaces
├─ Events
├─ ▸ HELM            Charts · Releases
├─ ▸ ACCESS CONTROL  Service Accounts · Cluster Roles · Roles · Cluster Role Bindings · Role Bindings
└─ ▸ CUSTOM RESOURCES  └─ <api group>（discovery 动态发现的 CRD 分组）
```

- 分区标题用 API group 原名（`gateway.solo.io`），不另起 "CUSTOM RES." 汇总层：一个 group 一个分区，扫起来比 `<group>/<kind>` 的长条短标签快。
- **默认折叠**：分组（WORKLOADS / NETWORK / GATEWAY API / STORAGE / DEVICE RESOURCES / CLUSTER / HELM 以及每个 CRD group）打开窗口时只显示标题与 ▾/▸ 指示，点标题展开或收起；CLUSTERS（context 列表）与 HOTBAR 不折叠——那是选集群与快捷入口的门，折起来会把人挡在外面
- 展开状态按分组名存进配置文件（`expandedGroups`），展开过一次下次启动就还在；`Ctrl+T` 的键盘走查会临时打开全部分组（不写回设置）
- 折叠的分组仍会说出自己藏着哪个 kind：标题显示成 `WORKLOADS · Deployments`，所以从 Hotbar / 命令面板 / 标签切到某个资源时，侧栏不会对它沉默
- 折叠时该分组的列表不构建，键盘焦点顺序里没有它
- **一个标题只出现一次**：应用自己追加的目录项（HELM 的 releases、CLUSTER 的 Cluster metrics）必须归进已有的分组——Cluster metrics 与 Nodes / Events 同在 CLUSTER 下。两个同名标题折起来后长得一模一样，只能靠展开才知道内容不同，测试盯着这条（`TestTheCatalogHeadsEveryGroupOnce`）。
- 下方分区随集群变化（装/删 CRD 后重连即变），侧栏整体可滚动，Hotbar 始终在底部可见。
- 只有 CRD 定义的资源会进侧栏；API server 自带的其余资源（ConfigMaps、Secrets 等）仍走各自规划中的分区，不靠 discovery 顺手加。
- **Gateway API**（`gateway.networking.k8s.io`）不进 Custom Resources：集群能 list+watch 对应 CRD 时，单独成组、紧挨 NETWORK。没装的 kind 不出现（实验通道的 TCP / UDP / TLS Route 与 Listener Set 也是这样）。装上或卸掉之后重连刷新，时机与其它动态 kind 相同。列按 Lens 的表（Gateway 为 Class / Addresses / Programmed / Listeners，HTTP 与 gRPC 为 Hostnames / Parent Gateways / Rules，等等），不是只照抄 `additionalPrinterColumns`。Service 详情多一个 Routes 标签，列出把该 Service 当作后端的路由。
- **Device Resources**（`resource.k8s.io/v1`，Kubernetes 1.34+ 的稳定 DRA）不进 Custom Resources：discovery 能 list+watch、并且这次连接的 list 没有被拒绝时，单独成组、紧挨 STORAGE。只认稳定 `v1`；集群只有 `v1beta1` / `v1beta2` 时整组不出现。四个 kind 任一可列就出现对应项，全部被拒绝则整组不出现。重连会重新 discovery。驱动还没发布设备时表格可以为空。

**Hotbar（Lens 经典集群快捷栏）**：
- 位于窗口最左侧竖条，**只允许固定集群**（不混入资源类型/命名空间书签），每个集群显示徽标方块与连接状态圆点；默认双字母 Monogram，也可换成 emoji
- **添加/管理**：点击底部 `＋` 选择 kubeconfig 中的集群固定到 Hotbar（或导入新 kubeconfig）；右键可重连/断开/移出 Hotbar
- **颜色 / 表情**：右键方块 → **Badge color** / **Badge emoji**（含 **Random** 一键抽取；或进 Cluster settings）；颜色与 emoji 按 context 写入 `clusterPrefs`，重启后保留；别名同在 Cluster settings
- **排序**：按住集群方块拖到另一方块上落到其前方，或拖到底部空白落到末尾；键盘 `Alt+↑` / `Alt+↓` 移动当前集群在 Hotbar 中的顺序。顺序存本地 JSON 配置（`internal/store` `hotbarClusters`），重启后保留

---

## 4. 页面清单

### 4.1 集群列表 / Welcome
- kubeconfig 中全部 context，最近使用优先
- 每项：名称、server、版本、状态（未连接/连接中/已连接/认证失败）
- 操作：连接、设为默认、重新加载 kubeconfig（文件变化自动刷新）
- 空态：没有 kubeconfig 时给出路径说明与"打开设置"

### 4.2 集群概览
- 指标卡：Nodes Ready `3/4`、Pods 状态分布、Namespaces、API 版本
- 告警：最近 20 条 Warning 事件
- 异常汇总：CrashLoop / Pending / 未就绪工作负载，点击直达列表
- 资源计数表（对应 Catalog 各类）

### 4.2a Applications（Lens Applications）

侧栏在 **Overview 正下方**、与 Overview 同级，标题 **Applications**。点开是应用实例工作区，不是某一种 Kind 的原始表。

Lens 把「应用」定义成共享推荐标签的一组对象（[Applications view](https://docs.lenshq.io/k8slens/using-lens/applications/)）：一行是一个 **instance**（`app.kubernetes.io/instance`，没有时退回 `app.kubernetes.io/name`）。Helm 安装的 chart 通常把 instance 写成 release 名，并把 `app.kubernetes.io/managed-by` 写成 `Helm`。

- 列：Instance、Namespace、Status、Managed by（Helm / 其它管理器 / Labels）、Version（`app.kubernetes.io/version`）、Health（就绪 Pod 与工作负载）、Age
- 归入同一实例的对象：Deployments、StatefulSets、DaemonSets、Pods、Services。Jobs、CronJobs、ReplicaSets 在它们的 watch 已经开着时也会归进来。页面只常驻这前五种 watch：池子上限是 6，还要留住窗口上一个 kind，再多开就会每帧反复启停 informer。没有这些标签的对象（只有私有 `app=`）不单独成应用
- 已经用 Helm 页读过的 release，即使工作负载还没带上标签，也会作为 Helm 实例出现
- 双击或 Enter 打开详情，列出相关工作负载；点名字跳到该对象。Logs 打开其中第一个 Pod 的日志。应用不是一个 API 对象，所以行菜单和多选都不提供 Delete
- 空态说明要有 `app.kubernetes.io/instance`。工作负载 list 尚未完成或被拒绝时是解释性空态（加载中 / 权限），不崩
- 本页不请求 Prometheus。详情里说明健康来自 Pod 与工作负载状态；用量曲线需要在设置里配置 Prometheus。不做 Lens Security Center 的 Violations / 漏洞扫描

### 4.3 资源列表（核心）
- 过滤条：命名空间下拉（多选）、名称过滤、Label selector、**列设置**
- 表格：状态胶囊、Name、资源特有列、Namespace、Age
- 排序：点列头；默认 Name 升序（Events 例外：按最后发生时间倒序，最新的在最上面）
- 多选：`Ctrl` 点选 / `Shift` 连选 / `Ctrl+A` 全选当前过滤结果；选中多行时过滤条右侧变成批量操作（已选数量 + Delete… / Cordon… / Copy names / Clear），不再另起一行——表格上方插入一行会夺走表格的键盘焦点，`Enter` 就不再打开选中行（实测）
- 批量删除：对话框列出对象（超过 20 个列前 20 + 「还有 N 个」），要求输入 `delete`；逐个执行，对话框里显示 `3 of 12 done: <对象名>`，失败项在结束时逐条列出集群原话，全成功才关闭
- 批量 cordon/uncordon：节点全部已 cordon 时按钮变成 Uncordon；可逆，所以只确认一次，不要求打字
- `Esc` 清空多选（详情面板开着时先关面板）
- 行：双击/回车开详情；中键在新标签页打开
- 右键菜单（见 §6.2）
- 加载骨架行 / 空态 / 无权限态 / watch 断开黄条

### 4.4 资源详情（右侧）
- 头部：名称、命名空间、状态胶囊、Age、操作（日志/终端/编辑/删除/重启）
- 标签页：**Overview / YAML / Events / Logs**（Pod）
- Overview 用卡片分组：概览、容器（含重启次数与上次退出原因）、Conditions、Controller、Labels/Annotations、关联对象
- 关联可点：Owner → 控制器；Node → 节点；PVC/Service → 对应详情

### 4.5 新建资源（Lens 的 Create）
- 过滤条「Create」→ 对话框：Kind 下拉（9 种模板：Namespace / Pod / Deployment / StatefulSet / DaemonSet / Job / CronJob / Service / Ingress）、Name、Namespace、YAML
- 表单变更后用「Use the form」重写模板；改过 YAML 就以 YAML 为准（不会被表单覆盖）
- 「Preview」= 同 §4.6：服务端 dry run → diff（左边空 = 新对象）→「Write」
- 写成功后关对话框、状态栏「created <Kind> <name>」，表格由 watch 自己出现新对象
- `＋` 打开 YAML 编辑器，带模板下拉：Pod / Deployment / Service / ConfigMap / Secret / Ingress / PVC / Job / CronJob
- 编辑器底部：命名空间选择、`创建` / `创建并关闭`
- 创建前做 dry-run 校验，错误内联在编辑器里

### 4.6 YAML 编辑与 apply
- 详情 YAML 标签：只读 →「Edit」进入编辑 →「Preview」做服务端 dry run → 并排 diff（左原/右改）→「Write」写库
- dry run 被拒时同一个 diff 页面上显示集群原文，Write 置灰；写入失败（409 冲突、字段校验）也不关页面
- 写用 server-side apply，`fieldManager=kubelens`；写出去的对象不带 `resourceVersion`（那是版本，不是字段）
- 语法高亮、折叠、查找替换、行号
- 顶部：`Preview` / `Write` / `Cancel`
- **对象在编辑期间被改过**（Preview 之前或 Write 之前各查一次）：先出「The cluster changed this object while you were editing it」——列出集群改动的字段，两个按钮 `Cancel`（编辑不动、不写）与 `Re-fetch and merge`
  - 合并无冲突：合并结果写回编辑器，自动重新做 dry run → diff，用户看过再 Write
  - 合并有冲突：「Both sides changed these fields」逐字段列出路径、`yours:`、`cluster:`，每个字段 `Keep mine` / `Take the cluster's`；全部决定后 `Merge and check`（有未决定的字段时按钮灰）
  - 冲突路径可读：`spec.template.spec.containers[name=web].image`、`metadata.labels.stage`
- 409 冲突（字段所有权在别的 manager 手上）：diff 上给「Take the fields over」，默认永不自动强制
- **比 Lens 强的地方**：Lens 直接 apply；我们强推 diff 预览，并且编辑期间对象被改时是三方合并（内置资源按 merge key 合并列表，冲突逐字段选边），不是"重新拉取覆盖"也不是"放弃重来"

### 4.7 日志
- 容器下拉（含 init 容器，排在前面并标 `(init)`）、跟随、暂停、时间戳、换行、清屏、**Save…**
- 过滤框按关键字过滤；`Regex` 开关切到正则（编译失败保留原结果并显示原因）；命中处在行内加底色
- **环形缓冲 4 万行**（v1.4 从 10 万下调：装满 4.5 MiB，10 万行会顶破内存预算），超出按批丢最旧
- **暂停 = 主线程丢弃新行**（不堆积、不阻塞容器），恢复后只显示之后的行；窗口跟不上被丢行时插一条 `── N lines dropped ──` 标记
- 多容器 Pod 的标签写作 `Logs · pod/container`；`Previous` 读上一轮容器，两轮之间插一条分隔线说明这是哪一轮
- **复制选中行**：点一行选中、`Ctrl`-点或 `Shift`-点选多行、`Ctrl+A` 选全部显示的行；`Ctrl+Shift+C` 或工具栏 `Copy N` 复制，右键一行也能复制它（或连同选中的一起）。按日志顺序复制，行首时间戳跟着 `Timestamps` 开关走；自己插的分隔线不会被复制
- `Save…` 写当前过滤结果，文件头注明 pod / 容器 / 过滤条件
- 未做：字号切换、正则上下文行

### 4.8 终端
- Dock 标签，`Terminal · pod/container`；可分离为新窗口（M4）
- 头部：容器下拉、命令输入（默认 `sh`，可 `bash`/任意 argv）、Reconnect、状态
- 会话是 client-go `remotecommand` 的 SPDY 流，**不依赖 kubectl**；窗口变化通过 `TerminalSizeQueue` 发给集群
- 键位、滚屏、alt-screen 交给 libghostty-vt；**选中即复制**（copy-on-select），`Ctrl+Shift+C/V` 复制粘贴（macOS 为 `Command+C/V`），这些键归终端，容器里的程序仍能用 `Ctrl+C` 中断
- 镜像里没有 shell 时原样显示集群报错 + 「Try again」；命令非 0 退出显示 `command terminated with exit code N`
- **Attach**：同一个 Dock 里的另一种标签，`Attach · pod/container`，接进容器**已经在跑**的进程（`remotecommand` 的 attach 子资源，无 TTY，stdout 与 stderr 合流）；没有命令输入框，有 Reconnect 与 **Detach**——Detach 只丢流，不结束容器里的程序（真集群验过：Detach 后容器仍 Running、日志继续涨）
- M4 再做：本地终端标签、会话分离为新窗口

### 4.9 端口转发
- 一个「Port forwards N」标签：表单（pod **或 service**、远端端口、本地端口留空=自动）+ 会话列表
- 每行：目标 `ns/pod:远端 → 127.0.0.1:本地`、状态（listening/stopped/failed/ended）、时长、Stop；标签标题带运行中数量
- 同时绑 `127.0.0.1` 与 `::1`（实测，与 kubectl 一致）
- 失败原因直说：`local port N is already in use` / `lost connection to pod` / Pod 未运行；可重试
- **Service**：client-go 只能连 Pod，所以填 `svc/ns/name` 时先按 service 的 selector 找一个 Running 且 Ready 的 Pod，再把 service port（号码或名字）解析到该 Pod 的容器端口（`targetPort` 是名字就在容器端口定义里查）。Dock 显示 `svc ns/name:port` 并注明 `via pod …`；selector 没匹配、后端没就绪、端口是 UDP 都直接说原话
- 入口：Pod 与 Service 行的右键菜单、过滤条上的 Forward

### 4.10 危险操作（删除 / 扩缩容 / 重启 / 回滚 / 暂停 / cordon）
- 入口：详情面板按钮 + 行右键菜单
- **每个都要确认**：标题写对象全名 + 类型 + 命名空间；删除要**把名字打一遍**才可点 Delete，并写明不可逆；扩缩容对话框预填当前副本数；重启说明「逐个替换 Pod」
- **rollout history（Deployment）**：`History` 打开一页，列 revision（`r1`、`r2`…，当前那条带 `current` 徽标）、镜像、change-cause、创建时间；底部写明 `spec.revisionHistoryLimit`——控制器删掉的更老 revision 确实不在了
- **回到某个 revision**：行上的 `Roll back…` 打开确认（写明从哪个 revision 回到哪个、Pod 会变回哪个镜像、控制器会把它记成一个**新** revision）；当前那条的回滚按钮置灰
- **pause / resume（Deployment）**：按当前状态只给一个方向，说明「暂停后不产生新 Pod、也不删已有 Pod，可恢复」；暂停不写进状态列，详情面板显示 `Rollout: paused`
- **cordon / uncordon**：对话框按节点当前状态只说一个方向（`Ready,SchedulingDisabled` 就读作已 cordon），说明「新 Pod 不会被调度到这台节点，已在上面跑的不动，可逆」；成功后表格状态跟着 watch 变
- 失败原因原样显示在对话框里（如 `is forbidden: User … cannot delete resource …`），对话框不关，改完可重试
- 成功：关对话框、状态栏写一句做了什么，表格由 watch 自己跟上
- 重启 = 给 Pod 模板打 `kubectl.kubernetes.io/restartedAt`，不解散 Deployment

### 4.11 自定义资源
- 侧栏按 API group 分区，CRD 定义的资源自动出现；连上集群时用 discovery + CRD 定义生成，装个 CRD 不用改代码
- 列来自 `additionalPrinterColumns`：名字取 `name`、对齐与类型取 `type`（integer/number 右对齐）、取值按 `jsonPath`（支持 `[n]` 下标与 `[?(@.field=="v")]` 过滤）
- `priority > 0` 的列按 kubectl 的 `-o wide` 口径默认隐藏，在 `Columns` 菜单里可打开
- 无 printer columns 时退化 Name / Age（Namespace 列在"全部命名空间"时自动出现），和 `kubectl get` 一致
- `additionalPrinterColumns` 里重复声明的 Name / Age 只保留一份（kubectl 会打成 `NAME NAME`，这里不重复）
- 详情与核心资源一致：字段来自同一批列，YAML 走 dynamic client，`metadata.managedFields` 同样去掉
- 删除、YAML 编辑 → dry run → diff → apply 也走 dynamic client；Secret 不进通用表（值需要专门的安全视图）

### 4.11.1 Gateway API

集群 discovery 读到 `gateway.networking.k8s.io` 且该资源支持 list 与 watch 时，侧栏在 Network 后面放一组 **Gateway API**。对象仍走 dynamic client（unstructured），表格、命名空间过滤、搜索、列设置、详情与 YAML 与其它 CRD 相同。

侧栏顺序与 Lens 一致，只列出集群实际有的 kind：

- 标准通道：Gateways、Gateway Classes、HTTP Routes、gRPC Routes、Reference Grants、Backend TLS Policies
- 实验通道：TCP Routes、UDP Routes、TLS Routes、Listener Sets

列是按 Lens 文档整理的，不单靠 CRD 的 `additionalPrinterColumns`（那些列往往只有 Age）。例如 Gateways 的列是 Name、Namespace、Class、Addresses、Programmed、Listeners、Age。

Service 详情在目录里至少有一种路由 kind 时多一个 **Routes** 标签，列出把该 Service 当作 `backendRef` 的 HTTPRoute / GRPCRoute / TCPRoute / UDPRoute / TLSRoute：Kind、Name、Hostnames、Parent Gateways、Age。点一行打开那条路由。没有命中时显示 No routes。

### 4.11.2 Device Resources

集群 discovery 读到稳定的 `resource.k8s.io/v1`（Kubernetes 1.34 起），资源支持 list 与 watch，并且这次连接实际 list 没有返回 Forbidden / Unauthorized 时，侧栏在 Storage 后面放一组 **Device Resources**。更老的 `v1beta1` / `v1beta2` 不显示。对象走 dynamic client，表格、命名空间过滤、搜索、列设置、详情与 YAML 与其它动态资源相同。空表是正常的：还没有驱动发布设备时列表就是空的。

侧栏顺序与 Lens 一致，只列出这次能列出的 kind：

- Resource Claims（命名空间）：Status（驱动报告设备不健康时的警告；健康时留空）、State（`Pending`、`Allocated`、`Allocated (reserved: N)`）、Device Classes、Age
- Resource Claim Templates（命名空间）：Device Classes、Age
- Device Classes（集群级）：Driver、Age。详情另有 Selectors、Config、Extended resource
- Resource Slices（集群级）：Driver、Pool、Node、Devices、Allocated、Age。Allocated 是这些设备里已被 ResourceClaim 分配走的个数，打开这张表时另列一次 ResourceClaim，不为此再开一个 watch

全部命名空间时，命名空间级的表在 Name 前加 Namespace 列。

Pod 引用了 ResourceClaim 或 ResourceClaimTemplate 时，详情 Overview 多一节 **Resource Claims**（直接声明还是模板、生成出的 claim、用到它的容器、State）。Node 详情在能列出 ResourceSlice 时多一节 **Devices**（该节点上当前代的设备、驱动、池、属性，以及占着它的 claim）；这一节没有设备时不显示。ResourceClaim 详情列出 **Allocation**，ResourceSlice 详情列出 **Devices**。

### 4.12 指标（需 Prometheus）
- 对象级图表：CPU 使用、内存使用、网络收发四张；Pod 的 CPU/内存图上另画 **requests** 与 **limits** 虚线参考线（读自 Pod spec，按容器求和；容器没写就不画线）
- 多容器 Pod：每个容器一条线，超过一个容器再加一条 `pod` 汇总线
- 时间窗：15m / 1h / 6h / 24h 四档，选中的存在配置文件里、重启保留；步长与刷新间隔随窗口走（15m→15s/30s、1h→1m/1m、6h→5m/2m、24h→15m/5m）
- 图表有 **Pod 与 Node** 的详情面板（第三个标签「Metrics」，在 Overview / YAML 之后）；另外侧栏 CLUSTER 下有 **Cluster metrics** 页：集群 CPU/内存用量与 allocatable 对照、Top 8 Pod（CPU 与内存）、各节点 CPU 条形榜
- 纵轴按单位取圆整刻度（cores / MiB / B·s⁻¹），横轴覆盖实际返回的采样而不是请求的窗口
- 参考线超出用量 20 倍时不进纵轴，只在图例里注明 `(above this chart)`：否则用量会被压成贴在坐标轴上的一条
- **未配置 Prometheus 时**：显示配置引导（配置文件路径 + `KUBELENS_PROMETHEUS`），不报错，不影响其他功能
- 集群有 Prometheus 但没有该指标时：按面板说 "no CPU samples for this pod" 之类的具体话，不画一条 0 线——没有数据与用量为 0 不是一回事
- Prometheus 返回的 `warnings` 原样列在页面底部

### 4.12.1 事件页
- 过滤条在命名空间之后多两个下拉：**Type**（All types / Normal / Warning）与 **Reason**（当前行里出现过的原因，排序去重）
- 默认按最后发生时间倒序，最新的在最上面
- **回车或双击一行事件 → 跳到事件涉及的对象**：开/切到该 kind 的标签页，切到对象的命名空间，等行到达后选中它
- 涉及对象是目录里没有的 kind（例如 ReplicaSet）时：打开事件自己的详情，状态栏说明为什么不能跳
- 对象在事件之后被删掉：等 5 秒后状态栏说「不在列表里」，不会一直等

### 4.13 设置（Ctrl+,）
标题栏右侧 `Settings` 与快捷键都打开这一页，页面是盖在窗口上的模态，内容可滚动：

- **METRICS**：Prometheus 地址（可编辑）+ `Test connection`（后台发一次 `vector(1)` 范围查询，成功/失败的原话都显示在页面上）+ `Save`（保存后立即生效，并写进配置文件）。`Test connection` 不会保存。
- **HELM**：helm 可执行文件路径（留空则按「设置 → `KUBELENS_HELM` → PATH → mise 安装目录」查找）+ `Save` + `Find it again`。
- **CLUSTER**：当前 context、命名空间、连接状态（只读展示）。
- **KUBECONFIG**：窗口读取的 kubeconfig 文件清单，按顺序读，**先出现的文件里同名 context 胜出**（与 kubectl 读 `KUBECONFIG` 的合并语义一致）；每行可 `↑`/`↓` 调整顺序、`×` 移除，底部输入框 + `Add` 追加；留空表示用本机默认（`~/.kube/config`，或启动时的 `KUBECONFIG`）。改动立即生效：重新读 context 列表，并重新连接原来那个 context（清单里还有它时）。读不到的文件会逐条列出原因（不存在 / 是目录），其余照常加载——client-go 会跳过读不了的文件，窗口不隐瞒这一点。
- **FILES**：配置文件绝对路径、`Copy the path`、`Reset what it keeps`（把 Hotbar、隐藏列、地址恢复默认，文件保留）；并说明 `KUBELENS_CONFIG` / `KUBELENS_PROMETHEUS` 可对单次运行覆盖。
- **LOGS**：日志目录绝对路径、`Open the log folder`（交给系统文件管理器）、`Copy the path`；说明 `kubelens.log` 存窗口显示过的错误，`crash-<时间>.log` 是每次绘制失败的报告（见 §4.15）。
- **KEYS**：窗口认识的快捷键一览（见 §6.1）。
- **ABOUT**：版本号。

关闭页面（`Close` / `Esc` / 点外部）不保存草稿：下次打开从已保存的值开始。

尚未做（M4 之后打磨）：默认 context/命名空间、外观（跟随系统/深/浅、密度、半透明）、watch 重连策略、更新检查。

### 4.14 首次启动引导
配置里没有 `onboarded` 标记时，第一帧就在窗口上盖一张欢迎页：

- **CLUSTER**：选 context 打开（只有一个时显示名字，没有时说明 kubeconfig 里没有可用的 context）；选定的 context 就是窗口要连的那个。
- **METRICS (OPTIONAL)**：可选填 Prometheus 地址，留空即不启用。
- **WHAT TO TRY FIRST**：三行上手提示（侧栏开标签、回车开详情、右键是操作入口）。
- `Start` 按选择打开；`Skip`（或 `Esc` / 点外部）直接跳过。两种回答都会把 `onboarded: true` 写进配置文件，下次不再出现。页面里能做的事，设置页里都能再做一遍。

### 4.15 崩溃页与日志
一帧画不出来不代表窗口该消失。绘制路径（`State.View`）包了一层 recover：抛出的 panic 写进 `crash-<时间>.log`（版本、时间、失败的步骤、panic 值、所有 goroutine 的栈），窗口改成显示这一页——

- 说明发生了什么，以及「集群仍然连接、标签还在」；
- 报告文件的绝对路径，`Copy the path` / `Open the log folder`；
- `Draw again` 回到表格；连续失败到 5 次后按钮不再出现，页面改为说明「这个构建画不出窗口，日志里有每份报告」，并提供退出提示。

窗口显示过的错误（连接失败、命名空间 403、apply 被拒、日志流断、exec 结束于错误、端口转发失败、Prometheus 不可达）同时写进 `kubelens.log`，一行一条、按 1 MB 轮转、保留最近 3 份。日志目录是 mygo 的日志目录（Windows 为 `%LOCALAPPDATA%\Kubelens\logs`），和运行时在 panic 结束进程时写的 `crash.log` 在同一处；`KUBELENS_LOGS` 可对单次运行覆盖。

**日志目录不可写时也必须能开窗口**：写不进去就把原话打到 stderr，窗口照常运行，崩溃页会说明报告没能写下来。

---

### 4.16 Helm（v1.1）

侧栏 `HELM` 分区下的 **Helm** 标签列出一个集群的 release。

- 表格列：Name / Namespace / Revision / Updated / Status / Chart / App version（列设置可隐藏，与别的 kind 一样）
- 过滤条：命名空间选择、名称过滤、`Refresh`、`Install`、`Repos`、`Columns`；计数写 `1 of 1 helm`
- 表格空白处右键：`Refresh` / `Install a release…` / `Repositories…` / `Columns` / `Namespace` / `Settings…`
- **不是 watch**：切到该标签、点 `Refresh`、或做完一次操作之后各读一次 `helm list`。状态栏仍显示连接状态
- 双击 / Enter / 菜单 **Open** 打开右侧详情：
  - Overview：Chart / Revision / App version / Status / Updated / Namespace
  - YAML：`helm get values` 的用户提供值（只读；没有用户值时写明「这个 release 没有用户值，用 chart 默认」）
  - 面板上方按钮：Upgrade / Rollback / Uninstall
- 右键菜单：`Upgrade…` / `Rollback…` / `History` / `Get values` / `Copy`（Name、Namespace、Chart）/ `Uninstall…`
- **Upgrade 页**（模态，占满主体）：
  - 顶部写明 release、命名空间、现在的 chart 与 revision
  - `Chart`：渲染用的 chart（目录路径或 `repo/chart`）——`helm upgrade` 必须给 chart，release 不记录它来自哪里
  - `Or render it from a repository`：仓库下拉 + 版本下拉（`helm search repo <repo>/<chart> --versions`），选版本后自动把 `Chart` 填成 `repo/chart`、并在检查时带 `--version`；仓库里没有这个 chart 会直接说
  - `Values`：编辑器，初值是这个 release 的用户提供值
  - `Check (dry run)`：`helm upgrade --dry-run=server`，把 description 与渲染出的 manifest 原样显示在页面下方；失败时显示 helm 的原文
  - 只有检查通过、且页面内容（chart / 版本 / values）与检查时一致，才启用 `Upgrade`；改了会提示「再检查一次」
  - 写成功后关闭页面、刷新表格、状态栏说明做了什么
- **Repositories 页**（模态）：列出 `helm repo list` 的仓库（Name、URL、`Remove…`）
  - `Remove…` 先确认：「已从它装的东西还在，只是忘了它来自哪」
  - `ADD A REPOSITORY`：Name + Address + `Add`；地址不是仓库时 helm 在 add 这一步就失败，显示 helm 原话
  - `Update the indexes`：`helm repo update`，期间按钮禁用并显示「asking helm…」
  - 仓库列表存在 helm 自己的配置里（`HELM_REPOSITORY_CONFIG`），不是窗口的 `config.json`
- **Install 页**（模态）：从仓库装一个新 release
  - `Release name` + `Namespace`：命名空间必须已存在（页面明说不替用户建）
  - `Repository` / `Chart` / `Version` 三个下拉：仓库 → 它的 chart（`helm search repo <repo>`）→ 该 chart 的所有版本（`--versions`）；只有一个仓库或一个 chart 时直接选它
  - 一行小字确认 `helm installs <repo>/<chart> at <version>`
  - `Values`：编辑器，留空即 chart 默认
  - `Check (dry run)` → 显示「渲染了几个对象」+ rendered manifest；检查通过且页面没变才启用 `Install`
  - 没有仓库时页面说「No repository yet」并给 `Repositories…` 入口
- **History / Rollback 页**：revision 列表（revision / status / chart / updated / description）。从 Rollback 打开时每行有 `Roll back…`，点完在同一页显示确认（说明会回到那一版、历史仍保留），确认才执行
- **Uninstall**：确认对话框，必须输入 release 名字（和删除对象同一条规则）
- 没有 helm：显示 `Helm is not available`、安装指引、`Settings…` 与 `Try again`；设置页有 helm 路径（留空则按 PATH 与 mise 目录查找）


## 5. Lens 对齐矩阵

| Lens 能力 | Kubelens MVP | 说明 |
|---|---|---|
| Catalog 分类导航 | ✅ | 分组导航 + 动态 CR；Overview 下有 Applications；集群有 Gateway API CRD 时另有 Gateway API 组；集群提供 `resource.k8s.io/v1` 时另有 Device Resources 组 |
| Applications | ✅ | 按 `app.kubernetes.io/instance` 聚合工作负载（Helm 为 managed-by）；不含 Security Center |
| **Hotbar**（自定义/彩色/拖拽） | ✅ | 拖拽排序 + `Alt+↑↓`；右键/集群设置改徽标颜色与 emoji、别名；本地 JSON（`hotbarClusters` + `clusterPrefs`）；数量徽标未做 |
| 多标签页 | ✅ | 开/切/关与新标签；拖拽重排与中键关闭已做 |
| 标签拖出为新窗口 | ✅ | mygo 多窗口原生支持 |
| 分屏（并排两组标签） | ✅ v1.8 | `ui.SplitPercent`：两组标签各看各的资源，拖动中间的分隔条改比例；同一资源两个 pane 只有一个 watch，两边读到的行是同一份。窄 pane 按列优先级收起放不下的列（不再压缩列宽），标签可拖到另一侧（`Ctrl+Shift+←/→` 是键盘等价物），左右各自记住资源与命名空间，Dock 标签带颜色点标明来自哪个 pane、点它切回那个 pane。**单 pane 的窄窗口用同一套列策略**：窗口拖窄时也按优先级收列，而不是把每列压到截断 |
| 底部 Dock（终端/日志，可全屏） | ✅ | 标签式 |
| 右键菜单（shell/logs/edit/delete/port-forward/attach/cordon） | ✅ | 动作按行类型给：Pod 有 attach，Node 有 cordon |
| 表格：ns 多选、搜索、自定义列 | ✅ | 列设置 MVP 就要有 |
| 新建资源（模板） | ✅ | 9 种常见类型 |
| 编辑 manifest + apply | ✅ **且带 diff 预览** | 比 Lens 多一步安全 |
| Prometheus 指标 | ✅ Pod/Node 对象页（CPU、内存、网络 + requests/limits 参考线）与集群指标页（用量 vs allocatable、Top Pod、节点榜），时间窗 15m/1h/6h/24h | — |
| CRD 浏览 | ✅ | printer columns |
| 本地终端 | ✅ | |
| Helm 管理 | ✅ v1.1 + v1.2（走 helm CLI） | releases 表、values、history、Upgrade（dry run → 确认 → 写，可按仓库选版本）、Rollback、Uninstall、Repositories 页、从仓库 Install 新 release；不嵌 helm SDK（DESIGN §8.10） |
| 扩展市场 | ❌ | 架构性缺口（DESIGN §13 风险 5），不做 |
| 云集群发现（EKS/AKS/GKE） | ❌ | Lens 付费功能 |
| GitOps 面板（Flux/Argo） | ❌ | Lens 付费功能 |
| AI 排障 / 安全扫描 / 成本 | ❌ | Lens 付费功能 |
| Lens 自带托管集群 | ❌ | Lens 付费功能 |

**结论**：Lens **开源核心**的能力 MVP 全覆盖；指标与 Helm 已补上（Helm 走 CLI，v1.1），分屏在 v1.6 补上；扩展市场与付费功能不做。

**对工期的影响**：Hotbar、自定义列、新建资源、状态栏、指标页约增加 1.5–2 周；合计从 7–10 周上调到 **9–12 周**（见 DESIGN.md §12）。

---

## 6. 交互细节

### 6.1 键盘
| 快捷键 | 动作 |
|---|---|
| `Ctrl+K` | 命令面板：跳资源/切集群/切命名空间/开日志·终端·转发/刷新/设置/关标签；输入即过滤，`↑↓`/`Ctrl+N``Ctrl+P` 选择，`Enter` 执行，`Esc` 关闭 |
| `Ctrl+B` / `Ctrl+J` | 折叠侧栏 / 显示或隐藏 Dock |
| `Ctrl+F` | 聚焦过滤框 |
| `Ctrl+Tab` / `Ctrl+Shift+Tab` | 下一个 / 上一个标签（也可 `Ctrl+PageDown/PageUp`） |
| `Ctrl+1` … `Ctrl+9` | 跳到第 N 个标签 |
| `Ctrl+\` | 开分屏 / 合回一个 pane：右侧 pane 先开在当前资源上，之后可各自换 |
| `Ctrl+Shift+1` / `Ctrl+Shift+2` | 让左边 / 右边的 pane 接收键盘与 action |
| 把标签拖到另一侧标签条 | 该标签移到另一个 pane；落到已有同 kind + 同命名空间的标签上就并进那一个 |
| `Ctrl+Shift+←` / `Ctrl+Shift+→` | 把当前标签移到另一个 pane（拖拽的键盘等价物；窗口只有一个 pane 时状态栏说明要先 `Ctrl+\`） |
| `Ctrl+T` | 新标签：键盘进 Catalog，选中哪种资源就开哪个标签 |
| `Ctrl+W` | 关闭当前标签（只开一个时保留它） |
| `Ctrl+,` | 设置页 |
| `Shift+F10` / `Menu` 键 | 打开当前选中行的右键菜单（表格有焦点时） |
| `↑/↓` `Enter` | 表格行移动 / 打开详情 |
| `Esc` | 关闭抽屉 → Dock → 标签页 → 对话框（逐层） |
| `Ctrl+L` / `Ctrl+Shift+L` | 选中 Pod 的日志 |
| `Ctrl+Shift+C` | 复制日志里选中的行（终端标签下是终端自己的复制） |
| `Alt+↑` / `Alt+↓` | 把当前标签对应的 Hotbar 那条上移 / 下移 |
| `Ctrl+Q` | 退出应用 |
| `F5` | 重连当前 context：清空标签页的行、重新拨号、重新列命名空间并起 watch；异常页也有 `Try again` 按钮 |

### 6.2 右键菜单
菜单项按 kind 生成，动作永远作用于**右键点中的那一行**（右键会先选中它），而不是之前选中的行。菜单项的点击在帧之间执行，不会在绘制中途改动界面。

- **表格行（Pod）**：Open、Edit YAML…、Logs、Terminal、Port forward…、Copy（Name / Namespace / YAML）、Delete…
- **表格行（Deployment）**：Open、Edit YAML…、Scale…、Restart…、Rollout history…、Pause rollout…/Resume rollout…（按当前状态）、Copy（同上）、Delete…
- **表格行（StatefulSet / DaemonSet）**：Open、Edit YAML…、Scale…（仅 StatefulSet）、Restart…、Copy（同上）、Delete…
- **表格行（Node）**：Open、Edit YAML…、Cordon…/Uncordon…（按当前状态）、Copy（同上）、Delete…
- **表格行（其他 kind，含 CRD 实例）**：Open、Edit YAML…、Copy（同上）、Delete…
- **表格行（Helm release）**：Upgrade…、Rollback…、History、Get values、Copy（Name / Namespace / Chart）、Uninstall…
- **事件行**：Go to <对象 kind>、Copy message、Copy（Name / Reason）、Open the event
- **标签**：Close、Close the others（窗口始终保留一个标签）
- **Catalog 里的 kind**：Open、Pin to the hotbar（按当前命名空间过滤固定）
- **表格空白处**：Refresh（重跑过滤与排序；Helm 标签上是重新用 helm 读一遍）、Create…、Columns（子菜单，同 `Columns` 按钮）、Namespace（子菜单）、Settings…

不做：Deprecated Attach（留 P1）；菜单项的禁用态表示当前不可用（例如没有连接时）。

### 6.3 选择与刷新
- 单选不自动开详情，双击/回车才开（防误触）
- 详情随对象更新原地刷新，滚动位置保持
- 对象被删除：显示"已被删除，以下为最后快照"，不突然清空
- 标签切换保留状态；关闭才释放订阅。切回一个标签时，它的 watch 若还在池里（见 DESIGN §7.2）就直接出数据，超出上限的才重新 list

### 6.4 实时状态
| 状态 | 状态栏 | 行为 |
|---|---|---|
| live | 绿点 live | 正常 |
| reconnecting | 黄点 重连中 | 指数退避，≤30s |
| degraded | 黄点 部分数据 | 某资源 watch 失败，其余正常 |
| offline | 灰点 离线 | 保留快照，可手动重连 |

### 6.5 权限与错误
- 无 list：表格空态写明"缺少 pods 的 list 权限"+ RBAC 提示，不弹窗
- 单对象受限：详情显示受限态
- API 错误：状态栏黄条 + 可展开详情，不阻断其他页面
- **错误信息里绝不出现 token/证书内容**

### 6.6 危险操作
- 删除：输入名称确认；Deployment 提示级联影响（N 个 Pod）
- apply：未看过 diff 时确认按钮置灰
- 滚动重启：提示容量会临时下降

### 6.7 托盘与关窗
- 关闭窗口 = 收进系统托盘，不退出：watch、日志、终端、端口转发都还在，集群连接不断
- 托盘菜单：`Show Kubelens` 恢复窗口并聚焦；`Quit Kubelens` 先断开集群再退出
- 退出只有两条路：托盘菜单的 Quit，或窗口里 `Ctrl+Q`
- 桌面拒绝托盘图标时（某些 Linux），关窗回到直接退出，绝不把应用留在看不见的地方
- 托盘图标由代码绘制（32×32 圆角方块 + K），不依赖随包图片

---

## 7. 视觉设计（"比 Lens 漂亮"的具体做法）

### 7.1 设计语言
**克制的工具感**：中性灰底 + 单一强调色 + 语义色只用于状态。不用大面积色块、不用阴影堆叠、不用圆角过大。层次靠背景明度与 1px 分隔线，不靠投影。

### 7.2 Token

```
间距   4 / 8 / 12 / 16 / 24 / 32        （8pt 栅格，Lens 偏挤，我们留白 +25%）
圆角   4（控件）/ 6（卡片）/ 8（浮层）/ 999（胶囊）
字号   11（辅助）/ 12（表格）/ 13（正文）/ 15（小标题）/ 20（页面标题）/ 28（欢迎页）
行高   表格 紧凑 28 / 标准 32；正文 1.5
动效   60ms（hover）/ 120ms（展开）/ 180ms（页面切换）/ 240ms（Dock）
缓动   ease-out（进入）、ease-in（退出）
```

色板（深色/浅色各一套，语义命名）：

```
bg.canvas      页面底色
bg.surface     卡片/侧栏
bg.hover       行 hover
bg.selected    选中行（accent 8% 叠加）
line.subtle    1px 分隔线
ink.primary    主文字
ink.secondary  次要文字
ink.tertiary   时间戳/辅助
accent         强调色（默认青蓝，可改）
status.ok / warn / danger / neutral
```

### 7.3 具体的"更漂亮"清单

1. **表格**：去斑马纹；hover 整行轻微提亮；选中行左侧 2px accent 竖条 + 背景 8% 叠加；列头 11px 大写字母、字距 +0.02em
2. **状态胶囊**：`Running` 做成圆角胶囊（底色 = 语义色 12% 透明 + 同色文字 + 8px 圆点），而非 Lens 的"点 + 灰字"
3. **骨架屏**：加载中显示 5 行灰色占位条（带轻微呼吸动画），不显示转圈
4. **空态**：居中图标 + 一句解释 + 一个动作按钮（"重新连接" / "查看权限要求" / "清除过滤"）
5. **详情卡片**：分组卡片之间 16px 留白，卡片内 12px；字段名 11px 灰、值 13px 主色，右对齐值列对齐
6. **过渡**：页面切换淡入 + 8px 上移；Dock 展开高度动画；详情抽屉滑入 120ms。用框架的 transitions/motion，60fps
7. **命令面板**：模糊搜索 + 分组（资源/集群/操作）+ 快捷键提示，半透明背景 + 轻微模糊（glass 插件，可关）
8. **图标**：统一 16px 线性图标；资源类型图标只在侧栏与表格首列用彩色
9. **状态栏**：24px 细条，信息密度高但不抢眼；数字用等宽字体
10. **深色模式专门调校**：不是简单反色，底色用 `#0d1117` 一档、卡片 `#161b22`、分隔线 `#21262d`（与 GitHub 深色同族的低饱和方案）
11. **字体**：界面用系统 UI 字体（Windows 上 Segoe UI Variable）；YAML/日志/终端用等宽（Cascadia Mono / JetBrains Mono）
12. **可选半透明**：侧栏与命令面板可启用亚克力/玻璃，设置里能关；默认关闭以保证对比度与性能

### 7.4 无障碍
- 状态胶囊带 `Label`（屏幕阅读器读"CrashLoopBackOff，7 次重启"）
- 焦点环 2px accent，键盘可达全部交互
- 对比度按 WCAG AA 校验（语义色文字对底 ≥ 4.5:1）
- RTL 安全布局（框架支持）

---

## 8. 组件映射（mygo）

| 界面 | 控件 |
|---|---|
| Catalog / Hotbar | `ui.Outline` + `ui.List` + 拖拽（框架 drag-and-drop） |
| 资源表格 | `ui.Table`（虚拟行） |
| 标签页 | `ui.Tabs` |
| 详情抽屉 | `ui.Column` + `ui.Scroll` |
| 过滤/列设置 | `ui.SearchField` / `ui.Combobox` / `ui.Menu` |
| 状态胶囊 | 自绘 pill（`ui.Badge` 基底）+ `Label` |
| YAML | `ui/editor` + `ui/editor.DiffView` |
| 指标 | `ui/chart` |
| 终端 | `plugins/terminal` |
| 命令面板 | `ui.Dialog` + `ui.SearchField` + `ui.List` |
| 动效 | `ui` transitions / motion |
| 半透明 | `plugins/glass`（可选） |
| 菜单/托盘/通知 | `mygo` 桌面 API |

---

## 9. 验收清单

- [ ] 冷启动 < 1s，选集群到有数据 < 2s
- [ ] 1 万行表格滚动 60fps，过滤输入不卡
- [x] 右键菜单覆盖表格行、事件行、标签、Catalog 与表格空白处（§6.2）
- [x] 设置页可改 Prometheus 地址并即时 `Test connection`；配置文件路径可复制；可重置
- [x] 首次启动显示欢迎页，Start / Skip 都写 `onboarded`，之后不再出现
- [x] Hotbar 可拖拽排序、改色、改 emoji、改名（顺序/`clusterPrefs` 重启后保留）
- [ ] 表格列可开关，配置按资源类型记忆
- [ ] 详情抽屉切对象内容即时替换，滚动复位
- [ ] 新建资源走模板 → dry-run → 创建成功
- [ ] apply 未看 diff 时确认按钮置灰
- [ ] 断网 30s：状态栏 reconnecting，恢复后自动补齐
- [ ] 无 RBAC 权限显示解释性空态
- [ ] 日志暂停时不堆积、恢复后从恢复点继续；窗口落后被丢的行有痕迹（M4：容器重启分隔线）
- [ ] 终端 `Ctrl+Shift+C` 复制、`Ctrl+Shift+V` 粘贴（M4 再做 `Ctrl+C` 开关）
- [x] 指标页未配置 Prometheus 时显示引导而非报错
- [x] 深浅色切换无闪烁，对比度达标
- [ ] 键盘走完全流程：切集群 → 找 Pod → 看日志 → 进终端 → 关闭

---

## 配色与主题（v1.12 · VS Code Modern）

两套预设在 `internal/app/theme.go`（Light / Dark Modern），走 `c.SetTheme` 每帧应用；设置页 `APPEARANCE` 里选，写进 `%APPDATA%\Kubelens\config.json`（`theme` + `followSystem` + `darkTheme`）。跟随系统时浅色桌面取 Light、深色取 Dark；关掉跟随就用选定那套。旧配置里的 `paper` / `graphite` / `slate` / `midnight` 会映射到 Light / Dark。

| | Light Modern | Dark Modern |
|---|---|---|
| 页面底 | `#F3F3F3` | `#181818` |
| 卡片面 | `#FFFFFF` | `#1F1F1F` |
| Hover | `#E8E8E8` | `#2A2A2A` |
| 边框 | `#E5E5E5` | `#2B2B2B` |
| 正文 | `#3B3B3B` | `#CCCCCC` |
| 次要文字 | `#616161` | `#9D9D9D` |
| 强调 | `#005FB8` | `#0078D4` |
| 危险 / 警告 / 成功 | `#C72E0F` / `#9D6D00` / `#388A34` | `#F14C4C` / `#CCA700` / `#89D185` |
| 圆角 | 4 | 4 |

**对比度**：正文与次要对各自背景按 WCAG AA 选取（对齐 VS Code Modern）。按钮底上的 `AccentText` 为白字。

**选中态**：`ui.Table` / `ui.List` 的选中行会用主题 Accent 整块填充（`ui.Selected`，v0.10.0 没有 per-row 钩子）。侧栏的 context 行与 kind 行是自绘行，直接在行上铺 `tint(Surface, Accent, 0.15)` 并加 2px 强调色左缘条。表格行不行——行是控件画的，所以整张表在 `ui.Themed` 的子树里构建，那份主题把 Accent 换成它的 tint（26%）、`AccentText` 换成正文色，于是选中行是淡底 + 正文色文字；名字列前面另画 2px 真实强调色竖条（每行都留位、选中才上色，所以文字不会因为选中而左右跳）。窗口失焦时用同一 tint 的更淡版（约 12%），仍然看得清。副作用：表头的排序箭头与列宽拖拽边也用的是 Accent，在这份子树里一起变淡——这是 v0.10.0 单 Accent 字段的限制，已在 `DESIGN.md` 记录。

**状态色**沿用主题的 `Success/Warning/Danger/TextMuted`；不靠颜色单独表意——状态点旁始终有文字（`Running` / `Pending` / `Terminating`）。

## 布局与层级（v1.11）

- **表格填满宽度**：宽度够时每列都拿到宽度，名字列先长（最多 +200 DIP），其余列按自身宽度分剩下的一半（各自不超过原宽 1.5 倍），最后余下的回给名字列。这样宽窗口不会在最后一列之后留一条空带，名字也不会被撑成一片虚空。窄窗与分屏仍按优先级整列隐藏（v1.7/v1.8），两套逻辑不冲突。
- **行高 30 DIP、行角随主题圆角**（`ListState.RowHeight` / `RoundRows`）：默认行高偏挤，加高 4–6 DIP 后表格读起来不挤成一片。
- **详情面板分区卡片**：字段是「标签在上、值在下」的两列网格；每个容器一张带 1px 边框与 6 DIP 圆角的卡片（名字 + Ready 点 + 非零重启数的徽标、等宽镜像名、状态行）；Conditions 用状态点（True 绿 / False 红 / 其它灰）；Labels 用等宽小字 `key = value`；分区标题是 10px 大写、字距 0.8 的 muted 小标题。
- **窄栏收进 More 菜单**：表格宽度（含开详情面板后的剩余宽度）小于 1000 DIP 时，过滤条换成紧凑版——命名空间、过滤框、`More` 菜单（Create / Columns / 该 kind 的动作 / Helm 页）、右侧计数；不再出现按钮被挤出窗外的 `Att…`。
- **空态统一**：大号标题 + 一句解释 + 一个能离开这里的按钮（`Create one` / `Clear the filter` / `Open settings` / `Install a chart…` / `Forward a port…` / `Reconnect`）。空表、过滤无结果、未配置 Prometheus、无 Helm release、无端口转发、终端断开都是这套。
- **终端跟着窗口的明暗走**：`terminal.LightTheme()` / `DarkTheme()` 按当前主题选，浅色窗口里的终端不再是黑块。
- **`ui.Table` 表头样式没有公开 API**（`ListState.HeaderCell` 只在标题后追加内容，改不了标题本身的字号与颜色），所以表头字体沿用控件默认；行高与圆角可以调，见上。




