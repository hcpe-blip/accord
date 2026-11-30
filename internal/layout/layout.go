// Package layout computes layered ("Sugiyama-style") drawings of directed graphs: boxes in
// layers, edges flowing along one direction, with labels, ports, self-loops and nested
// (compound) nodes. It is deterministic: the same input always gives the same output.
//
// How it works. Every compound node, and the drawing as a whole, is a container. Containers
// are laid out innermost first, each as a flat layered graph of its children (layered.go),
// so a compound node takes part in its parent's layout as one box of a known size. An edge
// is routed in the container that is the lowest common ancestor of its ends. Inside the
// compounds between that container and a real end, the edge is routed from the real box to
// the compound's border, and the point where it crosses the border becomes a fixed attach
// point one level up. The pieces are joined at the end.
package layout

import (
	"fmt"
	"math"
	"sort"
)

// Direction is the way the layers of a drawing follow each other.
type Direction int

const (
	TopDown   Direction = iota // layers stack downward; edges mostly flow top to bottom
	LeftRight                  // layers go left to right
)

// Graph is the input of Layout.
type Graph struct {
	Direction Direction
	Nodes     []Node
	Edges     []Edge
	NodeGap   float64 // minimum gap between neighbours in one layer. 0 means the default, 28
	LayerGap  float64 // minimum gap between layers. 0 means the default, 56
	Padding   float64 // space between a compound node's border and its children. 0 means the default, 16
}

// Node is a box. A node that is the Parent of another node is a compound node.
type Node struct {
	ID      string
	W, H    float64 // size of a leaf node. Ignored for a node that has children: its size is computed
	Parent  string  // ID of the compound node that contains this one, or ""
	HeaderH float64 // compound nodes only: height reserved at the top, inside the border, for a title
	Ports   []Port  // optional fixed attachment points for edges
}

// A Port is a fixed point on a node's border where edges attach.
// Offset is measured from the node's top edge in LeftRight graphs (the port sits on the
// left or right side, whichever faces the other end of the edge), and from the node's
// left edge in TopDown graphs (the port sits on the top or bottom side).
// An Offset outside the side is moved to the nearest corner.
type Port struct {
	ID     string
	Offset float64
}

// Edge is a directed connection between two nodes.
type Edge struct {
	ID               string
	From, To         string  // node IDs. May be equal (self-loop). May sit in different compound nodes
	FromPort, ToPort string  // optional port IDs on From and To
	LabelW, LabelH   float64 // size of the label's box. 0,0 means no label
}

type Point struct{ X, Y float64 }
type Rect struct{ X, Y, W, H float64 }

// Path is the drawing of one edge.
type Path struct {
	Points []Point // polyline from source to target. At least 2 points. The first lies on the source's border (or port), the last on the target's
	Label  Rect    // where the label box goes, absolute. Zero when the edge has no label
}

// Result is the output of Layout. All coordinates are absolute, in px, with (0,0) at the
// top-left of the drawing, rounded to 2 decimals.
type Result struct {
	W, H  float64         // size of the whole drawing, including a margin
	Nodes map[string]Rect // absolute top-left corner and size of every node, compound nodes included
	Edges map[string]Path
}

const (
	defaultNodeGap  = 28.0
	defaultLayerGap = 56.0
	defaultPadding  = 16.0
	margin          = 24.0 // around the whole drawing
)

// How an edge relates to the node tree.
const (
	kindMain    = iota // its ends sit in two different children of one container
	kindSelf           // From == To
	kindContain        // one end is a compound node that contains the other end
)

// What a container's layout does for an edge.
const (
	roleMain    = iota
	roleSelf    // a loop on one child
	roleSrcStub // from a child that holds the source, out to the container's border
	roleDstStub // from the container's border in to a child that holds the target
)

// piece is the part of an edge that one container routed, source end first, relative to
// that container's top-left corner.
type piece struct {
	cont     int // node index of the container; -1 is the whole drawing
	pts      []Point
	label    Rect
	hasLabel bool
}

type edgePlan struct {
	from, to     int
	fixed        [2]bool    // source, target: a port fixes the attach point
	off          [2]float64 // that port's offset
	exit         [2]float64 // where the edge last crossed a compound's border, as an offset along that side
	kind         int
	cont         int  // kindMain, kindSelf: the container that routes the edge
	a, b         int  // kindMain: the children of cont that hold the two ends
	reversed     bool // kindMain: drawn against the layer direction to break a cycle
	top          int  // kindContain: the compound end
	descIsTarget bool // kindContain: the edge runs from the compound to the node inside it
	main         piece
	src, dst     []piece // the pieces inside the compounds around each end, innermost first
}

