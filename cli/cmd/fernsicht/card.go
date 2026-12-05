package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/card"
	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// cardCommand handles `fernsicht card <job> [--json] [--notes]
// [--goal T] [--expect T] [--when-done T]`: show a job's card, or, for
// the agent that started it, change its intent.
func cardCommand(args []string) int {
	fs := flag.NewFlagSet("card", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stateDir := fs.String("state-dir", "", "Job state directory.")
	config := fs.String("config", "", "Explicit .fernsicht.toml path.")
	asJSON := fs.Bool("json", false, "Print the record, card, every note and the followers as JSON.")
	allNotes := fs.Bool("notes", false, "Show every note, not just the last ones.")
	goal := fs.String("goal", "", "Set the goal (only the job's starter).")
	expect := fs.String("expect", "", "Set what a good result looks like (only the job's starter).")
	whenDone := fs.String("when-done", "", "Set what to do with the result (only the job's starter).")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return flagError("card", fs, err)
	}
	if len(pos) != 1 {
		return usageError("card", errors.New("want exactly one job (ID, name or last)"))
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
	c, err := card.Read(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: job %d card: %v\n", rec.ID, err)
		return 1
	}

	edits := map[string]*string{}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "goal":
			edits["goal"] = goal
		case "expect":
			edits["expect"] = expect
		case "when-done":
			edits["when-done"] = whenDone
		}
	})
	if len(edits) > 0 {
		return editCard(dir, rec, c, edits, cardLimits(loadConfigQuiet(*config)))
	}

	notes, _ := card.Notes(dir)
	fol := pendingFollowers(dir, rec)
	if *asJSON {
		if notes == nil {
			notes = []card.Note{}
		}
		if fol == nil {
			fol = []card.Follower{}
		}
		b, _ := json.MarshalIndent(struct {
			Job       job.Record      `json:"job"`
			Card      card.Card       `json:"card"`
			Notes     []card.Note     `json:"notes"`
			Followers []card.Follower `json:"followers"`
		}{rec, c, notes, fol}, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	home, _ := os.UserHomeDir()
	fmt.Println(card.Render(rec, c, notes, fol, cardLimits(loadConfigQuiet(*config)), *allNotes, home, time.Now()))
	return 0
}

// pendingFollowers are the followers still waiting for their message;
// an ended or lost job has none left to tell.
func pendingFollowers(dir string, rec job.Record) []card.Follower {
	if rec.State.Terminal() {
		return nil
	}
	all, _ := card.Followers(dir)
	sent, _ := card.Delivered(dir)
	var out []card.Follower
	for _, f := range all {
		if !sent[f.Key()] {
			out = append(out, f)
		}
	}
	return out
}

// editCard changes the intent fields in edits, for the job's starter
// only: anyone else leaves a note.
func editCard(dir string, rec job.Record, c card.Card, edits map[string]*string, l card.Limits) int {
	me := card.WhoFromEnv(os.Getenv)
	if !me.Same(c.StartedBy) && c.StartedBy.Kind != "" {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: job %d was started by %s; leave a note instead: fernsicht note %d \"...\"\n",
			rec.ID, c.StartedBy, rec.ID)
		return 2
	}
	limits := map[string]int{"goal": l.Goal, "expect": l.Expect, "when-done": l.WhenDone}
	for name, v := range edits {
		if err := card.Validate(name, *v, limits[name]); err != nil {
			fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
			return 2
		}
	}
	if v, ok := edits["goal"]; ok {
		c.Goal = *v
	}
	if v, ok := edits["expect"]; ok {
		c.Expect = *v
	}
	if v, ok := edits["when-done"]; ok {
		c.WhenDone = *v
	}
	if c.StartedBy.Kind == "" {
		c.StartedBy, c.StartedAt = me, rec.StartedAt
	}
	if err := card.Write(dir, c); err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: job %d card: %v\n", rec.ID, err)
		return 1
	}
	return 0
}

// noteCommand handles `fernsicht note <job> TEXT...`: a short note,
// signed with who wrote it.
func noteCommand(args []string) int {
	fs := flag.NewFlagSet("note", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stateDir := fs.String("state-dir", "", "Job state directory.")
	config := fs.String("config", "", "Explicit .fernsicht.toml path.")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return flagError("note", fs, err)
	}
	if len(pos) < 2 {
		return usageError("note", errors.New("want a job and the note's text"))
	}
	h, code := openForRead(*stateDir, *config)
	if h == nil {
		return code
	}
	rec, ok := resolveJob(h, pos[0])
	if !ok {
		return 64
	}
	return addNote(h.JobDir(rec.ID), strings.Join(pos[1:], " "), cardLimits(loadConfigQuiet(*config)))
}

func addNote(dir, text string, l card.Limits) int {
	n := card.Note{At: time.Now(), By: card.WhoFromEnv(os.Getenv), Text: text}
	if err := card.AddNote(dir, n, l); err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		return 2
	}
	return 0
}
