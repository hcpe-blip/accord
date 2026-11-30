package site

import (
	"sort"
	"strings"
	"unicode/utf8"

	"gitlab.com/boozt/insights/accord/internal/layout"
	"gitlab.com/boozt/insights/accord/internal/model"
	"gitlab.com/boozt/insights/accord/internal/ref"
)

// The sizes the diagrams are laid out with. The page draws with the same ones,
// so they are sent along with the data rather than repeated in the stylesheet.
const (
	revMarkW  = 50.0
	rowH      = 26.0
	headerH   = 40.0
	minTableW = 200.0
	maxTableW = 380.0
	stateH    = 44.0
	minStateW = 128.0
	labelH    = 22.0
)

// textW estimates the width of text in the interface's font. It errs on the
// wide side: a box that is a little too wide looks fine, a clipped name does not.
func textW(s string, px float64) float64 {
	return float64(utf8.RuneCountInString(s)) * px * 0.6
}

func splitEntity(name string) (schema, table string) {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[:i], name[i+1:]
	}
	return "", name
}

func (b *builder) dataModel() error {
	dm := &b.d.Model
	dm.RowH, dm.HeaderH = rowH, headerH
	dm.Entities, dm.Relations = []Entity{}, []Relation{}
	index := map[string]int{}
	addEntity := func(e Entity) {
		index[e.Name] = len(dm.Entities)
		dm.Entities = append(dm.Entities, e)
	}
	for _, e := range b.p.Model.Entities {
		r := ref.EntityOf(e.Name)
		schema, table := splitEntity(e.Name)
		out := Entity{Ref: string(r), Name: e.Name, Schema: schema, Table: table, Kind: e.Kind, Description: e.Description, Pending: b.pending[r], Fields: []Field{}}
		attrs, _ := b.p.Current.Attrs(r)
		b.element(r, e.Name, "/model", attrs, false)
		for _, f := range e.Fields {
			fr := ref.FieldOf(e.Name, f.Name)
			out.Fields = append(out.Fields, Field{
				Ref: string(fr), Name: f.Name, Type: f.Type, Nullable: f.Nullable, Key: f.Key, Default: f.Default,
				References: f.References, Description: f.Description, Pending: b.pending[fr],
			})
			fa, _ := b.p.Current.Attrs(fr)
			b.element(fr, e.Name+"."+f.Name, "/model", fa, false)
		}
		addEntity(out)
	}
	// What pending changes add: whole tables first, then columns.
	for _, r := range b.order {
		if r.Kind() != ref.Entity {
			continue
		}
		to := b.added[r]
		schema, table := splitEntity(r.Path())
		addEntity(Entity{Ref: string(r), Name: r.Path(), Schema: schema, Table: table, Kind: to["kind"], Description: to["description"], Ghost: true, Pending: b.pending[r], Fields: []Field{}})
		b.element(r, r.Path(), "/model", to, true)
	}
	// Columns that are drawn by default come first, so that a table has no gaps
	// until someone asks to see another option.
	fields := append([]ref.Ref(nil), b.order...)
	sort.SliceStable(fields, func(i, j int) bool { return b.rank(fields[i]) < b.rank(fields[j]) })
	for _, r := range fields {
		if r.Kind() != ref.Field {
			continue
		}
		parent, _ := r.Parent()
		i, ok := index[parent.Path()]
		if !ok {
			continue // the rules report a column added to a table that does not exist
		}
		to := b.added[r]
		dm.Entities[i].Fields = append(dm.Entities[i].Fields, Field{
			Ref: string(r), Name: r.Name(), Type: to["type"], Nullable: to["nullable"] == "true", Key: to["key"] == "true",
			Default: to["default"], References: to["references"], Description: to["description"], Ghost: true, Pending: b.pending[r],
		})
		b.element(r, r.Path(), "/model", to, true)
	}

	g := layout.Graph{Direction: layout.LeftRight, NodeGap: 36, LayerGap: 88}
	hasField := map[string]bool{} // entity reference, a space, and the field's name
	for _, e := range dm.Entities {
		for _, f := range e.Fields {
			hasField[e.Ref+" "+f.Name] = true
		}
	}
	for _, e := range dm.Entities {
		w := textW(e.Table, 15) + textW(e.Schema, 12) + 56
		for _, f := range e.Fields {
			if fw := textW(f.Name, 13) + textW(f.Type, 12) + 72; fw > w {
				w = fw
			}
		}
		w = min(max(w, minTableW), maxTableW)
		n := layout.Node{ID: e.Ref, W: w, H: headerH + rowH*float64(max(len(e.Fields), 1)) + 8}
		for i, f := range e.Fields {
			n.Ports = append(n.Ports, layout.Port{ID: f.Name, Offset: headerH + rowH*float64(i) + rowH/2})
		}
		g.Nodes = append(g.Nodes, n)
	}
	// Foreign keys. The table that is pointed at goes to the left of the one that points.
	for _, e := range dm.Entities {
		for _, f := range e.Fields {
			if f.References == "" {
				continue
			}
			target, err := ref.Parse("field:" + f.References)
			if err != nil {
				continue
			}
			parent, _ := target.Parent()
			if _, ok := index[parent.Path()]; !ok {
				continue
			}
			rel := Relation{ID: "key:" + f.Ref, Kind: "key", From: f.Ref, To: string(target), Ghost: f.Ghost, Pending: f.Pending}
			dm.Relations = append(dm.Relations, rel)
			edge := layout.Edge{ID: rel.ID, From: string(parent), To: e.Ref, ToPort: f.Name}
			if hasField[string(parent)+" "+target.Name()] {
				edge.FromPort = target.Name() // otherwise the line ends at the table: the rules report the missing field
			}
			g.Edges = append(g.Edges, edge)
		}
	}
	// Views and what they read, as far as the project has said.
	seen := map[string]bool{}
	for _, l := range b.p.Model.Links {
		if l.When.Kind() != ref.Entity || l.Recheck.Kind() != ref.Entity {
			continue
		}
		_, a := index[l.When.Path()]
		_, c := index[l.Recheck.Path()]
		id := "reads:" + string(l.Recheck) + "<" + string(l.When)
		if !a || !c || seen[id] {
			continue
		}
		seen[id] = true
		dm.Relations = append(dm.Relations, Relation{ID: id, Kind: "reads", From: string(l.Recheck), To: string(l.When), Why: l.Why})
		g.Edges = append(g.Edges, layout.Edge{ID: id, From: string(l.When), To: string(l.Recheck)})
	}
	res, err := layout.Layout(g)
	if err != nil {
		return err
	}
	dm.Layout = toLayout(res)
	for i := range dm.Relations {
		dm.Relations[i].Path = layout.Smooth(res.Edges[dm.Relations[i].ID].Points, layout.LeftRight)
	}
	return nil
}

