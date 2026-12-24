package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/ohanyere/platformctl/internal/kube"
	"github.com/ohanyere/platformctl/internal/output"
	"gopkg.in/yaml.v3"
	m "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic/fake"
	kt "k8s.io/client-go/testing"
)

func TestPlatform(t *testing.T) {
	for _, format := range []string{"table", "json", "yaml"} {
		var o options
		b, err := os.ReadFile("testdata/fields.yaml")
		if err != nil || yaml.Unmarshal(b, &o) != nil {
			t.Fatal("invalid fixture")
		}
		kinds := map[schema.GroupVersionResource]string{}
		for _, kind := range []string{"DatabaseRequest", "SecretRotation", "PreviewEnvironment", "AccessRequest"} {
			kinds[schema.GroupVersionResource{Group: "platform.ohanyere.cv", Version: "v1alpha1", Resource: strings.ToLower(kind) + "s"}] = kind + "List"
		}
		f := fake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), kinds)
		o.Namespace = "dev"
		o.connect = func(context.Context, string, string) (*kube.Client, string, error) { return testClient(f), "dev", nil }
		var log bytes.Buffer
		call := func(args string) string {
			t.Helper()
			var out, diag bytes.Buffer
			code := run(t.Context(), o, strings.Fields(args+" --owner-id tester -o "+format), &out, &diag)
			if code != 0 || strings.Contains(out.String()+diag.String(), "private-fixture") {
				t.Fatalf("%s exit %d %s", args, code, diag.String())
			}
			fmt.Fprintln(&log, args)
			log.Write(out.Bytes())
			return out.String()
		}
		for _, cmd := range []string{"new service orders", "env create --repo org/app --image app:v1 --pr 2 --db", "access request --target ns/dev --role view --reason debug --for 2h", "secret rotate orders"} {
			call(cmd + " --dry-run")
		}
		if len(f.Actions()) != 0 {
			t.Fatal("dry-run contacted API")
		}
		o.Endpoint, _ = generatorFixture(t)
		call("new service orders")
		call("secret rotate orders")
		call("secret status orders")
		for _, kind := range []string{"PreviewEnvironment", "AccessRequest", "DatabaseRequest"} {
			for _, id := range []string{"tester", "private-fixture"} {
				obj := &u.Unstructured{}
				obj.SetKind(kind)
				obj.SetAPIVersion("platform.ohanyere.cv/v1alpha1")
				obj.SetName("orders-" + id)
				if kind != "PreviewEnvironment" {
					obj.SetNamespace("dev")
				}
				obj.SetLabels(map[string]string{"platform.ohanyere.cv/owner-type": "human", "platform.ohanyere.cv/owner-id": id})
				obj.Object["status"] = map[string]any{"phase": "Ready", "message": "private-fixture"}
				if err := f.Tracker().Add(obj); err != nil {
					t.Fatal(err)
				}
			}
		}
		// A matching ID on an agent must not expose it to the human owner.
		agent := o.request("agent-only")
		agent.SetKind("DatabaseRequest")
		agent.Object["spec"].(map[string]any)["owner"] = map[string]any{"type": "agent", "id": "tester"}
		agent.SetLabels(map[string]string{"platform.ohanyere.cv/owner-type": "human", "platform.ohanyere.cv/owner-id": "tester"})
		if err := f.Tracker().Add(&agent); err != nil {
			t.Fatal(err)
		}
		got := call("status")
		if strings.Contains(got, "agent-only") {
			t.Fatal("labels overrode explicit owner")
		}
		var scoped bytes.Buffer
		if run(t.Context(), o, strings.Fields("status --owner-type agent --owner-id tester"), &scoped, &scoped) != 0 || !strings.Contains(scoped.String(), "agent-only") || strings.Contains(scoped.String(), "orders") {
			t.Fatal("owner type was ignored")
		}
		if strings.Count(got, "orders") != 4 {
			t.Fatal(got)
		}
		for _, verb := range []string{"approve", "revoke", "reject"} {
			call("access " + verb + " orders-tester")
			updated, err := f.Tracker().Get(schema.GroupVersionResource{Group: "platform.ohanyere.cv", Version: "v1alpha1", Resource: "accessrequests"}, "dev", "orders-tester")
			if err != nil || output.Field(updated.(*u.Unstructured), "spec", "decision") != o.Fields["AccessRequest"][verb] {
				t.Fatalf("incorrect decision %s", verb)
			}
		}
		call("env delete orders-tester")
		if err := f.Tracker().Delete(schema.GroupVersionResource{Group: "platform.ohanyere.cv", Version: "v1alpha1", Resource: "previewenvironments"}, "", "orders-private-fixture"); err != nil {
			t.Fatal(err)
		}
		call("env list")
		call("env create --repo org/app --image app:v1 --pr 2 --db")
		call("access request --target ns/dev --role view --reason debug --for 2h")
		if err := f.Tracker().Delete(schema.GroupVersionResource{Group: "platform.ohanyere.cv", Version: "v1alpha1", Resource: "accessrequests"}, "dev", "orders-private-fixture"); err != nil {
			t.Fatal(err)
		}
		call("access list")
		path := "testdata/platform." + format + ".golden"
		if os.Getenv("UPDATE_GOLDEN") == "1" {
			if err := os.WriteFile(path, log.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
		}
		want, err := fs.ReadFile(os.DirFS("."), path)
		if err != nil || string(want) != log.String() {
			t.Fatal(path, err)
		}
	}
}

