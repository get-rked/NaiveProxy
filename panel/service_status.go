package main

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

func systemdServiceStatus(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "is-active", "naiveproxy-caddy.service").Output()
	if err != nil {
		if ctx.Err() != nil { return "unknown" }
		value := strings.TrimSpace(string(out)); if value != "" { return value }; return "inactive"
	}
	value := strings.TrimSpace(string(out)); if value == "" { return "unknown" }; return value
}
