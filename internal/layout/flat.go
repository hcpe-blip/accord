package layout

import "sort"

// A flat graph is one container's children and the edges routed among them. layout()
// splits it into connected components, draws each as a layered graph, and packs them.

type fnode struct{ w, h float64 }

// The two borders of a container an edge can cross. North is where the layers start: the
// top in TopDown, the left in LeftRight.
const (
	sideNorth = iota + 1
	sideSouth
)

type fend struct {
	node  int     // index into nodes, or -1 when this end is the container's border
	side  int     // which border, when node is -1
	off   float64 // when fixed: the attach point, measured along the layer from the node's corner
	fixed bool
}

type fedge struct {
	from, to fend
	lw, lh   float64 // label size
	reversed bool    // route from `to` down to `from`

	// Set by layout, relative to the container's content:
	pts      []Point // from the `from` end to the `to` end
	label    Rect
	hasLabel bool
}

func (e *fedge) labelled() bool { return e.lw > 0 || e.lh > 0 }

type fgraph struct {
	dir               Direction
	nodeGap, layerGap float64
	nodes             []fnode
	edges             []fedge

	// Set by layout:
	pos  []Point // top-left corner of every node
	w, h float64 // size of the content
}

func (fg *fgraph) layout() {
	n := len(fg.nodes)
	fg.pos = make([]Point, n)
	if n == 0 {
		return
	}
	// The layered code only knows top-down. A left-to-right drawing is a top-down one with
	// x and y swapped, before and after.
	lr := fg.dir == LeftRight
	if lr {
		for i := range fg.nodes {
			fg.nodes[i].w, fg.nodes[i].h = fg.nodes[i].h, fg.nodes[i].w
		}
		for i := range fg.edges {
			fg.edges[i].lw, fg.edges[i].lh = fg.edges[i].lh, fg.edges[i].lw
		}
	}

	// Components. Edges that cross the container's border must all reach the same border,
	// so with any of those the container stays in one piece.
	comp := make([]int, n)
	adj := make([][]int, n)
	whole := false
	for i := range fg.edges {
		a, b := fg.edges[i].from.node, fg.edges[i].to.node
		if a < 0 || b < 0 {
			whole = true
		} else if a != b {
			adj[a] = append(adj[a], b)
			adj[b] = append(adj[b], a)
		}
	}
	nc := 1
	if !whole {
		for i := range comp {
			comp[i] = -1
		}
		nc = 0
		var stack []int
		for s := 0; s < n; s++ {
			if comp[s] >= 0 {
				continue
			}
			comp[s] = nc
			stack = append(stack[:0], s)
			for len(stack) > 0 {
				v := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				for _, w := range adj[v] {
					if comp[w] < 0 {
						comp[w] = nc
						stack = append(stack, w)
					}
				}
			}
			nc++
		}
	}
	parts := make([]layered, nc)
	local := make([]int, n)
	for i := 0; i < n; i++ {
		part := &parts[comp[i]]
		local[i] = len(part.nodes)
		part.nodes = append(part.nodes, i)
	}
	for i := range fg.edges {
		x := fg.edges[i].from.node
		if x < 0 {
			x = fg.edges[i].to.node
		}
		parts[comp[x]].edges = append(parts[comp[x]].edges, i)
	}

	boxes := make([]Point, nc)
	for c := range parts {
		part := &parts[c]
		part.fg, part.local = fg, local
		part.run()
		boxes[c] = Point{part.w, part.h}
		if lr {
			boxes[c] = Point{part.h, part.w}
		}
	}
	var offs []Point
	offs, fg.w, fg.h = pack(boxes, max(fg.nodeGap, 0.75*fg.layerGap))
	for c := range parts {
		o := offs[c]
		place := func(pt *Point) {
			if lr {
				pt.X, pt.Y = pt.Y, pt.X
			}
			pt.X += o.X
			pt.Y += o.Y
		}
		for _, v := range parts[c].nodes {
			place(&fg.pos[v])
		}
		for _, ei := range parts[c].edges {
			e := &fg.edges[ei]
			for k := range e.pts {
				place(&e.pts[k])
			}
			if e.hasLabel {
				corner := Point{e.label.X, e.label.Y}
				place(&corner)
				if lr {
					e.label.W, e.label.H = e.label.H, e.label.W
				}
				e.label.X, e.label.Y = corner.X, corner.Y
			}
		}
	}
}

// pack arranges boxes in rows, largest first, and returns each box's corner and the size
// of the block. Of the row widths that put a whole number of the first boxes in the first
// row, it takes the one whose block needs the smallest 16:10 screen. Within a row, small
// boxes stack in columns next to the tall ones.
func pack(boxes []Point, gap float64) (offs []Point, w, h float64) {
	n := len(boxes)
	offs = make([]Point, n)
	if n == 1 {
		return offs, boxes[0].X, boxes[0].Y
	}
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		return boxes[idx[a]].X*boxes[idx[a]].Y > boxes[idx[b]].X*boxes[idx[b]].Y
	})
	const eps = 1e-9
	try := func(limit float64, out []Point) (w, h float64) {
		x, y, rowH := 0.0, 0.0, 0.0
		for i := 0; i < n; {
			b := boxes[idx[i]]
			if x > 0 && x+b.X > limit+eps {
				x, y, rowH = 0, y+rowH+gap, 0
			}
			out[idx[i]] = Point{x, y}
			rowH = max(rowH, b.Y)
			colW, bottom := b.X, y+b.Y
			for i++; i < n; i++ {
				c := boxes[idx[i]]
				if c.X > colW+eps || bottom+gap+c.Y > y+rowH+eps {
					break
				}
				out[idx[i]] = Point{x, bottom + gap}
				bottom += gap + c.Y
			}
			w = max(w, x+colW)
			x += colW + gap
		}
		return w, y + rowH
	}
	best, bestScore, limit := 0.0, 0.0, -gap
	for i := range idx {
		limit += boxes[idx[i]].X + gap
		tw, th := try(limit, offs)
		if score := max(tw/16, th/10); i == 0 || score < bestScore-eps {
			best, bestScore = limit, score
		}
	}
	w, h = try(best, offs)
	return offs, w, h
}
