# Kubelens 界面规格

[English](../UI.md) | 简体中文

> 配套文档：[DESIGN.md](DESIGN.md) 管架构，本文件是布局、Catalog 目录、功能范围、快捷键与视觉 Token 的唯一事实来源。

---

## 1. 设计原则

1. **工作流对齐 Lens，视觉更克制**：Hotbar、Catalog、标签页与 Dock 让 Lens 用户零学习成本上手，同时保持更清爽的留白与层级。
2. **高信息密度而不拥挤**：靠分组与间距解决问题，而非一味缩小字号。
3. **键盘可达**：`Ctrl+K` 命令面板与高频快捷键覆盖核心路径。
4. **实时而不打扰**：informer 驱动刷新，通过状态栏呈现连接状态。
5. **权限友好**：RBAC `403` 展示解释性空态，不弹出阻断性报错框。
6. **危险操作两步确认**：删除、扩缩容、重启、回滚、Cordon、Apply 均有预览与确认。
7. **状态不只靠颜色**：状态点/胶囊始终配文字标签。
8. **原生跟随系统**：自动跟随系统明暗主题、DPI、字体与输入法。

---

## 2. 全局布局

六大区域：**左侧集群 Hotbar 竖栏 + 资源 Catalog 侧栏 + 标签页与主区（单屏或分屏）+ 右侧详情抽屉 + 底部 Dock + 状态栏**。

```
┌──────────────────────────────────────────────────────────────────────────────┐
│ ◾ Kubelens        ⌃K Search        ⟳ live        ⚙        🔔                 │ 顶栏
├───┬───────────┬──────────────────────────────────────────────────────────────┤
│DD │ prod-east │  Pods · 12   Deployments · 4                    ＋   ⋯       │ 标签栏
│●  │ 10.0.0.1  ├──────────────────────────────────────────────────────────────┤
│   ├───────────┤  Namespace ▾all   🔍 Filter…   Columns ▾   Create   More ▾   │ 过滤条
│🚀 │ ▾ WORKLOAD│├──────────────────────────────────────────────────────────────┤
│●  │  ▸ Pods   │  Name            Ready  Status           Restarts  Age  Node │
│   │  ▸ Deploys│  ▏ api-7d9f-2k   2/2   ● Running         0         2d   w-1  │
│   │  ▸ STS    │  ▏ api-7d9f-9x   1/2   ● CrashLoop       7         3m   w-3  │
│   │ ▸ NETWORK │                                                              │
│   │ ▸ GATEWAY ├──────────────────────────────────────────────────────────────┤
│   │ ▸ CLUSTER │  api-7d9f-9x        [Overview][YAML][Events][Logs]        ✕  │ 详情抽屉
│   │ ▸ HELM    │  default · worker-3 · 3m ago                                 │ (~380–400px)
│ ＋│           │  ┌────────────────────────┐ ┌─────────────────────────────┐  │
│ ⊞ │           │  │ container api · 7 rst  │ │ Status  ● CrashLoopBackOff  │  │
├───┴───────────┴──┴────────────────────────┴─┴─────────────────────────────┴──┤
│ ▸ Logs · api-7d9f-9x   ▸ Terminal · bash   ▸ Port forwards 2              ⤢ │ 底部 Dock
├──────────────────────────────────────────────────────────────────────────────┤
│ ● prod-us-east · ns: all · live · 12 Pods · + Shell                          │ 状态栏
└──────────────────────────────────────────────────────────────────────────────┘
```