type contEdge struct {
	edge, role int
	child      int // stubs: the child the edge leaves or enters through
	side       int // stubs: the border it crosses
}

type plan struct {
	g                          Graph
	nodeGap, layerGap, padding float64
	parent                     []int // -1 for a top-level node
	kids                       [][]int
	work                       [][]contEdge // both indexed by container+1, so 0 is the whole drawing
	depth                      []int
	size                       []Point // W in X, H in Y
	rel                        []Point // top-left corner, relative to the parent's
	local                      []int   // scratch: a node's index among its siblings
	edges                      []edgePlan
	rootSize                   Point
}

// Layout computes positions for every node and a path for every edge of g.
//
// It returns an error, and never panics, on invalid input: an unknown direction, an empty or
// duplicate node ID, a duplicate edge ID, an edge or Parent that names an unknown node, an
// edge that names an unknown port, a Parent cycle, or a negative or non-finite size or gap.
func Layout(g Graph) (Result, error) {
	p, err := newPlan(g)
	if err != nil {
		return Result{}, err
	}
	p.planEdges()
	// Innermost containers first: a compound's size must be known before its parent is laid out.
	order := make([]int, 0, len(g.Nodes))
	for i := range g.Nodes {
		if len(p.kids[i+1]) > 0 {
			order = append(order, i)
		}
	}
	sort.SliceStable(order, func(a, b int) bool { return p.depth[order[a]] > p.depth[order[b]] })
	for _, c := range order {
		p.layoutContainer(c)
	}
	p.layoutContainer(-1)
	return p.result(), nil
}

func validSize(v float64) bool { return v >= 0 && !math.IsInf(v, 0) } // false for NaN too

func newPlan(g Graph) (*plan, error) {
	if g.Direction != TopDown && g.Direction != LeftRight {
		return nil, fmt.Errorf("layout: unknown direction %d", g.Direction)
	}
	p := &plan{g: g, nodeGap: g.NodeGap, layerGap: g.LayerGap, padding: g.Padding}
	for _, gap := range []struct {
		name string
		v    *float64
		def  float64
	}{{"NodeGap", &p.nodeGap, defaultNodeGap}, {"LayerGap", &p.layerGap, defaultLayerGap}, {"Padding", &p.padding, defaultPadding}} {
		if !validSize(*gap.v) {
			return nil, fmt.Errorf("layout: %s must not be negative, got %v", gap.name, *gap.v)
		}
		if *gap.v == 0 {
			*gap.v = gap.def
		}
	}

	n := len(g.Nodes)
	index := make(map[string]int, n)
	ports := make([]map[string]float64, n)
	for i, nd := range g.Nodes {
		if nd.ID == "" {
			return nil, fmt.Errorf("layout: node %d has an empty ID", i)
		}
		if _, dup := index[nd.ID]; dup {
			return nil, fmt.Errorf("layout: duplicate node ID %q", nd.ID)
		}
		index[nd.ID] = i
		if !validSize(nd.W) || !validSize(nd.H) || !validSize(nd.HeaderH) {
			return nil, fmt.Errorf("layout: node %q has a negative or non-finite size", nd.ID)
		}
		ports[i] = make(map[string]float64, len(nd.Ports))
		for _, pt := range nd.Ports {
			if _, dup := ports[i][pt.ID]; dup {
				return nil, fmt.Errorf("layout: node %q has duplicate port ID %q", nd.ID, pt.ID)
			}
			if math.IsNaN(pt.Offset) || math.IsInf(pt.Offset, 0) {
				return nil, fmt.Errorf("layout: port %q of node %q has a non-finite offset", pt.ID, nd.ID)
			}
			ports[i][pt.ID] = pt.Offset
		}
	}

	p.parent = make([]int, n)
	p.kids = make([][]int, n+1)
	p.work = make([][]contEdge, n+1)
	for i, nd := range g.Nodes {
		p.parent[i] = -1
		if nd.Parent != "" {
			j, ok := index[nd.Parent]
			if !ok {
				return nil, fmt.Errorf("layout: node %q has unknown parent %q", nd.ID, nd.Parent)
			}
			p.parent[i] = j
		}
		p.kids[p.parent[i]+1] = append(p.kids[p.parent[i]+1], i)
	}
	p.depth = make([]int, n)
	for i := range p.depth {
		p.depth[i] = -1
	}
	var path []int
	for i := range g.Nodes {
		path = path[:0]
		j := i
		for j >= 0 && p.depth[j] < 0 {
			if len(path) > n {
				return nil, fmt.Errorf("layout: node %q is its own ancestor", g.Nodes[i].ID)
			}
			path = append(path, j)
			j = p.parent[j]
		}
		d := -1
		if j >= 0 {
			d = p.depth[j]
		}
		for k := len(path) - 1; k >= 0; k-- {
			d++
			p.depth[path[k]] = d
		}
	}

	p.size = make([]Point, n)
	p.rel = make([]Point, n)
	p.local = make([]int, n)
	for i, nd := range g.Nodes {
		p.size[i] = Point{nd.W, nd.H}
	}

	p.edges = make([]edgePlan, len(g.Edges))
	seen := make(map[string]bool, len(g.Edges))
	for i, e := range g.Edges {
		if seen[e.ID] {
			return nil, fmt.Errorf("layout: duplicate edge ID %q", e.ID)
		}
		seen[e.ID] = true
		if !validSize(e.LabelW) || !validSize(e.LabelH) {
			return nil, fmt.Errorf("layout: edge %q has a negative or non-finite label size", e.ID)
		}
		ep := &p.edges[i]
		for end, ref := range [2][2]string{{e.From, e.FromPort}, {e.To, e.ToPort}} {
			ni, ok := index[ref[0]]
			if !ok {
				return nil, fmt.Errorf("layout: edge %q names unknown node %q", e.ID, ref[0])
			}
			if end == 0 {
				ep.from = ni
			} else {
				ep.to = ni
			}
			if ref[1] != "" {
				off, ok := ports[ni][ref[1]]
				if !ok {
					return nil, fmt.Errorf("layout: edge %q names unknown port %q of node %q", e.ID, ref[1], ref[0])
				}
				ep.fixed[end], ep.off[end] = true, off
			}
		}
	}
	return p, nil
}

