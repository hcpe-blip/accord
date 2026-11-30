package project

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"gitlab.com/boozt/insights/accord/internal/model"
	"gitlab.com/boozt/insights/accord/internal/ref"
)

// Result is what the rules say about a project at one moment. Every command
// works from it: check prints the findings, sync writes the lock, and the
// interface draws the rest.
type Result struct {
	Findings    []Finding
	Lock        *Lock                     // the lock as `accord sync` would write it
	Decisions   map[string]*DecisionState // by decision number
	ADRs        map[string]*ADRState      // by ADR number
	Work        map[string]*WorkState     // by work item number
	Deps        map[ref.Ref][]Dependency  // what each subject depends on
	Stale       map[ref.Ref][]Dependency  // the subjects that must be looked at again, with what changed
	Unaccounted map[ref.Ref][]string      // per element: the changes nothing explains, in words
}

// The phases of a decision's changes.
const (
	PhaseDrafted = "drafted" // proposed by an open decision
	PhasePlanned = "planned" // decided, not yet built
	PhaseLanded  = "landed"  // decided and built, or logged by a notice
	PhaseVoid    = "void"    // decided, then superseded before it was built
)

// DecisionState is what follows from a decision and everything around it.
type DecisionState struct {
	Effective    string // open, decided, withdrawn, noted or superseded
	SupersededBy string
	Changes      []ChangeState // the changes in force: the chosen option's, or a notice's
	Landed       int
	Phase        string // of its changes. Empty when it changes nothing in the model
	Stale        bool
}

// ADRState is what follows from an ADR and the ADRs around it.
type ADRState struct {
	Effective    string // proposed, accepted, rejected or superseded
	SupersededBy string
}

// ChangeState is one change of a decision and whether it has been carried out.
type ChangeState struct {
	Op     Op
	Landed bool
}

// Dependency is one thing a subject depends on.
type Dependency struct {
	On      ref.Ref
	Own     bool   // only the element itself counts, not what is inside it
	Why     string // set for links: the reason given in the config
	Now     string // its fingerprint now
	Was     string // its fingerprint when the subject was last confirmed
	Changed bool
}

type evaluation struct {
	p        *Project
	res      *Result
	lock     *Lock
	state    map[string]*DecisionState
	open     map[ref.Ref]bool // elements with a change nothing accounts for
	differed map[string]bool  // decision and change already reported as differing
	landing  map[string]bool  // decisions with a change that landed in this evaluation
}

// Evaluate applies every rule.
func (p *Project) Evaluate() *Result {
	e := &evaluation{
		p: p,
		res: &Result{
			Decisions:   map[string]*DecisionState{},
			ADRs:        map[string]*ADRState{},
			Work:        map[string]*WorkState{},
			Deps:        map[ref.Ref][]Dependency{},
			Stale:       map[ref.Ref][]Dependency{},
			Unaccounted: map[ref.Ref][]string{},
		},
		lock:     newLock(),
		open:     map[ref.Ref]bool{},
		differed: map[string]bool{},
		landing:  map[string]bool{},
	}
	e.state = e.res.Decisions
	e.res.Findings = append(e.res.Findings, p.loadFindings...)
	for k, v := range p.Lock.Elements {
		e.lock.Elements[k] = v
	}
	for k, v := range p.Lock.Decided {
		e.lock.Decided[k] = v
	}
	for k, v := range p.Lock.Landed {
		e.lock.Landed[k] = append([]string(nil), v...)
	}
	for _, d := range p.Decisions {
		e.state[d.ID] = &DecisionState{Effective: d.Status}
	}
	e.relations()
	e.decided()
	e.adrs()
	e.account()
	e.possible()
	e.prior()
	e.notices()
	e.phases()
	e.confirmations()
	e.work()
	e.lockState()
	e.workOK()
	sortFindings(e.res.Findings)
	e.res.Lock = e.lock.normal()
	return e.res
}

func (e *evaluation) add(f Finding) {
	if f.Severity == "" {
		f.Severity = Error
	}
	e.res.Findings = append(e.res.Findings, f)
}