| 区域 | 行为 |
|---|---|
| **Hotbar**（56px 竖栏） | **仅放集群**：徽标方块（双字母缩写或 Emoji + 自动/自定义颜色）与连接圆点；拖拽或 `Alt+↑`/`↓` 排序；支持多套 Hotbar 分组；`＋` 固定/导入 kubeconfig；`⊞` 打开集群管理；右键支持重连/断开/徽标颜色/徽标表情（含随机）/集群设置/移出。 |
| **Catalog 侧栏**（~220px） | 顶部紧凑显示当前集群名与快速切换入口，下方为默认折叠的资源分组树（展开态持久化在 `expandedGroups`）。 |
| **标签栏** | 每个标签 = 一个 `(kind, namespace)`；支持拖拽排序、跨分屏拖拽移动、中键关闭。 |
| **主区** | 资源表、集群概览、Applications、Helm 页或左右分屏（`Ctrl+\`）。 |
| **详情抽屉** | 双击或 `Enter` 打开（单击仅选中）；对象变化时原地刷新；`Esc` / `×` 关闭。 |
| **底部 Dock** | 可折叠（`Ctrl+J`）与展开的多标签区域：日志、容器/本地终端、Attach、端口转发。 |
| **状态栏** | 连接健康度、命名空间、数量统计、通知中心与快捷 `+ Shell`。 |

---

## 3. 信息架构

```
<cluster>
├─ Overview
├─ Applications          （按 app.kubernetes.io/instance 聚合）
├─ ▸ WORKLOADS           Pods · Deployments · StatefulSets · DaemonSets · ReplicaSets · Jobs · CronJobs
├─ ▸ CONFIG              ConfigMaps · Secrets · ResourceQuotas · LimitRanges · HPAs · PDBs
├─ ▸ NETWORK             Services · Endpoints · EndpointSlices · Ingresses · NetworkPolicies · Port Forwarding
├─ ▸ GATEWAY API         （集群安装且可 list+watch gateway.networking.k8s.io CRD 时显示）
├─ ▸ STORAGE             PVCs · PVs · StorageClasses
├─ ▸ DEVICE RESOURCES    Resource Claims · Resource Claim Templates · Device Classes · Resource Slices（集群支持 resource.k8s.io/v1 且可列时显示）
├─ ▸ ACCESS CONTROL      ServiceAccounts · ClusterRoles · Roles · ClusterRoleBindings · RoleBindings
├─ ▸ CLUSTER             Cluster metrics · Nodes · Namespaces · Events
├─ ▸ HELM                Helm (Releases)
└─ ▸ <api group>         自定义资源（discovery 发现的支持 list+watch 的 CRD）
```

- **默认折叠**：除 `CLUSTERS` 与 `HOTBAR` 外，所有分组默认折叠（`expandedGroups` 记录用户展开状态）。折叠时不构建子 `ui.List`（不进入键盘焦点流）；若当前激活标签位于折叠分组中，标题显示为 `GROUP · ActiveKind`。`Ctrl+T` 走查期间临时展开全部分组且不写回配置。
- **分组标题唯一**：应用追加的条目（`Cluster metrics`、`Helm`）合并进已有分组（`CLUSTER`、`HELM`），不产生重复标题。
- **Gateway API 与 Device Resources**：标准与实验通道的 `gateway.networking.k8s.io` 资源紧挨 `NETWORK` 单独成组（Service 详情增加 **Routes** 标签）；Kubernetes 1.34+ 稳定 `resource.k8s.io/v1` DRA 资源在有权限列表时紧挨 `STORAGE` 成组（Pod 详情增加 **Resource Claims**，Node 详情增加 **Devices**）。

---

## 4. 页面与功能规格

### 4.1 欢迎页与集群管理
- 首次运行（`!onboarded`）弹出欢迎页（`Start` / `Skip`，均写入 `onboarded: true`）。
- 集群管理展示全部 kubeconfig context（状态、server、版本），支持导入/粘贴 kubeconfig、管理 Hotbar 分组及 **Cluster settings**（别名、徽标颜色/表情+随机、Prometheus 覆盖地址、默认命名空间、RBAC 可访问命名空间列表、本地终端 Shell、HTTP 代理、跳过 TLS 验证）。

### 4.2 集群概览与 Applications
- **Cluster Overview**：节点就绪度、Pod 状态分布、最近 Warning 事件、异常工作负载与资源统计。
- **Applications**：按 `app.kubernetes.io/instance`（回退 `app.kubernetes.io/name`）聚合 Deployments、StatefulSets、DaemonSets、Pods、Services（以及已开 watch 的 Jobs/CronJobs/ReplicaSets），展示 `Managed by`、`Version`、`Health` 与 `Age`，详情页可直达成员对象或打开首个 Pod 的日志（不含 Security Center）。

### 4.3 资源表格与多选
- **过滤条**：命名空间下拉、名称过滤、`Columns` 列开关（按 kind 记忆，`Name` 不可隐藏）、`Create` 与资源快捷按钮。当表格可用宽度 < 1000 DIP（如分屏或打开抽屉）时切换为紧凑条并收纳进 `More` 菜单。
- **排序**：点击表头排序（数值/比例按数值、`Age`/`Last Seen` 按时间；Events 默认按 `Last Seen` 倒序）。
- **多选**：`Ctrl+点击`、`Shift+点击`、`Ctrl+A` 将过滤条右侧原地替换为 `N chosen` + `Delete…` / `Cordon…` / `Copy names` / `Clear`（避免新插一行抢走表格焦点）。批量删除需输入 `delete`，逐个执行并汇总展示各条结果。

### 4.4 详情抽屉
- 标签页：**Overview / YAML**（通用），以及 **Metrics**（Pod、Node）、**Logs / Events**（Pod）、**Routes**（有 Gateway API 路由时的 Service）。
- 卡片化 Overview：两列元数据网格、带边框的容器卡片（就绪圆点、非零重启徽标、等宽镜像名）、带状态点的 Conditions、等宽 `key = value` Labels 与可点击的 Owner/Node/Service 跳转链接。Secret 值默认遮蔽，支持按 key 显式展开。

### 4.5 新建与 YAML 编辑（`dry-run` → Diff → 三方合并 → Apply）
- **新建**：9 种内置模板（`Namespace`、`Pod`、`Deployment`、`StatefulSet`、`DaemonSet`、`Job`、`CronJob`、`Service`、`Ingress`）→ `Preview`（服务端 `dry-run`）→ diff → `Write`。
- **编辑 YAML**：`Edit` → `Preview`（`dry-run=All`）→ 并排 `DiffView` → `Write`（`types.ApplyPatchType`，`fieldManager: kubelens`，不含 `resourceVersion`）。
- **并发编辑保护**：`Preview` 与 `Write` 前各重拉一次对象并用 `kube.SameObject`（忽略 `status`、`managedFields`、`resourceVersion`）对比。若期间集群有变更，触发**三方合并**（内置资源按 merge key 合并列表，CRD 按 map 键合并），冲突字段逐项提供 `Keep mine` / `Take the cluster's`，确认后再跑 dry-run + diff。遇到 `409` 字段所有权冲突时提供显式 `Take the fields over`。

