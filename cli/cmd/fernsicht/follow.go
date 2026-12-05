package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/card"
	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// maxFollowCommand bounds --command, which is stored on the job.
const maxFollowCommand = 1000

// maxFollowCommandBytes keeps a registration under the 4 KB line limit.
const maxFollowCommandBytes = 2000

// maxUntil bounds --until, which is shown on the card.
const maxUntil = 200

// followCommand handles `fernsicht follow <job> [--until U] [--codex |
// --notify | --command CMD] [--timeout DUR]`: one message when the job
// ends or meets the condition. With a route it registers and returns
// (the job's supervisor sends the message); without one it blocks like
// `wait` and prints the message.
func followCommand(args []string) int {
	fs := flag.NewFlagSet("follow", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stateDir := fs.String("state-dir", "", "Job state directory.")
	config := fs.String("config", "", "Explicit .fernsicht.toml path.")
	untilStr := fs.String("until", "done", "done, stalled, progress:F or match:REGEX.")
	toCodex := fs.Bool("codex", false, "Message this Codex session (default inside Codex).")
	toNotify := fs.Bool("notify", false, "Send through your configured alerts.")
	command := fs.String("command", "", "Run a shell command; the message is in $FERNSICHT_MESSAGE.")
	timeout := fs.Duration("timeout", defaultWaitTimeout, "Blocking form: give up after this long.")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return flagError("follow", fs, err)
	}
	if len(pos) != 1 {
		return usageError("follow", errors.New("want exactly one job (ID, name or last)"))
	}
	if *untilStr == "" {
		*untilStr = "done"
	}
	if err := card.Validate("until", *untilStr, maxUntil); err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		return 2
	}
	until, err := job.ParseUntil(*untilStr)
	if err != nil {
		return usageError("follow", err)
	}
	if *timeout <= 0 {
		return usageError("follow", errors.New("--timeout must be positive"))
	}
	route, target := "", ""
	n := 0
	if *toCodex {
		route, n = "codex", n+1
	}
	if *toNotify {
		route, n = "notify", n+1
	}
	if *command != "" {
		route, target, n = "command", *command, n+1
	}
	if n > 1 {
		return usageError("follow", errors.New("--codex, --notify and --command are exclusive"))
	}
	thread := os.Getenv("CODEX_THREAD_ID")
	if route == "" && thread != "" {
		route = "codex"
	}
	if route == "codex" {
		if !card.PlainID(thread) {
			fmt.Fprintln(os.Stderr, "[fernsicht] error: --codex needs CODEX_THREAD_ID, a plain id (run it inside Codex)")
			return 2
		}
		target = thread
	}
	if route == "command" {
		err := card.Validate("command", target, maxFollowCommand)
		if err == nil && len(target) > maxFollowCommandBytes {
			err = fmt.Errorf("command is %d bytes, the limit is %d: say it shorter", len(target), maxFollowCommandBytes)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
			return 2
		}
	}

	h, code := openForRead(*stateDir, *config)
	if h == nil {
		return code
	}
	rec, ok := resolveJob(h, pos[0])
	if !ok {
		return 64
	}
	dir := h.JobDir(rec.ID)
	if route == "" {
		return followBlocking(h, rec, *untilStr, until, *timeout)
	}

	if rec.State.Terminal() {
		fmt.Printf("job %d has ended (%s); nothing to follow\n", rec.ID, rec.State)
		return 0
	}
	c, _ := card.Read(dir)
	me := card.WhoFromEnv(os.Getenv)
	if route == "codex" && (until.Kind == job.UntilDone || until.Kind == job.UntilStalled) &&
		c.StartedBy.Kind == "codex" && c.StartedBy.Session == thread && strings.Contains(c.Alerts, "wake codex") {
		fmt.Printf("this session already gets job %d's end and first stall\n", rec.ID)
		return 0
	}
	f := card.Follower{At: time.Now(), By: me, Route: route, Target: target, Until: *untilStr}
	ended, err := registerFollower(dir, f, func() job.Record {
		cur, _ := resolveJobQuiet(h, rec.ID)
		return cur
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: follow: %v\n", err)
		return 1
	}
	if ended {
		fmt.Printf("job %d ended while you registered; its end message may or may not come: fernsicht status %d\n", rec.ID, rec.ID)
		return 0
	}
	fmt.Printf("following job %d (%s) until %s: one message by %s; stop with: fernsicht unfollow %d\n",
		rec.ID, rec.DisplayName(), *untilStr, route, rec.ID)
	return 0
}

