package project

import (
	"fmt"
	"sort"
	"strings"

	"gitlab.com/boozt/insights/accord/internal/model"
	"gitlab.com/boozt/insights/accord/internal/ref"
)

// OpKind is what a change does to an element.
type OpKind string

const (
	Add    OpKind = "add"
	Change OpKind = "change"
	Remove OpKind = "remove"
)

// Op is one change to one element, written in an accord block:
//
//	add field:lending.loan.extended_until
//	  type: date
//	  nullable: true
//	change field:lending.loan.due_on
//	  description: The day the tool is due back, after any extension.
//	remove endpoint:DELETE /loans
//
// A change says what the element becomes, not how the code gets there. To holds
// the attributes the element has afterwards. An empty value means the attribute
// is gone.
type Op struct {
	Kind OpKind
	Ref  ref.Ref
	To   map[string]string
	Line int
}

// Key identifies the op inside its decision.
func (o Op) Key() string { return string(o.Kind) + " " + string(o.Ref) }

// parseChanges reads the content of an accord block. firstLine is the line
// number of its first line in the file.
func parseChanges(block string, firstLine int) ([]Op, []lineError) {
	var ops []Op
	var errs []lineError
	seen := map[ref.Ref]int{}
	cur := -1
	for i, raw := range strings.Split(block, "\n") {
		n := firstLine + i
		line := strings.TrimRight(raw, " \t\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			if cur < 0 {
				errs = append(errs, lineError{n, "an attribute must follow an add or change line"})
				continue
			}
			op := &ops[cur]
			key, value, ok := strings.Cut(trimmed, ":")
			key = strings.TrimSpace(key)
			if !ok || key == "" {
				errs = append(errs, lineError{n, fmt.Sprintf("expected `attribute: value`, found %q", trimmed)})
				continue
			}
			if op.Kind == Remove {
				errs = append(errs, lineError{n, "a remove takes no attributes: the element is gone"})
				continue
			}
			if !model.HasAttribute(op.Ref.Kind(), key) {
				errs = append(errs, lineError{n, fmt.Sprintf("%s %s has no attribute %q. It has: %s", article(string(op.Ref.Kind())), op.Ref.Kind(), key, strings.Join(model.Attributes[op.Ref.Kind()], ", "))})
				continue
			}
			if _, dup := op.To[key]; dup {
				errs = append(errs, lineError{n, fmt.Sprintf("%s is set twice", key)})
				continue
			}
			op.To[key] = model.Normalize(key, value)
			continue
		}
		word, rest, _ := strings.Cut(trimmed, " ")
		kind := OpKind(word)
		if kind != Add && kind != Change && kind != Remove {
			errs = append(errs, lineError{n, fmt.Sprintf("a change starts with add, change or remove, not %q", word)})
			cur = -1
			continue
		}
		r, err := ref.Parse(rest)
		if err != nil {
			errs = append(errs, lineError{n, err.Error()})
			cur = -1
			continue
		}
		if !r.IsElement() {
			errs = append(errs, lineError{n, fmt.Sprintf("%s is not part of the data model, a statechart or the API, so it cannot be changed here", r)})
			cur = -1
			continue
		}
		if first, dup := seen[r]; dup {
			errs = append(errs, lineError{n, fmt.Sprintf("%s is already changed on line %d: write one change per element", r, first)})
			cur = -1
			continue
		}
		seen[r] = n
		ops = append(ops, Op{Kind: kind, Ref: r, To: map[string]string{}, Line: n})
		cur = len(ops) - 1
	}
	for _, op := range ops {
		switch {
		case op.Kind == Change && len(op.To) == 0:
			errs = append(errs, lineError{op.Line, fmt.Sprintf("change %s says nothing: list the attributes that change, indented under it", op.Ref)})
		case op.Kind == Add && op.Ref.Kind() == ref.Field && op.To["type"] == "":
			errs = append(errs, lineError{op.Line, fmt.Sprintf("add %s needs a type", op.Ref)})
		}
		if op.Kind == Add {
			for k, v := range op.To {
				if v == "" {
					delete(op.To, k)
				}
			}
		}
	}
	sort.Slice(errs, func(i, j int) bool { return errs[i].line < errs[j].line })
	return ops, errs
}

func article(word string) string {
	if strings.ContainsAny(word[:1], "aeiou") {
		return "an"
	}
	return "a"
}

// satisfied reports whether the system already is what the op says.
func satisfied(op Op, cur *model.Set) bool {
	attrs, exists := cur.Attrs(op.Ref)
	switch op.Kind {
	case Remove:
		return !exists
	default:
		if !exists {
			return false
		}
		for k, want := range op.To {
			if attrs[k] != want {
				return false
			}
		}
		return true
	}
}

// mismatches lists, sorted, the attributes where the system differs from the op.
func mismatches(op Op, cur *model.Set) []string {
	attrs, _ := cur.Attrs(op.Ref)
	var out []string
	for k, want := range op.To {
		if got := attrs[k]; got != want {
			out = append(out, fmt.Sprintf("%s is %s, decided was %s", k, show(got), show(want)))
		}
	}
	sort.Strings(out)
	return out
}

func show(v string) string {
	if v == "" {
		return "not set"
	}
	if len(v) > 60 {
		v = v[:57] + "..."
	}
	return "`" + v + "`"
}

// applyOps returns the set as it would be once the ops are carried out.
func applyOps(cur *model.Set, ops []Op) *model.Set {
	out := cur.Clone()
	for _, op := range ops {
		switch op.Kind {
		case Remove:
			out.Delete(op.Ref)
		case Add:
			out.Put(op.Ref, op.To)
		case Change:
			attrs, _ := out.Attrs(op.Ref)
			merged := make(map[string]string, len(attrs)+len(op.To))
			for k, v := range attrs {
				merged[k] = v
			}
			for k, v := range op.To {
				merged[k] = v
			}
			out.Put(op.Ref, merged)
		}
	}
	return out
}