func toLayout(res layout.Result) Layout {
	out := Layout{W: res.W, H: res.H, Nodes: map[string]Rect{}}
	for id, r := range res.Nodes {
		out.Nodes[id] = Rect{r.X, r.Y, r.W, r.H}
	}
	return out
}

const startNode = "\x00start"

func (b *builder) charts() error {
	b.d.Charts = []Chart{}
	for _, c := range b.p.Model.Charts {
		cr := ref.ChartOf(c.Name)
		out := Chart{Ref: string(cr), Name: c.Name, Title: humanize(c.Name), Version: c.Version, File: c.File, Initial: c.Initial, Pending: b.pending[cr], States: []State{}, Transitions: []Transition{}}
		where := "/processes/" + c.Name
		attrs, _ := b.p.Current.Attrs(cr)
		b.element(cr, humanize(c.Name), where, attrs, false)

		prefix := commonEventPrefix(c, b.order)
		known := map[string]bool{}
		for _, s := range c.States {
			r := ref.StateOf(c.Name, s.ID)
			known[s.ID] = true
			out.States = append(out.States, State{
				Ref: string(r), ID: s.ID, Label: humanize(s.ID), Kind: s.Kind, Parent: s.Parent, Description: s.Description,
				Entry: strings.Join(s.Entry, ", "), Exit: strings.Join(s.Exit, ", "), Pending: b.pending[r],
			})
			sa, _ := b.p.Current.Attrs(r)
			b.element(r, humanize(s.ID), where, sa, false)
		}
		for _, r := range b.order {
			if parent, _ := r.Parent(); r.Kind() != ref.State || parent != cr {
				continue
			}
			to := b.added[r]
			kind := to["kind"]
			if kind == "" {
				kind = "state"
			}
			known[r.Name()] = true
			out.States = append(out.States, State{Ref: string(r), ID: r.Name(), Label: humanize(r.Name()), Kind: kind, Parent: to["parent"], Description: to["description"], Ghost: true, Pending: b.pending[r]})
			b.element(r, humanize(r.Name()), where, to, true)
		}
		for _, t := range c.Transitions {
			r := t.Ref(c.Name)
			out.Transitions = append(out.Transitions, Transition{
				Ref: string(r), From: t.From, Event: t.Event, Label: humanize(strings.TrimPrefix(t.Event, prefix)), To: t.To, Cond: t.Cond,
				Description: t.Description, Pending: b.pending[r],
			})
			ta, _ := b.p.Current.Attrs(r)
			b.element(r, transitionLabel(t.From, t.Event, t.To), where, ta, false)
		}
		for _, r := range b.order {
			chart, from, event, to := ref.TransitionParts(r)
			if r.Kind() != ref.Transition || chart != c.Name {
				continue
			}
			if event == ref.None {
				event = ""
			}
			if to == ref.None {
				to = ""
			}
			event, to = strings.ReplaceAll(event, "+", " "), strings.ReplaceAll(to, "+", " ")
			out.Transitions = append(out.Transitions, Transition{
				Ref: string(r), From: from, Event: event, Label: humanize(strings.TrimPrefix(event, prefix)), To: to,
				Cond: b.added[r]["cond"], Description: b.added[r]["description"], Ghost: true, Pending: b.pending[r],
			})
			b.element(r, transitionLabel(from, event, to), where, b.added[r], true)
		}

		// A state with states inside is drawn as a frame around them.
		hasChildren := map[string]bool{}
		for _, s := range out.States {
			if s.Parent != "" && known[s.Parent] {
				hasChildren[s.Parent] = true
			}
		}
		g := layout.Graph{Direction: layout.TopDown, NodeGap: 40, LayerGap: 46, Padding: 20}
		for i, s := range out.States {
			out.States[i].Compound = hasChildren[s.ID]
			n := layout.Node{ID: s.Ref, W: max(textW(s.Label, 14)+40, minStateW), H: stateH, HeaderH: 30}
			if s.Parent != "" && known[s.Parent] {
				n.Parent = string(ref.StateOf(c.Name, s.Parent))
			}
			g.Nodes = append(g.Nodes, n)
		}
		if known[c.Initial] {
			g.Nodes = append(g.Nodes, layout.Node{ID: startNode, W: 14, H: 14})
			g.Edges = append(g.Edges, layout.Edge{ID: startNode, From: startNode, To: string(ref.StateOf(c.Name, c.Initial))})
		}
		type drawn struct {
			transition int
			id         string
		}
		var edges []drawn
		for i, t := range out.Transitions {
			if !known[t.From] {
				continue
			}
			for j, target := range strings.Fields(t.To) {
				if !known[target] {
					continue
				}
				e := layout.Edge{ID: t.Ref + "\x00" + target, From: string(ref.StateOf(c.Name, t.From)), To: string(ref.StateOf(c.Name, target))}
				if j == 0 && t.Label != "" {
					// Room for the label, and next to it for the revision mark of
					// each decision that has a change to this transition.
					text := textW(t.Label, 12.5) + 14
					out.Transitions[i].LabelText = text
					e.LabelW, e.LabelH = text+revMarkW*float64(decisionsIn(t.Pending)), labelH
				}
				g.Edges = append(g.Edges, e)
				edges = append(edges, drawn{i, e.ID})
			}
		}
		res, err := layout.Layout(g)
		if err != nil {
			return err
		}
		out.Layout = toLayout(res)
		if r, ok := res.Nodes[startNode]; ok {
			out.Start = &Rect{r.X, r.Y, r.W, r.H}
			out.StartPath = layout.Smooth(res.Edges[startNode].Points, layout.TopDown)
			delete(out.Layout.Nodes, startNode)
		}
		for _, d := range edges {
			p := res.Edges[d.id]
			t := &out.Transitions[d.transition]
			t.Paths = append(t.Paths, layout.Smooth(p.Points, layout.TopDown))
			if p.Label.W > 0 && t.LabelAt == nil {
				t.LabelAt = &Rect{p.Label.X, p.Label.Y, p.Label.W, p.Label.H}
			}
		}
		b.d.Charts = append(b.d.Charts, out)
	}
	return nil
}

