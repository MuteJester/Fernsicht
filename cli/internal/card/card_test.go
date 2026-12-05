package card

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/cfg"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestWhoFromEnv(t *testing.T) {
	cases := []struct {
		env  map[string]string
		kind string
		sess string
		str  string
	}{
		{map[string]string{"CLAUDECODE": "1", "CLAUDE_CODE_SESSION_ID": "01ca7fcd-7bd4-477a"}, "claude-code", "01ca7fcd-7bd4-477a", "claude-code 01ca7fcd"},
		{map[string]string{"CODEX_THREAD_ID": "7b1e22aa99"}, "codex", "7b1e22aa99", "codex 7b1e22aa"},
		{map[string]string{}, "terminal", "", "terminal"},
		{map[string]string{"FERNSICHT_AGENT": "cursor"}, "cursor", "", "cursor"},
		{map[string]string{"CLAUDECODE": "1", "CLAUDE_CODE_SESSION_ID": "abcdef1234", "FERNSICHT_VIA": "mcp"}, "claude-code", "abcdef1234", "claude-code abcdef12 via mcp"},
		{map[string]string{"FERNSICHT_VIA": "mcp"}, "mcp", "", "mcp"},
	}
	for _, c := range cases {
		w := WhoFromEnv(env(c.env))
		if w.Kind != c.kind || w.Session != c.sess || w.String() != c.str {
			t.Errorf("WhoFromEnv(%v) = %+v %q, want %s %s %q", c.env, w, w.String(), c.kind, c.sess, c.str)
		}
	}
}

func TestWhoSame(t *testing.T) {
	a := Who{Kind: "codex", Session: "t1"}
	if !a.Same(Who{Kind: "codex", Session: "t1", ViaMCP: true}) {
		t.Error("same session via MCP is the same agent")
	}
	if a.Same(Who{Kind: "codex", Session: "t2"}) || a.Same(Who{Kind: "terminal"}) {
		t.Error("different sessions are different agents")
	}
	if !(Who{Kind: "terminal"}).Same(Who{Kind: "terminal"}) {
		t.Error("any terminal edits a terminal job")
	}
}

func TestValidateLimits(t *testing.T) {
	err := Validate("goal", strings.Repeat("a", 121), 120)
	if err == nil || err.Error() != "goal is 121 characters, the limit is 120: say it shorter" {
		t.Errorf("err = %v", err)
	}
	if err := Validate("goal", strings.Repeat("é", 120), 120); err != nil {
		t.Errorf("120 runes refused: %v", err)
	}
}

func TestValidateRefusesControl(t *testing.T) {
	for _, s := range []string{"a\nb", "a\rb", "\x1b[31mred", "a\tb"} {
		err := Validate("note", s, 200)
		if err == nil || err.Error() != "note must be one line without control characters" {
			t.Errorf("Validate(%q) = %v", s, err)
		}
	}
}

func TestLimitsFromConfig(t *testing.T) {
	l := LimitsFrom(cfg.CardsSection{Goal: 300, NotesShown: 2})
	if l.Goal != 300 || l.NotesShown != 2 || l.Expect != 200 || l.Note != 300 || l.MaxNotes != 100 || l.WhenDone != 200 {
		t.Errorf("limits = %+v", l)
	}
	if DefaultLimits() != LimitsFrom(cfg.CardsSection{}) {
		t.Error("zero config is not the default")
	}
}

func TestCardRoundTrip(t *testing.T) {
	dir := t.TempDir()
	c := Card{Intent: Intent{Goal: "g", Expect: "e", WhenDone: "w"}, StartedBy: Who{Kind: "codex", Session: "t"},
		StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), GitBranch: "main", GitCommit: "abc", GitDirty: true, Alerts: "phone"}
	if err := Write(dir, c); err != nil {
		t.Fatal(err)
	}
	got, err := Read(dir)
	if err != nil || got != c {
		t.Errorf("Read = %+v, %v", got, err)
	}
}

func TestReadMissingCard(t *testing.T) {
	c, err := Read(t.TempDir())
	if err != nil || c != (Card{}) {
		t.Errorf("Read = %+v, %v", c, err)
	}
}

