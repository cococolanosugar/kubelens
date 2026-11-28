package kube

import (
	"context"
	"fmt"
	"sort"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"

	"github.com/xushc/kubelens/internal/model"
)

var (
	hpaGVR                = autoscalingv2.SchemeGroupVersion.WithResource("horizontalpodautoscalers")
	storageClassGVR       = storagev1.SchemeGroupVersion.WithResource("storageclasses")
	roleGVR               = rbacv1.SchemeGroupVersion.WithResource("roles")
	roleBindingGVR        = rbacv1.SchemeGroupVersion.WithResource("rolebindings")
	clusterRoleGVR        = rbacv1.SchemeGroupVersion.WithResource("clusterroles")
	clusterRoleBindingGVR = rbacv1.SchemeGroupVersion.WithResource("clusterrolebindings")
)

func hpaObject() runtime.Object                { return &autoscalingv2.HorizontalPodAutoscaler{} }
func storageClassObject() runtime.Object       { return &storagev1.StorageClass{} }
func roleObject() runtime.Object               { return &rbacv1.Role{} }
func roleBindingObject() runtime.Object        { return &rbacv1.RoleBinding{} }
func clusterRoleObject() runtime.Object        { return &rbacv1.ClusterRole{} }
func clusterRoleBindingObject() runtime.Object { return &rbacv1.ClusterRoleBinding{} }

// ── Schemas ──────────────────────────────────────────────────────────────

var (
	ReplicaSetsSchema         = model.NewSchema(model.KeyAge, model.KeyDesired, model.KeyCurrent, model.KeyReadyReplicas, model.KeyImages)
	ConfigMapsSchema          = model.NewSchema(model.KeyAge, model.KeyKeys)
	SecretsSchema             = model.NewSchema(model.KeyAge, model.KeyKeys)
	HPAsSchema                = model.NewSchema(model.KeyAge, model.KeyReference, model.KeyTargets, model.KeyMinMax, model.KeyReadyReplicas)
	PVCsSchema                = model.NewSchema(model.KeyAge, model.KeyVolume, model.KeyCapacity, model.KeyAccessModes, model.KeyStorageClass)
	PVsSchema                 = model.NewSchema(model.KeyAge, model.KeyCapacity, model.KeyAccessModes, model.KeyReclaim, model.KeyClaim, model.KeyStorageClass)
	StorageClassesSchema      = model.NewSchema(model.KeyAge, model.KeyProvisioner, model.KeyReclaim, model.KeyBindingMode)
	ServiceAccountsSchema     = model.NewSchema(model.KeyAge, model.KeySecrets)
	RolesSchema               = model.NewSchema(model.KeyAge, model.KeyRules)
	RoleBindingsSchema        = model.NewSchema(model.KeyAge, model.KeyRole, model.KeySubjects)
	ClusterRolesSchema        = model.NewSchema(model.KeyAge, model.KeyRules)
	ClusterRoleBindingsSchema = model.NewSchema(model.KeyAge, model.KeyRole, model.KeySubjects)
	NamespacesSchema          = model.NewSchema(model.KeyAge)
)

// ── Watches ──────────────────────────────────────────────────────────────

