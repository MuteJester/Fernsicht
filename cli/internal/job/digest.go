package job

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	digestLineMax   = 300
	digestTailLines = 10
	digestSep       = " · "
)

// FormatDuration renders d compactly: 4s, 1m25s, 38m, 1h12m, 2d3h.
// Under 10 minutes it keeps the seconds, where a floored minute would
// be off by up to half.
func FormatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < 10*time.Minute:
		if s := int(d % time.Minute / time.Second); s > 0 {
			return fmt.Sprintf("%dm%ds", int(d/time.Minute), s)
		}
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%dm", int(d/time.Hour), int(d%time.Hour/time.Minute))
	}
	return fmt.Sprintf("%dd%dh", int(d/(24*time.Hour)), int(d%(24*time.Hour)/time.Hour))
}

// FormatTimeout renders a wait timeout to the second: 1m40s, 9m, 2h, 1h30m.
func FormatTimeout(d time.Duration) string {
	s := d.Round(time.Second).String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// FirstLine is s up to its first newline.
func FirstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// FormatCount renders n with thousands separators: 6,301.
func FormatCount(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

func secs(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// DisplayPercent is the percent shown for progress fraction f of a job
// in state st: rounded, but capped at 99 until the job is terminal, so
// a running job never reads 100%.
func DisplayPercent(f float64, st State) int {
	p := int(f*100 + 0.5)
	if p > 99 && f < 1 && !st.Terminal() {
		return 99
	}
	return p
}

// ProgressText is "63%", or "1,234 row" for a bare counter with no
// total, where a percentage would be a meaningless 0%.
func ProgressText(p *Progress, st State) string {
	if p.Total <= 0 && p.Fraction == 0 && p.N > 0 {
		return strings.TrimSpace(FormatCount(p.N) + " " + p.Unit)
	}
	return fmt.Sprintf("%d%%", DisplayPercent(p.Fraction, st))
}

// Digest renders the short status text for an assessed record.
func Digest(rec Record, localHost string, now time.Time) string {
	var lines []string
	add := func(s string) { lines = append(lines, cleanLine(s)) }
	head := fmt.Sprintf("job %d %q", rec.ID, rec.DisplayName())
	p := rec.Progress
	elapsed := FormatDuration(secs(rec.ElapsedSec))
	quiet := now.Sub(rec.StartedAt)
	if rec.LastOutputAt != nil {
		quiet = now.Sub(*rec.LastOutputAt)
	}
	at := ""
	if p != nil {
		at = " at " + ProgressText(p, rec.State)
	}

	var progSeg []string
	if p != nil {
		seg := ProgressText(p, rec.State)
		if p.Total > 0 {
			count := FormatCount(p.N) + "/" + FormatCount(p.Total)
			if p.Unit != "" {
				count += " " + p.Unit
			}
			seg += " (" + count + ")"
		}
		progSeg = append(progSeg, seg)
	}

	switch {
	case rec.State == StateRunning || rec.State == StateStarting:
		parts := []string{head}
		switch {
		case rec.Stalled:
			parts = append(parts, "STALLED")
			parts = append(parts, progSeg...)
			if p != nil && p.Fraction < 1 { // see Assess
				parts = append(parts, "no progress for "+FormatDuration(now.Sub(p.UpdatedAt)))
			} else {
				parts = append(parts, "no output for "+FormatDuration(quiet))
			}
		case rec.BusySilent:
			parts = append(parts, "BUSY, SILENT")
			parts = append(parts, progSeg...)
			parts = append(parts, fmt.Sprintf("no output for %s, CPU busy: check fernsicht logs %d", FormatDuration(quiet), rec.ID))
		case rec.Busy:
			parts = append(parts, "running")
			parts = append(parts, progSeg...)
			parts = append(parts, "quiet for "+FormatDuration(quiet)+", CPU busy")
		case p != nil:
			parts = append(parts, "running")
			parts = append(parts, progSeg...)
			if p.RatePerSec != nil {
				rate := fmt.Sprintf("%.1f ", *p.RatePerSec)
				if p.Unit != "" {
					rate += p.Unit
				} else {
					rate = strings.TrimSuffix(rate, " ")
				}
				parts = append(parts, rate+"/s")
			}
			if p.EtaSec != nil {
				parts = append(parts, "ETA "+FormatDuration(secs(*p.EtaSec)))
			}
		default:
			parts = append(parts, "running", "no progress reported")
		}
		add(strings.Join(parts, digestSep))
		l2 := []string{"elapsed " + elapsed}
		if p != nil {
			l2 = append(l2, "last progress "+FormatDuration(now.Sub(p.UpdatedAt))+" ago")
		} else {
			l2 = append(l2, "last output "+FormatDuration(quiet)+" ago")
		}
		if rec.Host != "" && rec.Host != localHost {
			l2 = append(l2, "host "+rec.Host)
		}
		add(strings.Join(l2, digestSep))
		return strings.Join(lines, "\n")

	case rec.State == StateSucceeded:
		parts := append([]string{head, "succeeded"}, progSeg...)
		parts = append(parts, "took "+elapsed)
		add(strings.Join(parts, digestSep))
		addLog(&lines, rec)
		return strings.Join(lines, "\n")

	case rec.State == StateFailed:
		what := "FAILED"
		if rec.Exit != nil {
			what = fmt.Sprintf("FAILED (exit %d)", rec.Exit.Code)
			if rec.Exit.Signal != nil {
				what = fmt.Sprintf("FAILED (exit %d, signal %d)", rec.Exit.Code, *rec.Exit.Signal)
			}
		}
		add(head + digestSep + what + " after " + elapsed + at)
		if rec.Error != "" {
			add("error: " + rec.Error)
		}
	case rec.State == StateCanceled:
		add(head + digestSep + "canceled after " + elapsed + at)
	case rec.State == StateLost:
		hb := FormatDuration(now.Sub(rec.HeartbeatAt))
		add(head + digestSep + "LOST (supervisor gone, last heartbeat " + hb + " ago)" + at)
	default:
		add(head + digestSep + string(rec.State))
	}

	if len(rec.Errors) > 0 {
		add("errors:")
		for _, e := range rec.Errors {
			add(fmt.Sprintf("  %d: %s", e.Line, e.Text))
		}
	}
	if len(rec.Tail) > 0 {
		tail := rec.Tail
		if len(tail) > digestTailLines {
			tail = tail[len(tail)-digestTailLines:]
		}
		add("last lines:")
		for _, l := range tail {
			add("  " + l)
		}
	}
	addLog(&lines, rec)
	return strings.Join(lines, "\n")
}

func addLog(lines *[]string, rec Record) {
	if rec.LogPath != "" {
		*lines = append(*lines, cleanLine(fmt.Sprintf("log: %s (%d lines)", rec.LogPath, rec.LogLines)))
	}
}

// barRun is a drawn progress bar: a block glyph followed by three or
// more block glyphs or padding spaces. It costs many bytes and says
// nothing the percentage next to it does not.
var barRun = regexp.MustCompile(`[\x{2580}-\x{259F}][\x{2580}-\x{259F} ]{3,}`)

// cleanLine makes s a single valid-UTF-8 line of at most 300 runes,
// with drawn progress bars collapsed to "…".
func cleanLine(s string) string {
	s = strings.ToValidUTF8(s, "�")
	s = barRun.ReplaceAllString(s, "…")
	s = strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' || r == 0x7f {
			return -1
		}
		return r
	}, s)
	return truncateRunes(s, digestLineMax)
}