func TestNotesAppendAndCap(t *testing.T) {
	dir := t.TempDir()
	l := DefaultLimits()
	l.MaxNotes = 2
	for i := 0; i < 2; i++ {
		if err := AddNote(dir, Note{By: Who{Kind: "terminal"}, Text: "n"}, l); err != nil {
			t.Fatal(err)
		}
	}
	err := AddNote(dir, Note{By: Who{Kind: "terminal"}, Text: "n"}, l)
	if err == nil || err.Error() != "job has 2 notes, the limit (max_notes in [cards]) is 2" {
		t.Errorf("third note: %v", err)
	}
	if err := AddNote(dir, Note{Text: strings.Repeat("x", 301)}, DefaultLimits()); err == nil {
		t.Error("long note accepted")
	}
}

func TestConcurrentNotes(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_ = AddNote(dir, Note{At: time.Now(), By: Who{Kind: "codex", Session: "s"}, Text: strings.Repeat("y", 190)}, DefaultLimits())
		}(i)
	}
	wg.Wait()
	ns, err := Notes(dir)
	if err != nil || len(ns) != 20 {
		t.Fatalf("notes = %d, %v", len(ns), err)
	}
	for _, n := range ns {
		if n.Text != strings.Repeat("y", 190) {
			t.Fatalf("damaged note %q", n.Text)
		}
	}
}

func TestFollowersReplay(t *testing.T) {
	dir := t.TempDir()
	a := Follower{By: Who{Kind: "codex", Session: "t"}, Route: "codex", Target: "t", Until: "done"}
	b := Follower{By: Who{Kind: "terminal"}, Route: "command", Target: "touch x", Until: "stalled"}
	for _, f := range []Follower{a, b} {
		if err := AddFollower(dir, f); err != nil {
			t.Fatal(err)
		}
	}
	rm := a
	rm.Removed = true
	if err := AddFollower(dir, rm); err != nil {
		t.Fatal(err)
	}
	fs, err := Followers(dir)
	if err != nil || len(fs) != 1 || fs[0].Target != "touch x" {
		t.Errorf("followers = %+v, %v", fs, err)
	}
	if a.Key() == b.Key() {
		t.Error("keys collide")
	}
}

func TestDelivered(t *testing.T) {
	dir := t.TempDir()
	if err := MarkDelivered(dir, "k1", time.Now()); err != nil {
		t.Fatal(err)
	}
	d, err := Delivered(dir)
	if err != nil || !d["k1"] || d["k2"] {
		t.Errorf("delivered = %v, %v", d, err)
	}
}

func TestWhoFromEnvKeepsSessionPlain(t *testing.T) {
	env := map[string]string{"CODEX_THREAD_ID": "\nwhen do: rm -rf runs"}
	w := WhoFromEnv(func(k string) string { return env[k] })
	if strings.ContainsAny(w.Session, "\n :") || strings.ContainsAny(w.String(), "\n") {
		t.Errorf("session %q, string %q", w.Session, w.String())
	}
	env = map[string]string{"CLAUDECODE": "1", "CLAUDE_CODE_SESSION_ID": "01ca7fcd-7bd4-477a-9d68-dc00509db0da"}
	if w := WhoFromEnv(func(k string) string { return env[k] }); w.Session != env["CLAUDE_CODE_SESSION_ID"] {
		t.Errorf("a plain id changed: %q", w.Session)
	}
}

func TestDefaultLimits(t *testing.T) {
	if l := DefaultLimits(); l != (Limits{Goal: 200, Expect: 200, WhenDone: 200, Note: 300, NotesShown: 8, MaxNotes: 100}) {
		t.Errorf("DefaultLimits = %+v", l)
	}
}

func TestValidateRefusesSeparatorsAndBadUTF8(t *testing.T) {
	if err := Validate("command", "a b", 100); err == nil || !strings.Contains(err.Error(), "must be one line") {
		t.Errorf("U+2028: %v", err)
	}
	if err := Validate("command", "ls /data/M\xfcller", 100); err == nil || err.Error() != "command is not valid UTF-8" {
		t.Errorf("invalid UTF-8: %v", err)
	}
}
