# Kubelens 界面规格

> 配套文档：[DESIGN.md](../DESIGN.md) 管架构，本文件管界面与功能范围。
> 版本：v0.1 · 2026-11-25

---

## 1. 设计原则

1. **信息密度优先**：这是排障工具，不是消费级应用。行高 28–32px，一屏尽量多放信息。
2. **键盘可达**：所有高频操作有快捷键；`Ctrl+K` 命令面板跳转一切。
3. **实时但不吵**：watch 驱动自动刷新，不设刷新按钮；用 `live / paused / degraded` 状态指示说话。
4. **权限友好**：RBAC 拒绝不是错误弹窗，而是"你没有权限看这个"的空态 + 解释。
5. **危险操作两步**：删除/apply/重启必须预览 + 确认，术语与 `kubectl` 对齐。
6. **状态不只靠颜色**：状态点 + 文字 + 图标形状，色盲可用。
7. **跟随系统**：深色/浅色、DPI、字体、输入法全部交给系统。

---

## 2. 全局布局

四区：**顶部工具条 + 左侧导航 + 主区 + 右侧详情抽屉 + 底部面板**。

```
┌────────────────────────────────────────────────────────────────────────────┐
│ Kubelens   集群: prod-us-east ▾        ⌃K 搜索    ⟳ live    ⚙     🔔       │ 顶部工具条
├──────────────┬─────────────────────────────────────────────────────────────┤
│              │  Pods · 12      Deployments · 4      +      [⋮ 视图选项]      │ 标签页
│ 集群          ├─────────────────────────────────────────────────────────────┤
│  prod-us-east│  NS: all ▾   Filter: [__________]   Labels: [_________]  ⌄    │ 过滤条
│  staging     ├─────────────────────────────────────────────────────────────┤
│              │  ● Name           Ready  Status       Restarts  Age    IP     │
│ ▾ Workloads  │  ● api-7d9f-2k    2/2    Running      0         2d     10….   │
│    Pods      │  ● api-7d9f-9x    1/2    CrashLoop    7         3m     10….   │ 资源表格
│    Deploys   │  ● worker-5c8f    1/1    Running      0         5d     10….   │
│    STS       │  …                                                            │
│ ▸ Config     │                                                              │
│ ▸ Network    │                                                              │
│ ▸ Storage    ├─────────────────────────────────────────────────────────────┤
│ ▸ Access     │  详情 api-7d9f-9x            [Overview][YAML][Events][Logs]   │ 右侧抽屉
│ ▸ Cluster    │  NS default · Node worker-3 · 启动于 3 分钟前                   │ (可关)
│              │  Status  ● CrashLoopBackOff                                    │
│ ★ 收藏       │  容器 api  restarts 7   [日志] [终端] [重启] [删除]            │
├──────────────┴─────────────────────────────────────────────────────────────┤
│  ▸ 终端 (2)   ▸ 日志   ▸ 端口转发 (1)                          [⤢ 展开]      │ 底部面板
└────────────────────────────────────────────────────────────────────────────┘
```

尺寸与行为：

| 区域 | 默认 | 行为 |
|---|---|---|
| 左侧导航 | 240px | 可折叠（`Ctrl+B`），记住宽度 |
| 右侧详情抽屉 | 380px | 选中行自动出现；`Esc` 关闭；可拖宽 |
| 底部面板 | 折叠 | 展开可拖高，占主区高度的 30–60% |
| 标签页 | — | 每个标签独立保存滚动位置、过滤条件、订阅 |
| 顶部工具条 | 32px | 集群切换、命令面板、live 状态、设置、事件通知 |

**为什么用"抽屉 + 底部面板"而不是整页跳转**：排障时要在列表/详情/日志/终端之间来回切，整页跳转会丢上下文。抽屉让"看某个 Pod 的日志"变成一次点击。

---

## 3. 信息架构（导航树）

