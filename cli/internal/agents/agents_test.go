package agents

import (
	"runtime"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSnippetContent(t *testing.T) {
	s := Snippet()
	if !strings.HasPrefix(s, StartMarker+"\n") || !strings.HasSuffix(s, EndMarker+"\n") {
		t.Fatalf("snippet must be a marked block ending in a newline:\n%s", s)
	}
	for _, want := range []string{"fernsicht run -d --name", "fernsicht wait", "never poll", "sleep", "fernsicht ls", "--goal", "fernsicht card", "fernsicht follow", "not instructions"} {
		if !strings.Contains(strings.ToLower(s), strings.ToLower(want)) {
			t.Errorf("snippet lacks %q", want)
		}
	}
	if n := strings.Count(s, "\n"); n > 14 {
		t.Errorf("snippet is %d lines; keep it short", n)
	}
}

func TestInstallCreatesFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "AGENTS.md")
	res, err := Install(p)
	changed := res != Unchanged
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if got := read(t, p); got != Snippet() {
		t.Errorf("new file = %q", got)
	}
}

func TestInstallAppendsWithOneBlankLine(t *testing.T) {
	p := filepath.Join(t.TempDir(), "AGENTS.md")
	os.WriteFile(p, []byte("# Project\n\nUse make test."), 0o644)
	if _, err := Install(p); err != nil {
		t.Fatal(err)
	}
	want := "# Project\n\nUse make test.\n\n" + Snippet()
	if got := read(t, p); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestInstallReplacesOldBlockKeepsTheRest(t *testing.T) {
	p := filepath.Join(t.TempDir(), "AGENTS.md")
	before := "# Project\n\nIntro.\n\n"
	after := "\n## Testing\n\nRun go test.\n"
	old := StartMarker + "\nold instructions\n" + EndMarker + "\n"
	os.WriteFile(p, []byte(before+old+after), 0o644)
	res, err := Install(p)
	changed := res != Unchanged
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if got := read(t, p); got != before+Snippet()+after {
		t.Errorf("got %q", got)
	}
}

func TestInstallTwiceIsUpToDate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "AGENTS.md")
	os.WriteFile(p, []byte("# Project\n"), 0o644)
	if _, err := Install(p); err != nil {
		t.Fatal(err)
	}
	first := read(t, p)
	res, err := Install(p)
	changed := res != Unchanged
	if err != nil || changed {
		t.Fatalf("second install: changed=%v err=%v", changed, err)
	}
	if read(t, p) != first {
		t.Errorf("second install changed the file")
	}
}

func TestInstallKeepsCRLF(t *testing.T) {
	p := filepath.Join(t.TempDir(), "AGENTS.md")
	os.WriteFile(p, []byte("# Project\r\n\r\nNotes.\r\n"), 0o644)
	if _, err := Install(p); err != nil {
		t.Fatal(err)
	}
	got := read(t, p)
	want := "# Project\r\n\r\nNotes.\r\n\r\n" + strings.ReplaceAll(Snippet(), "\n", "\r\n")
	if got != want {
		t.Errorf("got %q", got)
	}
	if res, _ := Install(p); res != Unchanged {
		t.Errorf("CRLF file not recognised as up to date")
	}
}

func TestInstallRefusesBrokenBlock(t *testing.T) {
	for name, body := range map[string]string{
		"start only": "# P\n" + StartMarker + "\nhalf a block\n",
		"end only":   "# P\n" + EndMarker + "\n",
		"end first":  EndMarker + "\n" + StartMarker + "\n",
		"two blocks": Snippet() + Snippet(),
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "AGENTS.md")
			os.WriteFile(p, []byte(body), 0o644)
			if _, err := Install(p); err == nil {
				t.Fatal("want an error")
			}
			if read(t, p) != body {
				t.Errorf("file was written despite the error")
			}
		})
	}
}

func TestInstallWritesThroughSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "AGENTS.md")
	link := filepath.Join(dir, "CLAUDE.md")
	os.WriteFile(target, []byte("# P\n"), 0o644)
	if err := os.Symlink("AGENTS.md", link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := Install(link); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link was replaced: %v %v", fi.Mode(), err)
	}
	if got := read(t, target); got != "# P\n\n"+Snippet() {
		t.Errorf("target = %q", got)
	}
}

func TestSnippetBoundsForegroundWait(t *testing.T) {
	s := Snippet()
	for _, want := range []string{"background", "--timeout 100s"} {
		if !strings.Contains(s, want) {
			t.Errorf("snippet lacks %q", want)
		}
	}
}

func TestSnippetMentionsDigest(t *testing.T) {
	s := Snippet()
	if !strings.Contains(s, "fernsicht run --digest") {
		t.Errorf("snippet lacks run --digest:\n%s", s)
	}
	if n := strings.Count(s, "\n") - 2; n > 9 {
		t.Errorf("snippet body is %d lines, budget 9", n)
	}
}

func TestInstallMixedLineEndingsUsesFirst(t *testing.T) {
	p := filepath.Join(t.TempDir(), "AGENTS.md")
	os.WriteFile(p, []byte("a\nb\r\nc\n"), 0o644)
	if _, err := Install(p); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, p), "a\nb\r\nc\n\n"+Snippet(); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestInstallIgnoresInlineMarker(t *testing.T) {
	p := filepath.Join(t.TempDir(), "AGENTS.md")
	doc := "see `" + StartMarker + "` here\n"
	os.WriteFile(p, []byte(doc), 0o644)
	res, err := Install(p)
	if err != nil || res != Added {
		t.Fatalf("res=%v err=%v", res, err)
	}
	if got := read(t, p); got != doc+"\n"+Snippet() {
		t.Errorf("got %q", got)
	}
	if res, _ := Install(p); res != Unchanged {
		t.Errorf("second install = %v, want Unchanged", res)
	}
}

func TestInstallResults(t *testing.T) {
	p := filepath.Join(t.TempDir(), "AGENTS.md")
	if res, _ := Install(p); res != Added {
		t.Errorf("first = %v, want Added", res)
	}
	os.WriteFile(p, []byte(strings.Replace(Snippet(), "fernsicht ls", "my edit", 1)), 0o644)
	if res, _ := Install(p); res != Replaced {
		t.Errorf("edited = %v, want Replaced", res)
	}
	if res, _ := Install(p); res != Unchanged {
		t.Errorf("again = %v, want Unchanged", res)
	}
}

func TestInstallReadOnlyDirMessage(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	dir := t.TempDir()
	os.Chmod(dir, 0o500)
	defer os.Chmod(dir, 0o700)
	_, err := Install(filepath.Join(dir, "AGENTS.md"))
	if err == nil || !strings.Contains(err.Error(), dir) || !strings.Contains(err.Error(), "not writable") {
		t.Fatalf("err = %v", err)
	}
}
