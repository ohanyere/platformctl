// Package kube discovers and connects to platform resources.
package kube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	m "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// Version returns the supported platform API group and version.
func Version() schema.GroupVersion {
	return schema.GroupVersion{Group: "platform.ohanyere.cv", Version: "v1alpha1"}
}

// MissingAPI identifies an absent API group version or resource kind.
type MissingAPI struct{ Resource string }

func (e MissingAPI) Error() string {
	return e.Resource + " unavailable. Check the installed platform CRDs"
}

// Client caches discovery results for a command invocation.
type Client struct {
	Dynamic   dynamic.Interface
	Discover  func(context.Context) ([]m.APIResource, error)
	resources []m.APIResource
}

// Resolve uses the API server's advertised collection and scope for this invocation.
func (c *Client) Resolve(ctx context.Context, kind, ns string) (dynamic.ResourceInterface, string, error) {
	if c.resources == nil {
		entries, err := c.Discover(ctx)
		var missing MissingAPI
		if errors.As(err, &missing) {
			return nil, "", missing
		}
		if err != nil {
			return nil, "", errors.New("cannot discover platform APIs. Check cluster connectivity, --context and CRD installation")
		}
		c.resources = entries
	}
	for _, entry := range c.resources {
		if entry.Kind != kind || strings.Contains(entry.Name, "/") || len(validation.IsDNS1123Label(entry.Name)) != 0 {
			continue
		}
		if kind == "DatabaseRequest" && !entry.Namespaced || kind == "PreviewEnvironment" && entry.Namespaced {
			return nil, "", fmt.Errorf("unexpected %s scope. Check the installed CRD", kind)
		}
		r := c.Dynamic.Resource(Version().WithResource(entry.Name))
		if entry.Namespaced {
			return r.Namespace(ns), ns, nil
		}
		return r, "", nil
	}
	return nil, "", MissingAPI{Resource: kind}
}

// Connect loads the specified kubeconfig context and resolves its namespace.
func Connect(ctx context.Context, name, ns string) (*Client, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	loader := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(clientcmd.NewDefaultClientConfigLoadingRules(), &clientcmd.ConfigOverrides{CurrentContext: name})
	cfg, err := loader.ClientConfig()
	if err != nil {
		return nil, "", err
	}
	if ns == "" {
		ns, _, err = loader.Namespace()
		if err != nil {
			return nil, "", err
		}
	}
	if len(validation.IsDNS1123Label(ns)) > 0 {
		return nil, "", errors.New("invalid context namespace")
	}
	return newClient(cfg, ns)
}

func newClient(cfg *rest.Config, ns string) (*Client, string, error) {
	cfg.Timeout = 30 * time.Second
	cfg.WarningHandler = rest.NoWarnings{}
	transport, err := rest.HTTPClientFor(cfg)
	if err != nil {
		return nil, "", err
	}
	c, err := dynamic.NewForConfigAndClient(cfg, transport)
	if err != nil {
		return nil, "", err
	}
	base, _, err := rest.DefaultServerUrlFor(cfg)
	if err != nil {
		return nil, "", err
	}
	endpoint := base.JoinPath("apis", "platform.ohanyere.cv", "v1alpha1")
	return &Client{Dynamic: c, Discover: func(ctx context.Context) (resources []m.APIResource, err error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		resp, err := transport.Do(req)
		if err != nil {
			return nil, err
		}
		defer func() { err = errors.Join(err, resp.Body.Close()) }()
		if resp.StatusCode == http.StatusNotFound {
			return nil, MissingAPI{Resource: Version().String()}
		}
		var list m.APIResourceList
		if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&list) != nil || list.GroupVersion != Version().String() {
			return nil, errors.New("invalid discovery response")
		}
		return list.APIResources, nil
	}}, ns, nil
}
