package layout

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The tests assert what must hold for any drawing, not coordinates: a change that makes
// drawings look different but still correct should not break them.

type fixture struct {
	name    string
	g       Graph
	acyclic bool // every edge between two different nodes must advance along the direction
}

func box(id string) Node { return Node{ID: id, W: 120, H: 40} }

func edge(from, to string) Edge { return Edge{ID: from + ">" + to, From: from, To: to} }

func labelled(from, to, text string) Edge {
	return Edge{ID: text, From: from, To: to, LabelW: float64(7*len(text) + 12), LabelH: 18}
}

func boxes(ids ...string) []Node {
	var out []Node
	for _, id := range ids {
		out = append(out, box(id))
	}
	return out
}

// table is an ERD table: a header and one row, with a port, per column.
func table(id string, cols ...string) Node {
	nd := Node{ID: id, W: 170, H: float64(28 + 22*len(cols))}
	for i, c := range cols {
		nd.Ports = append(nd.Ports, Port{ID: c, Offset: float64(28 + 22*i + 11)})
	}
	return nd
}

func fk(table, col, refTable string) Edge {
	return Edge{ID: table + "." + col, From: table, FromPort: col, To: refTable, ToPort: "id"}
}

func erd() Graph {
	return Graph{
		Direction: LeftRight,
		Nodes: []Node{
			table("customer", "id", "email", "name"),
			table("address", "id", "customer_id", "city", "country"),
			table("category", "id", "parent_id", "name"),
			table("supplier", "id", "name", "country"),
			table("product", "id", "category_id", "supplier_id", "name", "price"),
			table("orders", "id", "customer_id", "address_id", "status", "placed_at"),
			table("order_item", "id", "order_id", "product_id", "quantity", "unit_price"),
			table("payment", "id", "order_id", "method", "amount"),
			table("warehouse", "id", "city"),
			table("shipment", "id", "order_id", "warehouse_id", "shipped_at"),
			table("inventory", "id", "product_id", "warehouse_id", "quantity"),
			table("review", "id", "product_id", "customer_id", "rating"),
		},
		Edges: []Edge{
			fk("address", "customer_id", "customer"),
			fk("category", "parent_id", "category"),
			fk("product", "category_id", "category"),
			fk("product", "supplier_id", "supplier"),
			fk("orders", "customer_id", "customer"),
			fk("orders", "address_id", "address"),
			fk("order_item", "order_id", "orders"),
			fk("order_item", "product_id", "product"),
			fk("payment", "order_id", "orders"),
			fk("shipment", "order_id", "orders"),
			fk("shipment", "warehouse_id", "warehouse"),
			fk("inventory", "product_id", "product"),
			fk("inventory", "warehouse_id", "warehouse"),
			fk("review", "product_id", "product"),
			fk("review", "customer_id", "customer"),
		},
	}
}

func statechart() Graph {
	return Graph{
		Direction: TopDown,
		Nodes:     boxes("Draft", "Submitted", "InReview", "Approved", "Rejected", "Published"),
		Edges: []Edge{
			labelled("Draft", "Submitted", "submit"),
			labelled("Submitted", "InReview", "assign reviewer"),
			labelled("InReview", "Approved", "approve"),
			labelled("InReview", "Rejected", "reject"),
			labelled("Rejected", "Draft", "revise"),
			labelled("Approved", "Published", "publish"),
			labelled("InReview", "InReview", "comment"),
			labelled("Submitted", "Draft", "withdraw"),
		},
	}
}

func nested(dir Direction) Graph {
	in := func(parent string, nd Node) Node { nd.Parent = parent; return nd }
	return Graph{
		Direction: dir,
		Nodes: []Node{
			box("start"),
			{ID: "order", HeaderH: 24},
			in("order", Node{ID: "checkout", HeaderH: 24}),
			in("checkout", box("cart")),
			in("checkout", box("payment")),
			in("order", Node{ID: "fulfil", HeaderH: 24}),
			in("fulfil", box("pick")),
			in("fulfil", box("pack")),
			in("fulfil", box("ship")),
			in("order", box("cancelled")),
			box("done"),
			box("refund"),
		},
		Edges: []Edge{
			edge("start", "cart"),
			labelled("cart", "payment", "pay"),
			labelled("payment", "pick", "paid"),
			edge("pick", "pack"),
			edge("pack", "ship"),
			labelled("ship", "done", "delivered"),
			labelled("checkout", "cancelled", "abandon"),
			edge("pick", "cancelled"),
			labelled("order", "refund", "refund"),
			edge("cancelled", "refund"),
			labelled("pack", "pick", "repick"),
		},
	}
}

