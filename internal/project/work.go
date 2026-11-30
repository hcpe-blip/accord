package project

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gitlab.com/boozt/insights/accord/internal/ref"
)

// A work item is one piece of work to build, in accord/work, next to the
// decisions it builds from. It is not a ticket: it has no assignee, priority,
// estimate or due date. Its number is its place in the queue.
//
// Anyone writes a draft. Only a person makes it ready, which records in the
// lock what was agreed: the goal, what done means, what is out of scope, and
// the decisions it needs. An agent then takes the next ready item, works on it
// and hands it back for review. Only a person says it is done, or drops it.

// WorkDir holds the work items.
const WorkDir = "accord/work"

// The states of a work item.
const (
	WorkDraft   = "draft"   // being written. Anyone edits it
	WorkReady   = "ready"   // a person agreed to it: it may be built
	WorkDoing   = "doing"   // an agent or a developer is building it
	WorkReview  = "review"  // built, waiting for a person to look
	WorkDone    = "done"    // a person accepted it. Final until a person opens it again
	WorkDropped = "dropped" // a person decided it will not be built
)

// WorkStates lists the states in the order an item moves through them.
var WorkStates = []string{WorkDraft, WorkReady, WorkDoing, WorkReview, WorkDone, WorkDropped}

// agreed reports whether a state means a person made the item ready.
func agreed(status string) bool {
	return status == WorkReady || status == WorkDoing || status == WorkReview || status == WorkDone
}

// WorkItem is one file in accord/work.
type WorkItem struct {
	ID      string // four digits, from the file name
	Slug    string
	File    string
	Title   string
	Status  string
	Needs   []string  // decision numbers
	Covers  []ref.Ref // what it touches
	Context []string  // repository paths to what explains the purpose, anchors allowed
	ReadyBy string
	ReadyOn string

	// The sections, as Markdown.
	Goal       string
	DoneWhen   string
	OutOfScope string
	Log        string

	Checks int    // the checklist items under Done when
	Hash   string // of the goal, done when and out of scope, as a person agreed to them

	lines map[string]int
}

const workKeys = "title, status, needs, covers, context, ready_by, ready_on"

var (
	workSections  = []string{"Goal", "Done when", "Out of scope", "Log"}
	checklistItem = regexp.MustCompile(`^\s*[-*+]\s+\[[ xX]\]\s+\S`)
	tickedBox     = regexp.MustCompile(`^(\s*[-*+]\s+)\[[xX]\]`)
)

