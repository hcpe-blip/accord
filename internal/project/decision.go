package project

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"

	"gitlab.com/boozt/insights/accord/internal/ref"
)

// The states of a decision record.
const (
	StatusOpen      = "open"      // raised, waiting for the decider
	StatusDecided   = "decided"   // the decider chose an option. Final
	StatusWithdrawn = "withdrawn" // the question went away before it was answered. Final
	StatusNoted     = "noted"     // a notice: a change an agent made within its mandate. Final
)

// Decision is one file in accord/decisions. With class "decide" it is a question
// for a person: options, a recommendation, one decider. With class "notify" it
// is a notice: a change an agent was allowed to make on its own, logged.
type Decision struct {
	ID     string // four digits, from the file name
	Slug   string
	File   string // path from the repository root
	Title  string
	Class  string
	Status string

	Raised   string
	RaisedBy string
	Decider  string

	Affects      []ref.Ref
	BuildsOn     []string
	BuildsOnADRs []string // engineering decisions this one rests on: adr:NNNN under builds_on
	Supersedes   []string

	Recommended string
	Decided     string
	DecidedBy   string
	DecidedOn   string

	// The sections, as Markdown.
	Question       string
	Context        string
	Recommendation string
	Outcome        string
	Notes          string
	WhatChanged    string
	Why            string

	Options []Option
	Ops     []Op // the changes of a notice

	Hash  string // SHA-256 of the file
	lines map[string]int
}

// Option is one answer to a decision, with the changes it would make.
type Option struct {
	ID    string
	Title string
	Body  string // Markdown, without the accord blocks
	Ops   []Op
	Line  int
}

// Option returns the option with this id.
func (d *Decision) Option(id string) (*Option, bool) {
	for i := range d.Options {
		if d.Options[i].ID == id {
			return &d.Options[i], true
		}
	}
	return nil, false
}

// ChosenOps returns the changes that are in force: those of the chosen option of
// a decided decision, or those of a notice. An open decision has none yet.
func (d *Decision) ChosenOps() []Op {
	switch {
	case d.Class == ClassNotify:
		return d.Ops
	case d.Status == StatusDecided:
		if o, ok := d.Option(d.Decided); ok {
			return o.Ops
		}
	}
	return nil
}

