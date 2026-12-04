package notify

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/MuteJester/fernsicht/cli/internal/cfg"
)

func TestNewTopic(t *testing.T) {
	re := regexp.MustCompile(`^fernsicht-[a-z2-7]{26}$`)
	seen := map[string]bool{}
	for range 100 {
		tp := NewTopic()
		if !re.MatchString(tp) {
			t.Fatalf("topic %q", tp)
		}
		if seen[tp] {
			t.Fatalf("repeated topic %q", tp)
		}
		seen[tp] = true
	}
}

func TestSetConfigKeys(t *testing.T) {
	kv := map[string]string{"ntfy_url": TOMLString("https://ntfy.sh/t1")}
	cases := []struct{ name, before, after string }{
		{"new file", "", "[notify]\nntfy_url = \"https://ntfy.sh/t1\"\n"},
		{"append table", "[jobs]\nstall_after = \"5m\"\n",
			"[jobs]\nstall_after = \"5m\"\n\n[notify]\nntfy_url = \"https://ntfy.sh/t1\"\n"},
		{"no trailing newline", "[jobs]\nstall_after = \"5m\"",
			"[jobs]\nstall_after = \"5m\"\n\n[notify]\nntfy_url = \"https://ntfy.sh/t1\"\n"},
		{"replace key", "# top\n[notify]\non = [\"failed\"]\nntfy_url = \"https://old/x\" # mine\ndesktop = true\n",
			"# top\n[notify]\non = [\"failed\"]\nntfy_url = \"https://ntfy.sh/t1\"\ndesktop = true\n"},
		{"insert inside table", "[notify]\ndesktop = true\n[jobs]\nstall_after = \"5m\"\n",
			"[notify]\nntfy_url = \"https://ntfy.sh/t1\"\ndesktop = true\n[jobs]\nstall_after = \"5m\"\n"},
		{"crlf kept", "[jobs]\r\nstall_after = \"5m\"\r\n",
			"[jobs]\r\nstall_after = \"5m\"\r\n\r\n[notify]\r\nntfy_url = \"https://ntfy.sh/t1\"\r\n"},
	}
	for _, c := range cases {
		dir := filepath.Join(t.TempDir(), "sub")
		p := filepath.Join(dir, "config.toml")
		if c.before != "" {
			_ = os.MkdirAll(dir, 0o755)
			if err := os.WriteFile(p, []byte(c.before), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := SetConfigKeys(p, kv); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got, _ := os.ReadFile(p)
		if string(got) != c.after {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.after)
		}
		f, err := cfg.Load(p)
		if err != nil || f.Notify.NtfyURL != "https://ntfy.sh/t1" {
			t.Errorf("%s: parse %v %+v", c.name, err, f)
		}
	}
}

func TestSetConfigKeysSeveralKeysStable(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.toml")
	kv := map[string]string{"ntfy_url": TOMLString("u"), "desktop": "true"}
	if err := SetConfigKeys(p, kv); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	if string(got) != "[notify]\ndesktop = true\nntfy_url = \"u\"\n" {
		t.Errorf("got %q", got)
	}
}

func TestTOMLString(t *testing.T) {
	if got := TOMLString(`a"b\c`); got != `"a\"b\\c"` {
		t.Errorf("got %s", got)
	}
	if !strings.HasPrefix(TOMLString("x"), `"`) {
		t.Error("not quoted")
	}
}

// An edit SetConfigKeys can't make safely is refused and leaves the
// file as it was, rather than writing a config that no longer parses
// or that silently lacks the key.
func TestSetConfigKeysRefusesUnsafeEdits(t *testing.T) {
	kv := map[string]string{"ntfy_url": TOMLString("https://ntfy.sh/t1")}
	for _, before := range []string{
		"[notify]\n\"ntfy_url\" = \"https://old/x\"\n",
		"[notify]\ncommand = \"\"\"\nntfy_url = 1\n\"\"\"\n",
	} {
		p := filepath.Join(t.TempDir(), "c.toml")
		if err := os.WriteFile(p, []byte(before), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := SetConfigKeys(p, kv); err == nil {
			t.Errorf("%q: no error", before)
		}
		if got, _ := os.ReadFile(p); string(got) != before {
			t.Errorf("%q: file changed to %q", before, got)
		}
	}
}

func TestSetConfigKeysSpacedHeader(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.toml")
	if err := os.WriteFile(p, []byte("[ notify ]\ndesktop = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SetConfigKeys(p, map[string]string{"ntfy_url": TOMLString("u")}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	if string(got) != "[ notify ]\nntfy_url = \"u\"\ndesktop = true\n" {
		t.Errorf("got %q", got)
	}
}
