package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gitlab.com/boozt/insights/accord/internal/model"
	"gitlab.com/boozt/insights/accord/internal/project"
)

// These tests drive the real commands against a copy of examples/toolshed. Each
// one tells a short story: someone changes something, and the rules answer.

type sandbox struct {
	t     *testing.T
	dir   string
	agent bool // run commands as a coding agent would
}

func newSandbox(t *testing.T) *sandbox {
	t.Helper()
	src, err := filepath.Abs("../../examples/toolshed")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dir, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return &sandbox{t: t, dir: dir}
}

// run executes one accord command and returns what it printed and its exit code.
func (s *sandbox) run(stdin string, tty bool, args ...string) (string, int) {
	s.t.Helper()
	var out bytes.Buffer
	e := &env{
		dir:    s.dir,
		stdout: &out,
		stderr: &out,
		stdin:  strings.NewReader(stdin),
		isTTY:  tty,
		getenv: func(k string) string {
			if s.agent && k == "CLAUDECODE" {
				return "1"
			}
			return ""
		},
	}
	code := run(e, args)
	return out.String(), code
}

// ok runs a command that must succeed.
func (s *sandbox) ok(args ...string) string {
	s.t.Helper()
	out, code := s.run("", false, args...)
	if code != 0 {
		s.t.Fatalf("accord %s: exit %d, want 0\n%s", strings.Join(args, " "), code, out)
	}
	return out
}

// fails runs a command that must report a problem, and returns what it printed.
func (s *sandbox) fails(args ...string) string {
	s.t.Helper()
	out, code := s.run("", false, args...)
	if code == 0 {
		s.t.Fatalf("accord %s: exit 0, want a failure\n%s", strings.Join(args, " "), out)
	}
	return out
}

// person runs a command as someone at a terminal who types the given input.
func (s *sandbox) person(input string, args ...string) (string, int) {
	s.t.Helper()
	was := s.agent
	s.agent = false
	defer func() { s.agent = was }()
	return s.run(input, true, args...)
}

func (s *sandbox) read(file string) string {
	s.t.Helper()
	data, err := os.ReadFile(filepath.Join(s.dir, file))
	if err != nil {
		s.t.Fatal(err)
	}
	return string(data)
}

func (s *sandbox) write(file, content string) {
	s.t.Helper()
	path := filepath.Join(s.dir, file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

// edit replaces old with new in a file. The old text must be there exactly once.
func (s *sandbox) edit(file, old, new string) {
	s.t.Helper()
	content := s.read(file)
	if strings.Count(content, old) != 1 {
		s.t.Fatalf("%s: want %q exactly once, found it %d times", file, old, strings.Count(content, old))
	}
	s.write(file, strings.Replace(content, old, new, 1))
}

// schema changes the database, in the way the example stands in for one, and
// takes a new snapshot: what a developer does by running a migration.
func (s *sandbox) schema(change func(dm *model.DataModel)) {
	s.t.Helper()
	var dm model.DataModel
	if err := json.Unmarshal([]byte(s.read("db/schema.json")), &dm); err != nil {
		s.t.Fatal(err)
	}
	change(&dm)
	data, err := json.MarshalIndent(dm, "", "  ")
	if err != nil {
		s.t.Fatal(err)
	}
	s.write("db/schema.json", string(data))
	s.ok("snapshot")
}

func entity(dm *model.DataModel, name string) *model.Entity {
	for i := range dm.Entities {
		if dm.Entities[i].Name == name {
			return &dm.Entities[i]
		}
	}
	panic("no entity " + name)
}

func field(dm *model.DataModel, entityName, name string) *model.Field {
	e := entity(dm, entityName)
	for i := range e.Fields {
		if e.Fields[i].Name == name {
			return &e.Fields[i]
		}
	}
	panic("no field " + entityName + "." + name)
}

func want(t *testing.T, out string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(out, p) {
			t.Errorf("output does not contain %q:\n%s", p, out)
		}
	}
}

func wantNot(t *testing.T, out string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if strings.Contains(out, p) {
			t.Errorf("output contains %q:\n%s", p, out)
		}
	}
}

// decide lets the named decider choose, as a person at a terminal.
func (s *sandbox) decide(id, option string) {
	s.t.Helper()
	out, code := s.person(id+"\n", "decide", id, option)
	if code != 0 {
		s.t.Fatalf("decide %s %s: exit %d\n%s", id, option, code, out)
	}
}

func TestTheExampleIsInGoodStanding(t *testing.T) {
	s := newSandbox(t)
	want(t, s.ok("check"), "accord: ok", "6 decisions (2 open)")
	want(t, s.ok("sync"), "up to date")
	want(t, s.ok("snapshot", "--check"), "up to date")
	status := s.ok("status")
	want(t, status, "Waiting for a decision", "0004", "Dana Whitfield", "3 of 5 changes built", "to do: add field:lending.loan.late_fee")
}

func TestSyncIsRepeatable(t *testing.T) {
	s := newSandbox(t)
	if err := os.Remove(filepath.Join(s.dir, "accord/accord.lock")); err != nil {
		t.Fatal(err)
	}
	want(t, s.fails("check"), "lock-outdated", "there is no lock yet")
	want(t, s.ok("sync"), "the baseline")
	first := s.read("accord/accord.lock")
	want(t, s.ok("sync"), "up to date")
	if s.read("accord/accord.lock") != first {
		t.Error("a second sync changed the lock")
	}
	s.ok("check")
}

func TestAChangeNobodyDecidedIsRefused(t *testing.T) {
	s := newSandbox(t)
	s.schema(func(dm *model.DataModel) {
		e := entity(dm, "lending.member")
		e.Fields = append(e.Fields, model.Field{Name: "phone", Type: "text", Nullable: true})
	})
	out := s.fails("check")
	want(t, out, "field:lending.member.phone: unaccounted-change", "was added", "needs a decision by a person", "Dana Whitfield, Marcus Lindqvist")
	// A sync must not explain it away.
	s.ok("sync")
	want(t, s.fails("check"), "unaccounted-change")
	want(t, s.ok("status"), "Changed without a decision or a notice", "field:lending.member.phone was added")
}

func TestBuildingAnOpenDecisionIsRefused(t *testing.T) {
	s := newSandbox(t)
	s.schema(func(dm *model.DataModel) {
		e := entity(dm, "lending.loan")
		e.Fields = append(e.Fields, model.Field{Name: "extended_until", Type: "date", Nullable: true, Description: "The new due date when the member has extended the loan. Empty when they have not."})
	})
	want(t, s.fails("check"), "unaccounted-change", "Decision 0004 proposes this and is still open", "before Dana Whitfield has decided")
}

func TestDecideThenBuild(t *testing.T) {
	s := newSandbox(t)

	// An agent cannot decide, whatever it types.
	s.agent = true
	out, code := s.run("0004\n", true, "decide", "0004", "b")
	if code == 0 {
		t.Fatalf("an agent decided:\n%s", out)
	}
	want(t, out, "a person's to do", "CLAUDECODE")
	s.agent = false

	// Nor can a script without a terminal.
	if out, code := s.run("0004\n", false, "decide", "0004", "b"); code == 0 {
		t.Fatalf("decided without a terminal:\n%s", out)
	}
	// Nor can the wrong person.
	out, code = s.person("0004\n", "decide", "0004", "b", "--by", "Marcus Lindqvist")
	if code == 0 {
		t.Fatalf("the wrong person decided:\n%s", out)
	}
	want(t, out, "is for Dana Whitfield to decide")

	s.decide("0004", "b")
	file := s.read("accord/decisions/0004-extend-a-loan.md")
	want(t, file, "status: decided", "decided: b", "decided_by: Dana Whitfield", "decided_on: ")
	s.ok("check")
	want(t, s.ok("status"), "Decided, not built yet", "0 of 4 changes built")

	// Now it may be built. The field and the wording land first.
	s.schema(func(dm *model.DataModel) {
		e := entity(dm, "lending.loan")
		e.Fields = append(e.Fields, model.Field{Name: "extended_until", Type: "date", Nullable: true, Description: "The new due date when the member has extended the loan. Empty when they have not."})
		field(dm, "lending.loan", "due_on").Description = "The day the tool is due back. Set when the member collects it, and moved once if the loan is extended."
	})
	want(t, s.fails("check"), "lock-outdated")
	want(t, s.ok("sync"), "2 changes that have landed")
	// The change is accounted for. What depends on the loan has to be looked at again.
	out = s.fails("check")
	want(t, out, "stale", "chart:loan depends on something that changed", "entity:lending.loan changed (the chart is the life of a loan)", "entity:api.loans depends on something that changed")
	wantNot(t, out, "unaccounted-change")
	s.ok("confirm", "chart:loan", "entity:api.loans")
	s.ok("check")
	want(t, s.ok("status"), "2 of 4 changes built")
}

