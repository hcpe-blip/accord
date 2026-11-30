package project

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// An architecture decision record (ADR) is an engineering decision: which
// runtime, which library, how the gate works. It is written for the people who
// build the system, in the repository's own ADR folder, and it changes nothing
// accord can compare with the system. What accord gives it is the sign-off:
// one of the named deciders accepts or rejects it, an agent never does, and once
// settled it is never edited, only superseded by a later ADR.
//
// The format is the one these repositories already use, a list of fields under
// the title:
//
//	# 5. A Web Frontend in the Monolith
//
//	* **Status**: Proposed
//	* **Date**: 2026-11-30
//	* **Deciders**: Hans-Christian
//	* **Supersedes**: ADR 0002
//
// accord writes `* **Decided**: <date> by <name>` when a decider settles it.

// The states of an ADR, as written in its Status field.
const (
	ADRProposed = "proposed" // waiting for a decider
	ADRAccepted = "accepted" // a decider accepted it. Final
	ADRRejected = "rejected" // a decider rejected it. Final

	adrSuperseded = "superseded" // accepted, then replaced by a later accepted ADR. Computed, never written
)

// ADR is one architecture decision record.
type ADR struct {
	ID    string // four digits, from the file name
	Slug  string
	File  string // path from the repository root
	Title string

	Status     string // proposed, accepted or rejected
	Date       string
	Deciders   []string
	DecidedBy  string
	DecidedOn  string
	Note       string
	Supersedes []string // ADR numbers

	Fields []ADRField // every field of the list, in order, for the page
	Body   string     // Markdown after the field list

	Hash  string
	lines map[string]int // field name, lower case, to line
}

// ADRField is one line of the field list.
type ADRField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