func fixtures() []fixture {
	return []fixture{
		{name: "empty", g: Graph{}, acyclic: true},
		{name: "single", g: Graph{Nodes: boxes("a")}, acyclic: true},
		{name: "chain", acyclic: true, g: Graph{
			Nodes: boxes("a", "b", "c", "d"),
			Edges: []Edge{edge("a", "b"), edge("b", "c"), edge("c", "d")},
		}},
		{name: "chain-lr", acyclic: true, g: Graph{
			Direction: LeftRight,
			Nodes:     boxes("a", "b", "c", "d"),
			Edges:     []Edge{edge("a", "b"), labelled("b", "c", "next"), edge("c", "d"), edge("a", "d")},
		}},
		{name: "diamond", acyclic: true, g: Graph{
			Nodes: boxes("a", "b", "c", "d"),
			Edges: []Edge{edge("a", "b"), edge("a", "c"), edge("b", "d"), edge("c", "d"), edge("a", "d")},
		}},
		{name: "cycle", g: Graph{
			Nodes: boxes("a", "b", "c"),
			Edges: []Edge{edge("a", "b"), edge("b", "c"), edge("c", "a")},
		}},
		{name: "self-loop", g: Graph{
			Nodes: boxes("a", "b"),
			Edges: []Edge{labelled("a", "a", "again"), edge("a", "b"), edge("b", "b"), labelled("b", "b", "retry")},
		}},
		{name: "parallel", g: Graph{
			Nodes: boxes("a", "b"),
			Edges: []Edge{
				{ID: "1", From: "a", To: "b"}, {ID: "2", From: "a", To: "b"},
				{ID: "3", From: "a", To: "b", LabelW: 40, LabelH: 16}, {ID: "4", From: "b", To: "a"},
			},
		}},
		{name: "erd", g: erd(), acyclic: true},
		{name: "statechart", g: statechart()},
		{name: "nested", g: nested(TopDown)},
		{name: "nested-lr", g: nested(LeftRight)},
		{name: "components", acyclic: true, g: Graph{
			Nodes: append(boxes("a1", "a2", "a3", "b1", "b2", "b3", "b4", "d1", "d2"), Node{ID: "big", W: 300, H: 160}),
			Edges: []Edge{
				edge("a1", "a2"), edge("a2", "a3"),
				edge("b1", "b2"), edge("b1", "b3"), edge("b2", "b4"), edge("b3", "b4"),
				edge("d1", "d2"),
			},
		}},
	}
}

const tol = 0.5

func overlap(a, b Rect) bool {
	const eps = 0.02 // rounding to 2 decimals can make touching boxes overlap by this much
	return a.X+a.W > b.X+eps && b.X+b.W > a.X+eps && a.Y+a.H > b.Y+eps && b.Y+b.H > a.Y+eps
}

func onBorder(p Point, r Rect) bool {
	inside := p.X >= r.X-tol && p.X <= r.X+r.W+tol && p.Y >= r.Y-tol && p.Y <= r.Y+r.H+tol
	near := math.Min(math.Min(math.Abs(p.X-r.X), math.Abs(p.X-r.X-r.W)), math.Min(math.Abs(p.Y-r.Y), math.Abs(p.Y-r.Y-r.H)))
	return inside && near <= tol
}

