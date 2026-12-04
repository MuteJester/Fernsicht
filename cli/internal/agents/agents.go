// Package agents writes the instructions that teach coding agents to run
// long commands as fernsicht jobs, into AGENTS.md (or GEMINI.md, ...).
package agents

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The markers fence the block so that Install can replace it in place.
const (
	StartMarker = "<!-- fernsicht:start -->"
	EndMarker   = "<!-- fernsicht:end -->"
)

const body = `## Long-running commands (fernsicht)

- If your tool runs background commands and the job can end within this session, run ` + "`fernsicht run --digest --name <name> -- <cmd>`" + ` as one: you get a short digest instead of the full output when it ends.
- Otherwise run any command expected to take more than ~2 minutes as a job: ` + "`fernsicht run -d --name <name> -- <cmd>`" + `. It keeps running if this session ends.
- Then wait with ` + "`fernsicht wait <name>`" + `, run as a background command if your tool can; in the foreground pass a ` + "`--timeout`" + ` shorter than your shell tool's limit (for example ` + "`--timeout 100s`" + `). Never poll with ` + "`sleep`" + ` or re-read logs in a loop.
- ` + "`wait`" + ` prints a short digest and exits 0 succeeded, 1 failed, 2 canceled or lost, 3 stalled, 4 still running at the timeout (call it again).
- For details use ` + "`fernsicht status <name>`" + ` or ` + "`fernsicht logs <name> --errors`" + ` (or ` + "`--tail 50`" + `); never print the whole log.
- At session start, run ` + "`fernsicht ls`" + ` to see jobs from earlier sessions.
`

// Snippet is the marked instruction block, ending in a newline.
func Snippet() string {
	return StartMarker + "\n" + body + EndMarker + "\n"
}

// Install puts the snippet into the file at path: it creates the file,
// appends the block after one blank line, or replaces an existing block.
// Everything outside the block is kept byte for byte, including CRLF line
// endings. changed is false when the file already holds the current block.
// A file with a broken block (a lone or repeated marker) is not written.
func Install(path string) (changed bool, err error) {
	path = resolveLink(path)
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	s := string(old)
	nl := "\n"
	if strings.Contains(s, "\r\n") {
		nl = "\r\n"
	}
	blk := strings.ReplaceAll(Snippet(), "\n", nl)

	starts, ends := strings.Count(s, StartMarker), strings.Count(s, EndMarker)
	i, j := strings.Index(s, StartMarker), strings.Index(s, EndMarker)
	var next string
	switch {
	case starts == 0 && ends == 0:
		next = s
		if next != "" {
			if !strings.HasSuffix(next, nl) {
				next += nl
			}
			if !strings.HasSuffix(next, nl+nl) {
				next += nl
			}
		}
		next += blk
	case starts == 1 && ends == 1 && i < j:
		end := j + len(EndMarker)
		if strings.HasPrefix(s[end:], "\r\n") {
			end += 2
		} else if strings.HasPrefix(s[end:], "\n") {
			end++
		}
		next = s[:i] + blk + s[end:]
	default:
		return false, fmt.Errorf("%s has a broken fernsicht block (%d start and %d end markers); fix or remove it, then run this again", path, starts, ends)
	}
	if next == s {
		return false, nil
	}
	return true, writeAtomic(path, []byte(next))
}

// resolveLink returns the file a symlink points to, so that installing
// into CLAUDE.md -> AGENTS.md updates AGENTS.md and keeps the link.
func resolveLink(path string) string {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return path
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	target, err := os.Readlink(path) // dangling: create the target
	if err != nil {
		return path
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	return target
}

// writeAtomic replaces path through a temp file in the same directory,
// keeping the old file's permissions.
func writeAtomic(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".fernsicht-agents-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
