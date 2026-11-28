package kube

import (
	"context"
	"fmt"
	"strings"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	networkingv1 "k8s.io/api/networking/v1"
	nodev1 "k8s.io/api/node/v1"
	schedulingv1 "k8s.io/api/scheduling/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"

	"github.com/xushc/kubelens/internal/model"
)

var (
	ingressClassGVR      = networkingv1.SchemeGroupVersion.WithResource("ingressclasses")
	priorityClassGVR     = schedulingv1.SchemeGroupVersion.WithResource("priorityclasses")
	runtimeClassGVR      = nodev1.SchemeGroupVersion.WithResource("runtimeclasses")
	leaseGVR             = coordinationv1.SchemeGroupVersion.WithResource("leases")
	mutatingWebhookGVR   = admissionv1.SchemeGroupVersion.WithResource("mutatingwebhookconfigurations")
	validatingWebhookGVR = admissionv1.SchemeGroupVersion.WithResource("validatingwebhookconfigurations")
	volumeAttachmentGVR  = storagev1.SchemeGroupVersion.WithResource("volumeattachments")
)

func ingressClassObject() runtime.Object      { return &networkingv1.IngressClass{} }
func priorityClassObject() runtime.Object     { return &schedulingv1.PriorityClass{} }
func runtimeClassObject() runtime.Object      { return &nodev1.RuntimeClass{} }
func leaseObject() runtime.Object             { return &coordinationv1.Lease{} }
func mutatingWebhookObject() runtime.Object   { return &admissionv1.MutatingWebhookConfiguration{} }
func validatingWebhookObject() runtime.Object { return &admissionv1.ValidatingWebhookConfiguration{} }
func volumeAttachmentObject() runtime.Object  { return &storagev1.VolumeAttachment{} }

var (
	IngressClassesSchema    = model.NewSchema(model.KeyAge, model.KeyController)
	PriorityClassesSchema   = model.NewSchema(model.KeyAge, model.KeyPriority, model.KeyPreemption)
	RuntimeClassesSchema    = model.NewSchema(model.KeyAge, model.KeyHandler)
	LeasesSchema            = model.NewSchema(model.KeyAge, model.KeyHolder)
	WebhookConfigsSchema    = model.NewSchema(model.KeyAge, model.KeyWebhooks)
	VolumeAttachmentsSchema = model.NewSchema(model.KeyAge, model.KeyAttacher, model.KeyAttached)
)

