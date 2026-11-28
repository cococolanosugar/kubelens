package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

type langCode string

const (
	langEN langCode = "en"
	langZH langCode = "zh-CN"
	langTW langCode = "zh-TW"
)

var languageChoices = []langCode{langEN, langZH, langTW}

var languageNames = []string{"English", "简体中文", "繁體中文"}

func languageNamed(raw string) langCode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "zh-cn", "zh_cn", "zh", "zh-hans":
		return langZH
	case "zh-tw", "zh_tw", "zh-hant", "zh-hk":
		return langTW
	default:
		return langEN
	}
}

func languageIndex(code langCode) int {
	for i, c := range languageChoices {
		if c == code {
			return i
		}
	}
	return 0
}

func languageShortLabel(code langCode) string {
	switch code {
	case langZH:
		return "简体中文"
	case langTW:
		return "繁體中文"
	default:
		return "English"
	}
}

func (s *State) currentLang() langCode {
	if s.lang == "" {
		return langEN
	}
	return s.lang
}

func (s *State) setLanguage(code langCode) {
	if code != langEN && code != langZH && code != langTW {
		code = langEN
	}
	if s.currentLang() == code {
		return
	}
	s.lang = code
	s.persist()
	s.status = s.tr("language: ") + languageShortLabel(code)
}

func (s *State) languageMenu(m *ui.Menu) {
	cur := s.currentLang()
	for i, code := range languageChoices {
		target := code
		s.checkItem(m, languageNames[i], cur == target, false, func(*ui.Context) {
			s.setLanguage(target)
		})
	}
}

// tr returns the localized UI string for the active language (default English).
func (s *State) tr(en string) string {
	switch s.currentLang() {
	case langZH:
		if v, ok := zhCNMessages[en]; ok {
			return v
		}
	case langTW:
		if v, ok := zhTWMessages[en]; ok {
			return v
		}
	}
	return en
}

// trGroup returns the localized sidebar heading title (or keeps CRD API group names).
func (s *State) trGroup(group string) string {
	return s.tr(group)
}

// trKind returns the localized sidebar/overview label for a built-in resource item.
func (s *State) trKind(display string) string {
	return s.tr(display)
}