// hits reports whether the segment from a to b passes through the inside of r.
func hits(a, b Point, r Rect) bool {
	// Clip the segment to the box, shrunk by the tolerance (Liang-Barsky).
	t0, t1 := 0.0, 1.0
	for _, c := range [4][2]float64{
		{a.X - b.X, a.X - (r.X + tol)}, {b.X - a.X, r.X + r.W - tol - a.X},
		{a.Y - b.Y, a.Y - (r.Y + tol)}, {b.Y - a.Y, r.Y + r.H - tol - a.Y},
	} {
		switch p, q := c[0], c[1]; {
		case p == 0 && q <= 0:
			return false
		case p < 0:
			t0 = math.Max(t0, q/p)
		case p > 0:
			t1 = math.Min(t1, q/p)
		}
	}
	return t0 < t1
}

// span is a box's extent along the layer direction (flow) or across it.
func span(r Rect, dir Direction, flow bool) (lo, hi float64) {
	if (dir == TopDown) == flow {
		return r.Y, r.Y + r.H
	}
	return r.X, r.X + r.W
}

// check asserts everything that must hold for the drawing of any valid graph.
func check(t *testing.T, g Graph, r Result) {
	t.Helper()
	nodeGap := g.NodeGap
	if nodeGap == 0 {
		nodeGap = defaultNodeGap
	}
	byID := map[string]Node{}
	isParent := map[string]bool{}
	for _, nd := range g.Nodes {
		byID[nd.ID] = nd
		isParent[nd.Parent] = true
	}
	if len(r.Nodes) != len(g.Nodes) || len(r.Edges) != len(g.Edges) {
		t.Fatalf("result has %d nodes and %d edges, want %d and %d", len(r.Nodes), len(r.Edges), len(g.Nodes), len(g.Edges))
	}
	inside := func(id, ancestor string) bool {
		for id = byID[id].Parent; id != ""; id = byID[id].Parent {
			if id == ancestor {
				return true
			}
		}
		return false
	}

	for i, a := range g.Nodes {
		ra, ok := r.Nodes[a.ID]
		if !ok {
			t.Fatalf("node %q is missing", a.ID)
		}
		if ra.X < margin-tol || ra.Y < margin-tol || ra.X+ra.W > r.W-margin+tol || ra.Y+ra.H > r.H-margin+tol {
			t.Errorf("node %q %v is not inside the %vx%v drawing with its margin", a.ID, ra, r.W, r.H)
		}
		if !isParent[a.ID] && (ra.W != a.W || ra.H != a.H) {
			t.Errorf("leaf %q changed size: %v", a.ID, ra)
		}
		if a.Parent != "" {
			rp := r.Nodes[a.Parent]
			if ra.X < rp.X-tol || ra.X+ra.W > rp.X+rp.W+tol || ra.Y < rp.Y+byID[a.Parent].HeaderH-tol || ra.Y+ra.H > rp.Y+rp.H+tol {
				t.Errorf("node %q %v is not inside its parent %q %v, below the header", a.ID, ra, a.Parent, rp)
			}
		}
		for _, b := range g.Nodes[i+1:] {
			if a.Parent != b.Parent {
				continue
			}
			rb := r.Nodes[b.ID]
			if overlap(ra, rb) {
				t.Errorf("siblings %q %v and %q %v overlap", a.ID, ra, b.ID, rb)
			}
			alo, ahi := span(ra, g.Direction, true)
			blo, bhi := span(rb, g.Direction, true)
			if ahi > blo+tol && bhi > alo+tol { // side by side
				alo, ahi = span(ra, g.Direction, false)
				blo, bhi = span(rb, g.Direction, false)
				if gap := math.Max(blo-ahi, alo-bhi); gap < nodeGap-0.02 {
					t.Errorf("siblings %q and %q are %v apart, want at least %v", a.ID, b.ID, gap, nodeGap)
				}
			}
		}
	}

	var labels []Rect
	var labelOf []string
	for _, e := range g.Edges {
		path, ok := r.Edges[e.ID]
		if !ok {
			t.Fatalf("edge %q is missing", e.ID)
		}
		if len(path.Points) < 2 {
			t.Fatalf("edge %q has %d points", e.ID, len(path.Points))
		}
		ends := [2]struct {
			node, port, other string
			pt                Point
		}{{e.From, e.FromPort, e.To, path.Points[0]}, {e.To, e.ToPort, e.From, path.Points[len(path.Points)-1]}}
		for _, end := range ends {
			rect := r.Nodes[end.node]
			if !onBorder(end.pt, rect) {
				t.Errorf("edge %q: %v is not on the border of %q %v", e.ID, end.pt, end.node, rect)
			}
			// A port of a compound means nothing for an edge to a node inside that compound.
			if end.port == "" || inside(end.other, end.node) {
				continue
			}
			var off float64
			for _, pt := range byID[end.node].Ports {
				if pt.ID == end.port {
					off = pt.Offset
				}
			}
			var d float64
			if g.Direction == LeftRight {
				off = clamp(off, 0, rect.H)
				d = math.Hypot(math.Min(math.Abs(end.pt.X-rect.X), math.Abs(end.pt.X-rect.X-rect.W)), end.pt.Y-rect.Y-off)
			} else {
				off = clamp(off, 0, rect.W)
				d = math.Hypot(end.pt.X-rect.X-off, math.Min(math.Abs(end.pt.Y-rect.Y), math.Abs(end.pt.Y-rect.Y-rect.H)))
			}
			if d > tol {
				t.Errorf("edge %q: %v is %v away from port %q of %q %v", e.ID, end.pt, d, end.port, end.node, rect)
			}
		}
		for _, nd := range g.Nodes {
			if isParent[nd.ID] || nd.ID == e.From || nd.ID == e.To {
				continue
			}
			for i := 1; i < len(path.Points); i++ {
				if hits(path.Points[i-1], path.Points[i], r.Nodes[nd.ID]) {
					t.Errorf("edge %q runs through node %q %v: %v", e.ID, nd.ID, r.Nodes[nd.ID], path.Points)
					break
				}
			}
		}
		if e.LabelW == 0 && e.LabelH == 0 {
			if path.Label != (Rect{}) {
				t.Errorf("edge %q has no label but got a label box %v", e.ID, path.Label)
			}
			continue
		}
		if path.Label.W != e.LabelW || path.Label.H != e.LabelH {
			t.Errorf("edge %q: label box %v, want size %vx%v", e.ID, path.Label, e.LabelW, e.LabelH)
		}
		for _, nd := range g.Nodes {
			if !isParent[nd.ID] && overlap(path.Label, r.Nodes[nd.ID]) {
				t.Errorf("label of edge %q %v overlaps node %q %v", e.ID, path.Label, nd.ID, r.Nodes[nd.ID])
			}
		}
		for i, other := range labels {
			if overlap(path.Label, other) {
				t.Errorf("labels of edges %q %v and %q %v overlap", e.ID, path.Label, labelOf[i], other)
			}
		}
		labels, labelOf = append(labels, path.Label), append(labelOf, e.ID)
	}
}