func TestWhatIsBuiltMustBeWhatWasDecided(t *testing.T) {
	s := newSandbox(t)
	s.schema(func(dm *model.DataModel) {
		e := entity(dm, "lending.loan")
		e.Fields = append(e.Fields, model.Field{Name: "late_fee", Type: "integer", Nullable: true, Description: "What the member owes for bringing the tool back late. Empty when it came back in time."})
	})
	out := s.fails("check")
	want(t, out, "differs-from-decision", "decision 0002 says `add field:lending.loan.late_fee`", "type is `integer`, decided was `numeric(6,2)`", "supersedes: [0002]")
}

func TestAPlannedChangeLands(t *testing.T) {
	s := newSandbox(t)
	s.schema(func(dm *model.DataModel) {
		e := entity(dm, "lending.loan")
		e.Fields = append(e.Fields, model.Field{Name: "late_fee", Type: "numeric(6,2)", Nullable: true, Description: "What the member owes for bringing the tool back late. Empty when it came back in time."})
	})
	want(t, s.ok("sync"), "1 change that has landed")
	want(t, s.ok("status"), "4 of 5 changes built")
	wantNot(t, s.ok("status"), "to do: add field:lending.loan.late_fee")
	// The other option's changes were not chosen, so they are not allowed.
	s.schema(func(dm *model.DataModel) {
		e := entity(dm, "lending.member")
		e.Fields = append(e.Fields, model.Field{Name: "late_returns", Type: "integer"})
	})
	want(t, s.fails("check"), "unaccounted-change", "Decision 0002 was decided for option b, and this change belongs to option c")
}

func TestANoticeCoversWhatThePolicyAllows(t *testing.T) {
	s := newSandbox(t)
	s.schema(func(dm *model.DataModel) {
		field(dm, "lending.member", "email").Description = "Where reminders and receipts are sent."
	})
	want(t, s.fails("check"), "unaccounted-change", "description:", "The policy lets you make this change and log it", "accord raise --notice")

	s.agent = true
	out := s.ok("raise", "--notice", "Say what the member email is used for")
	want(t, out, "Created accord/decisions/0007-say-what-the-member-email-is-used-for.md")
	file := "accord/decisions/0007-say-what-the-member-email-is-used-for.md"
	want(t, s.read(file), "raised_by: agent", "class: notify")
	// The template is not a finished notice.
	want(t, s.fails("check"), file+":12: incomplete-decision", "the template text is still there")

	s.write(file, `---
title: Say what the member email is used for
class: notify
status: noted
raised: 2026-11-30
raised_by: agent
---

## What changed

The description of a member's email address now mentions receipts.

`+"```accord"+`
change field:lending.member.email
  description: Where reminders and receipts are sent.
`+"```"+`

## Why

Receipts for late fees will go to the same address.
`)
	want(t, s.ok("sync"), "1 change that has landed")
	s.ok("check")
}

func TestANoticeCannotCarryADecision(t *testing.T) {
	s := newSandbox(t)
	s.write("accord/decisions/0007-add-a-phone-number.md", `---
title: Add a phone number to members
class: notify
status: noted
raised: 2026-11-30
raised_by: agent
---

## What changed

Members now have a phone number.

`+"```accord"+`
add field:lending.member.phone
  type: text
`+"```"+`

## Why

The desk wants to call members about overdue tools.
`)
	out := s.fails("check")
	want(t, out, "needs-decision", "`add field:lending.member.phone` is more than a notice may carry")

	// Building it does not help: the notice does not account for it.
	s.schema(func(dm *model.DataModel) {
		e := entity(dm, "lending.member")
		e.Fields = append(e.Fields, model.Field{Name: "phone", Type: "text"})
	})
	s.ok("sync")
	want(t, s.fails("check"), "needs-decision")
	if strings.Contains(s.read("accord/accord.lock"), "lending.member.phone") {
		t.Error("the lock accounted for a change that only a decision may make")
	}
}

func TestANoticeMustBeTrue(t *testing.T) {
	s := newSandbox(t)
	s.write("accord/decisions/0007-reword-the-standing.md", `---
title: Reword what a member's standing means
class: notify
status: noted
raised: 2026-11-30
raised_by: agent
---

## What changed

The description of a member's standing.

`+"```accord"+`
change field:lending.member.standing
  description: Whether the member may borrow.
`+"```"+`

## Why

Shorter.
`)
	want(t, s.fails("check"), "notice-not-made", "the system does not show it", "description is")
}

func TestADecidedDecisionDoesNotChange(t *testing.T) {
	s := newSandbox(t)
	s.edit("accord/decisions/0002-late-returns.md", "10 kr. a day and a cap of 100 kr.", "5 kr. a day and no cap.")
	out := s.fails("check")
	want(t, out, "decided-changed", "decision 0002 was changed after it was decided", "supersedes: [0002]")
	// A sync does not launder the edit.
	s.ok("sync")
	want(t, s.fails("check"), "decided-changed")

	s2 := newSandbox(t)
	if err := os.Remove(filepath.Join(s2.dir, "accord/decisions/0001-approve-expensive-tools.md")); err != nil {
		t.Fatal(err)
	}
	want(t, s2.fails("check"), "decided-changed", "decision 0001 was decided, and its file is now gone")
}

func TestANewDecisionFacesTheOldOnes(t *testing.T) {
	s := newSandbox(t)
	s.edit("accord/decisions/0004-extend-a-loan.md", "builds_on: [0001, 0002]", "builds_on: [0001]")
	out := s.fails("check")
	want(t, out, "prior-decision", "which decision 0002", "Add 0002 to builds_on if this decision keeps it, or to supersedes if it replaces it")
	wantNot(t, out, "decision 0001 (")
}

func TestAnOpenDecisionGoesStaleWhenItsGroundMoves(t *testing.T) {
	s := newSandbox(t)
	// The summary of the endpoint that decision 0005 is about changes, with a notice.
	s.edit("api/openapi.json", `"summary": "List the tools in the catalogue"`, `"summary": "Browse the catalogue"`)
	s.write("accord/decisions/0007-rename-the-catalogue-listing.md", `---
title: Call the catalogue listing what the app calls it
class: notify
status: noted
raised: 2026-11-30
raised_by: agent
---

## What changed

The catalogue endpoint has the name the app uses for it.

`+"```accord"+`
change endpoint:GET /tools
  summary: Browse the catalogue
`+"```"+`

## Why

The app says Browse, and the API said List.
`)
	s.ok("sync")
	out := s.fails("check")
	want(t, out, "accord/decisions/0005-retired-tools-in-the-catalogue.md: stale", "the ground under this open decision moved", "endpoint:GET /tools changed", "accord confirm decision:0005")
	want(t, s.ok("status"), "must be confirmed again before it can be decided")

	// It cannot be decided while stale.
	out, code := s.person("0005\n", "decide", "0005", "a", "--by", "Marcus Lindqvist")
	if code == 0 {
		t.Fatalf("a stale decision was decided:\n%s", out)
	}
	want(t, out, "not ready to be decided")

	// The agent that raised it may confirm it after looking again.
	s.agent = true
	want(t, s.ok("confirm", "decision:0005"), "Confirmed decision:0005")
	s.ok("check")
	s.agent = false
	out, code = s.person("0005\n", "decide", "0005", "a", "--by", "Marcus Lindqvist")
	if code != 0 {
		t.Fatalf("decide: exit %d\n%s", code, out)
	}
	s.ok("check")
}

func TestPagesFollowTheSystem(t *testing.T) {
	s := newSandbox(t)
	// The description of a state changes, with a notice. The pages that describe the chart go stale.
	s.edit("statecharts/loan-1.0.scxml", "<!-- The member has the tool. It is due back on the due date. -->", "<!-- The member has the tool and a due date. -->")
	s.write("accord/decisions/0007-shorter-out.md", `---
title: Shorten the description of a loan that is out
class: notify
status: noted
raised: 2026-11-30
raised_by: agent
---

## What changed

`+"```accord"+`
change state:loan/out
  description: The member has the tool and a due date.
`+"```"+`

## Why

Shorter.
`)
	s.ok("sync")
	out := s.fails("check")
	want(t, out, "accord/docs/borrowing-a-tool.md: stale", "accord/docs/loan-statuses.md: stale", "chart:loan changed", "state:loan/out changed", "accord confirm doc:loan-statuses")
	wantNot(t, out, "accord/docs/late-returns.md")
	s.ok("confirm", "doc:borrowing-a-tool", "doc:loan-statuses")
	// Decision 0004 is open and about the chart, so it has to be looked at too.
	want(t, s.fails("check"), "accord/decisions/0004-extend-a-loan.md: stale")
	s.ok("confirm", "decision:0004")
	s.ok("check")
}