// Impact returns every element the decision touches: what it names under
// affects, and what the changes of any of its options touch.
func (d *Decision) Impact() []ref.Ref {
	seen := map[ref.Ref]bool{}
	var out []ref.Ref
	add := func(r ref.Ref) {
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	for _, r := range d.Affects {
		add(r)
	}
	for _, op := range d.Ops {
		add(op.Ref)
	}
	if d.Status == StatusDecided {
		for _, op := range d.ChosenOps() {
			add(op.Ref)
		}
		return out
	}
	for _, o := range d.Options {
		for _, op := range o.Ops {
			add(op.Ref)
		}
	}
	return out
}

var (
	decisionFile = regexp.MustCompile(`^(\d{4})-([a-z0-9][a-z0-9-]*)\.md$`)
	optionID     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,23}$`)
)

const decisionKeys = "title, class, status, raised, raised_by, decider, affects, builds_on, supersedes, recommended, decided, decided_by, decided_on"

var (
	decideSections = []string{"Question", "Context", "Options", "Recommendation", "Outcome", "Notes"}
	notifySections = []string{"What changed", "Why", "Notes"}
)

// parseDecision reads a decision file. It returns nil when the file is too
// broken to say anything about. Everything it objects to is in the findings.
func parseDecision(file string, data []byte) (*Decision, []Finding) {
	var fs []Finding
	report := func(rule string, line int, msg, fix string) {
		fs = append(fs, Finding{Rule: rule, Severity: Error, File: file, Line: line, Message: msg, Fix: fix})
	}
	m := decisionFile.FindStringSubmatch(path.Base(file))
	if m == nil {
		report(RuleFormat, 0, "the file name is not a decision name", "Name it NNNN-short-title.md, such as 0007-extend-a-loan.md. `accord raise` does this for you.")
		return nil, fs
	}
	sum := sha256.Sum256(data)
	d := &Decision{ID: m[1], Slug: m[2], File: file, Hash: "sha256:" + hex.EncodeToString(sum[:])}

	fmLines, body, bodyLine, err := splitFrontMatter(string(data))
	if err != nil {
		le := err.(lineError)
		report(RuleFormat, le.line, le.msg, "Start the file with the front matter block. `accord raise` writes a correct one.")
		return nil, fs
	}
	fm, err := parseFrontMatter(fmLines)
	if err != nil {
		le := err.(lineError)
		report(RuleFormat, le.line, le.msg, "")
		return nil, fs
	}
	r := newReader(fm)
	d.lines = fm.lines
	d.Title = r.text("title")
	d.Class = r.text("class")
	d.Status = r.text("status")
	d.Raised = r.text("raised")
	d.RaisedBy = r.text("raised_by")
	d.Decider = r.text("decider")
	d.Recommended = r.text("recommended")
	d.Decided = r.text("decided")
	d.DecidedBy = r.text("decided_by")
	d.DecidedOn = r.text("decided_on")
	for _, s := range r.list("affects") {
		parsed, err := ref.Parse(s)
		if err != nil {
			report(RuleFormat, r.line("affects"), err.Error(), "")
			continue
		}
		if parsed.Kind() == ref.Decision || parsed.Kind() == ref.ADR {
			report(RuleFormat, r.line("affects"), fmt.Sprintf("affects lists %s", parsed), "Name other decisions and ADRs under builds_on, not under affects.")
			continue
		}
		d.Affects = append(d.Affects, parsed)
	}
	for _, key := range []string{"builds_on", "supersedes"} {
		for _, s := range r.list(key) {
			if key == "builds_on" && strings.HasPrefix(s, "adr:") {
				if id := strings.TrimPrefix(s, "adr:"); ref.IsDecisionID(id) {
					d.BuildsOnADRs = append(d.BuildsOnADRs, id)
				} else {
					report(RuleFormat, r.line(key), fmt.Sprintf("builds_on lists %q, which is not an ADR number", s), "Write adr: and the four digits, such as adr:0005.")
				}
				continue
			}
			id := strings.TrimPrefix(s, "decision:")
			if !ref.IsDecisionID(id) {
				report(RuleFormat, r.line(key), fmt.Sprintf("%s lists %q, which is not a decision number", key, s), "Write the four digits, such as 0007.")
				continue
			}
			if id == d.ID {
				report(RuleFormat, r.line(key), fmt.Sprintf("%s lists the decision itself", key), "")
				continue
			}
			if key == "builds_on" {
				d.BuildsOn = append(d.BuildsOn, id)
			} else {
				d.Supersedes = append(d.Supersedes, id)
			}
		}
	}
	for _, le := range r.done(decisionKeys) {
		report(RuleFormat, le.line, le.msg, "")
	}

	if d.Title == "" {
		report(RuleFormat, r.line("title"), "the decision has no title", "Add `title:` with the question in a few words.")
	}
	if !validDate(d.Raised) {
		report(RuleFormat, r.line("raised"), fmt.Sprintf("raised is %q", d.Raised), "Write the day it was raised as YYYY-MM-DD.")
	}
	if d.RaisedBy == "" {
		report(RuleFormat, r.line("raised_by"), "raised_by is empty", "Say who raised it: a person's name, or the agent's.")
	}

	var allowed []string
	switch d.Class {
	case ClassDecide:
		allowed = decideSections
		switch d.Status {
		case StatusOpen, StatusDecided, StatusWithdrawn:
		default:
			report(RuleFormat, r.line("status"), fmt.Sprintf("status is %q", d.Status), "A decision is open, decided or withdrawn.")
		}
	case ClassNotify:
		allowed = notifySections
		if d.Status != StatusNoted {
			report(RuleFormat, r.line("status"), fmt.Sprintf("status is %q", d.Status), "A notice has `status: noted`.")
		}
		for key, v := range map[string]string{"decider": d.Decider, "recommended": d.Recommended, "decided": d.Decided, "decided_by": d.DecidedBy, "decided_on": d.DecidedOn} {
			if v != "" {
				report(RuleFormat, r.line(key), fmt.Sprintf("a notice has no %s", key), "Remove the line. If a person has to choose, make it a decision: `class: decide`.")
			}
		}
		if len(d.Supersedes) > 0 {
			report(RuleFormat, r.line("supersedes"), "a notice cannot supersede a decision", "Only a decision that a person has decided replaces an earlier one. Raise a decision with `class: decide`.")
			d.Supersedes = nil
		}
	default:
		report(RuleFormat, r.line("class"), fmt.Sprintf("class is %q", d.Class), "Use `class: decide` for a question a person answers, or `class: notify` for a change an agent may make and log.")
		return d, fs
	}

	// The body: named sections, in any order, nothing outside them.
	pre, sections := splitHeadings(strings.Split(body, "\n"), bodyLine, "## ")
	if text := strings.TrimSpace(strings.Join(pre, "\n")); text != "" {
		report(RuleFormat, bodyLine, "there is text before the first section", "Put everything under a section heading: "+headingList(allowed)+".")
	}
	seen := map[string]bool{}
	for _, s := range sections {
		name := canonicalSection(s.name, allowed)
		if name == "" {
			report(RuleFormat, s.line, fmt.Sprintf("unknown section %q", s.name), "The sections are: "+headingList(allowed)+".")
			continue
		}
		if seen[name] {
			report(RuleFormat, s.line, fmt.Sprintf("the section %q appears twice", name), "")
			continue
		}
		seen[name] = true
		if name == "Options" {
			d.Options = parseOptions(s, report)
			continue
		}
		prose, ops, errs := extractChanges(s.lines, s.line+1)
		for _, le := range errs {
			report(RuleFormat, le.line, le.msg, "")
		}
		if len(ops) > 0 {
			if d.Class == ClassDecide {
				report(RuleFormat, ops[0].Line, "changes are written under the option they belong to", "Move the accord block under the `### option` it describes.")
			} else if name != "What changed" {
				report(RuleFormat, ops[0].Line, "the changes of a notice go under `## What changed`", "")
			} else {
				d.Ops = append(d.Ops, ops...)
			}
		}
		switch name {
		case "Question":
			d.Question = prose
		case "Context":
			d.Context = prose
		case "Recommendation":
			d.Recommendation = prose
		case "Outcome":
			d.Outcome = prose
		case "Notes":
			d.Notes = prose
		case "What changed":
			d.WhatChanged = prose
		case "Why":
			d.Why = prose
		}
	}

	// Template text that was never replaced. `accord raise` marks it with TODO.
	for i, line := range strings.Split(body, "\n") {
		if t := strings.TrimLeft(line, "#: abcdefghijklmnopqrstuvwxyz"); strings.HasPrefix(t, "TODO") && (line == t || strings.HasPrefix(line, "### ")) {
			report(RuleIncomplete, bodyLine+i, "the template text is still there: "+strings.TrimSpace(line), "Replace it with the real content, or delete the line.")
		}
	}

	if d.Class == ClassNotify {
		if d.WhatChanged == "" && len(d.Ops) == 0 {
			report(RuleFormat, bodyLine, "the notice does not say what changed", "Add `## What changed` with a sentence and an accord block listing the changes.")
		}
		if d.Why == "" {
			report(RuleFormat, bodyLine, "the notice does not say why", "Add `## Why` with the reason in a sentence or two.")
		}
		return d, fs
	}

	incomplete := func(line int, msg, fix string) { report(RuleIncomplete, line, msg, fix) }
	if d.Decider == "" {
		incomplete(r.line("decider"), "the decision names no decider", "Add `decider:` with the name of the one person who answers it.")
	}
	if d.Question == "" {
		incomplete(bodyLine, "the decision asks no question", "Add `## Question` with the question in the decider's words, in one or two sentences.")
	}
	if len(d.Options) < 2 {
		incomplete(bodyLine, fmt.Sprintf("the decision offers %d option(s)", len(d.Options)), "Give at least two under `## Options`, each as `### a: Title`. Doing nothing is usually one of them.")
	}
	if _, ok := d.Option(d.Recommended); !ok {
		incomplete(r.line("recommended"), fmt.Sprintf("recommended is %q, which is not one of the options", d.Recommended), "Set `recommended:` to the id of the option you would choose.")
	}
	if d.Recommendation == "" {
		incomplete(bodyLine, "the decision gives no reason for its recommendation", "Add `## Recommendation` and say why, in terms the decider cares about.")
	}

	switch d.Status {
	case StatusDecided:
		if _, ok := d.Option(d.Decided); !ok {
			report(RuleDecidedState, r.line("decided"), fmt.Sprintf("decided is %q, which is not one of the options", d.Decided), "A decision is decided with `accord decide`, which writes these fields.")
		}
		if d.DecidedBy == "" || !validDate(d.DecidedOn) {
			report(RuleDecidedState, r.line("status"), "a decided decision says who decided and on which day", "A decision is decided with `accord decide`, which writes decided_by and decided_on.")
		}
		if d.DecidedBy != "" && d.Decider != "" && !strings.EqualFold(d.DecidedBy, d.Decider) {
			report(RuleDecidedState, r.line("decided_by"), fmt.Sprintf("decided by %s, but the decider is %s", d.DecidedBy, d.Decider), "Only the named decider decides. To hand it over, change `decider:` while the decision is still open.")
		}
	default:
		for key, v := range map[string]string{"decided": d.Decided, "decided_by": d.DecidedBy, "decided_on": d.DecidedOn} {
			if v != "" {
				report(RuleDecidedState, r.line(key), fmt.Sprintf("%s is set, but the status is %s", key, d.Status), "Remove the line. `accord decide` writes it when the decider has chosen.")
			}
		}
		if d.Status == StatusWithdrawn && d.Outcome == "" {
			report(RuleDecidedState, r.line("status"), "a withdrawn decision says why it was withdrawn", "Add `## Outcome` with the reason.")
		}
	}
	return d, fs
}

func validDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func headingList(names []string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = "## " + n
	}
	return strings.Join(out, ", ")
}

func canonicalSection(name string, allowed []string) string {
	for _, a := range allowed {
		if strings.EqualFold(strings.TrimSpace(name), a) {
			return a
		}
	}
	return ""
}

type heading struct {
	name  string
	line  int      // line of the heading
	lines []string // the lines after it, up to the next heading of the same level
}

// splitHeadings cuts lines at headings that start with prefix ("## " or "### ").
// Headings inside fenced code blocks do not count.
func splitHeadings(lines []string, firstLine int, prefix string) (before []string, out []heading) {
	var fence string
	cur := -1
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		if fence == "" {
			if f := fenceOpen(trimmed); f != "" {
				fence = f
			} else if strings.HasPrefix(line, prefix) {
				out = append(out, heading{name: strings.TrimSpace(strings.TrimRight(strings.TrimSpace(line[len(prefix):]), "#")), line: firstLine + i})
				cur = len(out) - 1
				continue
			}
		} else if fenceClose(trimmed, fence) {
			fence = ""
		}
		if cur < 0 {
			before = append(before, line)
		} else {
			out[cur].lines = append(out[cur].lines, line)
		}
	}
	return before, out
}

// fenceOpen returns the fence marker when the line opens a fenced code block.
func fenceOpen(trimmed string) string {
	for _, c := range []byte{'`', '~'} {
		n := 0
		for n < len(trimmed) && trimmed[n] == c {
			n++
		}
		if n >= 3 {
			return trimmed[:n]
		}
	}
	return ""
}

