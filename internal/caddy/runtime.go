package caddy

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

type Runtime struct {
	Binary string
}

func (r Runtime) Validate(ctx context.Context, configPath string) error {
	return r.run(ctx, "validate", "--config", configPath, "--adapter", "caddyfile")
}

func (r Runtime) Reload(ctx context.Context, configPath string) error {
	return r.run(ctx, "reload", "--config", configPath, "--adapter", "caddyfile")
}

func (r Runtime) run(ctx context.Context, args ...string) error {
	binary := strings.TrimSpace(r.Binary)
	if binary == "" {
		binary = "caddy"
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(output.String())
		if message != "" {
			return fmt.Errorf("caddy %s: %w: %s", args[0], err, message)
		}
		return fmt.Errorf("caddy %s: %w", args[0], err)
	}
	return nil
}