// parseWork reads a work item. It returns nil when the file is too broken to
// say anything about.
func parseWork(file string, data []byte) (*WorkItem, []Finding) {
	var fs []Finding
	report := func(line int, msg, fix string) {
		fs = append(fs, Finding{Rule: RuleWorkFormat, Severity: Error, File: file, Line: line, Message: msg, Fix: fix})
	}
	m := decisionFile.FindStringSubmatch(path.Base(file))
	if m == nil {
		report(0, "the file name is not a work item name", "Name it NNNN-short-title.md, such as 0003-markets.md. `accord work new` does this for you.")
		return nil, fs
	}
	w := &WorkItem{ID: m[1], Slug: m[2], File: file}
	fmLines, body, bodyLine, err := splitFrontMatter(string(data))
	if err != nil {
		le := err.(lineError)
		report(le.line, le.msg, "Start the file with the front matter block. `accord work new` writes a correct one.")
		return nil, fs
	}
	fm, err := parseFrontMatter(fmLines)
	if err != nil {
		le := err.(lineError)
		report(le.line, le.msg, "")
		return nil, fs
	}
	r := newReader(fm)
	w.lines = fm.lines
	w.Title = r.text("title")
	w.Status = r.text("status")
	w.ReadyBy = r.text("ready_by")
	w.ReadyOn = r.text("ready_on")
	seen := map[string]bool{}
	for _, s := range r.list("needs") {
		id := strings.TrimPrefix(s, "decision:")
		switch {
		case !ref.IsDecisionID(id):
			report(r.line("needs"), fmt.Sprintf("needs lists %q, which is not a decision number", s), "Write decision: and the four digits, such as decision:0004.")
		case !seen[id]:
			seen[id] = true
			w.Needs = append(w.Needs, id)
		}
	}
	for _, s := range r.list("covers") {
		parsed, err := ref.Parse(s)
		if err != nil {
			report(r.line("covers"), err.Error(), "")
			continue
		}
		if parsed.Kind() == ref.Decision {
			report(r.line("covers"), fmt.Sprintf("covers lists %s", parsed), "Name the decisions the item is built from under needs, not under covers.")
			continue
		}
		w.Covers = append(w.Covers, parsed)
	}
	for _, s := range r.list("context") {
		p, _, _ := strings.Cut(s, "#")
		if p == "" || strings.HasPrefix(p, "/") || filepath.IsAbs(p) || path.Clean(p) != p || strings.HasPrefix(p, "../") {
			report(r.line("context"), fmt.Sprintf("context lists %q, which is not a path in the repository", s), "Write the path from the root of the repository, such as docs/product/brief.md#markets.")
			continue
		}
		w.Context = append(w.Context, s)
	}
	for _, le := range r.done(workKeys) {
		report(le.line, le.msg, "")
	}
	if w.Title == "" {
		report(r.line("title"), "the work item has no title", "Add `title:` with what is built, in a few words.")
	}
	known := false
	for _, s := range WorkStates {
		known = known || s == w.Status
	}
	if !known {
		report(r.line("status"), fmt.Sprintf("status is %q", w.Status), "A work item is draft, ready, doing, review, done or dropped. A new one is a draft.")
	}
	if w.ReadyOn != "" && !validDate(w.ReadyOn) {
		report(r.line("ready_on"), fmt.Sprintf("ready_on is %q", w.ReadyOn), "`accord ready` writes it as YYYY-MM-DD.")
	}
	if w.Status == WorkDraft && (w.ReadyBy != "" || w.ReadyOn != "") {
		report(r.line("status"), "ready_by or ready_on is set, but the status is draft", "Remove ready_by and ready_on. `accord ready` writes them when a person makes the item ready.")
	}

	pre, sections := splitHeadings(strings.Split(body, "\n"), bodyLine, "## ")
	if strings.TrimSpace(strings.Join(pre, "\n")) != "" {
		report(bodyLine, "there is text before the first section", "Put everything under a section heading: "+headingList(workSections)+".")
	}
	have := map[string]bool{}
	for _, s := range sections {
		name := canonicalSection(s.name, workSections)
		if name == "" {
			report(s.line, fmt.Sprintf("unknown section %q", s.name), "The sections are: "+headingList(workSections)+".")
			continue
		}
		if have[name] {
			report(s.line, fmt.Sprintf("the section %q appears twice", name), "")
			continue
		}
		have[name] = true
		text := strings.TrimSpace(strings.Join(s.lines, "\n"))
		switch name {
		case "Goal":
			w.Goal = text
		case "Done when":
			w.DoneWhen = text
			for _, line := range s.lines {
				if checklistItem.MatchString(line) {
					w.Checks++
				}
			}
		case "Out of scope":
			w.OutOfScope = text
		case "Log":
			w.Log = text
		}
	}
	for _, name := range workSections[:3] {
		if !have[name] {
			report(bodyLine, fmt.Sprintf("the section %q is missing", name), "Add `## "+name+"`. `accord work new` writes the skeleton.")
		}
	}
	w.Hash = workHash(w)

	// What a person agrees to must be there, and be real text.
	if agreed(w.Status) {
		if w.Goal == "" {
			report(bodyLine, "the item says nothing under ## Goal", "Say what a user can do when it is built, and why it matters, in two or three sentences.")
		}
		if w.Checks == 0 {
			report(bodyLine, "the item has no checklist under ## Done when", "List what a person checks to call it done, each as `- [ ] ...`.")
		}
		for i, line := range strings.Split(body, "\n") {
			if strings.Contains(line, "TODO") && !strings.HasPrefix(strings.TrimSpace(line), "#") {
				if _, after, _ := strings.Cut(line, "TODO"); strings.HasPrefix(after, ":") {
					report(bodyLine+i, "the template text is still there: "+strings.TrimSpace(line), "Replace it with the real content, or delete the line.")
				}
			}
		}
	}
	return w, fs
}

