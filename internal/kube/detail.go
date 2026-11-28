package kube

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/duration"
	sigyaml "sigs.k8s.io/yaml"

	"github.com/xushc/kubelens/internal/model"
)

// detailOf fills the parts every kind's detail shares.
func detailOf(object metav1.Object, kind, apiVersion, status string, fields []model.Label) model.Detail {
	return detailAt(object, kind, apiVersion, status, object.GetCreationTimestamp().Time, fields)
}

// detailAt is detailOf for a kind whose headline time is not its creation, as
// an event's last sighting.
func detailAt(object metav1.Object, kind, apiVersion, status string, at time.Time, fields []model.Label) model.Detail {
	var links []model.Link
	for _, ref := range object.GetOwnerReferences() {
		if ref.Kind == "" || ref.Name == "" {
			continue
		}
		links = append(links, model.Link{
			Label:     "Controlled by",
			Kind:      ref.Kind,
			Namespace: object.GetNamespace(),
			Name:      ref.Name,
		})
	}
	return model.Detail{
		Kind:        kind,
		Namespace:   object.GetNamespace(),
		Name:        object.GetName(),
		Status:      status,
		Age:         ageOf(at),
		Created:     at,
		Fields:      fields,
		Labels:      sortedLabels(object.GetLabels()),
		Annotations: sortedLabels(object.GetAnnotations()),
		Links:       links,
		YAML:        yamlOf(object, apiVersion, kind),
	}
}

// ageOf renders how long ago t was, <none> when it never happened.
func ageOf(t time.Time) string {
	if t.IsZero() {
		return "<none>"
	}
	return duration.HumanDuration(time.Since(t))
}

// orNone shows an empty field as kubectl does, rather than as a blank.
func orNone(s string) string {
	if s == "" {
		return "<none>"
	}
	return s
}

