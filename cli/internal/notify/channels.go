package notify

import (
	"context"
	"fmt"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/MuteJester/fernsicht/cli/internal/job"
	"github.com/MuteJester/fernsicht/cli/internal/webhook"
)

// Ntfy publishes to an ntfy topic URL, such as https://ntfy.sh/<topic>.
func Ntfy(url string) Channel { return ntfyChan{url} }

type ntfyChan struct{ url string }

func (ntfyChan) Name() string { return "ntfy" }

func (c ntfyChan) Send(ctx context.Context, e Event) error {
	title, body := Message(e)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, strings.NewReader(body))
	if err != nil {
		return fmt.Errorf("ntfy: %w", err)
	}
	priority, tags := ntfyStyle(e)
	req.Header.Set("Title", mime.QEncoding.Encode("utf-8", title))
	req.Header.Set("Priority", priority)
	req.Header.Set("Tags", tags)
	req.Header.Set("User-Agent", "fernsicht-cli")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("ntfy: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("ntfy: %s returned HTTP %d", c.url, resp.StatusCode)
	}
	return nil
}

// ntfyStyle is the priority and tag (an emoji in the ntfy app) for e.
func ntfyStyle(e Event) (priority, tags string) {
	if e.Kind == KindStall {
		return "default", "warning"
	}
	switch e.Job.State {
	case job.StateFailed:
		return "high", "x"
	case job.StateCanceled:
		return "low", "stop_sign"
	}
	return "low", "white_check_mark"
}

// Webhook POSTs the job record (without its output) as JSON, with the
// event "job_end" or "job_stall".
func Webhook(url string) Channel { return webhookChan{url} }

type webhookChan struct{ url string }

func (webhookChan) Name() string { return "webhook" }

func (c webhookChan) Send(ctx context.Context, e Event) error {
	ev := "job_end"
	if e.Kind == KindStall {
		ev = "job_stall"
	}
	return webhook.New().Send(ctx, c.url, webhook.Payload{Event: ev, Job: e.Job})
}

// Command runs a shell command with the alert in its environment.
func Command(cmd string) Channel { return commandChan{cmd} }

type commandChan struct{ cmd string }

func (commandChan) Name() string { return "command" }

func (c commandChan) Send(ctx context.Context, e Event) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", c.cmd)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", c.cmd)
	}
	cmd.Env = append(os.Environ(), commandEnv(e)...)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("command: %w", err)
	}
	return nil
}

// commandEnv is the alert as FERNSICHT_* variables. Values reach the
// command only as data, never as shell text.
func commandEnv(e Event) []string {
	r := e.Job
	exit, progress := "", ""
	if e.Kind == KindEnd && r.Exit != nil {
		exit = strconv.Itoa(r.Exit.Code)
	}
	if r.Progress != nil {
		progress = job.ProgressText(r.Progress, r.State)
	}
	return []string{
		"FERNSICHT_EVENT=" + string(e.Kind),
		"FERNSICHT_JOB_ID=" + strconv.Itoa(r.ID),
		"FERNSICHT_JOB_NAME=" + r.DisplayName(),
		"FERNSICHT_JOB_STATE=" + string(r.State),
		"FERNSICHT_JOB_EXIT=" + exit,
		"FERNSICHT_JOB_DURATION_SEC=" + strconv.Itoa(int(r.ElapsedSec)),
		"FERNSICHT_JOB_PROGRESS=" + progress,
	}
}
