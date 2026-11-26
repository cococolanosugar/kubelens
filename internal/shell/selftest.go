package shell

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/terminal"

	"github.com/xushc/kubelens/internal/kube"
)

// SelfTest answers one question about a build without opening its window, so an
// installed copy can be asked what only the place it was installed in can
// answer: that the graphics library the terminal needs sits beside the
// executable, and that the cluster is reachable for a program in a container.
//
// main runs one when KUBELENS_SELFTEST names it, and writes the answer to
// KUBELENS_SELFTEST_OUT (a GUI build has nowhere to print to) or to stdout.
func SelfTest(mode string) error {
	switch mode {
	case "ghostty":
		return selfTestGhostty()
	case "exec":
		return selfTestExec()
	case "version":
		return selfTestVersion()
	case "update":
		return selfTestUpdate()
	}
	return fmt.Errorf("KUBELENS_SELFTEST=%s is not a check: ghostty, exec, version or update", mode)
}

// selfTestGhostty loads libghostty-vt the way the dock's terminal loads it, and
// names the file it came from: a copy without the library fails here rather
// than the first time someone opens a terminal.
func selfTestGhostty() error {
	if err := terminal.Load(); err != nil {
		return fmt.Errorf("libghostty-vt: %w", err)
	}
	path, err := terminal.LibraryPath()
	if err != nil {
		return fmt.Errorf("libghostty-vt: %w", err)
	}
	fmt.Printf("ghostty ok: %s\n", path)
	return nil
}

// selfTestExec runs a program in a container over SPDY, as the terminal does:
// the cluster answers, the container has a shell, and its output comes back.
func selfTestExec() error {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	_, current, err := kube.LoadContexts()
	if err != nil {
		return fmt.Errorf("kubeconfig: %w", err)
	}
	conn, err := kube.Connect(ctx, current)
	if err != nil {
		return fmt.Errorf("connecting to %s: %w", current, err)
	}
	defer conn.Close()
	namespace := envOr("KUBELENS_SELFTEST_NAMESPACE", "kubelens-test")
	pod := envOr("KUBELENS_SELFTEST_POD", "talker")
	container := envOr("KUBELENS_SELFTEST_CONTAINER", "app")
	session, err := conn.Exec(ctx, kube.ExecOptions{
		Namespace: namespace,
		Pod:       pod,
		Container: container,
		Command:   []string{"sh"},
	})
	if err != nil {
		return err
	}
	defer session.Close()
	if err := session.Resize(80, 24); err != nil {
		return fmt.Errorf("telling the cluster the screen size: %w", err)
	}
	if _, err := session.Write([]byte("echo kubelens-selftest\n")); err != nil {
		return fmt.Errorf("typing into %s/%s: %w", namespace, pod, err)
	}
	// The shell echoes what was typed and then prints it again: an answer is
	// both, which is how a terminal that only echoes is told from one that ran
	// the program.
	var got strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := session.Read(buf)
		if n > 0 {
			got.Write(buf[:n])
			if strings.Count(got.String(), "kubelens-selftest") >= 2 {
				fmt.Printf("exec ok: %s/%s [%s]\n", namespace, pod, container)
				return nil
			}
		}
		if err != nil {
			return fmt.Errorf("exec into %s/%s [%s]: %w (read %q)", namespace, pod, container, err, got.String())
		}
	}
}

// envOr is the environment, or what the check uses when it says nothing.
func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