var (
	adrField     = regexp.MustCompile(`^[*-]\s+\*\*([^*]+)\*\*\s*:\s*(.*)$`)
	adrStatus    = regexp.MustCompile(`(?m)^[*-]\s+\*\*Status\*\*\s*:\s*(\S+)`)
	adrDecided   = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})\s+by\s+(.+)$`)
	adrNumber    = regexp.MustCompile(`\b\d{4}\b`)
	adrTitleNum  = regexp.MustCompile(`^\d+\.\s*`)
	adrNoDecider = map[string]bool{"": true, "tbd": true, "-": true, "none": true, "nobody": true}
)

// adrSettled reports whether a file's text records a final outcome.
func adrSettled(data []byte) bool {
	m := adrStatus.FindSubmatch(data)
	if m == nil {
		return false
	}
	s := strings.ToLower(string(m[1]))
	return s == ADRAccepted || s == ADRRejected
}

// parseADR reads one ADR. It returns nil when the file is too broken to say
// anything about.
func parseADR(file string, data []byte) (*ADR, []Finding) {
	var fs []Finding
	report := func(rule string, line int, msg, fix string) {
		fs = append(fs, Finding{Rule: rule, Severity: Error, File: file, Line: line, Message: msg, Fix: fix})
	}
	m := decisionFile.FindStringSubmatch(path.Base(file))
	if m == nil {
		report(RuleFormat, 0, "the file name is not an ADR name", "Name it NNNN-short-title.md, such as 0005-web-frontend.md.")
		return nil, fs
	}
	sum := sha256.Sum256(data)
	a := &ADR{ID: m[1], Slug: m[2], File: file, Hash: "sha256:" + hex.EncodeToString(sum[:]), lines: map[string]int{}}

	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	i := 0
	fmTitle := ""
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for i = 1; i < len(lines) && strings.TrimSpace(lines[i]) != "---"; i++ {
			if k, v, ok := strings.Cut(lines[i], ":"); ok && strings.TrimSpace(k) == "title" {
				fmTitle = strings.Trim(strings.TrimSpace(v), `"'`)
			}
		}
		if i == len(lines) {
			report(RuleFormat, 1, "the front matter block is not closed", "End it with a line with only ---.")
			return nil, fs
		}
		i++
	}

	// The title, then the field list.
	for ; i < len(lines) && strings.TrimSpace(lines[i]) == ""; i++ {
	}
	if i < len(lines) && strings.HasPrefix(lines[i], "# ") {
		a.Title = adrTitleNum.ReplaceAllString(strings.TrimSpace(lines[i][2:]), "")
		i++
	}
	if a.Title == "" {
		a.Title = fmTitle
	}
	for ; i < len(lines) && strings.TrimSpace(lines[i]) == ""; i++ {
	}
	listStart := i + 1
	for ; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			break
		}
		fm := adrField.FindStringSubmatch(line)
		if fm == nil {
			if strings.HasPrefix(line, "  ") && len(a.Fields) > 0 { // a value that wraps
				a.Fields[len(a.Fields)-1].Value += " " + strings.TrimSpace(line)
				continue
			}
			break
		}
		name, value := strings.TrimSpace(fm[1]), strings.TrimSpace(fm[2])
		key := strings.ToLower(name)
		if _, dup := a.lines[key]; dup {
			report(RuleFormat, i+1, fmt.Sprintf("the field %q appears twice", name), "")
			continue
		}
		a.lines[key] = i + 1
		a.Fields = append(a.Fields, ADRField{Name: name, Value: value})
	}
	a.Body = strings.TrimSpace(strings.Join(lines[i:], "\n"))
	if a.Title == "" {
		report(RuleFormat, 1, "the ADR has no title", "Start it with `# N. Title`.")
	}
	if len(a.Fields) == 0 {
		report(RuleFormat, listStart, "the ADR has no field list under its title", "Under the title, add `* **Status**: Proposed`, `* **Date**: YYYY-MM-DD` and `* **Deciders**: <name>`.")
		return a, fs
	}
	field := func(key string) string {
		for _, f := range a.Fields {
			if strings.EqualFold(f.Name, key) {
				return f.Value
			}
		}
		return ""
	}

	status := ""
	if words := strings.Fields(field("status")); len(words) > 0 {
		status = strings.ToLower(strings.TrimRight(words[0], ".,;"))
	}
	switch status {
	case ADRProposed, ADRAccepted, ADRRejected:
		a.Status = status
	case "":
		report(RuleFormat, listStart, "the ADR has no status", "Add `* **Status**: Proposed`. A decider accepts or rejects it.")
	case adrSuperseded, "deprecated":
		report(RuleFormat, a.line("status"), fmt.Sprintf("the status is %q", field("status")), "An accepted ADR is never edited, so it is not marked as superseded by hand. The later ADR names it under `* **Supersedes**:` and accord shows it as superseded. Restore the status it was accepted with.")
	default:
		report(RuleFormat, a.line("status"), fmt.Sprintf("the status is %q", field("status")), "The status is Proposed, Accepted or Rejected.")
	}
	a.Date = field("date")
	if !validDate(a.Date) {
		report(RuleFormat, a.line("date"), fmt.Sprintf("the date is %q", a.Date), "Add `* **Date**: YYYY-MM-DD`, the day it was proposed.")
	}
	for _, name := range splitNames(field("deciders")) {
		if !adrNoDecider[strings.ToLower(name)] {
			a.Deciders = append(a.Deciders, name)
		}
	}
	for _, n := range adrNumber.FindAllString(field("supersedes"), -1) {
		if n == a.ID {
			report(RuleFormat, a.line("supersedes"), "the ADR supersedes itself", "")
			continue
		}
		a.Supersedes = append(a.Supersedes, n)
	}
	a.Note = field("note")

	decided := field("decided")
	if decided != "" {
		dm := adrDecided.FindStringSubmatch(decided)
		if dm == nil || !validDate(dm[1]) {
			report(RuleDecidedState, a.line("decided"), fmt.Sprintf("decided is %q", decided), "accord writes it as `YYYY-MM-DD by <name>` when a decider runs `accord decide adr:"+a.ID+" accept`.")
		} else {
			a.DecidedOn, a.DecidedBy = dm[1], strings.TrimSpace(dm[2])
		}
	}
	switch a.Status {
	case ADRProposed:
		if decided != "" {
			report(RuleDecidedState, a.line("decided"), "decided is set, but the status is Proposed", "Remove the line. `accord decide` writes it when a decider settles the ADR.")
		}
		if len(a.Deciders) == 0 {
			report(RuleIncomplete, a.line("deciders"), "the ADR names no decider", "Set `* **Deciders**:` to the person who accepts or rejects it, one of the project's deciders in accord/accord.json.")
		}
	case ADRAccepted, ADRRejected:
		if decided == "" {
			report(RuleDecidedState, a.line("status"), fmt.Sprintf("the ADR is %s, and does not say who decided and when", a.Status), "A decider settles an ADR with `accord decide adr:"+a.ID+" accept` (or reject), which writes `* **Decided**:`.")
		} else if a.DecidedBy != "" && !containsFold(a.Deciders, a.DecidedBy) {
			report(RuleDecidedState, a.line("decided"), fmt.Sprintf("decided by %s, who is not one of its deciders (%s)", a.DecidedBy, strings.Join(a.Deciders, ", ")), "Only a named decider settles an ADR. To hand it over, change `* **Deciders**:` while it is still proposed.")
		}
	}
	return a, fs
}

