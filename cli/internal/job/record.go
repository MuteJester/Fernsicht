// Package job defines the on-disk job record and store used by
// `fernsicht run` and its readers. See docs/job-format.md.
package job

import "time"

// Schema is the job.json schema version. Fields are only ever added.
const Schema = 1

// State is the lifecycle state of a job.
type State string

const (
	StateStarting  State = "starting"
	StateRunning   State = "running"
	StateSucceeded State = "succeeded"
	StateFailed    State = "failed"
	StateCanceled  State = "canceled"
	StateLost      State = "lost" // read-time only
)

// Terminal reports whether the state is final.
func (s State) Terminal() bool {
	switch s {
	case StateSucceeded, StateFailed, StateCanceled, StateLost:
		return true
	}
	return false
}

// Progress is the latest parsed progress. UpdatedAt is the last time
// progress advanced.
type Progress struct {
	Fraction   float64   `json:"fraction"`
	N          int       `json:"n"`
	Total      int       `json:"total"`
	Unit       string    `json:"unit"`
	RatePerSec *float64  `json:"rate_per_sec"`
	EtaSec     *float64  `json:"eta_sec"`
	Source     string    `json:"source"`
	Task       string    `json:"task"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Exit is how the wrapped command ended.
type Exit struct {
	Code   int  `json:"code"`
	Signal *int `json:"signal"`
}

// ErrorLine is a spotted error line in the output.
type ErrorLine struct {
	Line int64  `json:"line"`
	Text string `json:"text"`
}

// Record is the content of job.json.
type Record struct {
	Schema  int      `json:"schema"`
	ID      int      `json:"id"`
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Command []string `json:"command"`
	Cwd     string   `json:"cwd"`
	Host    string   `json:"host"`

	PID           int `json:"pid"`
	SupervisorPID int `json:"supervisor_pid"`

	State           State   `json:"state"`
	Stalled         bool    `json:"stalled"`
	ProgressStalled bool    `json:"progress_stalled"`
	StallWindowSec  float64 `json:"stall_window_sec"`
	Seen            bool    `json:"seen"`

	StartedAt   time.Time  `json:"started_at"`
	EndedAt     *time.Time `json:"ended_at"`
	HeartbeatAt time.Time  `json:"heartbeat_at"`
	ElapsedSec  float64    `json:"elapsed_sec"`

	Progress     *Progress  `json:"progress"`
	LastOutputAt *time.Time `json:"last_output_at"`
	QuietForSec  float64    `json:"quiet_for_sec"`
	// CPUBusyAt is the last time the job's processes used at least 5%
	// of a core (written by the supervisor; nil when not measured).
	CPUBusyAt *time.Time `json:"cpu_busy_at"`
	// Busy: quiet past the stall window but still using CPU (read-time).
	Busy bool `json:"busy"`
	// BusySilentAfterSec: a busy job quiet this long is flagged
	// BusySilent (from [jobs] busy_silent_after; 0 = never).
	BusySilentAfterSec float64 `json:"busy_silent_after_sec,omitempty"`
	// BusySilent: busy, with no output for BusySilentAfterSec: a warning
	// that a person should look (read-time). Not a stall.
	BusySilent bool `json:"busy_silent"`
	// Resource use of the job's processes at the last CPU sample, and
	// the peak resident memory (written by the supervisor; 0 when not
	// measured).
	CPUPercent   float64 `json:"cpu_percent"`
	RSSBytes     int64   `json:"rss_bytes"`
	RSSPeakBytes int64   `json:"rss_peak_bytes"`

	Exit   *Exit       `json:"exit"`
	Error  string      `json:"error,omitempty"`
	Errors []ErrorLine `json:"errors"`
	Tail   []string    `json:"tail"`

	LogPath         string `json:"log_path"`
	LogLines        int64  `json:"log_lines"`
	LogDroppedLines int64  `json:"log_dropped_lines"`
	StopRequested   bool   `json:"stop_requested"`
}

// DisplayName returns Name if set, else Label.
func (r Record) DisplayName() string {
	if r.Name != "" {
		return r.Name
	}
	return r.Label
}
