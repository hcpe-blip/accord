package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The example has two ADRs: 0001, accepted by Marcus Lindqvist, and 0002,
// proposed and waiting for him.

const (
	marcus   = "Marcus Lindqvist <marcus@toolshed.example>"
	proposed = "docs/adr/0002-reminders-go-out-from-a-queue.md"
	accepted = "docs/adr/0001-the-lending-desk-runs-on-postgresql.md"
)

func TestTheExampleShowsItsADRs(t *testing.T) {
	s := newSandbox(t)
	want(t, s.ok("check"), "2 ADRs (1 proposed)")
	want(t, s.ok("status"), "adr:0002  Reminders Go Out From a Queue", "for Marcus Lindqvist, proposed 2026-11-26")
}

func TestAnADRIsSettledByItsDecider(t *testing.T) {
	s := newSandbox(t)

	// An agent cannot settle it.
	s.agent = true
	out, code := s.run("0002\n", true, "decide", "adr:0002", "accept")
	if code == 0 {
		t.Fatalf("an agent accepted an ADR:\n%s", out)
	}
	want(t, out, "a person's to do")
	s.agent = false

	// Nor can a person who is not its decider.
	out, code = s.person("0002\n", "decide", "adr:0002", "accept", "--by", "Dana Whitfield")
	if code == 0 {
		t.Fatalf("the wrong person accepted:\n%s", out)
	}
	want(t, out, "is for Marcus Lindqvist to decide, not Dana Whitfield")

	// An ADR is accepted or rejected, nothing else.
	if out, code := s.person("0002\n", "decide", "adr:0002", "b"); code == 0 {
		t.Fatalf("decided with option b:\n%s", out)
	} else {
		want(t, out, "accepted or rejected")
	}

	out, code = s.person("0002\n", "decide", "adr:0002", "accept", "--note", "Start with one worker.")
	if code != 0 {
		t.Fatalf("decide adr:0002: exit %d\n%s", code, out)
	}
	file := s.read(proposed)
	want(t, file, "* **Status**: Accepted\n* **Decided**: ", " by Marcus Lindqvist\n* **Note**: Start with one worker.")
	want(t, s.read("accord/accord.lock"), `"adr:0002": "sha256:`)
	out = s.ok("check")
	want(t, out, "2 ADRs (0 proposed)")
	wantNot(t, s.ok("status"), "adr:0002")

	// Settled is settled.
	out, code = s.person("0002\n", "decide", "adr:0002", "reject")
	if code == 0 {
		t.Fatalf("decided twice:\n%s", out)
	}
	want(t, out, "already accepted", "Supersedes")
}

func TestASettledADRDoesNotChange(t *testing.T) {
	s := newSandbox(t)
	s.edit(accepted, "The team needs one person", "The team needs two people")
	out := s.fails("check")
	want(t, out, "decided-changed", "ADR 0001 was changed after it was accepted", "Supersedes**: 0001")
	s.ok("sync")
	want(t, s.fails("check"), "decided-changed")

	// Marking it superseded by hand is an edit too, and says what to do instead.
	s2 := newSandbox(t)
	s2.edit(accepted, "* **Status**: Accepted", "* **Status**: Superseded by ADR 0003")
	want(t, s2.fails("check"), "format", "the status is \"Superseded by ADR 0003\"", "accord shows it as superseded")

	s3 := newSandbox(t)
	if err := os.Remove(filepath.Join(s3.dir, accepted)); err != nil {
		t.Fatal(err)
	}
	want(t, s3.fails("check"), "decided-changed", "ADR 0001 was settled, and its file is now gone")
}

func TestAnADRNamesWhoDecides(t *testing.T) {
	s := newSandbox(t)
	s.edit(proposed, "* **Deciders**: Marcus Lindqvist", "* **Deciders**: TBD")
	want(t, s.fails("check"), proposed+":10: incomplete-decision: the ADR names no decider")

	s2 := newSandbox(t)
	s2.edit(proposed, "* **Deciders**: Marcus Lindqvist", "* **Deciders**: Priya Nair")
	want(t, s2.fails("check"), "the decider Priya Nair is not one of the project's deciders", "Dana Whitfield, Marcus Lindqvist")

	// An outcome written by hand, without who and when, is not an outcome.
	s3 := newSandbox(t)
	s3.edit(proposed, "* **Status**: Proposed", "* **Status**: Accepted")
	want(t, s3.fails("check"), "decided-state", "does not say who decided and when", "accord decide adr:0002 accept")

	// Nor is one by somebody who is not its decider.
	s4 := newSandbox(t)
	s4.edit(proposed, "* **Status**: Proposed", "* **Status**: Accepted\n* **Decided**: 2026-11-30 by Dana Whitfield")
	want(t, s4.fails("check"), "decided by Dana Whitfield, who is not one of its deciders (Marcus Lindqvist)")

	// A file without the field list cannot be read as an ADR.
	s5 := newSandbox(t)
	s5.write("docs/adr/0003-loose-notes.md", "# 3. Loose notes\n\nWe might use a queue.\n")
	want(t, s5.fails("check"), "docs/adr/0003-loose-notes.md:3: format: the ADR has no field list under its title")
}

