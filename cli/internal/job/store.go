package job

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound is returned when a job does not exist.
var ErrNotFound = errors.New("job: not found")

const (
	maxCreateAttempts = 1000
	recordFile        = "job.json"
	seenFile          = "seen"
	stopFile          = "stop"
)

var nameRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,63}$`)

// ValidateName checks a user-supplied job name.
func ValidateName(name string) error {
	if name == "last" {
		return fmt.Errorf("job: name %q is reserved", name)
	}
	if !nameRE.MatchString(name) {
		return fmt.Errorf("job: invalid name %q (want letter first, then letters, digits, . _ -; max 64 chars)", name)
	}
	return nil
}

// Store is a directory of jobs: <Dir>/jobs/<id>/.
type Store struct {
	Dir string
}

// Open creates dir/jobs (mode 0700) and returns a Store.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "jobs"), 0o700); err != nil {
		return nil, fmt.Errorf("job: open store: %w", err)
	}
	return &Store{Dir: dir}, nil
}

// OpenExisting returns the store at dir without creating anything; it
// fails when dir holds no jobs directory.
func OpenExisting(dir string) (*Store, error) {
	fi, err := os.Stat(filepath.Join(dir, "jobs"))
	if err != nil {
		return nil, fmt.Errorf("job: open store: %w", err)
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("job: open store: %s is not a directory", filepath.Join(dir, "jobs"))
	}
	return &Store{Dir: dir}, nil
}

func (s *Store) jobsDir() string { return filepath.Join(s.Dir, "jobs") }

// JobDir returns the directory of job id.
func (s *Store) JobDir(id int) string {
	return filepath.Join(s.jobsDir(), strconv.Itoa(id))
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func (s *Store) ids() ([]int, error) {
	entries, err := os.ReadDir(s.jobsDir())
	if err != nil {
		return nil, err
	}
	var ids []int
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if !allDigits(e.Name()) {
			continue
		}
		if n, err := strconv.Atoi(e.Name()); err == nil && n > 0 {
			ids = append(ids, n)
		}
	}
	sort.Ints(ids)
	return ids, nil
}

// Create allocates rec.ID by atomic mkdir of jobs/<max+1> and writes job.json.
func (s *Store) Create(rec *Record) error {
	ids, err := s.ids()
	if err != nil {
		return fmt.Errorf("job: scan: %w", err)
	}
	next := s.lastID() + 1
	if len(ids) > 0 && ids[len(ids)-1] >= next {
		next = ids[len(ids)-1] + 1
	}
	for i := 0; i < maxCreateAttempts; i++ {
		err := os.Mkdir(s.JobDir(next), 0o700)
		if err == nil {
			rec.ID = next
			s.noteID(next)
			if rec.Schema == 0 {
				rec.Schema = Schema
			}
			if err := s.Write(rec); err != nil {
				_ = os.RemoveAll(s.JobDir(next))
				return err
			}
			return nil
		}
		if !errors.Is(err, os.ErrExist) {
			return fmt.Errorf("job: mkdir: %w", err)
		}
		next++
	}
	return errors.New("job: could not allocate an id")
}

// lastIDFile holds the highest job id ever given out, so an id is
// never reused after its job is pruned (an agent holding "job 3" must
// not get someone else's job).
const lastIDFile = "last-id"

func (s *Store) lastID() int {
	b, err := os.ReadFile(filepath.Join(s.Dir, lastIDFile))
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

// noteID records id as the highest given out, if it is.
func (s *Store) noteID(id int) {
	if id <= s.lastID() {
		return
	}
	f, err := os.CreateTemp(s.Dir, lastIDFile+".*.tmp")
	if err != nil {
		return
	}
	_, werr := f.WriteString(strconv.Itoa(id) + "\n")
	if cerr := f.Close(); werr != nil || cerr != nil || os.Rename(f.Name(), filepath.Join(s.Dir, lastIDFile)) != nil {
		_ = os.Remove(f.Name())
	}
}

// Write atomically replaces job.json (tmp + rename, mode 0600).
func (s *Store) Write(rec *Record) error {
	cp := *rec
	if cp.Errors == nil {
		cp.Errors = []ErrorLine{}
	}
	if cp.Tail == nil {
		cp.Tail = []string{}
	}
	data, err := json.MarshalIndent(&cp, "", "  ")
	if err != nil {
		return fmt.Errorf("job: marshal: %w", err)
	}
	path := filepath.Join(s.JobDir(rec.ID), recordFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("job: write %q: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("job: rename %q: %w", tmp, err)
	}
	return nil
}

// Read loads job id. Returns ErrNotFound if it does not exist.
func (s *Store) Read(id int) (*Record, error) {
	data, err := os.ReadFile(filepath.Join(s.JobDir(id), recordFile))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var rec Record
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, fmt.Errorf("job: parse job %d: %w", id, err)
	}
	return &rec, nil
}

// Resolve maps a ref (digits = ID, "last" = highest ID, else newest job
// with that name) to a record.
func (s *Store) Resolve(ref string) (*Record, error) {
	if n, err := strconv.Atoi(ref); err == nil && n > 0 {
		return s.Read(n)
	}
	ids, err := s.ids()
	if err != nil {
		return nil, err
	}
	if ref == "last" {
		if len(ids) == 0 {
			return nil, ErrNotFound
		}
		return s.Read(ids[len(ids)-1])
	}
	for i := len(ids) - 1; i >= 0; i-- {
		rec, err := s.Read(ids[i])
		if err != nil {
			continue
		}
		if ref != "" && rec.Name == ref {
			return rec, nil
		}
	}
	return nil, ErrNotFound
}

// List returns all readable records sorted by ID ascending.
func (s *Store) List() ([]*Record, error) {
	ids, err := s.ids()
	if err != nil {
		return nil, err
	}
	var out []*Record
	for _, id := range ids {
		if rec, err := s.Read(id); err == nil {
			out = append(out, rec)
		}
	}
	return out, nil
}

func (s *Store) touch(id int, name string) error {
	return os.WriteFile(filepath.Join(s.JobDir(id), name), nil, 0o600)
}

func (s *Store) exists(id int, name string) bool {
	_, err := os.Stat(filepath.Join(s.JobDir(id), name))
	return err == nil
}

// MarkSeen records that a terminal result has been shown to a reader.
func (s *Store) MarkSeen(id int) error { return s.touch(id, seenFile) }

// ClearSeen removes the seen marker. The recorder calls it when it writes
// the end of a job, so an outcome a reader only guessed (lost, from a
// stale heartbeat) does not hide the real one.
func (s *Store) ClearSeen(id int) error {
	err := os.Remove(filepath.Join(s.JobDir(id), seenFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// IsSeen reports whether the seen marker exists.
func (s *Store) IsSeen(id int) bool { return s.exists(id, seenFile) }

// RequestStop creates the stop marker.
func (s *Store) RequestStop(id int) error { return s.touch(id, stopFile) }

// StopRequested reports whether the stop marker exists.
func (s *Store) StopRequested(id int) bool { return s.exists(id, stopFile) }

// WithMarkers returns a copy of rec with the read-time mirrors of the
// marker files filled in: Seen from the seen marker and StopRequested
// from the stop marker, as they are at the time of the call.
func (s *Store) WithMarkers(rec Record) Record {
	rec.Seen = s.IsSeen(rec.ID)
	rec.StopRequested = s.StopRequested(rec.ID)
	return rec
}

// tombstonePrefix marks a job directory being removed: renamed out of
// the store first (ids skips names that are not all digits), then
// deleted; Prune clears any a failed delete left behind.
const tombstonePrefix = ".rm-"

// Remove deletes job id's directory. It does not check the job's
// state: callers stop a running job first. The job leaves the store in
// one rename, so a delete that fails halfway (an open file on Windows)
// never leaves a broken job; if the rename itself fails (a process
// still holds the directory), nothing is removed.
func (s *Store) Remove(id int) error {
	dir := s.JobDir(id)
	if _, err := os.Stat(dir); err != nil {
		return err
	}
	tomb := filepath.Join(s.jobsDir(), fmt.Sprintf("%s%d-%d", tombstonePrefix, id, time.Now().UnixNano()))
	if err := os.Rename(dir, tomb); err != nil {
		return fmt.Errorf("job %d is still in use: %w", id, err)
	}
	return os.RemoveAll(tomb)
}

// clearTombstones deletes what failed removals left behind.
func (s *Store) clearTombstones() {
	entries, err := os.ReadDir(s.jobsDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), tombstonePrefix) {
			_ = os.RemoveAll(filepath.Join(s.jobsDir(), e.Name()))
		}
	}
}

// Prune removes job dirs that are terminal and ended more than maxAge
// before now, or non-terminal with a heartbeat older than maxAge
// (abandoned). Returns the number removed.
func (s *Store) Prune(maxAge time.Duration, now time.Time) (int, error) {
	s.clearTombstones()
	recs, err := s.List()
	if err != nil {
		return 0, err
	}
	cutoff := now.Add(-maxAge)
	removed := 0
	for _, rec := range recs {
		var stale bool
		if rec.State.Terminal() {
			stale = rec.EndedAt != nil && rec.EndedAt.Before(cutoff)
		} else {
			stale = rec.HeartbeatAt.Before(cutoff)
		}
		if !stale {
			continue
		}
		if err := os.RemoveAll(s.JobDir(rec.ID)); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}
