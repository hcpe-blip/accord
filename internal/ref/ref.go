// Package ref defines typed references: the one way anything in accord points at
// anything else. A reference is a kind, a colon and a path, such as
// "field:lending.loan.due_on" or "endpoint:GET /loans". Because every link is typed
// and parsed, the rules can follow it: a change to one thing mechanically finds the
// decisions, documents and diagrams that depend on it.
package ref

import (
	"errors"
	"fmt"
	"strings"
)

// Kind is what a reference points at.
type Kind string

const (
	Entity     Kind = "entity"     // a table or view: entity:lending.loan
	Field      Kind = "field"      // a column of an entity: field:lending.loan.due_on
	Chart      Kind = "chart"      // a statechart: chart:loan
	State      Kind = "state"      // a state of a chart: state:loan/out
	Transition Kind = "transition" // a move between states: transition:loan/out/loan.return/returned
	Endpoint   Kind = "endpoint"   // an API operation: endpoint:GET /loans
	Doc        Kind = "doc"        // an end-user page: doc:borrowing
	Decision   Kind = "decision"   // a decision record: decision:0007
	ADR        Kind = "adr"        // an architecture decision record: adr:0005
)

// ElementKinds are the kinds that describe the system itself, in display order.
var ElementKinds = []Kind{Entity, Field, Chart, State, Transition, Endpoint}

// None stands for a missing event or target in a transition reference.
const None = "-"

// Ref is a reference in canonical form. Build one with Parse or a constructor.
type Ref string

// Parse checks a reference and returns it in canonical form.
func Parse(s string) (Ref, error) {
	s = strings.TrimSpace(s)
	kind, path, ok := strings.Cut(s, ":")
	if !ok || kind == "" || path == "" {
		return "", fmt.Errorf("%q is not a reference: write kind:path, such as entity:lending.loan", s)
	}
	path = strings.TrimSpace(path)
	switch Kind(kind) {
	case Entity:
		if err := plain(path, "/"); err != nil {
			return "", fmt.Errorf("%q: %w", s, err)
		}
	case Field:
		if err := plain(path, "/"); err != nil {
			return "", fmt.Errorf("%q: %w", s, err)
		}
		i := strings.LastIndex(path, ".")
		if i <= 0 || i == len(path)-1 {
			return "", fmt.Errorf("%q: a field is written entity.field, such as field:lending.loan.due_on", s)
		}
	case Chart:
		if err := plain(path, "/"); err != nil {
			return "", fmt.Errorf("%q: %w", s, err)
		}
	case State:
		if err := plain(path, ""); err != nil {
			return "", fmt.Errorf("%q: %w", s, err)
		}
		if parts := strings.Split(path, "/"); len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return "", fmt.Errorf("%q: a state is written chart/state, such as state:loan/out", s)
		}
	case Transition:
		if err := plain(path, ""); err != nil {
			return "", fmt.Errorf("%q: %w", s, err)
		}
		parts := strings.Split(path, "/")
		if len(parts) != 4 {
			return "", fmt.Errorf("%q: a transition is written chart/from/event/to, such as transition:loan/out/loan.return/returned (use - for no event or no target)", s)
		}
		for _, p := range parts {
			if p == "" {
				return "", fmt.Errorf("%q: a transition is written chart/from/event/to (use - for no event or no target)", s)
			}
		}
	case Endpoint:
		method, p, ok := strings.Cut(path, " ")
		p = strings.TrimSpace(p)
		if !ok || method == "" || !strings.HasPrefix(p, "/") || strings.ContainsAny(p, " \t") {
			return "", fmt.Errorf("%q: an endpoint is written METHOD /path, such as endpoint:GET /loans", s)
		}
		for _, c := range method {
			if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
				return "", fmt.Errorf("%q: %q is not an HTTP method", s, method)
			}
		}
		path = strings.ToUpper(method) + " " + p
	case Doc:
		if err := plain(path, ""); err != nil {
			return "", fmt.Errorf("%q: %w", s, err)
		}
		if strings.HasSuffix(path, ".md") || strings.HasPrefix(path, "/") {
			return "", fmt.Errorf("%q: a document is named by its path under accord/docs without .md, such as doc:borrowing", s)
		}
	case Decision:
		if !IsDecisionID(path) {
			return "", fmt.Errorf("%q: a decision is named by its four digits, such as decision:0007", s)
		}
	case ADR:
		if !IsDecisionID(path) {
			return "", fmt.Errorf("%q: an architecture decision record is named by its four digits, such as adr:0005", s)
		}
	default:
		return "", fmt.Errorf("%q: unknown kind %q (use entity, field, chart, state, transition, endpoint, doc, decision or adr)", s, kind)
	}
	return Ref(kind + ":" + path), nil
}

