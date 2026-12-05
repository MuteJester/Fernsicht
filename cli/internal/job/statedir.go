package job

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ResolveStateDir picks the state directory: flag > FERNSICHT_STATE_DIR >
// config > $XDG_STATE_HOME/fernsicht > ~/.local/state/fernsicht
// (Windows: %LOCALAPPDATA%\fernsicht).
func ResolveStateDir(flagValue, configValue string) (string, error) {
	if flagValue != "" {
		return ExpandHome(flagValue), nil
	}
	if v := os.Getenv("FERNSICHT_STATE_DIR"); v != "" {
		return ExpandHome(v), nil
	}
	if configValue != "" {
		return configValue, nil
	}
	if runtime.GOOS == "windows" {
		if v := os.Getenv("LOCALAPPDATA"); v != "" {
			return filepath.Join(v, "fernsicht"), nil
		}
	} else if v := os.Getenv("XDG_STATE_HOME"); v != "" {
		return filepath.Join(v, "fernsicht"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("job: resolve state dir: %w", err)
	}
	return filepath.Join(home, ".local", "state", "fernsicht"), nil
}

// ExpandHome turns a leading "~" or "~/" into the home directory (a
// shell does this for an argument, but not for --state-dir=~/x, an
// environment variable or a config value).
func ExpandHome(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") && !(runtime.GOOS == "windows" && strings.HasPrefix(p, `~\`)) {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	return filepath.Join(home, p[1:])
}