// registerFollower adds f, then looks at the job again. The supervisor
// writes the final record before it reads the followers for the last
// time, so a job still running here will tell f; one that ended
// meanwhile may or may not have (ended is true). Nothing is taken back:
// a removal would also cancel the caller's earlier registrations, and
// cards hide the followers of ended jobs.
func registerFollower(dir string, f card.Follower, now func() job.Record) (ended bool, err error) {
	if err := card.AddFollower(dir, f); err != nil {
		return false, err
	}
	return now().State.Terminal(), nil
}

// resolveJobQuiet is the job's assessed record now, without printing.
func resolveJobQuiet(h *jobStoreHandle, id int) (job.Record, bool) {
	rec, err := h.Read(id)
	if err != nil {
		return job.Record{}, false
	}
	return readerView(h.Store, *rec), true
}

// followBlocking waits like `wait` and prints the follower message.
func followBlocking(h *jobStoreHandle, rec job.Record, untilStr string, until job.Until, timeout time.Duration) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	res, err := job.Wait(ctx, h.Store, []int{rec.ID}, until, false, timeout, job.LocalProbe())
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return 130
		}
		fmt.Fprintf(os.Stderr, "[fernsicht] error: follow: %v\n", err)
		return job.ExitUsage
	}
	if len(res.Records) == 0 {
		return res.Code
	}
	r := res.Records[0]
	if res.Code == job.ExitTimeout {
		fmt.Printf("still running after %s: %s\n", job.FormatTimeout(timeout), job.FirstLine(job.Digest(r, localHost(), time.Now())))
		return res.Code
	}
	met := true
	if r.State.Terminal() {
		met = until.Kind == job.UntilDone ||
			(until.Kind == job.UntilProgress && r.Progress != nil && r.Progress.Fraction >= until.Fraction)
	}
	c, _ := card.Read(h.JobDir(r.ID))
	fmt.Println(card.Message(r, c, untilStr, met))
	if r.State.Terminal() {
		_ = h.MarkSeen(r.ID)
	}
	return res.Code
}

// unfollowCommand handles `fernsicht unfollow <job>`: removes the
// caller's push registrations (not the starter's alerts or wake).
func unfollowCommand(args []string) int {
	fs := flag.NewFlagSet("unfollow", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stateDir := fs.String("state-dir", "", "Job state directory.")
	config := fs.String("config", "", "Explicit .fernsicht.toml path.")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return flagError("unfollow", fs, err)
	}
	if len(pos) != 1 {
		return usageError("unfollow", errors.New("want exactly one job (ID, name or last)"))
	}
	h, code := openForRead(*stateDir, *config)
	if h == nil {
		return code
	}
	rec, ok := resolveJob(h, pos[0])
	if !ok {
		return 64
	}
	dir := h.JobDir(rec.ID)
	fol, err := card.Followers(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: unfollow: %v\n", err)
		return 1
	}
	me := card.WhoFromEnv(os.Getenv)
	removed := 0
	for _, f := range fol {
		if !f.By.Same(me) {
			continue
		}
		if err := card.AddFollower(dir, card.Follower{At: time.Now(), By: f.By, Route: f.Route, Target: f.Target, Removed: true}); err != nil {
			fmt.Fprintf(os.Stderr, "[fernsicht] error: unfollow: %v\n", err)
			return 1
		}
		removed++
	}
	if removed == 0 {
		fmt.Printf("you do not follow job %d\n", rec.ID)
		return 0
	}
	fmt.Printf("no longer following job %d\n", rec.ID)
	return 0
}
