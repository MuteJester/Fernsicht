package notify

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Desktop shows a desktop notification: notify-send on Linux,
// osascript on macOS, a tray balloon through PowerShell on Windows.
func Desktop() Channel { return desktopChan{} }

type desktopChan struct{}

func (desktopChan) Name() string { return "desktop" }

func (desktopChan) Send(ctx context.Context, e Event) error {
	title, body := Message(e)
	if e.Text != "" {
		body = e.Text
	}
	argv, env, err := desktopArgv(runtime.GOOS, title, body)
	if err != nil {
		return err
	}
	if _, err := exec.LookPath(argv[0]); err != nil {
		return fmt.Errorf("desktop: %s not found", argv[0])
	}
	cmd := desktopCommand(ctx, argv)
	cmd.Env = append(os.Environ(), env...)
	if runtime.GOOS == "windows" {
		// The balloon lives as long as its PowerShell process; let it
		// run on its own instead of holding the alert's time budget.
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("desktop: %w", err)
		}
		return cmd.Process.Release()
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("desktop: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// winBalloon reads its text from the environment, so nothing from the
// job is ever parsed as PowerShell.
const winBalloon = `Add-Type -AssemblyName System.Windows.Forms; ` +
	`$n = New-Object System.Windows.Forms.NotifyIcon; ` +
	`$n.Icon = [System.Drawing.SystemIcons]::Information; $n.Visible = $true; ` +
	`$n.ShowBalloonTip(10000, $env:FERNSICHT_TITLE, $env:FERNSICHT_BODY, 'Info'); ` +
	`Start-Sleep -Seconds 10; $n.Dispose()`

// desktopArgv is the notifier command for goos, plus any environment it
// needs.
func desktopArgv(goos, title, body string) (argv, env []string, err error) {
	switch goos {
	case "linux", "freebsd", "openbsd", "netbsd":
		return []string{"notify-send", "-a", "fernsicht", "--", title, body}, nil, nil
	case "darwin":
		script := fmt.Sprintf(`display notification "%s" with title "%s"`, appleQuote(body), appleQuote(title))
		return []string{"osascript", "-e", script}, nil, nil
	case "windows":
		return []string{"powershell", "-NoProfile", "-NonInteractive", "-Command", winBalloon},
			[]string{"FERNSICHT_TITLE=" + title, "FERNSICHT_BODY=" + body}, nil
	}
	return nil, nil, fmt.Errorf("desktop: no notifier for %s", goos)
}

// appleQuote escapes s for an AppleScript string literal.
func appleQuote(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}
