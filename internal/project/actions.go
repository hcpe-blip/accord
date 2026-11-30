package project

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gitlab.com/boozt/insights/accord/internal/model"
	"gitlab.com/boozt/insights/accord/internal/ref"
)

// These are the only writes accord makes to a repository. Everything else it
// does is reading and reporting.

// Sync brings accord.lock up to date with what the rules allow: changes that a
// decision or a notice explains are recorded as accounted for, changes that
// landed are marked, and new dependencies are noted. It never explains away a
// change that nothing accounts for, and never confirms something that went stale.
// It returns what it recorded, in words, and the project as it is afterwards.
func Sync(root string) (recorded []string, after *Project, res *Result, err error) {
	p, err := Load(root)
	if err != nil {
		return nil, nil, nil, err
	}
	res = p.Evaluate()
	if p.HasLock && res.Lock.Equal(p.Lock) {
		return nil, p, res, nil
	}
	if p.HasLock {
		recorded = lockDiff(p.Lock, res.Lock)
	} else {
		recorded = []string{fmt.Sprintf("the baseline: %d elements", len(res.Lock.Elements))}
	}
	if err := res.Lock.write(root); err != nil {
		return nil, nil, nil, err
	}
	after, err = Load(root)
	if err != nil {
		return nil, nil, nil, err
	}
	return recorded, after, after.Evaluate(), nil
}

// Confirm records that the subjects were looked at again after something they
// depend on changed. A decided decision is confirmed by a person only: pass
// human true when one is at the keyboard.
func Confirm(root string, subjects []string, human bool) ([]ref.Ref, error) {
	p, err := Load(root)
	if err != nil {
		return nil, err
	}
	res := p.Evaluate()
	lock := res.Lock
	var done []ref.Ref
	for _, s := range subjects {
		r, err := ref.Parse(s)
		if err != nil {
			return nil, err
		}
		deps, ok := res.Deps[r]
		if !ok {
			return nil, fmt.Errorf("%s depends on nothing that accord tracks, so there is nothing to confirm", r)
		}
		if r.Kind() == ref.Decision {
			if d, _ := p.Decision(r.Path()); d != nil && d.Status == StatusDecided && !human {
				return nil, fmt.Errorf("decision %s is decided: only %s can confirm that it still stands. Tell them what changed", d.ID, d.Decider)
			}
		}
		if _, stale := res.Stale[r]; !stale {
			continue
		}
		entry := map[string]string{}
		for _, d := range deps {
			entry[string(d.On)] = d.Now
		}
		lock.Confirmed[r] = entry
		done = append(done, r)
	}
	if len(done) == 0 {
		return nil, nil
	}
	return done, lock.write(root)
}

// DecideInput is what a decider provides.
type DecideInput struct {
	ID     string
	Option string
	By     string
	Note   string
	On     time.Time
}

// DecideADR records a decider's acceptance or rejection of an ADR, in the file
// and the lock. in.ID is the ADR's number, with or without "adr:", and
// in.Option is accept or reject. Like Decide, the caller makes sure it is a person.
func DecideADR(root string, in DecideInput) (file string, err error) {
	p, err := Load(root)
	if err != nil {
		return "", err
	}
	return decideADR(root, p, in)
}

// Decide records the decider's choice in the decision file and the lock. This
// is the one place where a person writes through accord, and the caller must
// make sure it is a person.
func Decide(root string, in DecideInput) (*Decision, error) {
	p, err := Load(root)
	if err != nil {
		return nil, err
	}
	d, ok := p.Decision(in.ID)
	if !ok {
		return nil, fmt.Errorf("there is no decision %s", in.ID)
	}
	if d.Class != ClassDecide {
		return nil, fmt.Errorf("%s is a notice: there is nothing to decide", in.ID)
	}
	if d.Status != StatusOpen {
		return nil, fmt.Errorf("decision %s is already %s. To change the outcome, raise a new decision with `supersedes: [%s]`", d.ID, d.Status, d.ID)
	}
	opt, ok := d.Option(in.Option)
	if !ok {
		var ids []string
		for _, o := range d.Options {
			ids = append(ids, o.ID)
		}
		return nil, fmt.Errorf("decision %s has no option %q. The options are: %s", d.ID, in.Option, strings.Join(ids, ", "))
	}
	if !strings.EqualFold(strings.TrimSpace(in.By), d.Decider) {
		return nil, fmt.Errorf("decision %s is for %s to decide, not %s. To hand it over, change `decider:` in the file while it is still open", d.ID, d.Decider, in.By)
	}
	if _, ok := p.Config.Decider(d.Decider); !ok {
		return nil, fmt.Errorf("%s is not one of the project's deciders (%s)", d.Decider, p.Config.DeciderNames())
	}
	res := p.Evaluate()
	for _, f := range res.Findings {
		if f.Severity == Error && (f.File == d.File || f.Subject == "decision:"+d.ID) {
			return nil, fmt.Errorf("decision %s is not ready to be decided: %s\n  %s", d.ID, f.Message, f.Fix)
		}
	}

	path := filepath.Join(root, d.File)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	updated, err := writeOutcome(string(data), opt.ID, d.Decider, in.On.Format("2006-01-02"), in.Note)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", d.File, err)
	}
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		return nil, err
	}
	// Read everything back: the lock takes the hash of the file as decided.
	p2, err := Load(root)
	if err != nil {
		return nil, err
	}
	res2 := p2.Evaluate()
	for _, f := range res2.Findings {
		if f.Severity == Error && f.File == d.File && f.Rule != RuleStale {
			_ = os.WriteFile(path, data, 0o644)
			return nil, fmt.Errorf("the decided file would not pass the rules, so nothing was written: %s", f.Message)
		}
	}
	if err := res2.Lock.write(root); err != nil {
		return nil, err
	}
	out, _ := p2.Decision(d.ID)
	return out, nil
}

