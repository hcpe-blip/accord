package scaffold

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gitlab.com/boozt/insights/accord/internal/project"
)

// A coding agent's harness calls `accord hook` before it edits a file or runs a
// command, and before it ends its turn. The hook is where the few things an
// agent must never do are stopped at the moment it tries, with a message that
// says what to do instead: for the agent, that message is the whole interface.
//
// What it does not see, it cannot stop: a shell command that rewrites a file in
// a way these patterns do not recognise gets through. `accord check` in CI is
// the gate. The hook only makes the right path the easy one.

type hookInput struct {
	Event string `json:"hook_event_name"`
	Tool  string `json:"tool_name"`
	Input struct {
		FilePath  string `json:"file_path"`
		Content   string `json:"content"`
		NewString string `json:"new_string"`
		Command   string `json:"command"`
		Edits     []struct {
			NewString string `json:"new_string"`
		} `json:"edits"`
	} `json:"tool_input"`
	StopActive bool   `json:"stop_hook_active"`
	Cwd        string `json:"cwd"`
}

// Hook handles one hook call. block true means: stop the tool call, or send the
// agent back to work, and show it the message.
func Hook(root string, input []byte) (block bool, message string) {
	var in hookInput
	if err := json.Unmarshal(input, &in); err != nil {
		return false, "" // not ours to judge
	}
	switch {
	case in.Event == "Stop" || in.Event == "SubagentStop":
		return stop(root, in)
	case in.Tool == "Bash":
		return command(in.Input.Command)
	case in.Input.FilePath != "":
		added := in.Input.Content + "\n" + in.Input.NewString
		for _, e := range in.Input.Edits {
			added += "\n" + e.NewString
		}
		return edit(root, in.Input.FilePath, added)
	}
	return false, ""
}

var (
	decisionPath  = regexp.MustCompile(`^accord/decisions/\d{4}-[^/]+\.md$`)
	statusNow     = regexp.MustCompile(`(?m)^status:\s*(\w+)`)
	outcomeFields = regexp.MustCompile(`(?m)^\s*(status:\s*decided\b|decided(_by|_on)?:)`)
	adrOutcome    = regexp.MustCompile(`(?mi)^\s*[*-]\s+\*\*(status\*\*\s*:\s*(accepted|rejected)\b|decided\*\*\s*:)`)
	workPath      = regexp.MustCompile(`^accord/work/\d{4}-[^/]+\.md$`)
	workField     = regexp.MustCompile(`(?m)^(status|ready_by|ready_on):[ \t]*(.*?)[ \t]*$`)
)

// personsWork returns the field a person's command writes in a work item when
// the added text sets it to something other than what the file has now: a
// status of ready, done or dropped, or who made it ready and when. Text that
// repeats what is there, as when an agent rewrites the whole file to add to
// the log, is not a change.
func personsWork(current []byte, added string) string {
	now := map[string]string{}
	if end := strings.Index(string(current), "\n---"); end > 0 {
		for _, m := range workField.FindAllStringSubmatch(string(current[:end]), -1) {
			now[m[1]] = strings.Trim(m[2], `"'`)
		}
	}
	for _, m := range workField.FindAllStringSubmatch(added, -1) {
		key, v := m[1], strings.Trim(m[2], `"'`)
		if v == now[key] {
			continue
		}
		if key != "status" || v == project.WorkReady || v == project.WorkDone || v == project.WorkDropped {
			return key + ": " + v
		}
	}
	return ""
}