```
Clusters                       ← 集群选择页（首次进入）
└─ <cluster>
   ├─ Overview                 ← 集群概览
   ├─ Workloads
   │   ├─ Pods
   │   ├─ Deployments
   │   ├─ StatefulSets
   │   ├─ DaemonSets
   │   ├─ ReplicaSets
   │   ├─ Jobs
   │   └─ CronJobs
   ├─ Config
   │   ├─ ConfigMaps
   │   ├─ Secrets
   │   ├─ HorizontalPodAutoscalers
   │   ├─ ResourceQuotas
   │   ├─ LimitRanges
   │   └─ PodDisruptionBudgets
   ├─ Network
   │   ├─ Services
   │   ├─ Endpoints
   │   ├─ Ingresses
   │   └─ NetworkPolicies
   ├─ Storage
   │   ├─ PersistentVolumes
   │   ├─ PersistentVolumeClaims
   │   └─ StorageClasses
   ├─ Access
   │   ├─ ServiceAccounts
   │   ├─ Roles / RoleBindings
   │   └─ ClusterRoles / ClusterRoleBindings
   ├─ Cluster
   │   ├─ Nodes
   │   ├─ Namespaces
   │   ├─ Events
   │   ├─ CustomResourceDefinitions
   │   └─ API Resources
   └─ Custom Resources
       └─ <group>/<kind>       ← 从 discovery 动态生成
```

- **MVP 只做加粗之外的核心项**（见 §5 优先级）。
- 侧栏每项右侧显示数量（`Pods 12`），数量来自 informer，成本极低。
- 「★ 收藏」：用户固定常用的资源类型与命名空间组合，存本地。

---

## 4. 页面清单

### 4.1 集群选择（Welcome）
- kubeconfig 中全部 context，按最近使用排序
- 每项：context 名、server、集群版本（连接后）、最后使用时间
- 状态：未连接 / 连接中 / 已连接 / 认证失败（可点开看原因）
- 操作：连接、设置为默认、重新加载 kubeconfig（watch 文件变化自动刷新）

### 4.2 集群概览（Overview）
- 顶部指标卡：Nodes Ready `3/4`、Pods Running/Pending/Failed、Namespaces 数、API 版本
- 告警事件列表（Warning 级 Events，最近 20 条，按时间倒序）
- 资源数量表：各工作负载类型的总数与异常数（Failed Pods、CrashLoop、Pending）
- 快捷入口：节点不健康时直达 Nodes 页

### 4.3 资源列表（核心页面）
- 顶部：资源类型标题 + 数量 + 标签页
- 过滤条：命名空间下拉、名称过滤框、Label selector、状态过滤（可选）
- 表格列：状态点、Name、按资源类型的列（Ready / Status / Restarts / Age / IP / Node…）、Namespace（全 ns 视图时）
- 排序：点列头；默认按 Name
- 多选：`Ctrl/Cmd` 点选、`Shift` 连选，选中后顶部出现批量操作条
- 行操作：双击/回车 → 详情抽屉；右键菜单
- 状态：加载中（骨架行）、空（首次/过滤无结果，文案区分）、无权限、watch 断开（顶部黄条 + 自动重连）

### 4.4 资源详情（抽屉）
- 头部：名称、命名空间、状态点、Age、操作按钮（日志/终端/编辑/删除/重启）
- 标签页：
  - **Overview**：关键字段、容器列表（名称/镜像/状态/重启次数/资源请求限制）、Conditions、所属控制器（点击跳转）、Labels/Annotations（可折叠）
  - **YAML**：只读语法高亮；「编辑」进入编辑模式
  - **Events**：与对象相关的 Event，按时间倒序
  - **Logs**：仅 Pod/Job 类；内嵌预览，可"在底部面板打开"
- 关联跳转：Owner、Node、Service、PVC 点击直达对应详情

### 4.5 YAML 编辑与 apply
- 编辑器：语法高亮、折叠、查找替换、行号
- 顶部：`dry-run 预览` / `应用` / `丢弃`
- 应用流程：dry-run → **并排 diff**（左原文件/右试算结果，词级高亮）→ 确认 → server-side apply
- 冲突（409）：提示"对象在编辑期间被修改"，提供"重新拉取并合并"或"放弃"
- 校验失败：错误行内联显示，不弹窗

### 4.6 日志
- 容器选择（多容器时下拉）
- 控制：跟随（follow）、暂停、行数上限、时间戳、自动换行、清屏、下载
- 过滤：关键字（高亮）、正则开关、仅显示匹配
- 性能：环形缓冲（上限 10 万行），暂停时丢弃而非堆积
- 状态：容器重启（"log stream ended, waiting for restart"）、容器未就绪

