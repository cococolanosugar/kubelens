package kube

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/remotecommand"
)

// ExecCommand runs a non-interactive command inside a container over SPDY exec.
func (c *Connection) ExecCommand(ctx context.Context, o ExecOptions, stdin io.Reader, stdout, stderr io.Writer) error {
	if c.rest == nil {
		return fmt.Errorf("exec into %s/%s: the connection has no configuration", o.Namespace, o.Pod)
	}
	if !validKubeName(o.Namespace) || !validKubeName(o.Pod) {
		return fmt.Errorf("invalid pod reference %s/%s", o.Namespace, o.Pod)
	}
	if o.Container != "" && !validKubeName(o.Container) {
		return fmt.Errorf("invalid container name %q", o.Container)
	}
	req := c.client.CoreV1().RESTClient().Post().
		Resource("pods").Name(o.Pod).Namespace(o.Namespace).SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: o.Container,
			Command:   o.Command,
			Stdin:     stdin != nil,
			Stdout:    stdout != nil,
			Stderr:    stderr != nil,
			TTY:       false,
		}, scheme.ParameterCodec)
	exec, err := remotecommand.NewSPDYExecutor(c.rest, "POST", req.URL())
	if err != nil {
		return fmt.Errorf("exec %s/%s [%s]: %w", o.Namespace, o.Pod, o.Container, err)
	}
	return exec.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdin:  stdin,
		Stdout: stdout,
		Stderr: stderr,
		Tty:    false,
	})
}

func validKubeName(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '.') {
			return false
		}
	}
	return true
}

// BuildSingleFileTar encodes a single file as a tar archive in memory.
func BuildSingleFileTar(fileName string, content []byte) ([]byte, error) {
	base := path.Base(strings.TrimSpace(fileName))
	if base == "" || base == "." || base == "/" {
		return nil, errors.New("invalid file name for tar")
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{
		Name: base,
		Mode: 0o644,
		Size: int64(len(content)),
	}); err != nil {
		return nil, err
	}
	if _, err := tw.Write(content); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ExtractSingleFileTar reads the first regular file payload from a tar archive.
func ExtractSingleFileTar(r io.Reader) ([]byte, string, error) {
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, "", errors.New("tar archive contained no regular file")
		}
		if err != nil {
			return nil, "", err
		}
		if hdr.Typeflag == tar.TypeReg || hdr.Typeflag == tar.TypeRegA {
			data, err := io.ReadAll(tr)
			if err != nil {
				return nil, "", err
			}
			return data, path.Base(hdr.Name), nil
		}
	}
}

// DownloadPodFile copies a single regular file out of a container using tar over SPDY exec.
func (c *Connection) DownloadPodFile(ctx context.Context, namespace, pod, container, remotePath string) ([]byte, string, error) {
	clean := path.Clean(strings.ReplaceAll(strings.TrimSpace(remotePath), "\\", "/"))
	if clean == "" || clean == "." || clean == "/" {
		return nil, "", errors.New("remote file path is required")
	}
	dir, base := path.Dir(clean), path.Base(clean)
	var stdout, stderr bytes.Buffer
	err := c.ExecCommand(ctx, ExecOptions{
		Namespace: namespace,
		Pod:       pod,
		Container: container,
		Command:   []string{"tar", "cf", "-", "-C", dir, base},
	}, nil, &stdout, &stderr)
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, "", fmt.Errorf("copy from %s/%s: %s (%w)", namespace, pod, msg, err)
		}
		return nil, "", fmt.Errorf("copy from %s/%s: %w", namespace, pod, err)
	}
	return ExtractSingleFileTar(&stdout)
}

// UploadPodFile copies a local file into remoteDir inside a container using tar over SPDY exec.
func (c *Connection) UploadPodFile(ctx context.Context, namespace, pod, container, remoteDir, fileName string, content []byte) error {
	cleanDir := path.Clean(strings.ReplaceAll(strings.TrimSpace(remoteDir), "\\", "/"))
	if cleanDir == "" || cleanDir == "." {
		cleanDir = "/"
	}
	archive, err := BuildSingleFileTar(fileName, content)
	if err != nil {
		return err
	}
	var stdout, stderr bytes.Buffer
	err = c.ExecCommand(ctx, ExecOptions{
		Namespace: namespace,
		Pod:       pod,
		Container: container,
		Command:   []string{"tar", "xf", "-", "-C", cleanDir},
	}, bytes.NewReader(archive), &stdout, &stderr)
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("copy to %s/%s: %s (%w)", namespace, pod, msg, err)
		}
		return fmt.Errorf("copy to %s/%s: %w", namespace, pod, err)
	}
	return nil
}