// workHash fingerprints what a person agrees to when they make an item ready.
// Ticking a box under Done when is progress, not a change, so it does not count.
func workHash(w *WorkItem) string {
	norm := func(s string) string {
		lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
		for i, l := range lines {
			lines[i] = tickedBox.ReplaceAllString(strings.TrimRight(l, " \t"), "$1[ ]")
		}
		return strings.TrimSpace(strings.Join(lines, "\n"))
	}
	sum := sha256.Sum256([]byte("Goal\n" + norm(w.Goal) + "\nDone when\n" + norm(w.DoneWhen) + "\nOut of scope\n" + norm(w.OutOfScope)))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (w *WorkItem) line(key string) int { return w.lines[key] }

func (p *Project) loadWork() {
	entries, err := os.ReadDir(filepath.Join(p.Root, WorkDir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		p.report(RuleSource, WorkDir, 0, err.Error(), "")
		return
	}
	byID := map[string]string{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") || strings.EqualFold(e.Name(), "README.md") {
			continue
		}
		file := WorkDir + "/" + e.Name()
		data, err := os.ReadFile(filepath.Join(p.Root, file))
		if err != nil {
			p.report(RuleSource, file, 0, err.Error(), "")
			continue
		}
		w, findings := parseWork(file, data)
		p.loadFindings = append(p.loadFindings, findings...)
		if w == nil {
			continue
		}
		if other, dup := byID[w.ID]; dup {
			p.report(RuleDuplicateID, file, 0, fmt.Sprintf("%s has the same number as %s", e.Name(), path.Base(other)), "Give the newer of the two the next free number. This happens when two branches each add a work item.")
			continue
		}
		byID[w.ID] = file
		p.Work = append(p.Work, w)
	}
	sort.Slice(p.Work, func(i, j int) bool { return p.Work[i].ID < p.Work[j].ID })
}

// WorkItem returns the work item with this number.
func (p *Project) WorkItem(id string) (*WorkItem, bool) {
	for _, w := range p.Work {
		if w.ID == id {
			return w, true
		}
	}
	return nil, false
}

// WorkState is what follows from a work item and the decisions it needs.
type WorkState struct {
	Waiting []string // the decisions it needs that are not decided
	Blocked bool     // ready or doing, and waiting for a decision. Derived, never stored
	OK      bool     // no rule objects to it
}

// WorkRecord is what the lock holds for a work item: what a person agreed to
// when they made it ready, and how a person closed it.
type WorkRecord struct {
	Ready  string   `json:"ready,omitempty"`  // the hash of the goal, done when and out of scope
	Needs  []string `json:"needs,omitempty"`  // the decisions it needed then. More may be added, none taken away
	Closed string   `json:"closed,omitempty"` // done or dropped, when a person closed it
}

// work applies the rules about work items.
func (e *evaluation) work() {
	p, cur := e.p, e.p.Current
	for id, rec := range p.Lock.Work {
		e.lock.Work[id] = rec // only accord ready, done and drop write these
	}
	// What a decision plans or drafts may be named before it exists.
	planned := map[ref.Ref]bool{}
	for _, d := range p.Decisions {
		if d.Class == ClassDecide && d.Status == StatusOpen {
			for _, o := range d.Options {
				for _, op := range o.Ops {
					planned[op.Ref] = true
				}
			}
		}
		if e.state[d.ID].SupersededBy == "" {
			for _, op := range d.ChosenOps() {
				planned[op.Ref] = true
			}
		}
	}
	present := map[string]bool{}
	for _, w := range p.Work {
		present[w.ID] = true
		st := &WorkState{}
		e.res.Work[w.ID] = st
		for _, id := range w.Needs {
			if _, ok := p.Decision(id); !ok {
				e.add(Finding{Rule: RuleUnknownRef, File: w.File, Line: w.line("needs"), Subject: string(ref.DecisionOf(id)), Message: fmt.Sprintf("needs names decision %s, which does not exist", id), Fix: "Correct the number. `accord show decision` lists the decisions."})
				continue
			}
			if eff := e.state[id].Effective; eff != StatusDecided && eff != StatusNoted {
				st.Waiting = append(st.Waiting, id)
			}
		}
		st.Blocked = (w.Status == WorkReady || w.Status == WorkDoing) && len(st.Waiting) > 0

		// A finished item is history: what it touched may have moved on since.
		if w.Status != WorkDone && w.Status != WorkDropped {
			for _, r := range w.Covers {
				ok := true
				switch r.Kind() {
				case ref.Doc:
					_, ok = p.Doc(r.Path())
				case ref.ADR:
					_, ok = p.ADR(r.Path())
				default:
					ok = cur.Has(r) || planned[r]
				}
				if !ok {
					e.add(Finding{Rule: RuleUnknownRef, File: w.File, Line: w.line("covers"), Subject: string(r), Message: fmt.Sprintf("covers names %s, which does not exist and no decision plans", r), Fix: "Correct the reference. `accord show` lists what exists. Something new can be named once a decision plans it; until then describe it in words under ## Goal."})
				}
			}
			for _, c := range w.Context {
				file, _, _ := strings.Cut(c, "#")
				if _, err := os.Stat(filepath.Join(p.Root, filepath.FromSlash(file))); err != nil {
					e.add(Finding{Rule: RuleUnknownRef, File: w.File, Line: w.line("context"), Message: fmt.Sprintf("context names %s, which does not exist", file), Fix: "Correct the path, from the root of the repository, or remove it."})
				}
			}
		}

		rec, has := p.Lock.Work[w.ID]
		if !p.HasLock {
			// The first sync takes the work as it is for the baseline, like the system.
			base := WorkRecord{}
			if _, ok := p.Config.Decider(w.ReadyBy); ok && agreed(w.Status) && validDate(w.ReadyOn) {
				base.Ready, base.Needs = w.Hash, sortedCopy(w.Needs)
			}
			if w.Status == WorkDone || w.Status == WorkDropped {
				base.Closed = w.Status
			}
			if base.Ready != "" || base.Closed != "" {
				e.lock.Work[w.ID] = base
			}
		}
		without := func(msg, fix string) {
			e.add(Finding{Rule: RuleReadyWithout, File: w.File, Line: w.line("status"), Message: msg, Fix: fix})
		}
		readyFix := fmt.Sprintf("Only a person makes an item ready: `accord ready %s --by <name>`. Until then set `status: draft` and tell the user it waits for them.", w.ID)
		if agreed(w.Status) {
			_, isDecider := p.Config.Decider(w.ReadyBy)
			switch {
			case w.ReadyBy == "" || !validDate(w.ReadyOn):
				without(fmt.Sprintf("work item %s is %s, but it does not say which person made it ready, and when", w.ID, w.Status), readyFix)
			case !isDecider:
				without(fmt.Sprintf("ready_by is %s, who is not one of the project's deciders", w.ReadyBy), readyFix+" The deciders are: "+p.Config.DeciderNames()+".")
			case !has || rec.Ready == "":
				without(fmt.Sprintf("work item %s says %s made it ready, and accord.lock has no record of it", w.ID, w.ReadyBy), readyFix)
			default:
				if rec.Ready != w.Hash {
					e.add(Finding{Rule: RuleReadyChanged, File: w.File, Message: fmt.Sprintf("the goal, done when or out of scope of work item %s changed after %s made it ready", w.ID, w.ReadyBy),
						Fix: fmt.Sprintf("Restore what %s agreed to (`git diff` shows the change), or ask them to run `accord ready %s` again. Tick boxes, add to ## Log and add decisions under needs; change nothing else.", w.ReadyBy, w.ID)})
				}
				for _, id := range rec.Needs {
					if !containsString(w.Needs, id) {
						e.add(Finding{Rule: RuleReadyChanged, File: w.File, Line: w.line("needs"), Subject: string(ref.DecisionOf(id)), Message: fmt.Sprintf("needs no longer names decision %s, which it named when %s made it ready", id, w.ReadyBy),
							Fix: fmt.Sprintf("Put decision:%s back under needs, or ask %s to run `accord ready %s` again.", id, w.ReadyBy, w.ID)})
					}
				}
			}
		}
		if (w.Status == WorkDone || w.Status == WorkDropped) && rec.Closed != w.Status {
			verb := map[string]string{WorkDone: "done", WorkDropped: "drop"}[w.Status]
			without(fmt.Sprintf("work item %s is %s, and accord.lock has no record that a person closed it", w.ID, w.Status),
				fmt.Sprintf("Only a person closes an item: `accord work %s %s`. Restore the status it had and tell the user it waits for them.", verb, w.ID))
		}
		if has && rec.Closed != "" && rec.Closed != w.Status {
			e.add(Finding{Rule: RuleReadyChanged, File: w.File, Line: w.line("status"), Message: fmt.Sprintf("work item %s was closed as %s by a person, and its status is now %s", w.ID, rec.Closed, w.Status),
				Fix: fmt.Sprintf("Restore `status: %s`. To open it again, a person runs `accord ready %s`.", rec.Closed, w.ID)})
		}
	}
	for _, id := range stringKeys(p.Lock.Work) {
		if !present[id] {
			e.add(Finding{Rule: RuleReadyChanged, File: WorkDir, Subject: "work:" + id, Message: fmt.Sprintf("work item %s was made ready or closed by a person, and its file is gone", id), Fix: "Restore it from git. A work item is never deleted: a person drops it with `accord work drop`."})
		}
	}
}

// workOK marks the items no rule objects to. It runs after every rule.
func (e *evaluation) workOK() {
	bad := map[string]bool{}
	for _, f := range e.res.Findings {
		if f.Severity == Error {
			bad[f.File] = true
		}
	}
	for _, w := range e.p.Work {
		e.res.Work[w.ID].OK = !bad[w.File]
	}
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// NextWork returns what to build next: an item already being built, so that it
// is finished first, else the lowest-numbered ready item. Blocked items and
// items a rule objects to are skipped. It returns nil when nothing is ready.
func (p *Project) NextWork(res *Result) *WorkItem {
	for _, status := range []string{WorkDoing, WorkReady} {
		for _, w := range p.Work {
			if st := res.Work[w.ID]; w.Status == status && !st.Blocked && st.OK {
				return w
			}
		}
	}
	return nil
}

// ---------- the writes ----------

// NewWork creates the next work item from the template, as a draft, and returns
// its path from the repository root.
func NewWork(root, title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", errors.New("give the work item a title: what is built, in a few words")
	}
	if _, err := Load(root); err != nil {
		return "", err
	}
	next := 1
	entries, _ := os.ReadDir(filepath.Join(root, WorkDir))
	for _, e := range entries {
		var n int
		if _, err := fmt.Sscanf(e.Name(), "%04d-", &n); err == nil && n >= next {
			next = n + 1
		}
	}
	if next > 9999 {
		return "", errors.New("the work item numbers are used up")
	}
	slug := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(slug) > 48 {
		slug = strings.Trim(slug[:48], "-")
	}
	if slug == "" {
		slug = "work"
	}
	file := fmt.Sprintf("%s/%04d-%s.md", WorkDir, next, slug)
	full := filepath.Join(root, file)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, workTemplate, quoteIfNeeded(title)); err != nil {
		return "", err
	}
	return file, nil
}