### 4.6 Dock：日志、终端、Attach 与端口转发
- **日志**：容器选择（init 容器置顶）、`Follow`、`Pause`（主线程丢弃新行不阻塞容器）、`Timestamps`、`Wrap`、`Previous`（带上一轮分隔线）、子串/正则过滤与行内高亮、4 万行环形缓冲、`Ctrl+Shift+C` / `Copy N` 复制选中行、`Save…`。
- **终端**：SPDY exec（`remotecommand`，默认 `sh`，可改命令，经 `TerminalSizeQueue` 同步窗口大小），由 `libghostty-vt` 渲染，支持选中即复制、`Ctrl+Shift+C/V`（macOS 为 `Cmd+C/V`）与本地 Shell 标签（`+ Shell`）。
- **Attach**：无 TTY 接入容器正在运行的进程输出，`Detach` 仅断流不杀容器。
- **端口转发**：支持 Pod 与 `svc/ns/name`（按 selector 匹配就绪 Pod 并解析具名/数字 `targetPort`），同时监听 `127.0.0.1` 与 `::1`，常用规则可保存于 `Network → Port Forwarding`。

### 4.7 危险操作
- Delete（输入名称确认）、Scale、Restart（写入 `restartedAt` 注解）、Deployment Rollout History / Rollback（以目标 ReplicaSet 模板生成新 revision，注明 `revisionHistoryLimit`）、Deployment Pause / Resume（详情显示 `Rollout: paused`）、Node Cordon / Uncordon。出错时保留对话框并原文显示错误以便重试。

### 4.8 事件页、指标、设置、崩溃恢复与 Helm
- **事件页**：`Type`（`All`/`Normal`/`Warning`）与动态 `Reason` 过滤；`Enter`/双击跳转到对应资源标签与命名空间并选中目标对象（最长等 5 秒）。
- **指标**：通过 Prometheus `/api/v1/query_range` 在 Pod、Node 与 **Cluster metrics** 页展示 `15m`/`1h`/`6h`/`24h` 曲线（Pod 含 `requests`/`limits` 参考线，集群页含 allocatable、Top 8 Pod、节点 CPU 榜）。超出用量 20 倍的参考线仅写进图例。未配置时给出明确指引。
- **设置（`Ctrl+,`）**：外观（`Light` / `Dark` + `Follow system`）、语言（`English` / `简体中文` / `繁體中文`）、Prometheus 地址（`Test connection` + `Save`）、Helm 路径、Kubeconfig 有序文件/目录与 `Browse…`、更新检查（`Check for updates…`）、配置/日志目录操作、快捷键总览、关于页。
- **崩溃恢复**：`State.View` 捕获绘制 panic 并写入 `crash-<时间>.log`，展示报告路径、复制、打开目录与 `Draw again`（连续 5 次后停用）。
- **Helm**：通过 `helm` CLI（`--kube-context`、`-o json`）实现 Releases 表、values、history、dry-run 升级、回滚、卸载（输入名称确认）、Repositories 管理（`add`/`remove`/`update`）与从仓库安装。

---

## 5. Lens 对齐矩阵

