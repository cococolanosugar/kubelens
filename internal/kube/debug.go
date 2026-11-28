package kube

import (
	"context"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	// DefaultNodeShellImage is the lightweight image used for privileged node shell pods.
	DefaultNodeShellImage = "alpine:3.20"
	// DefaultDebugImage is the default image used when attaching an ephemeral debug container.
	DefaultDebugImage = "busybox:1.36"
	nodeShellNS       = "kube-system"
)

// NodeShellTarget identifies a running helper pod ready for exec on a node.
type NodeShellTarget struct {
	Namespace string
	Pod       string
	Container string
	Command   []string
}

// StartNodeShell launches a privileged nsenter Pod scheduled onto node, waits for
// it to become Running, and returns the target coordinates for Exec.
func (c *Connection) StartNodeShell(ctx context.Context, node, image string) (NodeShellTarget, error) {
	if node == "" {
		return NodeShellTarget{}, fmt.Errorf("node shell: missing node name")
	}
	if strings.TrimSpace(image) == "" {
		image = DefaultNodeShellImage
	}
	suffix := fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000)
	sanitized := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			return r
		}
		return '-'
	}, strings.ToLower(node))
	if len(sanitized) > 30 {
		sanitized = sanitized[:30]
	}
	podName := strings.Trim(fmt.Sprintf("kubelens-node-shell-%s-%s", sanitized, suffix), "-")
	if len(podName) > 63 {
		podName = podName[:63]
	}
	priv := true
	zero := int64(0)
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      podName,
			Namespace: nodeShellNS,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by": "kubelens",
				"kubelens.io/node-shell":       "true",
			},
		},
		Spec: corev1.PodSpec{
			NodeName:                      node,
			RestartPolicy:                 corev1.RestartPolicyNever,
			HostPID:                       true,
			HostNetwork:                   true,
			HostIPC:                       true,
			TerminationGracePeriodSeconds: &zero,
			Tolerations:                   []corev1.Toleration{{Operator: corev1.TolerationOpExists}},
			Containers: []corev1.Container{{
				Name:            "shell",
				Image:           image,
				ImagePullPolicy: corev1.PullIfNotPresent,
				Command:         []string{"sh", "-c", "sleep 3600"},
				SecurityContext: &corev1.SecurityContext{Privileged: &priv},
			}},
		},
	}
	created, err := c.client.CoreV1().Pods(nodeShellNS).Create(ctx, pod, metav1.CreateOptions{})
	if err != nil {
		return NodeShellTarget{}, fmt.Errorf("create node shell pod on %s: %w", node, err)
	}
	if err := c.waitPodRunning(ctx, created.Namespace, created.Name); err != nil {
		_ = c.CleanupNodeShell(context.Background(), created.Namespace, created.Name)
		return NodeShellTarget{}, err
	}
	return NodeShellTarget{
		Namespace: created.Namespace,
		Pod:       created.Name,
		Container: "shell",
		Command:   []string{"nsenter", "--target", "1", "--mount", "--uts", "--ipc", "--net", "--pid", "--", "sh"},
	}, nil
}

// CleanupNodeShell deletes a helper pod created by StartNodeShell.
func (c *Connection) CleanupNodeShell(ctx context.Context, namespace, pod string) error {
	if namespace == "" || pod == "" {
		return nil
	}
	zero := int64(0)
	return c.client.CoreV1().Pods(namespace).Delete(ctx, pod, metav1.DeleteOptions{
		GracePeriodSeconds: &zero,
	})
}

func (c *Connection) waitPodRunning(ctx context.Context, namespace, name string) error {
	for {
		pod, err := c.client.CoreV1().Pods(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("wait for node shell pod %s/%s: %w", namespace, name, err)
		}
		if pod.Status.Phase == corev1.PodRunning {
			return nil
		}
		if pod.Status.Phase == corev1.PodFailed || pod.Status.Phase == corev1.PodSucceeded {
			return fmt.Errorf("node shell pod %s/%s exited (%s)", namespace, name, pod.Status.Phase)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for node shell pod %s/%s: %w", namespace, name, ctx.Err())
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// StartDebugContainer injects an ephemeral debug container into an existing Pod
// and waits until it is running so an interactive shell session can attach.
func (c *Connection) StartDebugContainer(ctx context.Context, namespace, podName, targetContainer, image string) (string, error) {
	if strings.TrimSpace(image) == "" {
		image = DefaultDebugImage
	}
	pod, err := c.client.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("read pod %s/%s: %w", namespace, podName, err)
	}
	ecName := fmt.Sprintf("debugger-%d", time.Now().Unix()%100000)
	ec := corev1.EphemeralContainer{
		EphemeralContainerCommon: corev1.EphemeralContainerCommon{
			Name:            ecName,
			Image:           image,
			ImagePullPolicy: corev1.PullIfNotPresent,
			Stdin:           true,
			TTY:             true,
			Command:         []string{"sh"},
		},
		TargetContainerName: targetContainer,
	}
	updated := pod.DeepCopy()
	updated.Spec.EphemeralContainers = append(updated.Spec.EphemeralContainers, ec)
	if _, err := c.client.CoreV1().Pods(namespace).UpdateEphemeralContainers(ctx, podName, updated, metav1.UpdateOptions{}); err != nil {
		return "", fmt.Errorf("attach debug container to %s/%s: %w", namespace, podName, err)
	}
	if err := c.waitEphemeralRunning(ctx, namespace, podName, ecName); err != nil {
		return "", err
	}
	return ecName, nil
}

func (c *Connection) waitEphemeralRunning(ctx context.Context, namespace, podName, ecName string) error {
	for {
		pod, err := c.client.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("wait debug container %s in %s/%s: %w", ecName, namespace, podName, err)
		}
		for _, st := range pod.Status.EphemeralContainerStatuses {
			if st.Name != ecName {
				continue
			}
			if st.State.Running != nil {
				return nil
			}
			if st.State.Terminated != nil {
				return fmt.Errorf("debug container %s terminated: %s", ecName, st.State.Terminated.Reason)
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait debug container %s in %s/%s: %w", ecName, namespace, podName, ctx.Err())
		case <-time.After(250 * time.Millisecond):
		}
	}
}
