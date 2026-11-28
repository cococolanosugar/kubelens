package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"k8s.io/client-go/kubernetes"

	"github.com/xushc/kubelens/internal/kube"
)

const mcpProtocolVersion = "2024-11-05"

// ClientProvider resolves a Kubernetes clientset for an optional context name.
type ClientProvider interface {
	ForContext(contextName string) (client kubernetes.Interface, resolvedContext string, err error)
}

type mcpServer struct {
	clients  ClientProvider
	timeout  time.Duration
	readOnly bool
}

func newMCPServer(clients ClientProvider, timeout time.Duration, readOnly bool) *mcpServer {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &mcpServer{
		clients:  clients,
		timeout:  timeout,
		readOnly: readOnly,
	}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type callToolResult struct {
	Content []textContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func (s *mcpServer) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	bw := bufio.NewWriter(out)

	for scanner.Scan() {
		if ctx.Err() != nil {
			return nil
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		resp := s.handleLine(ctx, []byte(line))
		if resp == nil {
			continue
		}
		encoded, err := json.Marshal(resp)
		if err != nil {
			return fmt.Errorf("encode response: %w", err)
		}
		if _, err := bw.Write(append(encoded, '\n')); err != nil {
			return fmt.Errorf("write response: %w", err)
		}
		if err := bw.Flush(); err != nil {
			return fmt.Errorf("flush response: %w", err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read stdin: %w", err)
	}
	return nil
}

func (s *mcpServer) handleLine(ctx context.Context, raw []byte) *rpcResponse {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: -32700, Message: "parse error: " + err.Error()},
		}
	}
	isNotification := len(req.ID) == 0 || string(req.ID) == "null"
	if req.JSONRPC != "" && req.JSONRPC != "2.0" {
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32600, Message: "unsupported jsonrpc version"},
		}
	}

	if strings.HasPrefix(req.Method, "notifications/") || isNotification {
		return nil
	}

	switch req.Method {
	case "initialize":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": mcpProtocolVersion,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    "kubelens-mcp",
					"version": serverVersion,
				},
			},
		}
	case "ping":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{},
		}
	case "tools/list":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"tools": s.tools(),
			},
		}
	case "tools/call":
		var params toolCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "invalid params: " + err.Error()},
			}
		}
		res := s.callTool(ctx, params)
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  res,
		}
	default:
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("method %q not found", req.Method)},
		}
	}
}

func (s *mcpServer) tools() []toolDefinition {
	defs := []toolDefinition{
		{
			Name:        "list_deployments",
			Description: "List Kubernetes Deployments with replica counts and container images.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"context": map[string]any{
						"type":        "string",
						"description": "Optional kubeconfig context name.",
					},
					"namespace": map[string]any{
						"type":        "string",
						"description": "Optional namespace; empty lists across all namespaces.",
					},
					"label_selector": map[string]any{
						"type":        "string",
						"description": "Optional Kubernetes label selector, e.g. app=web.",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "get_deployment",
			Description: "Get one Kubernetes Deployment's replica status and container images.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "name"},
				"properties": map[string]any{
					"context": map[string]any{
						"type":        "string",
						"description": "Optional kubeconfig context name.",
					},
					"namespace": map[string]any{
						"type":        "string",
						"description": "Deployment namespace.",
					},
					"name": map[string]any{
						"type":        "string",
						"description": "Deployment name.",
					},
				},
				"additionalProperties": false,
			},
		},
	}
	if !s.readOnly {
		defs = append(defs, toolDefinition{
			Name:        "set_deployment_image",
			Description: "Update a container image on a Kubernetes Deployment via strategic merge patch.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "name", "image"},
				"properties": map[string]any{
					"context": map[string]any{
						"type":        "string",
						"description": "Optional kubeconfig context name.",
					},
					"namespace": map[string]any{
						"type":        "string",
						"description": "Deployment namespace.",
					},
					"name": map[string]any{
						"type":        "string",
						"description": "Deployment name.",
					},
					"container": map[string]any{
						"type":        "string",
						"description": "Container name; optional only when the Deployment has a single regular container.",
					},
					"image": map[string]any{
						"type":        "string",
						"description": "Full container image reference, e.g. nginx:1.27.3 or ghcr.io/org/app@sha256:...",
					},
					"dry_run": map[string]any{
						"type":        "boolean",
						"description": "When true, validate with server-side dry-run without persisting changes.",
					},
				},
				"additionalProperties": false,
			},
		})
	}
	return defs
}