| 能力 | 状态 | 说明 |
|---|---|---|
| Catalog + CRD + Gateway API + Applications | ✅ | 默认折叠分组、`app.kubernetes.io/instance` 聚合、`additionalPrinterColumns` |
| 集群 Hotbar | ✅ | 拖拽 + `Alt+↑↓`、分组、别名、自定义/随机徽标颜色与 Emoji |
| 多标签与分屏 | ✅ | 跨屏拖拽/快捷键移动、左右记忆、窄屏按优先级收列 |
| 底部 Dock（日志 / 终端 / Attach / 端口转发） | ✅ | 正则日志、4 万行缓冲、Ghostty SPDY 终端、Pod 与 Service TCP 转发 |
| 安全 Apply（新建 + YAML 编辑 + Diff + 三方合并） | ✅ | 强制 dry-run diff 与并发三方合并，安全性高于 Lens |
| Prometheus 指标 | ✅ | Pod / Node / Cluster metrics（`15m`–`24h` + `requests`/`limits`） |
| Helm 管理 | ✅ | 基于 CLI 的 Releases、Upgrade、Rollback、Uninstall、Repos、Install |
| Lens 扩展 / 云集群托管 / AI / Security Center | ❌ | 不在范围内 |

---

## 6. 交互约定

- **快捷键**：完整对照表见 [README.zh-CN.md](../../README.zh-CN.md#快捷键) 与 [shortcuts.go](file:///D:/work/dev/kubelens/internal/app/shortcuts.go)。
- **6.2 右键菜单**：作用于右键点中的行并在帧间执行，覆盖各资源行、事件行（`Go to <kind>`）、Helm release、标签、Catalog 项（`Pin to the hotbar`）与表格空白处（`Refresh`、`Create…`、`Columns`、`Namespace`、`Settings…`）。
- **6.4 实时状态**：`live`（绿）、`reconnecting`（黄，指数退避 ≤30s）、`degraded`（黄，部分 watch 失败）、`offline`（灰，保留快照）。
- **6.7 系统托盘**：关窗收进托盘保活 watch/日志/终端/端口转发；仅通过托盘 `Quit Kubelens` 或 `Ctrl+Q` 退出（若桌面拒绝托盘则退回关窗即退出）。

---

## 7. 视觉与主题规范（v1.12 · VS Code Modern）

两套预设定义于 [theme.go](file:///D:/work/dev/kubelens/internal/app/theme.go)（`Light Modern` 与 `Dark Modern`），经 `c.SetTheme` 应用；旧配置 `paper`/`graphite`/`slate`/`midnight` 自动映射为 `light`/`dark`。

| Token | Light Modern | Dark Modern |
|---|---|---|
| 页面底（Background） | `#F3F3F3` | `#181818` |
| 卡片面（Surface） | `#FFFFFF` | `#1F1F1F` |
| Hover（SurfaceHover） | `#E8E8E8` | `#2A2A2A` |
| 边框（Border） | `#E5E5E5` | `#2B2B2B` |
| 正文（Text） | `#3B3B3B` | `#CCCCCC` |
| 次要文字（TextMuted） | `#616161` | `#9D9D9D` |
| 强调色（Accent） | `#005FB8` | `#0078D4` |
| 危险 / 警告 / 成功 | `#C72E0F` / `#9D6D00` / `#388A34` | `#F14C4C` / `#CCA700` / `#89D185` |
| 圆角（Radius） | `4` | `4` |

- **表格选中态**：在淡化版 `ui.Themed` 子树中绘制（`selectionTint = 0.20`，`AccentText` 取正文色），并在 Name 列前保留 2px 真实强调色竖条，失焦时进一步变淡。注：`mygo v0.10.0` 的 `ui.Table` 开放了 `ListState.RowHeight`（`30` DIP）与 `RoundRows`，但暂无修改表头字体/颜色的公开 API。
- **空态统一**：大标题 + 一句说明 + 单个明确恢复动作（`Create one`、`Clear the filter`、`Open settings`、`Install a chart…`、`Forward a port…`、`Reconnect`）。
- **终端主题**：随窗口明暗同步切换 `terminal.LightTheme()` / `DarkTheme()`。

---

## 8. `mygo` 控件映射

- 侧栏 / Hotbar：`ui.Column` + `ui.Drag` / `ui.Drop[T]`、`ui.List`
- 资源表格：`ui.Table`（虚拟行，`RowHeight = 30`、`RoundRows`）
- 分屏与标签：`ui.SplitPercent`、`ui.Tabs` / 自定义标签栏
- YAML 与 Diff：`ui/editor`、`ui/editor.DiffView`
- 图表：`ui/chart`（`Plot`、`Line`、`StrokePath`）
- 终端：`plugins/terminal`
- 弹窗 / 菜单 / 托盘：`ui.Dialog`、`ui.ContextMenu`，系统能力统一经 `internal/shell` 封装