func TestFixtures(t *testing.T) {
	for _, f := range fixtures() {
		t.Run(f.name, func(t *testing.T) {
			r, err := Layout(f.g)
			if err != nil {
				t.Fatal(err)
			}
			check(t, f.g, r)
			again, _ := Layout(f.g)
			if !reflect.DeepEqual(r, again) {
				t.Error("two runs gave different results")
			}
			if svg := DebugSVG(f.g, r); svg != DebugSVG(f.g, again) || !strings.HasPrefix(svg, "<svg ") {
				t.Error("two runs gave different SVG")
			}
			if !f.acyclic {
				return
			}
			for _, e := range f.g.Edges {
				if e.From == e.To {
					continue
				}
				pts := r.Edges[e.ID].Points
				for i := 1; i < len(pts); i++ {
					step := pts[i].Y - pts[i-1].Y
					if f.g.Direction == LeftRight {
						step = pts[i].X - pts[i-1].X
					}
					if step < 0 {
						t.Errorf("edge %q goes against the direction: %v", e.ID, pts)
					}
				}
				_, fromEnd := span(r.Nodes[e.From], f.g.Direction, true)
				toStart, _ := span(r.Nodes[e.To], f.g.Direction, true)
				if toStart <= fromEnd {
					t.Errorf("edge %q: %q is not in a later layer than %q", e.ID, e.To, e.From)
				}
			}
		})
	}
}