func transitionLabel(from, event, to string) string {
	s := humanize(from) + " → " + humanize(to)
	if to == "" {
		s = humanize(from)
	}
	if event != "" {
		s += " on " + event
	}
	return s
}

// commonEventPrefix returns "loan." when every event of the chart starts with
// it. The diagram leaves it out: on a chart called loan, "return" says as much
// as "loan.return" and fits on the arrow.
func commonEventPrefix(c model.Chart, added []ref.Ref) string {
	var events []string
	for _, t := range c.Transitions {
		if t.Event != "" {
			events = append(events, strings.Fields(t.Event)...)
		}
	}
	for _, r := range added {
		if chart, _, event, _ := ref.TransitionParts(r); r.Kind() == ref.Transition && chart == c.Name && event != ref.None {
			events = append(events, strings.Split(event, "+")...)
		}
	}
	if len(events) < 2 {
		return ""
	}
	sort.Strings(events)
	i := strings.Index(events[0], ".")
	if i <= 0 {
		return ""
	}
	prefix := events[0][:i+1]
	for _, e := range events {
		if !strings.HasPrefix(e, prefix) || len(e) == len(prefix) {
			return ""
		}
	}
	return prefix
}

// rank orders pending additions by how soon they are seen: planned, then the
// recommended option of an open decision, then the other options.
func (b *builder) rank(r ref.Ref) int {
	best := 2
	for _, p := range b.pending[r] {
		switch {
		case p.Phase == "planned":
			return 0
		case p.Recommended:
			best = 1
		}
	}
	return best
}

// decisionsIn counts the decisions among pending changes.
func decisionsIn(pending []Pending) int {
	seen := map[string]bool{}
	for _, p := range pending {
		seen[p.Decision] = true
	}
	return len(seen)
}
