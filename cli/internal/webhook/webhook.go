// Package webhook posts a JSON payload to the `webhook` URL of
// [notify] when a job ends or stalls.
package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	neturl "net/url"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// Payload is what Send POSTs to the webhook URL: the event name
// ("job_end") and the job's final record as in job.json (see
// docs/job-format.md), minus the fields that carry the command's
// output (`tail`, `errors`): alerts never carry output. Fields are only
// ever added.
type Payload struct {
	Event string     `json:"event"`
	Job   job.Record `json:"job"`
}

// wirePayload is Payload as sent.
type wirePayload struct {
	Event string     `json:"event"`
	Job   alertedJob `json:"job"`
}

// alertedJob is a job record without its output. The outer fields
// shadow the embedded record's `tail` and `errors`, and as nil
// pointers with omitempty they are left out of the JSON.
type alertedJob struct {
	job.Record
	Errors *struct{} `json:"errors,omitempty"`
	Tail   *struct{} `json:"tail,omitempty"`
}

// Default timeout for the POST. Fire-and-forget — we don't want a
// slow webhook to block the CLI's exit.
const DefaultTimeout = 5 * time.Second

// Client is a small wrapper around http.Client with sensible defaults.
type Client struct {
	HTTP    *http.Client
	Timeout time.Duration
}

// New returns a Client with a sane HTTP client + 5s timeout.
func New() *Client {
	return &Client{
		HTTP:    &http.Client{Timeout: DefaultTimeout},
		Timeout: DefaultTimeout,
	}
}

// Send POSTs the payload to url with the configured timeout. Returns
// any HTTP / network error; caller decides whether to log or ignore.
//
// Idempotent: webhook receivers may see this once or zero times
// (we never retry — a webhook is best-effort by design).
func (c *Client) Send(ctx context.Context, url string, p Payload) error {
	if c == nil {
		c = New()
	}
	body, err := json.Marshal(wirePayload{Event: p.Event, Job: alertedJob{Record: p.Job}})
	if err != nil {
		return fmt.Errorf("webhook: marshal: %w", err)
	}

	timeout := c.Timeout
	if timeout == 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		// The parse error quotes the URL, and its path is the secret.
		return errors.New("webhook: the URL in [notify] webhook is not valid")
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" || req.URL.Host == "" {
		return errors.New("webhook: the URL in [notify] webhook must start with https:// or http://")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "fernsicht-cli")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		// url.Error quotes the whole URL; its path is often the secret
		// (Slack, Discord). Name only the host.
		var ue *neturl.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("webhook: POST to %s: %w", req.URL.Host, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return fmt.Errorf("webhook: POST to %s returned HTTP %d", req.URL.Host, resp.StatusCode)
	}
	return nil
}