func TestCompletion(t *testing.T) {
	for _, shell := range []string{"bash", "zsh"} {
		var out bytes.Buffer
		if run(t.Context(), options{}, []string{"completion", shell}, &out, &out) != 0 || !strings.Contains(out.String(), "platformctl") {
			t.Fatal(shell)
		}
	}
}

func TestMissingMappings(t *testing.T) {
	for _, args := range []string{"env create --repo org/app --image app:v1 --pr 2", "access request --target ns/dev --role view --reason debug --for 2h", "secret rotate orders"} {
		var diag bytes.Buffer
		if run(t.Context(), options{}, strings.Fields(args+" --owner-id tester"), &diag, &diag) != 1 || !strings.Contains(diag.String(), "configure fields") {
			t.Fatal(diag.String())
		}
	}
}

func TestRequestWait(t *testing.T) {
	for _, tc := range []struct {
		args, kind, ns, phase string
		code                  int
	}{
		{"secret rotate orders", "SecretRotation", "dev", "Ready", 0},
		{"env create --repo org/app --pr 3 --image app:v1", "PreviewEnvironment", "", "Failed", 4},
		{"access request --target ns/dev --role view --reason debug --for 2h", "AccessRequest", "dev", "Rejected", 4},
		{"secret rotate orders", "SecretRotation", "dev", "Pending", 3},
	} {
		synctest.Test(t, func(t *testing.T) {
			o, f := fixture()
			b, err := os.ReadFile("testdata/fields.yaml")
			if err != nil || yaml.Unmarshal(b, &o) != nil {
				t.Fatal("invalid fixture")
			}
			var obj *u.Unstructured
			f.PrependReactor("create", "*", func(a kt.Action) (bool, runtime.Object, error) {
				obj = a.(kt.CreateAction).GetObject().(*u.Unstructured).DeepCopy()
				if obj.GetKind() != tc.kind || a.GetNamespace() != tc.ns || obj.GetNamespace() != tc.ns {
					t.Fatal("wrong resource scope")
				}
				if obj.GetName() == "" {
					obj.SetName(obj.GetGenerateName() + "abc")
				}
				obj.Object["status"] = map[string]any{"phase": "Pending"}
				return true, obj.DeepCopy(), nil
			})
			f.PrependReactor("get", "*", func(a kt.Action) (bool, runtime.Object, error) {
				if a.(kt.GetAction).GetName() != obj.GetName() {
					t.Fatal("wrong request")
				}
				obj.Object["status"] = map[string]any{"phase": tc.phase, "message": "private-fixture"}
				return true, obj.DeepCopy(), nil
			})
			var out, diag bytes.Buffer
			code := run(t.Context(), o, strings.Fields(tc.args+" --wait --timeout 3s --owner-id tester"), &out, &diag)
			if code != tc.code || strings.Contains(out.String()+diag.String(), "private-fixture") || strings.Count(diag.String(), "Pending") != 1 {
				t.Fatalf("exit %d %s", code, diag.String())
			}
			if code == 3 {
				if !strings.Contains(diag.String(), "secret status orders --namespace dev") {
					t.Fatal(diag.String())
				}
			} else if !strings.Contains(out.String(), tc.kind) || !strings.Contains(out.String(), tc.phase) {
				t.Fatal(out.String())
			}
		})
	}
}

func generatorFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "generator")
	file := filepath.Join(dir, "arguments")
	t.Setenv("ARGUMENTS", file)
	script := `#!/bin/sh
echo private-fixture >&2
printf '%s\n' "$@" > "$ARGUMENTS"
test "$1" = orders
`
	if err := os.WriteFile(path, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	return path, file
}

func TestGenerator(t *testing.T) {
	path, file := generatorFixture(t)
	for _, tc := range []struct {
		args string
		code int
	}{{"orders --dry-run", 0}, {"orders", 0}, {"broken", 1}} {
		var out bytes.Buffer
		code := run(t.Context(), options{Endpoint: path}, strings.Fields("new service "+tc.args+" --owner pay --owner-id tester"), &out, &out)
		if code != tc.code || strings.Contains(out.String(), "private-fixture") {
			t.Fatalf("generator exit %d", code)
		}
		b, err := os.ReadFile(file)
		if strings.Contains(tc.args, "dry-run") {
			if !os.IsNotExist(err) {
				t.Fatal("dry run launched generator")
			}
		} else if err != nil || string(b) != tc.args+"\n--template\ngo-http\n--owner\npay\n" {
			t.Fatal("invalid generator arguments")
		}
	}
}

// TestCreateContracts compares each offline preview to the actual client action.
// The later controllers' spec field names come only from the test fixture.
func TestCreateContracts(t *testing.T) {
	for _, tc := range []struct{ kind, plural, namespace, args string }{
		{"DatabaseRequest", "databaserequests", "dev", "db create orders --team pay"},
		{"SecretRotation", "secretrotations", "dev", "secret rotate orders"},
		{"PreviewEnvironment", "previewenvironments", "", "env create --repo org/app --pr 42 --image app:v1 --db"},
		{"AccessRequest", "accessrequests", "dev", "access request --target ns/dev --role view --reason debug --for 2h"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			o, f := fixture()
			b, err := os.ReadFile("testdata/fields.yaml")
			if err != nil || yaml.Unmarshal(b, &o) != nil {
				t.Fatal("invalid field fixture")
			}
			args := strings.Fields(tc.args + " --owner-type agent --owner-id deployer -o json")
			var preview, diag, live bytes.Buffer
			if run(t.Context(), o, append(args, "--dry-run"), &preview, &diag) != 0 || len(f.Actions()) != 0 {
				t.Fatal("offline preview failed", diag.String())
			}
			if run(t.Context(), o, args, &live, &diag) != 0 || len(f.Actions()) != 1 {
				t.Fatal("expected exactly one API call", diag.String())
			}
			a, ok := f.Actions()[0].(kt.CreateAction)
			want := schema.GroupVersionResource{Group: "platform.ohanyere.cv", Version: "v1alpha1", Resource: tc.plural}
			if !ok || a.GetVerb() != "create" || a.GetResource() != want || a.GetNamespace() != tc.namespace {
				t.Fatal("unexpected API action")
			}
			obj := a.GetObject().(*u.Unstructured)
			typ, id := output.Owner(obj)
			if obj.GetKind() != tc.kind || obj.GetAPIVersion() != want.GroupVersion().String() || obj.GetNamespace() != tc.namespace || typ != "agent" || id != "deployer" {
				t.Fatal("incorrect request identity or scope")
			}
			wire, err := json.Marshal(obj.Object)
			var compact bytes.Buffer
			if err != nil || json.Compact(&compact, preview.Bytes()) != nil || !bytes.Equal(compact.Bytes(), wire) {
				t.Fatal("dry-run differs from submitted object")
			}
		})
	}
}

