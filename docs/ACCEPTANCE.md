# Kubelens 交付验收清单

这份清单的目的只有一个：**说清楚每一项功能是怎么验的、当时的证据是什么、哪些其实没验**。所有数字都来自 2026-11-26 这次最终验收的实际执行，不抄旧报告。

## 0. 怎么读

| 标记 | 含义 |
|---|---|
| ✅ | 在**真集群**（本机 `docker-desktop`，单节点 v1.36.1）上验过，用例名写在表里 |
| ⚠️ | 验过，但用的是模拟/合成数据（假 API server、脚本化流、造出来的 Prometheus 序列等），真集群上没跑 |
| ❌ | 没验过，或只验到外围 |

口径：这台机器（Windows / Docker Desktop 单节点），命令行一律 `mise exec --`。真集群测试必须显式开 `KUBELENS_CLUSTER=1`，否则跳过。

---

## 1. 最终验收执行（2026-11-26）

| 项目 | 命令 | 结果 |
|---|---|---|
| 静态检查 | `mise exec -- just fmt-check vet` | **exit 0**（gofmt / `go vet ./...` / `go tool mygo vet`） |
| 离线测试 | `mise exec -- go test ./... -count=1 -v` | **306 通过 / 34 跳过 / 0 失败**，8 个包全 green |
| 真集群整套 | `KUBELENS_CLUSTER=1 mise exec -- go test ./internal/app -run TestRealCluster -count=1 -v` | **26 通过 / 3 跳过 / 0 失败**，测试耗时 157.3 s（墙钟 159.0 s） |
| 性能夹具 | `KUBELENS_PERF=1 mise exec -- go test ./internal/app -run 'TestTenThousand\|TestThousandPods' -count=1 -v` | 全通过（数字见 §3） |
| 构建 | `mise exec -- go tool mygo build` | **19.6 s**，产物见 §1.1 |
| 安装包验收 | `pwsh -File tools\verify-install.ps1 -SkipBuild` | **15 项检查 0 失败**（装到临时目录 → 核对 → 自检 → 卸载 → 核对清空） |
| 真窗口内存 | 1.1.0 版 exe，临时 `KUBELENS_CONFIG`，连 `docker-desktop` | 6 / 10 / 15 秒都是 **95.3 MB**、最后一次复测 15 秒 **95.1 MB**，不崩 |
| 版本 | `mygo.json` | **1.1.0**（1.0.0 交付后加了指标加深，功能有增，故升次版本号） |

跳过的 34 个离线用例分三类，都不是失败：31 个 `TestRealCluster*`（要 `KUBELENS_CLUSTER=1`，含新增的 `TestRealClusterMetricsWindows`）、3 个性能夹具（要 `KUBELENS_PERF=1`）、3 个截图用例（要 `KUBELENS_SHOT`；真集群那套里跳过的 3 个正是截图门控的 `TestRealClusterNewWindows` / `TestRealClusterTerminalShot` / `TestRealClusterAttachShot`）。

### 1.1 产物与校验和

