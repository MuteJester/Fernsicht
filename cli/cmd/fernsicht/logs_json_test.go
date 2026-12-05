package main

import (
	"testing"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

func TestLogsJSONMarksOmittedLines(t *testing.T) {
	got := string(logsJSON(3, []job.LogLine{{No: 1, Text: "a"}, {No: 0, Text: "[fernsicht: 340 lines omitted]"}, {No: 342, Text: "b"}}))
	want := `{"job":3,"lines":[{"line":1,"text":"a"},{"omitted":340},{"line":342,"text":"b"}]}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
