package ref

import "testing"

func TestParse(t *testing.T) {
	good := map[string]string{
		"entity:lending.loan":                        "entity:lending.loan",
		" field:lending.loan.due_on ":                "field:lending.loan.due_on",
		"chart:loan":                                 "chart:loan",
		"state:loan/out":                             "state:loan/out",
		"transition:loan/out/loan.return/returned":   "transition:loan/out/loan.return/returned",
		"transition:loan/out/-/returned":             "transition:loan/out/-/returned",
		"endpoint:get /loans":                        "endpoint:GET /loans",
		"endpoint:POST   /rpc/request_loan":          "endpoint:POST /rpc/request_loan",
		"endpoint:GET /members/{id}/fees":            "endpoint:GET /members/{id}/fees",
		"doc:guides/borrowing-a-tool":                "doc:guides/borrowing-a-tool",
		"decision:0007":                              "decision:0007",
		"transition:order/new/a.b+c.d/paid+archived": "transition:order/new/a.b+c.d/paid+archived",
	}
	for in, want := range good {
		got, err := Parse(in)
		if err != nil || string(got) != want {
			t.Errorf("Parse(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := []string{
		"", "loan", "table:lending.loan", "entity:", "entity:lending loan", "field:loan", "field:loan.",
		"state:loan", "state:loan/", "state:loan/a/b", "transition:loan/out/returned", "transition:loan//x/y",
		"endpoint:/loans", "endpoint:GET loans", "endpoint:G3T /loans", "endpoint:GET /a b",
		"doc:borrowing.md", "doc:/borrowing", "decision:7", "decision:00007", "decision:abcd",
	}
	for _, in := range bad {
		if got, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) = %q, want an error", in, got)
		}
	}
}

func TestContainment(t *testing.T) {
	field := Must("field:lending.loan.due_on")
	entity := Must("entity:lending.loan")
	state := Must("state:loan/out")
	move := Must("transition:loan/out/loan.return/returned")
	chart := Must("chart:loan")
	if p, ok := field.Parent(); !ok || p != entity {
		t.Errorf("parent of %s is %s", field, p)
	}
	if p, ok := move.Parent(); !ok || p != state {
		t.Errorf("parent of %s is %s", move, p)
	}
	if move.Root() != chart || field.Root() != entity || chart.Root() != chart {
		t.Error("Root is wrong")
	}
	if !move.Within(chart) || !move.Within(state) || chart.Within(move) || field.Within(chart) {
		t.Error("Within is wrong")
	}
	if !Related(entity, field) || !Related(field, entity) || !Related(field, field) || Related(field, Must("field:lending.loan.id")) {
		t.Error("Related is wrong")
	}
	if _, ok := Must("endpoint:GET /loans").Parent(); ok {
		t.Error("an endpoint has no parent")
	}
	if TransitionOf("loan", "out", "", "") != "transition:loan/out/-/-" || TransitionOf("o", "a", "x y", "b c") != "transition:o/a/x+y/b+c" {
		t.Error("TransitionOf is wrong")
	}
	if field.Name() != "due_on" || state.Name() != "out" || move.Name() != "loan.return" {
		t.Error("Name is wrong")
	}
}