路径：`build\windows-amd64\`

| 文件 | 字节 | SHA-256 |
|---|---|---|
| `kubelens-setup-1.1.0-amd64.exe`（安装包） | 10,158,083（9.7 MiB） | `29C24223B614D6890EB20619EFB36E7BAA13B94A1875B89389315CF262503EC2` |
| `Kubelens.exe`（裸程序） | 38,839,808（37.0 MiB） | `F4A200D52E2F3B86A8B1281DB312408158BD1DA073342D98AD13ADEFA4CA6E7D` |
| `ghostty-vt.dll`（终端原生库，必须与 exe 同目录） | 2,173,952（2.1 MiB） | `53E8E2DD979702E8F2C48107AF19BE5A76EFC2E88EB7CF1097218E899665DA41` |

安装包验收逐项（`tools/verify-install.ps1` 输出原文）：安装包存在 → 静默安装退出码 0 → `Kubelens.exe` / `ghostty-vt.dll` / `Uninstall.exe` 到位 → 卸载注册表项写入 → 开始菜单快捷方式写入 → **装好的那份能加载它旁边的终端库** → **装好的那份能在 `kubelens-test/talker` 容器里真跑一条命令** → 卸载退出码 0 → 注册表项/快捷方式/exe/dll/目录全部清空。

---

## 2. 功能验收

| # | 功能 | 怎么验的 | 证据 | 结论 |
|---|---|---|---|---|
| 1 | 浏览与表格 | `TestRealClusterDump`（表格按界面导出 TSV，与 `kubectl get ... -A` 逐格对照，10 种资源）、`TestRealClusterFollowsChanges`（自建命名空间拉 2 副本 Deployment → 扩到 3 → 删掉，全程只靠 watch 让表格自己变） | 本次 dump：11 个命名空间、30 Pod / 18 Deployment / 3 STS / 2 DS / 0 Job / 0 CronJob / 21 Service / 0 Ingress / 1 Node / 13 Event，逐格一致（TSV 在 `build/cluster/`） | ✅ |
| 2 | 任意 CRD 与动态列 | `TestRealClusterDiscovery`：自装 `widgets.kubelens.test` CRD（5 列、priority、条件过滤）→ 侧栏自动出现 → 数据对 `kubectl -o wide` 逐格 → 详情 YAML → 改 → dry run → apply → 删 CRD | 11 个 gloo CRD 加测试 CRD 都在侧栏按 group 出现，`priority>0` 默认隐藏 | ✅ |
| 3 | watch 缓存池 | `TestRealClusterWatchPool` | 看遍所有 kind 后池子稳定在 6 个 watch，超出的真的关掉 | ✅ |
| 4 | 日志 | `TestRealClusterLogs`：真 Pod 双容器 → 跟 app 行流 → 切 sidecar（旧行清空）→ `previous` 被集群拒绝时原样显示 | `previous terminated container "sidecar" … not found` 原文显示 | ✅ |
| 5 | 内嵌终端 | `TestRealClusterTerminal`：真 SPDY exec、Resize、`sh -c 'exit 3'` | 读回 `kubelens-exec-ok / tick 0`；`command terminated with exit code 3` | ✅ |
| 6 | Attach | `TestRealClusterAttach`：attach 到容器里跑着的进程，读到它的输出后 Detach | Detach 后流 0.6 ms 结束，容器仍 Running、日志行数继续涨 | ✅ |
| 7 | 端口转发（Pod） | `TestRealClusterPortForward` | `127.0.0.1` 与 `::1` 都取到 Pod 里的 HTTP 内容；停掉后端口不再应答 | ✅ |
| 8 | 端口转发（Service） | `TestRealClusterServiceForward`：selector → Ready Pod → 解析具名 targetPort | 同上；无后端时 `no pod matches its selector`；UDP/端口不存在有原话 | ✅ |
| 9 | 删除 / 扩缩容 / 滚动重启 | `TestRealClusterActions` | 1→2 副本表格自己到 `2/2`；重启给 Pod 模板打 `restartedAt`；删除必须打名字，打错对话框不放行 | ✅ |
| 9b | Deployment 回滚与暂停 | `TestRealClusterRollout`：真集群改两次模板造 3 个 revision | history 读到 `r1 apply 1, r2 apply 2, r3* apply 3`；回滚到 r1 后模板回到 build 1、控制器记成 revision 4；pause 后改模板不产生新 revision/ReplicaSet（9→9）、resume 后到 revision 5；对已清理的 revision 99 报 `no revision 99` 并说明 limit（`build/v13-rollout-history.png`、`v13-rollout-rollback.png`） | ✅ |
| 10 | cordon / uncordon | `TestRealClusterCordon` | `desktop-control-plane` cordon → 表格 `Ready,SchedulingDisabled` → uncordon → `Ready`；cleanup 兜底、跑完查过 `UNSCHEDULABLE <none>` | ✅ |
| 11 | 批量操作 | `TestRealClusterBatchDelete` | 5 个真 Pod 选 3 个删掉，集群确实剩 2 个（1.59 s）；打错 `delete` 不放行 | ✅ |
| 12 | YAML 编辑 → dry run → apply | `TestRealClusterApply` | 改 label → dry run → diff → apply，集群上真有 `kubelens.io/edited=yes`；`replicas: not-a-number` 时 diff 页显示 `expected numeric (int or float), got string` 且 Write 置灰 | ✅ |
| 13 | apply 冲突接管 | `TestRealClusterTakesTheFieldsOver`：先用 `kubectl apply --server-side --field-manager=kubectl` 抢字段，再在应用里改同一字段 | 先报 `conflict with "kubectl": .spec.replicas`，`Take the fields over` 后成功；非冲突拒绝不出现该按钮 | ✅ |
| 14 | 新建资源 | `TestRealClusterCreate` | 建 Namespace（集群级）与 Pod，建完表格自己出现 | ✅ |
| 15 | Helm 全链路 | `TestRealClusterHelm`：真 helm，在 `kubelens-test` 装本地最小 chart | 装 → 看 values（`color: blue`）→ 坏 YAML dry run 被拒 → 好值升到 revision 2（ConfigMap 真变绿）→ 回滚 revision 1（真变蓝）→ 卸载后表格与 `helm list` 都空 | ✅ |
| 16 | Helm 仓库与从仓库安装 | `TestRealClusterHelmRepo`：进程内 `httptest` 起真 chart 仓库（隔离 `HELM_REPOSITORY_CONFIG/CACHE`） | 加仓库 → 搜到两版本 → 装 0.1.0 → 按仓库版本升 0.2.0（revision 2）→ 卸载 → 删仓库；3.2 s | ✅ |
| 17 | 事件页 | `TestRealClusterEvents` / `TestRealClusterEventsFilteredToNothing` | 造一个拉不到镜像的 Pod 让 kubelet 写 Warning，按 Type=Warning 过滤条数追上 kubectl；双击切到 Pods 标签、切命名空间并选中该 Pod | ✅ |
| 18 | 指标图（对象页） | `TestRealClusterMetricsWindows`：Docker 里跑真 `prom/prometheus:v3.6.0` + recording rules，走 `/api/v1/query_range` | Pod 页画出两个容器 + `pod` 汇总线 + 网络收发；requests/limits 参考线读自真 Pod spec（0.1 / 0.4 cores）；切到 1h 窗口后跨度 59–61 分钟、步长 60 s；`build/deep-pod-15m.png`、`deep-pod-1h.png` | ✅（曲线数值来源见 §3） |
| 18b | 指标图（集群页 / Node 页 / 不可达） | 同上的真 Prometheus | 集群页：allocatable 8 核 / 16 GiB、Top Pod 与节点榜有数据；Node 页四张图有采样；指向 `127.0.0.1:1` 时显示 `The Prometheus did not answer` + `Try again`（`build/deep-cluster.png`、`deep-node.png`、`deep-unreachable.png`） | ✅（曲线数值来源见 §3） |
| 19 | 右键菜单 | `TestRealClusterMenus`：真集群右键真 Pod、复制名字、打开删除对话框但不删 | 动作作用于点中的对象 | ✅ |
| 20 | kubeconfig 多路径 | `TestRealClusterKubeconfigList` | 两个 kubeconfig 合并出 2 个 context，用第二个连上真集群取到 28 个 Pod | ✅ |
| 21 | F5 重连 | `TestRealClusterReconnect` | 28 个 Pod 0.17 s 回来；状态栏显示 `connecting Ns` / `syncing` / `live` / `offline` | ✅ |
| 22 | 多集群切换 | `TestRealClusterTenContexts` | 10 个 context 依次切换 **82–96 ms/次**（最慢 96 ms），goroutine **22→22**、堆 **3844→3867 KiB**，单 context 看 8 种资源后 watch 池仍是 6 | ✅（同为同一后端，见 §3） |
| 23 | 标签页 / 快捷键 / 命令面板 / 设置页 / 欢迎页 | 离线视图测试（`ui.Tester` 无窗口）+ 截图用例：`TestCtrlTabWalksTheTabs` / `TestCtrlDigitJumpsToATab` / `TestCtrlTSendsTheKeyboardToTheCatalog` / `TestCtrlFPutsTheKeyboardInTheFilter` / `TestCtrlLReadsTheChosenPodsLogs` / `TestCtrlJTogglesTheDock`、`TestCommandPalette*`（4 个）、`TestSettingsPageShowsWhatItConfigures`、`TestFirstRunShowsTheWelcomePage` / `TestSkippingTheWelcomeKeepsTheWindowWorking` / `TestStartOpensTheChosenContext` | 快捷键逐个断言；设置页 `Ctrl+,`、欢迎页 `Start`/`Skip`/关页都写配置 | ⚠️（无真集群依赖，但也没在真窗口里人眼看） |
| 24 | 崩溃日志与崩溃页 | 离线用例：真 panic → 断言报告含版本/步骤/栈、日志轮转与保留数、目录不可写时落 stderr；`TestCrashPageShot` 截图 | `%LOCALAPPDATA%\Kubelens\logs` 下 `kubelens.log`（1 MB × 3）+ `crash-<时间>.log` | ⚠️（日志写入与页面渲染验过；进程级致命 panic 由 mygo 兜底，未注入验证） |
| 25 | 安装 / 卸载 | `tools/verify-install.ps1`（真装真卸，不动本机已装的那份） | 15 项 0 失败，见 §1.1 | ✅ |
| 26 | 性能与内存 | 见 §3；真集群 watch 延迟 `TestRealClusterWatchLatency` | 1 万行首帧 18.3 ms、滚动无超 16 ms 帧；新 Pod 到表格**平均 4 ms、最慢 6 ms**，200 个 Pod 同时出现时 8.868 s 到齐（瓶颈在调度）、最慢单帧 flush 2.512 ms；工作集 96.2 MB | ✅（真集群）/⚠️（一万行是合成数据） |
| 27 | 编辑期间对象变了 → 三方合并（1.2.0） | `TestRealClusterMergesAChangeThatArrivedDuringTheEdit`：编辑里加一个标签，同时用 kubectl 加另一个标签；再让两边加同一个标签 | 先出「The cluster changed this object while you were editing it」页并列出集群改的字段；合并后两个标签都在集群里；同一个标签双方写成 `beta`/`prod` → 冲突页逐字段选边 → 选集群侧后集群里是 `prod`，早先合并进去的标签仍在（详见 §8） | ✅ |

---

## 3. 用模拟或合成数据验过的（⚠️）

这几项在真集群上没法制造出同样的规模/数据源，所以先在这里讲清楚它们**到底证明了什么**。

| 项目 | 怎么造的 | 证明了 | 没证明 |
|---|---|---|---|
| 1 万行表格 | `KUBELENS_PERF=1` 合成 10000 行（`ui.NewTester`，1440×900） | 首帧 **18.3 ms**；排序 1.5–6.1 ms；逐键过滤平均 **1.1 ms**、最差 3.1 ms；滚动 1000 帧 p50 **4.46** / p95 8.01 / p99 11.04 / 最差 **15.37 ms**，超 16 ms 帧 **0**；行本身 **213 B/行**（10000 行 2081 KiB），表格含帧缓冲 847 B/行 | 真集群上 1 万行同时在线（本机单节点调度不出 1 万个 Pod） |
| 1000 Pod | 假 API server 喂 1000 个 Pod，**真的 client-go HTTP + informer + 表格** | 连接+list+synced **25.7 ms**、首帧 **19.3 ms**、管线内存 **2626 B/Pod**、1000 行排序 ≤0.6 ms、过滤平均 0.4 ms、突发 1000 个 ADDED 用 **9 帧**消化且最坏帧 **4.43 ms** | 真实控制面/etcd 在 1000 Pod 下的负载与会话行为 |
| 多容器/日志流 | 测试里的脚本化流 + 真集群 `talker` 双容器 Pod | 分批交付（128 行或 50 ms）、暂停丢弃、切容器清空、previous 被拒 | 极端速率下的落盘/丢弃行为 |
| 指标图数据 | Docker 跑真 `prom/prometheus:v3.6.0`，用 recording rule 造出目标 Pod 两个容器、网络、Node 与 allocatable 的序列 | HTTP `/api/v1/query_range`、PromQL（含 `rate` / `sum by` / `topk` / label 过滤）、时间戳解析、多 series 与汇总线、参考线、切窗口、错误/超时/空结果/warnings 都是真的 | 本机集群没有 kubelet / cAdvisor / kube-state-metrics，所以曲线数值不是真容器用量；requests/limits 读自真 Pod spec，是真的 |
| 10 个集群 | 临时 kubeconfig 的 10 个 context **全部指向同一个** `docker-desktop` | 窗口自身的连接 churn、标签/命名空间语义、watch 池、无连接泄漏（HTTP/2 那条真 bug 就是这么查出来的） | 10 个真实不同集群同时在线的带宽与内存 |

---

## 4. 没验的（❌）

| 项目 | 为什么没验 | 影响 |
|---|---|---|
| 托盘图标是否真出现在通知区 | 这台机器桌面截屏全黑；自动化只能验到「发 WM_CLOSE 后进程还活着、窗口不可见」 | 需要人眼瞄一次；托盘失败时会退回"关窗即退出"，不会把应用藏丢 |
| 代码签名 | 1.9.0 起用自签证书签名（见 §16）；系统不信任这张证书，也没买商业证书 | 同事需导入 `.cer`；SmartScreen 仍可能提示一次 |
| 自动更新 | 1.9.0 起有能力（见 §16），但公开更新源仍是占位地址 | 装上后检查更新会失败，直到接上真实源；本机链路已验过 |
| macOS / Linux | 只打包验证过 Windows | 其他平台未构建、未验收 |
| 10 个真实不同集群 | 本机只有一个集群 | 多集群带宽/内存未验，只验了连接 churn |
| 真集群 1000 Pod | 单节点调度不现实（真调度上限约 200） | 控制面规模行为未验 |
| chart values schema 表单 | 功能没做（只用 YAML 编辑器填 values） | 用户要自己知道 chart 有哪些值 |
| Helm 仓库认证/secret | 沿用 helm 自己配置，界面未做 | 私有仓库需先在 helm 里配好 |

---

## 5. 已知边界（不是缺陷，是选择）

- 指标依赖 Prometheus；只有 Pod / Node 的对象页与集群页，没有更细的按容器/按进程视图；Node 的 allocatable 线需要 kube-state-metrics。
- Attach 无 TTY，`vi`/`top` 不会重绘（attach 的固有语义）。
- 端口转发只走 TCP；Service 转发到后端 Pod 端口，不是 nodePort。
- 批量操作顺序执行、无中途取消（关掉对话框后继续，结束状态栏报结果）。
- 命令面板是子串匹配、最多 12 条、无频率排序。
- F5 会关掉打开着的日志/终端/转发标签（它们属于旧连接）。
- 包体 37.0 MiB：保留类型安全与现有架构下 30 MB 不可达（原因与路线代价见 `DESIGN.md` §10.2）；v1 的包体验收是"安装包 < 10 MB + exe/dll 装得上且能用"，已达标。
- 进程级致命 panic（非绘制路径）仍由 mygo 的 `crash.log` 兜底，窗口自己的崩溃页只覆盖绘制帧。

---

## 6. 需要拍板才能继续的三件

1. **商业代码签名证书**（1.9.0 后）：签名链路已通、用的是自签证书；换成商业证书只需改 `mygo.json` 的 `windows.certificate` 与密码环境变量，应用侧不用动。
2. **公开更新源**（1.9.0 后）：机制已在（Ed25519 签名更新 + 本地链路实测），缺的是往哪发布——GitHub Releases（要定账号）或自建 HTTPS/S3；`updates.url` 现在还是占位。
3. **跨平台**：macOS/Linux 打包与验收，需要对应平台或 CI。

**结论**（1.9.0 更新）：功能面可以发给同事试用——所有写操作都在真集群上验过，安装包真装真卸过。发之前要说清三件事：签名是自签的（导入 `.cer` 才不显示"未知发布者"）、更新源还是占位（自动更新只在本机链路验过）、托盘图标需要人眼确认一次。

---

## 7. 追加：指标加深（1.1.0）

1.0.0 交付后做的一轮指标加深，验收同样按三档标注。截图在 `build/deep-*.png`，用例 `TestRealClusterMetricsWindows`（需要 `KUBELENS_CLUSTER=1` 且本机有 Docker）。

| 能力 | 怎么验的 | 证据 | 档 |
|---|---|---|---|
| 时间窗 15m / 1h / 6h / 24h | 离线用例 `TestTheWindowDecidesTheStepAndTheRhythm`（步长与节奏）、`TestAnotherWindowAsksAgainOverTheNewSpan`（换窗后步长 60 s、跨度一小时、写入配置）、`TestClickingAWindowAsksAgainOverIt`（用 `ui.Tester` 真点「6h」，步长变 300 s、配置变 6h）；真集群切到 1h 后断言跨度 59–61 分钟 | 配置 `metricsWindow` 重启保留；`deep-pod-15m.png` 与 `deep-pod-1h.png`（两张图里 Window 控件选中的也不同） | ✅ |
| requests / limits 参考线 | 真集群：`talker` Pod 的容器真的写了 50m/200m 与 32Mi/64Mi，页面从 Pod spec 求和 | 图例 `requested 0.100 cores` / `limit 0.400 cores`、`requested 64.0 MiB` / `limit 128.0 MiB`；两条虚线在图上 | ✅ |
| 多容器按容器画 + 汇总 | 真集群两容器 Pod | CPU 两条容器线 + `pod` 汇总线，图例分别是 app / sidecar / pod | ✅ |
| 网络收发 | 真集群 recording rule 造 `container_network_*` | `Network in` / `Network out` 两张图有采样（`deep-pod-15m.png`） | ⚠️（数值是造的，见 §3） |
| Node 页 CPU/内存/网络 + allocatable | 真集群 recording rule 造 node-exporter 序列与 `kube_node_status_allocatable` | `deep-node.png`；无 kube-state-metrics 时不画 allocatable 线（离线用例 `TestAClusterWithoutAllocatableDrawsNoLine`） | ⚠️ |
| 集群指标页 | 真集群同上的 Prometheus；离线 `TestTheClusterPageIsAlwaysClusterWide`（标签从带命名空间的 pin 打开时，问的仍是整集群，查询里没有 `namespace=`） | `deep-cluster.png`：allocatable 8 核 / 16 GiB、Top 8 Pod（CPU 与内存）、节点 CPU 条形榜 | ⚠️ |
| 未配 Prometheus / 不可达 | 离线 `TestTheMetricsPageSaysWhereToPointAPrometheus`、`TestTheClusterPageSaysWhereToPointAPrometheus`；真集群把地址指向 `127.0.0.1:1` | `deep-unreachable.png`：`The Prometheus did not answer` + 原文 + `Try again` | ✅ |
| 部分查询失败 | 离线每个面板各自记录错误；全部失败才整页报错 | `metrics_view_test.go` 的 refused 用例 | ✅ |
| Prometheus warnings | 离线 `TestWhatThePrometheusWarmedAboutIsShown` | 页面底部原样列出 warning | ✅ |
| 刷新节奏随窗口 | 离线：15m→30 s、1h→1m、6h→2m、24h→5m；`TestTheMetricsPageAsksOnlyWhileItShows` | 页面底部显示 `refreshed every 1m` 等 | ✅ |

数字：`just ci` 离线 **306 通过 / 34 跳过 / 0 失败**；真集群整套 **26 通过 / 3 跳过 / 0 失败（157.3 s）**；构建 **19.6 s**、`Kubelens.exe` **37.0 MiB**、安装包 **9.7 MiB**、真窗口工作集 **95.1–95.3 MB**（6/10/15 s，基线 96.0，无回归）；安装包真装真卸 **15/15**。

## 8. 追加：编辑期间对象变了 → 三方合并（1.2.0）

1.1.0 之后补的一轮：YAML 编辑期间对象被别人改过时，不再只能"放弃重来"或"整体接管字段"，而是把两边的改动合并起来（`internal/kube/merge.go`、`internal/app/merge.go`，设计见 `DESIGN.md` §8.7.1）。

| 能力 | 怎么验的 | 证据 | 档 |
|---|---|---|---|
| 变化检测不看 status | 离线 `TestSameObjectIgnoresTheBookkeeping`（status / managedFields / resourceVersion 变都不算）；`TestAnEditWhoseObjectChangedAsksBeforeWriting` | 只被探针更新的对象不会误报，真集群连续编辑不会反复弹变化页 | ✅ |
| 变化页列出集群改了什么 | 离线 `TestAnEditWhoseObjectChangedAsksBeforeWriting`（`metadata.labels` 被点名）；真集群 `TestRealClusterMerges…` | `build/real-merge-changed.png`：`What the cluster changed: · metadata.labels` + `Cancel` / `Re-fetch and merge` | ✅ |
| 三方合并保留两边改动 | 真集群：应用里加 `kubelens.io/edit=yes`，同时 `kubectl label … team=a` | 合并后集群里两个标签都在（`labels map[kubelens.io/edit:yes team:a]`）；`build/real-merge-diff.png` | ✅ |
| 列表按 merge key 合并 | 离线 `TestAListMergesPerElement`（改镜像 + 别人加 env，同一 containers 列表互不覆盖）、`TestBothAddedAKeyIsOneConflictPerKey` | 内置资源的 schema 决定 merge key；`kindNamed` 里没有的 CRD 只按 map 合并（`TestAKindWithoutSchemaMergesMaps`） | ✅（kube 层单测）/⚠️（CRD 分支只有单测，真集群未造 CRD 冲突） |
| 冲突逐字段选边、不自动选 | 离线 `TestAFieldBothSidesChangedAsksWhichToKeep`（未决定时 Merge 按钮灰、不发请求）、`TestTakingTheClustersValueIsWhatTheMergedObjectCarries`；真集群同标签 `beta`/`prod` | `build/real-merge-conflict.png`：`metadata.labels.stage`、`yours: "beta"` / `cluster: "prod"`、`Keep mine` / `Take the cluster's` | ✅ |
| 合并结果必须再过 dry run + diff | 离线流程测试（`reFetchAndMerge` 后必然出现 `diffOpen` 且那次 Apply 是 dry run） | 合并只改编辑器文本，不写集群；`merged → check → Write` | ✅ |
| 写之前再查一次 | 离线 `TestAnObjectChangedAfterTheCheckAsksAgain`（dry run 通过后对象又变 → 不写、回到变化页） | 写请求数没有增加，`diffOpen` 关闭 | ✅ |
| 写出去不带 resourceVersion | 离线 `TestAnApplyLeavesTheVersionOut`；真集群踩到过 `Operation cannot be fulfilled … the object has been modified`（对象被探针更新后 RV 变旧） | 修掉后真集群合并写成功 | ✅ |
| 合并后 base 换成集群那一版 | 真集群连续两次编辑：第二次不会再报第一次的变化 | 第二次只报自己这次的冲突 | ✅ |