func TestEmptyAndSingle(t *testing.T) {
	r, err := Layout(Graph{})
	if err != nil || r.W != 2*margin || r.H != 2*margin || r.Nodes == nil || r.Edges == nil {
		t.Errorf("empty graph: %+v, %v", r, err)
	}
	r, _ = Layout(Graph{Nodes: boxes("a")})
	if want := (Rect{margin, margin, 120, 40}); r.Nodes["a"] != want || r.W != 120+2*margin || r.H != 40+2*margin {
		t.Errorf("single node: %+v", r)
	}
}

// The back edge of a cycle is drawn from its real source to its real target, and a
// self-loop comes back to its node.
func TestBackEdgeDirection(t *testing.T) {
	r, err := Layout(fixtures()[5].g) // cycle
	if err != nil {
		t.Fatal(err)
	}
	back := r.Edges["c>a"].Points
	if !onBorder(back[0], r.Nodes["c"]) || !onBorder(back[len(back)-1], r.Nodes["a"]) || back[0].Y <= back[len(back)-1].Y {
		t.Errorf("back edge c>a should run upward from c to a: %v", back)
	}
}

// Disconnected parts are packed into a block, not strung along one row.
func TestComponentsArePacked(t *testing.T) {
	var g Graph
	for i := 0; i < 16; i++ {
		g.Nodes = append(g.Nodes, box(fmt.Sprint("n", i)))
	}
	r, err := Layout(g)
	if err != nil {
		t.Fatal(err)
	}
	check(t, g, r)
	if ratio := r.W / r.H; ratio < 1 || ratio > 2.6 {
		t.Errorf("16 loose nodes take %vx%v, want roughly 16:10", r.W, r.H)
	}
	if first := r.Nodes["n0"]; first.X != margin || first.Y != margin {
		t.Errorf("the first box should be top-left, got %v", first)
	}
}

func crosses(a, b, c, d Point) bool {
	side := func(p, q, r Point) float64 { return (q.X-p.X)*(r.Y-p.Y) - (q.Y-p.Y)*(r.X-p.X) }
	return side(a, b, c)*side(a, b, d) < 0 && side(c, d, a)*side(c, d, b) < 0
}

func crossings(g Graph, r Result) int {
	n := 0
	for i, e := range g.Edges {
		p := r.Edges[e.ID].Points
		for _, f := range g.Edges[i+1:] {
			q := r.Edges[f.ID].Points
			for a := 1; a < len(p); a++ {
				for b := 1; b < len(q); b++ {
					if crosses(p[a-1], p[a], q[b-1], q[b]) {
						n++
					}
				}
			}
		}
	}
	return n
}

// Graphs that can be drawn without crossings must be, even when the input order is the
// worst one: a tree listed backwards, and a ladder with its rungs.
func TestNoNeedlessCrossings(t *testing.T) {
	var tree Graph
	for i := 14; i >= 0; i-- {
		tree.Nodes = append(tree.Nodes, box(fmt.Sprint("t", i)))
	}
	for i := 14; i >= 1; i-- {
		tree.Edges = append(tree.Edges, edge(fmt.Sprint("t", (i-1)/2), fmt.Sprint("t", i)))
	}
	ladder := Graph{Direction: LeftRight, Nodes: boxes("b4", "a4", "b3", "a3", "b2", "a2", "b1", "a1")}
	for i := 3; i >= 1; i-- {
		ladder.Edges = append(ladder.Edges,
			edge(fmt.Sprint("a", i), fmt.Sprint("b", i+1)),
			edge(fmt.Sprint("b", i), fmt.Sprint("b", i+1)),
			edge(fmt.Sprint("a", i), fmt.Sprint("a", i+1)))
	}
	for name, g := range map[string]Graph{"tree": tree, "ladder": ladder, "statechart": statechart()} {
		r, err := Layout(g)
		if err != nil {
			t.Fatal(err)
		}
		check(t, g, r)
		if n := crossings(g, r); n != 0 {
			t.Errorf("%s: %d crossings, want 0", name, n)
		}
	}
}

