package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitlab.com/boozt/insights/accord/internal/markdown"
	"gitlab.com/boozt/insights/accord/internal/ref"
)

func TestFrontMatter(t *testing.T) {
	src := "---\n" +
		"title: \"Colons: and # signs\"\n" +
		"plain: a value # with a comment\n" +
		"single: 'it''s quoted'\n" +
		"# a comment line\n" +
		"empty:\n" +
		"flow: [a, \"b, c\", 'd']\n" +
		"none: []\n" +
		"block:\n" +
		"  - entity:a.b\n" +
		"  - \"endpoint:GET /x\"\n" +
		"---\n" +
		"body\n"
	lines, body, bodyLine, err := splitFrontMatter(src)
	if err != nil || body != "body\n" || bodyLine != 13 {
		t.Fatalf("split: %v %q %d", err, body, bodyLine)
	}
	fm, err := parseFrontMatter(lines)
	if err != nil {
		t.Fatal(err)
	}
	r := newReader(fm)
	if r.text("title") != "Colons: and # signs" || r.text("plain") != "a value" || r.text("single") != "it's quoted" || r.text("empty") != "" {
		t.Errorf("scalars: %+v", fm.scalars)
	}
	if got := strings.Join(r.list("flow"), "|"); got != "a|b, c|d" {
		t.Errorf("flow list: %q", got)
	}
	if got := strings.Join(r.list("block"), "|"); got != "entity:a.b|endpoint:GET /x" {
		t.Errorf("block list: %q", got)
	}
	if len(r.list("none")) != 0 || r.line("block") != 9 {
		t.Errorf("none or line: %v %d", r.list("none"), r.line("block"))
	}
	if errs := r.done("x"); len(errs) != 0 {
		t.Errorf("unexpected: %v", errs)
	}
	if errs := newReader(fm).done("title"); len(errs) != 7 {
		t.Errorf("unknown keys: %d", len(errs))
	}

	bad := map[string]string{
		"title: x\n":               "must start with a front matter block",
		"---\ntitle: x\n":          "not closed",
		"---\ntitle x\n---\n":      "expected `key: value`",
		"---\ntitle:x\n---\n":      "space after the colon",
		"---\na: 1\na: 2\n---\n":   "set twice",
		"---\na:\n  b: 1\n---\n":   "nested values are not supported",
		"---\na: |\n  text\n---\n": "only plain values and lists",
		"---\na: {b: 1}\n---\n":    "only plain values and lists",
		"---\n- x\n---\n":          "must follow a `key:` line",
		"---\na: \"open\n---\n":    "not closed",
		"---\na: [x, [y]]\n---\n":  "nested lists",
		"---\na: [x, y\n---\n":     "not closed on its line",
		"---\nTitle: x\n---\n":     "expected `key: value`",
	}
	for src, want := range bad {
		lines, _, _, err := splitFrontMatter(src)
		if err == nil {
			_, err = parseFrontMatter(lines)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want an error with %q", src, err, want)
		}
	}
	// A scalar where a list belongs, and the reverse, are reported with a way out.
	lines, _, _, _ = splitFrontMatter("---\naffects: entity:a.b\ntitle:\n  - x\n---\n")
	fm, _ = parseFrontMatter(lines)
	r = newReader(fm)
	r.list("affects")
	r.text("title")
	if errs := r.done(""); len(errs) != 2 || !strings.Contains(errs[0].msg, "affects: [entity:a.b]") {
		t.Errorf("type errors: %v", errs)
	}
}

