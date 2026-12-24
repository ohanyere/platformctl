// Package output renders platform resources using a projection of public fields.
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"

	"gopkg.in/yaml.v3"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Command exit codes distinguish usage, discovery, timeout and service failures.
const (
	OK = iota
	Usage
	Missing
	Timeout
	Failed
)

// Field reads a nested string, returning the empty string if absent.
func Field(o *u.Unstructured, path ...string) string {
	s, _, _ := u.NestedString(o.Object, path...)
	return s
}

// Phase returns the reported lifecycle phase.
func Phase(o *u.Unstructured) string { return Field(o, "status", "phase") }

// Project only public request fields. Never serialize raw metadata or status.
func public(o *u.Unstructured) map[string]any {
	spec := map[string]any{}
	for _, k := range []string{"team", "size"} {
		if v := Field(o, "spec", k); v != "" {
			spec[k] = v
		}
	}
	if typ, id := Owner(o); id != "" {
		spec["owner"] = map[string]string{"id": id, "type": typ}
	}
	m := map[string]any{"apiVersion": o.GetAPIVersion(), "kind": o.GetKind(), "metadata": map[string]string{"name": o.GetName(), "namespace": o.GetNamespace()}, "spec": spec}
	if o.GetGenerateName() != "" {
		m["metadata"].(map[string]string)["generateName"] = o.GetGenerateName()
	}
	if p := Phase(o); p != "" {
		m["status"] = map[string]string{"phase": p}
	}
	return m
}

// Print renders public request fields in the selected format.
func Print(w io.Writer, format string, list bool, items ...u.Unstructured) error {
	rows := make([]map[string]any, 0, len(items))
	for i := range items {
		rows = append(rows, public(&items[i]))
	}
	return encode(w, format, list, rows, items)
}

// Preview serializes only locally constructed objects.
func Preview(w io.Writer, format string, obj *u.Unstructured) error {
	return encode(w, format, false, []map[string]any{obj.Object}, []u.Unstructured{*obj})
}

func encode(w io.Writer, format string, list bool, rows []map[string]any, items []u.Unstructured) error {
	var data any = rows
	if !list {
		if len(rows) != 1 {
			return fmt.Errorf("expected one resource, received %d", len(rows))
		}
		data = rows[0]
	}
	switch format {
	case "json":
		e := json.NewEncoder(w)
		e.SetIndent("", "  ")
		return e.Encode(data)
	case "yaml":
		return yaml.NewEncoder(w).Encode(data)
	default:
		t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		if _, err := fmt.Fprintln(t, "NAMESPACE\tNAME\tTEAM\tSIZE\tOWNER\tPHASE"); err != nil {
			return err
		}
		for i := range items {
			o := &items[i]
			p := Phase(o)
			if p == "" {
				p = "-"
			}
			typ, id := Owner(o)
			if _, err := fmt.Fprintf(t, "%s\t%s\t%s\t%s\t%s/%s\t%s\n", o.GetNamespace(), o.GetName(), Field(o, "spec", "team"), Field(o, "spec", "size"), typ, id, p); err != nil {
				return err
			}
		}
		return t.Flush()
	}
}

// Resources prints a safe projection shared by all request kinds.
func Resources(w io.Writer, format string, list bool, items []u.Unstructured) error {
	if format != "table" {
		return Print(w, format, list, items...)
	}
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(t, "KIND\tNAMESPACE\tNAME\tOWNER\tPHASE"); err != nil {
		return err
	}
	for i := range items {
		obj := &items[i]
		ns, p := obj.GetNamespace(), Phase(obj)
		if ns == "" {
			ns = "-"
		}
		if p == "" {
			p = "-"
		}
		typ, id := Owner(obj)
		name := obj.GetName()
		if name == "" {
			name = obj.GetGenerateName() + "*"
		}
		if _, err := fmt.Fprintf(t, "%s\t%s\t%s\t%s/%s\t%s\n", obj.GetKind(), ns, name, typ, id, p); err != nil {
			return err
		}
	}
	return t.Flush()
}

// Owner returns the owner type and ID from the spec or labels.
func Owner(obj *u.Unstructured) (string, string) {
	typ, id := Field(obj, "spec", "owner", "type"), Field(obj, "spec", "owner", "id")
	if typ == "" && id == "" {
		labels := obj.GetLabels()
		return labels["platform.ohanyere.cv/owner-type"], labels["platform.ohanyere.cv/owner-id"]
	}
	return typ, id
}
