// Package idp isolates the service generator from Kubernetes commands.
package idp

import (
	"context"
	"errors"
	"os/exec"
)

type Generator interface {
	Generate(context.Context, string, string, string) error
}

// Binary passes the new service arguments to a local generator wrapper.
type Binary struct{ Path string }

func (b Binary) Generate(ctx context.Context, name, template, owner string) error {
	if b.Path == "" {
		return errors.New("set idpEndpoint to the generator executable in platformctl config")
	}
	cmd := exec.CommandContext(ctx, b.Path, name, "--template", template, "--owner", owner)
	if err := cmd.Run(); err != nil {
		return errors.New("service generation failed. Check idpEndpoint and template availability")
	}
	return nil
}