func TestChangeNotation(t *testing.T) {
	ops, errs := parseChanges(`
# a comment
add field:lending.loan.extended_until
  type: date
  nullable: yes
  description:   The new   due date.
change endpoint:GET /tools
  summary: Browse
  description:
remove transition:loan/out/loan.return/returned
`, 10)
	if len(errs) != 0 || len(ops) != 3 {
		t.Fatalf("%v %+v", errs, ops)
	}
	if ops[0].Kind != Add || ops[0].Ref != "field:lending.loan.extended_until" || ops[0].Line != 12 || ops[0].To["nullable"] != "true" || ops[0].To["description"] != "The new due date." {
		t.Errorf("add: %+v", ops[0])
	}
	if v, ok := ops[1].To["description"]; !ok || v != "" || ops[1].Ref != ref.Ref("endpoint:GET /tools") {
		t.Errorf("change keeps an emptied attribute: %+v", ops[1])
	}
	if ops[0].Key() != "add field:lending.loan.extended_until" || ops[2].Kind != Remove {
		t.Errorf("keys: %+v", ops)
	}
	bad := map[string]string{
		"rename field:a.b.c":                       "starts with add, change or remove",
		"add table:a.b":                            "unknown kind",
		"add doc:guide":                            "cannot be changed here",
		"add field:a.b.c":                          "needs a type",
		"change field:a.b.c":                       "says nothing",
		"remove field:a.b.c\n  type: text":         "takes no attributes",
		"add field:a.b.c\n  type: text\n  size: 4": `no attribute "size"`,
		"  type: text":                             "must follow an add or change line",
		"add field:a.b.c\n  type text":             "expected `attribute: value`",
		"add field:a.b.c\n  type: a\n  type: b":    "set twice",
		"add state:c/a\nremove state:c/a":          "already changed on line 1",
	}
	for src, want := range bad {
		_, errs := parseChanges(src, 1)
		found := false
		for _, e := range errs {
			if strings.Contains(e.msg, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%q: %v, want an error with %q", src, errs, want)
		}
	}
}

func TestPolicy(t *testing.T) {
	c := &Config{}
	cases := map[[2]string]string{
		{"field", "add"}:                 ClassDecide,
		{"field", "remove"}:              ClassDecide,
		{"field", "change.type"}:         ClassDecide,
		{"field", "change.description"}:  ClassNotify,
		{"state", "change.description"}:  ClassNotify,
		{"endpoint", "change.summary"}:   ClassNotify,
		{"endpoint", "change.responses"}: ClassDecide,
	}
	for k, want := range cases {
		if got := c.Class(ref.Kind(k[0]), k[1]); got != want {
			t.Errorf("default %s.%s = %s, want %s", k[0], k[1], got, want)
		}
	}
	c.Policy = map[string]string{"field.add": ClassNotify, "endpoint.change": ClassAutonomous, "state": ClassNotify, "*.remove": ClassDecide, "default": ClassNotify}
	cases = map[[2]string]string{
		{"field", "add"}:                 ClassNotify,     // exact
		{"endpoint", "change.responses"}: ClassAutonomous, // kind.change
		{"endpoint", "change.summary"}:   ClassAutonomous, // the project's kind.change wins over a built-in exact rule
		{"state", "add"}:                 ClassNotify,     // kind
		{"state", "remove"}:              ClassDecide,     // *.remove before the kind
		{"entity", "add"}:                ClassNotify,     // default
		{"entity", "change.description"}: ClassNotify,
	}
	for k, want := range cases {
		if got := c.Class(ref.Kind(k[0]), k[1]); got != want {
			t.Errorf("%s.%s = %s, want %s", k[0], k[1], got, want)
		}
	}
	op := Op{Kind: Change, Ref: "field:a.b.c", To: map[string]string{"description": "x", "type": "text"}}
	if got := (&Config{}).OpClass(op); got != ClassDecide {
		t.Errorf("the strictest attribute decides: %s", got)
	}
	for _, key := range []string{"default", "field.add", "*.change.description", "endpoint.change", "state"} {
		if !policyKey.MatchString(key) {
			t.Errorf("%q should be a policy key", key)
		}
	}
	for _, key := range []string{"table.add", "field.rename", "field.change.", "Field.add", ""} {
		if policyKey.MatchString(key) {
			t.Errorf("%q should not be a policy key", key)
		}
	}
}

func TestLockRoundTrip(t *testing.T) {
	l := newLock()
	l.Elements["field:a.b.c"] = map[string]string{"type": "text", "description": `with "quotes" & <angles>`}
	l.Elements["entity:a.b"] = map[string]string{}
	l.Decided["0002"] = "sha256:ab"
	l.Landed["0002"] = []string{"add field:a.b.c"}
	l.Landed["0003"] = nil
	l.Confirmed["doc:guide"] = map[string]string{"entity:a.b": "123", "decision:0002": "decided b"}
	data := l.Encode()
	back, err := parseLock(data)
	if err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	if !back.Equal(l) {
		t.Errorf("round trip changed the lock:\n%s", data)
	}
	if string(back.normal().Encode()) != string(l.normal().Encode()) {
		t.Error("encoding is not stable")
	}
	// One element per line, so that two branches merge.
	if !strings.Contains(string(data), "\n    \"entity:a.b\": {},\n    \"field:a.b.c\": {") {
		t.Errorf("layout:\n%s", data)
	}
	if strings.Contains(string(data), "\\"+"u003c") {
		t.Error("the lock escapes characters it need not")
	}
	empty, err := parseLock(newLock().Encode())
	if err != nil || !empty.Equal(newLock()) {
		t.Errorf("an empty lock: %v", err)
	}
}

func TestWriteOutcome(t *testing.T) {
	src := "---\ntitle: T\nstatus: open\nrecommended: a\n---\n\n## Question\n\nQ?\n\n## Outcome\n\n## Notes\n\nN.\n"
	out, err := writeOutcome(src, "b", "Dana: the lead", "2026-12-01", "Because.")
	if err != nil {
		t.Fatal(err)
	}
	want := "---\ntitle: T\nstatus: decided\nrecommended: a\ndecided: b\ndecided_by: \"Dana: the lead\"\ndecided_on: 2026-12-01\n---\n\n## Question\n\nQ?\n\n## Outcome\n\nBecause.\n\n## Notes\n\nN.\n"
	if out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
	out, _ = writeOutcome("---\nstatus: open\n---\n\n## Question\n\nQ?\n", "a", "Dana", "2026-12-01", "Fine.")
	if !strings.HasSuffix(out, "## Question\n\nQ?\n\n## Outcome\n\nFine.\n") {
		t.Errorf("a missing section is added at the end:\n%s", out)
	}
	out, _ = writeOutcome("---\nstatus: open\n---\n\n## Question\n\nQ?\n", "a", "Dana", "2026-12-01", "")
	if strings.Contains(out, "Outcome") {
		t.Errorf("no note, no section:\n%s", out)
	}
	if _, err := writeOutcome("---\ntitle: x\n---\n", "a", "Dana", "2026-12-01", ""); err == nil {
		t.Error("a file without a status line was accepted")
	}
}

func TestInlineRefs(t *testing.T) {
	body := "See [[entity:a.b]] and [[state:c/x|the x state]].\n" +
		"Not `[[entity:code.span]]`.\n" +
		"```\n[[entity:in.fence]]\n```\n" +
		"    [[entity:indented.code]]\n" +
		"Two on a line: [[doc:guide]] [[decision:0001]] and an open [[bracket\n"
	var got []string
	for _, r := range inlineRefs(body, 5) {
		got = append(got, r.target)
	}
	if strings.Join(got, " ") != "entity:a.b state:c/x doc:guide decision:0001" {
		t.Errorf("inline references: %v", got)
	}
	if inlineRefs(body, 5)[2].line != 11 {
		t.Errorf("line of the third reference: %d", inlineRefs(body, 5)[2].line)
	}
}

func TestGlob(t *testing.T) {
	got, err := glob("../../examples/toolshed", "**/*.scxml")
	if err != nil || len(got) != 1 || got[0] != "statecharts/loan-1.0.scxml" {
		t.Errorf("**: %v %v", got, err)
	}
	got, _ = glob("../../examples/toolshed", "statecharts/*.scxml")
	if len(got) != 1 {
		t.Errorf("plain: %v", got)
	}
	got, _ = glob("../../examples/toolshed", "accord/**/000?-*.md")
	if len(got) != 9 { // six decisions and three work items
		t.Errorf("? and ** together: %v", got)
	}
}

// The rules find references in a page with inlineRefs, and the page shows them
// with the Markdown renderer. The two must agree on what a reference is.
func TestTheRulesAndThePageAgreeOnReferences(t *testing.T) {
	samples := []string{
		"See [[entity:a.b]] and [[state:c/x|the x state]].",
		"Not `[[entity:code.span]]` and not\n\n```\n[[entity:in.fence]]\n```\n\nbut [[doc:guide]].",
		"| a | b |\n|---|---|\n| [[chart:loan]] | [[endpoint:GET /loans]] |",
		"- item [[decision:0001]]\n  - nested [[field:a.b.c]]\n\n> quoted [[state:c/y]]",
		"Open [[bracket and **bold [[entity:in.bold]]**",
	}
	files, _ := glob("../../examples/toolshed", "accord/**/*.md")
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join("../../examples/toolshed", f))
		if err != nil {
			t.Fatal(err)
		}
		if _, body, _, err := splitFrontMatter(string(data)); err == nil {
			samples = append(samples, body)
		}
	}
	for _, body := range samples {
		var ours []string
		for _, r := range inlineRefs(body, 1) {
			ours = append(ours, r.target)
		}
		theirs := markdown.Refs(body)
		if strings.Join(ours, "\n") != strings.Join(theirs, "\n") {
			t.Errorf("for %.60q\n  the rules see  %q\n  the page shows %q", body, ours, theirs)
		}
	}
}