// planEdges decides, for every edge, which container routes it and through which compound
// borders it has to pass on the way.
func (p *plan) planEdges() {
	n := len(p.g.Nodes)
	mains := make([][]int, n+1)
	for i := range p.edges {
		e := &p.edges[i]
		a, b := e.from, e.to
		if a == b {
			e.kind, e.cont = kindSelf, p.parent[a]
			continue
		}
		for p.depth[a] > p.depth[b] {
			a = p.parent[a]
		}
		for p.depth[b] > p.depth[a] {
			b = p.parent[b]
		}
		if a == b {
			e.kind, e.top, e.descIsTarget = kindContain, a, a == e.from
			continue
		}
		for p.parent[a] != p.parent[b] {
			a, b = p.parent[a], p.parent[b]
		}
		e.kind, e.cont, e.a, e.b = kindMain, p.parent[a], a, b
		mains[e.cont+1] = append(mains[e.cont+1], i)
	}

	// Which edges run against the direction depends only on how the containers' children are
	// connected, so it can be settled before anything is laid out. The compounds around an
	// end need it: it tells on which side the edge leaves them.
	for c, list := range mains {
		if len(list) == 0 {
			continue
		}
		for j, k := range p.kids[c] {
			p.local[k] = j
		}
		from, to := make([]int, len(list)), make([]int, len(list))
		for j, ei := range list {
			from[j], to[j] = p.local[p.edges[ei].a], p.local[p.edges[ei].b]
		}
		for j, back := range backEdges(len(p.kids[c]), from, to) {
			p.edges[list[j]].reversed = back
		}
	}

	add := func(cont int, ce contEdge) { p.work[cont+1] = append(p.work[cont+1], ce) }
	stubs := func(ei, x, stop, role, side int) {
		for ; p.parent[x] != stop; x = p.parent[x] {
			add(p.parent[x], contEdge{edge: ei, role: role, child: x, side: side})
		}
	}
	for i := range p.edges {
		e := &p.edges[i]
		switch e.kind {
		case kindSelf:
			add(e.cont, contEdge{edge: i, role: roleSelf})
		case kindMain:
			srcSide, dstSide := sideSouth, sideNorth
			if e.reversed {
				srcSide, dstSide = sideNorth, sideSouth
			}
			stubs(i, e.from, e.cont, roleSrcStub, srcSide)
			add(e.cont, contEdge{edge: i, role: roleMain})
			stubs(i, e.to, e.cont, roleDstStub, dstSide)
		case kindContain:
			// The edge is drawn inside the compound end: from its upstream border down to the
			// node inside, or from that node down to its downstream border.
			if e.descIsTarget {
				stubs(i, e.to, p.parent[e.top], roleDstStub, sideNorth)
			} else {
				stubs(i, e.from, p.parent[e.top], roleSrcStub, sideSouth)
			}
		}
	}
}

