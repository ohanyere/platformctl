package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"

	"strings"
	"syscall"
	"time"

	"github.com/ohanyere/platformctl/internal/idp"
	"github.com/ohanyere/platformctl/internal/kube"
	"github.com/ohanyere/platformctl/internal/output"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
	api "k8s.io/apimachinery/pkg/api/errors"
	m "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
)

type options struct {
	Fields                           map[string]map[string]string `yaml:"fields"`
	Team                             string                       `yaml:"team"`
	Namespace                        string                       `yaml:"namespace"`
	Endpoint                         string                       `yaml:"idpEndpoint"`
	cluster, format, size, owner, id string
	wait, dry                        bool
	timeout                          time.Duration
	connect                          func(context.Context, string, string) (*kube.Client, string, error)
}

func load() (options, error) {
	var o options
	home, err := os.UserHomeDir()
	if err != nil {
		return o, err
	}
	b, err := fs.ReadFile(os.DirFS(home), ".config/platformctl/config.yaml")
	if err == nil {
		decoder := yaml.NewDecoder(bytes.NewReader(b))
		decoder.KnownFields(true)
		if err = decoder.Decode(&o); err != nil && err != io.EOF {
			return o, err
		}
		if decoder.Decode(new(any)) != io.EOF {
			return o, errors.New("expected one YAML configuration document")
		}
	} else if !os.IsNotExist(err) {
		return o, err
	}
	for k, p := range map[string]*string{"TEAM": &o.Team, "NAMESPACE": &o.Namespace, "IDP_ENDPOINT": &o.Endpoint, "CONTEXT": &o.cluster} {
		if v, ok := os.LookupEnv("PLATFORMCTL_" + k); ok {
			*p = v
		}
	}
	o.connect = kube.Connect
	return o, nil
}

type failure struct {
	code int
	msg  string
}