数字（这次实测）：离线 **322 通过 / 35 跳过 / 0 失败**（比 1.1.0 的 306/34 多 16 个用例）；真集群整套 **27 通过 / 3 跳过 / 0 失败（161.6 s）**；真窗口连集群工作集三次 **97.5 / 97.2 / 96.5 MB**（6/10/15 s 同一轮里稳定，仍在 100 MB 线内，基线 95.1–95.3）；`Kubelens.exe` **37.1 MiB**、安装包 **9.7 MiB**；版本 **1.2.0**。截图：`build/real-merge-changed.png`、`real-merge-diff.png`、`real-merge-conflict.png`。
---

## 9. 追加：打磨一轮（1.4.0）

这一轮不加新页面，做四件让人天天用着舒服的事，并做一次内存余量审计（设计见 `DESIGN.md` §8.2 / §8.11 / §10.1b）。

| 能力 | 怎么验的 | 证据 | 档 |
|---|---|---|---|
| 日志按正则过滤 | 离线 `TestTheRegexFilterKeepsWhatTheExpressionMatches`（`handler fail.*boom` 只留一条；同一文本关掉模式后一条不留） | 过滤器有子串/正则两种模式，切换即重算 | ✅ |
| 正则表达式写坏时不清空日志 | 离线 `TestABadRegexKeepsTheLinesTheTabShowed`（`(` 保留原有结果并记下原因，改好后清除） | 半截正则不毁掉正在看的日志，控件下方显示错因 | ✅ |
| 命中高亮 | 离线逻辑同上（`firstMatch` 给出字节区间）；渲染路径只有代码审阅 | **没有截图验证**：高亮是行内底色，换行模式下刻意不拆行 | ⚠️ |
| 上一轮日志/重开流的分隔线 | 离线 `TestThePreviousRunIsMarkedWhereItBegins`（三条线 + 分隔线 + 上一轮三条，标记落在交界处）、`TestAWindowThatFellBehindSaysSo`（丢行标记同为 tab 自己的标记） | 标记行在视图里以 muted 显示，且总是通过过滤 | ✅ |
| 保存日志 | 离线 `TestSavingALogWritesTheLinesAndWhatItRead`（建议文件名 `<pod>-<container>.log`、文件头含 namespace/pod/container、正文含日志行、状态栏显示落盘路径） | 真机对话框走 `mygo.Dialog.Save`；**对话框本身没有自动化验证**（需要人点） | ✅（逻辑）/⚠️（真对话框） |
| 日志上限 4 万行 | 离线 `TestTheFilledRingCostsWhatItCosts`（`KUBELENS_MEMORY=1`） | 119–122 B/行：4 万行 **4.5 MiB**，原 10 万行 11.6 MiB 会顶破 100 MB 预算；真夹具 pod 每秒一行、已写到 6.6 万行，说明上限会碰到 | ✅ |
| 命令面板相关性排序 | 离线 `TestThePaletteRatesARunHigherThanAScatter`（连续命中 > 散落命中；hint 只降级匹配） | 模糊分 + 标题前缀加权 | ✅ |
| 面板打开时先列最近用过的 | 离线 `TestThePaletteOpensOnWhatItWasUsedFor`（最近两条按新到旧排在前；上限 12；重跑一条会提到最前） | 设置文件字段 `recentCommands` | ✅（进程内）/⚠️（重启后仍在只有写盘捕获的测试，未做真重启） |
| kubeconfig 用桌面选择器添加 | 离线 `TestTheDesktopPickerAddsAKubeconfig`（对话框答案经 channel 回主线程；同一路径不重复加入） | 真机走 `mygo.Dialog.Open`；**对话框本身没有自动化验证** | ✅（逻辑）/⚠️（真对话框） |
| 终端选中即复制、键位归终端 | 离线 `TestTheTerminalCopiesOnSelectAndKeepsItsClipboardKeys`（`CopyOnSelectClipboard`；非 macOS 的默认键位确有 Ctrl+Shift+C/V → copy/paste） | 剪贴板真的能复制粘贴需要人操作，自动化只到配置与键位契约 | ✅（配置）/⚠️（真剪贴板） |
| 内存余量审计 | 真窗口 6/12/18 秒工作集 **95.4 MB** 三次一致；环形缓冲按行测量；watch 池、列缓存、指标序列、最近命令逐项核对为有界 | `DESIGN.md` §10.1b | ✅ |