func (s *mcpServer) callTool(ctx context.Context, params toolCallParams) callToolResult {
	switch params.Name {
	case "list_deployments":
		var args struct {
			Context       string `json:"context"`
			Namespace     string `json:"namespace"`
			LabelSelector string `json:"label_selector"`
		}
		if err := decodeToolArgs(params.Arguments, &args); err != nil {
			return errorToolResult(err)
		}
		callCtx, cancel := context.WithTimeout(ctx, s.timeout)
		defer cancel()
		client, resolvedCtx, err := s.clients.ForContext(args.Context)
		if err != nil {
			return errorToolResult(err)
		}
		deps, err := kube.ListDeployments(callCtx, client, args.Namespace, args.LabelSelector)
		if err != nil {
			return errorToolResult(err)
		}
		return jsonToolResult(map[string]any{
			"context":     resolvedCtx,
			"count":       len(deps),
			"deployments": deps,
		})

	case "get_deployment":
		var args struct {
			Context   string `json:"context"`
			Namespace string `json:"namespace"`
			Name      string `json:"name"`
		}
		if err := decodeToolArgs(params.Arguments, &args); err != nil {
			return errorToolResult(err)
		}
		callCtx, cancel := context.WithTimeout(ctx, s.timeout)
		defer cancel()
		client, resolvedCtx, err := s.clients.ForContext(args.Context)
		if err != nil {
			return errorToolResult(err)
		}
		dep, err := kube.GetDeployment(callCtx, client, args.Namespace, args.Name)
		if err != nil {
			return errorToolResult(err)
		}
		return jsonToolResult(map[string]any{
			"context":    resolvedCtx,
			"deployment": dep,
		})

	case "set_deployment_image":
		if s.readOnly {
			return errorToolResult(errors.New("set_deployment_image is disabled in --read-only mode"))
		}
		var args struct {
			Context   string `json:"context"`
			Namespace string `json:"namespace"`
			Name      string `json:"name"`
			Container string `json:"container"`
			Image     string `json:"image"`
			DryRun    bool   `json:"dry_run"`
		}
		if err := decodeToolArgs(params.Arguments, &args); err != nil {
			return errorToolResult(err)
		}
		callCtx, cancel := context.WithTimeout(ctx, s.timeout)
		defer cancel()
		client, resolvedCtx, err := s.clients.ForContext(args.Context)
		if err != nil {
			return errorToolResult(err)
		}
		res, err := kube.SetDeploymentImage(callCtx, client, kube.SetDeploymentImageOptions{
			Namespace: args.Namespace,
			Name:      args.Name,
			Container: args.Container,
			Image:     args.Image,
			DryRun:    args.DryRun,
		})
		if err != nil {
			return errorToolResult(err)
		}
		return jsonToolResult(map[string]any{
			"context": resolvedCtx,
			"result":  res,
		})

	default:
		return errorToolResult(fmt.Errorf("unknown tool %q", params.Name))
	}
}

func decodeToolArgs(raw json.RawMessage, dst any) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}

func jsonToolResult(payload any) callToolResult {
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return errorToolResult(fmt.Errorf("encode tool output: %w", err))
	}
	return callToolResult{
		Content: []textContent{{Type: "text", Text: string(b)}},
	}
}

func errorToolResult(err error) callToolResult {
	return callToolResult{
		IsError: true,
		Content: []textContent{{Type: "text", Text: err.Error()}},
	}
}