// relations checks builds_on and supersedes, and works out which decisions have
// been superseded. Only a decided decision supersedes another.
func (e *evaluation) relations() {
	for _, d := range e.p.Decisions {
		for _, id := range d.BuildsOn {
			if _, ok := e.p.Decision(id); !ok {
				e.add(Finding{Rule: RuleUnknownRef, File: d.File, Line: d.lines["builds_on"], Message: fmt.Sprintf("builds_on names decision %s, which does not exist", id), Fix: "Correct the number."})
			}
		}
		for _, id := range d.Supersedes {
			old, ok := e.p.Decision(id)
			switch {
			case !ok:
				e.add(Finding{Rule: RuleUnknownRef, File: d.File, Line: d.lines["supersedes"], Message: fmt.Sprintf("supersedes names decision %s, which does not exist", id), Fix: "Correct the number."})
			case old.Status == StatusOpen:
				e.add(Finding{Rule: RuleUnknownRef, File: d.File, Line: d.lines["supersedes"], Message: fmt.Sprintf("supersedes names decision %s, which is still open", id), Fix: fmt.Sprintf("Only a decided decision can be superseded. Withdraw %s instead, or fold this question into it.", id)})
			case old.Status == StatusWithdrawn:
				e.add(Finding{Rule: RuleUnknownRef, File: d.File, Line: d.lines["supersedes"], Message: fmt.Sprintf("supersedes names decision %s, which was withdrawn", id), Fix: "A withdrawn decision decided nothing, so there is nothing to supersede. Remove it from supersedes."})
			case d.Class == ClassDecide && d.Status == StatusDecided:
				if st := e.state[id]; st.SupersededBy == "" {
					st.SupersededBy = d.ID
					st.Effective = "superseded"
				}
			}
		}
	}
}

// decided checks the outcome of decisions against the config and the lock.
func (e *evaluation) decided() {
	present := map[string]bool{}
	for _, d := range e.p.Decisions {
		if d.Class != ClassDecide {
			continue
		}
		if d.Status == StatusOpen && d.Decider != "" {
			if _, ok := e.p.Config.Decider(d.Decider); !ok {
				e.add(Finding{Rule: RuleIncomplete, File: d.File, Line: d.lines["decider"], Message: fmt.Sprintf("the decider %s is not one of the project's deciders", d.Decider), Fix: "Name one of: " + e.p.Config.DeciderNames() + ". The list is in accord/accord.json, which people maintain."})
			}
		}
		if d.Status != StatusDecided {
			continue
		}
		present[d.ID] = true
		recorded, ok := e.p.Lock.Decided[d.ID]
		switch {
		case !ok:
			e.lock.Decided[d.ID] = d.Hash
		case recorded != d.Hash:
			e.add(Finding{Rule: RuleDecidedEdited, File: d.File, Message: fmt.Sprintf("decision %s was changed after it was decided", d.ID), Fix: fmt.Sprintf("Restore the file (`git checkout -- %s`). A decided decision stays as it was decided. To reverse or amend it, raise a new decision with `supersedes: [%s]`.", d.File, d.ID)})
		}
	}
	for _, id := range stringKeys(e.p.Lock.Decided) {
		if !present[id] && !strings.HasPrefix(id, "adr:") {
			e.add(Finding{Rule: RuleDecidedEdited, File: DecisionsDir, Subject: "decision:" + id, Message: fmt.Sprintf("decision %s was decided, and its file is now gone or no longer decided", id), Fix: "Restore the file from git. A decided decision is never deleted or reopened: a new decision supersedes it."})
		}
	}
}

// adrs checks the architecture decision records: who may decide them, that a
// settled one stays as it was settled, and what supersedes what.
func (e *evaluation) adrs() {
	p := e.p
	present := map[string]bool{}
	for _, a := range p.ADRs {
		e.res.ADRs[a.ID] = &ADRState{Effective: a.Status}
		subject := "adr:" + a.ID
		if a.Status == ADRProposed {
			for _, name := range a.Deciders {
				if _, ok := p.Config.Decider(name); !ok {
					e.add(Finding{Rule: RuleIncomplete, File: a.File, Line: a.line("deciders"), Message: fmt.Sprintf("the decider %s is not one of the project's deciders", name), Fix: "Name one of: " + p.Config.DeciderNames() + ". The list is in accord/accord.json, which people maintain."})
				}
			}
		}
		if !a.Settled() {
			continue
		}
		if a.DecidedBy != "" {
			if _, ok := p.Config.Decider(a.DecidedBy); !ok {
				e.add(Finding{Rule: RuleDecidedState, File: a.File, Line: a.line("decided"), Message: fmt.Sprintf("decided by %s, who is not one of the project's deciders", a.DecidedBy), Fix: "Only a person listed under deciders in accord/accord.json settles an ADR."})
			}
		}
		present[subject] = true
		recorded, ok := p.Lock.Decided[subject]
		switch {
		case !ok:
			e.lock.Decided[subject] = a.Hash
		case recorded != a.Hash:
			e.add(Finding{Rule: RuleDecidedEdited, File: a.File, Message: fmt.Sprintf("ADR %s was changed after it was %s", a.ID, a.Status), Fix: fmt.Sprintf("Restore the file (`git checkout -- %s`). A settled ADR stays as it was settled. To change course, write a new ADR with `* **Supersedes**: %s`.", a.File, a.ID)})
		}
	}
	for _, key := range stringKeys(p.Lock.Decided) {
		if strings.HasPrefix(key, "adr:") && !present[key] {
			e.add(Finding{Rule: RuleDecidedEdited, File: path.Dir(p.Config.ADRs), Subject: key, Message: fmt.Sprintf("ADR %s was settled, and its file is now gone or no longer settled", strings.TrimPrefix(key, "adr:")), Fix: "Restore the file from git. A settled ADR is never deleted or reopened: a new ADR supersedes it."})
		}
	}
	for _, a := range p.ADRs {
		for _, id := range a.Supersedes {
			old, ok := p.ADR(id)
			switch {
			case !ok:
				e.add(Finding{Rule: RuleUnknownRef, File: a.File, Line: a.line("supersedes"), Message: fmt.Sprintf("supersedes ADR %s, which does not exist", id), Fix: "Correct the number."})
			case old.Status != ADRAccepted:
				e.add(Finding{Rule: RuleUnknownRef, File: a.File, Line: a.line("supersedes"), Message: fmt.Sprintf("supersedes ADR %s, which is %s", id, old.Status), Fix: "Only an accepted ADR can be superseded. A proposed one is changed in place; a rejected one decided nothing."})
			case a.Status == ADRAccepted:
				if st := e.res.ADRs[id]; st.SupersededBy == "" {
					st.SupersededBy = a.ID
					st.Effective = adrSuperseded
				}
			}
		}
	}
	for _, d := range p.Decisions {
		for _, id := range d.BuildsOnADRs {
			if _, ok := p.ADR(id); !ok {
				e.add(Finding{Rule: RuleUnknownRef, File: d.File, Line: d.lines["builds_on"], Message: fmt.Sprintf("builds_on names ADR %s, which does not exist", id), Fix: "Correct the number, or set `adrs` in accord/accord.json so that accord reads the ADRs."})
			}
		}
	}
}