数字（这次现跑）：离线 `go test ./...` **344 通过 / 37 跳过 / 0 失败**；真集群整套 `-run TestRealCluster` **通过（176.8 s，0 失败）**；构建 19.8 s；`Kubelens.exe` 39,028,736 B（37.2 MB）、安装包 `kubelens-setup-1.4.0-amd64.exe` 10,214,816 B（9.7 MiB）；真窗口连集群工作集 **95.4 / 95.4 / 95.4 MB**（6/12/18 s）。

没有做到的：高亮的视觉效果、系统保存/选择对话框、真实剪贴板复制粘贴这三项都只验到逻辑层，需要人点一次；「重启后最近命令还在」只验到写盘调用，没有真的重启窗口再读。



## 10. 追加：拖拽重排与复制日志行（1.5.0）

| 项目 | 怎么验的 | 证据 | 结论 |
|---|---|---|---|
| Hotbar 拖拽重排 | 离线 `TestDraggingAPinMovesItAndKeepsTheOrder`：真拖一条 pin 到另一条上 | 顺序变了、状态栏说 `moved`、`internal/store` 的 saver 收到新顺序（重启后读回由既有的 pins 持久化测试覆盖） | ✅ |
| Hotbar 键盘重排 | 离线 `TestAltMovesThePinOfTheTabShown` / `TestMovingAPinThatIsNotThereSaysSo` | `Alt+↑↓` 移动当前标签对应的那条；到头说「already the first/last pin」；未固定的标签说怎么固定 | ✅ |
| 标签拖拽重排 | 离线 `TestDraggingATabMovesItInTheStrip` / `TestCtrlDigitsFollowTheStripOrder` | 拖最后一个标签到最前 → 顺序变、被拖的标签仍显示；`Ctrl+数字` 跟着新顺序 | ✅ |
| 中键关标签 | 离线 `TestMiddleClickClosesATab` / `TestMiddleClickKeepsTheLastTab` | 中键按下即关；最后一个不关并说明原因 | ✅（按下即关是 v0.10.0 API 下唯一确定的行为） |
| 复制日志选中行 | 离线 `TestCopyingChosenLogLinesKeepsTheOrderOfTheTab` / `...WithoutTimesLeavesTheStampsOut` / `...NothingSaysHowToChoose` / `...LinesTheRingDroppedSaysSo` / `...SkipsTheTabsOwnMarks` | 按日志顺序复制、时间戳跟开关、无选择给提示、被环丢弃的行跳过并放手、自带分隔线不复制 | ✅（逻辑与剪贴板写入）/⚠️（真系统剪贴板需人点一次） |
| mygo 拖拽的两个坑 | 实测对照：同一张表放窗口顶部能重排、放底部静默不触发；`ui.List` 的行挂 `Drag` 不生效 | 记进 `AGENTS.md` §6 与 `DESIGN.md` §8.12；Hotbar 因此改成 `ui.Column` 铺行 | ✅（已绕过，不是我们的缺陷） |

