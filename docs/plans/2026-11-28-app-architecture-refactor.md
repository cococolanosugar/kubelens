# Kubelens 架构优化重构方案（供复核）

- **日期**: 2026-11-28  
- **作者**: kubelens bot（基于当前 `DESIGN.md` + 代码结构评审）  
- **仓库**: `D:\work\dev\kubelens`（`github.com/cococolanosugar/kubelens`）  
- **复核**: agy（antigravity tab）→ **有条件批准**（见 §9）  
- **目标**: 在**不推翻**「单进程 / 无 WebView / 主线程单写 State / kube 纯逻辑」主轴的前提下，降低 `internal/app` 膨胀成本、校正文档与真实分层、为后续域功能留下扩展点。

---

## 1. 评审摘要（为何要动）

### 1.1 应保留的正确决策（非目标：不要改）

| 决策 | 理由 |
|---|---|
| Go + mygo 原生 UI，无 WebView | 表格密度与内存路径匹配 K8s 桌面场景 |
| 主线程单写 `State`，后台只投递 channel + `wake` | 避免 State 上的锁与数据竞争 |
| `internal/kube` 零 UI | 可单测、可复用于 MCP |
| 单活跃连接 + 自有 `Transport`、禁 HTTP/2 | 控内存与切 context 泄漏 |
| Helm 走 CLI、凭据不落盘、SSA + 三方合并 | 产品与安全边界清晰 |
| JSON `store` 而非 SQLite | 无历史查询需求 |

### 1.2 真实问题（按严重度）

1. **`internal/app` 上帝包**（~147 Go 文件；`state.go` / `view.go` 体量过大）——并行改功能冲突高、定位成本高。  
2. **DESIGN 对 mygo 隔离表述过强**——实际 `app` 大量依赖 `mygo/ui`；仅 root `mygo` 在 `shell`。升级框架成本被低估。  
3. **域能力「复制粘贴式」扩展**（Applications / Gateway / DRA）——缺统一 Kind/Group 注册点，再加域会继续改四处。  
4. **单连接 + informer LRU 的产品天花板未文档化为路线图决策**——易被当成缺陷反复提出。  
5. **发布面与文档偶发漂移**（Windows 成熟；mac/linux + tag Release 仍在补齐）——不属运行时架构核心，但影响「可交付架构」完整性。

### 1.3 非目标（本次方案明确不做）

- 引入 WebView / React / 插件市场  
- 多用户服务端或嵌入 Helm SDK  
- 为「同时 live 十个集群全量 informer」重做连接模型（除非单独立项）  
- 大爆炸式目录搬迁（一次 PR 搬完所有文件）  
- 重写测试体系

---

## 2. 目标架构（目标态）

```
main / cmd/kubelens-mcp
        │
        ▼
┌───────────────┐     ┌──────────────────────────────────────────┐
│ internal/shell │     │ internal/app                             │
│ 窗口/托盘/更新  │────▶│  facade: State 生命周期、flush、路由        │
│ 只碰 root mygo │     │  domains: hotbar / catalog / dock / helm │
└───────────────┘     │           / edit / cluster / …            │
                      │  仍主线程单写；域代码通过小接口读写 State    │
                      └───────────┬──────────────────────────────┘
                                  │
          ┌───────────────┬───────┴────────┬──────────────┐
          ▼               ▼                ▼              ▼
    internal/kube   internal/model   internal/store  helm/metrics
```

**分层口径（写入 DESIGN 的新表述）**:

- `shell` = 桌面宿主（root `mygo`：窗体、托盘、更新、自检）  
- `app` = UI + 交互编排（`mygo/ui` 合法依赖）  
- `kube` / `model` / `store` / `helm` / `metrics` = 无 UI  

---

## 3. 分阶段方案

### Phase 0 — 文档与约束校准（0.5–1 天，低风险）

**做什么**

1. 修订 `DESIGN.md` §3/§5：纠正「framework 只在 shell」；写明 `app` 使用 `mygo/ui`。  
2. 增加「多集群策略」短节：当前 = 单活跃连接；可选未来 = 旁路健康检查缓存（不含全量 informer）。  
3. `AGENTS.md` 增加目录约定：新功能优先落入域目录，禁止继续无差别往 `state.go` 堆字段（见 Phase 1 门槛）。  
4. README / release workflow 能力表对齐（已实现 vs TODO）。

**完成标准**

- DESIGN/AGENTS 与代码导入关系一致  
- 无行为变更、无 API 变更  

**回滚**: 纯文档，直接 revert。

---

### Phase 1 — `app` 域目录竖切（机械搬迁，2–4 天，中低风险）

**原则**: 先搬文件与 `package app` 不变，或使用 `app/<domain>` 同包拆分（Go：同 `package app` 多目录不合法）。因此采用其一：