func TestInvalidInput(t *testing.T) {
	ab := boxes("a", "b")
	for name, g := range map[string]Graph{
		"unknown From":      {Nodes: ab, Edges: []Edge{edge("x", "a")}},
		"unknown To":        {Nodes: ab, Edges: []Edge{edge("a", "x")}},
		"unknown Parent":    {Nodes: []Node{{ID: "a", Parent: "x"}}},
		"unknown port":      {Nodes: ab, Edges: []Edge{{ID: "e", From: "a", To: "b", FromPort: "p"}}},
		"duplicate node":    {Nodes: boxes("a", "a")},
		"duplicate edge":    {Nodes: ab, Edges: []Edge{edge("a", "b"), edge("a", "b")}},
		"duplicate port":    {Nodes: []Node{{ID: "a", Ports: []Port{{ID: "p"}, {ID: "p"}}}}},
		"empty node ID":     {Nodes: []Node{{}}},
		"own parent":        {Nodes: []Node{{ID: "a", Parent: "a"}}},
		"parent cycle":      {Nodes: []Node{{ID: "a", Parent: "c"}, {ID: "b", Parent: "a"}, {ID: "c", Parent: "b"}, {ID: "d"}}},
		"negative width":    {Nodes: []Node{{ID: "a", W: -1}}},
		"negative header":   {Nodes: []Node{{ID: "a", HeaderH: -1}}},
		"NaN height":        {Nodes: []Node{{ID: "a", H: math.NaN()}}},
		"infinite width":    {Nodes: []Node{{ID: "a", W: math.Inf(1)}}},
		"NaN port":          {Nodes: []Node{{ID: "a", Ports: []Port{{ID: "p", Offset: math.NaN()}}}}},
		"negative label":    {Nodes: ab, Edges: []Edge{{ID: "e", From: "a", To: "b", LabelW: -1}}},
		"negative NodeGap":  {Nodes: ab, NodeGap: -1},
		"negative LayerGap": {Nodes: ab, LayerGap: -1},
		"NaN Padding":       {Nodes: ab, Padding: math.NaN()},
		"unknown direction": {Nodes: ab, Direction: 7},
	} {
		if r, err := Layout(g); err == nil {
			t.Errorf("%s: no error, got %+v", name, r)
		}
	}
}

// randomGraph makes a small graph with everything in it: nesting, edges across and into
// compounds, cycles, self-loops, parallel edges, labels, ports, odd sizes.
func randomGraph(rng *rand.Rand) Graph {
	g := Graph{Direction: Direction(rng.Intn(2))}
	if rng.Intn(4) == 0 {
		g.NodeGap, g.LayerGap, g.Padding = float64(1+rng.Intn(60)), float64(1+rng.Intn(90)), float64(1+rng.Intn(30))
	}
	n := 1 + rng.Intn(14)
	for i := 0; i < n; i++ {
		nd := Node{ID: fmt.Sprint("n", i), W: float64(rng.Intn(180)), H: float64(rng.Intn(120)), HeaderH: float64(rng.Intn(2) * 20)}
		if i > 0 && rng.Intn(3) == 0 {
			nd.Parent = fmt.Sprint("n", rng.Intn(i))
		}
		for p := rng.Intn(4); p > 0; p-- {
			nd.Ports = append(nd.Ports, Port{ID: fmt.Sprint("p", p), Offset: float64(rng.Intn(140) - 10)})
		}
		g.Nodes = append(g.Nodes, nd)
	}
	for i := rng.Intn(2*n + 1); i > 0; i-- {
		from, to := g.Nodes[rng.Intn(n)], g.Nodes[rng.Intn(n)]
		e := Edge{ID: fmt.Sprint("e", i), From: from.ID, To: to.ID}
		if rng.Intn(3) == 0 {
			e.LabelW, e.LabelH = float64(rng.Intn(90)), float64(rng.Intn(30))
		}
		if len(from.Ports) > 0 && rng.Intn(2) == 0 {
			e.FromPort = from.Ports[rng.Intn(len(from.Ports))].ID
		}
		if len(to.Ports) > 0 && rng.Intn(2) == 0 {
			e.ToPort = to.Ports[rng.Intn(len(to.Ports))].ID
		}
		g.Edges = append(g.Edges, e)
	}
	return g
}

