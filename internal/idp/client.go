// Package idp isolates the service generator from Kubernetes commands.
package idp

import (
	"context"
	"errors"
	"os"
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
	// Resolve the trusted configuration once and keep request data out of
	// the executable lookup. Reject non-files before starting a child.
	target, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return errors.New("cannot resolve generator executable")
	}
	info, err := os.Stat(target)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("generator must be a regular file")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd := &exec.Cmd{Path: target, Args: []string{executable, name, "--template", template, "--owner", owner}}
	if err := cmd.Start(); err != nil {
		return errors.New("cannot start service generator")
	}
	stop := context.AfterFunc(ctx, func() { _ = cmd.Process.Kill() })
	defer stop()
	if err := cmd.Wait(); err != nil {
		return errors.New("service generation failed. Check idpEndpoint and template availability")
	}
	return nil
}