- **推荐 A（同包、文件前缀/子目录用 build tags？不可）** → 实际可选：  
  - **A1**: 保持 `package app`，用文件名前缀分域（`hotbar_*.go` 已有）+ `doc.go` 域索引——收益有限。  
  - **A2（推荐）**: 逐步抽出 `internal/app/<domain>` 为**独立 package**，由 `app` 导入；`State` 仍在 `app`，域包只收纯函数 / 渲染助手 / 不循环依赖的类型。  
  - **A3**: `State` 拆成嵌入结构体（`stateHotbar`、`stateDock`…）仍在 `app`，文件按嵌入类型拆分——**本阶段主推**，循环依赖风险最低。

**本阶段主推 A3 + 有限 A2**:

1. 在 `state.go` 中把字段按域收拢到嵌入结构（或明确分区注释 + 迁到 `state_hotbar.go` 等），**不改导出行为**。  
2. 渲染/菜单纯逻辑优先变成 `func (s *State) …` 已拆文件的进一步聚合：  
   - `hotbar`（含 prefs 徽标）  
   - `catalog`（分组、折叠、动态 kind 挂载）  
   - `dock`（logs/term/attach/forward）  
   - `helm`  
   - `edit`（yaml/merge/create）  
   - `cluster`（overview/metrics/clusters manager）  
3. 新增 `internal/app/README.md`（或 AGENTS 一节）列出「域 → 文件」地图。

**完成标准**

- `go test ./internal/app/...` 全绿  
- `state.go` 行数下降（目标：字段定义迁出后主文件 < ~800 行，或至少 Hotbar/Dock/Helm 区块迁出）  
- 无产品行为 diff（截图/关键离线测试不变）

**风险与缓解**

- 嵌入结构重命名易漏引用 → 小步 PR，每域一个 PR  
- 禁止在本阶段改交互语义  

---

### Phase 2 — Kind / Group 注册表（3–5 天，中风险，收益高）

**问题**: Gateway / DRA / Applications 各写一套 catalog 挂载、列、详情段。

**方案**

在 `internal/kube`（数据）+ `internal/app`（UI 声明）引入窄注册 API，例如：

```text
type CatalogContribution struct {
  Group      string
  OrderAfter string   // e.g. "Storage"
  Kinds      []KindRef
  Available  func(disc Discovery) bool  // RBAC / API 存在性
}

type DetailContribution struct {
  ForKind string
  Tab     string
  Build   func(...) []model.Section
}
```

- **kube** 侧：discovery 结果 → 贡献「哪些 kind 可用 + 列 schema」  
- **app** 侧：注册「侧栏组、图标、空态、行菜单」  
- 现有 Gateway/DRA/Applications 改为**实现注册接口**，删除散落硬编码分支（保留行为测试）

**完成标准**

- 至少 2 个现有域（建议 Gateway + DRA）改为注册表驱动  
- 新增域的检查清单写入 AGENTS（「只加 registration + tests」）  
- 发现/隐藏 Forbidden kind 的行为与现网一致  

**风险**

- 过度抽象 → 注册 API 保持「数据为主、回调为辅」，禁止通用插件沙箱  
- 回归 → 依赖已有 `gateway_test` / `dra_test` / catalog 测试作契约  

---

### Phase 3 — UI 适配薄层（可选，2–3 天，为 mygo 升级买保险）

**做什么**

- 对高频控件（`Table` 列预算、`Modal`、`Menu`/`checkItem`、`Tester` 辅助）做极薄 wrapper 于 `internal/app/uiutil` 或 `internal/uikit`  
- **不**追求完整设计系统；只包裹升级时最易碎的调用  

**完成标准**

- 新代码默认走 wrapper；旧代码不强制一次改完  
- DESIGN 删除「升级只改 shell」的暗示，改为「shell + uikit + 页面」

---

### Phase 4 — 多集群策略产品化（可选独立立项）

**仅当产品需要时**:

- Phase 4a: 非活跃 context 的**轻量探活**（version/health），不建 informer  
- Phase 4b: 明确拒绝「多集群同时全量 watch」或给出内存预算模型后再做  

本总方案默认 **不启动 4b**。

---

### Phase 5 — 发布架构（与运行时解耦，可并行）

1. `v*` tag → draft Release（已有 workflow 骨架）  
2. Windows：CI 真代码签名密钥  
3. macOS：dmg + notarize  
4. Linux：选定一种主产物（建议 AppImage 或 .deb 二选一为主）  
5. README 只承诺已绿的平台  

---

## 4. PR 切片建议（执行顺序）

> **已按 agy 复核修订**（原 PR5 uikit 取消；Phase 4 多集群探活推迟；Release 改为信任链完善）。

| PR | 内容 | 预估 |
|---|---|---|
| PR0 | DESIGN/AGENTS：纠正 `mygo/ui` 口径、单活跃连接定位、**MCP 复用红线**；对照最新 main 去重已写内容 | 小 · **已执行** |
| PR1 | `State` 分区 + **按域拆 `flush*`** + Hotbar/Catalog 收敛；**不破坏** `view_state` / `split` 交换契约 | 中 |
| PR2 | Dock / Helm / Edit 文件与状态块收敛；`state.go` 目标可导航（约 ≤1200 行） | 中 · **进行中 / 本机** |
| PR3 | `GroupOrder` / `KindCapabilities` 元数据注册表 + **Applications** 收敛（消掉分散 `if`） | 中 |
| PR4 | Gateway API & DRA **静态声明**迁入同一注册表；`tick*` 保留为域 hook | 中 |
| PR5 | （并行）发布信任链：真签名、`MYGO_UPDATER_PRIVATE_KEY`、真实 `updates.url`、是否纳入 `kubelens-mcp`、mac 公证 / Linux 实机 | 中 |

