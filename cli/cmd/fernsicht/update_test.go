package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func captureStdout(t *testing.T, f func() int) (string, int) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	code := f()
	os.Stdout = old
	w.Close()
	b, _ := io.ReadAll(r)
	return string(b), code
}

func TestUpdateCheckReportsNewerRelease(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[{"tag_name":"cli/v1.2.0","prerelease":true},{"tag_name":"python/v9.0.0"},{"tag_name":"cli/v1.1.0"}]`)
	}))
	defer srv.Close()
	oldURL, oldV := githubAPIURL, version
	githubAPIURL, version = srv.URL, "1.0.0"
	defer func() { githubAPIURL, version = oldURL, oldV }()

	out, code := captureStdout(t, func() int { return updateCommand([]string{"--check"}) })
	if code != 0 || !strings.Contains(out, "Newer version available: 1.1.0 (you have 1.0.0)") {
		t.Errorf("exit %d out %q", code, out)
	}
	version = "1.1.0"
	if out, _ := captureStdout(t, func() int { return updateCommand([]string{"--check"}) }); !strings.Contains(out, "latest fernsicht (1.1.0)") {
		t.Errorf("current: %q", out)
	}
}

func TestUpdateNeverClaimsToInstall(t *testing.T) {
	for _, c := range completionCmds {
		if c.name == "update" && strings.Contains(c.desc, "install") {
			t.Errorf("completion says %q; update only checks and prints the upgrade command", c.desc)
		}
	}
}
