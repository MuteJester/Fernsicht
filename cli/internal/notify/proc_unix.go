//go:build !windows

package notify

import (
	"context"
	"os/exec"
)

// shellCommand runs s with the platform shell.
func shellCommand(ctx context.Context, s string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", s)
}

func desktopCommand(ctx context.Context, argv []string) *exec.Cmd {
	return exec.CommandContext(ctx, argv[0], argv[1:]...)
}
