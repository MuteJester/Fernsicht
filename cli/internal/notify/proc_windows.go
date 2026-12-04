//go:build windows

package notify

import (
	"context"
	"os/exec"
	"syscall"
)

// createNoWindow is CREATE_NO_WINDOW. A detached supervisor has no
// console, so without it every alert process opens a console window.
const createNoWindowFlag = 0x08000000

// shellCommand runs s with cmd.exe, without a console window.
func shellCommand(ctx context.Context, s string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: windowsCmdLine(s), CreationFlags: createNoWindowFlag}
	return cmd
}

func desktopCommand(ctx context.Context, argv []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindowFlag}
	return cmd
}
