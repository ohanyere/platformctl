package main

import (
	"fmt"

	"github.com/ohanyere/platformctl/internal/output"
	"github.com/spf13/cobra"
	m "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func terminalFailure(p string) bool { return p == "Failed" || p == "Rejected" || p == "Denied" }

func (o *options) status(c *cobra.Command, _ []string) error {
	if o.dry || o.wait {
		return fmt.Errorf("omit --dry-run and --wait for status")
	}
	if err := o.identity(); err != nil {
		return err
	}
	client, ns, err := o.connect(c.Context(), o.cluster, o.Namespace)
	if err != nil {
		return fmt.Errorf("cannot configure Kubernetes client. Check kubeconfig and --context")
	}
	var items []u.Unstructured
	for _, kind := range []string{"DatabaseRequest", "SecretRotation", "PreviewEnvironment", "AccessRequest"} {
		r, _, err := client.Resolve(c.Context(), kind, ns)
		if err != nil {
			return err
		}
		list, err := r.List(c.Context(), m.ListOptions{})
		if err != nil {
			return requestError(err, kind, "")
		}
		for i := range list.Items {
			obj := &list.Items[i]
			typ, id := output.Owner(obj)
			if typ == o.owner && id == o.id {
				items = append(items, *obj)
			}
		}
	}
	return output.Resources(c.OutOrStdout(), o.format, true, items)
}
