package app

import (
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/xushc/kubelens/internal/kube"
)

// createTemplate is one kind the window can make, with the smallest object of
// it that works: a name and a namespace are what the form fills in, and the
// editor starts from the rest.
type createTemplate struct {
	// Kind is the catalog's name, or "Namespaces" for a namespace, which the
	// window only makes.
	Kind string
	// Title is what the dialog calls it.
	Title string
	// ClusterScoped kinds take no namespace.
	ClusterScoped bool
	// Template is the object's YAML, given a name and a namespace.
	Template func(name, namespace string) string
}

// createTemplates are the kinds the Create dialog offers, in sidebar order with
// a namespace first.
var createTemplates = []createTemplate{
	{Kind: "Namespaces", Title: "Namespace", ClusterScoped: true, Template: func(name, _ string) string {
		return fmt.Sprintf("apiVersion: v1\nkind: Namespace\nmetadata:\n  name: %s\n", name)
	}},
	{Kind: kube.KindPods, Title: "Pod", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: v1
kind: Pod
metadata:
  name: %s
  namespace: %s
  labels:
    app: %s
spec:
  containers:
    - name: app
      image: nginx:1.27
      ports:
        - containerPort: 80
`, name, ns, name)
	}},
	{Kind: kube.KindDeployments, Title: "Deployment", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: %s
  namespace: %s
spec:
  replicas: 1
  selector:
    matchLabels:
      app: %s
  template:
    metadata:
      labels:
        app: %s
    spec:
      containers:
        - name: app
          image: nginx:1.27
          ports:
            - containerPort: 80
`, name, ns, name, name)
	}},
	{Kind: kube.KindStatefulSets, Title: "StatefulSet", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: %s
  namespace: %s
spec:
  serviceName: %s
  replicas: 1
  selector:
    matchLabels:
      app: %s
  template:
    metadata:
      labels:
        app: %s
    spec:
      containers:
        - name: app
          image: nginx:1.27
`, name, ns, name, name, name)
	}},
	{Kind: kube.KindDaemonSets, Title: "DaemonSet", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: %s
  namespace: %s
spec:
  selector:
    matchLabels:
      app: %s
  template:
    metadata:
      labels:
        app: %s
    spec:
      containers:
        - name: agent
          image: busybox:1.36
          command: ["sh", "-c", "while true; do sleep 3600; done"]
`, name, ns, name, name)
	}},
	{Kind: kube.KindJobs, Title: "Job", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: batch/v1
kind: Job
metadata:
  name: %s
  namespace: %s
spec:
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: job
          image: busybox:1.36
          command: ["sh", "-c", "echo done"]
`, name, ns)
	}},
	{Kind: kube.KindCronJobs, Title: "CronJob", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: batch/v1
kind: CronJob
metadata:
  name: %s
  namespace: %s
spec:
  schedule: "*/5 * * * *"
  jobTemplate:
    spec:
      template:
        spec:
          restartPolicy: Never
          containers:
            - name: job
              image: busybox:1.36
              command: ["sh", "-c", "echo tick"]
`, name, ns)
	}},
	{Kind: kube.KindServices, Title: "Service", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: v1
kind: Service
metadata:
  name: %s
  namespace: %s
spec:
  type: ClusterIP
  selector:
    app: %s
  ports:
    - port: 80
      targetPort: 80
`, name, ns, name)
	}},
	{Kind: kube.KindIngresses, Title: "Ingress", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: %s
  namespace: %s
spec:
  rules:
    - host: %s.example.com
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: %s
                port:
                  number: 80
`, name, ns, name, name)
	}},
	{Kind: kube.KindConfigMaps, Title: "ConfigMap", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: v1
kind: ConfigMap
metadata:
  name: %s
  namespace: %s
data:
  key: value
`, name, ns)
	}},
	{Kind: kube.KindSecrets, Title: "Secret", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: v1
kind: Secret
metadata:
  name: %s
  namespace: %s
type: Opaque
stringData:
  key: value
`, name, ns)
	}},
	{Kind: kube.KindPVCs, Title: "PersistentVolumeClaim", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: %s
  namespace: %s
spec:
  accessModes:
    - ReadWriteOnce
  resources:
    requests:
      storage: 1Gi
`, name, ns)
	}},
	{Kind: kube.KindHPAs, Title: "HorizontalPodAutoscaler", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: %s
  namespace: %s
spec:
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: %s
  minReplicas: 1
  maxReplicas: 5
  metrics:
    - type: Resource
      resource:
        name: cpu
        target:
          type: Utilization
          averageUtilization: 80
`, name, ns, name)
	}},
	{Kind: kube.KindServiceAccounts, Title: "ServiceAccount", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: v1
kind: ServiceAccount
metadata:
  name: %s
  namespace: %s
`, name, ns)
	}},
	{Kind: kube.KindNetworkPolicies, Title: "NetworkPolicy", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: %s
  namespace: %s
spec:
  podSelector:
    matchLabels:
      app: %s
  policyTypes:
    - Ingress
  ingress:
    - from:
        - podSelector: {}
`, name, ns, name)
	}},
	{Kind: kube.KindPDBs, Title: "PodDisruptionBudget", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: policy/v1
kind: PodDisruptionBudget
metadata:
  name: %s
  namespace: %s
spec:
  minAvailable: 1
  selector:
    matchLabels:
      app: %s
`, name, ns, name)
	}},
	{Kind: kube.KindResourceQuotas, Title: "ResourceQuota", Template: func(name, ns string) string {
		return fmt.Sprintf(`apiVersion: v1
kind: ResourceQuota
metadata:
  name: %s
  namespace: %s
spec:
  hard:
    pods: "20"
    requests.cpu: "2"
    requests.memory: 4Gi
`, name, ns)
	}},
}

// templateFor finds the template a kind makes.
func templateFor(kind string) (createTemplate, bool) {
	for _, template := range createTemplates {
		if template.Kind == kind {
			return template, true
		}
	}
	return createTemplate{}, false
}

// createTab hosts the Create resource YAML editor inside the bottom Dock so
// users can inspect resource tables and details while composing manifests.
type createTab struct{}

func (t *createTab) tabLabel() string { return "Create resource" }

func (t *createTab) draw(c *ui.Context, s *State) { s.createDockView(c) }

func (t *createTab) stop() {}

// openCreate opens or focuses the Create resource tab inside the bottom Dock.
func (s *State) openCreate() {
	kind := s.kind
	if _, ok := templateFor(kind); !ok {
		kind = kube.KindPods
	}
	s.createKind = kind
	s.createName = ""
	s.createNS = s.ns
	if s.createNS == "" {
		s.createNS = "default"
	}
	s.createDirty, s.createErr, s.creating = false, "", true
	// A new object has no version in the cluster to be measured against: the
	// freshness check and the merge are for edits of an object that is there.
	s.editBase, s.checkLive = nil, nil
	s.resetCreateYAML()

	idx := -1
	for i, tab := range s.tabs {
		if _, ok := tab.(*createTab); ok {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.tabs = append(s.tabs, &createTab{})
		idx = len(s.tabs) - 1
	}
	s.tab = idx
	s.dockOpen = true
	s.status = "create resource in bottom dock"
}

// resetCreateYAML writes the template for what the form says, replacing what
// the editor holds.
func (s *State) resetCreateYAML() {
	template, ok := templateFor(s.createKind)
	if !ok {
		return
	}
	if s.createEdit.Buffer == nil {
		s.createEdit = editor.State{Label: "YAML"}
		s.createEdit.Buffer = editor.NewBuffer("")
		s.createEdit.Buffer.SetLanguage(editor.LanguageFor("object.yaml"))
	}
	name := s.createName
	if name == "" {
		name = "example"
	}
	namespace := s.createNS
	if template.ClusterScoped {
		namespace = ""
	}
	s.createEdit.Buffer.Reset(template.Template(name, namespace))
	s.createDirty = false
}

// createDockView draws the template toolbar and full-height YAML editor inside
// the bottom Dock tab.
func (s *State) createDockView(c *ui.Context) {
	t := c.Theme()
	names := make([]string, 0, len(createTemplates))
	for _, template := range createTemplates {
		names = append(names, template.Kind)
	}
	ui.Column(c).Fill().Padding(8, 12).Gap(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.End).Children(func() {
			ui.Text(c, "New "+s.createTitle()).FontSize(12.5).Bold().Padding(0, 4, 6, 0)
			before := s.createKind
			ui.Select(c, &s.createKind, names).Width(185).Label(s.tr("Select Template"))
			if s.createKind != before {
				// Another kind is another object: the template follows it.
				s.resetCreateYAML()
			}
			ui.TextInput(c, &s.createName).Width(170).Label(s.tr("Name")).Placeholder("a name of its own")
			if !s.createTemplateScoped() {
				ui.TextInput(c, &s.createNS).Width(140).Label(s.tr("Namespace")).Placeholder("default")
			}
			if ui.Button(c, s.tr("Use the form")).Tooltip("Write the template again from these fields").Clicked() {
				s.resetCreateYAML()
			}
			ui.Spacer(c)
			preview := ui.PrimaryButton(c, s.tr("Preview"))
			if strings.TrimSpace(s.createName) == "" && !s.createDirty {
				preview.Disabled(true)
			}
			if preview.Tooltip("Check the object with the cluster, then review it").Clicked() {
				s.previewCreate()
			}
			if ui.Button(c, s.tr("Close")).Clicked() {
				s.closeCreate()
			}
		})
		if s.createErr != "" {
			ui.Text(c, s.createErr).FontSize(11).TextColor(t.Danger)
		}
		changed := editor.View(c, &s.createEdit).Grow(1).FillWidth()
		if changed.Changed() {
			s.createDirty = true
		}
	})
}

// createTitle names the kind the form will make.
func (s *State) createTitle() string {
	kind := s.createKind
	if kind == "" {
		kind = kube.KindPods
	}
	template, ok := templateFor(kind)
	if !ok {
		return kind
	}
	return template.Title
}

// createTemplateScoped reports whether the kind being made sits in a namespace.
func (s *State) createTemplateScoped() bool {
	template, ok := templateFor(s.createKind)
	if !ok {
		return true
	}
	return !template.ClusterScoped
}

// createResource is where the kind being made is served.
func (s *State) createResource() (schema.GroupVersionResource, bool) {
	if s.createKind == "Namespaces" {
		return corev1.SchemeGroupVersion.WithResource("namespaces"), true
	}
	return kube.KindResource(s.createKind)
}

// closeCreate closes the Create resource dock tab without writing.
func (s *State) closeCreate() {
	s.creating, s.createErr = false, ""
	for i := len(s.tabs) - 1; i >= 0; i-- {
		if _, ok := s.tabs[i].(*createTab); ok {
			s.closeTab(i)
		}
	}
}

// previewCreate checks the object the form built, as an edit is checked: the
// same dry run, the same diff, the same write.
func (s *State) previewCreate() {
	resource, ok := s.createResource()
	if !ok {
		s.createErr = "the window cannot make " + s.createKind
		return
	}
	object, err := objectFrom(s.createEdit.Buffer, "")
	if err != nil {
		s.createErr = err.Error()
		return
	}
	namespace := s.createNS
	if !s.createTemplateScoped() {
		namespace = ""
	}
	name, _ := object["metadata"].(map[string]any)["name"].(string)
	after := ""
	if s.createEdit.Buffer != nil {
		after = s.createEdit.Buffer.String()
	}
	s.check(kube.ApplyOptions{
		Resource:  resource,
		Namespace: namespace,
		Object:    object,
	}, "create", s.createTitle()+" "+name, "", after)
}