截图：`build/v15-arranged.png`（重排后的窗口：Hotbar 顺序与标签顺序都是拖过的）。拖拽过程本身拍不到，只有结果页与断言。

---

## 11. 追加：分屏（1.6.0）

| 项目 | 怎么验的 | 证据 | 结论 |
|---|---|---|---|
| 分屏能开、能拖、能合 | 离线 `TestSplitProbe`（`ui.SplitPercent` 在工具栏下方：比例、拖动、最小宽度、分隔条键盘、两侧各自拿焦点）、`TestSplitOpensASecondPaneAndKeepsThemSeparate`、`TestClosingTheSplitKeepsEveryTab` | 两个 pane 各自一份过滤；关闭分屏后标签并到左边、重复的 kind 只留一个；比例与开关写进配置 | ✅ |
| 两个 pane 各读各的集群 | 真集群 `TestRealClusterSplitPanes`（左 Pods 右 Deployments） | 两边行数与 client-go 直接列出的相同（27 Pods / 17 Deployments 量级）；watch 池 2–4 条；右边过滤不影响左边 | ✅ |
| 同一资源两个 pane 只用一条 watch | 离线 `TestSplitPanesReadTheirOwnKind` + `TestThePaneTakesTheKeyboardWhenItsTableIsPressed` | inactive pane 走 `Warm`+`TakeOf`；点它的行/标签会让它成为 active | ✅（池里不会为同一 `(kind, namespace)` 开第二条） |
| 快捷键作用于 active pane | 离线 `TestShortcutsActOnTheActivePane` | `Ctrl+W` 只关当前 pane 的标签，另一个 pane 的标签数不变 | ✅ |
| 内存 | 真窗口、配置里 `split: true` | 6/10/15 秒工作集都是 **95.5 MB**（与不分屏同级） | ✅ |
| 窄 pane 的排版 | 截图 `build/v16-split.png` + 实测分隔条位置 | 分屏时列宽按 0.7 缩、过滤条换紧凑版（`More` 菜单）；分隔条在 50% 的 840 DIP 处，不越窗 | ✅ |
| 拖拽/中键/`Ctrl+数字` | 既有 `tabs_drag_test.go` 在分屏结构下照旧全绿 | 标签动作作用于当前 pane 的标签条 | ✅ |
| 对话框跟着 pane | 离线 `TestThePaneTakesTheKeyboardWhenItsTableIsPressed` 与 `runPending` 顺序 | 点到 inactive pane 的按钮打开对话框时，先换 pane 再画对话框 | ✅（逻辑） |

---

## 12. 追加：分屏的毛边（1.7.0）