func fenceClose(trimmed, fence string) bool {
	t := strings.TrimRight(trimmed, " \t")
	return len(t) >= len(fence) && strings.Trim(t, fence[:1]) == ""
}

// extractChanges separates the accord blocks from the prose around them.
func extractChanges(lines []string, firstLine int) (prose string, ops []Op, errs []lineError) {
	var text, block []string
	var fence string
	inAccord := false
	for _, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		switch {
		case fence == "":
			if f := fenceOpen(trimmed); f != "" {
				fence = f
				info := strings.TrimSpace(trimmed[len(f):])
				inAccord = info == "accord"
				if inAccord {
					block = append(block, "")
					continue
				}
			}
			text = append(text, line)
			block = append(block, "")
		case fenceClose(trimmed, fence):
			fence = ""
			if inAccord {
				inAccord = false
				block = append(block, "")
				continue
			}
			text = append(text, line)
			block = append(block, "")
		case inAccord:
			block = append(block, line)
		default:
			text = append(text, line)
			block = append(block, "")
		}
	}
	ops, errs = parseChanges(strings.Join(block, "\n"), firstLine)
	return strings.TrimSpace(strings.Join(text, "\n")), ops, errs
}

func parseOptions(s heading, report func(rule string, line int, msg, fix string)) []Option {
	pre, heads := splitHeadings(s.lines, s.line+1, "### ")
	if strings.TrimSpace(strings.Join(pre, "\n")) != "" {
		report(RuleFormat, s.line+1, "there is text under `## Options` before the first option", "Put shared background under `## Context`, and start each option with `### a: Title`.")
	}
	var out []Option
	seen := map[string]bool{}
	for _, h := range heads {
		id, title, ok := strings.Cut(h.name, ":")
		id, title = strings.TrimSpace(id), strings.TrimSpace(title)
		if !ok || !optionID.MatchString(id) || title == "" {
			report(RuleFormat, h.line, fmt.Sprintf("the option heading %q is not `### id: Title`", h.name), "Write a short id, a colon and a title, such as `### a: Keep it as it is`.")
			continue
		}
		if seen[id] {
			report(RuleFormat, h.line, fmt.Sprintf("there are two options named %s", id), "")
			continue
		}
		seen[id] = true
		prose, ops, errs := extractChanges(h.lines, h.line+1)
		for _, le := range errs {
			report(RuleFormat, le.line, le.msg, "")
		}
		if prose == "" {
			report(RuleIncomplete, h.line, fmt.Sprintf("option %s does not say what it means", id), "Describe the option and what follows from choosing it, in a few sentences.")
		}
		out = append(out, Option{ID: id, Title: title, Body: prose, Ops: ops, Line: h.line})
	}
	return out
}
