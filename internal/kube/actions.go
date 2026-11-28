package kube

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"

	"github.com/xushc/kubelens/internal/model"
)

// The window changes the cluster in three ways besides applying YAML: it
// deletes an object, it sets a workload's replicas, and it rolls a workload so
// its pods come back. Every one of them goes through client-go, on the cluster
// the window is looking at, and says what the cluster said when it fails.

// restartAnnotation is the annotation kubectl rollout restart writes, which
// makes the pod template differ and the controller roll the pods.
const restartAnnotation = "kubectl.kubernetes.io/restartedAt"

// Delete removes one object of the kind shown.
func (c *Connection) Delete(ctx context.Context, kind, namespace, name string) error {
	err := c.delete(ctx, kind, namespace, name)
	if err != nil {
		return fmt.Errorf("delete %s %s: %w", kind, qualified(namespace, name), err)
	}
	return nil
}

func (c *Connection) delete(ctx context.Context, kind, namespace, name string) error {
	var err error
	switch kind {
	case KindPods:
		err = c.client.CoreV1().Pods(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindServices:
		err = c.client.CoreV1().Services(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindEvents:
		err = c.client.CoreV1().Events(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindNodes:
		err = c.client.CoreV1().Nodes().Delete(ctx, name, metav1.DeleteOptions{})
	case KindNamespaces:
		err = c.client.CoreV1().Namespaces().Delete(ctx, name, metav1.DeleteOptions{})
	case KindDeployments:
		err = c.client.AppsV1().Deployments(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindStatefulSets:
		err = c.client.AppsV1().StatefulSets(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindDaemonSets:
		err = c.client.AppsV1().DaemonSets(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindReplicaSets:
		err = c.client.AppsV1().ReplicaSets(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindJobs:
		err = c.client.BatchV1().Jobs(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindCronJobs:
		err = c.client.BatchV1().CronJobs(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindConfigMaps:
		err = c.client.CoreV1().ConfigMaps(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindSecrets:
		err = c.client.CoreV1().Secrets(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindHPAs:
		err = c.client.AutoscalingV2().HorizontalPodAutoscalers(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindPDBs:
		err = c.client.PolicyV1().PodDisruptionBudgets(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindResourceQuotas:
		err = c.client.CoreV1().ResourceQuotas(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindLimitRanges:
		err = c.client.CoreV1().LimitRanges(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindIngresses:
		err = c.client.NetworkingV1().Ingresses(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindEndpoints:
		err = c.client.CoreV1().Endpoints(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindEndpointSlices:
		err = c.client.DiscoveryV1().EndpointSlices(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindNetworkPolicies:
		err = c.client.NetworkingV1().NetworkPolicies(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindPVCs:
		err = c.client.CoreV1().PersistentVolumeClaims(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindPVs:
		err = c.client.CoreV1().PersistentVolumes().Delete(ctx, name, metav1.DeleteOptions{})
	case KindStorageClasses:
		err = c.client.StorageV1().StorageClasses().Delete(ctx, name, metav1.DeleteOptions{})
	case KindVolumeAttachments:
		err = c.client.StorageV1().VolumeAttachments().Delete(ctx, name, metav1.DeleteOptions{})
	case KindIngressClasses:
		err = c.client.NetworkingV1().IngressClasses().Delete(ctx, name, metav1.DeleteOptions{})
	case KindPriorityClasses:
		err = c.client.SchedulingV1().PriorityClasses().Delete(ctx, name, metav1.DeleteOptions{})
	case KindRuntimeClasses:
		err = c.client.NodeV1().RuntimeClasses().Delete(ctx, name, metav1.DeleteOptions{})
	case KindLeases:
		err = c.client.CoordinationV1().Leases(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindMutatingWebhooks:
		err = c.client.AdmissionregistrationV1().MutatingWebhookConfigurations().Delete(ctx, name, metav1.DeleteOptions{})
	case KindValidatingWebhooks:
		err = c.client.AdmissionregistrationV1().ValidatingWebhookConfigurations().Delete(ctx, name, metav1.DeleteOptions{})
	case KindServiceAccounts:
		err = c.client.CoreV1().ServiceAccounts(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindRoles:
		err = c.client.RbacV1().Roles(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindRoleBindings:
		err = c.client.RbacV1().RoleBindings(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	case KindClusterRoles:
		err = c.client.RbacV1().ClusterRoles().Delete(ctx, name, metav1.DeleteOptions{})
	case KindClusterRoleBindings:
		err = c.client.RbacV1().ClusterRoleBindings().Delete(ctx, name, metav1.DeleteOptions{})
	default:
		// A kind the cluster defines deletes through the dynamic client, by
		// the resource its definition names.
		dynamicKind, ok := c.kindNamed(kind)
		if !ok || !dynamicKind.Dynamic || c.dyn == nil {
			return fmt.Errorf("no way to delete %s", kind)
		}
		var target dynamic.ResourceInterface = c.dyn.Resource(dynamicKind.Resource)
		if namespace != "" {
			target = c.dyn.Resource(dynamicKind.Resource).Namespace(namespace)
		}
		err = target.Delete(ctx, name, metav1.DeleteOptions{})
	}
	return err
}

// Replicas reads how many replicas a workload has now, for the scale form.
func (c *Connection) Replicas(ctx context.Context, kind, namespace, name string) (int32, error) {
	switch kind {
	case KindDeployments:
		object, err := c.client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return 0, fmt.Errorf("read %s %s: %w", kind, qualified(namespace, name), err)
		}
		return derefReplicas(object.Spec.Replicas), nil
	case KindStatefulSets:
		object, err := c.client.AppsV1().StatefulSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return 0, fmt.Errorf("read %s %s: %w", kind, qualified(namespace, name), err)
		}
		return derefReplicas(object.Spec.Replicas), nil
	case KindReplicaSets:
		object, err := c.client.AppsV1().ReplicaSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return 0, fmt.Errorf("read %s %s: %w", kind, qualified(namespace, name), err)
		}
		return derefReplicas(object.Spec.Replicas), nil
	}
	return 0, fmt.Errorf("%s has no replicas to set", kind)
}

// Scale sets how many replicas a workload runs, reading the object and writing
// the count back, as kubectl scale does.
func (c *Connection) Scale(ctx context.Context, kind, namespace, name string, replicas int32) error {
	if replicas < 0 {
		return fmt.Errorf("%d is not a number of replicas", replicas)
	}
	n := replicas
	var err error
	switch kind {
	case KindDeployments:
		object, err := c.client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("scale %s %s: %w", kind, qualified(namespace, name), err)
		}
		object.Spec.Replicas = &n
		_, err = c.client.AppsV1().Deployments(namespace).Update(ctx, object, metav1.UpdateOptions{})
	case KindStatefulSets:
		object, err := c.client.AppsV1().StatefulSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("scale %s %s: %w", kind, qualified(namespace, name), err)
		}
		object.Spec.Replicas = &n
		_, err = c.client.AppsV1().StatefulSets(namespace).Update(ctx, object, metav1.UpdateOptions{})
	case KindReplicaSets:
		object, err := c.client.AppsV1().ReplicaSets(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("scale %s %s: %w", kind, qualified(namespace, name), err)
		}
		object.Spec.Replicas = &n
		_, err = c.client.AppsV1().ReplicaSets(namespace).Update(ctx, object, metav1.UpdateOptions{})
	default:
		return fmt.Errorf("%s cannot be scaled", kind)
	}
	if err != nil {
		return fmt.Errorf("scale %s %s to %d: %w", kind, qualified(namespace, name), replicas, err)
	}
	return nil
}

// Restart rolls a workload: the pod template's restart stamp changes, and the
// controller replaces the pods one by one, as kubectl rollout restart does.
func (c *Connection) Restart(ctx context.Context, kind, namespace, name string) error {
	patch := fmt.Sprintf(`{"spec":{"template":{"metadata":{"annotations":{%q:%q}}}}}`,
		restartAnnotation, time.Now().Format(time.RFC3339))
	var err error
	switch kind {
	case KindDeployments:
		_, err = c.client.AppsV1().Deployments(namespace).Patch(ctx, name,
			types.StrategicMergePatchType, []byte(patch), metav1.PatchOptions{})
	case KindStatefulSets:
		_, err = c.client.AppsV1().StatefulSets(namespace).Patch(ctx, name,
			types.StrategicMergePatchType, []byte(patch), metav1.PatchOptions{})
	case KindDaemonSets:
		_, err = c.client.AppsV1().DaemonSets(namespace).Patch(ctx, name,
			types.StrategicMergePatchType, []byte(patch), metav1.PatchOptions{})
	default:
		return fmt.Errorf("%s cannot be restarted", kind)
	}
	if err != nil {
		return fmt.Errorf("restart %s %s: %w", kind, qualified(namespace, name), err)
	}
	return nil
}

// Cordon keeps pods from being scheduled onto a node, or lets them again, as
// kubectl cordon and uncordon write it: the pods already on the node stay, and
// the change is one field that a patch flips.
func (c *Connection) Cordon(ctx context.Context, node string, unschedulable bool) error {
	patch := fmt.Sprintf(`{"spec":{"unschedulable":%t}}`, unschedulable)
	if _, err := c.client.CoreV1().Nodes().Patch(ctx, node,
		types.StrategicMergePatchType, []byte(patch), metav1.PatchOptions{}); err != nil {
		verb := "cordon"
		if !unschedulable {
			verb = "uncordon"
		}
		return fmt.Errorf("%s %s: %w", verb, node, err)
	}
	return nil
}

// CanCordon reports whether a kind is a node, the only object that is cordoned.
func CanCordon(kind string) bool { return kind == KindNodes }

// Drain cordons a node and evicts its running non-mirror pods (optionally
// skipping DaemonSet pods). It returns how many pods were evicted.
func (c *Connection) Drain(ctx context.Context, node string, ignoreDaemonSets bool) (int, error) {
	if err := c.Cordon(ctx, node, true); err != nil {
		return 0, err
	}
	pods, err := c.client.CoreV1().Pods("").List(ctx, metav1.ListOptions{
		FieldSelector: "spec.nodeName=" + node,
	})
	if err != nil {
		return 0, fmt.Errorf("list pods on %s: %w", node, err)
	}
	evicted := 0
	for i := range pods.Items {
		pod := &pods.Items[i]
		if pod.Spec.NodeName != node {
			continue
		}
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		if _, mirror := pod.Annotations[corev1.MirrorPodAnnotationKey]; mirror {
			continue
		}
		if ignoreDaemonSets {
			if ctrl := metav1.GetControllerOf(pod); ctrl != nil && ctrl.Kind == "DaemonSet" {
				continue
			}
		}
		err := c.client.CoreV1().Pods(pod.Namespace).EvictV1(ctx, &policyv1.Eviction{
			ObjectMeta: metav1.ObjectMeta{Name: pod.Name, Namespace: pod.Namespace},
		})
		if err != nil && !apierrors.IsNotFound(err) {
			return evicted, fmt.Errorf("evict %s/%s: %w", pod.Namespace, pod.Name, err)
		}
		evicted++
	}
	return evicted, nil
}

// CanScale reports whether a kind runs a number of replicas to set.
func CanScale(kind string) bool {
	return kind == KindDeployments || kind == KindStatefulSets || kind == KindReplicaSets
}

// CanTrigger reports whether a kind can be manually triggered to run a Job.
func CanTrigger(kind string) bool {
	return kind == KindCronJobs
}

// TriggerCronJob creates an immediate Job from a CronJob's jobTemplate, as
// `kubectl create job --from=cronjob/<name>` does.
func (c *Connection) TriggerCronJob(ctx context.Context, namespace, name string) (string, error) {
	cj, err := c.client.BatchV1().CronJobs(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("read cronjob %s: %w", qualified(namespace, name), err)
	}
	suffix := fmt.Sprintf("-manual-%d", time.Now().Unix()%100000)
	base := name
	if len(base)+len(suffix) > 63 {
		base = base[:63-len(suffix)]
	}
	jobName := base + suffix
	annotations := make(map[string]string, len(cj.Spec.JobTemplate.Annotations)+1)
	for k, v := range cj.Spec.JobTemplate.Annotations {
		annotations[k] = v
	}
	annotations["cronjob.kubernetes.io/instantiate"] = "manual"
	labels := make(map[string]string, len(cj.Spec.JobTemplate.Labels))
	for k, v := range cj.Spec.JobTemplate.Labels {
		labels[k] = v
	}
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:            jobName,
			Namespace:       namespace,
			Labels:          labels,
			Annotations:     annotations,
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(cj, batchv1.SchemeGroupVersion.WithKind("CronJob"))},
		},
		Spec: cj.Spec.JobTemplate.Spec,
	}
	created, err := c.client.BatchV1().Jobs(namespace).Create(ctx, job, metav1.CreateOptions{})
	if err != nil {
		return "", fmt.Errorf("trigger cronjob %s: %w", qualified(namespace, name), err)
	}
	return created.Name, nil
}

// CanRestart reports whether a kind has pods a restart rolls.
func CanRestart(kind string) bool {
	return kind == KindDeployments || kind == KindStatefulSets || kind == KindDaemonSets
}

// CanSuspend reports whether a kind can be suspended/resumed.
func CanSuspend(kind string) bool {
	return kind == KindCronJobs
}

// SetCronJobSuspended toggles spec.suspend on a CronJob.
func (c *Connection) SetCronJobSuspended(ctx context.Context, namespace, name string, suspend bool) error {
	patch := []byte(fmt.Sprintf(`{"spec":{"suspend":%t}}`, suspend))
	_, err := c.client.BatchV1().CronJobs(namespace).Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{})
	if err != nil {
		verb := "suspend"
		if !suspend {
			verb = "resume"
		}
		return fmt.Errorf("%s cronjob %s: %w", verb, qualified(namespace, name), err)
	}
	return nil
}

// CanEvict reports whether a kind supports graceful Pod eviction.
func CanEvict(kind string) bool {
	return kind == KindPods
}

// EvictPod evicts a single pod via the Kubernetes Eviction API, respecting PDBs.
func (c *Connection) EvictPod(ctx context.Context, namespace, name string) error {
	err := c.client.CoreV1().Pods(namespace).EvictV1(ctx, &policyv1.Eviction{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
	})
	if err != nil {
		return fmt.Errorf("evict pod %s: %w", qualified(namespace, name), err)
	}
	return nil
}

// SaveSecretKeyValue updates or removes a single plaintext key on a Secret,
// encoding the value as base64 automatically.
func (c *Connection) SaveSecretKeyValue(ctx context.Context, namespace, name, key, value string, remove bool) error {
	if key == "" {
		return fmt.Errorf("secret key name is required")
	}
	var val any
	if remove {
		val = nil
	} else {
		val = base64.StdEncoding.EncodeToString([]byte(value))
	}
	patch, err := json.Marshal(map[string]any{"data": map[string]any{key: val}})
	if err != nil {
		return err
	}
	if _, err := c.client.CoreV1().Secrets(namespace).Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{}); err != nil {
		return fmt.Errorf("update secret %s key %q: %w", qualified(namespace, name), key, err)
	}
	return nil
}

// SaveConfigMapKeyValue updates or removes a single key on a ConfigMap.
func (c *Connection) SaveConfigMapKeyValue(ctx context.Context, namespace, name, key, value string, remove bool) error {
	if key == "" {
		return fmt.Errorf("configmap key name is required")
	}
	var val any
	if remove {
		val = nil
	} else {
		val = value
	}
	patch, err := json.Marshal(map[string]any{"data": map[string]any{key: val}})
	if err != nil {
		return err
	}
	if _, err := c.client.CoreV1().ConfigMaps(namespace).Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{}); err != nil {
		return fmt.Errorf("update configmap %s key %q: %w", qualified(namespace, name), key, err)
	}
	return nil
}

// CanEditTaints reports whether a kind supports Node taint management.
func CanEditTaints(kind string) bool { return kind == KindNodes }

// SaveNodeTaints replaces spec.taints on a Node cleanly.
func (c *Connection) SaveNodeTaints(ctx context.Context, name string, taints []model.TaintDetail) error {
	node, err := c.client.CoreV1().Nodes().Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("read node %s: %w", name, err)
	}
	converted := make([]corev1.Taint, 0, len(taints))
	for _, t := range taints {
		if t.Key == "" {
			continue
		}
		eff := corev1.TaintEffect(t.Effect)
		if eff == "" {
			eff = corev1.TaintEffectNoSchedule
		}
		converted = append(converted, corev1.Taint{
			Key:    t.Key,
			Value:  t.Value,
			Effect: eff,
		})
	}
	node.Spec.Taints = converted
	if _, err := c.client.CoreV1().Nodes().Update(ctx, node, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("update taints on node %s: %w", name, err)
	}
	return nil
}

// qualified names an object with its namespace, when it has one.
func qualified(namespace, name string) string {
	if namespace == "" {
		return name
	}
	return namespace + "/" + name
}

// derefReplicas reads a replica count that may be unset, which means one.
func derefReplicas(replicas *int32) int32 {
	if replicas == nil {
		return 1
	}
	return *replicas
}
