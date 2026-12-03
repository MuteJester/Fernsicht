package job

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// ResolveStateDir picks the state directory: flag > FERNSICHT_STATE_DIR >
// config > $XDG_STATE_HOME/fernsicht > ~/.local/state/fernsicht
// (Windows: %LOCALAPPDATA%\fernsicht).
func ResolveStateDir(flagValue, configValue string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	if v := os.Getenv("FERNSICHT_STATE_DIR"); v != "" {
		return v, nil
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
