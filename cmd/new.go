package main

import (
	"fmt"
	"strings"

	"github.com/ohanyere/platformctl/internal/idp"
	"github.com/spf13/cobra"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/validation"
)

func service(o *options, g idp.Generator) *cobra.Command {
	var template, team string
	c := &cobra.Command{Use: "service NAME", Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		if o.wait {
			return fmt.Errorf("omit --wait for service generation")
		}
		if err := o.identity(); err != nil {
			return err
		}
		if team == "" {
			team = o.id
		}
		if len(validation.IsDNS1123Label(args[0])) != 0 || strings.TrimSpace(template) == "" || strings.TrimSpace(team) == "" {
			return fmt.Errorf("provide a valid service name, template and owner")
		}
		if !o.dry {
			if err := g.Generate(c.Context(), args[0], template, team); err != nil {
				return err
			}
		}
		obj := &u.Unstructured{Object: map[string]any{"spec": map[string]any{"template": template, "team": team, "owner": o.ownerSpec()}}}
		obj.SetKind("ServiceGeneration")
		obj.SetName(args[0])
		return o.render(c, obj)
	}}
	c.Flags().StringVar(&template, "template", "go-http", "service template")
	c.Flags().StringVar(&team, "owner", o.Team, "owning team")
	return c
}
