package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/skip2/go-qrcode"
	"golang.org/x/term"

	"github.com/MuteJester/fernsicht/cli/internal/cfg"
	"github.com/MuteJester/fernsicht/cli/internal/job"
	"github.com/MuteJester/fernsicht/cli/internal/notify"
)

const noChannelsHint = "no alert channels configured; run: fernsicht notify setup"

// notifySection resolves the [notify] settings for a command. An
// explicit --config is authoritative. Otherwise the first config found
// (a project's .fernsicht.toml, else the user config) is used if it
// sets any [notify] key, and the user config's [notify] if not: alerts
// are set up once per user, and a project config that says nothing
// about them must not switch them off. A user config that can't be read
// there means no alerts and a warning, never a failed command.
func notifySection(explicit string, found *cfg.File) (*cfg.NotifySection, error) {
	if found != nil && (explicit != "" || !found.Notify.IsZero()) {
		return &found.Notify, nil
	}
	if explicit != "" {
		return nil, nil
	}
	p := cfg.UserConfigPath()
	if p == "" {
		return nil, nil
	}
	uf, err := cfg.Load(p)
	if errors.Is(err, cfg.ErrConfigNotFound) {
		return nil, nil
	}
	if err != nil {
		// This file is only consulted for alerts; a fault in it must not
		// stop jobs that run under another config.
		fmt.Fprintf(os.Stderr, "[fernsicht] warn: no alerts: %v\n", err)
		return nil, nil
	}
	return &uf.Notify, nil
}

// notifyCommand handles `fernsicht notify [setup|test] [flags]`.
func notifyCommand(args []string) int {
	sub := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("notify "+sub, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	config := fs.String("config", "", "Config file to read (and, for setup, to write).")
	server := fs.String("server", "https://ntfy.sh", "setup: ntfy server URL (a self-hosted one works too).")
	desktop := fs.Bool("desktop", false, "setup: also turn on desktop notifications.")
	force := fs.Bool("force", false, "setup: replace an existing ntfy topic.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(os.Stdout, "notify", fs)
			return 0
		}
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	switch sub {
	case "setup":
		return notifySetup(*config, *server, *desktop, *force)
	case "test":
		return notifyTest(*config)
	case "", "status":
		return notifyStatus(*config)
	}
	fmt.Fprintf(os.Stderr, "[fernsicht] error: unknown notify command %q (want setup, test or status)\n", sub)
	return 2
}

func loadNotify(explicit string) (*cfg.NotifySection, bool) {
	found, err := loadConfig(explicit)
	if err == nil {
		var n *cfg.NotifySection
		if n, err = notifySection(explicit, found); err == nil {
			return n, true
		}
	}
	fmt.Fprintf(os.Stderr, "[fernsicht] error: config load: %v\n", err)
	return nil, false
}

func notifySetup(explicit, server string, desktop, force bool) int {
	u, err := url.Parse(strings.TrimRight(server, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: --server %q is not an http(s) URL\n", server)
		return 2
	}
	path := explicit
	if path == "" {
		if path = cfg.UserConfigPath(); path == "" {
			fmt.Fprintln(os.Stderr, "[fernsicht] error: no home directory for the config file; pass --config PATH")
			return 1
		}
	}
	if cur, err := cfg.Load(path); err == nil && cur.Notify.NtfyURL != "" && !force {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %s already has ntfy_url = %q; pass --force to replace it\n",
			path, cur.Notify.NtfyURL)
		return 1
	} else if err != nil && !errors.Is(err, cfg.ErrConfigNotFound) {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		return 1
	}

	topicURL := u.String() + "/" + notify.NewTopic()
	kv := map[string]string{"ntfy_url": notify.TOMLString(topicURL)}
	if desktop {
		kv["desktop"] = "true"
	}
	if err := notify.SetConfigKeys(path, kv); err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: writing %s: %v\n", path, err)
		return 1
	}

	fmt.Printf("alerts go to: %s\n", topicURL)
	fmt.Println("subscribe to it in the ntfy app (Android, iOS) or open it in a browser.")
	if term.IsTerminal(int(os.Stdout.Fd())) {
		if qr, err := qrcode.New(topicURL, qrcode.Low); err == nil {
			fmt.Print(qr.ToSmallString(false))
		}
	}
	fmt.Println("anyone who knows this URL can read the alerts: job names and outcomes, never output.")
	fmt.Printf("saved to %s\n", path)
	fmt.Println("send a test: fernsicht notify test")
	return 0
}

func notifyTest(explicit string) int {
	n, ok := loadNotify(explicit)
	if !ok {
		return 1
	}
	chans, _, _, err := notify.PlanFromConfig(n)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		return 2
	}
	if len(chans) == 0 {
		fmt.Fprintln(os.Stderr, noChannelsHint)
		return 2
	}
	rec := job.Record{Name: "test", State: job.StateSucceeded, Exit: &job.Exit{}, Host: localHost()}
	errs := notify.Dispatch(context.Background(), chans, notify.Event{Kind: notify.KindEnd, Job: rec}, notify.ChannelTimeout)
	code := 0
	for i, err := range errs {
		if err != nil {
			fmt.Printf("FAIL %s: %s\n", chans[i].Name(), strings.TrimPrefix(err.Error(), chans[i].Name()+": "))
			code = 1
			continue
		}
		fmt.Printf("ok  %s\n", chans[i].Name())
	}
	return code
}

func notifyStatus(explicit string) int {
	n, ok := loadNotify(explicit)
	if !ok {
		return 1
	}
	_, on, minDur, err := notify.PlanFromConfig(n)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		return 2
	}
	if n == nil || (n.NtfyURL == "" && !n.Desktop && n.Webhook == "" && n.Command == "") {
		fmt.Println(noChannelsHint)
		return 0
	}
	if n.NtfyURL != "" {
		fmt.Printf("ntfy  %s\n", n.NtfyURL)
	}
	if n.Desktop {
		fmt.Printf("desktop  on%s\n", desktopNote())
	}
	if n.Webhook != "" {
		fmt.Printf("webhook  %s\n", n.Webhook)
	}
	if n.Command != "" {
		fmt.Printf("command  %s\n", n.Command)
	}
	var evs []string
	for _, e := range []string{"failed", "stalled", "succeeded", "canceled"} {
		if on[e] {
			evs = append(evs, e)
		}
	}
	fmt.Printf("on: %s · min_duration %s\n", strings.Join(evs, ", "), job.FormatTimeout(minDur))
	return 0
}

// desktopNote warns when the desktop notifier is missing.
func desktopNote() string {
	if runtime.GOOS == "linux" {
		if _, err := exec.LookPath("notify-send"); err != nil {
			return " (notify-send not found)"
		}
	}
	return ""
}
