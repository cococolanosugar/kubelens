package kube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"unicode"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

// ContainerImage describes one container's configured image inside a Deployment.
type ContainerImage struct {
	Name  string `json:"name"`
	Image string `json:"image"`
	Init  bool   `json:"init,omitempty"`
}

// DeploymentSummary is a compact, serializable view of a Deployment and its
// container images for CLI / MCP callers.
type DeploymentSummary struct {
	Namespace         string           `json:"namespace"`
	Name              string           `json:"name"`
	Replicas          int32            `json:"replicas"`
	ReadyReplicas     int32            `json:"readyReplicas"`
	UpdatedReplicas   int32            `json:"updatedReplicas"`
	AvailableReplicas int32            `json:"availableReplicas"`
	Containers        []ContainerImage `json:"containers"`
	CreatedAt         string           `json:"createdAt,omitempty"`
}

// SetDeploymentImageOptions configures a container image update on a Deployment.
type SetDeploymentImageOptions struct {
	Namespace string
	Name      string
	Container string
	Image     string
	DryRun    bool
}

// SetDeploymentImageResult reports the previous and updated image after a patch
// or server-side dry-run.
type SetDeploymentImageResult struct {
	Namespace     string            `json:"namespace"`
	Name          string            `json:"name"`
	Container     string            `json:"container"`
	PreviousImage string            `json:"previousImage"`
	Image         string            `json:"image"`
	DryRun        bool              `json:"dryRun"`
	Deployment    DeploymentSummary `json:"deployment"`
}

// NewTypedClient builds a lightweight Kubernetes clientset for contextName
// without running cluster-wide CRD discovery or opening watch streams. The
// returned cleanup closes idle HTTP connections owned by this client.
func NewTypedClient(contextName string, opts ConnectOptions) (kubernetes.Interface, func(), error) {
	overrides := &clientcmd.ConfigOverrides{}
	if strings.TrimSpace(contextName) != "" {
		overrides.CurrentContext = strings.TrimSpace(contextName)
	}
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		overrides,
	).ClientConfig()
	if err != nil {
		return nil, nil, fmt.Errorf("context %q: %w", contextName, err)
	}
	if err := applyConnectOptions(cfg, opts); err != nil {
		return nil, nil, fmt.Errorf("context %q: %w", contextName, err)
	}
	rt, pool, err := ownTransport(cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("context %q: %w", contextName, err)
	}
	client, err := kubernetes.NewForConfigAndClient(cfg, &http.Client{Transport: rt})
	if err != nil {
		pool.CloseIdleConnections()
		return nil, nil, fmt.Errorf("context %q: %w", contextName, err)
	}
	return client, pool.CloseIdleConnections, nil
}