var statusLine = regexp.MustCompile(`(?m)^status:.*$`)

// writeOutcome edits the text of an open decision: the status, the outcome
// fields at the end of the front matter, and the note under ## Outcome.
func writeOutcome(src, option, by, on, note string) (string, error) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(src, "\n")
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return "", errors.New("the front matter block is not closed")
	}
	front := strings.Join(lines[:end], "\n")
	if !statusLine.MatchString(front) {
		return "", errors.New("the front matter has no status line")
	}
	front = statusLine.ReplaceAllString(front, "status: decided")
	front += fmt.Sprintf("\ndecided: %s\ndecided_by: %s\ndecided_on: %s", option, quoteIfNeeded(by), on)
	body := strings.Join(lines[end:], "\n")
	if note = strings.TrimSpace(note); note != "" {
		body = appendToSection(body, "Outcome", note)
	}
	return front + "\n" + body, nil
}

func quoteIfNeeded(s string) string {
	if strings.ContainsAny(s, ":#\"'[]{}") || strings.TrimSpace(s) != s {
		return fmt.Sprintf("%q", s)
	}
	return s
}

// appendToSection adds text to a "## name" section, creating it at the end when missing.
func appendToSection(body, name, text string) string {
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	_, heads := splitHeadings(lines, 0, "## ") // with first line 0, a heading's line is its index
	for i, h := range heads {
		if !strings.EqualFold(h.name, name) {
			continue
		}
		insert := len(lines)
		if i+1 < len(heads) {
			insert = heads[i+1].line
		}
		for insert > h.line+1 && strings.TrimSpace(lines[insert-1]) == "" {
			insert--
		}
		out := append([]string{}, lines[:insert]...)
		out = append(out, "", text)
		out = append(out, lines[insert:]...)
		return strings.Join(out, "\n") + "\n"
	}
	return strings.Join(lines, "\n") + "\n\n## " + name + "\n\n" + text + "\n"
}

// Withdraw closes an open decision whose question went away. It needs a reason.
func Withdraw(root, id, reason string) (*Decision, error) {
	p, err := Load(root)
	if err != nil {
		return nil, err
	}
	d, ok := p.Decision(id)
	if !ok {
		return nil, fmt.Errorf("there is no decision %s", id)
	}
	if d.Class != ClassDecide || d.Status != StatusOpen {
		return nil, fmt.Errorf("only an open decision can be withdrawn, and %s is %s", id, d.Status)
	}
	if strings.TrimSpace(reason) == "" {
		return nil, errors.New("say why it is withdrawn: --reason \"...\"")
	}
	path := filepath.Join(root, d.File)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	src := strings.ReplaceAll(string(data), "\r\n", "\n")
	fmEnd := strings.Index(src[4:], "\n---")
	if fmEnd < 0 {
		return nil, fmt.Errorf("%s: the front matter block is not closed", d.File)
	}
	front, body := src[:fmEnd+4], src[fmEnd+4:]
	front = statusLine.ReplaceAllString(front, "status: withdrawn")
	body = appendToSection(body, "Outcome", "Withdrawn: "+strings.TrimSpace(reason))
	if err := os.WriteFile(path, []byte(front+body), 0o644); err != nil {
		return nil, err
	}
	if _, _, _, err := Sync(root); err != nil {
		return nil, err
	}
	p2, err := Load(root)
	if err != nil {
		return nil, err
	}
	out, _ := p2.Decision(id)
	return out, nil
}