func (a *ADR) line(key string) int {
	if l, ok := a.lines[key]; ok {
		return l
	}
	return 1
}

// Settled reports whether a decider has accepted or rejected the ADR.
func (a *ADR) Settled() bool { return a.Status == ADRAccepted || a.Status == ADRRejected }

// splitNames splits "A, B and C" into names.
func splitNames(s string) []string {
	var out []string
	for _, part := range strings.Split(strings.ReplaceAll(s, " and ", ","), ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(s)) {
			return true
		}
	}
	return false
}

func (p *Project) loadADRs() {
	pattern := p.Config.ADRs
	if pattern == "" {
		return
	}
	files, err := glob(p.Root, pattern)
	if err != nil {
		p.report(RuleConfig, ConfigFile, 0, fmt.Sprintf("adrs: %q is not a valid pattern", pattern), "Write a pattern such as docs/adr/*.md.")
		return
	}
	if len(files) == 0 {
		p.report(RuleSource, ConfigFile, 0, fmt.Sprintf("adrs: %q matches no files", pattern), "Point it at the ADR files, such as docs/adr/*.md, or remove it.")
	}
	byID := map[string]string{}
	for _, file := range files {
		if !decisionFile.MatchString(path.Base(file)) {
			continue // a README or a template next to the records
		}
		data, err := os.ReadFile(filepath.Join(p.Root, file))
		if err != nil {
			p.report(RuleSource, file, 0, err.Error(), "")
			continue
		}
		a, findings := parseADR(file, data)
		p.loadFindings = append(p.loadFindings, findings...)
		if a == nil {
			continue
		}
		if other, dup := byID[a.ID]; dup {
			p.report(RuleDuplicateID, file, 0, fmt.Sprintf("%s has the same number as %s", path.Base(file), path.Base(other)), "Give the newer of the two the next free number.")
			continue
		}
		byID[a.ID] = file
		p.ADRs = append(p.ADRs, a)
	}
	sort.Slice(p.ADRs, func(i, j int) bool { return p.ADRs[i].ID < p.ADRs[j].ID })
}

// ADR returns the ADR with this number.
func (p *Project) ADR(id string) (*ADR, bool) {
	for _, a := range p.ADRs {
		if a.ID == id {
			return a, true
		}
	}
	return nil, false
}

// lockKey is how an ADR's hash is kept in the lock, next to the decisions'.
func adrLockKey(id string) string { return "adr:" + id }

