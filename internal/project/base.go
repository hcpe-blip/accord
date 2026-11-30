package project

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// RuleDecidedBy: a decision is decided in a commit by its decider.
const RuleDecidedBy = "decided-by"

func init() {
	Rules = append(Rules,
		RuleInfo{RuleDecidedBy, "With `accord check --base`: a decision or an ADR is settled in a commit authored by its decider, and a work item is made ready, done or dropped in a commit authored by a decider. Their addresses are in accord.json."},
	)
}

// CheckBase compares the working tree with a base commit, normally the tip of
// the main branch, and reports what only history can show:
//
//   - a decision that was settled on the base branch and is different or gone here;
//   - a decision decided on this branch by someone who is not its decider;
//   - a change to the system that the base branch's lock does not account for,
//     whatever this branch's lock claims.
//
// The other rules trust the files in front of them. These do not have to: the
// base commit is on the server and the branch cannot rewrite it. This is the
// layer that holds when an agent, or a person in a hurry, edits the lock or a
// decision by hand. It needs git, and it is what CI should run.
func (p *Project) CheckBase(base string) ([]Finding, error) {
	g := gitAt{p.Root}
	if _, err := g.run("rev-parse", "--verify", "--quiet", base+"^{commit}"); err != nil {
		return nil, fmt.Errorf("%q is not a commit in this repository. In CI, fetch the main branch first and pass it as --base origin/<branch>", base)
	}
	var out []Finding
	seen := map[string]bool{}
	add := func(f Finding) {
		if f.Rule == "" {
			return
		}
		key := f.Rule + "\x00" + f.File + "\x00" + f.Subject + "\x00" + f.Message
		if !seen[key] {
			seen[key] = true
			out = append(out, f)
		}
	}

	// 1. What was settled on the base branch stays as it was.
	listing, _ := g.run("ls-tree", "-r", "--name-only", base, "--", DecisionsDir)
	baseStatus := map[string]string{}
	for _, file := range strings.Fields(listing) {
		if !decisionFile.MatchString(filepath.Base(file)) {
			continue
		}
		was, err := g.show(base, file)
		if err != nil {
			continue
		}
		d, _ := parseDecision(file, was)
		if d == nil {
			continue
		}
		baseStatus[file] = d.Status
		if d.Status == StatusOpen {
			continue
		}
		now, err := os.ReadFile(filepath.Join(p.Root, file))
		word := map[string]string{StatusDecided: "decided", StatusWithdrawn: "withdrawn", StatusNoted: "noted"}[d.Status]
		switch {
		case err != nil:
			add(Finding{Rule: RuleDecidedEdited, Severity: Error, File: file, Message: fmt.Sprintf("decision %s is %s on %s and is gone here", d.ID, word, base), Fix: fmt.Sprintf("Restore it: `git checkout %s -- %s`. The record is never deleted.", base, file)})
		case !bytes.Equal(normalizeEOL(was), normalizeEOL(now)):
			add(Finding{Rule: RuleDecidedEdited, Severity: Error, File: file, Message: fmt.Sprintf("decision %s is %s on %s and was changed here", d.ID, word, base), Fix: fmt.Sprintf("Restore it: `git checkout %s -- %s`. To reverse or amend it, raise a new decision with `supersedes: [%s]`.", base, file, d.ID)})
		}
	}

	// 2. Who decided what was decided on this branch.
	for _, d := range p.Decisions {
		if d.Class != ClassDecide || d.Status != StatusDecided || baseStatus[d.File] == StatusDecided {
			continue
		}
		decider, ok := p.Config.Decider(d.Decider)
		if !ok || len(decider.Emails) == 0 {
			add(Finding{Rule: RuleDecidedBy, Severity: Error, File: d.File, Message: fmt.Sprintf("decision %s was decided by %s, and accord.json lists no address for them, so it cannot be shown that they did", d.ID, d.Decider), Fix: "A person adds the decider's commit address under deciders[].emails in accord/accord.json."})
			continue
		}
		author, name, found := g.decidedBy(base, d.File, func(data []byte) bool {
			m := statusLine.Find(data)
			return m != nil && strings.TrimSpace(strings.TrimPrefix(string(m), "status:")) == StatusDecided
		})
		switch {
		case !found:
			add(Finding{Rule: RuleDecidedBy, Severity: Warning, File: d.File, Message: fmt.Sprintf("decision %s is decided in the working tree and not committed yet", d.ID), Fix: fmt.Sprintf("%s commits it. Who decided is checked from the commit.", d.Decider)})
		case !hasEmail(decider.Emails, author):
			add(Finding{Rule: RuleDecidedBy, Severity: Error, File: d.File, Message: fmt.Sprintf("decision %s names %s as the one who decided, but the commit that decided it is by %s <%s>", d.ID, d.Decider, name, author), Fix: fmt.Sprintf("Take that commit out. %s decides, with `accord decide %s <option>` or by editing the file where the repository is hosted, and commits it themselves.", d.Decider, d.ID)})
		}
	}

	// The same for the architecture decision records.
	if p.Config.ADRs != "" {
		if re, err := globRegexp(filepath.ToSlash(p.Config.ADRs)); err == nil {
			listing, _ := g.run("ls-tree", "-r", "--name-only", base)
			settledOnBase := map[string]bool{}
			for _, file := range strings.Fields(listing) {
				if !re.MatchString(file) || !decisionFile.MatchString(filepath.Base(file)) {
					continue
				}
				was, err := g.show(base, file)
				if err != nil || !adrSettled(was) {
					continue
				}
				settledOnBase[file] = true
				id := filepath.Base(file)[:4]
				now, err := os.ReadFile(filepath.Join(p.Root, file))
				switch {
				case err != nil:
					add(Finding{Rule: RuleDecidedEdited, Severity: Error, File: file, Message: fmt.Sprintf("ADR %s is settled on %s and is gone here", id, base), Fix: fmt.Sprintf("Restore it: `git checkout %s -- %s`. The record is never deleted.", base, file)})
				case !bytes.Equal(normalizeEOL(was), normalizeEOL(now)):
					add(Finding{Rule: RuleDecidedEdited, Severity: Error, File: file, Message: fmt.Sprintf("ADR %s is settled on %s and was changed here", id, base), Fix: fmt.Sprintf("Restore it: `git checkout %s -- %s`. To change course, write a new ADR with `* **Supersedes**: %s`.", base, file, id)})
				}
			}
			for _, a := range p.ADRs {
				if !a.Settled() || settledOnBase[a.File] {
					continue
				}
				decider, ok := p.Config.Decider(a.DecidedBy)
				if !ok || len(decider.Emails) == 0 {
					add(Finding{Rule: RuleDecidedBy, Severity: Error, File: a.File, Message: fmt.Sprintf("ADR %s was %s by %s, and accord.json lists no address for them, so it cannot be shown that they did", a.ID, a.Status, a.DecidedBy), Fix: "A person adds the decider's commit address under deciders[].emails in accord/accord.json."})
					continue
				}
				author, name, found := g.decidedBy(base, a.File, adrSettled)
				switch {
				case !found:
					add(Finding{Rule: RuleDecidedBy, Severity: Warning, File: a.File, Message: fmt.Sprintf("ADR %s is %s in the working tree and not committed yet", a.ID, a.Status), Fix: fmt.Sprintf("%s commits it. Who decided is checked from the commit.", a.DecidedBy)})
				case !hasEmail(decider.Emails, author):
					add(Finding{Rule: RuleDecidedBy, Severity: Error, File: a.File, Message: fmt.Sprintf("ADR %s names %s as the one who decided, but the commit that settled it is by %s <%s>", a.ID, a.DecidedBy, name, author), Fix: fmt.Sprintf("Take that commit out. %s decides, with `accord decide adr:%s accept` (or reject) or on the page `accord serve` opens, and commits it themselves.", a.DecidedBy, a.ID)})
				}
			}
		}
	}

	// The same for work items: who made one ready, done or dropped here.
	agreedHere := map[string]bool{}
	for _, w := range p.Work {
		var was *WorkItem
		if data, err := g.show(base, w.File); err == nil {
			was, _ = parseWork(w.File, data)
		}
		if agreed(w.Status) && w.ReadyBy != "" && (was == nil || was.ReadyBy != w.ReadyBy || was.ReadyOn != w.ReadyOn) {
			agreedHere[w.File] = true
			var emails []string
			if d, ok := p.Config.Decider(w.ReadyBy); ok {
				emails = d.Emails
			}
			add(workAuthor(g, base, w, emails, fmt.Sprintf("made ready by %s", w.ReadyBy), w.ReadyBy, func(x *WorkItem) bool { return x.ReadyBy == w.ReadyBy && x.ReadyOn == w.ReadyOn }))
		}
		if (w.Status == WorkDone || w.Status == WorkDropped) && (was == nil || was.Status != w.Status) {
			var emails []string
			for _, d := range p.Config.Deciders {
				emails = append(emails, d.Emails...)
			}
			add(workAuthor(g, base, w, emails, w.Status, "one of the deciders", func(x *WorkItem) bool { return x.Status == w.Status }))
		}
	}

	// 3. Account for the system from the base branch's lock, not this branch's.
	// And hold work items to what a person agreed to there, unless a person
	// agreed to them again on this branch.
	if data, err := g.show(base, LockFile); err == nil {
		if baseLock, err := parseLock(data); err == nil {
			shadow := *p
			shadow.Lock, shadow.HasLock = baseLock, true
			for _, f := range shadow.Evaluate().Findings {
				if f.Rule == RuleUnaccounted || f.Rule == RuleDiffers || (f.Rule == RuleReadyChanged && !agreedHere[f.File]) {
					add(f)
				}
			}
		}
	}

	// 4. The config is people's. Say when it changed, so that a reviewer looks.
	if was, err := g.show(base, ConfigFile); err == nil {
		if now, err := os.ReadFile(filepath.Join(p.Root, ConfigFile)); err == nil && !bytes.Equal(normalizeEOL(was), normalizeEOL(now)) {
			add(Finding{Rule: RuleConfig, Severity: Warning, File: ConfigFile, Message: fmt.Sprintf("accord.json differs from %s: the deciders, the policy or the sources changed", base), Fix: "A person reviews this change: it sets who decides and how much may change without asking."})
		}
	}
	sortFindings(out)
	return out, nil
}