const workTemplate = `---
title: %s
status: draft
needs: []
covers: []
context: []
---

## Goal

TODO: What a user can do once this is built, and why it matters. Two or three sentences.

## Done when

- [ ] TODO: Something a person can check, such as "a member sees ..."

## Out of scope

TODO: What this item leaves for later. Write "Nothing." when that is so.

## Log
`

// WorkInput is what a person gives when they make an item ready or close it.
type WorkInput struct {
	ID     string
	By     string
	Reason string // why it is dropped
	On     time.Time
}

// Ready records that a person agreed to a work item: the status, who and when,
// and in the lock what they agreed to. Run on an item that is already ready or
// being built, it records the item as it is now. Run on a done or dropped item,
// it opens it again. The caller makes sure it is a person.
func Ready(root string, in WorkInput) (*WorkItem, error) {
	p, w, err := loadWorkItem(root, in.ID)
	if err != nil {
		return nil, err
	}
	decider, ok := p.Config.Decider(in.By)
	if !ok {
		return nil, fmt.Errorf("%q is not one of the project's deciders (%s): only they make work ready", in.By, p.Config.DeciderNames())
	}
	status := w.Status
	if !agreed(status) || status == WorkDone {
		status = WorkReady
	}
	on := in.On.Format("2006-01-02")
	return changeWork(root, p, w, map[string]string{"status": status, "ready_by": quoteIfNeeded(decider.Name), "ready_on": on},
		fmt.Sprintf("- %s Ready, by %s.", on, decider.Name),
		func(after *WorkItem) WorkRecord { return WorkRecord{Ready: after.Hash, Needs: sortedCopy(after.Needs)} })
}