// ListDeployments lists Deployments in namespace (or all namespaces when empty)
// sorted deterministically by namespace then name.
func ListDeployments(ctx context.Context, client kubernetes.Interface, namespace, labelSelector string) ([]DeploymentSummary, error) {
	if client == nil {
		return nil, errors.New("list deployments: kubernetes client is nil")
	}
	ns := strings.TrimSpace(namespace)
	list, err := client.AppsV1().Deployments(ns).List(ctx, metav1.ListOptions{
		LabelSelector: strings.TrimSpace(labelSelector),
	})
	if err != nil {
		return nil, fmt.Errorf("list deployments (%s): %w", scopeLabel(ns), err)
	}
	out := make([]DeploymentSummary, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, summarizeDeployment(&list.Items[i]))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// GetDeployment fetches one Deployment and returns its replica counts and
// container images.
func GetDeployment(ctx context.Context, client kubernetes.Interface, namespace, name string) (DeploymentSummary, error) {
	if client == nil {
		return DeploymentSummary{}, errors.New("get deployment: kubernetes client is nil")
	}
	ns, depName, err := validateNamespacedTarget(namespace, name)
	if err != nil {
		return DeploymentSummary{}, fmt.Errorf("get deployment: %w", err)
	}
	dep, err := client.AppsV1().Deployments(ns).Get(ctx, depName, metav1.GetOptions{})
	if err != nil {
		return DeploymentSummary{}, fmt.Errorf("get deployment %s/%s: %w", ns, depName, err)
	}
	return summarizeDeployment(dep), nil
}

// SetDeploymentImage updates a container's image on a Deployment using a
// targeted strategic merge patch. When Container is empty and the Pod template
// defines exactly one regular container, that container is updated.
func SetDeploymentImage(ctx context.Context, client kubernetes.Interface, opts SetDeploymentImageOptions) (SetDeploymentImageResult, error) {
	if client == nil {
		return SetDeploymentImageResult{}, errors.New("set deployment image: kubernetes client is nil")
	}
	ns, depName, err := validateNamespacedTarget(opts.Namespace, opts.Name)
	if err != nil {
		return SetDeploymentImageResult{}, fmt.Errorf("set deployment image: %w", err)
	}
	image, err := validateContainerImage(opts.Image)
	if err != nil {
		return SetDeploymentImageResult{}, fmt.Errorf("set deployment image %s/%s: %w", ns, depName, err)
	}

	dep, err := client.AppsV1().Deployments(ns).Get(ctx, depName, metav1.GetOptions{})
	if err != nil {
		return SetDeploymentImageResult{}, fmt.Errorf("get deployment %s/%s: %w", ns, depName, err)
	}
	targetName, prevImage, isInit, err := resolveDeploymentContainer(dep, opts.Container)
	if err != nil {
		return SetDeploymentImageResult{}, fmt.Errorf("set deployment image %s/%s: %w", ns, depName, err)
	}

	field := "containers"
	if isInit {
		field = "initContainers"
	}
	patchPayload, err := json.Marshal(map[string]any{
		"spec": map[string]any{
			"template": map[string]any{
				"spec": map[string]any{
					field: []map[string]string{
						{
							"name":  targetName,
							"image": image,
						},
					},
				},
			},
		},
	})
	if err != nil {
		return SetDeploymentImageResult{}, fmt.Errorf("marshal image patch for %s/%s: %w", ns, depName, err)
	}

	var patchOpts metav1.PatchOptions
	if opts.DryRun {
		patchOpts.DryRun = []string{metav1.DryRunAll}
	}
	updated, err := client.AppsV1().Deployments(ns).Patch(
		ctx,
		depName,
		types.StrategicMergePatchType,
		patchPayload,
		patchOpts,
	)
	if err != nil {
		verb := "patch"
		if opts.DryRun {
			verb = "dry-run patch"
		}
		return SetDeploymentImageResult{}, fmt.Errorf("%s deployment %s/%s container %q: %w", verb, ns, depName, targetName, err)
	}

	return SetDeploymentImageResult{
		Namespace:     ns,
		Name:          depName,
		Container:     targetName,
		PreviousImage: prevImage,
		Image:         image,
		DryRun:        opts.DryRun,
		Deployment:    summarizeDeployment(updated),
	}, nil
}

func summarizeDeployment(dep *appsv1.Deployment) DeploymentSummary {
	var desired int32 = 1
	if dep.Spec.Replicas != nil {
		desired = *dep.Spec.Replicas
	}
	containers := make([]ContainerImage, 0, len(dep.Spec.Template.Spec.InitContainers)+len(dep.Spec.Template.Spec.Containers))
	for _, c := range dep.Spec.Template.Spec.InitContainers {
		containers = append(containers, ContainerImage{
			Name:  c.Name,
			Image: c.Image,
			Init:  true,
		})
	}
	for _, c := range dep.Spec.Template.Spec.Containers {
		containers = append(containers, ContainerImage{
			Name:  c.Name,
			Image: c.Image,
		})
	}
	var createdAt string
	if !dep.CreationTimestamp.IsZero() {
		createdAt = dep.CreationTimestamp.UTC().Format("2006-01-02T15:04:05Z")
	}
	return DeploymentSummary{
		Namespace:         dep.Namespace,
		Name:              dep.Name,
		Replicas:          desired,
		ReadyReplicas:     dep.Status.ReadyReplicas,
		UpdatedReplicas:   dep.Status.UpdatedReplicas,
		AvailableReplicas: dep.Status.AvailableReplicas,
		Containers:        containers,
		CreatedAt:         createdAt,
	}
}

func resolveDeploymentContainer(dep *appsv1.Deployment, requested string) (name, prevImage string, isInit bool, err error) {
	req := strings.TrimSpace(requested)
	regular := dep.Spec.Template.Spec.Containers
	init := dep.Spec.Template.Spec.InitContainers

	if req == "" {
		if len(regular) == 1 {
			return regular[0].Name, regular[0].Image, false, nil
		}
		if len(regular) == 0 {
			return "", "", false, errors.New("deployment has no regular containers; specify container explicitly")
		}
		return "", "", false, fmt.Errorf("deployment has %d containers (%s); specify container", len(regular), joinContainerNames(regular, init))
	}

	for _, c := range regular {
		if c.Name == req {
			return c.Name, c.Image, false, nil
		}
	}
	for _, c := range init {
		if c.Name == req {
			return c.Name, c.Image, true, nil
		}
	}
	return "", "", false, fmt.Errorf("container %q not found (available: %s)", req, joinContainerNames(regular, init))
}

func joinContainerNames(regular, init []corev1.Container) string {
	names := make([]string, 0, len(regular)+len(init))
	for _, c := range regular {
		names = append(names, c.Name)
	}
	for _, c := range init {
		names = append(names, c.Name+"(init)")
	}
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

func validateNamespacedTarget(namespace, name string) (string, string, error) {
	ns := strings.TrimSpace(namespace)
	depName := strings.TrimSpace(name)
	if ns == "" {
		return "", "", errors.New("namespace is required")
	}
	if depName == "" {
		return "", "", errors.New("deployment name is required")
	}
	if err := validateKubeSegment("namespace", ns); err != nil {
		return "", "", err
	}
	if err := validateKubeSegment("deployment name", depName); err != nil {
		return "", "", err
	}
	return ns, depName, nil
}

func validateKubeSegment(field, value string) error {
	if strings.ContainsAny(value, "/\\ \t\r\n") || strings.ContainsFunc(value, unicode.IsControl) {
		return fmt.Errorf("invalid %s %q", field, value)
	}
	return nil
}

func validateContainerImage(raw string) (string, error) {
	image := strings.TrimSpace(raw)
	if image == "" {
		return "", errors.New("image is required")
	}
	if strings.ContainsFunc(image, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return "", fmt.Errorf("invalid image %q: whitespace and control characters are not allowed", image)
	}
	return image, nil
}

func scopeLabel(namespace string) string {
	if namespace == "" {
		return "all namespaces"
	}
	return "namespace " + namespace
}
