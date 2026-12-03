//go:build windows

package wrap

import "testing"

func TestHideWindowSetsCreateNoWindow(t *testing.T) {
	if f := buildCmd(Options{Command: "cmd", HideWindow: true}).SysProcAttr.CreationFlags; f&createNoWindow == 0 {
		t.Errorf("HideWindow: flags %#x lack CREATE_NO_WINDOW", f)
	}
	if f := buildCmd(Options{Command: "cmd"}).SysProcAttr.CreationFlags; f&createNoWindow != 0 {
		t.Errorf("foreground: flags %#x have CREATE_NO_WINDOW", f)
	}
}
