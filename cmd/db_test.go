package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/user"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/ohanyere/platformctl/internal/kube"
	api "k8s.io/apimachinery/pkg/api/errors"
	m "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic/fake"
	kt "k8s.io/client-go/testing"
)

func fixture() (options, *fake.FakeDynamicClient) {
	f := fake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{kube.Version().WithResource("databaserequests"): "DatabaseRequestList"})
	return options{Namespace: "dev", Team: "pay", connect: func(_ context.Context, _, ns string) (*kube.Client, string, error) { return testClient(f), ns, nil }}, f
}
func invoke(t *testing.T, o options, args string, want int) (string, string) {
	t.Helper()
	var out, diag bytes.Buffer
	code := run(t.Context(), o, strings.Fields("db "+args), &out, &diag)
	if strings.Contains(out.String()+diag.String(), "private-fixture") {
		t.Fatal("credential leaked")
	}
	if code != want {
		t.Fatalf("%s got %d want %d: %s", args, code, want, diag.String())
	}
	return out.String(), diag.String()
}
func TestGolden(t *testing.T) {
	for _, format := range []string{"json", "yaml", "table"} {
		o, f := fixture()
		f.PrependReactor("create", "*", func(a kt.Action) (bool, runtime.Object, error) {
			obj := a.(kt.CreateAction).GetObject().(*u.Unstructured)
			obj.SetAnnotations(map[string]string{"password": "private-fixture"})
			obj.Object["status"] = map[string]any{"message": "private-fixture"}
			return false, nil, nil
		})
		for _, args := range []string{"create orders --owner-type agent --owner-id bot", "status orders", "list", "delete orders"} {
			got, _ := invoke(t, o, args+" -o "+format, 0)
			path := "testdata/" + strings.Fields(args)[0] + "." + format
			if os.Getenv("UPDATE_GOLDEN") == "1" {
				if err := os.WriteFile(path, []byte(got), 0600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := fs.ReadFile(os.DirFS("."), path)
			if err != nil || got != string(want) {
				t.Fatalf("%s %v\n%s", path, err, got)
			}
		}
		_, msg := invoke(t, o, "status orders", 2)
		if !strings.Contains(msg, "db list") {
			t.Fatal(msg)
		}
	}
}
func TestOffline(t *testing.T) {
	o, f := fixture()
	o.connect = nil
	got, _ := invoke(t, o, "create orders --dry-run --owner-id dev", 0)
	if len(f.Actions()) != 0 || !strings.Contains(got, "type: human") {
		t.Fatal(got)
	}
	invoke(t, o, "delete orders --dry-run", 1)
	invoke(t, o, "create orders --owner-type agent", 1)
	invoke(t, o, "list -o bad", 1)
	o.connect = func(context.Context, string, string) (*kube.Client, string, error) {
		return nil, "", errors.New("private-fixture")
	}
	invoke(t, o, "list", 1)
}
func TestWait(t *testing.T) {
	for phase, code := range map[string]int{"Ready": 0, "Failed": 4, "Pending": 3} {
		synctest.Test(t, func(t *testing.T) {
			o, f := fixture()
			count := 0
			f.PrependReactor("get", "*", func(_ kt.Action) (bool, runtime.Object, error) {
				count++
				obj := o.request("orders")
				p := "Pending"
				if count > 1 {
					p = phase
				}
				obj.Object["status"] = map[string]any{"phase": p}
				return true, &obj, nil
			})
			_, msg := invoke(t, o, "create orders --wait --timeout 4s --owner-id dev", code)
			if strings.Count(msg, "Pending") != 1 || !strings.Contains(msg, phase) || code == 3 && !strings.Contains(msg, "db status orders") {
				t.Fatal(msg)
			}
			for _, a := range f.Actions() {
				if a.GetVerb() == "delete" {
					t.Fatal("deleted")
				}
			}
		})
	}
}

func TestConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PLATFORMCTL_TEAM", "override")
	t.Setenv("PLATFORMCTL_NAMESPACE", "dev")
	dir := home + "/.config/platformctl"
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := dir + "/config.yaml"
	if err := os.WriteFile(path, []byte("team: base\nidpEndpoint: https://example.invalid\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o, err := load()
	if err != nil || o.Team != "override" || o.Endpoint != "https://example.invalid" {
		t.Fatal("config precedence", err)
	}
	got, _ := invoke(t, o, "create orders --dry-run --team flag --owner-id tester --namespace sandbox", 0)
	if !strings.Contains(got, "team: flag") || !strings.Contains(got, "namespace: sandbox") {
		t.Fatal(got)
	}
	for _, invalid := range []string{"team: [", "namespce: dev", "team: pay\n---\nteam: other"} {
		if err := os.WriteFile(path, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := load(); err == nil {
			t.Fatal("accepted invalid yaml")
		}
	}
}

func TestRequestFailures(t *testing.T) {
	o, f := fixture()
	invoke(t, o, "unknown", 1)
	invoke(t, o, "create bad_name", 1)
	invoke(t, o, "create orders --timeout 0s", 1)
	if len(f.Actions()) != 0 {
		t.Fatal("invalid commands contacted cluster")
	}
	invoke(t, o, "create orders --owner-id tester", 0)
	_, msg := invoke(t, o, "create orders --owner-id tester", 1)
	if !strings.Contains(msg, "db status orders") {
		t.Fatal(msg)
	}
	f.PrependReactor("get", "*", func(kt.Action) (bool, runtime.Object, error) {
		obj := o.request("orders")
		obj.Object["status"] = map[string]any{"phase": "Failed", "message": "private-fixture"}
		return true, &obj, nil
	})
	got, _ := invoke(t, o, "status orders -o json", 4)
	if !strings.Contains(got, "Failed") {
		t.Fatal(got)
	}
	f.PrependReactor("list", "*", func(kt.Action) (bool, runtime.Object, error) { return true, nil, errors.New("private-fixture") })
	_, msg = invoke(t, o, "list", 1)
	if !strings.Contains(msg, "--context") {
		t.Fatal(msg)
	}
}

func testClient(f *fake.FakeDynamicClient) *kube.Client {
	return &kube.Client{Dynamic: f, Discover: func(context.Context) ([]m.APIResource, error) {
		return []m.APIResource{
			{Kind: "DatabaseRequest", Name: "databaserequests", Namespaced: true},
			{Kind: "SecretRotation", Name: "secretrotations", Namespaced: true},
			{Kind: "PreviewEnvironment", Name: "previewenvironments"},
			{Kind: "AccessRequest", Name: "accessrequests", Namespaced: true},
		}, nil
	}}
}

func TestInterruptedWait(t *testing.T) {
	gr := kube.Version().WithResource("databaserequests").GroupResource()
	for _, tc := range []struct {
		name string
		err  error
		code int
		hint string
	}{
		{"cancel", context.Canceled, 0, ""},
		{"forbidden", api.NewForbidden(gr, "orders", errors.New("private-fixture")), 1, "permissions"},
		{"vanished", api.NewNotFound(gr, "orders"), 2, "db list"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				o, f := fixture()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				f.PrependReactor("get", "databaserequests", func(kt.Action) (bool, runtime.Object, error) {
					if errors.Is(tc.err, context.Canceled) {
						cancel()
					}
					return true, nil, tc.err
				})
				var out, diag bytes.Buffer
				code := run(ctx, o, strings.Fields("db create orders --owner-id tester --wait --timeout 1m"), &out, &diag)
				if code != tc.code || out.Len() != 0 || !strings.Contains(diag.String(), tc.hint) || strings.Contains(diag.String(), "private-fixture") || strings.Contains(diag.String(), "Timed out") {
					t.Fatalf("unexpected exit %d or unsafe diagnostic", code)
				}
				actions := f.Actions()
				if len(actions) != 2 || actions[0].GetVerb() != "create" || actions[1].GetVerb() != "get" {
					t.Fatal("expected one create and one poll without retry or cleanup")
				}
			})
		})
	}
}

func TestTimeoutRetainsRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o, f := fixture()
		_, msg := invoke(t, o, "create orders --owner-id tester --wait --context staging --timeout 500ms", 3)
		if !strings.Contains(msg, `db status orders --namespace dev --context "staging"`) {
			t.Fatal("missing recovery command")
		}
		if _, err := f.Tracker().Get(kube.Version().WithResource("databaserequests"), "dev", "orders"); err != nil {
			t.Fatal(err)
		}
	})
}

func TestRecoveryContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o, _ := fixture()
		o.cluster = "team-$USER"
		_, msg := invoke(t, o, "create orders --owner-id tester --wait --timeout 1ms", 3)
		if !strings.Contains(msg, `--context "team-\$USER"`) {
			t.Fatal(msg)
		}
	})
}

func TestDefaultHumanOwner(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Fatal("cannot determine current user")
	}
	o, f := fixture()
	raw, _ := invoke(t, o, "create orders --dry-run -o json", 0)
	var obj u.Unstructured
	if err := obj.UnmarshalJSON([]byte(raw)); err != nil {
		t.Fatal("invalid preview")
	}
	id, _, _ := u.NestedString(obj.Object, "spec", "owner", "id")
	typ, _, _ := u.NestedString(obj.Object, "spec", "owner", "type")
	if id != me.Username || typ != "human" || len(f.Actions()) != 0 {
		t.Fatal("incorrect default owner or unexpected API call")
	}
}
