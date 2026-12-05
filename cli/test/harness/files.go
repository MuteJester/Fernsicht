package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// RepoRoot is the repository root, three levels up from this package.

func ReadJSON(t *testing.T, rel string, v any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(RepoRoot, rel))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
}