var zhCNMessages = map[string]string{
	// Global / Title / Status bar
	"Settings":       "设置",
	"Search or run…": "搜索或运行…",
	"Go back":        "后退",
	"Go forward":     "前进",
	"Toggle sidebar": "折叠/展开侧栏",
	"Terminal":       "终端",
	"live":           "在线",
	"connecting":     "连接中",
	"syncing":        "同步中",
	"error":          "错误",
	"no kubeconfig":  "无 kubeconfig",
	"no cluster":     "未选择集群",
	"language: ":     "界面语言：",

	// Sidebar / Clusters / Hotbar
	"Switch cluster":                       "切换集群",
	"Filter resources…":                    "过滤资源…",
	"Filter resources":                     "过滤资源",
	"No matching resources":                "无匹配资源",
	"No contexts in kubeconfig":            "kubeconfig 中没有上下文",
	"Add…":                                 "添加…",
	"Reload":                               "重载",
	"Reconnect":                            "重新连接",
	"Disconnect":                           "断开连接",
	"Connect":                              "连接",
	"Copy context name":                    "复制上下文名称",
	"Copy server URL":                      "复制服务器地址",
	"Remove from Hotbar":                   "从 Hotbar 移除",
	"Manage clusters…":                     "管理集群…",
	"Manage clusters & kubeconfigs…":       "管理集群与 kubeconfig…",
	"Kubeconfig settings…":                 "kubeconfig 设置…",
	"All kubeconfig clusters are pinned":   "所有 kubeconfig 集群均已固定",
	"Add kubeconfig file…":                 "添加 kubeconfig 文件…",
	"Pin ":                                 "固定 ",
	"Pin a cluster to Hotbar":              "固定集群到 Hotbar",
	"Manage all clusters & kubeconfigs":    "管理所有集群与 kubeconfig",
	"Reload kubeconfig contexts":           "重新加载 kubeconfig 上下文",
	"Switch to another kubeconfig context": "切换到其他 kubeconfig 上下文",

	// Sidebar groups & key direct/summary items
	"Workloads":          "工作负载",
	"WORKLOADS":          "工作负载",
	"Config":             "配置",
	"CONFIG":             "配置",
	"Network":            "网络",
	"NETWORK":            "网络",
	"Storage":            "存储",
	"STORAGE":            "存储",
	"Access Control":     "访问控制",
	"ACCESS CONTROL":     "访问控制",
	"Custom Resources":   "自定义资源",
	"CUSTOM RESOURCES":   "自定义资源",
	"Overview":           "概览",
	"Workloads overview": "工作负载概览",
	"Cluster metrics":    "集群指标",
	"Nodes":              "节点",
	"Namespaces":         "命名空间",
	"Events":             "事件",
	"Charts":             "应用市场",
	"Releases":           "已安装版本",

	// Filter bar & actions
	"cluster-wide":                "集群范围",
	"All namespaces":              "所有命名空间",
	"All statuses":                "所有状态",
	"Type":                        "类型",
	"Reason":                      "原因",
	"Status":                      "状态",
	"Columns":                     "列设置",
	"Create":                      "新建",
	"Logs":                        "日志",
	"Attach":                      "附加",
	"Forward":                     "端口转发",
	"Refresh":                     "刷新",
	"Install":                     "安装",
	"Repos":                       "仓库",
	"More":                        "更多",
	"Clear the filter":            "清空过滤",
	"Nothing matches this filter": "没有符合过滤条件的条目",
	"Clear the filter or choose another namespace.": "请清空过滤条件或切换命名空间。",
	"Create one":                                 "新建一个",
	"Try again":                                  "重试",
	"Open settings":                              "打开设置",
	"live summary from cluster watches":          "来自集群实时监听的概览汇总",
	"workloads status summary":                   "工作负载状态汇总",
	"helm repositories":                          "Helm 仓库",
	"search & install charts":                    "搜索并安装 Chart",
	"the cluster's own numbers, from Prometheus": "来自 Prometheus 的集群资源指标",

	// Overview dashboard
	"All nodes":                          "全部节点",
	"Worker nodes":                       "工作节点",
	"Control plane":                      "控制平面",
	"CPU usage history":                  "CPU 使用率趋势",
	"Memory usage history":               "内存使用率趋势",
	"Prometheus not configured":          "未配置 Prometheus",
	"Configure Prometheus":               "配置 Prometheus",
	"Metrics unavailable":                "指标暂不可用",
	"Retry":                              "重试",
	"Waiting for cluster samples…":       "等待采集集群样本…",
	"CPU":                                "CPU",
	"Memory":                             "内存",
	"Usage":                              "已用",
	"Requests":                           "请求",
	"Limits":                             "上限",
	"Allocatable":                        "可分配",
	"Capacity":                           "总容量",
	"Running":                            "运行中",
	"CPU requests":                       "CPU 请求占比",
	"Memory requests":                    "内存请求占比",
	"Pod health distribution":            "Pod 健康状态分布",
	"Pods needing attention":             "需关注的 Pod",
	"All pods are running or completed.": "所有 Pod 均处于运行或已完成状态。",
	"Recent warnings":                    "最近告警事件",
	"No warning events in the cluster.":  "集群暂无告警事件。",
	"Warnings":                           "告警",
	"recent cluster warnings":            "最近集群告警",
	"ready":                              "就绪",
	"available":                          "可用",

	// Dock & Create tab
	"+ Shell":         "+ 终端",
	"+ Create":        "+ 新建",
	"Table":           "恢复",
	"Full":            "全屏",
	"Hide":            "收起",
	"Expand":          "展开",
	"Expand dock":     "展开底部栏",
	"Dock":            "底部栏",
	"Create resource": "新建资源",
	"Select Template": "选择模板",
	"Name":            "名称",
	"Namespace":       "命名空间",
	"Use the form":    "按表单重置",
	"Preview":         "预览校验",
	"Close":           "关闭",

	// Helm Charts
	"Helm Charts": "Helm 应用市场",
	"Browse configured repositories and install charts into the cluster": "浏览已配置的仓库并安装 Chart 到集群",
	"Repositories…":                    "管理仓库…",
	"Custom install…":                  "自定义安装…",
	"Repository":                       "仓库",
	"Filter charts":                    "过滤 Chart",
	"Refresh charts":                   "刷新列表",
	"No chart repositories configured": "尚未配置 Chart 仓库",
	"Add a Helm chart repository to search and install charts.": "请先添加 Helm 仓库后再搜索和安装应用。",
	"Manage repositories": "管理仓库",

	// Settings page
	"Kubelens keeps these between runs.": "Kubelens 会在重启之间保留这些偏好设置。",
	"APPEARANCE":                         "外观",
	"LANGUAGE":                           "语言 / LANGUAGE",
	"Choose display language (English by default).": "选择界面显示语言（默认为英文）。",
	"Follow the system's light or dark appearance":  "跟随系统的浅色/深色外观",
	"METRICS":             "指标",
	"Prometheus address":  "Prometheus 地址",
	"Test connection":     "测试连接",
	"Auto-detect":         "自动探测",
	"Save":                "保存",
	"HELM":                "HELM",
	"Find it again":       "重新查找",
	"CLUSTER":             "集群",
	"Context":             "上下文",
	"State":               "状态",
	"FILES":               "配置文件",
	"Copy the path":       "复制路径",
	"Reset what it keeps": "重置保存的状态",
	"LOGS":                "日志",
	"Open the log folder": "打开日志目录",
	"KEYS":                "快捷键",
	"ABOUT":               "关于",
	"Version":             "版本",

	// Notifications, row actions, menus, detail & dialogs
	"Notifications":                "通知中心",
	"Clear all":                    "清空全部",
	"No notifications yet.":        "暂无通知记录。",
	"Row actions":                  "行操作",
	"Open":                         "打开详情",
	"Edit YAML…":                   "编辑 YAML…",
	"Port forward…":                "端口转发…",
	"Scale…":                       "扩缩容…",
	"Trigger now…":                 "立即触发…",
	"Restart…":                     "重启…",
	"Rollout history…":             "发布历史…",
	"Pause rollout…":               "暂停发布…",
	"Resume rollout…":              "恢复发布…",
	"Cordon…":                      "设为不可调度…",
	"Uncordon…":                    "恢复可调度…",
	"Drain…":                       "排空节点…",
	"Copy":                         "复制",
	"Delete…":                      "删除…",
	"Cancel":                       "取消",
	"Delete":                       "删除",
	"Scale":                        "扩缩容",
	"Restart":                      "重启",
	"Cordon":                       "不可调度",
	"Uncordon":                     "恢复调度",
	"Drain":                        "排空",
	"Replicas":                     "副本数",
	"Type the name to confirm":     "输入名称以确认",
	"How many pods should it run?": "设置期望运行的 Pod 副本数：",
	"This cannot be undone. Whatever the object owns goes with it.":                                                "此操作不可撤销，关联创建的子资源也将一并移除。",
	"Its pods are replaced one by one: the service stays up, but every pod restarts.":                              "将按滚动策略逐个重建 Pod：服务保持在线，但所有实例都会重启。",
	"New pods will not be scheduled onto it.":                                                                      "新 Pod 将不再调度到此节点。",
	"Pods may be scheduled onto it again.":                                                                         "节点将重新允许调度新的 Pod。",
	"The pods already on the node stay where they are, and this is reversible.":                                    "当前节点上已运行的 Pod 不受影响，且该操作随时可恢复。",
	"The node is marked unschedulable first, then pods running on it are evicted via the Kubernetes Eviction API.": "将先标记节点不可调度，随后通过 Kubernetes Eviction API 驱逐节点上的 Pod。",
	"Ignore DaemonSet pods": "忽略 DaemonSet Pod",
	"Metrics":               "指标",
	"Created":               "创建时间",
	"RELATED":               "关联对象",
	"DATA":                  "数据",
	"PORTS":                 "端口",
	"CONTAINERS":            "容器",
	"VOLUMES":               "存储卷",
	"CONDITIONS":            "状态条件",
	"LABELS":                "标签",

	// High-frequency core ops features
	"Workload logs":               "工作负载聚合日志",
	"Suspend":                     "暂停",
	"Resume":                      "恢复",
	"Suspend CronJob":             "暂停 CronJob",
	"Resume CronJob":              "恢复 CronJob",
	"Suspend…":                    "暂停调度…",
	"Resume…":                     "恢复调度…",
	"Evict":                       "驱逐",
	"Evict pod":                   "确认驱逐 Pod",
	"Evict…":                      "驱逐…",
	"Node shell":                  "节点终端",
	"Debug":                       "调试",
	"Debug…":                      "调试容器…",
	"Port Forwarding":             "端口转发管理",
	"Active forwards":             "当前转发会话",
	"Saved rules":                 "已保存规则",
	"Save rule":                   "保存规则",
	"Start":                       "启动",
	"Pod or service":              "Pod 或 Service",
	"Port":                        "端口",
	"Local port":                  "本地端口",
	"Live CPU":                    "实时 CPU",
	"Live Memory":                 "实时内存",
	"Debug image":                 "调试镜像",
	"Start debug shell":           "启动调试终端",
	"Target container (optional)": "目标容器（可选）",
	"No active port forwards in this session.":                                                        "当前会话暂无运行中的端口转发。",
	"No saved rules for this cluster yet.":                                                            "当前集群暂无已保存的转发规则。",
	"Active port forwards and saved rules for ":                                                       "当前集群的活动转发会话与已保存规则：",
	"Stops creating new scheduled Jobs until resumed.":                                                "暂停后将不再按计划创建新的 Job，直到手动恢复。",
	"Resumes creating scheduled Jobs on the CronJob's schedule.":                                      "恢复后将按 CronJob 的调度计划继续创建 Job。",
	"Evicts the pod via the Kubernetes Eviction API, respecting PodDisruptionBudgets.":                "通过 Kubernetes Eviction API 优雅驱逐该 Pod，并遵守 PodDisruptionBudget 限制。",
	"Attach debug container to ":                                                                      "为 Pod 添加调试容器：",
	"Adds an ephemeral container sharing the target container's process namespace and opens a shell.": "向该 Pod 注入共享目标容器进程命名空间的临时容器并打开交互终端。",
	// Phase 1: Secret/ConfigMap editing, Detail cards, Per-cluster settings
	"+ Add key":                      "+ 添加 Key",
	"Edit":                           "编辑",
	"Reveal":                         "显示",
	"Delete key":                     "删除 Key",
	"Delete key ":                    "删除 Key ",
	"Edit key ":                      "编辑 Key ",
	"Add key":                        "添加 Key",
	"Key":                            "键名",
	"Value":                          "值",
	"No keys in this Secret yet.":    "此 Secret 暂无键值。",
	"No keys in this ConfigMap yet.": "此 ConfigMap 暂无键值。",
	"Plaintext value (automatically base64-encoded when saved):": "明文值（保存时自动进行 Base64 编码）：",
	"Removes this entry from the object immediately.":            "将立即从该对象中移除此键值。",
	"SCHEDULING":            "调度配置",
	"TOLERATIONS":           "容忍度",
	"PROBES":                "健康探针",
	"TAINTS":                "污点 (TAINTS)",
	"RULES":                 "规则",
	"ANNOTATIONS":           "注解 (ANNOTATIONS)",
	"No taints configured.": "未配置污点。",
	"Taints":                "污点",
	"Edit taints":           "编辑节点污点",
	"Edit taints…":          "编辑污点…",
	"Save taints":           "保存污点",
	"One taint per line as key=value:Effect (NoSchedule, PreferNoSchedule, NoExecute). Clear all lines to remove all taints.": "每行一个污点，格式为 key=value:Effect（支持 NoSchedule / PreferNoSchedule / NoExecute）；清空即移除全部污点。",
	"Cluster settings":                             "集群设置",
	"Cluster settings…":                            "集群设置…",
	"Display alias (optional)":                     "显示别名（可选）",
	"Prometheus URL override":                      "覆盖 Prometheus 地址",
	"Default namespace":                            "默认命名空间",
	"Accessible namespaces (comma-separated)":      "可访问命名空间白名单（逗号分隔）",
	"Local terminal shell (optional)":              "本地终端 Shell（可选）",
	"HTTP proxy URL (optional)":                    "HTTP 代理地址（可选）",
	"Skip TLS certificate verification (insecure)": "跳过 TLS 证书校验（不安全）",
	"Added to the namespace dropdown when cluster-wide namespace listing is restricted by RBAC.": "当 RBAC 禁止列出全部命名空间时，会将此列表加入命名空间下拉菜单。",
	// Phase 2: Helm inspect/diff, Global object search, Built-in kinds
	"Manifest":      "渲染清单",
	"RELEASE NOTES": "发布说明 (RELEASE NOTES)",
	"Diff values":   "对比 Values",
	"Hide diff":     "收起对比",
	"Values diff (left: current release, right: edited)":         "Values 变更对比（左侧：当前版本，右侧：本次修改）",
	"Compare edited values against the release's current values": "将编辑后的 Values 与当前 Release 的值进行对比",
	"Load default values": "载入默认 Values",
	"Chart README":        "查看 README",
	"Priority Classes":    "优先级类",
	"Runtime Classes":     "运行时类",
	"Leases":              "租约 (Leases)",
	"Mutating Webhooks":   "变更 Webhook",
	"Validating Webhooks": "校验 Webhook",
	"Ingress Classes":     "Ingress 类",
	"Volume Attachments":  "卷挂载 (VolumeAttachments)",
}

