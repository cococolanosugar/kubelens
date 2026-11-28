package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
)

type fakeProvider struct {
	clients map[string]kubernetes.Interface
}

func (f *fakeProvider) ForContext(name string) (kubernetes.Interface, string, error) {
	if name == "" {
		name = "dev"
	}
	c, ok := f.clients[name]
	if !ok {
		return nil, "", fmt.Errorf("unknown context %q", name)
	}
	return c, name, nil
}

func sampleDeploymentsClient() *fake.Clientset {
	replicas := int32(2)
	return fake.NewClientset(
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "web",
				Namespace: "default",
				Labels:    map[string]string{"app": "web"},
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Template: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							{Name: "web", Image: "nginx:1.25"},
						},
					},
				},
			},
			Status: appsv1.DeploymentStatus{ReadyReplicas: 2, UpdatedReplicas: 2, AvailableReplicas: 2},
		},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "api",
				Namespace: "prod",
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Template: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							{Name: "api", Image: "ghcr.io/acme/api:v1"},
							{Name: "proxy", Image: "envoyproxy/envoy:v1.30"},
						},
					},
				},
			},
		},
	)
}

func roundTripMCP(t *testing.T, srv *mcpServer, lines ...string) []rpcResponse {
	t.Helper()
	in := strings.NewReader(strings.Join(lines, "\n") + "\n")
	var out bytes.Buffer
	if err := srv.Serve(context.Background(), in, &out); err != nil {
		t.Fatalf("Serve: %v", err)
	}
	var resps []rpcResponse
	for _, raw := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		var r rpcResponse
		if err := json.Unmarshal([]byte(raw), &r); err != nil {
			t.Fatalf("unmarshal response %q: %v", raw, err)
		}
		resps = append(resps, r)
	}
	return resps
}

func TestMCPStdioLifecycleAndDeploymentTools(t *testing.T) {
	client := sampleDeploymentsClient()
	srv := newMCPServer(&fakeProvider{clients: map[string]kubernetes.Interface{"dev": client}}, 5*time.Second, false)

	resps := roundTripMCP(t, srv,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"list_deployments","arguments":{"namespace":"default"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"get_deployment","arguments":{"namespace":"prod","name":"api"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"set_deployment_image","arguments":{"namespace":"default","name":"web","image":"nginx:1.27.3"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"set_deployment_image","arguments":{"namespace":"prod","name":"api","image":"ghcr.io/acme/api:v2"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"set_deployment_image","arguments":{"namespace":"prod","name":"api","container":"api","image":"ghcr.io/acme/api:v2"}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"unknown/method"}`,
		`{bad json`,
	)

	// Notification produced no response, so 10 responses total.
	if len(resps) != 10 {
		t.Fatalf("got %d responses, want 10", len(resps))
	}

	// initialize
	initRaw, _ := json.Marshal(resps[0].Result)
	if !strings.Contains(string(initRaw), "kubelens-mcp") || !strings.Contains(string(initRaw), mcpProtocolVersion) {
		t.Fatalf("unexpected initialize result: %s", initRaw)
	}

	// tools/list
	listRaw, _ := json.Marshal(resps[2].Result)
	for _, tool := range []string{"list_deployments", "get_deployment", "set_deployment_image"} {
		if !strings.Contains(string(listRaw), tool) {
			t.Errorf("tools/list missing %q: %s", tool, listRaw)
		}
	}

	// list_deployments
	var listRes callToolResult
	mustRemarshal(t, resps[3].Result, &listRes)
	if listRes.IsError || !strings.Contains(listRes.Content[0].Text, "nginx:1.25") {
		t.Fatalf("unexpected list_deployments result: %+v", listRes)
	}

	// get_deployment
	var getRes callToolResult
	mustRemarshal(t, resps[4].Result, &getRes)
	if getRes.IsError || !strings.Contains(getRes.Content[0].Text, "envoyproxy/envoy:v1.30") {
		t.Fatalf("unexpected get_deployment result: %+v", getRes)
	}

	// set_deployment_image (single container)
	var setSingle callToolResult
	mustRemarshal(t, resps[5].Result, &setSingle)
	if setSingle.IsError || !strings.Contains(setSingle.Content[0].Text, "nginx:1.27.3") {
		t.Fatalf("unexpected set_deployment_image single result: %+v", setSingle)
	}

	// set_deployment_image (ambiguous multi-container -> isError)
	var setAmbiguous callToolResult
	mustRemarshal(t, resps[6].Result, &setAmbiguous)
	if !setAmbiguous.IsError || !strings.Contains(setAmbiguous.Content[0].Text, "specify container") {
		t.Fatalf("expected error for multi-container without container arg: %+v", setAmbiguous)
	}

	// set_deployment_image (explicit container)
	var setExplicit callToolResult
	mustRemarshal(t, resps[7].Result, &setExplicit)
	if setExplicit.IsError || !strings.Contains(setExplicit.Content[0].Text, "ghcr.io/acme/api:v2") {
		t.Fatalf("unexpected set_deployment_image explicit result: %+v", setExplicit)
	}

	// unknown method & parse error
	if resps[8].Error == nil || resps[8].Error.Code != -32601 {
		t.Fatalf("expected -32601 for unknown method, got %+v", resps[8])
	}
	if resps[9].Error == nil || resps[9].Error.Code != -32700 {
		t.Fatalf("expected -32700 for parse error, got %+v", resps[9])
	}
}

func TestMCPReadOnlyModeHidesAndBlocksWriteTool(t *testing.T) {
	srv := newMCPServer(&fakeProvider{clients: map[string]kubernetes.Interface{"dev": sampleDeploymentsClient()}}, 5*time.Second, true)
	resps := roundTripMCP(t, srv,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"set_deployment_image","arguments":{"namespace":"default","name":"web","image":"nginx:1.27.3"}}}`,
	)
	if len(resps) != 2 {
		t.Fatalf("got %d responses, want 2", len(resps))
	}
	listRaw, _ := json.Marshal(resps[0].Result)
	if strings.Contains(string(listRaw), "set_deployment_image") {
		t.Fatalf("read-only mode exposed set_deployment_image: %s", listRaw)
	}
	var callRes callToolResult
	mustRemarshal(t, resps[1].Result, &callRes)
	if !callRes.IsError || !strings.Contains(callRes.Content[0].Text, "read-only") {
		t.Fatalf("expected read-only rejection, got %+v", callRes)
	}
}

func mustRemarshal(t *testing.T, src any, dst any) {
	t.Helper()
	b, err := json.Marshal(src)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := json.Unmarshal(b, dst); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
}