// along is the coordinate that runs along a layer: the one ports and attach points are
// measured in.
func (p *plan) along(pt Point) float64 {
	if p.g.Direction == LeftRight {
		return pt.Y
	}
	return pt.X
}

// endAt describes where edge e's source (end 0) or target (end 1) attaches to node x, which
// is that end itself or a compound around it.
func (p *plan) endAt(e *edgePlan, end, x int) fend {
	fe := fend{node: p.local[x]}
	real := e.from
	if end == 1 {
		real = e.to
	}
	switch {
	case x != real:
		fe.fixed, fe.off = true, e.exit[end]
	case e.fixed[end]:
		fe.fixed, fe.off = true, e.off[end]
	}
	return fe
}

func (p *plan) layoutContainer(c int) {
	kids := p.kids[c+1]
	fg := &fgraph{dir: p.g.Direction, nodeGap: p.nodeGap, layerGap: p.layerGap}
	for j, k := range kids {
		p.local[k] = j
		fg.nodes = append(fg.nodes, fnode{p.size[k].X, p.size[k].Y})
	}
	work := p.work[c+1]
	for _, ce := range work {
		e := &p.edges[ce.edge]
		ge := &p.g.Edges[ce.edge]
		fe := fedge{lw: ge.LabelW, lh: ge.LabelH}
		switch ce.role {
		case roleMain:
			fe.from, fe.to, fe.reversed = p.endAt(e, 0, e.a), p.endAt(e, 1, e.b), e.reversed
		case roleSelf:
			fe.from, fe.to = p.endAt(e, 0, e.from), p.endAt(e, 1, e.from)
		case roleSrcStub:
			fe.from, fe.to = p.endAt(e, 0, ce.child), fend{node: -1, side: ce.side}
		case roleDstStub:
			fe.from, fe.to = fend{node: -1, side: ce.side}, p.endAt(e, 1, ce.child)
		}
		if (ce.role == roleSrcStub || ce.role == roleDstStub) && !(e.kind == kindContain && e.top == c) {
			fe.lw, fe.lh = 0, 0 // the label goes where the edge's main part is routed
		}
		fg.edges = append(fg.edges, fe)
	}
	fg.layout()

	var origin Point
	if c >= 0 {
		origin = Point{p.padding, p.padding + p.g.Nodes[c].HeaderH}
		p.size[c] = Point{fg.w + 2*p.padding, fg.h + 2*p.padding + p.g.Nodes[c].HeaderH}
	} else {
		p.rootSize = Point{fg.w, fg.h}
	}
	for j, k := range kids {
		p.rel[k] = Point{fg.pos[j].X + origin.X, fg.pos[j].Y + origin.Y}
	}
	for j, ce := range work {
		fe := &fg.edges[j]
		pc := piece{cont: c, pts: fe.pts, hasLabel: fe.hasLabel}
		for k := range pc.pts {
			pc.pts[k].X += origin.X
			pc.pts[k].Y += origin.Y
		}
		if fe.hasLabel {
			pc.label = Rect{fe.label.X + origin.X, fe.label.Y + origin.Y, fe.label.W, fe.label.H}
		}
		e := &p.edges[ce.edge]
		switch ce.role {
		case roleSrcStub:
			e.exit[0] = p.along(pc.pts[len(pc.pts)-1])
			e.src = append(e.src, pc)
		case roleDstStub:
			e.exit[1] = p.along(pc.pts[0])
			e.dst = append(e.dst, pc)
		default:
			e.main = pc
		}
	}
}