func TestRandomGraphs(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 1500; i++ {
		g := randomGraph(rng)
		r, err := Layout(g)
		if err != nil {
			t.Fatalf("graph %d: %v\n%+v", i, err, g)
		}
		check(t, g, r)
		if again, _ := Layout(g); !reflect.DeepEqual(r, again) {
			t.Errorf("graph %d: two runs gave different results", i)
		}
		DebugSVG(g, r)
		if t.Failed() {
			t.Fatalf("graph %d: %+v", i, g)
		}
	}
}

// Whatever is passed in, a result or an error comes back: never a panic.
func TestGarbageDoesNotPanic(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	ids := []string{"", "a", "b", "c", "d", "zz"}
	sizes := []float64{0, 1, 50, 1e9, 1e308, -3, math.NaN(), math.Inf(1)}
	pick := func() string { return ids[rng.Intn(len(ids))] }
	size := func() float64 { return sizes[rng.Intn(len(sizes))] }
	for i := 0; i < 3000; i++ {
		g := Graph{Direction: Direction(rng.Intn(3)), NodeGap: size(), LayerGap: size(), Padding: size()}
		for j := rng.Intn(6); j > 0; j-- {
			g.Nodes = append(g.Nodes, Node{ID: pick(), W: size(), H: size(), Parent: pick(), HeaderH: size(), Ports: []Port{{ID: pick(), Offset: size()}}})
		}
		for j := rng.Intn(6); j > 0; j-- {
			g.Edges = append(g.Edges, Edge{ID: fmt.Sprint(j), From: pick(), To: pick(), FromPort: pick(), ToPort: pick(), LabelW: size(), LabelH: size()})
		}
		r, err := Layout(g)
		if err == nil {
			DebugSVG(g, r)
		}
		DebugSVG(g, Result{})
	}
	Smooth(nil, TopDown)
	Smooth([]Point{{1, 2}}, LeftRight)
	Smooth([]Point{{math.NaN(), 2}, {3, math.Inf(1)}, {1, 1}}, 9)
}

func TestSmooth(t *testing.T) {
	for _, c := range []struct {
		name string
		pts  []Point
		dir  Direction
		want string
	}{
		{"straight down", []Point{{10, 0}, {10, 50}}, TopDown, "M 10 0 L 10 50"},
		{"s-curve down", []Point{{10, 0}, {50, 40}}, TopDown, "M 10 0 C 10 20 50 20 50 40"},
		{"s-curve right", []Point{{0, 10}, {40, 50}}, LeftRight, "M 0 10 C 20 10 20 50 40 50"},
		{"sideways", []Point{{0, 10}, {40, 10}}, TopDown, "M 0 10 L 40 10"},
		{"through a layer", []Point{{0, 0}, {30, 20}, {30, 60}, {60, 80}}, TopDown, "M 0 0 C 0 10 30 10 30 20 L 30 60 C 30 70 60 70 60 80"},
		{"upward", []Point{{0, 80}, {30, 40}}, TopDown, "M 0 80 C 0 60 30 60 30 40"},
		{"loop", []Point{{0, 0}, {30, 0}, {30, 30}, {0, 30}}, TopDown, "M 0 0 C 10 0 20 0 25 5 C 30 10 30 20 25 25 C 20 30 10 30 0 30"},
	} {
		if got := Smooth(c.pts, c.dir); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// Not a test of anything: with LAYOUT_SVG_DIR set, it writes the drawing of every fixture
// there as an SVG file, to look at.
func TestWriteDebugSVG(t *testing.T) {
	dir := os.Getenv("LAYOUT_SVG_DIR")
	if dir == "" {
		return
	}
	for _, f := range fixtures() {
		r, err := Layout(f.g)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f.name+".svg"), []byte(DebugSVG(f.g, r)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