// RaiseInput describes a new decision or notice.
type RaiseInput struct {
	Title   string
	Notice  bool
	By      string
	Decider string
	On      time.Time
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Raise creates the next decision file from the template and returns its path
// from the repository root. The author fills it in.
func Raise(root string, in RaiseInput) (string, error) {
	p, err := Load(root)
	if err != nil {
		return "", err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return "", errors.New("give the decision a title: the question in a few words")
	}
	next := 1
	for _, d := range p.Decisions {
		var n int
		fmt.Sscanf(d.ID, "%d", &n)
		if n >= next {
			next = n + 1
		}
	}
	// Also count files that did not parse, so that a broken file keeps its number.
	entries, _ := os.ReadDir(filepath.Join(root, DecisionsDir))
	for _, e := range entries {
		var n int
		if _, err := fmt.Sscanf(e.Name(), "%04d-", &n); err == nil && n >= next {
			next = n + 1
		}
	}
	if next > 9999 {
		return "", errors.New("the decision numbers are used up")
	}
	slug := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(slug) > 48 {
		slug = strings.Trim(slug[:48], "-")
	}
	if slug == "" {
		slug = "decision"
	}
	by := strings.TrimSpace(in.By)
	if by == "" {
		by = "unknown"
	}
	date := in.On.Format("2006-01-02")
	var content string
	if in.Notice {
		content = fmt.Sprintf(noticeTemplate, quoteIfNeeded(title), date, quoteIfNeeded(by))
	} else {
		decider := strings.TrimSpace(in.Decider)
		if decider == "" && len(p.Config.Deciders) > 0 {
			decider = p.Config.Deciders[0].Name
		}
		if _, ok := p.Config.Decider(decider); !ok {
			return "", fmt.Errorf("%q is not one of the project's deciders (%s)", decider, p.Config.DeciderNames())
		}
		content = fmt.Sprintf(decisionTemplate, quoteIfNeeded(title), date, quoteIfNeeded(by), quoteIfNeeded(decider))
	}
	file := fmt.Sprintf("%s/%04d-%s.md", DecisionsDir, next, slug)
	path := filepath.Join(root, file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		return "", err
	}
	return file, nil
}

const decisionTemplate = `---
title: %s
class: decide
status: open
raised: %s
raised_by: %s
decider: %s
affects: []
builds_on: []
supersedes: []
recommended: a
---

## Question

TODO: The question, in the decider's words, in one or two sentences. Not the solution.

## Context

TODO: What made this come up, what is blocked until it is answered, and what the
decider needs to know to choose. Link what it touches: [[entity:schema.table]].

## Options

### a: TODO: the first option in a few words

TODO: What it means and what follows from choosing it: for users, for cost, for
what becomes harder later.

` + "```accord" + `
# What this option changes in the data model, the statecharts and the API.
# Delete the block if it changes nothing there.
# add field:schema.table.column
#   type: text
#   nullable: true
` + "```" + `

### b: TODO: the second option

TODO: Often this is "leave it as it is", and what that costs.

## Recommendation

TODO: Which option you would choose and why, in terms the decider cares about.
`

const noticeTemplate = `---
title: %s
class: notify
status: noted
raised: %s
raised_by: %s
affects: []
---

## What changed

TODO: One or two sentences a stakeholder can read.

` + "```accord" + `
# The changes, as they are in the system now.
# change field:schema.table.column
#   description: The new wording.
` + "```" + `

## Why

TODO: The reason, in a sentence or two.
`

// Snapshot runs the project's adapter and writes the data model it prints to
// accord/current/model.json. With check true it writes nothing and reports
// whether the file on disk is what the adapter prints now.
func Snapshot(ctx context.Context, root string, check bool) (changed bool, file string, err error) {
	cfg, _, err := loadConfig(root)
	if err != nil {
		return false, "", err
	}
	cmdline := cfg.Snapshot.Model
	if len(cmdline) == 0 {
		return false, "", fmt.Errorf("%s has no snapshot.model command. Set it to a command that prints the data model as JSON: `accord adapter postgres` prints a query that does it for PostgreSQL", ConfigFile)
	}
	file = cfg.Sources.Model
	if file == "" {
		file = DefaultModel
	}
	cmd := exec.CommandContext(ctx, cmdline[0], cmdline[1:]...)
	cmd.Dir = root
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return false, file, fmt.Errorf("the snapshot command failed (%w): %s\n%s", err, strings.Join(cmdline, " "), tail(stderr.String(), 20))
	}
	dm, err := model.ParseDataModel(bytes.TrimSpace(stdout.Bytes()))
	if err != nil {
		return false, file, fmt.Errorf("the snapshot command did not print a data model: %w\nIt printed:\n%s", err, tail(stdout.String(), 10))
	}
	want, err := dm.Encode()
	if err != nil {
		return false, file, err
	}
	path := filepath.Join(root, file)
	have, _ := os.ReadFile(path)
	if bytes.Equal(have, want) {
		return false, file, nil
	}
	if check {
		return true, file, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, file, err
	}
	return true, file, os.WriteFile(path, want, 0o644)
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