func (p *plan) result() Result {
	n := len(p.g.Nodes)
	abs := make([]Point, n)
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return p.depth[order[a]] < p.depth[order[b]] })
	for _, i := range order {
		base := Point{margin, margin}
		if p.parent[i] >= 0 {
			base = abs[p.parent[i]]
		}
		abs[i] = Point{base.X + p.rel[i].X, base.Y + p.rel[i].Y}
	}
	origin := func(cont int) Point {
		if cont < 0 {
			return Point{margin, margin}
		}
		return abs[cont]
	}

	res := Result{
		W:     round2(p.rootSize.X + 2*margin),
		H:     round2(p.rootSize.Y + 2*margin),
		Nodes: make(map[string]Rect, n),
		Edges: make(map[string]Path, len(p.edges)),
	}
	for i, nd := range p.g.Nodes {
		res.Nodes[nd.ID] = Rect{round2(abs[i].X), round2(abs[i].Y), round2(p.size[i].X), round2(p.size[i].Y)}
	}
	for i := range p.edges {
		e := &p.edges[i]
		var pts []Point
		var label *piece
		// Joins the pieces. Where two meet, the inner one ends on the inside of a compound's
		// border and the outer one starts on the border itself, straight across the padding:
		// the inner point is dropped. cut says which end of the piece that is.
		join := func(pc *piece, cutFirst, cutLast bool) {
			o := origin(pc.cont)
			q := pc.pts
			if cutFirst {
				q = q[1:]
			}
			if cutLast {
				q = q[:len(q)-1]
			}
			for _, pt := range q {
				pts = append(pts, Point{pt.X + o.X, pt.Y + o.Y})
			}
			if pc.hasLabel {
				label = pc
			}
		}
		for j := range e.src {
			join(&e.src[j], false, true)
		}
		if e.kind == kindContain {
			// The last stub ends inside the compound end's border: carry it across the padding.
			var s *piece
			if e.descIsTarget {
				s = &e.dst[len(e.dst)-1]
			} else {
				s = &e.src[len(e.src)-1]
			}
			o, t := origin(s.cont), abs[e.top]
			pt := s.pts[0]
			if !e.descIsTarget {
				pt = s.pts[len(s.pts)-1]
				t = Point{t.X + p.size[e.top].X, t.Y + p.size[e.top].Y}
			}
			if p.g.Direction == LeftRight {
				pts = append(pts, Point{t.X, pt.Y + o.Y})
			} else {
				pts = append(pts, Point{pt.X + o.X, t.Y})
			}
		} else {
			join(&e.main, false, false)
		}
		for j := len(e.dst) - 1; j >= 0; j-- {
			join(&e.dst[j], true, false)
		}
		if e.kind != kindSelf {
			pts = straighten(pts)
		}
		path := Path{Points: make([]Point, len(pts))}
		for j, pt := range pts {
			path.Points[j] = Point{round2(pt.X), round2(pt.Y)}
		}
		if label != nil {
			o := origin(label.cont)
			path.Label = Rect{round2(label.label.X + o.X), round2(label.label.Y + o.Y), round2(label.label.W), round2(label.label.H)}
		}
		res.Edges[p.g.Edges[i].ID] = path
	}
	return res
}

// straighten drops repeated points and points in the middle of a horizontal or vertical run.
func straighten(pts []Point) []Point {
	const eps = 1e-6
	out := pts[:0:0]
	for _, pt := range pts {
		if k := len(out); k > 0 && math.Abs(out[k-1].X-pt.X) < eps && math.Abs(out[k-1].Y-pt.Y) < eps {
			continue
		}
		if k := len(out); k > 1 {
			a, b := out[k-2], out[k-1]
			sameX := math.Abs(a.X-b.X) < eps && math.Abs(b.X-pt.X) < eps && (b.Y-a.Y)*(pt.Y-b.Y) > 0
			sameY := math.Abs(a.Y-b.Y) < eps && math.Abs(b.Y-pt.Y) < eps && (b.X-a.X)*(pt.X-b.X) > 0
			if sameX || sameY {
				out[k-1] = pt
				continue
			}
		}
		out = append(out, pt)
	}
	if len(out) == 1 {
		out = append(out, out[0])
	}
	return out
}

func round2(v float64) float64 {
	r := math.Round(v*100) / 100
	if r == 0 {
		return 0 // not -0
	}
	return r
}

func clamp(v, lo, hi float64) float64 {
	if v > hi {
		v = hi
	}
	if v < lo {
		v = lo
	}
	return v
}
