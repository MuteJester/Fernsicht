package job

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// LogLine is one committed log line. No is 0 for the omitted-lines marker.
type LogLine struct {
	No   int64
	Text string
}

func readSegment(path string, first int64) ([]LogLine, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64<<10)
	var out []LogLine
	no := first
	for {
		s, err := r.ReadString('\n')
		if err != nil && err != io.EOF {
			return out, err
		}
		if strings.HasSuffix(s, "\n") {
			out = append(out, LogLine{No: no, Text: strings.TrimSuffix(s, "\n")})
			no++
		}
		if err == io.EOF {
			return out, nil
		}
	}
}

// readAll returns head + tail segments, and the count of dropped lines.
func readAll(jobDir string) ([]LogLine, []LogLine, int64, error) {
	head, err := readSegment(filepath.Join(jobDir, headFile), 1)
	if err != nil {
		return nil, nil, 0, err
	}
	matches, _ := filepath.Glob(filepath.Join(jobDir, "output.tail.*.log"))
	type seg struct {
		first int64
		path  string
	}
	var segs []seg
	for _, m := range matches {
		n := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(m), "output.tail."), ".log")
		if v, err := strconv.ParseInt(n, 10, 64); err == nil {
			segs = append(segs, seg{v, m})
		}
	}
	sort.Slice(segs, func(i, j int) bool { return segs[i].first < segs[j].first })
	var tail []LogLine
	for _, s := range segs {
		ls, err := readSegment(s.path, s.first)
		if err != nil {
			return nil, nil, 0, err
		}
		tail = append(tail, ls...)
	}
	var dropped int64
	if len(tail) > 0 {
		dropped = tail[0].No - int64(len(head)) - 1
		if dropped < 0 {
			dropped = 0
		}
	}
	return head, tail, dropped, nil
}

// ReadLog returns the job's log. tail <= 0 means all lines; grep (if non-nil)
// filters first, then tail applies. The omitted-lines marker (No 0) is
// included only when grep is nil.
func ReadLog(jobDir string, tail int, grep *regexp.Regexp) ([]LogLine, error) {
	head, tl, dropped, err := readAll(jobDir)
	if err != nil {
		return nil, err
	}
	all := make([]LogLine, 0, len(head)+len(tl)+1)
	all = append(all, head...)
	if dropped > 0 && grep == nil {
		all = append(all, LogLine{No: 0, Text: fmt.Sprintf("[fernsicht: %d lines omitted]", dropped)})
	}
	all = append(all, tl...)
	if grep != nil {
		f := all[:0:0]
		for _, l := range all {
			if grep.MatchString(l.Text) {
				f = append(f, l)
			}
		}
		all = f
	}
	if tail > 0 && len(all) > tail {
		all = all[len(all)-tail:]
	}
	return all, nil
}

// ReadLogFrom returns real lines numbered greater than afterLine.
func ReadLogFrom(jobDir string, afterLine int64) ([]LogLine, error) {
	head, tl, _, err := readAll(jobDir)
	if err != nil {
		return nil, err
	}
	var out []LogLine
	for _, l := range append(head, tl...) {
		if l.No > afterLine {
			out = append(out, l)
		}
	}
	return out, nil
}
