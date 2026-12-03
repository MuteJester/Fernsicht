package job

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

type feedStep struct {
	text string
	b    byte
}

func feedAll(t *testing.T, w *LogWriter, steps []feedStep) []LogLine {
	t.Helper()
	var got []LogLine
	for _, s := range steps {
		if line, no, ok := w.Feed(s.text, s.b); ok {
			got = append(got, LogLine{No: no, Text: line})
		}
	}
	return got
}

func TestFeedCollapsesCarriageReturnRedraws(t *testing.T) {
	w, err := NewLogWriter(t.TempDir(), DefaultLogCap)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	got := feedAll(t, w, []feedStep{{"", '\r'}, {"10%", '\r'}, {"50%", '\r'}, {"100%", '\n'}, {"done", '\n'}})
	want := []LogLine{{1, "100%"}, {2, "done"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestFeedCRLFCommitsPending(t *testing.T) {
	w, _ := NewLogWriter(t.TempDir(), DefaultLogCap)
	defer w.Close()
	got := feedAll(t, w, []feedStep{{"abc", '\r'}, {"", '\n'}})
	if !reflect.DeepEqual(got, []LogLine{{1, "abc"}}) {
		t.Fatalf("got %v", got)
	}
}

func TestFeedEOFCommitsPending(t *testing.T) {
	w, _ := NewLogWriter(t.TempDir(), DefaultLogCap)
	defer w.Close()
	got := feedAll(t, w, []feedStep{{"50%", '\r'}, {"", 0}})
	if !reflect.DeepEqual(got, []LogLine{{1, "50%"}}) {
		t.Fatalf("got %v", got)
	}
}

func TestFeedOverflowThenNewline(t *testing.T) {
	w, _ := NewLogWriter(t.TempDir(), DefaultLogCap)
	defer w.Close()
	got := feedAll(t, w, []feedStep{{"trunc", 0}, {"", '\n'}})
	if !reflect.DeepEqual(got, []LogLine{{1, "trunc"}}) {
		t.Fatalf("got %v", got)
	}
	if w.Lines() != 1 {
		t.Fatalf("lines=%d", w.Lines())
	}
}

func TestCapKeepsHeadAndRecentTail(t *testing.T) {
	dir := t.TempDir()
	w, err := NewLogWriter(dir, 4000)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 1000; i++ {
		w.Feed(fmt.Sprintf("line-%04d", i), '\n')
	}
	w.Close()
	if w.Dropped() <= 0 || w.Lines() != 1000 {
		t.Fatalf("dropped=%d lines=%d", w.Dropped(), w.Lines())
	}
	got, err := ReadLog(dir, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != (LogLine{1, "line-0001"}) {
		t.Fatalf("first %v", got[0])
	}
	if last := got[len(got)-1]; last != (LogLine{1000, "line-1000"}) {
		t.Fatalf("last %v", last)
	}
	markers := 0
	for i, l := range got {
		if l.No == 0 {
			markers++
			if l.Text != fmt.Sprintf("[fernsicht: %d lines omitted]", w.Dropped()) {
				t.Fatalf("marker %q", l.Text)
			}
			if got[i-1].No+1+w.Dropped() != got[i+1].No {
				t.Fatalf("gap mismatch around marker")
			}
		} else if l.Text != fmt.Sprintf("line-%04d", l.No) {
			t.Fatalf("line %d has text %q", l.No, l.Text)
		}
	}
	if markers != 1 {
		t.Fatalf("markers=%d", markers)
	}
	tails, _ := filepath.Glob(filepath.Join(dir, "output.tail.*.log"))
	if len(tails) > 2 {
		t.Fatalf("too many tail segments: %v", tails)
	}
	var total int64
	for _, f := range append(tails, filepath.Join(dir, "output.log")) {
		st, _ := os.Stat(f)
		total += st.Size()
	}
	if total > 4000+100 {
		t.Fatalf("total size %d exceeds cap", total)
	}
}

func TestInvalidUTF8AndNULSanitised(t *testing.T) {
	dir := t.TempDir()
	w, _ := NewLogWriter(dir, DefaultLogCap)
	w.Feed("ok\xff\x00x", '\n')
	w.Close()
	got, _ := ReadLog(dir, 0, nil)
	if len(got) != 1 || !utf8.ValidString(got[0].Text) || got[0].Text != "ok��x" {
		t.Fatalf("got %v", got)
	}
}

func TestReadLogTailGrepAndFrom(t *testing.T) {
	dir := t.TempDir()
	w, _ := NewLogWriter(dir, DefaultLogCap)
	for i := 1; i <= 10; i++ {
		w.Feed(fmt.Sprintf("l%d", i), '\n')
	}
	w.Close()
	got, _ := ReadLog(dir, 3, nil)
	if len(got) != 3 || got[0].No != 8 {
		t.Fatalf("tail: %v", got)
	}
	got, _ = ReadLog(dir, 2, regexp.MustCompile(`[2468]$`))
	if len(got) != 2 || got[0].Text != "l6" || got[1].Text != "l8" {
		t.Fatalf("grep+tail: %v", got)
	}
	got, _ = ReadLogFrom(dir, 8)
	if len(got) != 2 || got[0].No != 9 {
		t.Fatalf("from: %v", got)
	}
}

func TestReadLogMissingAndLongLine(t *testing.T) {
	dir := t.TempDir()
	if got, err := ReadLog(dir, 0, nil); err != nil || len(got) != 0 {
		t.Fatalf("missing: %v %v", got, err)
	}
	w, _ := NewLogWriter(dir, DefaultLogCap)
	w.Feed(strings.Repeat("a", 1<<20), '\n')
	w.Close()
	got, err := ReadLog(dir, 0, nil)
	if err != nil || len(got) != 1 || len(got[0].Text) != 1<<20 {
		t.Fatalf("long line: %v", err)
	}
}

func TestLogWriterErrSticky(t *testing.T) {
	dir := t.TempDir()
	w, _ := NewLogWriter(dir, DefaultLogCap)
	w.Feed("ok", '\n')
	if w.Err() != nil {
		t.Fatal("unexpected err")
	}
	w.head.Close() // force subsequent writes to fail
	w.Feed("bad", '\n')
	first := w.Err()
	if first == nil {
		t.Fatal("want error after failed write")
	}
	w.Feed("bad2", '\n')
	if w.Err() != first {
		t.Fatal("error not sticky")
	}
}
