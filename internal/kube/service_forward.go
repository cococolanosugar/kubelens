package kube

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// A service has no port to forward on its own: port-forward talks to a pod, so
// reaching a service means finding the pod behind it first. That is what
// ForwardService does, and why it says which pod it went through.

// ServiceForwardOptions choose a port of a service to reach from this machine.
// Port is the service port's number or name; empty means its only port. LocalPort
// zero asks the system for a free one.
type ServiceForwardOptions struct {
	Namespace string
	Service   string
	Port      string
	LocalPort int
}

// ServiceForwarder is a forward to a pod that reaches a service: the forwarder,
// and the pod it went through, which the dock shows to explain the route.
type ServiceForwarder interface {
	Forwarder
	// ViaPod names the pod the forward reaches the service through.
	ViaPod() string
}

// ForwardService forwards a port of a service to this machine, through one of
// the ready pods its selector matches, as the service itself would route it.
func (c *Connection) ForwardService(ctx context.Context, o ServiceForwardOptions) (ServiceForwarder, error) {
	if c.client == nil {
		return nil, fmt.Errorf("forward to service %s: the connection has no configuration", o.Service)
	}
	service, err := c.client.CoreV1().Services(o.Namespace).Get(ctx, o.Service, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("forward to service %s: %w", qualified(o.Namespace, o.Service), err)
	}
	if len(service.Spec.Selector) == 0 {
		return nil, fmt.Errorf("forward to service %s: it selects no pods of its own", qualified(o.Namespace, o.Service))
	}
	port, err := chooseServicePort(service, o.Port)
	if err != nil {
		return nil, err
	}
	pods, err := c.client.CoreV1().Pods(o.Namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labels.SelectorFromSet(service.Spec.Selector).String(),
	})
	if err != nil {
		return nil, fmt.Errorf("forward to service %s: %w", qualified(o.Namespace, o.Service), err)
	}
	pod, why := chooseBackingPod(pods.Items)
	if pod == nil {
		return nil, fmt.Errorf("forward to service %s: %s", qualified(o.Namespace, o.Service), why)
	}
	remote, err := remotePortOf(port, pod)
	if err != nil {
		return nil, fmt.Errorf("forward to service %s: %w", qualified(o.Namespace, o.Service), err)
	}
	forward, err := c.Forward(ctx, ForwardOptions{
		Namespace:  o.Namespace,
		Pod:        pod.Name,
		RemotePort: remote,
		LocalPort:  o.LocalPort,
	})
	if err != nil {
		return nil, fmt.Errorf("forward to service %s through pod %s: %w",
			qualified(o.Namespace, o.Service), pod.Name, err)
	}
	return &serviceForwarder{Forwarder: forward, pod: pod.Name}, nil
}

// chooseServicePort picks the port the forward asks for: a number, a name, or
// the service's only port.
func chooseServicePort(service *corev1.Service, want string) (corev1.ServicePort, error) {
	want = strings.TrimSpace(want)
	name := qualified(service.Namespace, service.Name)
	if len(service.Spec.Ports) == 0 {
		return corev1.ServicePort{}, fmt.Errorf("forward to service %s: it publishes no ports", name)
	}
	if want == "" {
		if len(service.Spec.Ports) == 1 {
			return service.Spec.Ports[0], nil
		}
		return corev1.ServicePort{}, fmt.Errorf("forward to service %s: it has ports %s, say which",
			name, servicePortList(service))
	}
	for _, port := range service.Spec.Ports {
		if port.Name == want {
			return port, nil
		}
	}
	if number, err := strconv.Atoi(want); err == nil {
		for _, port := range service.Spec.Ports {
			if int(port.Port) == number {
				return port, nil
			}
		}
	}
	return corev1.ServicePort{}, fmt.Errorf("forward to service %s: it has no port %q (it has %s)",
		name, want, servicePortList(service))
}

// servicePortList names the ports of a service the way an error lists them.
func servicePortList(service *corev1.Service) string {
	parts := make([]string, 0, len(service.Spec.Ports))
	for _, port := range service.Spec.Ports {
		name := strconv.Itoa(int(port.Port))
		if port.Name != "" {
			name = port.Name + ":" + name
		}
		if port.Protocol != "" && port.Protocol != corev1.ProtocolTCP {
			name += "/" + string(port.Protocol)
		}
		parts = append(parts, name)
	}
	return strings.Join(parts, ", ")
}

// chooseBackingPod picks the pod a service forward goes through: one that is
// running and ready, since a pod that is not would take the forward down with
// it. why says what was wrong with the pods when none will do.
func chooseBackingPod(pods []corev1.Pod) (*corev1.Pod, string) {
	if len(pods) == 0 {
		return nil, "no pod matches its selector"
	}
	notReady, notRunning := 0, 0
	for i := range pods {
		pod := &pods[i]
		if pod.DeletionTimestamp != nil {
			continue
		}
		if pod.Status.Phase != corev1.PodRunning {
			notRunning++
			continue
		}
		if !podIsReady(pod) {
			notReady++
			continue
		}
		return pod, ""
	}
	switch {
	case notReady > 0:
		return nil, fmt.Sprintf("%d pod(s) match its selector but none of them is ready", notReady)
	case notRunning > 0:
		return nil, fmt.Sprintf("%d pod(s) match its selector but none of them is running", notRunning)
	}
	return nil, "every pod it selects is being deleted"
}

// podIsReady reports whether a pod's Ready condition is true.
func podIsReady(pod *corev1.Pod) bool {
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodReady {
			return condition.Status == corev1.ConditionTrue
		}
	}
	return false
}

// remotePortOf reads the port of the pod a service port leads to, resolving a
// targetPort given by name in the container that declares it.
func remotePortOf(port corev1.ServicePort, pod *corev1.Pod) (int, error) {
	if port.Protocol != "" && port.Protocol != corev1.ProtocolTCP {
		return 0, fmt.Errorf("port %d is %s: port forwarding carries TCP only", port.Port, port.Protocol)
	}
	if port.TargetPort.Type == intstr.String {
		name := port.TargetPort.StrVal
		for _, container := range pod.Spec.Containers {
			for _, declared := range container.Ports {
				if declared.Name == name {
					return int(declared.ContainerPort), nil
				}
			}
		}
		return 0, fmt.Errorf("pod %s has no container port named %q", pod.Name, name)
	}
	if port.TargetPort.IntVal > 0 {
		return int(port.TargetPort.IntVal), nil
	}
	return int(port.Port), nil
}

// serviceForwarder is a forward to the pod behind a service.
type serviceForwarder struct {
	Forwarder
	pod string
}

// ViaPod names the pod the forward reaches the service through.
func (f *serviceForwarder) ViaPod() string { return f.pod }