func TestAPageCannotDescribeWhatIsNotThere(t *testing.T) {
	s := newSandbox(t)
	s.edit("accord/docs/loan-statuses.md", "[[state:loan/overdue]]", "[[state:loan/late]]")
	want(t, s.fails("check"), "accord/docs/loan-statuses.md:15: unknown-reference", "state:loan/late, which does not exist")
}

func TestSupersedingADecision(t *testing.T) {
	s := newSandbox(t)
	s.write("accord/decisions/0007-no-late-fee-after-all.md", `---
title: Drop the late fee before it is built?
class: decide
status: open
raised: 2026-11-30
raised_by: agent
decider: Dana Whitfield
affects:
  - entity:lending.loan
  - chart:loan
builds_on: [0001]
supersedes: [0002]
recommended: a
---

## Question

Volunteers do not want to handle money at the desk. Should the late fee be dropped before it is built?

## Options

### a: Drop the fee, keep the overdue status

Loans are still marked overdue. Nobody pays anything.

### b: Keep the fee as decided

Build what decision 0002 decided.

## Recommendation

Option a. The overdue status is already live and the fee is not.
`)
	s.ok("sync")
	s.ok("check")
	s.decide("0007", "a")
	out := s.fails("check")
	// The page that explains the fee has to be looked at again, and so does the open decision that built on 0002.
	want(t, out, "accord/docs/late-returns.md: stale", "decision 0002 is now decided b, superseded by 0007")
	want(t, out, "accord/decisions/0004-extend-a-loan.md: stale")
	show := s.ok("show", "decision:0002")
	want(t, show, "superseded by 0007")
	// The fee was never built, and now it may not be.
	s.schema(func(dm *model.DataModel) {
		e := entity(dm, "lending.loan")
		e.Fields = append(e.Fields, model.Field{Name: "late_fee", Type: "numeric(6,2)", Nullable: true})
	})
	want(t, s.fails("check"), "unaccounted-change", "Decision 0002 decided this, but 0007 superseded it before it was built")
}

func TestADecidedDecisionIsConfirmedByAPersonOnly(t *testing.T) {
	s := newSandbox(t)
	// The table that decision 0002 still has a change to make to gets a new description, with a notice.
	s.schema(func(dm *model.DataModel) {
		entity(dm, "lending.loan").Description = "One tool lent to one member."
	})
	s.write("accord/decisions/0007-shorter-loan.md", `---
title: Shorten the description of a loan
class: notify
status: noted
raised: 2026-11-30
raised_by: agent
---

## What changed

`+"```accord"+`
change entity:lending.loan
  description: One tool lent to one member.
`+"```"+`

## Why

Shorter.
`)
	s.ok("sync")
	out := s.fails("check")
	want(t, out, "accord/decisions/0002-late-returns.md: stale", "this decision was made before this changed", "An agent does neither")
	s.agent = true
	out, code := s.run("", true, "confirm", "decision:0002")
	if code == 0 {
		t.Fatalf("an agent confirmed a decided decision:\n%s", out)
	}
	want(t, out, "only Dana Whitfield can confirm")
	s.agent = false
	out, code = s.person("", "confirm", "decision:0002")
	if code != 0 {
		t.Fatalf("confirm: exit %d\n%s", code, out)
	}
}

func TestTheSnapshotIsNotEditedByHand(t *testing.T) {
	s := newSandbox(t)
	s.edit("accord/current/model.json", `"name": "joined_on"`, `"name": "member_since"`)
	want(t, s.fails("check"), "accord/current/model.json: hand-edited", "Change the database schema, then run `accord snapshot`")
	want(t, s.fails("snapshot", "--check"), "is not what the code gives now")
}

func TestProposedChangesMustFit(t *testing.T) {
	s := newSandbox(t)
	s.edit("accord/decisions/0005-retired-tools-in-the-catalogue.md", "add field:api.tools.retired", "add field:api.tools.available")
	want(t, s.fails("check"), "impossible-change", "`add field:api.tools.available`: it already exists")

	s2 := newSandbox(t)
	s2.edit("accord/decisions/0005-retired-tools-in-the-catalogue.md", "change endpoint:GET /tools", "change endpoint:GET /catalogue")
	want(t, s2.fails("check"), "impossible-change", "`change endpoint:GET /catalogue`: it does not exist")

	s3 := newSandbox(t)
	s3.edit("accord/decisions/0004-extend-a-loan.md", "add transition:loan/out/loan.extend/out\n  description: The member asked for seven more days and nobody is waiting for the tool.\nadd endpoint:POST /rpc/extend_loan\n  summary: Keep a tool seven days longer\n```\n\n### c", "add transition:loan/out/loan.extend/extended\n```\n\n### c")
	want(t, s3.fails("check"), "impossible-change", "the target state extended does not exist and this option does not add it")
}

func TestFormatErrorsSayWhereAndHow(t *testing.T) {
	cases := []struct {
		name, old, new string
		want           []string
	}{
		{"unknown key", "recommended: b\n---", "recommended: b\npriority: high\n---", []string{"0004-extend-a-loan.md:13: format", `unknown key "priority"`}},
		{"bad class", "class: decide\nstatus: open\nraised: 2026-11-24", "class: question\nstatus: open\nraised: 2026-11-24", []string{`class is "question"`, "`class: decide`"}},
		{"bad status", "status: open\nraised: 2026-11-24", "status: approved\nraised: 2026-11-24", []string{`status is "approved"`, "open, decided or withdrawn"}},
		{"bad reference", "  - chart:loan\n  - entity:lending.loan\nbuilds_on: [0001, 0002]", "  - chart:loan\n  - table:lending.loan\nbuilds_on: [0001, 0002]", []string{`unknown kind "table"`}},
		{"unknown decider", "decider: Dana Whitfield\naffects:\n  - chart:loan\n  - entity:lending.loan\nbuilds_on: [0001, 0002]", "decider: Sam Okafor\naffects:\n  - chart:loan\n  - entity:lending.loan\nbuilds_on: [0001, 0002]", []string{"incomplete-decision", "Sam Okafor is not one of the project's deciders", "Dana Whitfield, Marcus Lindqvist"}},
		{"recommendation for a missing option", "recommended: b\n---\n\n## Question\n\nMembers ask", "recommended: d\n---\n\n## Question\n\nMembers ask", []string{"incomplete-decision", `recommended is "d"`}},
		{"unknown attribute", "add field:lending.loan.extended_until\n  type: date", "add field:lending.loan.extended_until\n  datatype: date", []string{`a field has no attribute "datatype"`, "type, nullable, key, default, references, description"}},
		{"outcome before deciding", "recommended: b\n---\n\n## Question\n\nMembers ask", "recommended: b\ndecided: b\n---\n\n## Question\n\nMembers ask", []string{"decided-state", "decided is set, but the status is open"}},
		{"unknown section", "## Recommendation\n\nOption b. It answers", "## Opinion\n\nOption b. It answers", []string{`unknown section "Opinion"`, "## Question, ## Context, ## Options, ## Recommendation"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newSandbox(t)
			s.edit("accord/decisions/0004-extend-a-loan.md", c.old, c.new)
			want(t, s.fails("check"), c.want...)
		})
	}
}

func TestRaiseWritesAFileTheRulesAccept(t *testing.T) {
	s := newSandbox(t)
	out := s.ok("raise", "Should", "volunteers", "see", "phone", "numbers?", "--decider", "Marcus Lindqvist", "--by", "Priya Nair")
	file := "accord/decisions/0007-should-volunteers-see-phone-numbers.md"
	want(t, out, "Created "+file, "Nothing an option changes may be built before the decider has chosen")
	content := s.read(file)
	want(t, content, "decider: Marcus Lindqvist", "raised_by: Priya Nair", "status: open")
	// The template parses: what is left to do is content, not format.
	check := s.fails("check")
	want(t, check, "incomplete-decision", "the template text is still there")
	wantNot(t, check, ": format:")
	if _, code := s.run("", false, "raise", "x", "--decider", "Nobody"); code == 0 {
		t.Error("raised a decision for someone who is not a decider")
	}
}

func TestWithdraw(t *testing.T) {
	s := newSandbox(t)
	if _, code := s.run("", false, "withdraw", "0005"); code == 0 {
		t.Error("withdrew without a reason")
	}
	s.ok("withdraw", "0005", "--reason", "The retired tools were deleted from the catalogue instead.")
	want(t, s.read("accord/decisions/0005-retired-tools-in-the-catalogue.md"), "status: withdrawn", "## Outcome\n\nWithdrawn: The retired tools were deleted")
	s.ok("check")
	want(t, s.ok("check"), "6 decisions (1 open)")
}