func watchReplicaSets(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.AppsV1().ReplicaSets(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchConfigMaps(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.CoreV1().ConfigMaps(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchSecrets(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.CoreV1().Secrets(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchHPAs(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.AutoscalingV2().HorizontalPodAutoscalers(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchPVCs(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.CoreV1().PersistentVolumeClaims(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchPVs(ctx context.Context, client kubernetes.Interface, _ string) cache.ListerWatcher {
	c := client.CoreV1().PersistentVolumes()
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchStorageClasses(ctx context.Context, client kubernetes.Interface, _ string) cache.ListerWatcher {
	c := client.StorageV1().StorageClasses()
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchServiceAccounts(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.CoreV1().ServiceAccounts(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchRoles(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.RbacV1().Roles(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchRoleBindings(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.RbacV1().RoleBindings(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchClusterRoles(ctx context.Context, client kubernetes.Interface, _ string) cache.ListerWatcher {
	c := client.RbacV1().ClusterRoles()
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchClusterRoleBindings(ctx context.Context, client kubernetes.Interface, _ string) cache.ListerWatcher {
	c := client.RbacV1().ClusterRoleBindings()
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchNamespaces(ctx context.Context, client kubernetes.Interface, _ string) cache.ListerWatcher {
	c := client.CoreV1().Namespaces()
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

// ── Rows & Details ───────────────────────────────────────────────────────

func replicaSetRow(obj any) model.Row {
	rs, ok := obj.(*appsv1.ReplicaSet)
	if !ok {
		return model.Row{}
	}
	want := replicas(rs.Spec.Replicas)
	status := "Available"
	if rs.Status.ReadyReplicas < want {
		status = "Progressing"
	}
	if want == 0 && rs.Status.Replicas == 0 {
		status = "Idle"
	}
	return rowOf(ReplicaSetsSchema, rs, status, rs.CreationTimestamp.Time,
		fmt.Sprint(want),
		fmt.Sprint(rs.Status.Replicas),
		fmt.Sprint(rs.Status.ReadyReplicas),
		images(rs.Spec.Template.Spec.Containers),
	)
}

func replicaSetDetail(obj any) model.Detail {
	rs, ok := obj.(*appsv1.ReplicaSet)
	if !ok {
		return model.Detail{}
	}
	detail := detailOf(rs, "ReplicaSet", "apps/v1", replicaSetRow(rs).Status, []model.Label{
		{Name: "Desired", Value: fmt.Sprint(replicas(rs.Spec.Replicas))},
		{Name: "Current", Value: fmt.Sprint(rs.Status.Replicas)},
		{Name: "Ready", Value: fmt.Sprint(rs.Status.ReadyReplicas)},
		{Name: "Images", Value: orNone(images(rs.Spec.Template.Spec.Containers))},
	})
	if rs.Spec.Selector != nil && len(rs.Spec.Selector.MatchLabels) > 0 {
		detail.Selector = rs.Spec.Selector.MatchLabels
	}
	return detail
}

func configMapRow(obj any) model.Row {
	cm, ok := obj.(*corev1.ConfigMap)
	if !ok {
		return model.Row{}
	}
	return rowOf(ConfigMapsSchema, cm, "Active", cm.CreationTimestamp.Time,
		fmt.Sprint(len(cm.Data)+len(cm.BinaryData)),
	)
}

func configMapDetail(obj any) model.Detail {
	cm, ok := obj.(*corev1.ConfigMap)
	if !ok {
		return model.Detail{}
	}
	detail := detailOf(cm, "ConfigMap", "v1", "Active", []model.Label{
		{Name: "Data keys", Value: fmt.Sprint(len(cm.Data))},
		{Name: "Binary keys", Value: fmt.Sprint(len(cm.BinaryData))},
	})
	keys := make([]string, 0, len(cm.Data))
	for k := range cm.Data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		detail.ConfigData = append(detail.ConfigData, model.Label{Name: k, Value: cm.Data[k]})
	}
	return detail
}

func secretRow(obj any) model.Row {
	sec, ok := obj.(*corev1.Secret)
	if !ok {
		return model.Row{}
	}
	kindType := string(sec.Type)
	if kindType == "" {
		kindType = string(corev1.SecretTypeOpaque)
	}
	return rowOf(SecretsSchema, sec, kindType, sec.CreationTimestamp.Time,
		fmt.Sprint(len(sec.Data)+len(sec.StringData)),
	)
}

func secretDetail(obj any) model.Detail {
	sec, ok := obj.(*corev1.Secret)
	if !ok {
		return model.Detail{}
	}
	kindType := string(sec.Type)
	if kindType == "" {
		kindType = string(corev1.SecretTypeOpaque)
	}
	detail := detailOf(sec, "Secret", "v1", kindType, []model.Label{
		{Name: "Type", Value: kindType},
		{Name: "Keys", Value: fmt.Sprint(len(sec.Data))},
	})
	keys := make([]string, 0, len(sec.Data))
	for k := range sec.Data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		raw := sec.Data[k]
		detail.SecretData = append(detail.SecretData, model.SecretEntry{
			Key:   k,
			Value: string(raw),
			Size:  len(raw),
		})
	}
	return detail
}

func hpaRow(obj any) model.Row {
	hpa, ok := obj.(*autoscalingv2.HorizontalPodAutoscaler)
	if !ok {
		return model.Row{}
	}
	minR := int32(1)
	if hpa.Spec.MinReplicas != nil {
		minR = *hpa.Spec.MinReplicas
	}
	status := "Active"
	if hpa.Status.CurrentReplicas == 0 && minR > 0 {
		status = "Pending"
	}
	ref := hpa.Spec.ScaleTargetRef.Kind + "/" + hpa.Spec.ScaleTargetRef.Name
	return rowOf(HPAsSchema, hpa, status, hpa.CreationTimestamp.Time,
		ref,
		hpaTargets(hpa),
		fmt.Sprintf("%d/%d", minR, hpa.Spec.MaxReplicas),
		fmt.Sprintf("%d/%d", hpa.Status.CurrentReplicas, hpa.Status.DesiredReplicas),
	)
}

func hpaDetail(obj any) model.Detail {
	hpa, ok := obj.(*autoscalingv2.HorizontalPodAutoscaler)
	if !ok {
		return model.Detail{}
	}
	minR := int32(1)
	if hpa.Spec.MinReplicas != nil {
		minR = *hpa.Spec.MinReplicas
	}
	detail := detailOf(hpa, "HorizontalPodAutoscaler", "autoscaling/v2", hpaRow(hpa).Status, []model.Label{
		{Name: "Reference", Value: hpa.Spec.ScaleTargetRef.Kind + "/" + hpa.Spec.ScaleTargetRef.Name},
		{Name: "Targets", Value: orNone(hpaTargets(hpa))},
		{Name: "Min / Max", Value: fmt.Sprintf("%d / %d", minR, hpa.Spec.MaxReplicas)},
		{Name: "Replicas", Value: fmt.Sprintf("%d current / %d desired", hpa.Status.CurrentReplicas, hpa.Status.DesiredReplicas)},
	})
	if hpa.Spec.ScaleTargetRef.Kind != "" && hpa.Spec.ScaleTargetRef.Name != "" {
		detail.Links = append(detail.Links, model.Link{
			Label:     "Scale target",
			Kind:      hpa.Spec.ScaleTargetRef.Kind,
			Namespace: hpa.Namespace,
			Name:      hpa.Spec.ScaleTargetRef.Name,
		})
	}
	return detail
}

func hpaTargets(hpa *autoscalingv2.HorizontalPodAutoscaler) string {
	if len(hpa.Spec.Metrics) == 0 {
		return "<none>"
	}
	parts := make([]string, 0, len(hpa.Spec.Metrics))
	for _, m := range hpa.Spec.Metrics {
		if m.Resource != nil {
			if m.Resource.Target.AverageUtilization != nil {
				parts = append(parts, fmt.Sprintf("%s %d%%", m.Resource.Name, *m.Resource.Target.AverageUtilization))
				continue
			}
			if m.Resource.Target.AverageValue != nil {
				parts = append(parts, fmt.Sprintf("%s %s", m.Resource.Name, m.Resource.Target.AverageValue.String()))
				continue
			}
		}
		parts = append(parts, string(m.Type))
	}
	return strings.Join(parts, ", ")
}

func pvcRow(obj any) model.Row {
	pvc, ok := obj.(*corev1.PersistentVolumeClaim)
	if !ok {
		return model.Row{}
	}
	status := string(pvc.Status.Phase)
	if status == "" {
		status = "Pending"
	}
	capStr := ""
	if q, ok := pvc.Status.Capacity[corev1.ResourceStorage]; ok {
		capStr = q.String()
	} else if q, ok := pvc.Spec.Resources.Requests[corev1.ResourceStorage]; ok {
		capStr = q.String()
	}
	sc := ""
	if pvc.Spec.StorageClassName != nil {
		sc = *pvc.Spec.StorageClassName
	}
	return rowOf(PVCsSchema, pvc, status, pvc.CreationTimestamp.Time,
		orNone(pvc.Spec.VolumeName),
		orNone(capStr),
		accessModesText(pvc.Spec.AccessModes),
		orNone(sc),
	)
}

func pvcDetail(obj any) model.Detail {
	pvc, ok := obj.(*corev1.PersistentVolumeClaim)
	if !ok {
		return model.Detail{}
	}
	row := pvcRow(pvc)
	detail := detailOf(pvc, "PersistentVolumeClaim", "v1", row.Status, []model.Label{
		{Name: "Volume", Value: row.Value(model.KeyVolume)},
		{Name: "Capacity", Value: row.Value(model.KeyCapacity)},
		{Name: "Access modes", Value: row.Value(model.KeyAccessModes)},
		{Name: "StorageClass", Value: row.Value(model.KeyStorageClass)},
	})
	if pvc.Spec.VolumeName != "" {
		detail.Links = append(detail.Links, model.Link{
			Label: "Volume", Kind: "PersistentVolume", Name: pvc.Spec.VolumeName,
		})
	}
	if pvc.Spec.StorageClassName != nil && *pvc.Spec.StorageClassName != "" {
		detail.Links = append(detail.Links, model.Link{
			Label: "StorageClass", Kind: "StorageClass", Name: *pvc.Spec.StorageClassName,
		})
	}
	return detail
}

func pvRow(obj any) model.Row {
	pv, ok := obj.(*corev1.PersistentVolume)
	if !ok {
		return model.Row{}
	}
	status := string(pv.Status.Phase)
	if status == "" {
		status = "Available"
	}
	capStr := ""
	if q, ok := pv.Spec.Capacity[corev1.ResourceStorage]; ok {
		capStr = q.String()
	}
	claim := "<none>"
	if pv.Spec.ClaimRef != nil {
		claim = pv.Spec.ClaimRef.Namespace + "/" + pv.Spec.ClaimRef.Name
	}
	return rowOf(PVsSchema, pv, status, pv.CreationTimestamp.Time,
		orNone(capStr),
		accessModesText(pv.Spec.AccessModes),
		string(pv.Spec.PersistentVolumeReclaimPolicy),
		claim,
		orNone(pv.Spec.StorageClassName),
	)
}

func pvDetail(obj any) model.Detail {
	pv, ok := obj.(*corev1.PersistentVolume)
	if !ok {
		return model.Detail{}
	}
	row := pvRow(pv)
	detail := detailOf(pv, "PersistentVolume", "v1", row.Status, []model.Label{
		{Name: "Capacity", Value: row.Value(model.KeyCapacity)},
		{Name: "Access modes", Value: row.Value(model.KeyAccessModes)},
		{Name: "Reclaim policy", Value: row.Value(model.KeyReclaim)},
		{Name: "Claim", Value: row.Value(model.KeyClaim)},
		{Name: "StorageClass", Value: row.Value(model.KeyStorageClass)},
	})
	if pv.Spec.ClaimRef != nil && pv.Spec.ClaimRef.Name != "" {
		detail.Links = append(detail.Links, model.Link{
			Label: "Claim", Kind: "PersistentVolumeClaim", Namespace: pv.Spec.ClaimRef.Namespace, Name: pv.Spec.ClaimRef.Name,
		})
	}
	if pv.Spec.StorageClassName != "" {
		detail.Links = append(detail.Links, model.Link{
			Label: "StorageClass", Kind: "StorageClass", Name: pv.Spec.StorageClassName,
		})
	}
	return detail
}

func storageClassRow(obj any) model.Row {
	sc, ok := obj.(*storagev1.StorageClass)
	if !ok {
		return model.Row{}
	}
	reclaim := "Delete"
	if sc.ReclaimPolicy != nil {
		reclaim = string(*sc.ReclaimPolicy)
	}
	binding := "Immediate"
	if sc.VolumeBindingMode != nil {
		binding = string(*sc.VolumeBindingMode)
	}
	status := binding
	return rowOf(StorageClassesSchema, sc, status, sc.CreationTimestamp.Time,
		sc.Provisioner,
		reclaim,
		binding,
	)
}

func storageClassDetail(obj any) model.Detail {
	sc, ok := obj.(*storagev1.StorageClass)
	if !ok {
		return model.Detail{}
	}
	row := storageClassRow(sc)
	expand := "false"
	if sc.AllowVolumeExpansion != nil && *sc.AllowVolumeExpansion {
		expand = "true"
	}
	return detailOf(sc, "StorageClass", "storage.k8s.io/v1", row.Status, []model.Label{
		{Name: "Provisioner", Value: sc.Provisioner},
		{Name: "Reclaim policy", Value: row.Value(model.KeyReclaim)},
		{Name: "Binding mode", Value: row.Value(model.KeyBindingMode)},
		{Name: "Allow expansion", Value: expand},
	})
}

func serviceAccountRow(obj any) model.Row {
	sa, ok := obj.(*corev1.ServiceAccount)
	if !ok {
		return model.Row{}
	}
	return rowOf(ServiceAccountsSchema, sa, "Active", sa.CreationTimestamp.Time,
		fmt.Sprint(len(sa.Secrets)),
	)
}

func serviceAccountDetail(obj any) model.Detail {
	sa, ok := obj.(*corev1.ServiceAccount)
	if !ok {
		return model.Detail{}
	}
	return detailOf(sa, "ServiceAccount", "v1", "Active", []model.Label{
		{Name: "Secrets", Value: fmt.Sprint(len(sa.Secrets))},
		{Name: "Image pull secrets", Value: fmt.Sprint(len(sa.ImagePullSecrets))},
	})
}

func roleRow(obj any) model.Row {
	r, ok := obj.(*rbacv1.Role)
	if !ok {
		return model.Row{}
	}
	return rowOf(RolesSchema, r, "Active", r.CreationTimestamp.Time, fmt.Sprint(len(r.Rules)))
}

func roleDetail(obj any) model.Detail {
	r, ok := obj.(*rbacv1.Role)
	if !ok {
		return model.Detail{}
	}
	detail := detailOf(r, "Role", "rbac.authorization.k8s.io/v1", "Active", []model.Label{
		{Name: "Rules", Value: fmt.Sprint(len(r.Rules))},
	})
	detail.PolicyRules = policyRuleDetails(r.Rules)
	return detail
}

func roleBindingRow(obj any) model.Row {
	rb, ok := obj.(*rbacv1.RoleBinding)
	if !ok {
		return model.Row{}
	}
	return rowOf(RoleBindingsSchema, rb, "Active", rb.CreationTimestamp.Time,
		rb.RoleRef.Kind+"/"+rb.RoleRef.Name,
		subjectsText(rb.Subjects),
	)
}

func roleBindingDetail(obj any) model.Detail {
	rb, ok := obj.(*rbacv1.RoleBinding)
	if !ok {
		return model.Detail{}
	}
	detail := detailOf(rb, "RoleBinding", "rbac.authorization.k8s.io/v1", "Active", []model.Label{
		{Name: "Role", Value: rb.RoleRef.Kind + "/" + rb.RoleRef.Name},
		{Name: "Subjects", Value: orNone(subjectsText(rb.Subjects))},
	})
	if rb.RoleRef.Kind != "" && rb.RoleRef.Name != "" {
		ns := rb.Namespace
		if rb.RoleRef.Kind == "ClusterRole" {
			ns = ""
		}
		detail.Links = append(detail.Links, model.Link{
			Label: "Role", Kind: rb.RoleRef.Kind, Namespace: ns, Name: rb.RoleRef.Name,
		})
	}
	return detail
}

func clusterRoleRow(obj any) model.Row {
	cr, ok := obj.(*rbacv1.ClusterRole)
	if !ok {
		return model.Row{}
	}
	return rowOf(ClusterRolesSchema, cr, "Active", cr.CreationTimestamp.Time, fmt.Sprint(len(cr.Rules)))
}

func clusterRoleDetail(obj any) model.Detail {
	cr, ok := obj.(*rbacv1.ClusterRole)
	if !ok {
		return model.Detail{}
	}
	detail := detailOf(cr, "ClusterRole", "rbac.authorization.k8s.io/v1", "Active", []model.Label{
		{Name: "Rules", Value: fmt.Sprint(len(cr.Rules))},
	})
	detail.PolicyRules = policyRuleDetails(cr.Rules)
	return detail
}

func policyRuleDetails(rules []rbacv1.PolicyRule) []model.PolicyRuleDetail {
	out := make([]model.PolicyRuleDetail, 0, len(rules))
	for _, r := range rules {
		groups := strings.Join(r.APIGroups, ",")
		if groups == "" {
			groups = "core"
		}
		resources := strings.Join(r.Resources, ", ")
		if resources == "" && len(r.NonResourceURLs) > 0 {
			resources = strings.Join(r.NonResourceURLs, ", ")
		}
		out = append(out, model.PolicyRuleDetail{
			APIGroups:     groups,
			Resources:     orNone(resources),
			ResourceNames: strings.Join(r.ResourceNames, ", "),
			Verbs:         orNone(strings.Join(r.Verbs, ", ")),
		})
	}
	return out
}

func clusterRoleBindingRow(obj any) model.Row {
	crb, ok := obj.(*rbacv1.ClusterRoleBinding)
	if !ok {
		return model.Row{}
	}
	return rowOf(ClusterRoleBindingsSchema, crb, "Active", crb.CreationTimestamp.Time,
		crb.RoleRef.Kind+"/"+crb.RoleRef.Name,
		subjectsText(crb.Subjects),
	)
}

func clusterRoleBindingDetail(obj any) model.Detail {
	crb, ok := obj.(*rbacv1.ClusterRoleBinding)
	if !ok {
		return model.Detail{}
	}
	detail := detailOf(crb, "ClusterRoleBinding", "rbac.authorization.k8s.io/v1", "Active", []model.Label{
		{Name: "Role", Value: crb.RoleRef.Kind + "/" + crb.RoleRef.Name},
		{Name: "Subjects", Value: orNone(subjectsText(crb.Subjects))},
	})
	if crb.RoleRef.Kind != "" && crb.RoleRef.Name != "" {
		detail.Links = append(detail.Links, model.Link{
			Label: "Role", Kind: crb.RoleRef.Kind, Name: crb.RoleRef.Name,
		})
	}
	return detail
}

func namespaceRow(obj any) model.Row {
	ns, ok := obj.(*corev1.Namespace)
	if !ok {
		return model.Row{}
	}
	status := string(ns.Status.Phase)
	if status == "" {
		status = "Active"
	}
	return rowOf(NamespacesSchema, ns, status, ns.CreationTimestamp.Time)
}

func namespaceDetail(obj any) model.Detail {
	ns, ok := obj.(*corev1.Namespace)
	if !ok {
		return model.Detail{}
	}
	status := string(ns.Status.Phase)
	if status == "" {
		status = "Active"
	}
	return detailOf(ns, "Namespace", "v1", status, []model.Label{
		{Name: "Phase", Value: status},
	})
}

func accessModesText(modes []corev1.PersistentVolumeAccessMode) string {
	if len(modes) == 0 {
		return "<none>"
	}
	short := make([]string, 0, len(modes))
	for _, m := range modes {
		switch m {
		case corev1.ReadWriteOnce:
			short = append(short, "RWO")
		case corev1.ReadOnlyMany:
			short = append(short, "ROX")
		case corev1.ReadWriteMany:
			short = append(short, "RWX")
		case corev1.ReadWriteOncePod:
			short = append(short, "RWOP")
		default:
			short = append(short, string(m))
		}
	}
	return strings.Join(short, ",")
}

func subjectsText(subjects []rbacv1.Subject) string {
	if len(subjects) == 0 {
		return "<none>"
	}
	parts := make([]string, 0, len(subjects))
	for _, s := range subjects {
		if s.Namespace != "" {
			parts = append(parts, s.Kind+"/"+s.Namespace+"/"+s.Name)
		} else {
			parts = append(parts, s.Kind+"/"+s.Name)
		}
	}
	return strings.Join(parts, ", ")
}
