package codex

import (
	"fmt"
	"strings"
)

type SandboxMode string

const (
	ReadOnly       SandboxMode = "read-only"
	WorkspaceWrite SandboxMode = "workspace-write"
	FullAccess     SandboxMode = "full-access"
)

func ParseSandboxMode(value string) (SandboxMode, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "read-only":
		return ReadOnly, nil
	case "workspace-write":
		return WorkspaceWrite, nil
	case "full-access", "full access", "danger-full-access":
		return FullAccess, nil
	default:
		return "", fmt.Errorf("invalid sandbox mode %q; choose read-only, workspace-write, or full-access", value)
	}
}

func (mode SandboxMode) cliValue() string {
	if mode == FullAccess {
		return "danger-full-access"
	}
	return string(mode)
}