var zhTWMessages = map[string]string{
	// Global / Title / Status bar
	"Settings":      "設定",
	"Terminal":      "終端機",
	"live":          "在線",
	"connecting":    "連線中",
	"syncing":       "同步中",
	"error":         "錯誤",
	"no kubeconfig": "無 kubeconfig",
	"no cluster":    "未選擇叢集",
	"language: ":    "介面語言：",

	// Sidebar / Clusters / Hotbar
	"Switch cluster":                       "切換叢集",
	"Filter resources…":                    "過濾資源…",
	"Filter resources":                     "過濾資源",
	"No matching resources":                "無符合條件的資源",
	"No contexts in kubeconfig":            "kubeconfig 中沒有上下文",
	"Add…":                                 "新增…",
	"Reload":                               "重新載入",
	"Reconnect":                            "重新連線",
	"Disconnect":                           "中斷連線",
	"Connect":                              "連線",
	"Copy context name":                    "複製上下文名稱",
	"Copy server URL":                      "複製伺服器網址",
	"Remove from Hotbar":                   "從 Hotbar 移除",
	"Manage clusters…":                     "管理叢集…",
	"Manage clusters & kubeconfigs…":       "管理叢集與 kubeconfig…",
	"Kubeconfig settings…":                 "kubeconfig 設定…",
	"All kubeconfig clusters are pinned":   "所有 kubeconfig 叢集均已釘選",
	"Add kubeconfig file…":                 "新增 kubeconfig 檔案…",
	"Pin ":                                 "釘選 ",
	"Pin a cluster to Hotbar":              "釘選叢集至 Hotbar",
	"Manage all clusters & kubeconfigs":    "管理所有叢集與 kubeconfig",
	"Reload kubeconfig contexts":           "重新載入 kubeconfig 上下文",
	"Switch to another kubeconfig context": "切換到其他 kubeconfig 上下文",
	"Search or run…":                       "搜尋或執行…",
	"Go back":                              "上一頁",
	"Go forward":                           "下一頁",
	"Toggle sidebar":                       "收合/展開側欄",

	// Sidebar groups & key direct/summary items
	"Workloads":          "工作負載",
	"WORKLOADS":          "工作負載",
	"Config":             "組態設定",
	"CONFIG":             "組態設定",
	"Network":            "網路",
	"NETWORK":            "網路",
	"Storage":            "儲存",
	"STORAGE":            "儲存",
	"Access Control":     "存取控制",
	"ACCESS CONTROL":     "存取控制",
	"Custom Resources":   "自訂資源",
	"CUSTOM RESOURCES":   "自訂資源",
	"Overview":           "總覽",
	"Workloads overview": "工作負載總覽",
	"Cluster metrics":    "叢集指標",
	"Nodes":              "節點",
	"Namespaces":         "命名空間",
	"Events":             "事件",
	"Charts":             "圖表市集",
	"Releases":           "已安裝版本",

	// Filter bar & actions
	"cluster-wide":                "叢集範圍",
	"All namespaces":              "所有命名空間",
	"All statuses":                "所有狀態",
	"Type":                        "類型",
	"Reason":                      "原因",
	"Status":                      "狀態",
	"Columns":                     "欄位設定",
	"Create":                      "建立",
	"Logs":                        "日誌",
	"Attach":                      "附加",
	"Forward":                     "通訊埠轉發",
	"Refresh":                     "重新整理",
	"Install":                     "安裝",
	"Repos":                       "倉庫",
	"More":                        "更多",
	"Clear the filter":            "清除過濾",
	"Nothing matches this filter": "沒有符合過濾條件的項目",
	"Clear the filter or choose another namespace.": "請清除過濾條件或切換命名空間。",
	"Create one":                                 "建立一個",
	"Try again":                                  "重試",
	"Open settings":                              "開啟設定",
	"live summary from cluster watches":          "來自叢集即時監聽的總覽彙整",
	"workloads status summary":                   "工作負載狀態彙整",
	"helm repositories":                          "Helm 倉庫",
	"search & install charts":                    "搜尋並安裝 Chart",
	"the cluster's own numbers, from Prometheus": "來自 Prometheus 的叢集資源指標",

	// Overview dashboard
	"All nodes":                          "全部節點",
	"Worker nodes":                       "工作節點",
	"Control plane":                      "控制平面",
	"CPU usage history":                  "CPU 使用率趨勢",
	"Memory usage history":               "記憶體使用率趨勢",
	"Prometheus not configured":          "尚未設定 Prometheus",
	"Configure Prometheus":               "設定 Prometheus",
	"Metrics unavailable":                "指標暫時無法取得",
	"Retry":                              "重試",
	"Waiting for cluster samples…":       "等待擷取叢集樣本…",
	"CPU":                                "CPU",
	"Memory":                             "記憶體",
	"Usage":                              "已用",
	"Requests":                           "請求",
	"Limits":                             "上限",
	"Allocatable":                        "可分配",
	"Capacity":                           "總容量",
	"Running":                            "執行中",
	"CPU requests":                       "CPU 請求佔比",
	"Memory requests":                    "記憶體請求佔比",
	"Pod health distribution":            "Pod 健康狀態分佈",
	"Pods needing attention":             "需留意的 Pod",
	"All pods are running or completed.": "所有 Pod 均處於執行或已完成狀態。",
	"Recent warnings":                    "最近警示事件",
	"No warning events in the cluster.":  "叢集暫無警示事件。",
	"Warnings":                           "警示",
	"recent cluster warnings":            "最近叢集警示",
	"ready":                              "就緒",
	"available":                          "可用",

	// Dock & Create tab
	"+ Shell":         "+ 終端機",
	"+ Create":        "+ 建立",
	"Table":           "還原",
	"Full":            "全螢幕",
	"Hide":            "隱藏",
	"Expand":          "展開",
	"Expand dock":     "展開底部列",
	"Dock":            "底部列",
	"Create resource": "建立資源",
	"Select Template": "選擇範本",
	"Name":            "名稱",
	"Namespace":       "命名空間",
	"Use the form":    "依表單重設",
	"Preview":         "預覽驗證",
	"Close":           "關閉",

	// Helm Charts
	"Helm Charts": "Helm 圖表市集",
	"Browse configured repositories and install charts into the cluster": "瀏覽已設定的倉庫並安裝 Chart 至叢集",
	"Repositories…":                    "管理倉庫…",
	"Custom install…":                  "自訂安裝…",
	"Repository":                       "倉庫",
	"Filter charts":                    "過濾 Chart",
	"Refresh charts":                   "重新整理列表",
	"No chart repositories configured": "尚未設定 Chart 倉庫",
	"Add a Helm chart repository to search and install charts.": "請先新增 Helm 倉庫後再搜尋並安裝應用。",
	"Manage repositories": "管理倉庫",

	// Settings page
	"Kubelens keeps these between runs.": "Kubelens 會在重啟之間保留這些偏好設定。",
	"APPEARANCE":                         "外觀",
	"LANGUAGE":                           "語言 / LANGUAGE",
	"Choose display language (English by default).": "選擇介面顯示語言（預設為英文）。",
	"Follow the system's light or dark appearance":  "跟隨系統的淺色/深色外觀",
	"METRICS":             "指標",
	"Prometheus address":  "Prometheus 位址",
	"Test connection":     "測試連線",
	"Auto-detect":         "自動偵測",
	"Save":                "儲存",
	"HELM":                "HELM",
	"Find it again":       "重新尋找",
	"CLUSTER":             "叢集",
	"Context":             "上下文",
	"State":               "狀態",
	"FILES":               "設定檔",
	"Copy the path":       "複製路徑",
	"Reset what it keeps": "重設保留的狀態",
	"LOGS":                "日誌",
	"Open the log folder": "開啟日誌資料夾",
	"KEYS":                "快捷鍵",
	"ABOUT":               "關於",
	"Version":             "版本",

	// Notifications, row actions, menus, detail & dialogs
	"Notifications":                "通知中心",
	"Clear all":                    "清除全部",
	"No notifications yet.":        "尚無通知紀錄。",
	"Row actions":                  "列操作",
	"Open":                         "開啟詳情",
	"Edit YAML…":                   "編輯 YAML…",
	"Port forward…":                "通訊埠轉發…",
	"Scale…":                       "擴縮容…",
	"Trigger now…":                 "立即觸發…",
	"Restart…":                     "重新啟動…",
	"Rollout history…":             "發佈歷程…",
	"Pause rollout…":               "暫停發佈…",
	"Resume rollout…":              "繼續發佈…",
	"Cordon…":                      "設為不可排程…",
	"Uncordon…":                    "恢復可排程…",
	"Drain…":                       "清空節點…",
	"Copy":                         "複製",
	"Delete…":                      "刪除…",
	"Cancel":                       "取消",
	"Delete":                       "刪除",
	"Scale":                        "擴縮容",
	"Restart":                      "重新啟動",
	"Cordon":                       "不可排程",
	"Uncordon":                     "恢復排程",
	"Drain":                        "清空",
	"Replicas":                     "副本數",
	"Type the name to confirm":     "輸入名稱以確認",
	"How many pods should it run?": "設定預期執行的 Pod 副本數：",
	"This cannot be undone. Whatever the object owns goes with it.":                                                "此操作無法復原，所屬的子資源也會一併移除。",
	"Its pods are replaced one by one: the service stays up, but every pod restarts.":                              "將依序重建 Pod：服務維持線上狀態，但所有執行個體皆會重啟。",
	"New pods will not be scheduled onto it.":                                                                      "新的 Pod 將不會再排程至此節點。",
	"Pods may be scheduled onto it again.":                                                                         "節點將重新允許排程新的 Pod。",
	"The pods already on the node stay where they are, and this is reversible.":                                    "目前已在節點上執行的 Pod 不受影響，且此操作可隨時還原。",
	"The node is marked unschedulable first, then pods running on it are evicted via the Kubernetes Eviction API.": "將先標記節點不可排程，再透過 Kubernetes Eviction API 驅逐節點上的 Pod。",
	"Ignore DaemonSet pods": "略過 DaemonSet Pod",
	"Metrics":               "指標",
	"Created":               "建立時間",
	"RELATED":               "關聯物件",
	"DATA":                  "資料",
	"PORTS":                 "通訊埠",
	"CONTAINERS":            "容器",
	"VOLUMES":               "儲存磁碟區",
	"CONDITIONS":            "狀態條件",
	"LABELS":                "標籤",

	// High-frequency core ops features
	"Workload logs":               "工作負載彙整日誌",
	"Suspend":                     "暫停",
	"Resume":                      "繼續",
	"Suspend CronJob":             "暫停 CronJob",
	"Resume CronJob":              "恢復 CronJob",
	"Suspend…":                    "暫停排程…",
	"Resume…":                     "恢復排程…",
	"Evict":                       "驅逐",
	"Evict pod":                   "確認驅逐 Pod",
	"Evict…":                      "驅逐…",
	"Node shell":                  "節點終端機",
	"Debug":                       "除錯",
	"Debug…":                      "除錯容器…",
	"Port Forwarding":             "通訊埠轉發管理",
	"Active forwards":             "目前轉發工作階段",
	"Saved rules":                 "已儲存規則",
	"Save rule":                   "儲存規則",
	"Start":                       "啟動",
	"Pod or service":              "Pod 或 Service",
	"Port":                        "通訊埠",
	"Local port":                  "本機通訊埠",
	"Live CPU":                    "即時 CPU",
	"Live Memory":                 "即時記憶體",
	"Debug image":                 "除錯映像檔",
	"Start debug shell":           "啟動除錯終端機",
	"Target container (optional)": "目標容器（選填）",
	"No active port forwards in this session.":                                                        "目前工作階段尚無執行中的通訊埠轉發。",
	"No saved rules for this cluster yet.":                                                            "此叢集尚無已儲存的轉發規則。",
	"Active port forwards and saved rules for ":                                                       "此叢集的執行中轉發與已儲存規則：",
	"Stops creating new scheduled Jobs until resumed.":                                                "暫停後將不再依排程建立新的 Job，直到恢復為止。",
	"Resumes creating scheduled Jobs on the CronJob's schedule.":                                      "恢復後將依 CronJob 排程繼續建立 Job。",
	"Evicts the pod via the Kubernetes Eviction API, respecting PodDisruptionBudgets.":                "透過 Kubernetes Eviction API 優雅驅逐此 Pod，並遵守 PodDisruptionBudget 限制。",
	"Attach debug container to ":                                                                      "為 Pod 附加除錯容器：",
	"Adds an ephemeral container sharing the target container's process namespace and opens a shell.": "向該 Pod 注入共享目標容器程序命名空間的臨時容器並開啟終端機。",
	// Phase 1: Secret/ConfigMap editing, Detail cards, Per-cluster settings
	"+ Add key":                      "+ 新增 Key",
	"Edit":                           "編輯",
	"Reveal":                         "顯示",
	"Delete key":                     "刪除 Key",
	"Delete key ":                    "刪除 Key ",
	"Edit key ":                      "編輯 Key ",
	"Add key":                        "新增 Key",
	"Key":                            "鍵名",
	"Value":                          "值",
	"No keys in this Secret yet.":    "此 Secret 尚無鍵值。",
	"No keys in this ConfigMap yet.": "此 ConfigMap 尚無鍵值。",
	"Plaintext value (automatically base64-encoded when saved):": "明文值（儲存時自動進行 Base64 編碼）：",
	"Removes this entry from the object immediately.":            "將立即從該物件移除此鍵值。",
	"SCHEDULING":            "排程設定",
	"TOLERATIONS":           "容忍度",
	"PROBES":                "健康探針",
	"TAINTS":                "污點 (TAINTS)",
	"RULES":                 "規則",
	"ANNOTATIONS":           "註解 (ANNOTATIONS)",
	"No taints configured.": "未設定污點。",
	"Taints":                "污點",
	"Edit taints":           "編輯節點污點",
	"Edit taints…":          "編輯污點…",
	"Save taints":           "儲存污點",
	"One taint per line as key=value:Effect (NoSchedule, PreferNoSchedule, NoExecute). Clear all lines to remove all taints.": "每行一個污點，格式為 key=value:Effect（支援 NoSchedule / PreferNoSchedule / NoExecute）；清空即移除全部污點。",
	"Cluster settings":                             "叢集設定",
	"Cluster settings…":                            "叢集設定…",
	"Display alias (optional)":                     "顯示別名（選填）",
	"Prometheus URL override":                      "覆寫 Prometheus 位址",
	"Default namespace":                            "預設命名空間",
	"Accessible namespaces (comma-separated)":      "可存取命名空間白名單（逗號分隔）",
	"Local terminal shell (optional)":              "本機終端機 Shell（選填）",
	"HTTP proxy URL (optional)":                    "HTTP 代理位址（選填）",
	"Skip TLS certificate verification (insecure)": "略過 TLS 憑證驗證（不安全）",
	"Added to the namespace dropdown when cluster-wide namespace listing is restricted by RBAC.": "當 RBAC 禁止列出全部命名空間時，會將此清單加入命名空間下拉選單。",
	// Phase 2: Helm inspect/diff, Global object search, Built-in kinds
	"Manifest":      "渲染清單",
	"RELEASE NOTES": "發佈說明 (RELEASE NOTES)",
	"Diff values":   "對比 Values",
	"Hide diff":     "收起對比",
	"Values diff (left: current release, right: edited)":         "Values 變更對比（左側：目前版本，右側：本次修改）",
	"Compare edited values against the release's current values": "將編輯後的 Values 與目前 Release 的值進行對比",
	"Load default values": "載入預設 Values",
	"Chart README":        "檢視 README",
	"Priority Classes":    "優先權類別",
	"Runtime Classes":     "執行時期類別",
	"Leases":              "租約 (Leases)",
	"Mutating Webhooks":   "變更 Webhook",
	"Validating Webhooks": "驗證 Webhook",
	"Ingress Classes":     "Ingress 類別",
	"Volume Attachments":  "磁碟區掛載 (VolumeAttachments)",
}