type opSource struct {
	d     *Decision
	op    Op
	class string
}

// account compares the system with what the lock has accounted for. Each
// difference must be explained by a change that is in force: one of a decided
// decision, or one of a notice where the policy allows a notice. What is
// explained moves into the lock. What is not becomes a finding.
func (e *evaluation) account() {
	p, cur := e.p, e.p.Current
	bySource := map[ref.Ref][]opSource{}
	var sources []opSource
	for _, d := range p.Decisions {
		if e.state[d.ID].SupersededBy != "" {
			continue // superseded before it was built: its remaining changes are void
		}
		class := ClassDecide
		if d.Class == ClassNotify {
			class = ClassNotify
		}
		for _, op := range d.ChosenOps() {
			if p.Lock.landed(d.ID, op) {
				continue
			}
			s := opSource{d, op, class}
			sources = append(sources, s)
			bySource[op.Ref] = append(bySource[op.Ref], s)
		}
	}
	find := func(r ref.Ref, kind OpKind) *opSource {
		for i := range bySource[r] {
			if bySource[r][i].op.Kind == kind {
				return &bySource[r][i]
			}
		}
		return nil
	}
	allowed := func(s *opSource, required string) bool { return classRank[s.class] >= classRank[required] }

	if !p.HasLock {
		// The first sync takes the system as it is for the baseline.
		for _, r := range cur.Refs() {
			attrs, _ := cur.Attrs(r)
			e.lock.Elements[r] = model.Compact(attrs)
		}
	} else {
		seen := map[ref.Ref]bool{}
		var refs []ref.Ref
		for _, r := range cur.Refs() {
			seen[r] = true
			refs = append(refs, r)
		}
		for r := range p.Lock.Elements {
			if !seen[r] {
				refs = append(refs, r)
			}
		}
		sort.Slice(refs, func(i, j int) bool { return refs[i] < refs[j] })

		for _, r := range refs {
			old, inLock := p.Lock.Elements[r]
			full, inCur := cur.Attrs(r)
			now := model.Compact(full)
			kind := r.Kind()
			switch {
			case !inLock && inCur:
				required := p.Config.Class(kind, "add")
				s := find(r, Add)
				switch {
				case s != nil && !satisfied(s.op, cur):
					e.differs(s, cur)
					e.open[r] = true
				case s != nil && allowed(s, required):
					e.lock.Elements[r] = now
				case s != nil:
					e.open[r] = true // the notice may not carry this change: reported by the needs-decision rule
				case required == ClassAutonomous:
					e.lock.Elements[r] = now
				default:
					e.unaccounted(r, "was added", "add", required)
				}
			case inLock && !inCur:
				required := p.Config.Class(kind, "remove")
				s := find(r, Remove)
				for anc, ok := r.Parent(); s == nil && ok; anc, ok = anc.Parent() {
					s = find(anc, Remove) // removing a table removes its columns
				}
				if s == nil && kind == ref.State {
					if parent := old["parent"]; parent != "" {
						chart, _, _ := strings.Cut(r.Path(), "/")
						s = find(ref.StateOf(chart, parent), Remove)
					}
				}
				switch {
				case s != nil && allowed(s, required):
					delete(e.lock.Elements, r)
				case s != nil:
					e.open[r] = true
				case required == ClassAutonomous:
					delete(e.lock.Elements, r)
				default:
					e.unaccounted(r, "was removed", "remove", required)
				}
			case inLock && inCur:
				accounted := map[string]string{}
				for k, v := range old {
					accounted[k] = v
				}
				var loose []string
				required := ClassAutonomous
				s := find(r, Change)
				for _, k := range changedKeys(old, now) {
					class := p.Config.Class(kind, "change."+k)
					want, covered := "", false
					if s != nil {
						want, covered = s.op.To[k]
					}
					switch {
					case covered && full[k] != want:
						e.differs(s, cur)
						e.open[r] = true
						continue
					case covered && allowed(s, class):
					case covered:
						e.open[r] = true
						continue
					case class == ClassAutonomous:
					default:
						loose = append(loose, fmt.Sprintf("%s: %s → %s", k, show(old[k]), show(now[k])))
						if classRank[class] > classRank[required] {
							required = class
						}
						continue
					}
					if v, ok := now[k]; ok {
						accounted[k] = v
					} else {
						delete(accounted, k)
					}
				}
				e.lock.Elements[r] = accounted
				if len(loose) > 0 {
					e.unaccounted(r, "changed ("+strings.Join(loose, "; ")+")", "change", required)
				}
			}
		}
	}

	// A change has landed when the system is what it says and nothing about the
	// element is left unexplained. It stays landed whatever happens to the element later.
	for _, s := range sources {
		if e.open[s.op.Ref] || !satisfied(s.op, cur) {
			continue
		}
		if s.class == ClassNotify && classRank[p.Config.OpClass(s.op)] > classRank[ClassNotify] {
			continue
		}
		e.lock.Landed[s.d.ID] = append(e.lock.Landed[s.d.ID], s.op.Key())
		e.landing[s.d.ID] = true
	}
	for id := range e.lock.Landed {
		sort.Strings(e.lock.Landed[id])
	}
}