func (f failure) Error() string { return f.msg }
func run(ctx context.Context, o options, args []string, out, diag io.Writer) int {
	r := &cobra.Command{Use: "platformctl", SilenceErrors: true, SilenceUsage: true}

	r.SetArgs(args)
	r.SetOut(out)
	r.SetErr(diag)
	f := r.PersistentFlags()
	f.StringVar(&o.cluster, "context", o.cluster, "kubeconfig context")
	f.StringVar(&o.Namespace, "namespace", o.Namespace, "request namespace")
	f.StringVarP(&o.format, "output", "o", "table", "table, json or yaml")
	f.BoolVar(&o.wait, "wait", false, "wait for Ready on create")
	f.DurationVar(&o.timeout, "timeout", 5*time.Minute, "maximum wait")
	f.BoolVar(&o.dry, "dry-run", false, "preview creation offline")
	f.StringVar(&o.owner, "owner-type", "human", "human or agent")
	f.StringVar(&o.id, "owner-id", "", "owner identity (required for agents)")
	r.AddCommand(database(&o))
	addCommands(r, &o)
	err := r.ExecuteContext(ctx)
	if err == nil || ctx.Err() != nil {
		return output.OK
	}
	var missing kube.MissingAPI
	if errors.As(err, &missing) {
		if _, writeErr := fmt.Fprintln(diag, missing); writeErr != nil {
			return output.Failed
		}
		return output.Missing
	}
	var problem failure
	if errors.As(err, &problem) {
		if _, writeErr := fmt.Fprintln(diag, problem); writeErr != nil {
			return output.Failed
		}
		return problem.code
	}
	if _, writeErr := fmt.Fprintln(diag, err, "— see platformctl --help"); writeErr != nil {
		return output.Failed
	}
	return output.Usage
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	o, err := load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Invalid configuration. Check ~/.config/platformctl/config.yaml")
		stop()
		os.Exit(1)
	}
	code := run(ctx, o, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
func addCommands(root *cobra.Command, o *options) {
	root.PersistentPreRunE = func(_ *cobra.Command, _ []string) error {
		if o.format != "json" && o.format != "yaml" && o.format != "table" {
			return fmt.Errorf("choose -o table, json or yaml")
		}
		if o.timeout <= 0 {
			return fmt.Errorf("use a positive --timeout")
		}
		if o.Namespace != "" && len(validation.IsDNS1123Label(o.Namespace)) != 0 {
			return fmt.Errorf("provide a valid --namespace")
		}
		return nil
	}
	newCmd := group("new", "Generate a service", service(o, idp.Binary{Path: o.Endpoint}))
	root.AddCommand(newCmd, &cobra.Command{Use: "status", Args: cobra.NoArgs, RunE: o.status})
	root.AddCommand(secret(o), environment(o), access(o))
}

type requestFields func(name string) (map[string]any, error)

func group(name, short string, commands ...*cobra.Command) *cobra.Command {
	parent := &cobra.Command{Use: name, Short: short, Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error { return c.Help() }}
	parent.AddCommand(commands...)
	return parent
}

func (o *options) command(kind, verb string, fields requestFields) *cobra.Command {
	c := &cobra.Command{Use: verb + " NAME", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error { return o.apply(c, args, kind, fields) }}
	if verb == "list" || verb == "create" || verb == "request" {
		c.Use = verb
		c.Args = cobra.NoArgs
	}
	return c
}

func (o options) ownerSpec() map[string]any { return map[string]any{"type": o.owner, "id": o.id} }

func (o options) render(c *cobra.Command, obj *u.Unstructured) error {
	format := o.format
	if o.dry && !c.Flags().Changed("output") {
		format = "yaml"
	}
	if (o.dry || c.Name() == "service") && format != "table" {
		return output.Preview(c.OutOrStdout(), format, obj)
	}
	return output.Resources(c.OutOrStdout(), format, false, []u.Unstructured{*obj})
}

func (o *options) apply(c *cobra.Command, args []string, kind string, build requestFields) error {
	verb, ctx := c.Name(), c.Context()
	if err := validateMappings(kind, o.Fields[kind]); err != nil {
		return err
	}
	name := ""
	if len(args) > 0 {
		name = args[0]
		if len(validation.IsDNS1123Subdomain(name)) != 0 {
			return fmt.Errorf("provide a valid resource name")
		}
	}
	create := build != nil
	if !create && (o.wait || o.dry) {
		return fmt.Errorf("omit --wait and --dry-run for %s", verb)
	}
	obj := &u.Unstructured{}
	obj.SetAPIVersion(kube.Version().String())
	obj.SetKind(kind)
	obj.SetName(name)
	if create {
		if err := o.identity(); err != nil {
			return err
		}
		fields, err := build(name)
		if err != nil {
			return err
		}
		spec := map[string]any{"owner": o.ownerSpec()}
		for key, value := range fields {
			field := o.Fields[kind][key]
			if field == "" || field == "owner" || spec[field] != nil {
				return fmt.Errorf("configure fields.%s for %s using the installed CRD", kind, key)
			}
			spec[field] = value
		}
		obj.Object["spec"] = spec
		if name == "" {
			obj.SetGenerateName(c.Parent().Name() + "-")
		}
		if o.dry {
			scope := o.Fields[kind]["scope"]
			if kind == "PreviewEnvironment" {
				scope = "Cluster"
			}
			if scope != "Namespaced" && scope != "Cluster" {
				return fmt.Errorf("set fields.%s.scope to Namespaced or Cluster from the CRD", kind)
			}
			if scope == "Namespaced" {
				ns := o.Namespace
				if ns == "" {
					ns = "default"
				}
				obj.SetNamespace(ns)
			}
			return o.render(c, obj)
		}
	}
	var patch []byte
	if verb == "approve" || verb == "reject" || verb == "revoke" {
		var err error
		patch, err = decisionPatch(o.Fields[kind], verb)
		if err != nil {
			return err
		}
	}
	client, ns, err := o.connect(ctx, o.cluster, o.Namespace)
	if err != nil {
		return fmt.Errorf("cannot configure Kubernetes client. Check kubeconfig and --context")
	}
	r, ns, err := client.Resolve(ctx, kind, ns)
	if err != nil {
		return err
	}
	if scope := o.Fields[kind]["scope"]; scope != "" {
		actual := "Cluster"
		if ns != "" {
			actual = "Namespaced"
		}
		if actual != scope {
			return fmt.Errorf("%s scope differs from API discovery. Check fields.%s.scope and --context", kind, kind)
		}
	}
	if ns != "" {
		obj.SetNamespace(ns)
	}
	check := c.Parent().Name() + " list"
	if kind == "SecretRotation" {
		check = "secret status " + name
	}
	if ns != "" {
		check += " --namespace " + ns
	}
	switch verb {
	case "list":
		list, e := r.List(ctx, m.ListOptions{})
		if e != nil {
			return requestError(e, kind, name)
		}
		return output.Resources(c.OutOrStdout(), o.format, true, list.Items)
	case "status":
		obj, err = r.Get(ctx, name, m.GetOptions{})
	case "delete":
		err = r.Delete(ctx, name, m.DeleteOptions{})
	case "approve", "reject", "revoke":
		obj, err = r.Patch(ctx, name, types.MergePatchType, patch, m.PatchOptions{FieldValidation: "Strict"})
	default:
		obj, err = r.Create(ctx, obj, m.CreateOptions{FieldValidation: "Strict"})
		if err == nil && o.wait {
			return o.poll(ctx, c, r, obj, check)
		}
	}
	if err != nil {
		return requestError(err, kind, name)
	}
	if err = o.render(c, obj); err != nil {
		return err
	}
	if (create || verb == "status") && terminalFailure(output.Phase(obj)) {
		return failure{output.Failed, kind + " failed. Run platformctl " + check}
	}
	return nil
}

func requestError(err error, kind, name string) error {
	if api.IsAlreadyExists(err) && kind == "SecretRotation" {
		return fmt.Errorf("rotation already exists. Run platformctl secret status %s", name)
	}
	if api.IsForbidden(err) || api.IsUnauthorized(err) {
		return fmt.Errorf("%s denied. Check --context and request permissions", kind)
	}
	if api.IsInvalid(err) || api.IsBadRequest(err) {
		return fmt.Errorf("%s rejected. Check the input and configured CRD fields", kind)
	}
	if api.IsNotFound(err) {
		return failure{output.Missing, kind + " " + name + " not found. Check the resource name, scope and installed CRDs"}
	}
	return fmt.Errorf("%s request failed. Check cluster connectivity, permissions and CRD fields", kind)
}

// Reject ambiguous writes before constructing a client, including on dry runs.
func validateMappings(kind string, mapping map[string]string) error {
	scope := mapping["scope"]
	if scope != "" && scope != "Cluster" && scope != "Namespaced" || kind == "PreviewEnvironment" && scope == "Namespaced" {
		return fmt.Errorf("check fields.%s.scope against the installed CRD", kind)
	}
	seen := map[string]bool{"owner": true}
	decisions := map[string]bool{}
	for key, value := range mapping {
		if key == "scope" {
			continue
		}
		values := seen
		if kind == "AccessRequest" && (key == "approve" || key == "reject" || key == "revoke") {
			values = decisions
		}
		if strings.TrimSpace(value) == "" || values[value] {
			return fmt.Errorf("use distinct nonempty mappings in fields.%s and reserve owner for identity", kind)
		}
		values[value] = true
	}
	return nil
}
