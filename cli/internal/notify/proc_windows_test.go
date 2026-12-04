//go:build windows

package notify

import (
	"context"
	"testing"
)

const createNoWindow = 0x08000000

// A detached supervisor has no console: alert processes must not pop
// up console windows of their own.
func TestAlertProcessesHaveNoWindow(t *testing.T) {
	c := shellCommand(context.Background(), `echo hi`)
	if c.SysProcAttr == nil || c.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("command channel: %+v", c.SysProcAttr)
	}
	if c.SysProcAttr.CmdLine != windowsCmdLine(`echo hi`) {
		t.Errorf("cmdline = %q", c.SysProcAttr.CmdLine)
	}
	d := desktopCommand(context.Background(), []string{"powershell", "-NoProfile"})
	if d.SysProcAttr == nil || d.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("desktop channel: %+v", d.SysProcAttr)
	}
}