func changedKeys(a, b map[string]string) []string {
	var keys []string
	for k, v := range a {
		if b[k] != v {
			keys = append(keys, k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// differs reports that an element is not what the decision in force says.
func (e *evaluation) differs(s *opSource, cur *model.Set) {
	if key := s.d.ID + " " + s.op.Key(); e.differed[key] {
		return
	} else {
		e.differed[key] = true
	}
	what := "decision " + s.d.ID
	fix := fmt.Sprintf("Build what was decided. If that turns out to be wrong, raise a decision with `supersedes: [%s]` and wait for it.", s.d.ID)
	if s.class == ClassNotify {
		what = "notice " + s.d.ID
		fix = "Correct the notice so that it says what was done."
	}
	e.add(Finding{Rule: RuleDiffers, File: s.d.File, Line: s.op.Line, Subject: string(s.op.Ref),
		Message: fmt.Sprintf("%s says `%s`, but in the system %s", what, s.op.Key(), strings.Join(mismatches(s.op, cur), "; ")),
		Fix:     fix})
}

// unaccounted reports a change nothing explains, and says what would explain it.
func (e *evaluation) unaccounted(r ref.Ref, what, facet, required string) {
	e.open[r] = true
	e.res.Unaccounted[r] = append(e.res.Unaccounted[r], what)
	msg := fmt.Sprintf("%s %s, and nothing accounts for it", r, what)
	var fix string
	// Is the change waiting in a decision that is not in force?
	for _, d := range e.p.Decisions {
		if d.Class != ClassDecide {
			continue
		}
		for _, o := range d.Options {
			for _, op := range o.Ops {
				if op.Ref != r {
					continue
				}
				switch {
				case d.Status == StatusOpen:
					fix = fmt.Sprintf("Decision %s proposes this and is still open. The change cannot land before %s has decided: take it out of the code until then, or ask for the decision.", d.ID, d.Decider)
				case d.Status == StatusDecided && d.Decided != o.ID:
					fix = fmt.Sprintf("Decision %s was decided for option %s, and this change belongs to option %s. Take it out, or raise a decision that supersedes %s.", d.ID, d.Decided, o.ID, d.ID)
				case e.state[d.ID].SupersededBy != "":
					fix = fmt.Sprintf("Decision %s decided this, but %s superseded it before it was built. Take the change out, or raise a new decision.", d.ID, e.state[d.ID].SupersededBy)
				}
			}
		}
	}
	if fix == "" {
		switch required {
		case ClassNotify:
			fix = "The policy lets you make this change and log it. Run `accord raise --notice \"<what changed>\"`, list the change in its accord block, then `accord sync`."
		default:
			fix = fmt.Sprintf("A change like this (%s.%s) needs a decision by a person. Take it out of the code, run `accord raise \"<the question>\"`, describe the change under an option, and wait for %s to decide.", r.Kind(), facet, e.p.Config.DeciderNames())
		}
	}
	e.add(Finding{Rule: RuleUnaccounted, Subject: string(r), Message: msg, Fix: fix})
}

// possible checks that pending changes fit the system: they add what is not
// there and change or remove what is, and what they refer to exists.
func (e *evaluation) possible() {
	cur := e.p.Current
	for _, d := range e.p.Decisions {
		st := e.state[d.ID]
		switch {
		case d.Class == ClassDecide && d.Status == StatusOpen:
			allAdded := map[ref.Ref]bool{}
			for _, o := range d.Options {
				added := map[ref.Ref]bool{}
				for _, op := range o.Ops {
					if op.Kind == Add {
						added[op.Ref] = true
						allAdded[op.Ref] = true
					}
				}
				for _, op := range o.Ops {
					e.fits(d, op, added)
				}
			}
			for _, r := range d.Affects {
				e.exists(d.File, d.lines["affects"], r, allAdded, "affects names")
			}
		case d.Class == ClassDecide && d.Status == StatusDecided && st.SupersededBy == "":
			for _, op := range d.ChosenOps() {
				if e.lock.landed(d.ID, op) {
					continue
				}
				if op.Kind == Add && cur.Has(op.Ref) && !satisfied(op, cur) && !e.open[op.Ref] {
					e.differs(&opSource{d, op, ClassDecide}, cur)
				}
			}
		}
	}
	for _, doc := range e.p.Docs {
		for _, r := range doc.Refs {
			e.exists(doc.File, doc.refLines[r], r, nil, "the page describes")
		}
	}
	for i, l := range e.p.Config.Links {
		for _, r := range []ref.Ref{l.When, l.Recheck} {
			if r.IsElement() && !cur.Has(r) {
				e.add(Finding{Rule: RuleUnknownRef, Severity: Warning, File: ConfigFile, Message: fmt.Sprintf("link %d names %s, which does not exist", i+1, r), Fix: "Correct or remove the link in accord/accord.json. Until then it has no effect."})
			}
		}
	}
}

// fits checks one pending change of an open decision against the system.
func (e *evaluation) fits(d *Decision, op Op, added map[ref.Ref]bool) {
	cur := e.p.Current
	bad := func(msg, fix string) {
		e.add(Finding{Rule: RuleImpossible, File: d.File, Line: op.Line, Subject: string(op.Ref), Message: msg, Fix: fix})
	}
	there := func(r ref.Ref) bool { return cur.Has(r) || added[r] }
	switch op.Kind {
	case Add:
		if cur.Has(op.Ref) {
			bad(fmt.Sprintf("`add %s`: it already exists", op.Ref), "Use `change` to alter it, or drop the line.")
			return
		}
		if parent, ok := op.Ref.Parent(); ok && !there(parent) {
			bad(fmt.Sprintf("`add %s`: %s does not exist and this option does not add it", op.Ref, parent), fmt.Sprintf("Add `add %s` to the same block, or correct the name.", parent))
		}
		if op.Ref.Kind() == ref.Transition {
			chart, _, _, to := ref.TransitionParts(op.Ref)
			for _, target := range strings.Split(to, "+") {
				if target != ref.None && !there(ref.StateOf(chart, target)) {
					bad(fmt.Sprintf("`add %s`: the target state %s does not exist and this option does not add it", op.Ref, target), "Add the state in the same block, or correct the name.")
				}
			}
		}
	case Change, Remove:
		if !cur.Has(op.Ref) {
			bad(fmt.Sprintf("`%s`: it does not exist", op.Key()), "Correct the reference. `accord show` lists what exists.")
			return
		}
	}
	if target := op.To["references"]; target != "" {
		if r, err := ref.Parse("field:" + target); err != nil || !there(r) {
			bad(fmt.Sprintf("`%s`: references %s, which does not exist and this option does not add", op.Key(), target), "Write the target as schema.table.column.")
		}
	}
	if parent := op.To["parent"]; parent != "" && op.Ref.Kind() == ref.State {
		chart, _, _ := strings.Cut(op.Ref.Path(), "/")
		if !there(ref.StateOf(chart, parent)) {
			bad(fmt.Sprintf("`%s`: the parent state %s does not exist and this option does not add it", op.Key(), parent), "")
		}
	}
}

// exists checks that a reference points at something.
func (e *evaluation) exists(file string, line int, r ref.Ref, added map[ref.Ref]bool, lead string) {
	ok := true
	switch r.Kind() {
	case ref.Doc:
		_, ok = e.p.Doc(r.Path())
	case ref.Decision:
		_, ok = e.p.Decision(r.Path())
	default:
		ok = e.p.Current.Has(r) || added[r]
	}
	if !ok {
		e.add(Finding{Rule: RuleUnknownRef, File: file, Line: line, Subject: string(r), Message: fmt.Sprintf("%s %s, which does not exist", lead, r), Fix: "Correct the reference, or remove it if the thing is gone. `accord show` lists what exists."})
	}
}

// prior makes a new decision face the decisions already made about the same
// things. This is how an old decision gets looked at again without anyone
// having to remember it.
func (e *evaluation) prior() {
	for _, d := range e.p.Decisions {
		if d.Class != ClassDecide || d.Status != StatusOpen {
			continue
		}
		named := map[string]bool{}
		for _, id := range append(append([]string(nil), d.BuildsOn...), d.Supersedes...) {
			named[id] = true
		}
		impact := d.Impact()
		for _, q := range e.p.Decisions {
			if q.ID == d.ID || q.Class != ClassDecide || q.Status != StatusDecided || e.state[q.ID].SupersededBy != "" || named[q.ID] {
				continue
			}
			if a, b, ok := overlap(impact, q.Impact()); ok {
				where := string(a)
				if a != b {
					where = fmt.Sprintf("%s (decision %s is about %s)", a, q.ID, b)
				}
				e.add(Finding{Rule: RulePrior, File: d.File, Line: d.lines["builds_on"], Subject: "decision:" + q.ID,
					Message: fmt.Sprintf("this decision touches %s, which decision %s (%q) already shaped", where, q.ID, q.Title),
					Fix:     fmt.Sprintf("Read decision %s. Add %s to builds_on if this decision keeps it, or to supersedes if it replaces it.", q.ID, q.ID)})
			}
		}
	}
}

func overlap(a, b []ref.Ref) (ref.Ref, ref.Ref, bool) {
	for _, x := range a {
		for _, y := range b {
			if x.IsElement() && y.IsElement() && ref.Related(x, y) {
				return x, y, true
			}
		}
	}
	return "", "", false
}

// notices keeps a notice to what an agent may do alone, and to what was done.
func (e *evaluation) notices() {
	for _, d := range e.p.Decisions {
		if d.Class != ClassNotify {
			continue
		}
		for _, op := range d.Ops {
			if class := e.p.Config.OpClass(op); classRank[class] > classRank[ClassNotify] {
				e.add(Finding{Rule: RuleNeedsDecision, File: d.File, Line: op.Line, Subject: string(op.Ref),
					Message: fmt.Sprintf("`%s` is more than a notice may carry: the policy asks for a decision", op.Key()),
					Fix:     fmt.Sprintf("Take the change out of the code and raise a decision for it (`accord raise \"<the question>\"`). One of %s decides.", e.p.Config.DeciderNames())})
				continue
			}
			if !e.lock.landed(d.ID, op) {
				msg := fmt.Sprintf("the notice says `%s`, but the system does not show it", op.Key())
				if cur := e.p.Current; cur.Has(op.Ref) && op.Kind != Remove {
					msg += ": " + strings.Join(mismatches(op, cur), "; ")
				}
				e.add(Finding{Rule: RuleNotMade, File: d.File, Line: op.Line, Subject: string(op.Ref), Message: msg,
					Fix: "A notice records a change that has been made. Make the change and run `accord snapshot`, correct the notice, or turn it into a decision if it is a proposal."})
			}
		}
	}
}

// phases fills in the state of every decision's changes.
func (e *evaluation) phases() {
	for _, d := range e.p.Decisions {
		st := e.state[d.ID]
		for _, op := range d.ChosenOps() {
			landed := e.lock.landed(d.ID, op)
			st.Changes = append(st.Changes, ChangeState{Op: op, Landed: landed})
			if landed {
				st.Landed++
			}
		}
		switch {
		case d.Class == ClassDecide && d.Status == StatusOpen:
			for _, o := range d.Options {
				if len(o.Ops) > 0 {
					st.Phase = PhaseDrafted
				}
			}
		case len(st.Changes) == 0:
		case st.Landed == len(st.Changes):
			st.Phase = PhaseLanded
		case st.SupersededBy != "":
			st.Phase = PhaseVoid
		default:
			st.Phase = PhasePlanned
		}
	}
}

type depSpec struct {
	on   ref.Ref
	own  bool // only the element itself, not what is inside it
	why  string
	file string
}

// confirmations works out what depends on what, and which of those dependencies
// have changed since the dependent was last confirmed.
func (e *evaluation) confirmations() {
	p, cur := e.p, e.p.Current
	subjects := map[ref.Ref][]depSpec{}
	files := map[ref.Ref]string{}
	add := func(subject ref.Ref, d depSpec) {
		for i, have := range subjects[subject] {
			if have.on == d.on {
				if !d.own {
					subjects[subject][i].own = false
				}
				return
			}
		}
		subjects[subject] = append(subjects[subject], d)
	}
	opDeps := func(subject ref.Ref, ops []Op, skipLanded string) {
		added := map[ref.Ref]bool{}
		for _, op := range ops {
			if op.Kind == Add {
				added[op.Ref] = true
			}
		}
		for _, op := range ops {
			if skipLanded != "" && e.lock.landed(skipLanded, op) {
				continue
			}
			switch op.Kind {
			case Add:
				if parent, ok := op.Ref.Parent(); ok && !added[parent] {
					add(subject, depSpec{on: parent, own: true})
				}
			default:
				add(subject, depSpec{on: op.Ref})
			}
		}
	}

	for _, doc := range p.Docs {
		s := ref.DocOf(doc.Slug)
		files[s] = doc.File
		for _, r := range doc.Refs {
			if r.Kind() != ref.Doc {
				add(s, depSpec{on: r})
			}
		}
	}
	for _, d := range p.Decisions {
		if d.Class != ClassDecide {
			continue
		}
		s := ref.DecisionOf(d.ID)
		files[s] = d.File
		switch {
		case d.Status == StatusOpen:
			for _, r := range d.Affects {
				if r.IsElement() {
					add(s, depSpec{on: r})
				}
			}
			for _, o := range d.Options {
				opDeps(s, o.Ops, "")
			}
			for _, id := range append(append([]string(nil), d.BuildsOn...), d.Supersedes...) {
				add(s, depSpec{on: ref.DecisionOf(id)})
			}
		case d.Status == StatusDecided && e.state[d.ID].SupersededBy == "":
			opDeps(s, d.ChosenOps(), d.ID)
			for _, id := range d.BuildsOn {
				add(s, depSpec{on: ref.DecisionOf(id)})
			}
		}
	}
	for _, l := range p.Model.Links {
		// A link whose source is gone still counts while the dependent remembers
		// it: the removal is the change to look at.
		if cur.Has(l.Recheck) {
			add(l.Recheck, depSpec{on: l.When, why: l.Why})
		}
	}

	subjectRefs := make([]ref.Ref, 0, len(subjects))
	for s := range subjects {
		subjectRefs = append(subjectRefs, s)
	}
	sort.Slice(subjectRefs, func(i, j int) bool { return subjectRefs[i] < subjectRefs[j] })

	for _, s := range subjectRefs {
		specs := subjects[s]
		sort.Slice(specs, func(i, j int) bool { return specs[i].on < specs[j].on })
		recorded := p.Lock.Confirmed[s]
		next := map[string]string{}
		var deps, changed []Dependency
		for _, spec := range specs {
			now := e.fingerprint(spec)
			was, had := recorded[string(spec.on)]
			if now == "" && had && was != model.Absent {
				now = model.Absent // it was there when this was confirmed, and it is gone
			} else if now == "" && had {
				now = model.Absent // confirmed as gone, and still gone
			}
			if now == "" {
				continue // points at nothing: the unknown-reference rule reports it
			}
			if now == model.Absent && s.Kind() == ref.Doc {
				continue // a page that names something removed: the unknown-reference rule reports it
			}
			dep := Dependency{On: spec.on, Own: spec.own, Why: spec.why, Now: now}
			if now != model.Absent && was != model.Absent && strings.HasPrefix(was, "own:") != strings.HasPrefix(now, "own:") {
				had = false // it used to depend on the whole element and now on its outline, or the reverse
			}
			if s.Kind() == ref.Decision && e.landing[s.Path()] {
				had = false // its own changes landed just now: that is not a reason to look at it again
			}
			if had && p.HasLock {
				dep.Was = was
				dep.Changed = was != now
				next[string(spec.on)] = was
			} else {
				next[string(spec.on)] = now
			}
			deps = append(deps, dep)
			if dep.Changed {
				changed = append(changed, dep)
			}
		}
		if len(deps) == 0 {
			continue
		}
		e.res.Deps[s] = deps
		e.lock.Confirmed[s] = next
		if len(changed) == 0 {
			continue
		}
		e.res.Stale[s] = changed
		e.stale(s, files[s], changed)
	}
}

// fingerprint returns what a dependency looks like now, or "" when it points at nothing.
func (e *evaluation) fingerprint(spec depSpec) string {
	switch spec.on.Kind() {
	case ref.Decision:
		d, ok := e.p.Decision(spec.on.Path())
		if !ok {
			return ""
		}
		s := d.Status
		if d.Status == StatusDecided {
			s += " " + d.Decided
		}
		if by := e.state[d.ID].SupersededBy; by != "" {
			s += ", superseded by " + by
		}
		return s
	case ref.Doc:
		return ""
	}
	if !e.p.Current.Has(spec.on) {
		if _, recorded := e.p.Lock.Elements[spec.on]; recorded || e.open[spec.on] {
			return model.Absent // it was there and is gone: that is a change to look at
		}
		return ""
	}
	if spec.own {
		return "own:" + e.p.Current.Own(spec.on)
	}
	return e.p.Current.Deep(spec.on)
}

func (e *evaluation) stale(s ref.Ref, file string, changed []Dependency) {
	var what []string
	for _, c := range changed {
		switch {
		case c.On.Kind() == ref.Decision:
			what = append(what, fmt.Sprintf("decision %s is now %s", c.On.Path(), c.Now))
		case c.Now == model.Absent && c.Why != "":
			what = append(what, fmt.Sprintf("%s was removed (%s)", c.On, c.Why))
		case c.Now == model.Absent:
			what = append(what, fmt.Sprintf("%s was removed", c.On))
		case c.Why != "":
			what = append(what, fmt.Sprintf("%s changed (%s)", c.On, c.Why))
		default:
			what = append(what, fmt.Sprintf("%s changed", c.On))
		}
	}
	list := strings.Join(what, "; ")
	f := Finding{Rule: RuleStale, File: file, Subject: string(s)}
	switch s.Kind() {
	case ref.Doc:
		f.Message = fmt.Sprintf("the page was last confirmed before this changed: %s", list)
		f.Fix = fmt.Sprintf("Read the page against the change and correct it where it is no longer true. Then run `accord confirm %s`.", s)
	case ref.Decision:
		d, _ := e.p.Decision(s.Path())
		e.state[d.ID].Stale = true
		if d.Status == StatusOpen {
			f.Message = fmt.Sprintf("the ground under this open decision moved: %s", list)
			f.Fix = fmt.Sprintf("Check that the question, the options and their changes still hold, and correct them. Then run `accord confirm %s`. It cannot be decided before that.", s)
		} else {
			f.Message = fmt.Sprintf("this decision was made before this changed: %s", list)
			f.Fix = fmt.Sprintf("%s confirms that the decision still stands (`accord confirm %s`, run by a person), or a new decision supersedes it. An agent does neither: tell the decider.", d.Decider, s)
		}
	default:
		f.Message = fmt.Sprintf("%s depends on something that changed: %s", s, list)
		f.Fix = fmt.Sprintf("Check that %s is still right, and change it if it is not. Then run `accord confirm %s`.", s, s)
	}
	e.add(f)
}

// lockState reports a lock that is missing or behind.
func (e *evaluation) lockState() {
	if !e.p.HasLock {
		e.add(Finding{Rule: RuleLock, File: LockFile, Message: "there is no lock yet, so nothing has been accounted for", Fix: "Run `accord sync`. The first sync records the system as it is for the baseline."})
		return
	}
	if !e.lock.Equal(e.p.Lock) {
		e.add(Finding{Rule: RuleLock, File: LockFile, Message: "the lock is behind: " + strings.Join(lockDiff(e.p.Lock, e.lock), ", "), Fix: "Run `accord sync` and commit accord/accord.lock with the change."})
	}
}

// lockDiff says in a few words what a sync would record.
func lockDiff(old, next *Lock) []string {
	var out []string
	count := func(n int, one, many string) {
		switch {
		case n == 1:
			out = append(out, "1 "+one)
		case n > 1:
			out = append(out, fmt.Sprintf("%d %s", n, many))
		}
	}
	elements := 0
	for r, attrs := range next.Elements {
		if o, ok := old.Elements[r]; !ok || model.Canonical(o) != model.Canonical(attrs) {
			elements++
		}
	}
	for r := range old.Elements {
		if _, ok := next.Elements[r]; !ok {
			elements++
		}
	}
	count(elements, "change to the system to record", "changes to the system to record")
	decided := 0
	for id := range next.Decided {
		if _, ok := old.Decided[id]; !ok {
			decided++
		}
	}
	count(decided, "decided decision to record", "decided decisions to record")
	landed := 0
	for id, keys := range next.Landed {
		landed += len(keys) - len(old.Landed[id])
	}
	count(landed, "change that has landed", "changes that have landed")
	confirmed := 0
	for s, deps := range next.Confirmed {
		if len(deps) != len(old.Confirmed[s]) {
			confirmed++
			continue
		}
		for k := range deps {
			if _, ok := old.Confirmed[s][k]; !ok {
				confirmed++
				break
			}
		}
	}
	for s := range old.Confirmed {
		if _, ok := next.Confirmed[s]; !ok {
			confirmed++
		}
	}
	count(confirmed, "dependency list to update", "dependency lists to update")
	if len(out) == 0 {
		out = append(out, "it is written in an older layout")
	}
	return out
}