// MoveWork is what whoever builds an item may do: start it (ready or review to
// doing) and hand it back (doing to review). An agent may run it.
func MoveWork(root, id, to string, on time.Time) (*WorkItem, error) {
	p, w, err := loadWorkItem(root, id)
	if err != nil {
		return nil, err
	}
	res := p.Evaluate()
	day := on.Format("2006-01-02")
	var note string
	switch to {
	case WorkDoing:
		if w.Status != WorkReady && w.Status != WorkReview {
			return nil, fmt.Errorf("work item %s is %s: only a ready item, or one back from review, is started%s", w.ID, w.Status, whoMoves(w))
		}
		if st := res.Work[w.ID]; st.Blocked || (w.Status == WorkReview && len(st.Waiting) > 0) {
			return nil, fmt.Errorf("work item %s waits for %s. Work on something else (`accord work next`) and tell the user who it waits for", w.ID, waitingFor(p, res, w))
		}
		note = fmt.Sprintf("- %s Started.", day)
		if w.Status == WorkReview {
			note = fmt.Sprintf("- %s Back from review.", day)
		}
	case WorkReview:
		if w.Status != WorkDoing {
			return nil, fmt.Errorf("work item %s is %s: only an item being built goes to review", w.ID, w.Status)
		}
		note = fmt.Sprintf("- %s Ready for review.", day)
	default:
		return nil, fmt.Errorf("a work item is moved to doing or review here, not %s", to)
	}
	for _, f := range res.Findings {
		if f.Severity == Error && f.File == w.File {
			return nil, fmt.Errorf("work item %s cannot move while this is wrong: %s\n  %s", w.ID, f.Message, f.Fix)
		}
	}
	return changeWork(root, p, w, map[string]string{"status": to}, note, nil)
}