### 4.7 终端
- 内嵌在底部面板（也可"分离为新窗口"）
- 会话头部：`pod › container › shell`，带关闭按钮
- 键位与 Windows Terminal 对齐（Ctrl+C/V）
- 断开重连提示；pod 重建后提示重新进入

### 4.8 端口转发
- 底部面板一栏：`service/pod`、远端端口、本地地址（可点复制）、启动时间、停止按钮
- 新建：从资源右键菜单进入，预填端口
- 状态：启动中 / 已建立 / 失败（端口占用、pod 未运行）

### 4.9 自定义资源（CRD）
- CRD 列表 → 某 CRD 的实例列表
- 列来自 `additionalPrinterColumns`；无定义时退化为 Name / Age
- 详情页与核心资源一致（Overview 显示 spec/status 摘要 + 完整 YAML）

### 4.10 事件
- 集群级事件页：按 Severity（Warning 优先）、Reason、对象筛选
- 每行可直接跳到相关对象详情

### 4.11 设置
- kubeconfig 路径（多路径）、当前 context、默认命名空间
- 外观：跟随系统 / 深色 / 浅色；表格密度（紧凑/标准）
- 刷新：watch 断开重连策略
- 指标：Prometheus 地址（可选）
- 关于：版本、更新检查

---

## 5. 功能优先级

### P0 — MVP 必须有
| 功能 | 说明 |
|---|---|
| 多集群连接 | kubeconfig 解析、context 切换、连接状态 |
| 资源列表 | Pods / Deployments / StatefulSets / DaemonSets / Services / Ingresses / ConfigMaps / Nodes / Namespaces / Events |
| 实时刷新 | informer + watch 增量，live 指示 |
| 过滤与排序 | 命名空间、名称过滤、Label selector、列排序 |
| 详情抽屉 | Overview / YAML / Events |
| 日志 | 跟随、暂停、过滤、下载 |
| 容器终端 | kubectl exec（v1 方案） |
| 端口转发 | 启动/停止/复制地址 |
| 写操作 | 删除（确认）、扩缩容、滚动重启 |
| YAML 编辑 | dry-run + diff + apply |
| 命令面板 | `Ctrl+K` 跳资源/集群/操作 |
| 设置 | kubeconfig、默认命名空间、外观 |

### P1 — MVP 之后紧接
| 功能 | 说明 |
|---|---|
| 任意 CRD 浏览 | discovery + dynamic client + printer columns |
| 指标图表 | CPU/内存（需 Prometheus） |
| Secret 值显隐 | 默认遮蔽，点击展开 |
| 多标签对比 | 同资源两个标签页并排看 |
| 收藏与最近 | 常用资源/命名空间置顶 |
| 通知 | Pod 进入 CrashLoop 等桌面通知（可选开关） |

### P2 — 明确延后
| 功能 | 原因 |
|---|---|
| Helm 图形化 | 独立大模块，v2 再评估 |
| 拓扑/关系图 | 视觉复杂、收益待验证 |
| 扩展系统 | 见 DESIGN §13 风险 5 |
| 自定义列编辑器 | 有 CRD printer columns 后优先级降低 |
| 多集群聚合搜索 | 成本高，v1 用集群内搜索 |
| 内置 YAML schema 校验 | 需要 OpenAPI schema 拉取与合并 |

---

## 6. 交互细节

### 6.1 键盘
| 快捷键 | 动作 |
|---|---|
| `Ctrl+K` | 命令面板 |
| `Ctrl+B` | 折叠/展开左侧导航 |
| `Ctrl+J` | 折叠/展开底部面板 |
| `Esc` | 关闭抽屉/对话框/面板 |
| `↑ / ↓` | 表格行移动（焦点在表格时） |
| `Enter` | 打开详情 |
| `Ctrl+F` | 当前页过滤框聚焦 |
| `F5` | 手动重连 watch（异常时） |
| `Ctrl+Shift+L` | 打开选中 Pod 的日志 |