func TestDiscoveredScope(t *testing.T) {
	o, f := fixture()
	client := testClient(f)
	client.Discover = func(context.Context) ([]m.APIResource, error) {
		return []m.APIResource{
			{Kind: "SecretRotation", Name: "rotations/status", Namespaced: true},
			{Kind: "SecretRotation", Name: "rotations"},
			{Kind: "PreviewEnvironment", Name: "previews", Namespaced: true},
		}, nil
	}
	o.connect = func(context.Context, string, string) (*kube.Client, string, error) { return client, "dev", nil }
	var diag bytes.Buffer
	if run(t.Context(), o, []string{"secret", "status", "orders"}, &diag, &diag) != 2 {
		t.Fatal(diag.String())
	}
	actions := f.Actions()
	if len(actions) != 1 || actions[0].GetResource().Resource != "rotations" || actions[0].GetNamespace() != "" {
		t.Fatal("did not use advertised collection and scope")
	}
	if run(t.Context(), o, []string{"env", "list"}, &diag, &diag) != 1 || len(f.Actions()) != 1 {
		t.Fatal("accepted namespaced preview CRD")
	}
}

func TestScopeMismatch(t *testing.T) {
	o, f := fixture()
	o.Fields = map[string]map[string]string{"SecretRotation": {"scope": "Cluster", "secret": "secretName"}}
	var diag bytes.Buffer
	code := run(t.Context(), o, []string{"secret", "rotate", "orders", "--owner-id", "tester"}, &diag, &diag)
	if code != 1 || len(f.Actions()) != 0 || !strings.Contains(diag.String(), "scope differs") {
		t.Fatal("scope mismatch allowed", diag.String())
	}
}

func TestUnsafeMappings(t *testing.T) {
	for _, tc := range []struct {
		kind, args string
		mapping    map[string]string
	}{
		{"AccessRequest", "access approve orders", map[string]string{"role": "role", "decision": "role", "approve": "yes"}},
		{"AccessRequest", "access reject orders", map[string]string{"decision": "decision", "approve": "yes", "reject": "yes"}},
		{"PreviewEnvironment", "env create --repo org/app --pr 1 --image app:v1 --dry-run", map[string]string{"scope": "Namespaced", "repo": "repo", "pr": "pr", "image": "image", "ttl": "ttl", "db": "db"}},
	} {
		o, f := fixture()
		o.Fields = map[string]map[string]string{tc.kind: tc.mapping}
		var diag bytes.Buffer
		if code := run(t.Context(), o, strings.Fields(tc.args+" --owner-id tester"), &diag, &diag); code != 1 || !strings.Contains(diag.String(), "fields."+tc.kind) || len(f.Actions()) != 0 {
			t.Fatalf("unsafe mapping for %s: %s", tc.args, diag.String())
		}
	}
}

func TestMissingResourceKind(t *testing.T) {
	o, f := fixture()
	client := testClient(f)
	client.Discover = func(context.Context) ([]m.APIResource, error) {
		return []m.APIResource{{Kind: "PreviewEnvironment", Name: "previews"}}, nil
	}
	o.connect = func(context.Context, string, string) (*kube.Client, string, error) { return client, "dev", nil }
	for _, args := range []string{"db status orders", "secret status orders", "access list", "status --owner-id tester"} {
		var out, diag bytes.Buffer
		code := run(t.Context(), o, strings.Fields(args), &out, &diag)
		if code != 2 || out.Len() != 0 || !strings.Contains(diag.String(), "CRD") || len(f.Actions()) != 0 {
			t.Fatalf("%s: exit %d, %s", args, code, diag.String())
		}
	}
}

func TestRotationRedaction(t *testing.T) {
	o, f := fixture()
	f.PrependReactor("get", "secretrotations", func(_ kt.Action) (bool, runtime.Object, error) {
		obj := &u.Unstructured{Object: map[string]any{
			"kind": "SecretRotation", "apiVersion": "platform.ohanyere.cv/v1alpha1",
			"metadata": map[string]any{"name": "orders", "annotations": map[string]any{"token": "private-fixture"}},
			"data":     map[string]any{"password": "private-fixture"},
			"status":   map[string]any{"phase": "Ready", "message": "private-fixture"},
		}}
		return true, obj, nil
	})
	for _, format := range []string{"json", "yaml", "table"} {
		var buf bytes.Buffer
		code := run(t.Context(), o, []string{"secret", "status", "orders", "-o", format}, &buf, &buf)
		if code != 0 || strings.Contains(buf.String(), "private-fixture") || !strings.Contains(buf.String(), "Ready") {
			t.Fatalf("unsafe or incomplete %s output", format)
		}
	}
	for _, a := range f.Actions() {
		if a.GetResource().Resource != "secretrotations" {
			t.Fatal("unexpected resource access")
		}
	}
}
