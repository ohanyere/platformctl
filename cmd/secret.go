package main

import "github.com/spf13/cobra"

func secret(o *options) *cobra.Command {
	const kind = "SecretRotation"
	rotate := o.command(kind, "rotate", func(name string) (map[string]any, error) {
		return map[string]any{"secret": name}, nil
	})
	return group("secret", "Request and inspect credential rotations", rotate, o.command(kind, "status", nil))
}