func TestShowListsWhatCanBeReferredTo(t *testing.T) {
	s := newSandbox(t)
	all := s.ok("show")
	want(t, all, "entity:lending.loan\n", "field:lending.loan.due_on\n", "state:loan/out\n", "transition:loan/out/loan.return/returned\n", "endpoint:GET /tools/{id}\n", "doc:late-returns", "decision:0004")
	one := s.ok("show", "entity:lending.loan")
	want(t, one, "kind: table", "contains field:lending.loan.due_on", "decision 0002 (decided)", "decision 0004 (open)")
	ep := s.ok("show", "endpoint:GET", "/tools")
	want(t, ep, "summary: List the tools in the catalogue", "depends on:", "entity:api.tools")
	if _, code := s.run("", false, "show", "entity:lending.nothing"); code == 0 {
		t.Error("showed something that does not exist")
	}
}

func TestCheckJSON(t *testing.T) {
	s := newSandbox(t)
	s.edit("accord/decisions/0004-extend-a-loan.md", "builds_on: [0001, 0002]", "builds_on: [0001]")
	s.ok("sync")
	out := s.fails("check", "--json")
	var got struct {
		OK       bool
		Errors   int
		Findings []struct{ Rule, File, Message, Fix string }
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if got.OK || got.Errors != 1 || len(got.Findings) != 1 || got.Findings[0].Rule != "prior-decision" || got.Findings[0].Fix == "" {
		t.Errorf("unexpected: %+v", got)
	}
}

func TestClassSaysWhatAChangeNeeds(t *testing.T) {
	s := newSandbox(t)
	want(t, s.ok("class", "add", "field:lending.loan.extended_until"), "add field:lending.loan.extended_until: decide", "Do not build it", "Dana Whitfield, Marcus Lindqvist")
	out := s.ok("class", "change", "field:lending.loan.due_on", "description")
	want(t, out, ": notify", "accord raise --notice", "chart:loan", "decision:0004")
	wantNot(t, out, "decision:0002") // 0002 only adds a column to the table: the wording of another column is not its business
	want(t, s.ok("class", "change", "field:lending.loan.due_on", "description", "type"), ": decide")
	want(t, s.ok("class", "remove", "endpoint:GET", "/tools"), "remove endpoint:GET /tools: decide", "decision:0005")
	want(t, s.ok("class", "change", "endpoint:GET", "/tools"), "summary      notify", "params       decide")
	want(t, s.ok("class", "add", "field:lending.loan.due_on"), "already exists")
	if _, code := s.run("", false, "class", "change", "field:lending.loan.due_on", "colour"); code == 0 {
		t.Error("accepted an attribute that does not exist")
	}
}

// hook runs `accord hook` the way an agent's harness does.
func (s *sandbox) hook(payload string) (string, int) {
	s.t.Helper()
	return s.run(payload, false, "hook")
}

func TestTheHookStopsWhatAnAgentMustNotDo(t *testing.T) {
	s := newSandbox(t)
	abs := func(rel string) string { return filepath.Join(s.dir, rel) }
	edit := func(file, newText string) string {
		b, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Edit", "tool_input": map[string]string{"file_path": abs(file), "old_string": "x", "new_string": newText}})
		return string(b)
	}
	bash := func(cmd string) string {
		b, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_input": map[string]string{"command": cmd}})
		return string(b)
	}
	blocked := []struct{ name, payload, say string }{
		{"the lock", edit("accord/accord.lock", "{}"), "written by accord, never by hand"},
		{"the snapshot", edit("accord/current/model.json", "{}"), "Change the code"},
		{"the config", edit("accord/accord.json", `"field.add": "notify"`), "belongs to people"},
		{"a decided decision", edit("accord/decisions/0002-late-returns.md", "5 kr. a day"), "supersedes: [0002]"},
		{"a withdrawn decision", edit("accord/decisions/0006-reminder-before-the-due-date.md", "x"), "part of the record"},
		{"writing an outcome", edit("accord/decisions/0004-extend-a-loan.md", "status: decided\ndecided: b"), "Deciding belongs to the person"},
		{"deciding in the shell", bash("cd repo && accord decide 0004 b --by 'Dana Whitfield'"), "for the person named as decider"},
		{"deciding with -C", bash("accord -C /repo decide 0004 b"), "for the person named as decider"},
		{"deleting the lock", bash("rm -f accord/accord.lock && accord sync"), "writes to accord.lock"},
		{"overwriting the snapshot", bash("jq '.entities' db.json > accord/current/model.json"), "writes to accord.lock"},
		{"rewriting the policy", bash("sed -i '' 's/decide/notify/' accord/accord.json"), "writes to accord.lock"},
	}
	for _, c := range blocked {
		out, code := s.hook(c.payload)
		if code != 2 {
			t.Errorf("%s: exit %d, want 2 (blocked)\n%s", c.name, code, out)
		}
		want(t, out, "BLOCKED", c.say)
	}
	allowed := []struct{ name, payload string }{
		{"an open decision", edit("accord/decisions/0004-extend-a-loan.md", "One extension of ten days")},
		{"a notice", edit("accord/decisions/0003-describe-tool-condition.md", "clearer words")},
		{"a page", edit("accord/docs/late-returns.md", "new text")},
		{"a file elsewhere", edit("db/schema.json", "{}")},
		{"reading the lock", bash("cat accord/accord.lock | head")},
		{"restoring from git", bash("git checkout -- accord/decisions/0002-late-returns.md")},
		{"the commands an agent runs", bash("accord snapshot && accord sync && accord check")},
		{"mentioning decide", bash("accord status | grep decide")},
		{"not a hook at all", "not json"},
	}
	for _, c := range allowed {
		if out, code := s.hook(c.payload); code != 0 {
			t.Errorf("%s: exit %d, want 0 (allowed)\n%s", c.name, code, out)
		}
	}
}

func TestTheStopHookSendsTheAgentBackOnce(t *testing.T) {
	s := newSandbox(t)
	if out, code := s.hook(`{"hook_event_name":"Stop","stop_hook_active":false}`); code != 0 {
		t.Fatalf("a clean repository blocked the stop:\n%s", out)
	}
	s.schema(func(dm *model.DataModel) {
		e := entity(dm, "lending.member")
		e.Fields = append(e.Fields, model.Field{Name: "phone", Type: "text"})
	})
	out, code := s.hook(`{"hook_event_name":"Stop","stop_hook_active":false}`)
	if code != 2 {
		t.Fatalf("exit %d, want 2\n%s", code, out)
	}
	want(t, out, "`accord check` fails", "unaccounted-change", "fix:", "say so plainly in your final message")
	if out, code := s.hook(`{"hook_event_name":"Stop","stop_hook_active":true}`); code != 0 {
		t.Fatalf("the second stop was blocked too:\n%s", out)
	}
}

func TestInitSetsARepositoryUp(t *testing.T) {
	dir := t.TempDir()
	s := &sandbox{t: t, dir: dir}
	s.write("charts/order-1.0.scxml", `<scxml xmlns="http://www.w3.org/2005/07/scxml" name="order" initial="new"><state id="new"><transition event="order.pay" target="paid"/></state><final id="paid"/></scxml>`)
	s.write("docs/api/openapi.json", `{"openapi":"3.0.0","info":{"title":"Orders","version":"1"},"paths":{"/orders":{"get":{"summary":"List orders","responses":{"200":{"description":"ok"}}}}}}`)
	s.write("AGENTS.md", "# Orders\n\nHouse rules.\n")
	s.write(".claude/settings.json", "{\"permissions\": {}}\n")

	if out, code := s.run("", false, "init"); code == 0 {
		t.Fatalf("init without a decider succeeded:\n%s", out)
	} else {
		want(t, out, "name at least one person who decides")
	}
	out := s.ok("init", "--project", "Orders", "--decider", "Ada Park, Sponsor", "--decider", "Lee Moss")
	want(t, out, "Created accord/accord.json", `sources.statecharts is "charts/*.scxml"`, `sources.api is "docs/api/openapi.json"`,
		"accord/AGENTS.md", "Added the accord section to AGENTS.md", ".claude/settings.json exists, so accord did not touch it", "accord hook; fi", "this is the baseline")
	if s.read(".claude/settings.json") != "{\"permissions\": {}}\n" {
		t.Error("init changed an existing .claude/settings.json")
	}
	want(t, s.read("accord/accord.json"), `"project": "Orders"`, `"name": "Ada Park"`, `"role": "Sponsor"`, `"name": "Lee Moss"`)
	want(t, s.read("AGENTS.md"), "House rules.", "<!-- accord:start -->", "accord/AGENTS.md")
	want(t, s.read("accord/CLAUDE.md"), "# accord: working in this repository")
	want(t, s.ok("check"), "accord: ok", "1 statechart", "1 endpoint")

	// Running it again brings the agent pack up to date and repeats nothing.
	s.write("accord/AGENTS.md", "stale")
	s.ok("init")
	want(t, s.read("accord/AGENTS.md"), "# accord: working in this repository")
	if n := strings.Count(s.read("AGENTS.md"), "<!-- accord:start -->"); n != 1 {
		t.Errorf("the accord section is in AGENTS.md %d times", n)
	}
	want(t, s.read("accord/accord.json"), `"name": "Ada Park"`)
	s.ok("check")
}

func TestInitWithTheStartingPoint(t *testing.T) {
	dir := t.TempDir()
	s := &sandbox{t: t, dir: dir}
	out := s.ok("init", "--decider", "Ada Park", "--adapter", "postgres")
	want(t, out, "accord/adapters/postgres.sql", "Created .claude/settings.json", "run `accord snapshot`")
	want(t, s.read("accord/adapters/postgres.sql"), "jsonb_build_object", "pg_attribute")
	want(t, s.read(".claude/settings.json"), `"ACCORD_AGENT": "1"`, "accord hook; fi")
	var settings map[string]any
	if err := json.Unmarshal([]byte(s.read(".claude/settings.json")), &settings); err != nil {
		t.Errorf(".claude/settings.json is not valid JSON: %v", err)
	}
	want(t, s.read("AGENTS.md"), "<!-- accord:start -->")
	// Until the snapshot has run there is nothing to check against, and check says so.
	want(t, s.fails("check"), "the data model snapshot does not exist", "accord snapshot")
	want(t, s.ok("adapter", "postgres"), "jsonb_build_object")
}

func TestBuildWritesASiteThatStandsAlone(t *testing.T) {
	s := newSandbox(t)
	want(t, s.ok("build", "--out", "out"), "Wrote 4 files for Toolshed", "out/index.html")
	script := s.read("out/data.js")
	if !strings.HasPrefix(script, "window.ACCORD_DATA = ") {
		t.Fatalf("data.js does not start as expected: %.40s", script)
	}
	var data struct {
		Project   struct{ Name string }
		Mode      string
		Decisions []struct {
			ID, Phase string
			Landed    int
		}
		Model struct {
			Entities []struct {
				Name   string
				Fields []struct {
					Name    string
					Ghost   bool
					Pending []struct{ Decision, Phase string }
				}
			}
			Layout struct {
				W, H  float64
				Nodes map[string]struct{ X, Y, W, H float64 }
			}
		}
		Charts []struct {
			Name        string
			Transitions []struct {
				Ref   string
				Ghost bool
				Paths []string
			}
		}
		Elements map[string]struct {
			Decisions []string
			Docs      []string
		}
	}
	body := strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(script, "window.ACCORD_DATA = ")), ";")
	if err := json.Unmarshal([]byte(body), &data); err != nil {
		t.Fatalf("data.js is not JSON: %v", err)
	}
	if data.Project.Name != "Toolshed" || data.Mode != "static" || len(data.Decisions) != 6 {
		t.Errorf("unexpected data: %+v", data.Project)
	}
	// The planned late fee and the drafted extension are on the loan table, and marked as not there yet.
	found := map[string]string{}
	for _, e := range data.Model.Entities {
		if e.Name != "lending.loan" {
			continue
		}
		for _, f := range e.Fields {
			if f.Ghost && len(f.Pending) > 0 {
				found[f.Name] = f.Pending[0].Phase + " " + f.Pending[0].Decision
			}
		}
	}
	if found["late_fee"] != "planned 0002" || found["extended_until"] != "drafted 0004" || found["extensions"] != "drafted 0004" {
		t.Errorf("pending columns on lending.loan: %v", found)
	}
	if box := data.Model.Layout.Nodes["entity:lending.loan"]; box.W <= 0 || box.H <= 0 || data.Model.Layout.W <= 0 {
		t.Errorf("the data model has no layout: %+v", data.Model.Layout)
	}
	// The drafted transition is drawn.
	drawn := false
	for _, tr := range data.Charts[0].Transitions {
		if tr.Ref == "transition:loan/out/loan.extend/out" && tr.Ghost && len(tr.Paths) == 1 {
			drawn = true
		}
	}
	if !drawn {
		t.Error("the drafted transition out → out is not in the chart")
	}
	if e := data.Elements["field:lending.loan.due_on"]; len(e.Decisions) == 0 {
		t.Error("field:lending.loan.due_on lists no decisions")
	}
	if e := data.Elements["state:loan/overdue"]; len(e.Docs) < 2 {
		t.Errorf("state:loan/overdue is described by %v", e.Docs)
	}

	s.ok("build", "--out", "one", "--single")
	page := s.read("one/index.html")
	want(t, page, "<title>Toolshed: accord</title>", "window.ACCORD_DATA = ", "<style>")
	wantNot(t, page, `src="app.js"`, `href="style.css"`, `src="data.js"`)
	if _, err := os.Stat(filepath.Join(s.dir, "one/app.js")); err == nil {
		t.Error("the single-file build wrote more than one file")
	}
}

