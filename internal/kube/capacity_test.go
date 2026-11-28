package kube

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestComputeClusterCapacity(t *testing.T) {
	nodes := []*corev1.Node{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "node-1"},
			Status: corev1.NodeStatus{
				Capacity: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("4"),
					corev1.ResourceMemory: resource.MustParse("8Gi"),
				},
				Allocatable: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("3800m"),
					corev1.ResourceMemory: resource.MustParse("7Gi"),
					corev1.ResourcePods:   resource.MustParse("110"),
				},
			},
		},
	}
	pods := []*corev1.Pod{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "default"},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
			Spec: corev1.PodSpec{
				InitContainers: []corev1.Container{{
					Name: "init",
					Resources: corev1.ResourceRequirements{
						Requests: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("100m"),
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
					},
				}},
				Containers: []corev1.Container{{
					Name: "app",
					Resources: corev1.ResourceRequirements{
						Requests: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("500m"),
							corev1.ResourceMemory: resource.MustParse("512Mi"),
						},
						Limits: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("1"),
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
					},
				}},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "finished-job", Namespace: "default"},
			Status:     corev1.PodStatus{Phase: corev1.PodSucceeded},
			Spec: corev1.PodSpec{
				Containers: []corev1.Container{{
					Name: "job",
					Resources: corev1.ResourceRequirements{
						Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("2")},
					},
				}},
			},
		},
	}

	got := ComputeClusterCapacity(nodes, pods)
	if got.CPUAllocatableMillis != 3800 || got.CPURequestMillis != 500 || got.CPULimitMillis != 1000 {
		t.Fatalf("unexpected CPU totals: %+v", got)
	}
	// InitContainer memory (1Gi) exceeds regular container (512Mi), so 1Gi is reserved.
	if got.MemRequestBytes != 1024*1024*1024 {
		t.Fatalf("MemRequestBytes=%d, want 1Gi", got.MemRequestBytes)
	}
	if got.PodCount != 1 || got.PodCapacity != 110 {
		t.Fatalf("unexpected pod counts: %+v", got)
	}
}