// CloseWork is a person saying an item is done, or that it will not be built.
// The caller makes sure it is a person.
func CloseWork(root, to string, in WorkInput) (*WorkItem, error) {
	p, w, err := loadWorkItem(root, in.ID)
	if err != nil {
		return nil, err
	}
	decider, ok := p.Config.Decider(in.By)
	if !ok {
		return nil, fmt.Errorf("%q is not one of the project's deciders (%s): only they close work", in.By, p.Config.DeciderNames())
	}
	day := in.On.Format("2006-01-02")
	var note string
	switch to {
	case WorkDone:
		if w.Status != WorkReady && w.Status != WorkDoing && w.Status != WorkReview {
			return nil, fmt.Errorf("work item %s is %s: only an item a person made ready can be done", w.ID, w.Status)
		}
		for _, f := range p.Evaluate().Findings {
			if f.Severity == Error && f.File == w.File {
				return nil, fmt.Errorf("work item %s cannot be done while this is wrong: %s\n  %s", w.ID, f.Message, f.Fix)
			}
		}
		note = fmt.Sprintf("- %s Done, by %s.", day, decider.Name)
		if r := strings.Join(strings.Fields(in.Reason), " "); r != "" {
			note = fmt.Sprintf("- %s Done, by %s: %s", day, decider.Name, r)
		}
	case WorkDropped:
		if w.Status == WorkDone || w.Status == WorkDropped {
			return nil, fmt.Errorf("work item %s is already %s", w.ID, w.Status)
		}
		reason := strings.Join(strings.Fields(in.Reason), " ")
		if reason == "" {
			return nil, errors.New("say why it is dropped: --reason \"...\"")
		}
		note = fmt.Sprintf("- %s Dropped by %s: %s", day, decider.Name, reason)
	default:
		return nil, fmt.Errorf("a work item is closed as done or dropped, not %s", to)
	}
	rec := p.Lock.Work[w.ID]
	rec.Closed = to
	return changeWork(root, p, w, map[string]string{"status": to}, note, func(*WorkItem) WorkRecord { return rec })
}

func loadWorkItem(root, id string) (*Project, *WorkItem, error) {
	p, err := Load(root)
	if err != nil {
		return nil, nil, err
	}
	id = strings.TrimPrefix(id, "work:")
	w, ok := p.WorkItem(id)
	if !ok {
		return nil, nil, fmt.Errorf("there is no work item %s. `accord work` lists them", id)
	}
	return p, w, nil
}