func edit(root, path, added string) (bool, string) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return false, ""
	}
	rel = filepath.ToSlash(rel)
	switch {
	case rel == project.LockFile:
		return true, "BLOCKED: accord/accord.lock is written by accord, never by hand. Run `accord sync` to record what the rules allow, or `accord confirm <reference>` after you looked at something again."
	case strings.HasPrefix(rel, "accord/current/"):
		return true, "BLOCKED: accord/current/ is today's system, generated from the code. Change the code (the schema), then run `accord snapshot`. To propose a change that is not built, write it in a decision: `accord raise \"<the question>\"`."
	case rel == project.ConfigFile:
		return true, "BLOCKED: accord/accord.json belongs to people: it names who decides and how much an agent may change without asking. Tell the user what you would change and why."
	case decisionPath.MatchString(rel):
		if data, err := os.ReadFile(path); err == nil {
			if m := statusNow.FindSubmatch(data); m != nil {
				switch string(m[1]) {
				case project.StatusDecided:
					return true, fmt.Sprintf("BLOCKED: %s is decided, and a decided decision stays as it was decided. To reverse or amend it, raise a new decision with `supersedes: [%s]`.", rel, rel[len("accord/decisions/"):len("accord/decisions/")+4])
				case project.StatusWithdrawn:
					return true, fmt.Sprintf("BLOCKED: %s was withdrawn and is part of the record. If the question is back, raise a new decision.", rel)
				}
			}
		}
		if outcomeFields.MatchString(added) {
			return true, "BLOCKED: this edit records an outcome (status: decided, decided, decided_by or decided_on). Deciding belongs to the person named as decider, with `accord decide` or on the page `accord serve` opens. Leave the decision open and tell the user it is waiting."
		}
	case workPath.MatchString(rel):
		current, _ := os.ReadFile(path)
		if what := personsWork(current, added); what != "" {
			return true, fmt.Sprintf("BLOCKED: this edit writes `%s` into a work item. Making work ready, done or dropped belongs to a person, with `accord ready`, `accord work done` or `accord work drop`. You may set `status: doing` or `status: review` (`accord work start`, `accord work review`), tick boxes, add to ## Log and add decisions under needs. Tell the user what waits for them.", what)
		}
	case project.IsADRFile(root, rel):
		if data, err := os.ReadFile(path); err == nil && adrOutcome.Match(data) {
			id := filepath.Base(rel)[:4]
			return true, fmt.Sprintf("BLOCKED: %s is settled, and a settled ADR stays as it was settled. To change course, write a new ADR with `* **Supersedes**: %s` and leave it Proposed for its decider.", rel, id)
		}
		if adrOutcome.MatchString(added) {
			return true, "BLOCKED: this edit settles an ADR (Status Accepted or Rejected, or a Decided line). That belongs to the person named under Deciders, with `accord decide adr:<number> accept` or on the page `accord serve` opens. Leave it Proposed and tell the user it is waiting."
		}
	}
	return false, ""
}

var (
	decideCommand = regexp.MustCompile(`(^|[\s;&|(])accord(\s+-C\s+\S+)?\s+decide(\s|$)`)
	personCommand = regexp.MustCompile(`(^|[\s;&|(])accord(\s+-C\s+\S+)?\s+(ready|work\s+(done|drop))(\s|$)`)
	protected     = `accord/(accord\.lock|accord\.json|current/)`
	overwrite     = regexp.MustCompile(`>\s*\S*` + protected)
	rewrite       = regexp.MustCompile(`\b(rm|mv|tee|truncate|sed\s+-i\S*|perl\s+-\S*i\S*)\b[^;&|]*` + protected)
)

func command(cmd string) (bool, string) {
	switch {
	case decideCommand.MatchString(cmd):
		return true, "BLOCKED: `accord decide` is for the person named as decider, at their own terminal. Leave the decision open, keep working on what does not depend on it, and tell the user what is waiting (`accord status`)."
	case personCommand.MatchString(cmd):
		return true, "BLOCKED: `accord ready`, `accord work done` and `accord work drop` are a person's, at their own terminal. Leave the item where it is, and tell the user what waits for them (`accord status`)."
	case overwrite.MatchString(cmd) || rewrite.MatchString(cmd):
		return true, "BLOCKED: this command writes to accord.lock, accord.json or accord/current/. The lock is written by `accord sync` and `accord confirm`, current/ by `accord snapshot`, and accord.json by people."
	}
	return false, ""
}

// stop sends the agent back once when it is about to finish with the check failing.
func stop(root string, in hookInput) (bool, string) {
	if in.StopActive {
		return false, "" // it was told once: a second stop goes through, and CI is the gate
	}
	p, err := project.Load(root)
	if err != nil {
		return true, fmt.Sprintf("accord cannot read this repository: %v. Put that right, or say in your final message that you could not.", err)
	}
	var problems []project.Finding
	for _, f := range p.Evaluate().Findings {
		if f.Severity == project.Error {
			problems = append(problems, f)
		}
	}
	if len(problems) == 0 {
		return false, ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "`accord check` fails with %d problem(s). Fix what is yours to fix before you finish. Where the fix is a person's (a decision to make, a decided decision to confirm), say so plainly in your final message and name who it waits for.\n", len(problems))
	for i, f := range problems {
		if i == 6 {
			fmt.Fprintf(&b, "... and %d more: run `accord check`.\n", len(problems)-i)
			break
		}
		fmt.Fprintf(&b, "- %s\n", f.String())
		if f.Fix != "" {
			fmt.Fprintf(&b, "  fix: %s\n", f.Fix)
		}
	}
	return true, b.String()
}
