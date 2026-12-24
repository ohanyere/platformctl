// Package idp isolates the service generator from Kubernetes commands.
package idp

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
)

// Generator creates a service from a template for an owner.
type Generator interface {
	Generate(context.Context, string, string, string) error
}

// Binary passes the new service arguments to a local generator wrapper.
type Binary struct{ Path string }

// Generate runs the configured local executable without invoking a shell.
func (b Binary) Generate(ctx context.Context, name, template, owner string) error {
	if b.Path == "" {
		return errors.New("set idpEndpoint to the generator executable in platformctl config")
	}
	executable, err := exec.LookPath(b.Path)
	if err != nil {
		return errors.New("cannot locate configured service generator")
	}
	absolute, err := filepath.Abs(executable)
	if err != nil {
		return errors.New("cannot resolve service generator path")
	}
	cmd := exec.CommandContext(ctx, filepath.Clean(absolute))
	cmd.Args = append(cmd.Args, name, "--template", template, "--owner", owner)
	if err := cmd.Run(); err != nil {
		return errors.New("service generation failed. Check idpEndpoint and template availability")
	}
	return nil
}