// changeWork writes front matter fields and a line in the Log, and when record
// is given, the item's entry in the lock. When the result breaks a rule about
// the item, it puts both files back and says why.
func changeWork(root string, p *Project, w *WorkItem, fields map[string]string, logLine string, record func(*WorkItem) WorkRecord) (*WorkItem, error) {
	path := filepath.Join(root, w.File)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lockPath := filepath.Join(root, LockFile)
	oldLock, lockErr := os.ReadFile(lockPath)
	updated, err := setFields(string(data), fields)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", w.File, err)
	}
	updated = appendLog(updated, logLine)
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		return nil, err
	}
	restore := func() {
		_ = os.WriteFile(path, data, 0o644)
		if lockErr == nil {
			_ = os.WriteFile(lockPath, oldLock, 0o644)
		}
	}
	p2, err := Load(root)
	if err != nil {
		restore()
		return nil, err
	}
	after, ok := p2.WorkItem(w.ID)
	if !ok {
		restore()
		return nil, fmt.Errorf("%s does not read as a work item after the change, so nothing was written", w.File)
	}
	if record != nil {
		if !p2.HasLock {
			restore()
			return nil, errors.New("there is no accord.lock yet. Run `accord sync` first")
		}
		lock := p2.Lock
		lock.Work[w.ID] = record(after)
		if err := lock.write(root); err != nil {
			restore()
			return nil, err
		}
		if p2, err = Load(root); err != nil {
			restore()
			return nil, err
		}
	}
	for _, f := range p2.Evaluate().Findings {
		if f.Severity == Error && f.File == w.File && f.Rule != RuleStale {
			restore()
			return nil, fmt.Errorf("work item %s would not pass the rules, so nothing was written: %s\n  %s", w.ID, f.Message, f.Fix)
		}
	}
	after, _ = p2.WorkItem(w.ID)
	return after, nil
}

// setFields sets front matter keys, replacing a line that is there and adding
// the others at the end of the block, in the order given by workKeys.
func setFields(src string, fields map[string]string) (string, error) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(src, "\n")
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			end = i
			break
		}
	}
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" || end < 0 {
		return "", errors.New("the front matter block is not closed")
	}
	front := append([]string{}, lines[:end]...)
	for _, key := range strings.Split(workKeys, ", ") {
		v, ok := fields[key]
		if !ok {
			continue
		}
		done := false
		for i, l := range front {
			if strings.HasPrefix(l, key+":") {
				front[i] = key + ": " + v
				done = true
			}
		}
		if !done {
			front = append(front, key+": "+v)
		}
	}
	return strings.Join(append(front, lines[end:]...), "\n"), nil
}

// appendLog adds a line to the end of ## Log, creating the section when missing.
func appendLog(src, line string) string {
	lines := strings.Split(strings.TrimRight(src, "\n"), "\n")
	_, heads := splitHeadings(lines, 0, "## ")
	for i, h := range heads {
		if !strings.EqualFold(h.name, "Log") {
			continue
		}
		insert := len(lines)
		if i+1 < len(heads) {
			insert = heads[i+1].line
		}
		for insert > h.line+1 && strings.TrimSpace(lines[insert-1]) == "" {
			insert--
		}
		add := []string{line}
		if !strings.HasPrefix(strings.TrimSpace(lines[insert-1]), "- ") {
			add = []string{"", line}
		}
		out := append(append(append([]string{}, lines[:insert]...), add...), lines[insert:]...)
		return strings.Join(out, "\n") + "\n"
	}
	return strings.Join(lines, "\n") + "\n\n## Log\n\n" + line + "\n"
}

func sortedCopy(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

func whoMoves(w *WorkItem) string {
	switch w.Status {
	case WorkDraft:
		return fmt.Sprintf(". A person makes it ready first: `accord ready %s`", w.ID)
	case WorkDone, WorkDropped:
		return fmt.Sprintf(". To open it again, a person runs `accord ready %s`", w.ID)
	}
	return ""
}

// waitingFor says in words which decisions an item waits for, and whose they are.
func waitingFor(p *Project, res *Result, w *WorkItem) string {
	var out []string
	for _, id := range res.Work[w.ID].Waiting {
		d, _ := p.Decision(id)
		s := fmt.Sprintf("decision %s (%s", id, res.Decisions[id].Effective)
		if d.Status == StatusOpen && d.Decider != "" {
			s += ", for " + d.Decider
		}
		out = append(out, s+")")
	}
	return strings.Join(out, " and ")
}

// WaitingFor says in words which decisions an item waits for, and whose they are.
func (p *Project) WaitingFor(res *Result, w *WorkItem) string { return waitingFor(p, res, w) }
