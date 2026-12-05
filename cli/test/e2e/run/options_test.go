// `run` options that change what is recorded: --detach, error
// patterns, debug output, conflicting alert flags, and where a
// project config puts the job store.
package run

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

func TestRunDetachLongForm(t *testing.T) {
	dir := JobsDir(t)
	out, errOut, code := RunIn(t, dir, "run", "--detach", "--name", "long", "--", "true")
	if code != 0 || !strings.Contains(out+errOut, "job 1") {
		t.Fatalf("exit %d out %q err %q", code, out, errOut)
	}
	rec := WaitJob(t, dir, 1, 15*time.Second, "ended", Ended)
	if rec.State != job.StateSucceeded || rec.Name != "long" {
		t.Errorf("state %s name %q", rec.State, rec.Name)
	}
}

func TestRunErrorPatternFlagAndConfig(t *testing.T) {
	dir := JobsDir(t)
	conf := filepath.Join(t.TempDir(), "c.toml")
	if err := os.WriteFile(conf, []byte("[jobs]\nerror_patterns = [\"QUOTA-EXCEEDED\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := RunIn(t, dir, "run", "--config", conf, "--error-pattern", "BOOM-[0-9]+", "--",
		"sh", "-c", "echo fine; echo BOOM-42 at step 3; echo QUOTA-EXCEEDED for bucket; echo ordinary")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	out, _, _ := RunIn(t, dir, "logs", "1", "--errors")
	for _, want := range []string{"BOOM-42 at step 3", "QUOTA-EXCEEDED for bucket"} {
		if !strings.Contains(out, want) {
			t.Errorf("logs --errors lacks %q: %q", want, out)
		}
	}
	if strings.Contains(out, "ordinary") {
		t.Errorf("logs --errors has a plain line: %q", out)
	}
}

func TestDebugEnvSameAsFlag(t *testing.T) {
	dir := JobsDir(t)
	cmd := exec.Command(Fernsicht(t), "run", "--", "sh", "-c",
		`for i in 1 2 3 4; do printf "%s%%|####  | %s/100 [00:01<00:02, 3.1it/s]\n" $((i*10)) $((i*10)); sleep 0.2; done`)
	cmd.Env = append(os.Environ(), "FERNSICHT_STATE_DIR="+dir, "FERNSICHT_DEBUG=1")
	out, _ := cmd.CombinedOutput()
	if !strings.Contains(string(out), "[parse] tqdm") {
		t.Errorf("FERNSICHT_DEBUG=1 printed no parser lines: %q", out)
	}
}

func TestRunNotifyAndNoNotifyConflict(t *testing.T) {
	dir := JobsDir(t)
	_, errOut, code := RunIn(t, dir, "run", "--notify", "--no-notify", "--", "true")
	if code != 2 || !strings.Contains(errOut, "--notify") || !strings.Contains(errOut, "--no-notify") {
		t.Errorf("exit %d stderr %q", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "jobs", "1")); err == nil {
		t.Error("a job was recorded")
	}
}

// A project's .fernsicht.toml with a relative state_dir means the same
// store from every folder of the project.
func TestProjectStateDirFromSubfolders(t *testing.T) {
	Fernsicht(t)
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, ".fernsicht.toml"), []byte("[jobs]\nstate_dir = \"pst\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"a", "b"} {
		if err := os.Mkdir(filepath.Join(proj, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	run := func(cwd string, args ...string) (string, string, int) {
		cmd := exec.Command(Fernsicht(t), args...)
		cmd.Dir = cwd
		var env []string
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, "FERNSICHT_STATE_DIR=") {
				env = append(env, kv)
			}
		}
		cmd.Env = append(env, "HOME="+proj)
		var so, se strings.Builder
		cmd.Stdout, cmd.Stderr = &so, &se
		err := cmd.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		return so.String(), se.String(), code
	}
	if _, errOut, code := run(filepath.Join(proj, "a"), "run", "--name", "from-a", "--", "true"); code != 0 {
		t.Fatalf("run exit %d: %s", code, errOut)
	}
	out, _, _ := run(filepath.Join(proj, "b"), "ls", "--all")
	if !strings.Contains(out, "from-a") {
		t.Errorf("ls from b/ does not see the job from a/: %q", out)
	}
	for _, d := range []string{"a", "b"} {
		if _, err := os.Stat(filepath.Join(proj, d, "pst")); err == nil {
			t.Errorf("a store was made in %s/pst", d)
		}
	}
	if _, err := os.Stat(filepath.Join(proj, "pst", "jobs", "1")); err != nil {
		t.Errorf("job not in the project store: %v", err)
	}
}
