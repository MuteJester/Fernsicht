package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

func briefLines(out string) []string {
	out = strings.TrimRight(out, "\n")
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

func TestLsBriefEmpty(t *testing.T) {
	dir := jobsDir(t)
	out, errOut, code := runIn(t, dir, "ls", "--brief")
	if code != 0 || out != "" || errOut != "" {
		t.Fatalf("exit %d out %q err %q", code, out, errOut)
	}
}

func TestLsBriefMissingStateDir(t *testing.T) {
	dir := filepath.Join(jobsDir(t), "does", "not", "exist")
	out, errOut, code := runIn(t, dir, "ls", "--brief")
	if code != 0 || out != "" || errOut != "" {
		t.Fatalf("exit %d out %q err %q", code, out, errOut)
	}
}

func TestLsBriefUnusableStateDir(t *testing.T) {
	file := filepath.Join(jobsDir(t), "a-file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := runIn(t, file, "ls", "--brief")
	if code != 0 || out != "" || errOut != "" {
		t.Fatalf("hook must stay silent: exit %d out %q err %q", code, out, errOut)
	}
	if _, _, code := runIn(t, file, "ls"); code == 0 {
		t.Errorf("plain ls should still report the broken state dir")
	}
}

func TestLsBriefLines(t *testing.T) {
	dir := jobsDir(t)
	runIn(t, dir, "run", "--name", "f", "--", "false")
	if _, e, code := runIn(t, dir, "run", "-d", "--name", "r", "--", "sleep", "30"); code != 0 {
		t.Fatalf("run -d: %d %s", code, e)
	}
	runIn(t, dir, "run", "--name", "s", "--", "true")
	runIn(t, dir, "status", "3") // seen: must not be listed
	out, _, code := runIn(t, dir, "ls", "--brief")
	lines := briefLines(out)
	if code != 0 || len(lines) != 2 {
		t.Fatalf("exit %d, want 2 lines:\n%s", code, out)
	}
	if !regexp.MustCompile(`^job 1 "f" FAILED \S+ ago \(not yet seen\)$`).MatchString(lines[0]) {
		t.Errorf("line 1 = %q", lines[0])
	}
	if !regexp.MustCompile(`^job 2 "r" running \S+$`).MatchString(lines[1]) {
		t.Errorf("line 2 = %q", lines[1])
	}
}

func TestLsBriefMarkSeen(t *testing.T) {
	dir := jobsDir(t)
	runIn(t, dir, "run", "--name", "f", "--", "false")
	runIn(t, dir, "run", "-d", "--name", "r", "--", "sleep", "30")
	out, _, _ := runIn(t, dir, "ls", "--brief", "--mark-seen")
	if len(briefLines(out)) != 2 {
		t.Fatalf("first brief:\n%s", out)
	}
	out, _, _ = runIn(t, dir, "ls", "--brief")
	lines := briefLines(out)
	if len(lines) != 1 || !strings.HasPrefix(lines[0], `job 2 "r" running`) {
		t.Fatalf("second brief should show only the running job:\n%s", out)
	}
	js, _, _ := runIn(t, dir, "ls", "--json")
	var recs []map[string]any
	if err := json.Unmarshal([]byte(js), &recs); err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		if r["name"] == "f" && r["seen"] != true {
			t.Errorf("failed job not marked seen: %v", r)
		}
		if r["name"] == "r" && r["seen"] == true {
			t.Errorf("running job marked seen: %v", r)
		}
	}
}

func TestLsBriefCap(t *testing.T) {
	dir := jobsDir(t)
	for i := 0; i < 15; i++ {
		runIn(t, dir, "run", "--", "false")
	}
	out, _, _ := runIn(t, dir, "ls", "--brief")
	lines := briefLines(out)
	if len(lines) != 11 || lines[10] != "… and 5 more (fernsicht ls)" {
		t.Fatalf("want 10 lines plus a tail, got %d:\n%s", len(lines), out)
	}
}

func TestLsTableCountOnly(t *testing.T) {
	dir := jobsDir(t)
	script := `echo '__fernsicht__ {"n":1234,"unit":"row"}'; sleep 30`
	if _, e, code := runIn(t, dir, "run", "-d", "--name", "load", "--", "sh", "-c", script); code != 0 {
		t.Fatalf("run -d: %d %s", code, e)
	}
	waitJob(t, dir, 1, 10*time.Second, "count progress", func(r job.Record) bool {
		return r.Progress != nil && r.Progress.N == 1234
	})
	out, _, _ := runIn(t, dir, "ls")
	if !strings.Contains(out, "1,234 row") || strings.Contains(out, "0%") {
		t.Errorf("ls table:\n%s", out)
	}
	out, _, _ = runIn(t, dir, "ls", "--brief")
	if !strings.Contains(out, `job 1 "load" running`) || !strings.HasSuffix(strings.TrimSpace(out), "· 1,234 row") {
		t.Errorf("brief:\n%s", out)
	}
}