| 项目 | 怎么验的 | 证据 | 结论 |
|---|---|---|---|
| 窄 pane 按优先级选列 | 离线 `TestFitColumnsKeepsEveryColumnWhenThereIsRoom` / `TestFitColumnsDropsTheColumnsThatWait` / `TestFitColumnsKeepsTheNameWhateverElse` / `TestFitColumnsNeverShowsWhatWasHidden` / `TestSplitPaneChoosesFewerColumns` / `TestTheSplitColumnsFitTheirPane` / `TestNarrowingTheDividerDropsMoreColumns` | 500 DIP 预算下 Pods 只剩 Namespace+Name+Ready+Status；560 DIP 加回 Restarts；10 DIP 只剩 Name；预算 0（整窗）恢复全列；手动隐藏的列在任何预算下都不出现；列宽总和 ≤ 预算；分隔条 28%→62% 列数随之变多又变少 | ✅（逻辑 + 布局断言） |
| 表头不再被截、最后一列不出界 | 截图 `build/v17-split.png`（左右各一种资源） | 左 pane `Namespace / Name / Ready / Status / Restarts`，右 pane `Namespace / Name / Status / Ready / Up-to-date`，表头完整、最后一列落在 pane 内 | ✅ |
| 真实数据下的样子 | 真集群套件 `TestRealCluster*`（173.8 s 全过，含分屏用例） | 行内容与 kubectl 逐格对照的用例在分屏结构下照旧通过 | ✅ |
| inactive pane 的按需页 | 离线 `TestTheInactivePaneShowsTheClusterPage` / `TestHelmOfAnotherNamespaceSaysWhyItWaits` | 集群指标页整集群一致 → 两侧都画；Helm 表命名空间不同 → 说明原因、给 `Ctrl+Shift+N` 取出该 pane | ✅ |
| 标签拖到另一个 pane | 离线 `TestATabDraggedToTheOtherPaneMovesThere` / `TestATabDraggedWhereItIsAlreadyShownMergesIntoIt` / `TestMovingTheLastTabOfAPaneUnspillsTheWindow` | Services 拖到右侧 → 左 pane 剩 Pods+Deployments、右 pane 拿到 Services、状态栏 `moved Services …`；拖到已有同资源的 pane → 并进去、窗口退出分屏且只剩一个 Pods 标签；拖走最后一条 → 自动合回一个 pane | ✅（逻辑 + 状态）；截图 `build/v17-split-drag.png`（拖完的两个 pane + Dock 两个颜色点） |
| 两个 pane 的内容重启后还在 | 离线 `TestTheSettingsSayWhatEachPaneShows` / `TestTheSplitReopensOnWhatEachPaneShowed` / `TestASplitWithoutPaneSettingsOpensOnTheWindowsKind` / `TestAPaneOfAKindThisBuildLacksFallsBack` | 写出 `panes: [{Pods}, {Services, zadig}]`；读回后左右各自回到那个资源与命名空间；老配置缺这一段时右侧按窗口 kind 打开；kind 已不存在时同样退回 | ✅（读写逻辑）；⚠️（没有真的重启窗口再肉眼确认，验证到配置读写） |
| 别的集群的命名空间 | 离线 `TestATabOfAnotherClusterLosesItsNamespaceInEitherPane` | 右侧 pane 标签的 `team-b` 在 `nsOptions` 没有它时被拨回 all namespaces | ✅ |
| Dock 标签的归属与点击 | 离线 `TestClickingADockTabTakesThePaneItCameFrom` / `TestADockTabWithoutASideLeavesThePanesAlone` / `TestPaneOfSide` | 点右侧 pane 开过的日志标签 → 窗口切回左 pane（`pendingPane` 在帧尾生效）；没有 side 的标签不切 pane | ✅（逻辑）；颜色点只能看图，见 `build/v17-split-drag.png` |
| 内存 | 真窗口连集群，6/10/15 秒 | 见下方报告数字 | ✅ |

---

## 13. 这一版的数字（1.7.0，全部来自这次现跑）

| 项目 | 数字 |
|---|---|
| 离线 `go test ./...` | **383 通过 / 41 跳过 / 0 失败**（exit 0） |
| 真集群 `KUBELENS_CLUSTER=1`（`-run TestRealCluster`） | **29 通过 / 3 跳过 / 0 失败**，174.5 s（exit 0） |
| `just ci` | gofmt / `go vet ./...` / `go tool mygo vet` / 测试全绿 |
| 构建 | 21.3 s；`Kubelens.exe` 39,116,288 B（37.3 MiB）；`kubelens-setup-1.7.0-amd64.exe` 10,234,650 B（9.8 MiB）；`ghostty-vt.dll` 2,173,952 B |
| 安装包真装真卸 | `tools/verify-install.ps1 -SkipBuild` **15 项 0 失败**（装到临时目录、装好的那份加载 libghostty-vt 并经 SPDY 在 `kubelens-test/talker` 跑一条命令、卸载后目录/注册表/快捷方式全清） |
| 真窗口工作集（连集群） | 分屏（两个 pane 各一种资源）：6/10/15 秒 **97.1 / 97.1 / 97.2 MB**；不分屏：**97.2 MB** 三次不变——分屏没有额外的常驻开销，与 v1.6 的 95.5 MB 差 1.7 MB 是这一轮集群对象变多，不是分屏带来的 |
| 截图 | `build/v17-split.png`（窄 pane 的列策略）、`build/v17-split-drag.png`（标签拖到右侧后的两个 pane + Dock 的两个颜色点） |

---

## 14. 追加：窄窗与列收尾（1.8.0）

| 项目 | 怎么验的 | 证据 | 结论 |
|---|---|---|---|
| 单 pane 的窄窗口也按优先级收列 | 离线 `TestANarrowWindowDropsColumns`（1440 → 900 → 1440） | 1440 时七列全在；900 时 `Namespace / Name / Ready / Status / Restarts / Age` 六列，`Node` 收在 Columns 里；放宽回 1440 恢复七列 | ✅（逻辑 + 布局断言） |
| 最后一列不贴边、不被切 | 离线 `TestTheWindowKeepsItsColumnsOffTheEdge`；截图 `build/v18-narrow.png`、`build/v18-narrow-wide.png` | 预算 = 表格宽 − 12（滚动条）− 10（边距），900 DIP 下六列表头完整、Age 的值完整；1440 下七列完整 | ✅；⚠️ 之前两版那个「Restarts 被切、Age 看不见」的问题正是这一轮修掉的 |
| 用户的列设置不被自动收起影响 | 离线 `TestANarrowWindowStillHidesWhatTheMenuHid`（1440 / 1100 / 900） | 菜单里隐藏的 Status 在三种宽度下都不出现；自动收起只是本次显示的选择，不写配置 | ✅ |
| 表格在窄窗里不再按 flex 抢宽度 | 代码：`fitColumns` 有预算时给每列定死宽度（名字列拿剩余）；截图对比 `build/v17-narrow.png`（旧：末尾被切）与 `build/v18-narrow.png` | 旧版没有宽度的那一列会让整表按 flex 布局，名字列抢走余量、把末尾列顶到窗口外 | ✅（这一轮的真因） |
| 键盘把标签移到另一个 pane | 离线 `TestCtrlShiftArrowMovesTheTabToTheOtherPane`、`TestTheMoveKeySaysItNeedsASplit`、`TestThePaletteMovesTheTabOnlyWhenThereIsAnotherPane`；截图 `build/v18-narrow-move.png` | `Ctrl+Shift+→` 把左 pane 的 Pods 移到右 pane 末尾（右 pane 标签条变成 Deployments + Pods），左 pane 只剩 Deployments；单 pane 时状态栏说 `the window is one pane: Ctrl+\ splits it first`；命令面板 `action:movetab` 只在分屏时出现，执行结果与按键一致 | ✅（逻辑 + 状态 + 截图） |
| 动态列（CRD）的取舍顺序 | 离线 `TestAColumnTheKindCallsOptionalWaitsBehindTheRest` | 一个把 `priority: 1` 的宽列声明在最前的 CRD：窄预算下保留 `Phase`、收起 `Detail`（可选列优先级 100，排在 kind 自己的列之后） | ✅ |
| 既有行为没被这一轮改坏 | 离线 `just ci` 全绿；真集群套件 `-run TestRealCluster` | 见下方数字；含分屏用例 `TestRealClusterSplitPanes` | ✅ |
| 内存 | 真窗口连集群（`KUBELENS_CONFIG` 指临时配置） | 6/10/15 秒都是 **96.9 MB**，未破 100 MB 线 | ✅ |