// workAuthor checks that the commit which first shows a work item the way it is
// now was made by one of emails. It returns a zero Finding when it was.
func workAuthor(g gitAt, base string, w *WorkItem, emails []string, what, who string, now func(*WorkItem) bool) Finding {
	if len(emails) == 0 {
		return Finding{Rule: RuleDecidedBy, Severity: Error, File: w.File, Message: fmt.Sprintf("work item %s is %s, and accord.json lists no address for %s, so it cannot be shown that a person did it", w.ID, what, who), Fix: "A person adds the decider's commit address under deciders[].emails in accord/accord.json."}
	}
	author, name, found := g.decidedBy(base, w.File, func(data []byte) bool {
		x, _ := parseWork(w.File, data)
		return x != nil && now(x)
	})
	switch {
	case !found:
		return Finding{Rule: RuleDecidedBy, Severity: Warning, File: w.File, Message: fmt.Sprintf("work item %s is %s in the working tree and not committed yet", w.ID, what), Fix: "The person who did it commits it. Who did it is checked from the commit."}
	case !hasEmail(emails, author):
		return Finding{Rule: RuleDecidedBy, Severity: Error, File: w.File, Message: fmt.Sprintf("work item %s is %s, but the commit that did it is by %s <%s>", w.ID, what, name, author), Fix: fmt.Sprintf("Take that commit out. A person runs `accord ready %s`, `accord work done %s` or `accord work drop %s` and commits it themselves.", w.ID, w.ID, w.ID)}
	}
	return Finding{}
}

func hasEmail(list []string, email string) bool {
	for _, e := range list {
		if strings.EqualFold(strings.TrimSpace(e), strings.TrimSpace(email)) {
			return true
		}
	}
	return false
}

func normalizeEOL(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")) }

type gitAt struct{ dir string }

func (g gitAt) run(args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", g.dir}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// show returns a file as it is in a commit. The path is from the accord root,
// which may be a directory inside the git repository.
func (g gitAt) show(commit, file string) ([]byte, error) {
	out, err := g.run("show", commit+":./"+file)
	return []byte(out), err
}

// decidedBy finds the first commit after base in which the file is settled, as
// settled says, and returns its author.
func (g gitAt) decidedBy(base, file string, settled func([]byte) bool) (email, name string, found bool) {
	log, err := g.run("log", "--reverse", "--format=%H%x09%ae%x09%an", base+"..HEAD", "--", file)
	if err != nil {
		return "", "", false
	}
	for _, line := range strings.Split(strings.TrimSpace(log), "\n") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		data, err := g.show(parts[0], file)
		if err != nil {
			continue
		}
		if settled(data) {
			return parts[1], parts[2], true
		}
	}
	return "", "", false
}
