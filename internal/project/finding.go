// Package project is the core of accord: it reads a repository's accord folder,
// applies the rules, and performs the few writes the rules allow.
package project

import (
	"fmt"
	"sort"
)

// Severity says whether a finding fails the check.
type Severity string

const (
	Error   Severity = "error"   // fails `accord check`
	Warning Severity = "warning" // reported, does not fail
)

// Finding is one thing the rules object to. Message says what is wrong in terms of
// the project. Fix says what to do about it, because for an agent the message is
// the whole interface.
type Finding struct {
	Rule     string   `json:"rule"`
	Severity Severity `json:"severity"`
	File     string   `json:"file,omitempty"`
	Line     int      `json:"line,omitempty"`
	Subject  string   `json:"subject,omitempty"`
	Message  string   `json:"message"`
	Fix      string   `json:"fix,omitempty"`
}

// The rules. Each constant is the name printed in front of a finding.
const (
	RuleConfig        = "config"                // accord.json is missing something or wrong
	RuleSource        = "source"                // a source of the current model cannot be read
	RuleHandEdited    = "hand-edited"           // a generated file was changed by hand
	RuleFormat        = "format"                // a decision or a page is not in the fixed format
	RuleDuplicateID   = "duplicate-id"          // two decisions share a number
	RuleUnknownRef    = "unknown-reference"     // a reference points at nothing
	RuleIncomplete    = "incomplete-decision"   // a decision lacks what a decider needs
	RuleDecidedState  = "decided-state"         // the outcome fields contradict each other
	RuleDecidedEdited = "decided-changed"       // a decided decision was edited
	RulePrior         = "prior-decision"        // an earlier decision on the same thing is not named
	RuleNeedsDecision = "needs-decision"        // a change was logged as a notice but needs a person
	RuleImpossible    = "impossible-change"     // a proposed change does not fit the system
	RuleUnaccounted   = "unaccounted-change"    // the system changed and nothing explains it
	RuleDiffers       = "differs-from-decision" // what was built is not what was decided
	RuleNotMade       = "notice-not-made"       // a notice describes a change that is not there
	RuleStale         = "stale"                 // something this depends on changed since it was confirmed
	RuleLock          = "lock-outdated"         // accord.lock is behind: run accord sync
	RuleWorkFormat    = "work-format"           // a work item is not in the fixed format
	RuleReadyWithout  = "ready-without-decider" // a work item is ready, done or dropped, and no person made it so
	RuleReadyChanged  = "ready-changed"         // what a person agreed to in a work item changed
)

// RuleInfo documents a rule for `accord rules` and the method guide.
type RuleInfo struct {
	Name string
	Says string
}

// Rules lists every rule in the order the guide explains them.
var Rules = []RuleInfo{
	{RuleConfig, "accord/accord.json must be valid: a project name, sources that exist, and every decider named once."},
	{RuleSource, "Every source of the current model must be readable: the data model snapshot, the statecharts, the API document."},
	{RuleHandEdited, "accord/current/ is written by `accord snapshot` from the code. It is never edited by hand."},
	{RuleFormat, "Decisions, ADRs and pages follow the fixed format: strict front matter, the named sections, changes in accord blocks; an ADR's field list under its title."},
	{RuleDuplicateID, "Every decision has its own four-digit number, and so has every work item."},
	{RuleUnknownRef, "A reference must point at something that exists, or at something the same decision adds. A work item may name what a decision plans, and its needs and context must exist."},
	{RuleIncomplete, "A decision for a person needs a question, at least two options, a recommendation and one named decider. A proposed ADR names its deciders, from accord.json."},
	{RuleDecidedState, "A decided decision or a settled ADR says who decided and when, and the person is its decider."},
	{RuleDecidedEdited, "A decided decision or a settled ADR never changes. To reverse it, a new one supersedes it."},
	{RulePrior, "A new decision that touches what an earlier decision shaped must name it under builds_on or supersedes."},
	{RuleNeedsDecision, "A notice may only carry changes the policy lets an agent make. Everything else needs a decision."},
	{RuleImpossible, "A proposed change must fit the system: it adds what is not there, and changes or removes what is."},
	{RuleUnaccounted, "Every change to the data model, a statechart or the API is explained by a decided decision or a notice."},
	{RuleDiffers, "What is built must be what was decided. If it has to differ, the decision is superseded first."},
	{RuleNotMade, "A notice records a change that was made. A change that is only proposed is a decision."},
	{RuleStale, "When something changes, everything that depends on it must be looked at again and confirmed."},
	{RuleLock, "accord/accord.lock records what has been accounted for. `accord sync` brings it up to date."},
	{RuleWorkFormat, "Work items follow the fixed format: a title, a known status, ## Goal, ## Done when and ## Out of scope. A ready item has a goal and a checklist."},
	{RuleReadyWithout, "Only a person makes a work item ready, done or dropped: `accord ready`, `accord work done` and `accord work drop` record who, and the lock agrees."},
	{RuleReadyChanged, "What a person agreed to in a work item stays as agreed: its goal, done when, out of scope and needs. Adding a needed decision is allowed."},
}

func (f Finding) String() string {
	loc := f.File
	if loc != "" && f.Line > 0 {
		loc = fmt.Sprintf("%s:%d", f.File, f.Line)
	}
	if loc == "" {
		loc = f.Subject
	}
	s := fmt.Sprintf("%s: %s", f.Rule, f.Message)
	if loc != "" {
		s = loc + ": " + s
	}
	return s
}

// sortFindings orders findings by file, line, rule and message, so that output is stable.
func sortFindings(fs []Finding) {
	sort.SliceStable(fs, func(i, j int) bool {
		a, b := fs[i], fs[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Subject != b.Subject {
			return a.Subject < b.Subject
		}
		if a.Rule != b.Rule {
			return a.Rule < b.Rule
		}
		return a.Message < b.Message
	})
}

// HasErrors reports whether any finding fails the check.
func HasErrors(fs []Finding) bool {
	for _, f := range fs {
		if f.Severity == Error {
			return true
		}
	}
	return false
}