**没验到 / 没做**：拖拽过程中的视觉反馈拍不到截图（只验了结果页）；列顺序菜单里调优先级没做（DESIGN §8.13 记了取舍）；`Ctrl+Shift+←` 与 `→` 同义（都移到另一个 pane 的末尾，不区分方向）。

---

## 15. 这一版的数字（1.8.0，全部来自这次现跑）

| 项目 | 数字 |
|---|---|
| 离线 `go test ./...` | **390 通过 / 42 跳过 / 0 失败**（exit 0） |
| 真集群 `KUBELENS_CLUSTER=1`（`-run TestRealCluster`） | **29 通过 / 3 跳过 / 0 失败**，176.4 s（exit 0） |
| `just ci` | gofmt / `go vet ./...` / `go tool mygo vet` / 测试全绿 |
| 构建 | 20.2 s；`Kubelens.exe` 39,118,848 B（37.3 MiB）；`kubelens-setup-1.8.0-amd64.exe` 10,238,549 B（9.8 MiB）；`ghostty-vt.dll` 2,173,952 B |
| 安装包真装真卸 | `tools/verify-install.ps1 -SkipBuild` **15 项 0 失败** |
| 真窗口工作集（连集群） | 6/10/15 秒 **96.9 / 96.9 / 96.9 MB** |
| 截图 | `build/v18-narrow.png`（900 DIP 单 pane：六列完整）、`build/v18-narrow-wide.png`（1440：七列）、`build/v18-narrow-move.png`（键盘移标签后的两个 pane） |

## 16. 追加：代码签名与自动更新（1.9.0，全部来自这次现跑）

| 项目 | 怎么验的 | 证据 | 结论 |
|---|---|---|---|
| 构建产物签名 | `tools/build-signed.ps1`：构建完用 `Get-AuthenticodeSignature` 核对签名者指纹 | `Kubelens.exe`、`ghostty-vt.dll`、`kubelens-setup-1.9.0-amd64.exe` 的签名者都是 `E7C36C0D14ECEF280D4A519B0D1E4B827DFF416D`；脚本 exit 0 | ✅ 真机 |
| 卸载器签名 | `mygo build` 在 NSIS ≥3.08 下连 `Uninstall.exe` 一起签（安装时生成） | `verify-install.ps1` 装出来的那份能加载终端库、能跑 SPDY exec，卸载干净 | ✅ 真机（间接） |
| 系统信任状态 | `Get-AuthenticodeSignature` | `Status = UnknownError`：证书是自签的，根未导入。判据是「有签名 + 指纹一致」，不是 `Valid` | ⚠️ 自签：同事要导入 `kubelens-codesign.cer` |
| 自动更新端到端 | `tools/verify-update.ps1`：静默装 1.8.0 → 指向本地 HTTP 源 → `KUBELENS_SELFTEST=update` → `=version` | **9 项 0 失败**；下载 14,776,430 B；`1.8.0 → 1.9.0`；更新后的 exe 签名指纹仍一致 | ✅ 真机（本地源） |
| 用错私钥的更新被拒 | 同上 `-ExpectFailure`：1.9.0 装好后指向用另一把私钥签的 1.9.1 | **9 项 0 失败**；退出码 1；`the update is not signed with the app's key`；版本仍是 1.9.0 | ✅ 真机 |
| 启动后台检查与设置页 UPDATES | `internal/app` 的 8 个逻辑测试（找到/没有/安装进度/失败保留/不可更新/静默失败不抢状态栏/无 offer 不安装/重启前先写设置） | 测试通过 | ⚠️ 逻辑验过，界面没人眼看 |
| 公开更新源 | `updates.url` 仍是占位 `https://updates.kubelens.invalid/kubelens`（mygo 要求 https） | 未接；`KUBELENS_UPDATE_URL` 只用于本机链路 | ❌ 未接 |
| 商业代码签名证书 | 自签 | `CN=Kubelens Dev`，2029-11-26 到期 | ❌ 未做 |

**这一版的数字（1.9.0）**