// What a person agrees to is the goal, the checklist and what is left out.
// Progress on the checklist is not a change to it.
func TestWorkHash(t *testing.T) {
	item := func(done string) *WorkItem {
		src := "---\ntitle: x\nstatus: draft\n---\n\n## Goal\n\nA goal.\n\n## Done when\n\n" + done + "\n\n## Out of scope\n\nNothing.\n\n## Log\n\n- 2026-11-30 a line\n"
		w, fs := parseWork("accord/work/0001-x.md", []byte(src))
		if w == nil || len(fs) != 0 {
			t.Fatalf("parse: %v", fs)
		}
		return w
	}
	open, ticked, other := item("- [ ] one\n- [ ] two"), item("- [x] one\n- [X] two  "), item("- [ ] one\n- [ ] three")
	if open.Hash != ticked.Hash {
		t.Error("ticking a box changed the hash")
	}
	if open.Hash == other.Hash {
		t.Error("changing the checklist did not change the hash")
	}
	if open.Checks != 2 || open.Log != "- 2026-11-30 a line" {
		t.Errorf("checks %d, log %q", open.Checks, open.Log)
	}
}

func TestAppendLogAndSetFields(t *testing.T) {
	cases := []struct{ src, want string }{
		{"## Goal\n\nx\n\n## Log\n", "## Goal\n\nx\n\n## Log\n\n- new\n"},
		{"## Log\n\n- old\n\n## Notes\n\ny\n", "## Log\n\n- old\n- new\n\n## Notes\n\ny\n"},
		{"## Goal\n\nx\n", "## Goal\n\nx\n\n## Log\n\n- new\n"},
	}
	for _, c := range cases {
		if got := appendLog(c.src, "- new"); got != c.want {
			t.Errorf("appendLog(%q) = %q, want %q", c.src, got, c.want)
		}
	}
	got, err := setFields("---\ntitle: x\nstatus: draft\n---\n\n## Goal\n", map[string]string{"status": "ready", "ready_by": "Dana", "ready_on": "2026-11-30"})
	if err != nil || got != "---\ntitle: x\nstatus: ready\nready_by: Dana\nready_on: 2026-11-30\n---\n\n## Goal\n" {
		t.Errorf("setFields: %q %v", got, err)
	}
	if _, err := setFields("---\ntitle: x\n", map[string]string{"status": "ready"}); err == nil {
		t.Error("setFields accepted front matter that is not closed")
	}
}