// plain rejects whitespace, and any of the extra characters.
func plain(path, extra string) error {
	if strings.ContainsAny(path, " \t\r\n") {
		return errors.New("the name must not contain spaces")
	}
	if extra != "" && strings.ContainsAny(path, extra) {
		return fmt.Errorf("the name must not contain %q", extra)
	}
	return nil
}

// IsDecisionID reports whether s is four digits.
func IsDecisionID(s string) bool {
	if len(s) != 4 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Must parses a reference that the program itself built. It panics on a bad one.
func Must(s string) Ref {
	r, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return r
}

func (r Ref) String() string { return string(r) }

// Kind returns the part before the colon.
func (r Ref) Kind() Kind {
	k, _, _ := strings.Cut(string(r), ":")
	return Kind(k)
}

// Path returns the part after the colon.
func (r Ref) Path() string {
	_, p, _ := strings.Cut(string(r), ":")
	return p
}

// IsElement reports whether r points at a part of the system (not a document or decision).
func (r Ref) IsElement() bool {
	switch r.Kind() {
	case Entity, Field, Chart, State, Transition, Endpoint:
		return true
	}
	return false
}

// Parent returns the element that contains r: the entity of a field, the chart of a
// state, the source state of a transition.
func (r Ref) Parent() (Ref, bool) {
	p := r.Path()
	switch r.Kind() {
	case Field:
		return Ref(string(Entity) + ":" + p[:strings.LastIndex(p, ".")]), true
	case State:
		chart, _, _ := strings.Cut(p, "/")
		return Ref(string(Chart) + ":" + chart), true
	case Transition:
		parts := strings.Split(p, "/")
		return Ref(string(State) + ":" + parts[0] + "/" + parts[1]), true
	}
	return "", false
}

// Root returns the outermost container of r: the entity, the chart, or r itself.
func (r Ref) Root() Ref {
	for {
		p, ok := r.Parent()
		if !ok {
			return r
		}
		r = p
	}
}

// Related reports whether a and b are the same element or one contains the other.
func Related(a, b Ref) bool {
	return a == b || a.Within(b) || b.Within(a)
}

// Within reports whether r lies inside container.
func (r Ref) Within(container Ref) bool {
	for {
		p, ok := r.Parent()
		if !ok {
			return false
		}
		if p == container {
			return true
		}
		r = p
	}
}

// Name returns the last part of the path: the field, the state, the event.
func (r Ref) Name() string {
	p := r.Path()
	switch r.Kind() {
	case Field:
		return p[strings.LastIndex(p, ".")+1:]
	case State:
		_, s, _ := strings.Cut(p, "/")
		return s
	case Transition:
		_, from, event, to := TransitionParts(r)
		if event == None {
			return from + " → " + to
		}
		return event
	}
	return p
}

// EntityOf builds the reference of an entity.
func EntityOf(name string) Ref { return Ref(string(Entity) + ":" + name) }

// FieldOf builds the reference of a field of an entity.
func FieldOf(entity, field string) Ref { return Ref(string(Field) + ":" + entity + "." + field) }

// ChartOf builds the reference of a chart.
func ChartOf(name string) Ref { return Ref(string(Chart) + ":" + name) }

// StateOf builds the reference of a state.
func StateOf(chart, id string) Ref { return Ref(string(State) + ":" + chart + "/" + id) }

// TransitionOf builds the reference of a transition. An empty event or target
// becomes "-", and several events or targets are joined with "+".
func TransitionOf(chart, from, event, to string) Ref {
	return Ref(string(Transition) + ":" + chart + "/" + from + "/" + token(event) + "/" + token(to))
}

func token(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return None
	}
	return strings.Join(f, "+")
}

// TransitionParts splits a transition reference. Event and target may be "-".
func TransitionParts(r Ref) (chart, from, event, to string) {
	parts := strings.Split(r.Path(), "/")
	if r.Kind() != Transition || len(parts) != 4 {
		return "", "", "", ""
	}
	return parts[0], parts[1], parts[2], parts[3]
}

// EndpointOf builds the reference of an API operation.
func EndpointOf(method, path string) Ref {
	return Ref(string(Endpoint) + ":" + strings.ToUpper(method) + " " + path)
}

// EndpointParts splits an endpoint reference into method and path.
func EndpointParts(r Ref) (method, path string) {
	method, path, _ = strings.Cut(r.Path(), " ")
	return method, path
}

// DocOf builds the reference of a document.
func DocOf(slug string) Ref { return Ref(string(Doc) + ":" + slug) }

// DecisionOf builds the reference of a decision.
func DecisionOf(id string) Ref { return Ref(string(Decision) + ":" + id) }

// ADROf builds the reference of an architecture decision record.
func ADROf(id string) Ref { return Ref(string(ADR) + ":" + id) }