func watchIngressClasses(ctx context.Context, client kubernetes.Interface, _ string) cache.ListerWatcher {
	c := client.NetworkingV1().IngressClasses()
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchPriorityClasses(ctx context.Context, client kubernetes.Interface, _ string) cache.ListerWatcher {
	c := client.SchedulingV1().PriorityClasses()
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchRuntimeClasses(ctx context.Context, client kubernetes.Interface, _ string) cache.ListerWatcher {
	c := client.NodeV1().RuntimeClasses()
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchLeases(ctx context.Context, client kubernetes.Interface, ns string) cache.ListerWatcher {
	c := client.CoordinationV1().Leases(ns)
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchMutatingWebhooks(ctx context.Context, client kubernetes.Interface, _ string) cache.ListerWatcher {
	c := client.AdmissionregistrationV1().MutatingWebhookConfigurations()
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchValidatingWebhooks(ctx context.Context, client kubernetes.Interface, _ string) cache.ListerWatcher {
	c := client.AdmissionregistrationV1().ValidatingWebhookConfigurations()
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func watchVolumeAttachments(ctx context.Context, client kubernetes.Interface, _ string) cache.ListerWatcher {
	c := client.StorageV1().VolumeAttachments()
	return listWatchOf(
		func(o metav1.ListOptions) (runtime.Object, error) { return c.List(ctx, o) },
		func(o metav1.ListOptions) (watch.Interface, error) { return c.Watch(ctx, o) },
	)
}

func ingressClassRow(obj any) model.Row {
	ic, ok := obj.(*networkingv1.IngressClass)
	if !ok {
		return model.Row{}
	}
	status := "Active"
	if ic.Annotations["ingressclass.kubernetes.io/is-default-class"] == "true" {
		status = "Default"
	}
	return rowOf(IngressClassesSchema, ic, status, ic.CreationTimestamp.Time, orNone(ic.Spec.Controller))
}

func ingressClassDetail(obj any) model.Detail {
	ic, ok := obj.(*networkingv1.IngressClass)
	if !ok {
		return model.Detail{}
	}
	status := "Active"
	if ic.Annotations["ingressclass.kubernetes.io/is-default-class"] == "true" {
		status = "Default"
	}
	fields := []model.Label{{Name: "Controller", Value: orNone(ic.Spec.Controller)}}
	if ic.Spec.Parameters != nil {
		fields = append(fields, model.Label{Name: "Parameters", Value: ic.Spec.Parameters.Kind + "/" + ic.Spec.Parameters.Name})
	}
	return detailOf(ic, "IngressClass", "networking.k8s.io/v1", status, fields)
}

func priorityClassRow(obj any) model.Row {
	pc, ok := obj.(*schedulingv1.PriorityClass)
	if !ok {
		return model.Row{}
	}
	status := "Active"
	if pc.GlobalDefault {
		status = "Default"
	}
	preempt := "PreemptLowerPriority"
	if pc.PreemptionPolicy != nil {
		preempt = string(*pc.PreemptionPolicy)
	}
	return rowOf(PriorityClassesSchema, pc, status, pc.CreationTimestamp.Time, fmt.Sprint(pc.Value), preempt)
}

func priorityClassDetail(obj any) model.Detail {
	pc, ok := obj.(*schedulingv1.PriorityClass)
	if !ok {
		return model.Detail{}
	}
	preempt := "PreemptLowerPriority"
	if pc.PreemptionPolicy != nil {
		preempt = string(*pc.PreemptionPolicy)
	}
	return detailOf(pc, "PriorityClass", "scheduling.k8s.io/v1", "Active", []model.Label{
		{Name: "Value", Value: fmt.Sprint(pc.Value)},
		{Name: "Global default", Value: fmt.Sprint(pc.GlobalDefault)},
		{Name: "Preemption", Value: preempt},
		{Name: "Description", Value: orNone(pc.Description)},
	})
}

func runtimeClassRow(obj any) model.Row {
	rc, ok := obj.(*nodev1.RuntimeClass)
	if !ok {
		return model.Row{}
	}
	return rowOf(RuntimeClassesSchema, rc, "Active", rc.CreationTimestamp.Time, orNone(rc.Handler))
}

func runtimeClassDetail(obj any) model.Detail {
	rc, ok := obj.(*nodev1.RuntimeClass)
	if !ok {
		return model.Detail{}
	}
	return detailOf(rc, "RuntimeClass", "node.k8s.io/v1", "Active", []model.Label{
		{Name: "Handler", Value: orNone(rc.Handler)},
	})
}

func leaseRow(obj any) model.Row {
	l, ok := obj.(*coordinationv1.Lease)
	if !ok {
		return model.Row{}
	}
	holder := "<none>"
	if l.Spec.HolderIdentity != nil && *l.Spec.HolderIdentity != "" {
		holder = *l.Spec.HolderIdentity
	}
	return rowOf(LeasesSchema, l, "Active", l.CreationTimestamp.Time, holder)
}

func leaseDetail(obj any) model.Detail {
	l, ok := obj.(*coordinationv1.Lease)
	if !ok {
		return model.Detail{}
	}
	holder := "<none>"
	if l.Spec.HolderIdentity != nil && *l.Spec.HolderIdentity != "" {
		holder = *l.Spec.HolderIdentity
	}
	duration := "<none>"
	if l.Spec.LeaseDurationSeconds != nil {
		duration = fmt.Sprintf("%ds", *l.Spec.LeaseDurationSeconds)
	}
	return detailOf(l, "Lease", "coordination.k8s.io/v1", "Active", []model.Label{
		{Name: "Holder", Value: holder},
		{Name: "Lease duration", Value: duration},
	})
}

func mutatingWebhookRow(obj any) model.Row {
	wh, ok := obj.(*admissionv1.MutatingWebhookConfiguration)
	if !ok {
		return model.Row{}
	}
	return rowOf(WebhookConfigsSchema, wh, "Active", wh.CreationTimestamp.Time, fmt.Sprint(len(wh.Webhooks)))
}

func mutatingWebhookDetail(obj any) model.Detail {
	wh, ok := obj.(*admissionv1.MutatingWebhookConfiguration)
	if !ok {
		return model.Detail{}
	}
	names := make([]string, 0, len(wh.Webhooks))
	for _, w := range wh.Webhooks {
		names = append(names, w.Name)
	}
	return detailOf(wh, "MutatingWebhookConfiguration", "admissionregistration.k8s.io/v1", "Active", []model.Label{
		{Name: "Webhooks", Value: fmt.Sprint(len(wh.Webhooks))},
		{Name: "Hooks", Value: orNone(strings.Join(names, ", "))},
	})
}

func validatingWebhookRow(obj any) model.Row {
	wh, ok := obj.(*admissionv1.ValidatingWebhookConfiguration)
	if !ok {
		return model.Row{}
	}
	return rowOf(WebhookConfigsSchema, wh, "Active", wh.CreationTimestamp.Time, fmt.Sprint(len(wh.Webhooks)))
}

func validatingWebhookDetail(obj any) model.Detail {
	wh, ok := obj.(*admissionv1.ValidatingWebhookConfiguration)
	if !ok {
		return model.Detail{}
	}
	names := make([]string, 0, len(wh.Webhooks))
	for _, w := range wh.Webhooks {
		names = append(names, w.Name)
	}
	return detailOf(wh, "ValidatingWebhookConfiguration", "admissionregistration.k8s.io/v1", "Active", []model.Label{
		{Name: "Webhooks", Value: fmt.Sprint(len(wh.Webhooks))},
		{Name: "Hooks", Value: orNone(strings.Join(names, ", "))},
	})
}

func volumeAttachmentRow(obj any) model.Row {
	va, ok := obj.(*storagev1.VolumeAttachment)
	if !ok {
		return model.Row{}
	}
	status := "Pending"
	attached := "false"
	if va.Status.Attached {
		status = "Attached"
		attached = "true"
	}
	return rowOf(VolumeAttachmentsSchema, va, status, va.CreationTimestamp.Time, orNone(va.Spec.Attacher), attached)
}

func volumeAttachmentDetail(obj any) model.Detail {
	va, ok := obj.(*storagev1.VolumeAttachment)
	if !ok {
		return model.Detail{}
	}
	status := "Pending"
	if va.Status.Attached {
		status = "Attached"
	}
	pvName := "<none>"
	if va.Spec.Source.PersistentVolumeName != nil {
		pvName = *va.Spec.Source.PersistentVolumeName
	}
	detail := detailOf(va, "VolumeAttachment", "storage.k8s.io/v1", status, []model.Label{
		{Name: "Attacher", Value: orNone(va.Spec.Attacher)},
		{Name: "Node", Value: orNone(va.Spec.NodeName)},
		{Name: "PersistentVolume", Value: pvName},
		{Name: "Attached", Value: fmt.Sprint(va.Status.Attached)},
	})
	if va.Spec.NodeName != "" {
		detail.Links = append(detail.Links, model.Link{Label: "Node", Kind: "Node", Name: va.Spec.NodeName})
	}
	if va.Spec.Source.PersistentVolumeName != nil && *va.Spec.Source.PersistentVolumeName != "" {
		detail.Links = append(detail.Links, model.Link{Label: "PersistentVolume", Kind: "PersistentVolume", Name: *va.Spec.Source.PersistentVolumeName})
	}
	return detail
}