// sortedLabels lists an object's labels by name.
func sortedLabels(labels map[string]string) []model.Label {
	out := make([]model.Label, 0, len(labels))
	for name, value := range labels {
		out = append(out, model.Label{Name: name, Value: value})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// yamlOf writes an object the way `kubectl get -o yaml` does. The typed client
// leaves kind and apiVersion off the items it lists, so they are added here: a
// YAML without them is not the object. managedFields, the API server's own
// bookkeeping, is left out as kubectl leaves it out: on a pod that several
// controllers have touched it is hundreds of lines before the spec.
func yamlOf(object any, apiVersion, kind string) string {
	data, err := json.Marshal(object)
	if err != nil {
		return "# the object could not be written as YAML: " + err.Error()
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		return "# the object could not be written as YAML: " + err.Error()
	}
	if metadata, ok := fields["metadata"].(map[string]any); ok {
		delete(metadata, "managedFields")
	}
	if data, err = json.Marshal(fields); err != nil {
		return "# the object could not be written as YAML: " + err.Error()
	}
	var text string
	// JSON is YAML, but the panel reads the same shape kubectl prints.
	if asYAML, err := sigyaml.JSONToYAML(data); err == nil {
		text = string(asYAML)
	} else {
		return "# the object could not be written as YAML: " + err.Error()
	}
	if strings.HasPrefix(text, "apiVersion:") {
		return text
	}
	return "apiVersion: " + apiVersion + "\nkind: " + kind + "\n" + text
}

// ── Pods ─────────────────────────────────────────────────────────────────

// podDetail reads the panel's view of one pod: where it runs, how its
// containers and conditions stand, and the object as YAML.
func podDetail(obj any) model.Detail {
	pod, ok := obj.(*corev1.Pod)
	if !ok {
		return model.Detail{}
	}
	ready, total, restarts := podCounts(pod)
	detail := detailOf(pod, "Pod", "v1", podStatus(pod), []model.Label{
		{Name: "Node", Value: orNone(pod.Spec.NodeName)},
		{Name: "Pod IP", Value: orNone(pod.Status.PodIP)},
		{Name: "Host IP", Value: orNone(pod.Status.HostIP)},
		{Name: "QoS", Value: orNone(string(pod.Status.QOSClass))},
		{Name: "Service account", Value: orNone(pod.Spec.ServiceAccountName)},
		{Name: "Ready", Value: fmt.Sprintf("%d/%d", ready, total)},
		{Name: "Restarts", Value: fmt.Sprint(restarts)},
	})
	detail.Containers = containerDetails(pod)
	detail.Conditions = conditionDetails(pod)
	detail.Scheduling = podSchedulingDetails(pod)
	detail.Tolerations = podTolerationDetails(pod.Spec.Tolerations)
	for _, container := range pod.Spec.Containers {
		for _, port := range container.Ports {
			if port.ContainerPort <= 0 {
				continue
			}
			proto := string(port.Protocol)
			if proto == "" {
				proto = "TCP"
			}
			detail.Ports = append(detail.Ports, model.PortDetail{
				Name:     port.Name,
				Port:     port.ContainerPort,
				Target:   container.Name,
				Protocol: proto,
			})
		}
	}
	if pod.Spec.NodeName != "" {
		detail.Links = append(detail.Links, model.Link{
			Label: "Node", Kind: "Node", Name: pod.Spec.NodeName,
		})
	}
	if pod.Spec.ServiceAccountName != "" {
		detail.Links = append(detail.Links, model.Link{
			Label: "Service account", Kind: "ServiceAccount", Namespace: pod.Namespace, Name: pod.Spec.ServiceAccountName,
		})
	}
	seenLink := map[string]bool{}
	addLink := func(label, kind, name string) {
		if name == "" {
			return
		}
		key := kind + "/" + name
		if seenLink[key] {
			return
		}
		seenLink[key] = true
		detail.Links = append(detail.Links, model.Link{
			Label: label, Kind: kind, Namespace: pod.Namespace, Name: name,
		})
	}
	detail.Volumes = podVolumes(pod)
	detail.PodClaims = podResourceClaims(pod)
	for _, v := range detail.Volumes {
		switch v.Kind {
		case "PersistentVolumeClaim":
			addLink("Volume claim", v.Kind, v.RefName)
		case "ConfigMap":
			addLink("ConfigMap", v.Kind, v.RefName)
		case "Secret":
			addLink("Secret", v.Kind, v.RefName)
		}
	}
	for _, container := range detail.Containers {
		for _, env := range container.EnvRefs {
			if env.Kind != "" && env.RefName != "" {
				addLink(env.Kind, env.Kind, env.RefName)
			}
		}
	}
	return detail
}

// containerDetails describes each init and regular container of the pod, its
// image, state, volume mounts, and environment sources.
func containerDetails(pod *corev1.Pod) []model.ContainerDetail {
	initStatuses := make(map[string]corev1.ContainerStatus, len(pod.Status.InitContainerStatuses))
	for _, status := range pod.Status.InitContainerStatuses {
		initStatuses[status.Name] = status
	}
	statuses := make(map[string]corev1.ContainerStatus, len(pod.Status.ContainerStatuses))
	for _, status := range pod.Status.ContainerStatuses {
		statuses[status.Name] = status
	}
	details := make([]model.ContainerDetail, 0, len(pod.Spec.InitContainers)+len(pod.Spec.Containers))
	for _, container := range pod.Spec.InitContainers {
		details = append(details, buildContainerDetail(container, initStatuses[container.Name], true))
	}
	for _, container := range pod.Spec.Containers {
		details = append(details, buildContainerDetail(container, statuses[container.Name], false))
	}
	return details
}

func buildContainerDetail(container corev1.Container, status corev1.ContainerStatus, init bool) model.ContainerDetail {
	mounts := make([]model.VolumeMountDetail, 0, len(container.VolumeMounts))
	for _, m := range container.VolumeMounts {
		mounts = append(mounts, model.VolumeMountDetail{
			Name:      m.Name,
			MountPath: m.MountPath,
			ReadOnly:  m.ReadOnly,
		})
	}
	var envs []model.EnvRefDetail
	for _, ef := range container.EnvFrom {
		if ef.ConfigMapRef != nil && ef.ConfigMapRef.Name != "" {
			envs = append(envs, model.EnvRefDetail{
				Name:    "*",
				Source:  "envFrom ConfigMap/" + ef.ConfigMapRef.Name,
				Kind:    "ConfigMap",
				RefName: ef.ConfigMapRef.Name,
			})
		}
		if ef.SecretRef != nil && ef.SecretRef.Name != "" {
			envs = append(envs, model.EnvRefDetail{
				Name:    "*",
				Source:  "envFrom Secret/" + ef.SecretRef.Name,
				Kind:    "Secret",
				RefName: ef.SecretRef.Name,
			})
		}
	}
	for _, e := range container.Env {
		ref := model.EnvRefDetail{Name: e.Name}
		switch {
		case e.ValueFrom != nil && e.ValueFrom.ConfigMapKeyRef != nil:
			cm := e.ValueFrom.ConfigMapKeyRef
			ref.Source = fmt.Sprintf("ConfigMap/%s (%s)", cm.Name, cm.Key)
			ref.Kind, ref.RefName = "ConfigMap", cm.Name
		case e.ValueFrom != nil && e.ValueFrom.SecretKeyRef != nil:
			sec := e.ValueFrom.SecretKeyRef
			ref.Source = fmt.Sprintf("Secret/%s (%s)", sec.Name, sec.Key)
			ref.Kind, ref.RefName = "Secret", sec.Name
		case e.ValueFrom != nil && e.ValueFrom.FieldRef != nil:
			ref.Source = "fieldRef: " + e.ValueFrom.FieldRef.FieldPath
		case e.ValueFrom != nil && e.ValueFrom.ResourceFieldRef != nil:
			ref.Source = "resourceField: " + e.ValueFrom.ResourceFieldRef.Resource
		default:
			ref.Source = e.Value
		}
		envs = append(envs, ref)
	}
	return model.ContainerDetail{
		Name:     container.Name,
		Image:    container.Image,
		State:    containerState(status),
		Ready:    status.Ready,
		Restarts: status.RestartCount,
		Init:     init,
		Mounts:   mounts,
		EnvRefs:  envs,
		Probes:   containerProbes(container),
	}
}

func containerProbes(c corev1.Container) []string {
	var out []string
	if p := formatProbe("Liveness", c.LivenessProbe); p != "" {
		out = append(out, p)
	}
	if p := formatProbe("Readiness", c.ReadinessProbe); p != "" {
		out = append(out, p)
	}
	if p := formatProbe("Startup", c.StartupProbe); p != "" {
		out = append(out, p)
	}
	return out
}

func formatProbe(kind string, p *corev1.Probe) string {
	if p == nil {
		return ""
	}
	action := ""
	switch {
	case p.HTTPGet != nil:
		action = fmt.Sprintf("http-get :%s%s", p.HTTPGet.Port.String(), p.HTTPGet.Path)
	case p.TCPSocket != nil:
		action = fmt.Sprintf("tcp :%s", p.TCPSocket.Port.String())
	case p.Exec != nil && len(p.Exec.Command) > 0:
		action = "exec " + strings.Join(p.Exec.Command, " ")
	case p.GRPC != nil:
		action = fmt.Sprintf("grpc :%d", p.GRPC.Port)
	}
	if action == "" {
		action = "configured"
	}
	return fmt.Sprintf("%s: %s (delay %ds, period %ds)", kind, action, p.InitialDelaySeconds, p.PeriodSeconds)
}

func podSchedulingDetails(pod *corev1.Pod) []model.Label {
	var out []model.Label
	if len(pod.Spec.NodeSelector) > 0 {
		out = append(out, model.Label{Name: "Node selector", Value: selectorText(pod.Spec.NodeSelector)})
	}
	if pod.Spec.PriorityClassName != "" {
		out = append(out, model.Label{Name: "Priority class", Value: pod.Spec.PriorityClassName})
	}
	if pod.Spec.RuntimeClassName != nil && *pod.Spec.RuntimeClassName != "" {
		out = append(out, model.Label{Name: "Runtime class", Value: *pod.Spec.RuntimeClassName})
	}
	if pod.Spec.RestartPolicy != "" {
		out = append(out, model.Label{Name: "Restart policy", Value: string(pod.Spec.RestartPolicy)})
	}
	if pod.Spec.HostNetwork {
		out = append(out, model.Label{Name: "Host network", Value: "true"})
	}
	if pod.Spec.Affinity != nil {
		var kinds []string
		if pod.Spec.Affinity.NodeAffinity != nil {
			kinds = append(kinds, "NodeAffinity")
		}
		if pod.Spec.Affinity.PodAffinity != nil {
			kinds = append(kinds, "PodAffinity")
		}
		if pod.Spec.Affinity.PodAntiAffinity != nil {
			kinds = append(kinds, "PodAntiAffinity")
		}
		if len(kinds) > 0 {
			out = append(out, model.Label{Name: "Affinity", Value: strings.Join(kinds, ", ")})
		}
	}
	return out
}

func podTolerationDetails(tols []corev1.Toleration) []string {
	out := make([]string, 0, len(tols))
	for _, tol := range tols {
		left := tol.Key
		if left == "" {
			left = "*"
		}
		switch tol.Operator {
		case corev1.TolerationOpExists:
			if tol.Effect != "" {
				out = append(out, left+" (Exists):"+string(tol.Effect))
			} else {
				out = append(out, left+" (Exists)")
			}
		default:
			if tol.Value != "" {
				left += "=" + tol.Value
			}
			if tol.Effect != "" {
				left += ":" + string(tol.Effect)
			}
			out = append(out, left)
		}
	}
	return out
}

func podVolumes(pod *corev1.Pod) []model.VolumeDetail {
	out := make([]model.VolumeDetail, 0, len(pod.Spec.Volumes))
	for _, vol := range pod.Spec.Volumes {
		item := model.VolumeDetail{Name: vol.Name}
		switch {
		case vol.PersistentVolumeClaim != nil:
			item.Kind = "PersistentVolumeClaim"
			item.RefName = vol.PersistentVolumeClaim.ClaimName
			item.Source = "PVC: " + vol.PersistentVolumeClaim.ClaimName
		case vol.ConfigMap != nil:
			item.Kind = "ConfigMap"
			item.RefName = vol.ConfigMap.Name
			item.Source = "ConfigMap: " + vol.ConfigMap.Name
		case vol.Secret != nil:
			item.Kind = "Secret"
			item.RefName = vol.Secret.SecretName
			item.Source = "Secret: " + vol.Secret.SecretName
		case vol.EmptyDir != nil:
			if vol.EmptyDir.Medium == corev1.StorageMediumMemory {
				item.Source = "EmptyDir (Memory)"
			} else {
				item.Source = "EmptyDir"
			}
		case vol.HostPath != nil:
			item.Source = "HostPath: " + vol.HostPath.Path
		case vol.Projected != nil:
			item.Source = "Projected"
		case vol.DownwardAPI != nil:
			item.Source = "DownwardAPI"
		case vol.CSI != nil:
			item.Source = "CSI: " + vol.CSI.Driver
		default:
			item.Source = "Other"
		}
		out = append(out, item)
	}
	return out
}

// containerState says where a container stands, as kubectl describes it.
func containerState(status corev1.ContainerStatus) string {
	switch {
	case status.State.Running != nil:
		return "Running since " + duration.HumanDuration(time.Since(status.State.Running.StartedAt.Time))
	case status.State.Waiting != nil:
		if reason := status.State.Waiting.Reason; reason != "" {
			return "Waiting: " + reason
		}
		return "Waiting"
	case status.State.Terminated != nil:
		if reason := status.State.Terminated.Reason; reason != "" {
			return "Terminated: " + reason
		}
		return "Terminated"
	default:
		return "Unknown"
	}
}

// conditionDetails describes each condition the cluster reports.
func conditionDetails(pod *corev1.Pod) []model.ConditionDetail {
	details := make([]model.ConditionDetail, 0, len(pod.Status.Conditions))
	for _, condition := range pod.Status.Conditions {
		details = append(details, model.ConditionDetail{
			Type:   string(condition.Type),
			Status: string(condition.Status),
			Reason: condition.Reason,
		})
	}
	return details
}

// ── Workloads ────────────────────────────────────────────────────────────

func deploymentDetail(obj any) model.Detail {
	deployment, ok := obj.(*appsv1.Deployment)
	if !ok {
		return model.Detail{}
	}
	fields := []model.Label{
		{Name: "Ready", Value: fmt.Sprintf("%d/%d", deployment.Status.ReadyReplicas, replicas(deployment.Spec.Replicas))},
		{Name: "Up-to-date", Value: fmt.Sprint(deployment.Status.UpdatedReplicas)},
		{Name: "Available", Value: fmt.Sprint(deployment.Status.AvailableReplicas)},
		{Name: "Strategy", Value: string(deployment.Spec.Strategy.Type)},
		{Name: "Images", Value: orNone(images(deployment.Spec.Template.Spec.Containers))},
	}
	revision := 0
	if value := deployment.Annotations[revisionAnnotation]; value != "" {
		fields = append(fields, model.Label{Name: "Revision", Value: value})
		revision, _ = strconv.Atoi(value)
	}
	if deployment.Spec.Paused {
		// A paused rollout is not a status: the deployment is still available
		// and progressing, it just stops making new pods until it resumes. It
		// is said here, and the menu says what to do about it.
		fields = append(fields, model.Label{Name: "Rollout", Value: "paused"})
	}
	detail := detailOf(deployment, "Deployment", "apps/v1", deploymentStatus(deployment), fields)
	detail.Paused, detail.Revision = deployment.Spec.Paused, revision
	if deployment.Spec.Selector != nil && len(deployment.Spec.Selector.MatchLabels) > 0 {
		detail.Selector = deployment.Spec.Selector.MatchLabels
	}
	return detail
}

func statefulSetDetail(obj any) model.Detail {
	set, ok := obj.(*appsv1.StatefulSet)
	if !ok {
		return model.Detail{}
	}
	detail := detailOf(set, "StatefulSet", "apps/v1", statefulSetRow(set).Status, []model.Label{
		{Name: "Ready", Value: fmt.Sprintf("%d/%d", set.Status.ReadyReplicas, replicas(set.Spec.Replicas))},
		{Name: "Current", Value: fmt.Sprint(set.Status.CurrentReplicas)},
		{Name: "Service", Value: orNone(set.Spec.ServiceName)},
		{Name: "Strategy", Value: string(set.Spec.UpdateStrategy.Type)},
		{Name: "Images", Value: orNone(images(set.Spec.Template.Spec.Containers))},
	})
	if set.Spec.Selector != nil && len(set.Spec.Selector.MatchLabels) > 0 {
		detail.Selector = set.Spec.Selector.MatchLabels
	}
	return detail
}

func daemonSetDetail(obj any) model.Detail {
	set, ok := obj.(*appsv1.DaemonSet)
	if !ok {
		return model.Detail{}
	}
	detail := detailOf(set, "DaemonSet", "apps/v1", daemonSetRow(set).Status, []model.Label{
		{Name: "Desired", Value: fmt.Sprint(set.Status.DesiredNumberScheduled)},
		{Name: "Ready", Value: fmt.Sprint(set.Status.NumberReady)},
		{Name: "Available", Value: fmt.Sprint(set.Status.NumberAvailable)},
		{Name: "Strategy", Value: string(set.Spec.UpdateStrategy.Type)},
		{Name: "Images", Value: orNone(images(set.Spec.Template.Spec.Containers))},
	})
	if set.Spec.Selector != nil && len(set.Spec.Selector.MatchLabels) > 0 {
		detail.Selector = set.Spec.Selector.MatchLabels
	}
	return detail
}

func jobDetail(obj any) model.Detail {
	job, ok := obj.(*batchv1.Job)
	if !ok {
		return model.Detail{}
	}
	want := int32(1)
	if job.Spec.Completions != nil {
		want = *job.Spec.Completions
	}
	started := "<none>"
	if job.Status.StartTime != nil {
		started = job.Status.StartTime.Format("2006-01-02 15:04:05")
	}
	detail := detailOf(job, "Job", "batch/v1", jobStatus(job), []model.Label{
		{Name: "Completions", Value: fmt.Sprintf("%d/%d", job.Status.Succeeded, want)},
		{Name: "Duration", Value: jobDuration(job)},
		{Name: "Active", Value: fmt.Sprint(job.Status.Active)},
		{Name: "Failed", Value: fmt.Sprint(job.Status.Failed)},
		{Name: "Started", Value: started},
		{Name: "Images", Value: orNone(images(job.Spec.Template.Spec.Containers))},
	})
	if job.Spec.Selector != nil && len(job.Spec.Selector.MatchLabels) > 0 {
		detail.Selector = job.Spec.Selector.MatchLabels
	}
	return detail
}

func cronJobDetail(obj any) model.Detail {
	job, ok := obj.(*batchv1.CronJob)
	if !ok {
		return model.Detail{}
	}
	last := "<none>"
	if job.Status.LastScheduleTime != nil {
		last = job.Status.LastScheduleTime.Format("2006-01-02 15:04:05")
	}
	return detailOf(job, "CronJob", "batch/v1", cronJobRow(job).Status, []model.Label{
		{Name: "Schedule", Value: job.Spec.Schedule},
		{Name: "Suspend", Value: fmt.Sprint(job.Spec.Suspend != nil && *job.Spec.Suspend)},
		{Name: "Active", Value: fmt.Sprint(len(job.Status.Active))},
		{Name: "Last schedule", Value: last},
		{Name: "Concurrency", Value: string(job.Spec.ConcurrencyPolicy)},
		{Name: "Images", Value: orNone(images(job.Spec.JobTemplate.Spec.Template.Spec.Containers))},
	})
}

// ── Networking ───────────────────────────────────────────────────────────

func serviceDetail(obj any) model.Detail {
	service, ok := obj.(*corev1.Service)
	if !ok {
		return model.Detail{}
	}
	detail := detailOf(service, "Service", "v1", string(service.Spec.Type), []model.Label{
		{Name: "Type", Value: string(service.Spec.Type)},
		{Name: "Cluster IP", Value: orNone(service.Spec.ClusterIP)},
		{Name: "External IP", Value: externalAddresses(service)},
		{Name: "Ports", Value: servicePorts(service.Spec.Ports)},
		{Name: "Selector", Value: orNone(selectorText(service.Spec.Selector))},
		{Name: "Session affinity", Value: orNone(string(service.Spec.SessionAffinity))},
	})
	for _, port := range service.Spec.Ports {
		if port.Port <= 0 {
			continue
		}
		proto := string(port.Protocol)
		if proto == "" {
			proto = "TCP"
		}
		target := ""
		if s := port.TargetPort.String(); s != "" && s != "0" {
			target = s
		}
		detail.Ports = append(detail.Ports, model.PortDetail{
			Name:     port.Name,
			Port:     port.Port,
			Target:   target,
			Protocol: proto,
		})
	}
	if len(service.Spec.Selector) > 0 {
		detail.Selector = service.Spec.Selector
	}
	return detail
}

// selectorText writes a selector the way kubectl shows one.
func selectorText(selector map[string]string) string {
	if len(selector) == 0 {
		return ""
	}
	parts := make([]string, 0, len(selector))
	for name, value := range selector {
		parts = append(parts, name+"="+value)
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func ingressDetail(obj any) model.Detail {
	ingress, ok := obj.(*networkingv1.Ingress)
	if !ok {
		return model.Detail{}
	}
	detail := detailOf(ingress, "Ingress", "networking.k8s.io/v1", ingressClass(ingress), []model.Label{
		{Name: "Class", Value: orNone(ingressClass(ingress))},
		{Name: "Hosts", Value: ingressHosts(ingress)},
		{Name: "Address", Value: ingressAddress(ingress)},
		{Name: "Paths", Value: orNone(ingressPaths(ingress))},
		{Name: "TLS", Value: orNone(ingressTLS(ingress))},
	})
	seenSvc := map[string]bool{}
	for _, rule := range ingress.Spec.Rules {
		if rule.HTTP == nil {
			continue
		}
		host := rule.Host
		if host == "" {
			host = "*"
		}
		for _, path := range rule.HTTP.Paths {
			pt := "Prefix"
			if path.PathType != nil {
				pt = string(*path.PathType)
			}
			svcName := ""
			if path.Backend.Service != nil {
				svcName = path.Backend.Service.Name
			}
			p := path.Path
			if p == "" {
				p = "/"
			}
			detail.IngressRules = append(detail.IngressRules, model.IngressRuleDetail{
				Host:        host,
				Path:        p,
				PathType:    pt,
				Backend:     ingressBackend(path.Backend),
				ServiceName: svcName,
			})
			if svcName != "" && !seenSvc[svcName] {
				seenSvc[svcName] = true
				detail.Links = append(detail.Links, model.Link{
					Label: "Backend service", Kind: "Service", Namespace: ingress.Namespace, Name: svcName,
				})
			}
		}
	}
	return detail
}

// ingressPaths lists what each rule sends where.
func ingressPaths(ingress *networkingv1.Ingress) string {
	paths := make([]string, 0, 4)
	for _, rule := range ingress.Spec.Rules {
		if rule.HTTP == nil {
			continue
		}
		for _, path := range rule.HTTP.Paths {
			host := rule.Host
			if host == "" {
				host = "*"
			}
			paths = append(paths, fmt.Sprintf("%s%s → %s", host, path.Path, ingressBackend(path.Backend)))
		}
	}
	return strings.Join(paths, ", ")
}

// ingressBackend names the service a path leads to.
func ingressBackend(backend networkingv1.IngressBackend) string {
	if backend.Service == nil {
		return "?"
	}
	if backend.Service.Port.Name != "" {
		return fmt.Sprintf("%s:%s", backend.Service.Name, backend.Service.Port.Name)
	}
	return fmt.Sprintf("%s:%d", backend.Service.Name, backend.Service.Port.Number)
}

// ingressTLS lists the hosts that get a certificate.
func ingressTLS(ingress *networkingv1.Ingress) string {
	hosts := make([]string, 0, len(ingress.Spec.TLS))
	for _, tls := range ingress.Spec.TLS {
		hosts = append(hosts, strings.Join(tls.Hosts, ","))
	}
	return strings.Join(hosts, ", ")
}

// ── Cluster ──────────────────────────────────────────────────────────────

func nodeDetail(obj any) model.Detail {
	node, ok := obj.(*corev1.Node)
	if !ok {
		return model.Detail{}
	}
	detail := detailOf(node, "Node", "v1", nodeStatus(node), []model.Label{
		{Name: "Roles", Value: nodeRoles(node)},
		{Name: "Version", Value: orNone(node.Status.NodeInfo.KubeletVersion)},
		{Name: "Internal IP", Value: nodeAddress(node, corev1.NodeInternalIP)},
		{Name: "External IP", Value: nodeAddress(node, corev1.NodeExternalIP)},
		{Name: "Architecture", Value: orNone(node.Status.NodeInfo.Architecture)},
		{Name: "Pod CIDR", Value: orNone(node.Spec.PodCIDR)},
		{Name: "OS image", Value: orNone(node.Status.NodeInfo.OSImage)},
		{Name: "Kernel", Value: orNone(node.Status.NodeInfo.KernelVersion)},
		{Name: "Runtime", Value: orNone(node.Status.NodeInfo.ContainerRuntimeVersion)},
	})
	for _, taint := range node.Spec.Taints {
		detail.Taints = append(detail.Taints, model.TaintDetail{
			Key:    taint.Key,
			Value:  taint.Value,
			Effect: string(taint.Effect),
		})
	}
	return detail
}

func eventDetail(obj any) model.Detail {
	event, ok := obj.(*corev1.Event)
	if !ok {
		return model.Detail{}
	}
	first := ageOf(event.FirstTimestamp.Time)
	return detailAt(event, "Event", "v1", event.Type, eventTime(event), []model.Label{
		{Name: "Type", Value: orNone(event.Type)},
		{Name: "Reason", Value: orNone(event.Reason)},
		{Name: "Object", Value: event.InvolvedObject.Kind + "/" + event.InvolvedObject.Name},
		{Name: "Namespace", Value: orNone(event.InvolvedObject.Namespace)},
		{Name: "Count", Value: fmt.Sprint(event.Count)},
		{Name: "First seen", Value: first},
		{Name: "Message", Value: orNone(event.Message)},
	})
}