| 项目 | 数字 |
|---|---|
| 离线 `go test ./... -count=1 -v` | **398 通过 / 42 跳过 / 0 失败** |
| 真集群 `KUBELENS_CLUSTER=1 -run TestRealCluster` | **29 通过 / 3 跳过（截图门控）/ 0 失败**，177.0 s |
| `just ci` | gofmt / `go vet` / `mygo vet` / 测试全绿 |
| 构建 | 约 35–41 s（含签名与 NSIS）；`Kubelens.exe` 39,360,680 B（37.5 MiB）、`kubelens-setup-1.9.0-amd64.exe` 10,342,416 B（9.9 MiB）、`ghostty-vt.dll` 2,181,800 B（签名后各涨了几 KB）、更新归档 `kubelens-1.9.0-windows-amd64.tar.gz` 14,776,430 B |
| 安装包真装真卸 | `tools/verify-install.ps1 -SkipBuild` **15 项 0 失败** |
| 真窗口工作集（连集群） | 6/10/15 秒 **97.4 / 97.4 / 97.5 MB**（线是 100） |
| 证书/密钥 | `build\signing\`：pfx + password.txt + .cer + thumbprint.txt + `mygo-update.key`；**都不进仓库**，私钥丢失等于已装客户端永久断更新 |

## 17. 追加：布局与层级（1.11.0，全部来自这次现跑）

| 项目 | 怎么验的 | 证据 | 结论 |
|---|---|---|---|
| 宽窗口表格填满 | `columns_spread_test.go`：1440 宽断言列宽总和 ≈ 预算、名字列有上限、顺序不变 | `namespace 165 / name 327 / ready 96 / status 185 / restarts 111 / age 96 / node 195`，总 1175 ≈ 预算；截图 `build/paper-full.png` 无空带 | ✅ 逻辑 + 截图 |
| 行高与圆角 | `internal/app` 的表格测试（`RowHeight = 30`、`RoundRows`）；截图 | 行高 30 DIP；截图见上 | ✅ 截图 |
| 详情面板卡片化 | `TestDetailPanelOpensOnEnter`、`TestDetailPanelShowsAnotherKindsFields`（断言 CONTAINERS / CONDITIONS / 镜像行） | 字段两列网格、容器卡片带边框、条件带状态点；截图 | ✅ 截图 |
| 空态统一 | `empty_states_test.go`：空 kind 给 `Create one`（点开 create 对话框）、过滤无结果给 `Clear the filter`（点了真清空并恢复行）、无 Prometheus 给 `Open settings`（点了真开设置页）；终端断线给 `Reconnect`（逻辑随 `TestNoTerminal…` 覆盖） | 测试通过 | ✅ 逻辑，界面人眼待看 |
| 窄栏 More 菜单 | 表格宽度 < 1000 DIP 时换紧凑过滤条（与分屏同一套） | 截图里开详情面板后看不到被挤出的按钮 | ✅ 截图 |
| 终端跟随明暗 | `TestTheTerminalTakesTheWindowsSide`：Paper → `themeDark=false`，Graphite → `themeDark=true`，`terminalOptions` 带主题 | 测试通过；终端窗口本身没人眼看 | ⚠️ 逻辑 |
| 表头样式 | 确认 `ui.Table` 没有公开的表头字体/颜色 API（`HeaderCell` 只在标题后追加内容） | 结论写进 `docs/UI.md` | ❌ 无法做 |
| 内存 | 真窗口连集群，三次独立启动，6/10/15 秒取样 | **97.8 / 97.8 / 98.5 MB**（线是 100，余量约 1.5 MB） | ⚠️ 账上最紧的一项 |

**这一版的数字（1.11.0）**

| 项目 | 数字 |
|---|---|
| 离线 `just ci` | gofmt / `go vet` / `mygo vet` / 测试全绿（`internal/app` 3.1 s） |
| 构建 | `tools/build-signed.ps1` 成功；`kubelens-setup-1.11.0-amd64.exe` 与 `Kubelens.exe` 签名者指纹 `E7C36C0D14ECEF280D4A519B0D1E4B827DFF416D` |
| 截图 | `build/paper-full.png`、`build/graphite-full.png`（1440×900，Pods 选中行 + 详情 + Dock 日志） |

## 18. 追加：选中行真实路径、可折叠目录树与内存构成（1.11.1，全部来自这次现跑）

| 项目 | 怎么验的 | 证据 | 结论 |
|---|---|---|---|
| 选中行是淡底而不是整块强调色 | 整张表在 `ui.Themed` 的子树里构建，那份主题的 Accent 是 tint（26%）、`AccentText` 是正文色；名字列前 2px 真强调色竖条 | 截图 `build/paper-full.png`（聚焦）、`build/paper-full-unfocused.png`（失焦仍可分辨：208,212,225 → 228,230,237） | ✅ 真集群截图 |
| 截图走真实选中路径 | `TestFullScreenShot` 用 `Tester.Click(行名)` 选中、`Enter` 开详情，并断言 `s.sel` 真的持有该行（只写 `rowIdx` 时控件不画选中，1.11.0 的截图正是因此不真实） | `real_shot_test.go` 的断言 + 三张新截图 | ✅ |
| 目录树默认折叠 | `TestCatalogStartsFolded`：窗口打开时只有分组标题、无 kind 行；CLUSTERS 仍展开 | `build/catalog-folded.png` | ✅ 截图 + 测试 |
| 点标题展开/收起 | `TestClickingAHeadingOpensAndFoldsIt`：点 `WORKLOADS` 出现 Deployments，再点收起 | `build/catalog-expanded.png` | ✅ 截图 + 测试 |
| 展开状态持久化 | `TestCatalogHeadingsSurviveARestart`：`toggleGroup` 写进 `settings.expandedGroups`，同一设置文件的新窗口 `groupOpen` 为真 | 测试通过 | ✅ 逻辑 |
| 折叠分组不进焦点顺序 | 折叠时不构建该分组的 `ui.List`（不是画出来再隐藏） | 代码 + `TestCatalogStartsFolded` 断言无 kind 行 | ✅ 逻辑 |
| 跳到折叠分组里的 kind | `TestAFoldedGroupNamesTheKindItShows`：标题变成 `WORKLOADS · Deployments`，分组保持折叠（选择 (b)） | 测试通过 | ✅ 逻辑 |
| `Ctrl+T` 键盘走查 | `TestCtrlTOpensTheGroupsForTheWalk`：走查期间分组展开、`settings` 未变 | 测试通过 | ✅ 逻辑 |
| 内存构成 | `KUBELENS_CLUSTER=1 KUBELENS_MEMORY=1 go test ./internal/app -run TestMemoryBreakdown -v`（只读堆、不画帧） | 未连集群 2.11 MiB；+连接 0.64；+详情 0.21；+4 万行日志 4.63；+分屏 0.01 | ✅ 现测 |
| 工作集对照 | 同一机器、同一构建脚本，改动前/后各构建一次 | **106.1 MB → 106.8 MB**（+0.7，噪声内）；都高于 100 MB 线，与 1.11.0 记的 97.8 MB 差约 9 MB，疑为显示缩放/GPU 合成差异 | ⚠️ 账上最紧的一项，需重新标定或真正优化 |

**这一版的数字（1.11.1）**

| 项目 | 数字 |
|---|---|
| 离线 `just ci` | gofmt / `go vet` / `mygo vet` / 测试全绿（`internal/app` 约 2.6 s） |
| 截图 | `build/paper-full.png`、`build/graphite-full.png`、`build/paper-full-unfocused.png`、`build/catalog-folded.png`、`build/catalog-expanded.png` |

## 19. 追加：分组名去重、详情字段间距与内存口径（1.11.2，全部来自这次现跑）

| 项目 | 怎么验的 | 证据 | 结论 |
|---|---|---|---|
| 侧栏不再有两个 CLUSTER 标题 | `TestTheCatalogHeadsEveryGroupOnce`：分组名逐个计数必须为 1，且 CLUSTER 组里同时有 Nodes / Events / Cluster metrics | `build/catalog-folded.png`（折叠态只有一个 CLUSTER）与 `build/sidebar-folded.png`（侧栏放大） | ✅ 截图 + 测试 |
| 归并规则 | `kindGroups` 按分组名归并（不再要求「相邻同名」）；`clusterMetricsKind` 用 `kube.GroupCluster` | 代码 + `docs/UI.md` §4.1 新规则 | ✅ |
| 详情字段网格的呼吸感 | 行与行 10 DIP、列与列 18 DIP、标签与值 3 DIP；`Created` 这类长值不贴右边界 | `build/detail-before-after.png`（上=改前，下=改后） | ✅ 截图对比 |
| Go 堆预算（代码能控的量） | `KUBELENS_CLUSTER=1 KUBELENS_MEMORY=1 mise exec -- go test ./internal/app -run TestMemoryBreakdown -v` | 未连接 2.12 / 连集群 2.79 / 详情 3.00 / 4 万行日志环 7.65 / 分屏 7.65 MiB，预算 ≤ 10 MiB | ✅ 现测 |
| 工作集口径（不再当硬指标） | `pwsh -NoProfile -File tools\measure-memory.ps1`：同一构建、可见窗口、15 秒采样、三次 | 119.6 / 119.9 / 119.8 MB（display 1707x1067、GPU `GameViewer Virtual Display Adapter`）；v1.11 记的 97.8 MB 与 v1.11.1 记的 106.1–106.8 MB 不再当门槛 | ⚠️ 只能同环境横向比 |
| 判断规则写进文档 | DESIGN §10.1d 三条口径与两条规则；AGENTS 内存条目改写；§10 目标表删掉「< 100 MB」 | 文档 | ✅ |

**这一版的数字（1.11.2）**

| 项目 | 数字 |
|---|---|
| 离线 `just ci` | gofmt / `go vet` / `mygo vet` / 测试全绿 |
| 构建 | `Kubelens.exe` 39,396,008 B（37.6 MiB）+ `kubelens-setup-1.11.2-amd64.exe` 10,354,640 B（9.9 MiB）+ `ghostty-vt.dll` 2,181,800 B；三个产物的签名者指纹都是 `E7C36C0D14ECEF280D4A519B0D1E4B827DFF416D` |
| 截图 | `build/catalog-folded.png`、`build/sidebar-folded.png`、`build/detail-before-after.png` |
