package job

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestCreateAllocatesSequentialIDs(t *testing.T) {
	st := newStore(t)
	for want := 1; want <= 3; want++ {
		rec := &Record{Schema: Schema, State: StateStarting}
		if err := st.Create(rec); err != nil {
			t.Fatal(err)
		}
		if rec.ID != want {
			t.Fatalf("ID = %d, want %d", rec.ID, want)
		}
		fi, err := os.Stat(filepath.Join(st.JobDir(rec.ID), "job.json"))
		if err != nil {
			t.Fatal(err)
		}
		di, err := os.Stat(st.JobDir(rec.ID))
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS == "windows" {
			continue // Windows has no Unix permission bits; ACLs apply instead.
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("job.json mode = %v", fi.Mode().Perm())
		}
		if di.Mode().Perm() != 0o700 {
			t.Errorf("job dir mode = %v", di.Mode().Perm())
		}
	}
}

func TestCreateConcurrentUniqueIDs(t *testing.T) {
	st := newStore(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ids := map[int]bool{}
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := &Record{Schema: Schema}
			if err := st.Create(rec); err != nil {
				errs <- err
				return
			}
			mu.Lock()
			ids[rec.ID] = true
			mu.Unlock()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if len(ids) != 20 {
		t.Fatalf("distinct IDs = %d, want 20", len(ids))
	}
}

func TestWriteReadRoundTrip(t *testing.T) {
	st := newStore(t)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	rate, eta := 2.5, 40.0
	sig := 9
	end := now.Add(time.Minute)
	rec := &Record{
		Schema: Schema, Name: "align", Label: "x", Command: []string{"a", "b"},
		Cwd: "/w", Host: "h", PID: 5, SupervisorPID: 4, State: StateFailed,
		StallWindowSec: 600, StartedAt: now, EndedAt: &end, HeartbeatAt: now,
		Progress:     &Progress{Fraction: 0.5, N: 5, Total: 10, Unit: "it", RatePerSec: &rate, EtaSec: &eta, Source: "tqdm", Task: "t", UpdatedAt: now},
		LastOutputAt: &now,
		Exit:         &Exit{Code: 137, Signal: &sig},
		Error:        "boom",
		Errors:       []ErrorLine{{Line: 3, Text: "ERROR x"}},
		Tail:         []string{"l1", "l2"},
		LogPath:      "/p/output.log", LogLines: 10, LogDroppedLines: 1, StopRequested: true,
	}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	rec.LogLines = 11
	if err := st.Write(rec); err != nil {
		t.Fatal(err)
	}
	got, err := st.Read(rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, rec) {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", got, rec)
	}
	if _, err := st.Read(99); err != ErrNotFound {
		t.Fatalf("Read(99) err = %v, want ErrNotFound", err)
	}
}

func TestResolveRefs(t *testing.T) {
	st := newStore(t)
	for _, n := range []string{"", "align", "align"} {
		if err := st.Create(&Record{Schema: Schema, Name: n}); err != nil {
			t.Fatal(err)
		}
	}
	cases := map[string]int{"2": 2, "align": 3, "last": 3, "1": 1}
	for ref, want := range cases {
		r, err := st.Resolve(ref)
		if err != nil || r.ID != want {
			t.Errorf("Resolve(%q) = %v, %v; want ID %d", ref, r, err, want)
		}
	}
	for _, ref := range []string{"nope", "42"} {
		if _, err := st.Resolve(ref); err != ErrNotFound {
			t.Errorf("Resolve(%q) err = %v, want ErrNotFound", ref, err)
		}
	}
}

func TestValidateName(t *testing.T) {
	for _, ok := range []string{"align", "train-1", "a.b_c"} {
		if err := ValidateName(ok); err != nil {
			t.Errorf("ValidateName(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"", "7", "last", "a b", "1abc", strings.Repeat("a", 65)} {
		if err := ValidateName(bad); err == nil {
			t.Errorf("ValidateName(%q) = nil, want error", bad)
		}
	}
}

func TestSeenAndStopMarkers(t *testing.T) {
	st := newStore(t)
	rec := &Record{Schema: Schema}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	if st.IsSeen(rec.ID) || st.StopRequested(rec.ID) {
		t.Fatal("markers set initially")
	}
	if err := st.MarkSeen(rec.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.RequestStop(rec.ID); err != nil {
		t.Fatal(err)
	}
	if !st.IsSeen(rec.ID) || !st.StopRequested(rec.ID) {
		t.Fatal("markers not set")
	}
}

func TestPruneRemovesOnlyOldTerminalJobs(t *testing.T) {
	st := newStore(t)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	ago := func(d time.Duration) *time.Time { t := now.Add(-d); return &t }
	mk := func(state State, started time.Time, ended *time.Time, hb time.Time) int {
		r := &Record{Schema: Schema, State: state, StartedAt: started, EndedAt: ended, HeartbeatAt: hb}
		if err := st.Create(r); err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	oldDone := mk(StateSucceeded, now.Add(-32*day), ago(31*day), now.Add(-31*day))
	liveOld := mk(StateRunning, now.Add(-40*day), nil, now.Add(-time.Second))
	recentDone := mk(StateFailed, now.Add(-2*day), ago(day), now.Add(-day))
	abandoned := mk(StateRunning, now.Add(-40*day), nil, now.Add(-35*day))

	n, err := st.Prune(30*day, now)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("pruned %d, want 2", n)
	}
	for id, want := range map[int]bool{oldDone: false, liveOld: true, recentDone: true, abandoned: false} {
		_, err := os.Stat(st.JobDir(id))
		if (err == nil) != want {
			t.Errorf("job %d exists=%v want %v", id, err == nil, want)
		}
	}
}

func TestResolveStateDirPrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("FERNSICHT_STATE_DIR", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "local"))

	get := func(flag, cfg string) string {
		d, err := ResolveStateDir(flag, cfg)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	want := filepath.Join(home, ".local", "state", "fernsicht")
	if runtimeIsWindows() {
		want = filepath.Join(home, "local", "fernsicht")
	}
	if got := get("", ""); got != want {
		t.Errorf("default = %q, want %q", got, want)
	}
	if !runtimeIsWindows() {
		t.Setenv("XDG_STATE_HOME", "/xdg")
		if got := get("", ""); got != "/xdg/fernsicht" {
			t.Errorf("xdg = %q", got)
		}
	}
	if got := get("", "/cfg"); got != "/cfg" {
		t.Errorf("config = %q", got)
	}
	t.Setenv("FERNSICHT_STATE_DIR", "/env")
	if got := get("", "/cfg"); got != "/env" {
		t.Errorf("env = %q", got)
	}
	if got := get("/flag", "/cfg"); got != "/flag" {
		t.Errorf("flag = %q", got)
	}
}

func TestWriteNilSlicesSerializeAsArrays(t *testing.T) {
	st := newStore(t)
	rec := &Record{Schema: Schema}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(st.JobDir(rec.ID), "job.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"errors", "tail"} {
		if a, ok := m[k].([]any); !ok || len(a) != 0 {
			t.Errorf("%s = %v, want []", k, m[k])
		}
	}
	if rec.Errors != nil || rec.Tail != nil {
		t.Error("Write mutated caller record")
	}
}

func TestIDScanIgnoresNonDigitDirs(t *testing.T) {
	st := newStore(t)
	for _, n := range []string{"+5", "-1", "x"} {
		if err := os.Mkdir(filepath.Join(st.Dir, "jobs", n), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	rec := &Record{Schema: Schema}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	if rec.ID != 1 {
		t.Fatalf("ID = %d, want 1", rec.ID)
	}
}

func TestResolveLastSurfacesUnreadable(t *testing.T) {
	st := newStore(t)
	if err := st.Create(&Record{Schema: Schema}); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(st.Dir, "jobs", "2"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Resolve("last"); err != ErrNotFound {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestWithMarkersMirrorsMarkerFiles(t *testing.T) {
	st := newStore(t)
	rec := &Record{Name: "j", State: StateRunning, StartedAt: time.Now()}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	if got := st.WithMarkers(*rec); got.Seen || got.StopRequested {
		t.Fatalf("no markers yet: %+v", got)
	}
	_ = st.MarkSeen(rec.ID)
	_ = st.RequestStop(rec.ID)
	got := st.WithMarkers(*rec)
	if !got.Seen || !got.StopRequested {
		t.Fatalf("markers not mirrored: seen=%v stop=%v", got.Seen, got.StopRequested)
	}
	if rec.Seen || rec.StopRequested {
		t.Fatal("input mutated")
	}
}

func TestResolveStateDirExpandsTilde(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("FERNSICHT_STATE_DIR", "")
	if got, _ := ResolveStateDir("~/a", ""); got != filepath.Join(home, "a") {
		t.Errorf("flag: %q", got)
	}
	t.Setenv("FERNSICHT_STATE_DIR", "~/b")
	if got, _ := ResolveStateDir("", ""); got != filepath.Join(home, "b") {
		t.Errorf("env: %q", got)
	}
}

func TestCreateNeverReusesAPrunedID(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := s.Create(&Record{Name: "x", State: StateSucceeded}); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.RemoveAll(s.JobDir(1))
	_ = os.RemoveAll(s.JobDir(2))
	rec := &Record{Name: "y"}
	if err := s.Create(rec); err != nil {
		t.Fatal(err)
	}
	if rec.ID != 3 {
		t.Errorf("new job got id %d after jobs 1-2 were pruned, want 3", rec.ID)
	}
}

func TestExpandHomeBackslashOnlyOnWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix behavior")
	}
	if got := ExpandHome(`~\x`); got != `~\x` {
		t.Errorf("ExpandHome(~\\x) = %q on %s", got, runtime.GOOS)
	}
}

func TestRemoveDeletesTheJobAndKeepsIDsMonotonic(t *testing.T) {
	st := newStore(t)
	rec := &Record{Command: []string{"x"}, State: StateSucceeded}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	if err := st.Remove(rec.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(st.JobDir(rec.ID)); !os.IsNotExist(err) {
		t.Errorf("job dir still there: %v", err)
	}
	if err := st.Remove(rec.ID); err == nil {
		t.Error("removing a missing job succeeded")
	}
	next := &Record{Command: []string{"y"}, State: StateStarting}
	if err := st.Create(next); err != nil {
		t.Fatal(err)
	}
	if next.ID != rec.ID+1 {
		t.Errorf("id after remove = %d, want %d", next.ID, rec.ID+1)
	}
}

// A removal goes through a tombstone: the job is gone from the store at
// once, and a leftover tombstone (a delete that failed halfway) is
// cleared by the next prune instead of staying as junk.
func TestRemoveViaTombstoneAndPruneClearsLeftovers(t *testing.T) {
	st := newStore(t)
	rec := &Record{Command: []string{"x"}, State: StateSucceeded}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	if err := st.Remove(rec.ID); err != nil {
		t.Fatal(err)
	}
	left := filepath.Join(st.Dir, "jobs", ".rm-7-leftover")
	if err := os.MkdirAll(filepath.Join(left, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Prune(time.Hour, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Errorf("leftover tombstone kept: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(st.Dir, "jobs"))
	if len(entries) != 0 {
		t.Errorf("jobs dir holds %v", entries)
	}
}