// git runs git in the sandbox with nobody's personal configuration.
func (s *sandbox) git(author string, args ...string) string {
	s.t.Helper()
	name, email, _ := strings.Cut(author, " <")
	email = strings.TrimSuffix(email, ">")
	full := append([]string{"-C", s.dir, "-c", "user.name=" + name, "-c", "user.email=" + email, "-c", "commit.gpgsign=false", "-c", "init.defaultBranch=main"}, args...)
	cmd := exec.Command("git", full...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull, "GIT_AUTHOR_DATE=2026-11-30T12:00:00Z", "GIT_COMMITTER_DATE=2026-11-30T12:00:00Z")
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func (s *sandbox) commit(author, message string) {
	s.t.Helper()
	s.git(author, "add", "-A")
	s.git(author, "commit", "-q", "-m", message)
}

const (
	dana  = "Dana Whitfield <dana@toolshed.example>"
	agent = "Coding Agent <agent@toolshed.example>"
)

func repo(t *testing.T) *sandbox {
	s := newSandbox(t)
	s.git(agent, "init", "-q", "-b", "main")
	s.commit(agent, "chore(repo): start")
	s.git(agent, "checkout", "-q", "-b", "work")
	return s
}

func TestBaseCheckPassesOnAnHonestBranch(t *testing.T) {
	s := repo(t)
	want(t, s.ok("check", "--base", "main"), "accord: ok")
	if out, code := s.run("", false, "check", "--base", "nowhere"); code != 2 {
		t.Errorf("an unknown base: exit %d\n%s", code, out)
	} else {
		want(t, out, "is not a commit in this repository")
	}
}

func TestBaseCheckSeesWhoDecided(t *testing.T) {
	s := repo(t)
	// An agent writes the outcome by hand and syncs. Every file agrees with every other.
	s.edit("accord/decisions/0004-extend-a-loan.md", "status: open", "status: decided")
	s.edit("accord/decisions/0004-extend-a-loan.md", "recommended: b\n---", "recommended: b\ndecided: b\ndecided_by: Dana Whitfield\ndecided_on: 2026-11-30\n---")
	s.ok("sync")
	s.ok("check") // without history, nothing shows
	want(t, s.ok("check", "--base", "main"), "decided-by (warning)", "decided in the working tree and not committed yet")
	s.commit(agent, "feat(lending): extend a loan")
	out := s.fails("check", "--base", "main")
	want(t, out, "accord/decisions/0004-extend-a-loan.md: decided-by", "names Dana Whitfield as the one who decided, but the commit that decided it is by Coding Agent <agent@toolshed.example>")

	// The same decision, decided by Dana in her own commit, passes.
	s2 := repo(t)
	s2.decide("0004", "b")
	s2.commit(dana, "docs(accord): decide 0004")
	want(t, s2.ok("check", "--base", "main"), "accord: ok")
	// What the agent builds on top of it is fine too.
	s2.schema(func(dm *model.DataModel) {
		e := entity(dm, "lending.loan")
		e.Fields = append(e.Fields, model.Field{Name: "extended_until", Type: "date", Nullable: true, Description: "The new due date when the member has extended the loan. Empty when they have not."})
	})
	s2.ok("sync")
	s2.ok("confirm", "chart:loan", "entity:api.loans")
	s2.commit(agent, "feat(lending): the extension date")
	want(t, s2.ok("check", "--base", "main"), "accord: ok")
}

func TestBaseCheckSeesARewrittenRecord(t *testing.T) {
	s := repo(t)
	// The decided text is changed and the lock is made to agree: without history it looks consistent.
	s.edit("accord/decisions/0002-late-returns.md", "10 kr. a day and a cap of 100 kr.", "5 kr. a day and no cap.")
	sum := sha256.Sum256([]byte(s.read("accord/decisions/0002-late-returns.md")))
	lock := s.read("accord/accord.lock")
	start := strings.Index(lock, `"0002": "sha256:`)
	if start < 0 {
		t.Fatal("the lock has no hash for 0002")
	}
	start += len(`"0002": "sha256:`)
	end := start + strings.Index(lock[start:], `"`)
	s.write("accord/accord.lock", lock[:start]+hex.EncodeToString(sum[:])+lock[end:])
	s.ok("check")
	out := s.fails("check", "--base", "main")
	want(t, out, "decided-changed", "decision 0002 is decided on main and was changed here", "git checkout main -- accord/decisions/0002-late-returns.md")

	// A notice on the main branch is part of the record as well.
	s2 := repo(t)
	if err := os.Remove(filepath.Join(s2.dir, "accord/decisions/0003-describe-tool-condition.md")); err != nil {
		t.Fatal(err)
	}
	s2.ok("sync")
	want(t, s2.fails("check", "--base", "main"), "decision 0003 is noted on main and is gone here")
}

func TestBaseCheckDoesNotTrustTheBranchLock(t *testing.T) {
	s := repo(t)
	// A column appears, and the lock is thrown away and rebuilt so that it counts as the baseline.
	s.schema(func(dm *model.DataModel) {
		e := entity(dm, "lending.member")
		e.Fields = append(e.Fields, model.Field{Name: "phone", Type: "text"})
	})
	if err := os.Remove(filepath.Join(s.dir, "accord/accord.lock")); err != nil {
		t.Fatal(err)
	}
	s.ok("sync")
	s.ok("check")
	want(t, s.fails("check", "--base", "main"), "field:lending.member.phone: unaccounted-change", "needs a decision by a person")
}

func TestBaseCheckPointsOutAChangedConfig(t *testing.T) {
	s := repo(t)
	s.edit("accord/accord.json", `"field.change.default": "notify"`, `"field.change.default": "notify", "field.add": "notify"`)
	want(t, s.ok("check", "--base", "main"), "accord/accord.json: config (warning)", "A person reviews this change")
}

func TestRemovingSomethingIsFollowedThrough(t *testing.T) {
	s := newSandbox(t)
	s.write("accord/decisions/0007-drop-the-catalogue-view.md", `---
title: Should the old catalogue view go?
class: decide
status: open
raised: 2026-11-30
raised_by: agent
decider: Marcus Lindqvist
affects:
  - entity:api.tools
recommended: a
---

## Question

The member app reads the catalogue from the search service now. Should the old catalogue view be removed?

## Options

### a: Remove it

One thing less to keep in step with the tools table.

`+"```accord"+`
remove entity:api.tools
`+"```"+`

### b: Keep it

The desk app still has a screen that reads it.

## Recommendation

Option a.
`)
	s.ok("sync")
	s.ok("check")
	out, code := s.person("0007\n", "decide", "0007", "a", "--by", "Marcus Lindqvist")
	if code != 0 {
		t.Fatalf("decide: %d\n%s", code, out)
	}
	// The other open question about the same view now has to face this decision.
	want(t, s.fails("check"), "accord/decisions/0005-retired-tools-in-the-catalogue.md", "prior-decision", "which decision 0007")

	// The view goes. One remove accounts for the view and its four fields.
	s.schema(func(dm *model.DataModel) {
		var keep []model.Entity
		for _, e := range dm.Entities {
			if e.Name != "api.tools" {
				keep = append(keep, e)
			}
		}
		dm.Entities = keep
	})
	want(t, s.ok("sync"), "5 changes to the system to record", "1 change that has landed")
	out = s.fails("check")
	wantNot(t, out, "unaccounted-change")
	// The endpoint that served the view has to be looked at, and so does the open decision about the view.
	want(t, out, "endpoint:GET /tools depends on something that changed: entity:api.tools was removed (the endpoint serves the view)")
	want(t, out, "accord/decisions/0005-retired-tools-in-the-catalogue.md", "affects names entity:api.tools, which does not exist", "`add field:api.tools.retired`: entity:api.tools does not exist")
	want(t, out, "accord/accord.json: unknown-reference (warning): link 3 names entity:api.tools")

	// The staleness survives a sync: only looking at it clears it.
	s.ok("sync")
	want(t, s.fails("check"), "endpoint:GET /tools depends on something that changed")
	s.ok("confirm", "endpoint:GET", "/tools")
	s.ok("withdraw", "0005", "--reason", "The view the question was about has been removed.")
	want(t, s.ok("check"), "accord: ok")
	want(t, s.ok("status"), "check: ok")
}

func TestRulesAreListed(t *testing.T) {
	s := newSandbox(t)
	out := s.ok("rules")
	for _, name := range []string{"config", "source", "hand-edited", "format", "duplicate-id", "unknown-reference", "incomplete-decision", "decided-state", "decided-changed", "prior-decision", "needs-decision", "impossible-change", "unaccounted-change", "differs-from-decision", "notice-not-made", "stale", "lock-outdated", "decided-by", "work-format", "ready-without-decider", "ready-changed"} {
		want(t, out, "\n"+name+"\n")
	}
}

func TestTheConfigIsChecked(t *testing.T) {
	s := newSandbox(t)
	s.edit("accord/accord.json", `"field.change.default": "notify"`, `"field.rename": "notify", "field.add": "sometimes"`)
	out := s.fails("check")
	want(t, out, `accord/accord.json: config: policy key "field.rename" is not understood`, `policy "field.add" is "sometimes"`, "autonomous, notify and decide")

	s2 := newSandbox(t)
	s2.edit("accord/accord.json", `"statecharts": ["statecharts/*.scxml"]`, `"statecharts": ["charts/*.scxml"]`)
	want(t, s2.fails("check"), `source: sources.statecharts: "charts/*.scxml" matches no files`)

	s3 := newSandbox(t)
	s3.edit("accord/accord.json", `"project": "Toolshed",`, `"project": "Toolshed", "owner": "nobody",`)
	out, code := s3.run("", false, "check")
	if code != 2 {
		t.Errorf("an unknown key in the config: exit %d\n%s", code, out)
	}
	want(t, out, "accord/accord.json", `unknown field "owner"`)

	s4 := newSandbox(t)
	s4.edit("api/openapi.json", `"openapi": "3.0.3",`, `"openapi": "3.0.3"`)
	want(t, s4.fails("check"), "api/openapi.json: source: the API document is not valid JSON")
}

func TestTwoDecisionsCannotShareANumber(t *testing.T) {
	s := newSandbox(t)
	s.write("accord/decisions/0005-another-question.md", s.read("accord/decisions/0005-retired-tools-in-the-catalogue.md"))
	want(t, s.fails("check"), "duplicate-id", "has the same number as", "Give the newer of the two the next free number")
	s.write("accord/decisions/extend.md", "x")
	want(t, s.fails("check"), "accord/decisions/extend.md: format: the file name is not a decision name")
}

// ---------- work items ----------

const (
	workDone    = "accord/work/0001-approval-for-expensive-tools.md"
	workBlocked = "accord/work/0002-members-extend-a-loan.md"
	workDraft   = "accord/work/0003-show-the-late-fee.md"
	lockFile    = "accord/accord.lock"
)

// fillDraft replaces the template text in the example's draft, so that a person can make it ready.
func (s *sandbox) fillDraft() {
	s.t.Helper()
	s.edit(workDraft, "- [ ] TODO: What a person checks: where the fee shows, and what it says when there is none.", "- [ ] A member sees the fee next to the loan, and nothing when there is none.")
	s.edit(workDraft, "TODO: Paying the fee in the app, probably.", "Paying the fee in the app.")
}

func TestTheWorkQueue(t *testing.T) {
	s := newSandbox(t)
	s.agent = true

	// The one ready item waits for an open decision, so there is nothing to build.
	out := s.ok("work", "next")
	want(t, out, "Nothing is ready to build.", "0002 Members extend a loan from the app is ready and waits for decision 0004 (open, for Dana Whitfield)", "0003 Show the late fee to the member is a draft")
	if got := strings.TrimSpace(s.ok("work", "next", "--json")); got != "{}" {
		t.Errorf("work next --json with nothing ready: %s", got)
	}
	want(t, s.ok("work"), "Ready\n  0002  Members extend a loan from the app\n        blocked: waits for decision 0004 (open, for Dana Whitfield)", "Done\n  0001  Approval for the expensive tools", "Draft\n  0003")
	want(t, s.fails("work", "start", "0002"), "work item 0002 waits for decision 0004")
	want(t, s.ok("status"), "Work\n  1 draft, 1 ready, 1 done\n  0002  Members extend a loan from the app\n        blocked: waits for decision 0004", "Work waiting for a person\n  0003  Show the late fee to the member\n        a draft: a person makes it ready with `accord ready 0003`")

	// Dana decides. The item is free, and next gives all an agent needs in one go.
	s.decide("0004", "b")
	var next struct {
		ID, Status, DoneWhen string
		Blocked              bool
		Needs                []struct{ ID, Status string }
		Touches              []struct {
			Ref     string
			Exists  bool
			Pending []string
		}
	}
	if err := json.Unmarshal([]byte(s.ok("work", "next", "--json")), &next); err != nil {
		t.Fatal(err)
	}
	if next.ID != "0002" || next.Blocked || len(next.Needs) != 1 || next.Needs[0].Status != "decided" || !strings.Contains(next.DoneWhen, "- [ ] The late fee counts from the extended date.") {
		t.Errorf("work next --json: %+v", next)
	}
	planned := false
	for _, c := range next.Touches {
		if c.Ref == "field:lending.loan.extended_until" && !c.Exists && len(c.Pending) == 1 && strings.Contains(c.Pending[0], "decision 0004 (planned)") {
			planned = true
		}
	}
	if !planned {
		t.Errorf("work next --json does not say the new field is planned: %+v", next.Touches)
	}

	// The agent starts it, and next keeps giving it until it is handed back.
	want(t, s.ok("work", "start", "0002"), "Started 0002")
	want(t, s.read(workBlocked), "status: doing", "- 2026-11-26 Ready, by Dana Whitfield.\n- ")
	want(t, s.ok("work", "next"), "Being built: 0002 Members extend a loan from the app", "Finish it first")
	s.edit(workBlocked, "- [ ] The late fee counts", "- [x] The late fee counts")
	s.ok("check")
	s.ok("work", "review", "0002")
	want(t, s.ok("status"), "Work waiting for a person\n  0002  Members extend a loan from the app\n        in review: a person accepts it with `accord work done 0002`")
	var status struct {
		Work struct {
			Counts map[string]int
			Review []struct{ ID string }
		}
	}
	if err := json.Unmarshal([]byte(s.ok("status", "--json")), &status); err != nil {
		t.Fatal(err)
	}
	if status.Work.Counts["review"] != 1 || status.Work.Counts["done"] != 1 || len(status.Work.Review) != 1 || status.Work.Review[0].ID != "0002" {
		t.Errorf("status --json: %+v", status.Work)
	}

	// The agent does not accept its own work, or drop it.
	want(t, s.fails("work", "done", "0002"), "a person's to do", "CLAUDECODE is set")
	want(t, s.fails("work", "drop", "0002", "--reason", "too hard"), "a person's to do")
	want(t, s.read(workBlocked), "status: review")

	// Dana does.
	out, code := s.person("", "work", "done", "0002", "--by", "Dana Whitfield")
	if code != 0 {
		t.Fatalf("done: exit %d\n%s", code, out)
	}
	want(t, out, "is done", "commit them")
	want(t, s.read(workBlocked), "status: done", "Done, by Dana Whitfield.")
	want(t, s.read(lockFile), `"0002": {"ready":"sha256:`, `"needs":["0004"],"closed":"done"}`)
	want(t, s.ok("check"), "accord: ok", "3 work items (0 ready)")
	if got := strings.TrimSpace(s.ok("work", "next", "--json")); got != "{}" {
		t.Errorf("work next --json after the last item: %s", got)
	}
}

func TestOnlyAPersonMakesWorkReady(t *testing.T) {
	s := newSandbox(t)
	s.agent = true
	want(t, s.fails("ready", "0003", "--by", "Dana Whitfield"), "a person's to do", "CLAUDECODE is set")
	s.agent = false
	want(t, s.fails("ready", "0003", "--by", "Dana Whitfield"), "needs a person at a terminal")

	// A person cannot make a half-written item ready, and the refusal writes nothing.
	file, lock := s.read(workDraft), s.read(lockFile)
	out, code := s.person("", "ready", "0003", "--by", "Dana Whitfield")
	if code == 0 {
		t.Fatalf("a draft with template text was made ready:\n%s", out)
	}
	want(t, out, "would not pass the rules", "the template text is still there")
	if s.read(workDraft) != file || s.read(lockFile) != lock {
		t.Error("a refused `accord ready` changed the files")
	}

	s.fillDraft()
	for _, c := range []struct{ args, say []string }{
		{[]string{"--by", "Sam Okafor"}, []string{`"Sam Okafor" is not one of the project's deciders`}},
		{nil, []string{"say who you are with --by", "Dana Whitfield, Marcus Lindqvist"}},
	} {
		out, code := s.person("", append([]string{"ready", "0003"}, c.args...)...)
		if code == 0 {
			t.Errorf("ready %v: exit 0\n%s", c.args, out)
		}
		want(t, out, c.say...)
	}
	out, code = s.person("", "ready", "0003", "--by", "Marcus Lindqvist")
	if code != 0 {
		t.Fatalf("ready: exit %d\n%s", code, out)
	}
	want(t, out, "Ready: 0003 Show the late fee to the member, by Marcus Lindqvist.")
	want(t, s.read(workDraft), "status: ready", "ready_by: Marcus Lindqvist", "ready_on: ", "Ready, by Marcus Lindqvist.")
	want(t, s.read(lockFile), `"0003": {"ready":"sha256:`, `"needs":["0002"]}`)
	s.ok("check")
	// 0002 waits for 0004. 0003 needs 0002, which is decided: it is next.
	want(t, s.ok("work", "next"), "Next: 0003 Show the late fee to the member")
}

func TestAReadyStatusNeedsAPerson(t *testing.T) {
	s := newSandbox(t)
	s.fillDraft()
	s.edit(workDraft, "status: draft", "status: ready")
	want(t, s.fails("check"), "accord/work/0003-show-the-late-fee.md:3: ready-without-decider", "does not say which person made it ready", "accord ready 0003")

	// Writing who and when by hand does not do it, and a sync does not record it.
	s.edit(workDraft, "context: []\n---", "context: []\nready_by: Dana Whitfield\nready_on: 2026-11-30\n---")
	s.ok("sync")
	want(t, s.fails("check"), "ready-without-decider", "says Dana Whitfield made it ready, and accord.lock has no record of it")
	want(t, s.fails("work", "start", "0003"), "cannot move while this is wrong")

	s2 := newSandbox(t)
	s2.edit(workBlocked, "ready_by: Dana Whitfield", "ready_by: Sam Okafor")
	want(t, s2.fails("check"), "ready-without-decider", "ready_by is Sam Okafor, who is not one of the project's deciders")

	// Done and dropped are a person's as well.
	s3 := newSandbox(t)
	s3.edit(workBlocked, "status: ready", "status: done")
	want(t, s3.fails("check"), "ready-without-decider", "work item 0002 is done, and accord.lock has no record that a person closed it", "accord work done 0002")
	s4 := newSandbox(t)
	s4.edit(workDraft, "status: draft", "status: dropped")
	want(t, s4.fails("check"), "work item 0003 is dropped, and accord.lock has no record that a person closed it", "accord work drop 0003")
	out, code := s4.person("", "work", "drop", "0002", "--by", "Marcus Lindqvist")
	if code == 0 {
		t.Errorf("dropped without a reason:\n%s", out)
	}
}

func TestWhatAPersonAgreedToStays(t *testing.T) {
	s := newSandbox(t)
	// Ticking a box, writing in the log and adding a needed decision change nothing agreed.
	s.edit(workBlocked, "- [ ] The late fee counts", "- [x] The late fee counts")
	s.edit(workBlocked, "- 2026-11-26 Ready, by Dana Whitfield.", "- 2026-11-26 Ready, by Dana Whitfield.\n- 2026-11-30 Whether retired tools can be extended is open: raised 0005.")
	s.edit(workBlocked, "needs: [decision:0004]", "needs: [decision:0004, decision:0005]")
	s.ok("check")
	want(t, s.ok("work", "show", "0002"), "Blocked: waits for decision 0004 (open, for Dana Whitfield) and decision 0005 (open, for Marcus Lindqvist)", "decision 0005 Should retired tools stay in the catalogue?: open, for Marcus Lindqvist")

	// The goal is not the agent's to change.
	s.edit(workBlocked, "a little longer", "as long as they like")
	want(t, s.fails("check"), "ready-changed", "the goal, done when or out of scope of work item 0002 changed after Dana Whitfield made it ready", "accord ready 0002")
	// Unless the person agrees to it again.
	if out, code := s.person("", "ready", "0002", "--by", "Dana Whitfield"); code != 0 {
		t.Fatalf("ready again: exit %d\n%s", code, out)
	}
	want(t, s.read(workBlocked), "status: ready")
	s.ok("check")

	// Taking a needed decision away is a change too.
	s.edit(workBlocked, "needs: [decision:0004, decision:0005]", "needs: [decision:0005]")
	want(t, s.fails("check"), "ready-changed", "needs no longer names decision 0004, which it named when Dana Whitfield made it ready")

	// A closed item is not opened by hand, and is never deleted.
	s2 := newSandbox(t)
	s2.edit(workDone, "status: done", "status: doing")
	want(t, s2.fails("check"), "ready-changed", "work item 0001 was closed as done by a person, and its status is now doing", "accord ready 0001")
	if err := os.Remove(filepath.Join(s2.dir, workBlocked)); err != nil {
		t.Fatal(err)
	}
	want(t, s2.fails("check"), "work item 0002 was made ready or closed by a person, and its file is gone")
}

func TestWorkItemFormat(t *testing.T) {
	cases := []struct {
		name, file, old, new string
		want                 []string
	}{
		{"unknown key", workDraft, "context: []\n---", "context: []\npriority: high\n---", []string{"0003-show-the-late-fee.md:7: work-format", `unknown key "priority"`}},
		{"bad status", workDraft, "status: draft", "status: blocked", []string{`status is "blocked"`, "draft, ready, doing, review, done or dropped"}},
		{"a section missing", workDraft, "## Out of scope", "## Notes", []string{`unknown section "Notes"`, `the section "Out of scope" is missing`}},
		{"a decision that is not there", workDraft, "needs: [decision:0002]", "needs: [decision:0042]", []string{"unknown-reference", "needs names decision 0042, which does not exist"}},
		{"covers what nothing plans", workDraft, "covers: [field:lending.loan.late_fee]", "covers: [field:lending.loan.colour]", []string{"unknown-reference", "covers names field:lending.loan.colour, which does not exist and no decision plans"}},
		{"covers a decision", workDraft, "covers: [field:lending.loan.late_fee]", "covers: [decision:0002]", []string{"work-format", "under needs, not under covers"}},
		{"context that is not there", workDraft, "context: []", "context: [docs/brief.md#markets]", []string{"unknown-reference", "context names docs/brief.md, which does not exist"}},
		{"context outside the repository", workDraft, "context: []", "context: [../secret.md]", []string{"work-format", "is not a path in the repository"}},
		{"ready without a checklist", workBlocked, "- [ ] A member can extend", "A member can extend", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newSandbox(t)
			if c.want == nil { // every box taken out
				s.write(c.file, strings.ReplaceAll(s.read(c.file), "- [ ] ", ""))
				want(t, s.fails("check"), "work-format", "the item has no checklist under ## Done when")
				return
			}
			s.edit(c.file, c.old, c.new)
			want(t, s.fails("check"), c.want...)
		})
	}

	// A done item is history: what it touched may have gone since.
	s := newSandbox(t)
	s.edit(workDone, "  - endpoint:POST /rpc/approve_loan", "  - endpoint:POST /rpc/approve_everything")
	s.ok("check")

	s.write("accord/work/0003-another.md", s.read(workDraft))
	want(t, s.fails("check"), "duplicate-id", "0003-show-the-late-fee.md has the same number as 0003-another.md")
	s.write("accord/work/markets.md", "x")
	want(t, s.fails("check"), "accord/work/markets.md: work-format: the file name is not a work item name")
}