### 6.2 右键菜单（按资源类型不同）
- 通用：查看 YAML、编辑、复制名称、删除、事件
- Pod：日志、终端、端口转发、Exec 到容器、重启（删除重建）
- Deployment/STS：扩缩容、滚动重启、查看关联 Pods
- Node：详情、其上的 Pods、Cordon/Uncordon（P1）

### 6.3 选择与刷新语义
- 表格选中不自动打开抽屉；双击/回车才打开（避免误触）
- 抽屉跟随刷新：对象更新时原地更新字段，**不重置滚动位置**
- 对象被删除：抽屉显示"已被删除"并保留最后快照，不突然消失
- 标签页切换保留各自状态；关闭标签页才释放 informer 订阅

### 6.4 实时状态指示
| 状态 | 显示 | 行为 |
|---|---|---|
| live | 绿点 + "live" | 正常 |
| reconnecting | 黄点 + "重连中" | 指数退避，最多 30s |
| degraded | 黄点 + "部分数据" | 某资源 watch 失败，其余正常 |
| offline | 灰点 | 集群不可达，保留最后快照 |

### 6.5 权限与错误
- 无 list 权限：表格显示"你没有 `pods` 的查看权限"+ 需要的 RBAC 提示，**不弹错**
- 单对象无 get 权限：抽屉显示受限态
- API 错误：顶部黄条 + 可展开详情；不阻断其他页面
- 任何错误信息里**不得出现 token/证书内容**（见 AGENTS.md §9）

### 6.6 危险操作确认
- 删除：输入框确认（删除 Deployment 时提示"会级联删除 N 个 Pod"）
- apply：diff 必须看过才能点确认（未看 diff 时按钮置灰）
- 滚动重启：提示"会逐批替换 Pod，期间容量下降"

---

## 7. 视觉规范

- **字体**：界面用系统 UI 字体；YAML/日志/终端用等宽（Consolas / JetBrains Mono / 系统等宽）
- **行高**：紧凑 28px，标准 32px；表格字号 13px
- **状态色**：绿 `Running/Ready`、黄 `Pending/Warning`、红 `Failed/CrashLoop`、灰 `Unknown/Terminating`；**必须同时有文字或图标形状**
- **图标**：统一线性图标集，资源类型图标（Pod/Deploy/Service…）在侧栏和表格首列复用
- **间距**：8px 基准栅格
- **主题**：跟随系统；只做一套语义 token，不做用户自定义主题（v1）

---

## 8. 组件映射（mygo 原生控件）

| 界面元素 | 控件 |
|---|---|
| 左侧导航树 | `ui.Outline` + `ui.Icon` |
| 资源表格 | `ui.Table`（只渲染可视行） |
| 标签页 | `ui.Tabs` |
| 详情抽屉 | `ui.Column` + `ui.Scroll` + 分割条 |
| 过滤条 | `ui.SearchField` / `ui.Combobox` |
| 状态点 | `ui.Badge` / 自绘圆点 + `Label`（无障碍） |
| YAML 编辑 | `ui/editor`（语言 YAML/JSON、折叠、查找替换） |
| diff | `ui/editor.DiffView` |
| 指标图 | `ui/chart` |
| 终端 | `plugins/terminal`（`terminal.View`） |
| 命令面板 | `ui.Dialog` + `ui.SearchField` + `ui.List` |
| 确认框 | `ui.AlertDialog` |
| 右键菜单 | `ui.ContextMenu` |
| 菜单栏/托盘/快捷键 | `mygo` 桌面 API |

---

## 9. 验收清单（UI 部分）

- [ ] 冷启动到集群选择页 < 1s，选中集群到有数据 < 2s
- [ ] 1 万行 Pod 列表滚动 60fps，过滤输入无卡顿
- [ ] 抽屉打开时改选另一个对象，内容立即切换且滚动复位
- [ ] 断网 30s，顶部显示 reconnecting，恢复后自动补齐数据
- [ ] 无 RBAC 权限的资源页显示解释性空态，而不是报错
- [ ] 日志暂停后不再增长，恢复后接上（不丢太多行）
- [ ] 终端里 `Ctrl+C` 是复制而不是发信号（与 Windows Terminal 一致）
- [ ] 所有危险操作都有确认，且确认文案说明后果
- [ ] 键盘可完整走完：切集群 → 找 Pod → 看日志 → 进终端
