package notify

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// NewTopic returns a fresh ntfy topic name: "fernsicht-" plus 26
// base32 characters (130 random bits). Anyone who knows a topic can
// read it, so it must not be guessable.
func NewTopic() string {
	b := make([]byte, 17)
	if _, err := rand.Read(b); err != nil {
		panic("notify: crypto/rand: " + err.Error())
	}
	s := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
	return "fernsicht-" + s[:26]
}

// TOMLString renders s as a TOML basic string.
func TOMLString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

var (
	tableHeader  = regexp.MustCompile(`^\s*\[`)
	notifyHeader = regexp.MustCompile(`^\s*\[\s*notify\s*\]\s*(#.*)?$`)
)

// SetConfigKeys sets keys of the [notify] table in the TOML file at
// path, keeping every other byte. A key already in the table has its
// line replaced; a missing key goes right after the [notify] header;
// a missing table is appended. Values are TOML literals (see
// TOMLString). The file and its directory are created when missing,
// and the write is atomic. An edit whose result does not read back with
// exactly these values (a quoted key, a key inside a multi-line string)
// is refused and the file left alone.
func SetConfigKeys(path string, kv map[string]string) error {
	out, err := editConfig(path, kv)
	if err != nil {
		return err
	}
	if err := checkEdit(out, kv); err != nil {
		return fmt.Errorf("could not edit [notify] in %s safely (%v); set it by hand", path, err)
	}
	return writeAtomic(path, out)
}

// checkEdit reports whether text parses and its [notify] table holds kv.
func checkEdit(text string, kv map[string]string) error {
	var doc map[string]any
	if _, err := toml.Decode(text, &doc); err != nil {
		return err
	}
	table, _ := doc["notify"].(map[string]any)
	for k, v := range kv {
		var want map[string]any
		if _, err := toml.Decode("v = "+v, &want); err != nil {
			return err
		}
		if !reflect.DeepEqual(table[k], want["v"]) {
			return fmt.Errorf("%s did not take", k)
		}
	}
	return nil
}

func editConfig(path string, kv map[string]string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	text := string(data)
	eol := "\n"
	if i := strings.IndexByte(text, '\n'); i > 0 && text[i-1] == '\r' {
		eol = "\r\n"
	}
	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	header, end := -1, len(lines)
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		if header < 0 {
			if notifyHeader.MatchString(t) {
				header = i
			}
			continue
		}
		if tableHeader.MatchString(ln) {
			end = i
			break
		}
	}

	if header < 0 {
		var b strings.Builder
		b.WriteString(text)
		if text != "" {
			if !strings.HasSuffix(text, "\n") {
				b.WriteString(eol)
			}
			b.WriteString(eol)
		}
		b.WriteString("[notify]" + eol)
		for _, k := range keys {
			b.WriteString(k + " = " + kv[k] + eol)
		}
		return b.String(), nil
	}

	var missing []string
	for _, k := range keys {
		re := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(k) + `\s*=`)
		found := false
		for i := header + 1; i < end; i++ {
			if re.MatchString(lines[i]) {
				lines[i] = k + " = " + kv[k] + eol
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, k+" = "+kv[k]+eol)
		}
	}
	if !strings.HasSuffix(lines[header], "\n") {
		lines[header] += eol
	}
	out := append(append(append([]string{}, lines[:header+1]...), missing...), lines[header+1:]...)
	return strings.Join(out, ""), nil
}

func writeAtomic(path, content string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".config-*.toml")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if info, err := os.Stat(path); err == nil {
		_ = os.Chmod(tmp, info.Mode().Perm())
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