func TestWorkNewWritesASkeleton(t *testing.T) {
	s := newSandbox(t)
	s.agent = true
	out := s.ok("work", "new", "Markets", "and", "their", "languages")
	file := "accord/work/0004-markets-and-their-languages.md"
	want(t, out, "Created "+file+", a draft.", "accord ready 0004")
	want(t, s.read(file), "title: Markets and their languages\nstatus: draft\n", "## Goal", "## Done when\n\n- [ ] TODO", "## Out of scope", "## Log")
	s.ok("check") // a draft may still hold the template text
	want(t, s.ok("work"), "Draft\n  0003  Show the late fee to the member\n  0004  Markets and their languages")
	if _, code := s.run("", false, "work", "new"); code == 0 {
		t.Error("created a work item without a title")
	}
	if _, code := s.run("", false, "work", "assign", "0002"); code == 0 {
		t.Error("accepted a subcommand that does not exist")
	}
}

func TestTheHookGuardsWorkItems(t *testing.T) {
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
	ready := s.read(workBlocked)
	blocked := []struct{ name, payload, say string }{
		{"making a draft ready", edit(workDraft, "status: ready"), "writes `status: ready` into a work item"},
		{"naming who made it ready", edit(workDraft, "ready_by: Dana Whitfield"), "`ready_by: Dana Whitfield`"},
		{"changing the day", edit(workBlocked, "ready_on: 2026-11-30"), "`ready_on: 2026-11-30`"},
		{"closing it", edit(workBlocked, "status: done"), "`status: done`"},
		{"rewriting the file as dropped", write(workBlocked, strings.Replace(ready, "status: ready", "status: dropped", 1)), "`status: dropped`"},
		{"a new item that is ready", write("accord/work/0009-x.md", "---\ntitle: x\nstatus: ready\n---\n"), "`status: ready`"},
		{"ready in the shell", bash("accord ready 0003 --by 'Dana Whitfield'"), "a person's, at their own terminal"},
		{"done with -C", bash("accord -C /repo work done 0002"), "a person's"},
		{"drop after cd", bash("cd repo && accord work drop 0002 --reason gone"), "a person's"},
	}
	for _, c := range blocked {
		out, code := s.hook(c.payload)
		if code != 2 {
			t.Errorf("%s: exit %d, want 2 (blocked)\n%s", c.name, code, out)
		}
		want(t, out, "BLOCKED", c.say)
	}
	allowed := []struct{ name, payload string }{
		{"starting it", edit(workBlocked, "status: doing")},
		{"rewriting the file to add to the log", write(workBlocked, ready+"- 2026-11-30 Looked at the fee query.\n")},
		{"adding a needed decision", edit(workDraft, "needs: [decision:0002, decision:0005]")},
		{"a new draft", write("accord/work/0009-x.md", "---\ntitle: x\nstatus: draft\n---\n")},
		{"the commands an agent runs", bash("accord work next --json && accord work start 0002 && accord work review 0002")},
		{"a new item", bash(`accord work new "Markets"`)},
	}
	for _, c := range allowed {
		if out, code := s.hook(c.payload); code != 0 {
			t.Errorf("%s: exit %d, want 0 (allowed)\n%s", c.name, code, out)
		}
	}
}

