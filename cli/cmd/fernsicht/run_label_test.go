package main

import (
	"testing"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

func TestDefaultLabel(t *testing.T) {
	cases := []struct {
		name     string
		explicit string
		args     []string
		want     string
	}{
		{"explicit wins", "mine", []string{"x"}, "mine"},
		{"joined", "", []string{"python", "train.py"}, "python train.py"},
		{"multi-line python -c collapses", "", []string{"python3", "-c", "import time,sys\nfor i in range(30):\n    print(i)\n\tsys.exit(1)"},
			"python3 -c import time,sys for i in range(30): print(i) s..."},
		{"long is cut to 60", "", []string{"echo", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
			"echo aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa..."},
		{"cut keeps utf-8 valid", "", []string{"echo", "ééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééé"},
			"echo éééééééééééééééééééééééééééééééééééééééééééééééééééé..."},
	}
	cases = append(cases, []struct {
		name     string
		explicit string
		args     []string
		want     string
	}{
		{"script path shortened", "", []string{"python3", "/tmp/x/y/train.py", "--epochs", "5"}, "python3 train.py --epochs 5"},
		{"relative script", "", []string{"./run.sh"}, "run.sh"},
		{"-c script with spaces kept", "", []string{"bash", "-c", "echo a/b"}, "bash -c echo a/b"},
	}...)
	for _, tc := range cases {
		if got := defaultLabel(tc.explicit, tc.args); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestTerminalExitCode(t *testing.T) {
	failed := func(code int, msg string) job.Record {
		return job.Record{State: job.StateFailed, Exit: &job.Exit{Code: code}, Error: msg}
	}
	cases := []struct {
		rec  job.Record
		want int
	}{
		{job.Record{State: job.StateSucceeded, Exit: &job.Exit{}}, 0},
		{failed(3, ""), 1},
		{failed(254, "exec: not found"), 254},
		{failed(255, "supervisor: job recording unavailable"), 255},
		{failed(255, ""), 1}, // the command itself exited 255
		{job.Record{State: job.StateCanceled}, 2},
	}
	for _, c := range cases {
		if got := terminalExitCode(c.rec); got != c.want {
			t.Errorf("%+v: got %d, want %d", c.rec, got, c.want)
		}
	}
}
