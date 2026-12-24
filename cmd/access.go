// Package cmd builds the platformctl command tree.
package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func access(o *options) *cobra.Command {
	const kind = "AccessRequest"
	var target, role, reason string
	var duration time.Duration
	c := o.command(kind, "request", func(_ string) (map[string]any, error) {
		if strings.TrimSpace(target) == "" || strings.TrimSpace(role) == "" || strings.TrimSpace(reason) == "" || duration <= 0 {
			return nil, fmt.Errorf("provide --target, --role, --reason and positive --for")
		}
		return map[string]any{"target": target, "role": role, "reason": reason, "duration": duration.String()}, nil
	})
	f := c.Flags()
	f.StringVar(&target, "target", "", "target such as ns/payments")
	f.StringVar(&role, "role", "", "requested role")
	f.DurationVar(&duration, "for", 0, "access duration")
	f.StringVar(&reason, "reason", "", "justification")
	return group("access", "Request and manage temporary access", c, o.command(kind, "list", nil), o.command(kind, "revoke", nil), o.command(kind, "approve", nil), o.command(kind, "reject", nil))
}

func decisionPatch(mapping map[string]string, verb string) ([]byte, error) {
	field, value := mapping["decision"], mapping[verb]
	if field == "" || field == "owner" || value == "" {
		return nil, fmt.Errorf("configure the controller decision field and %s value under fields.AccessRequest", verb)
	}
	return json.Marshal(map[string]any{"spec": map[string]string{field: value}})
}
