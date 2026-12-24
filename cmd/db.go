package main

import (
	"context"
	"fmt"
	"os/user"
	"strings"
	"time"

	"github.com/ohanyere/platformctl/internal/kube"
	"github.com/ohanyere/platformctl/internal/output"
	"github.com/spf13/cobra"
	api "k8s.io/apimachinery/pkg/api/errors"
	m "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/dynamic"
)

func database(o *options) *cobra.Command {
	db := &cobra.Command{Use: "db", Short: "Manage database requests", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error { return c.Help() }}
	for _, verb := range []string{"create", "list", "status", "delete"} {
		c := &cobra.Command{Use: verb + " NAME", Args: cobra.ExactArgs(1), RunE: o.execute}
		if verb == "list" {
			c.Use = verb
			c.Args = cobra.NoArgs
		}
		if verb == "create" {
			f := c.Flags()
			f.StringVar(&o.Team, "team", o.Team, "requesting team")
			f.StringVar(&o.size, "size", "small", "database size")
		}
		db.AddCommand(c)
	}
	return db
}
func (o *options) execute(c *cobra.Command, args []string) error {
	ctx, w := c.Context(), c.OutOrStdout()
	if c.Name() != "create" && (o.wait || o.dry) {
		return fmt.Errorf("--wait and --dry-run require db create")
	}
	name := ""
	if len(args) > 0 {
		name = args[0]
		if len(validation.IsDNS1123Subdomain(name)) > 0 {
			return fmt.Errorf("provide a valid database name")
		}
	}
	if c.Name() == "create" {
		if err := o.identity(); err != nil {
			return err
		}
		if strings.TrimSpace(o.Team) == "" || strings.TrimSpace(o.size) == "" {
			return fmt.Errorf("provide --team and a nonempty --size")
		}
		if o.dry {
			if o.Namespace == "" {
				o.Namespace = "default"
			}
			format := o.format
			if !c.Flags().Changed("output") {
				format = "yaml"
			}
			return output.Print(w, format, false, o.request(name))
		}
	}
	client, ns, err := o.connect(ctx, o.cluster, o.Namespace)
	if err != nil {
		return fmt.Errorf("cannot configure Kubernetes client. Check kubeconfig and --context")
	}
	if len(validation.IsDNS1123Label(ns)) != 0 {
		return fmt.Errorf("invalid kubeconfig namespace. Supply --namespace")
	}
	r, _, err := client.Resolve(ctx, "DatabaseRequest", ns)
	if err != nil {
		return err
	}
	o.Namespace = ns
	var obj *u.Unstructured
	switch c.Name() {
	case "create":
		req := o.request(name)
		obj, err = r.Create(ctx, &req, m.CreateOptions{FieldValidation: "Strict"})
		if err == nil && o.wait {
			return o.poll(ctx, c, r, obj, "db status "+name+" --namespace "+ns)
		}
	case "list":
		list, e := r.List(ctx, m.ListOptions{})
		if e != nil {
			return explain(e, name)
		}
		return output.Print(w, o.format, true, list.Items...)
	case "status":
		obj, err = r.Get(ctx, name, m.GetOptions{})
	case "delete":
		err = r.Delete(ctx, name, m.DeleteOptions{})
		obj = &u.Unstructured{}
		obj.SetName(name)
		obj.SetNamespace(ns)
		obj.SetKind("DatabaseRequest")
		obj.SetAPIVersion(kube.Version().String())
	}
	if err != nil {
		return explain(err, name)
	}
	if err = output.Print(w, o.format, false, *obj); err != nil {
		return err
	}
	if terminalFailure(output.Phase(obj)) {
		return failed(name)
	}
	return nil
}
func (o options) request(name string) u.Unstructured {
	return u.Unstructured{Object: map[string]any{"apiVersion": kube.Version().String(), "kind": "DatabaseRequest", "metadata": map[string]any{"name": name, "namespace": o.Namespace}, "spec": map[string]any{"team": o.Team, "size": o.size, "owner": map[string]any{"type": o.owner, "id": o.id}}}}
}
func failed(name string) error {
	return failure{output.Failed, "DatabaseRequest " + name + " failed. Check team quota and run platformctl db list"}
}
func explain(err error, name string) error {
	switch {
	case api.IsNotFound(err) && name == "":
		return failure{output.Missing, "DatabaseRequest API or namespace not found. Check --namespace and the db-provisioner installation"}
	case api.IsNotFound(err):
		return failure{output.Missing, "DatabaseRequest " + name + " not found. Check namespace and run platformctl db list"}
	case api.IsAlreadyExists(err):
		return fmt.Errorf("already exists. Run platformctl db status %s", name)
	case api.IsForbidden(err), api.IsUnauthorized(err):
		return fmt.Errorf("request denied. Check permissions and team quota with platformctl db list")
	case api.IsInvalid(err), api.IsBadRequest(err):
		return fmt.Errorf("invalid request. Check team, size and CRD schema")
	default:
		return fmt.Errorf("the Kubernetes API is unavailable. Check cluster connectivity and --context")
	}
}
func (o options) poll(ctx context.Context, c *cobra.Command, r dynamic.ResourceInterface, obj *u.Unstructured, check string) error {
	ctx, cancel := context.WithTimeout(ctx, o.timeout)
	defer cancel()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	if o.cluster != "" {
		// Keep shell expansions literal when the recovery command is pasted.
		quoted := strings.NewReplacer("$", "\\$", "`", "\\`").Replace(fmt.Sprintf("%q", o.cluster))
		check += " --context " + quoted
	}
	name, last := obj.GetName(), ""
	for {
		p := output.Phase(obj)
		if p != last {
			if _, err := fmt.Fprintln(c.ErrOrStderr(), name, p); err != nil {
				return err
			}
			last = p
		}
		if p == "Ready" || terminalFailure(p) {
			var err error
			if obj.GetKind() == "DatabaseRequest" {
				err = output.Print(c.OutOrStdout(), o.format, false, *obj)
			} else {
				err = o.render(c, obj)
			}
			if err != nil {
				return err
			}
			if terminalFailure(p) {
				if obj.GetKind() != "DatabaseRequest" {
					return failure{output.Failed, obj.GetKind() + " " + name + " entered " + p + ". Run platformctl " + check}
				}
				return failed(name)
			}
			return nil
		}
		select {
		case <-ctx.Done():
		case <-tick.C:
			next, err := r.Get(ctx, name, m.GetOptions{})
			if ctx.Err() == nil {
				if err != nil {
					if obj.GetKind() != "DatabaseRequest" {
						return requestError(err, obj.GetKind(), name)
					}
					return explain(err, name)
				}
				obj = next
				continue
			}
		}
		return failure{output.Timeout, "Timed out. Request remains in place (" + name + "). Run platformctl " + check}
	}
}

func (o *options) identity() error {
	if o.owner == "human" && o.id == "" {
		if me, e := user.Current(); e == nil {
			o.id = me.Username
		}
	}
	if (o.owner != "human" && o.owner != "agent") || strings.TrimSpace(o.id) == "" {
		return fmt.Errorf("set --owner-type human or agent and --owner-id")
	}
	return nil
}