// IsADRFile reports whether a path from the repository root is, or would be,
// one of the project's ADRs. The hook uses it before a file exists.
func IsADRFile(root, rel string) bool {
	cfg, _, err := loadConfig(root)
	if err != nil || cfg.ADRs == "" || !decisionFile.MatchString(path.Base(rel)) {
		return false
	}
	re, err := globRegexp(filepath.ToSlash(cfg.ADRs))
	return err == nil && re.MatchString(filepath.ToSlash(rel))
}

// ADRFiles lists the files the ADR pattern matches, for the server's watch.
func ADRFiles(root string) []string {
	cfg, _, err := loadConfig(root)
	if err != nil || cfg.ADRs == "" {
		return nil
	}
	files, _ := glob(root, cfg.ADRs)
	return files
}

// The outcomes a decider gives an ADR.
var adrOutcomes = map[string]string{"accept": "Accepted", "accepted": "Accepted", "reject": "Rejected", "rejected": "Rejected"}

// decideADR records a decider's outcome in an ADR and the lock.
func decideADR(root string, p *Project, in DecideInput) (string, error) {
	id := strings.TrimPrefix(in.ID, "adr:")
	a, ok := p.ADR(id)
	if !ok {
		return "", fmt.Errorf("there is no ADR %s", id)
	}
	word, ok := adrOutcomes[strings.ToLower(strings.TrimSpace(in.Option))]
	if !ok {
		return "", fmt.Errorf("an ADR is accepted or rejected, not %q", in.Option)
	}
	if a.Status != ADRProposed {
		return "", fmt.Errorf("ADR %s is already %s. To change it, write a new ADR with `* **Supersedes**: %s`", a.ID, a.Status, a.ID)
	}
	by := strings.TrimSpace(in.By)
	if !containsFold(a.Deciders, by) {
		return "", fmt.Errorf("ADR %s is for %s to decide, not %s. To hand it over, change `* **Deciders**:` while it is still proposed", a.ID, strings.Join(a.Deciders, " or "), by)
	}
	decider, ok := p.Config.Decider(by)
	if !ok {
		return "", fmt.Errorf("%s is not one of the project's deciders (%s)", by, p.Config.DeciderNames())
	}
	for _, f := range p.Evaluate().Findings {
		if f.Severity == Error && (f.File == a.File || f.Subject == "adr:"+a.ID) {
			return "", fmt.Errorf("ADR %s is not ready to be decided: %s\n  %s", a.ID, f.Message, f.Fix)
		}
	}
	file := filepath.Join(root, a.File)
	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	updated, err := writeADROutcome(string(data), word, decider.Name, in.On.Format("2006-01-02"), in.Note)
	if err != nil {
		return "", fmt.Errorf("%s: %w", a.File, err)
	}
	if err := os.WriteFile(file, []byte(updated), 0o644); err != nil {
		return "", err
	}
	p2, err := Load(root)
	if err != nil {
		return "", err
	}
	res := p2.Evaluate()
	for _, f := range res.Findings {
		if f.Severity == Error && f.File == a.File && f.Rule != RuleStale {
			_ = os.WriteFile(file, data, 0o644)
			return "", fmt.Errorf("the decided file would not pass the rules, so nothing was written: %s", f.Message)
		}
	}
	return a.File, res.Lock.write(root)
}

// writeADROutcome sets the Status field and adds the Decided field after it.
func writeADROutcome(src, word, by, on, note string) (string, error) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(src, "\n")
	for i, line := range lines {
		m := adrField.FindStringSubmatch(line)
		if m == nil || !strings.EqualFold(strings.TrimSpace(m[1]), "status") {
			continue
		}
		bullet := line[:1]
		added := []string{fmt.Sprintf("%s **Status**: %s", bullet, word), fmt.Sprintf("%s **Decided**: %s by %s", bullet, on, by)}
		if note = strings.Join(strings.Fields(note), " "); note != "" {
			added = append(added, fmt.Sprintf("%s **Note**: %s", bullet, note))
		}
		out := append(append(append([]string{}, lines[:i]...), added...), lines[i+1:]...)
		return strings.Join(out, "\n"), nil
	}
	return "", errors.New("the field list has no Status line")
}
