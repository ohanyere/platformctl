//go:build integration

package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/ohanyere/platformctl/internal/kube"
	"github.com/ohanyere/platformctl/internal/output"
	api "k8s.io/apimachinery/pkg/api/errors"
	m "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func TestKind(t *testing.T) {
	if os.Getenv("KUBECONFIG") == "" || os.Getenv("PLATFORMCTL_TEST_CONTEXT") != "kind-platformctl-test" {
		t.Fatal("use isolated kind-platformctl-test with explicit KUBECONFIG")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	o := options{cluster: "kind-platformctl-test", Namespace: "default", Team: "pay", connect: kube.Connect}
	client, ns, err := kube.Connect(ctx, o.cluster, o.Namespace)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := client.Resolve(ctx, "DatabaseRequest", ns)
	if err != nil {
		t.Fatal(err)
	}
	for phase, code := range map[string]int{"Ready": 0, "Failed": 4} {
		name := "orders-" + strings.ToLower(phase)
		if _, err := r.Get(ctx, name, m.GetOptions{}); !api.IsNotFound(err) {
			t.Fatal("require fresh cluster")
		}
		result := make(chan int, 1)
		go func() {
			result <- run(ctx, o, []string{"db", "create", name, "--wait", "--timeout", "15s", "--owner-id", "tester"}, io.Discard, io.Discard)
		}()
		tick := time.NewTicker(100 * time.Millisecond)
		for {
			select {
			case got := <-result:
				t.Fatalf("early exit %d", got)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-tick.C:
			}
			_, err := r.Patch(ctx, name, types.MergePatchType, []byte(`{"status":{"phase":"`+phase+`"}}`), m.PatchOptions{}, "status")
			if api.IsNotFound(err) {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			break
		}
		tick.Stop()
		if got := <-result; got != code || ctx.Err() != nil {
			t.Fatalf("%s exit %d", phase, got)
		}
	}
}

// TestDemo uses a separate fresh cluster with the real provisioner running.
func TestDemo(t *testing.T) {
	if os.Getenv("KUBECONFIG") == "" || os.Getenv("PLATFORMCTL_CONTEXT") != "kind-platformctl-demo" {
		t.Fatal("set an isolated demo kubeconfig and context")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Minute)
	defer cancel()
	client, ns, err := kube.Connect(ctx, "kind-platformctl-demo", "default")
	if err != nil {
		t.Fatal("check the demo kubeconfig")
	}
	r, _, err := client.Resolve(ctx, "DatabaseRequest", ns)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Get(ctx, "orders", m.GetOptions{}); !api.IsNotFound(err) {
		t.Fatal("require fresh demo cluster")
	}
	cmd := exec.CommandContext(ctx, "sh", "scripts/demo.sh")
	cmd.Dir = ".."
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("demo failed (%v). Check controller readiness and field mappings", err)
	}
	for _, expected := range []string{"SecretRotation", "PreviewEnvironment", "ServiceGeneration", "AccessRequest", "DatabaseRequest", "orders", "Ready"} {
		if !strings.Contains(out.String(), expected) {
			t.Fatalf("demo omitted %s", expected)
		}
	}
	obj, err := r.Get(ctx, "orders", m.GetOptions{})
	if err != nil || output.Phase(obj) != "Ready" {
		t.Fatal("database did not reach Ready")
	}
}
