package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func environment(o *options) *cobra.Command {
	const kind = "PreviewEnvironment"
	var repo, image string
	var pr int64
	var duration time.Duration
	var db bool
	c := o.command(kind, "create", func(_ string) (map[string]any, error) {
		if pr <= 0 || strings.TrimSpace(repo) == "" || strings.TrimSpace(image) == "" || duration <= 0 {
			return nil, fmt.Errorf("provide --repo, --image and positive --pr and --ttl")
		}
		return map[string]any{"pr": pr, "repo": repo, "image": image, "ttl": duration.String(), "db": db}, nil
	})
	f := c.Flags()
	f.Int64Var(&pr, "pr", 0, "pull request number")
	f.StringVar(&repo, "repo", "", "repository")
	f.StringVar(&image, "image", "", "container image")
	f.DurationVar(&duration, "ttl", 24*time.Hour, "preview lifetime")
	f.BoolVar(&db, "db", false, "request a database")
	return group("env", "Manage preview environments", c, o.command(kind, "list", nil), o.command(kind, "delete", nil))
}