每 PR：**只搬迁或只抽象一层**；禁止「搬迁 + 行为改动」混提。CI 测试不得依赖宿主 `~/.kube/config` 或脆弱时钟。

---

## 5. 测试与验收门禁

- 强制：`make ci`（fmt / vet / test）  
- 域相关：现有 `TestHotbar*` / Gateway / DRA / Applications / split / install 脚本不因重构失败  
- 内存：若动到 informer/连接，跑 DESIGN §10 的 `TestMemoryBreakdown`（有集群时）  
- 禁止：重构 PR 顺手改主题/文案/功能行为（除非独立 commit 且写明）

---

## 6. 成功指标

| 指标 | 现状体感 | 目标 |
|---|---|---|
| 新域接入点 | 改 catalog + kinds + detail + tests 多处 | 主要加 registration + 测试 |
| `state.go` 职责 | 全域字段堆积 | 字段分区清晰；主文件可导航 |
| DESIGN 可信度 | mygo 隔离表述偏理想 | 与 import 图一致 |
| 回归 | 已有强测 | 重构后零行为 diff |

---

## 7. 请 agy 复核的问题清单

请逐条给出 **同意 / 有条件同意 / 反对**，并说明理由：

1. 是否同意 **不碰** 单进程、单写 State、单活跃连接这三项主轴？  
2. Phase 1 采用 **State 嵌入分区 + 文件拆分（A3）** 是否比直接上多 package（A2）更合适？若否，你建议的拆包边界是什么？  
3. Phase 2 注册表放在 **kube（数据）+ app（UI 声明）** 是否合理？是否应更集中或更分散？  
4. Phase 3 UI 薄封装是否值得现在做，还是等 mygo 真要升级再做？  
5. Phase 4 多集群探活是否应写入近季路线图，还是明确推迟？  
6. PR 切片粒度是否合适？有无应合并/拆开的？  
7. 有无 **遗漏的架构风险**（例如 MCP 与 GUI 双入口、更新公钥、informer LRU 数值）应升为 Phase？  
8. 总方案是否批准进入执行？若有条件，条件是什么？

---

## 8. 参考

- `DESIGN.md` §3–§7、§10  
- `AGENTS.md` 包与工具链约定  
- 架构评审结论（2026-11-28 对话）：app 上帝包 / 文档漂移 / 注册点缺失  
- 现状体量：`internal/app` ~147 个 `.go` 文件；`kube`/`store`/`helm`/`metrics`/`shell` 边界相对干净  

---

## 9. agy 复核结论（2026-11-28）— 已并入本稿

**裁决：有条件批准执行（Conditionally Approved）。**

### 9.1 开工前置条件（必须满足）

1. **按最新 `main` 裁剪 Phase 0 / 原 Phase 5**：勿重复已落地的文档精简与 tag Release 骨架（agy 点名含 `d508e18`、`8012c43`、`96ebb76` 一带变更）。  
2. **Phase 1** 不得破坏 `view_state.go` / `split.go` 分屏交换模型；并**按域拆分 `State.flush()`**。  
3. **取消原 Phase 3（`uikit` 提前封装）**——等真正升级 `mygo` 再按破坏点提取。  
4. **`AGENTS.md` / `DESIGN.md` 写明 MCP 红线**：重构 `kube` 时不得破坏 `NewTypedClient` 轻量路径；MCP 对 `store` **只读**。

### 9.2 额外纳入关注（非立即改连接模型）

- GUI + `kubelens-mcp` 双入口复用边界  
- `flush()` 漏斗耦合（随 Phase 1 拆）  
- 发布信任链缺口（自签 / 更新私钥未进 CI / `updates.url` 占位）  
- Linux CI 确定性（禁依赖本机 kubeconfig / 脆时钟）

### 9.3 §7 摘要

| # | 裁决 |
|---|---|
| 1 主轴不动 | 同意 |
| 2 A3 拆分 | 有条件同意（+ flush 拆分 + 保护 split） |
| 3 注册表 | 有条件同意（静态元数据/能力标志；异步 tick 保留域 hook） |
| 4 uikit 现在做 | **反对**（推迟） |
| 5 多集群探活 | **同意推迟** |
| 6 PR 切片 | 有条件同意 → 见 §4 修订表 |
| 7 遗漏风险 | 见 §9.2 |
| 8 总批 | **有条件批准** |

执行以 §4 修订版 PR0–PR5 为准；原方案中的 Phase 3 uikit 与近季多集群探活不再排期。  