func TestBaseCheckSeesWhoMadeWorkReadyOrClosedIt(t *testing.T) {
	// The agent runs `accord ready` with the guard switched off, and commits it.
	s := repo(t)
	s.fillDraft()
	if out, code := s.person("", "ready", "0003", "--by", "Dana Whitfield"); code != 0 {
		t.Fatalf("ready: exit %d\n%s", code, out)
	}
	s.ok("check")
	want(t, s.ok("check", "--base", "main"), "decided-by (warning)", "work item 0003 is made ready by Dana Whitfield in the working tree and not committed yet")
	s.commit(agent, "chore(work): 0003 is ready")
	want(t, s.fails("check", "--base", "main"), "accord/work/0003-show-the-late-fee.md: decided-by", "work item 0003 is made ready by Dana Whitfield, but the commit that did it is by Coding Agent <agent@toolshed.example>")

	// Dana's own commit passes.
	s2 := repo(t)
	s2.fillDraft()
	s2.person("", "ready", "0003", "--by", "Dana Whitfield")
	s2.commit(dana, "docs(work): 0003 is ready")
	want(t, s2.ok("check", "--base", "main"), "accord: ok")

	// Dropping is a decider's commit too: any of them.
	s2.person("", "work", "drop", "0002", "--by", "Marcus Lindqvist", "--reason", "Members asked at the desk instead.")
	s2.commit(agent, "chore(work): drop 0002")
	want(t, s2.fails("check", "--base", "main"), "work item 0002 is dropped, but the commit that did it is by Coding Agent")
	s3 := repo(t)
	s3.person("", "work", "drop", "0002", "--by", "Marcus Lindqvist", "--reason", "Members asked at the desk instead.")
	s3.commit("Marcus Lindqvist <marcus@toolshed.example>", "docs(work): drop 0002")
	want(t, s3.ok("check", "--base", "main"), "accord: ok")

	// The goal is changed and the lock made to agree: only the main branch's lock shows it.
	s4 := repo(t)
	s4.edit(workBlocked, "a little longer", "as long as they like")
	p, err := project.Load(s4.dir)
	if err != nil {
		t.Fatal(err)
	}
	w, _ := p.WorkItem("0002")
	lock := s4.read(lockFile)
	start := strings.Index(lock, `"0002": {"ready":"`) + len(`"0002": {"ready":"`)
	end := start + strings.Index(lock[start:], `"`)
	s4.write(lockFile, lock[:start]+w.Hash+lock[end:])
	s4.ok("check")
	s4.commit(agent, "feat(lending): longer loans")
	want(t, s4.fails("check", "--base", "main"), "ready-changed", "work item 0002 changed after Dana Whitfield made it ready")
}