func TestSupersedingAnADR(t *testing.T) {
	s := newSandbox(t)
	s.write("docs/adr/0003-the-lending-desk-moves-to-a-spreadsheet.md", `# 3. The Lending Desk Moves to a Spreadsheet

* **Status**: Proposed
* **Date**: 2026-11-30
* **Deciders**: Marcus Lindqvist
* **Supersedes**: ADR 0001

## Context

Nobody on the team writes SQL any more.
`)
	s.ok("check")
	if out, code := s.person("0003\n", "decide", "adr:0003", "accept"); code != 0 {
		t.Fatalf("decide adr:0003: exit %d\n%s", code, out)
	}
	s.ok("check")
	s.ok("build", "--out", filepath.Join(s.dir, "site"))
	data := s.read("site/data.js")
	want(t, data, `"id":"0001"`, `"effective":"superseded","supersededBy":"0003"`)

	// Only an accepted ADR can be superseded.
	s2 := newSandbox(t)
	s2.write("docs/adr/0003-reminders-by-post.md", "# 3. Reminders by Post\n\n* **Status**: Proposed\n* **Date**: 2026-11-30\n* **Deciders**: Marcus Lindqvist\n* **Supersedes**: 0002\n")
	want(t, s2.fails("check"), "unknown-reference", "supersedes ADR 0002, which is proposed")
}

func TestADecisionCanBuildOnAnADR(t *testing.T) {
	s := newSandbox(t)
	s.edit("accord/decisions/0004-extend-a-loan.md", "builds_on: [0001, 0002]", "builds_on: [0001, 0002, adr:0001]")
	s.ok("check")
	s.ok("build", "--out", filepath.Join(s.dir, "site"))
	want(t, s.read("site/data.js"), `"buildsOnAdrs":["0001"]`, `"decisions":["0004"]`)

	s.edit("accord/decisions/0004-extend-a-loan.md", "adr:0001]", "adr:0009]")
	want(t, s.fails("check"), "unknown-reference", "builds_on names ADR 0009, which does not exist")
}

func TestTheHookStopsAnAgentSettlingAnADR(t *testing.T) {
	s := newSandbox(t)
	abs := func(rel string) string { return filepath.Join(s.dir, rel) }
	edit := func(file, newText string) string {
		b, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Edit", "tool_input": map[string]string{"file_path": abs(file), "old_string": "x", "new_string": newText}})
		return string(b)
	}
	write := func(file, content string) string {
		b, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Write", "tool_input": map[string]string{"file_path": abs(file), "content": content}})
		return string(b)
	}
	bash := func(cmd string) string {
		b, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_input": map[string]string{"command": cmd}})
		return string(b)
	}
	blocked := []struct{ name, payload, say string }{
		{"a settled ADR", edit(accepted, "two people"), "Supersedes**: 0001"},
		{"accepting by hand", edit(proposed, "* **Status**: Accepted"), "belongs to the person named under Deciders"},
		{"writing the outcome line", edit(proposed, "* **Decided**: 2026-11-30 by Marcus Lindqvist"), "belongs to the person named under Deciders"},
		{"a new ADR born accepted", write("docs/adr/0003-x.md", "# 3. X\n\n* **Status**: Accepted\n"), "Leave it Proposed"},
		{"deciding in the shell", bash("accord decide adr:0002 accept"), "for the person named as decider"},
	}
	for _, c := range blocked {
		out, code := s.hook(c.payload)
		if code != 2 {
			t.Errorf("%s: exit %d, want 2 (blocked)\n%s", c.name, code, out)
		}
		want(t, out, "BLOCKED", c.say)
	}
	allowed := []struct{ name, payload string }{
		{"a proposed ADR", edit(proposed, "A reminder is a row in a queue table.")},
		{"a new proposed ADR", write("docs/adr/0003-x.md", "# 3. X\n\n* **Status**: Proposed\n* **Deciders**: Marcus Lindqvist\n")},
		{"naming deciders", edit(proposed, "* **Deciders**: Marcus Lindqvist, Dana Whitfield")},
	}
	for _, c := range allowed {
		if out, code := s.hook(c.payload); code != 0 {
			t.Errorf("%s: exit %d, want 0 (allowed)\n%s", c.name, code, out)
		}
	}
}

func TestBaseCheckSeesWhoSettledAnADR(t *testing.T) {
	s := repo(t)
	// An agent accepts by hand and syncs. Without history, the files agree.
	s.edit(proposed, "* **Status**: Proposed", "* **Status**: Accepted\n* **Decided**: 2026-11-30 by Marcus Lindqvist")
	s.ok("sync")
	s.ok("check")
	want(t, s.ok("check", "--base", "main"), "decided-by (warning)", "ADR 0002 is accepted in the working tree and not committed yet")
	s.commit(agent, "docs(adr): accept 0002")
	want(t, s.fails("check", "--base", "main"), proposed+": decided-by", "names Marcus Lindqvist as the one who decided, but the commit that settled it is by Coding Agent <agent@toolshed.example>")

	// Accepted by Marcus, in his own commit, passes.
	s2 := repo(t)
	if out, code := s2.person("0002\n", "decide", "adr:0002", "accept"); code != 0 {
		t.Fatalf("decide: exit %d\n%s", code, out)
	}
	s2.commit(marcus, "docs(adr): accept 0002")
	want(t, s2.ok("check", "--base", "main"), "accord: ok")

	// What was settled on the main branch is not rewritten on a branch, even with the lock made to agree.
	s3 := repo(t)
	s3.edit(accepted, "The team needs one person", "The team needs two people")
	s3.git(agent, "rm", "-q", "--cached", "accord/accord.lock")
	if err := os.Remove(filepath.Join(s3.dir, "accord/accord.lock")); err != nil {
		t.Fatal(err)
	}
	s3.ok("sync")
	s3.ok("check")
	want(t, s3.fails("check", "--base", "main"), "decided-changed", "ADR 0001 is settled on main and was changed here", "git checkout main -- "+accepted)
}
