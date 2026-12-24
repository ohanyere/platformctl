package kube

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	m "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
)

func TestContextNamespace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	const config = `apiVersion: v1
kind: Config
clusters:
- name: test
  cluster:
    server: https://example.invalid
contexts:
- name: first
  context:
    cluster: test
    namespace: alpha
- name: second
  context:
    cluster: test
    namespace: beta
current-context: first
`
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)
	for _, tc := range []struct{ context, override, want string }{{"", "", "alpha"}, {"second", "", "beta"}, {"second", "dev", "dev"}} {
		_, got, err := Connect(t.Context(), tc.context, tc.override)
		if err != nil || got != tc.want {
			t.Fatalf("%v got %q, %v", tc, got, err)
		}
	}
	if _, _, err := Connect(t.Context(), "missing", ""); err == nil {
		t.Fatal("accepted unknown context")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (fn roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestDynamicTransport(t *testing.T) {
	const base = "/proxy/apis/platform.ohanyere.cv/v1alpha1"
	calls := 0
	transport := roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.Host != "example.invalid" {
			t.Fatal("unexpected destination")
		}
		var body string
		switch r.URL.Path {
		case base:
			body = `{"groupVersion":"platform.ohanyere.cv/v1alpha1","resources":[{"name":"dbrequests","namespaced":true,"kind":"DatabaseRequest"},{"name":"previews","namespaced":false,"kind":"PreviewEnvironment"}]}`
		case base + "/namespaces/dev/dbrequests/orders":
			body = `{"apiVersion":"platform.ohanyere.cv/v1alpha1","kind":"DatabaseRequest","metadata":{"name":"orders","namespace":"dev"}}`
		case base + "/previews/demo":
			body = `{"apiVersion":"platform.ohanyere.cv/v1alpha1","kind":"PreviewEnvironment","metadata":{"name":"demo"}}`
		default:
			t.Fatalf("unexpected URL %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	client, _, err := newClient(&rest.Config{Host: "https://example.invalid/proxy", Transport: transport}, "dev")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ kind, name, ns string }{{"DatabaseRequest", "orders", "dev"}, {"PreviewEnvironment", "demo", ""}} {
		r, ns, err := client.Resolve(t.Context(), tc.kind, "dev")
		if err != nil || ns != tc.ns {
			t.Fatal("scope", ns, err)
		}
		obj, err := r.Get(t.Context(), tc.name, m.GetOptions{})
		if err != nil || obj.GetKind() != tc.kind || obj.GetNamespace() != ns || obj.GetName() != tc.name {
			t.Fatal("invalid API response", err)
		}
	}
	if calls != 3 {
		t.Fatalf("expected one discovery and two reads, got %d calls", calls)
	}
}

func TestDiscoveryErrors(t *testing.T) {
	for _, body := range []string{"", "private-fixture", `{"groupVersion":"other/v1","resources":[]}`} {
		transport := roundTrip(func(_ *http.Request) (*http.Response, error) {
			if body == "" {
				return nil, errors.New("private-fixture")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		client, _, err := newClient(&rest.Config{Host: "https://example.invalid", Transport: transport}, "dev")
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = client.Resolve(t.Context(), "DatabaseRequest", "dev")
		if err == nil || strings.Contains(err.Error(), "private-fixture") || !strings.Contains(err.Error(), "--context") {
			t.Fatal("unsafe or missing discovery diagnostic")
		}
	}
}

func TestMissingAPIGroup(t *testing.T) {
	transport := roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("private-fixture"))}, nil
	})
	client, _, err := newClient(&rest.Config{Host: "https://example.invalid", Transport: transport}, "dev")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = client.Resolve(t.Context(), "DatabaseRequest", "dev")
	var missing MissingAPI
	if !errors.As(err, &missing) || missing.Resource != Version().String() || strings.Contains(err.Error(), "private-fixture") {
		t.Fatal("missing API was misclassified")
	}
}
