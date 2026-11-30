package layout

import (
	"math"
	"sort"
)

// The layered drawing of one connected component, always top-down: layers stack along y,
// nodes of a layer are ordered along x. The steps are the classic ones:
//
//	rank        network simplex puts every node in a layer (rank.go)
//	            long edges become chains of dummy nodes, one per layer; a label is a dummy
//	            of the label's size
//	order       barycenter sweeps and neighbour swaps reduce crossings
//	positionX   Brandes-Köpf: four aligned layouts, averaged (position.go)
//	route       edges go straight through layers and bend only between them

type nodeKind uint8

const (
	kReal  nodeKind = iota
	kDummy          // a long edge passing through a layer
	kLabel          // an edge's label
	kStub           // where an edge crosses the container's border
)

type lnode struct {
	kind       nodeKind
	w, h       float64
	extL, extR float64 // room taken left and right of the centre
	minBand    float64 // least thickness of the node's layer (self-loops need height)
	below      float64 // room kept free under the node's layer (self-loops between ports)
	rank       int
	order      int
	x, y       float64 // centre x, top y
	in, out    []int   // segments to the layer above, to the layer below
}

// lseg is the part of an edge between two neighbouring layers.
type lseg struct {
	edge       int     // index into edges
	u, v       int     // upper node, lower node
	du, dv     float64 // attach point on each, measured from the node's centre
	fu, fv     bool    // the attach point is fixed (a port, or a border crossing one level down)
	offU, offV float64 // the fixed attach point, measured from the node's left edge
}

type layered struct {
	fg    *fgraph
	local []int // fgraph node -> index in nodes
	nodes []int // fgraph node of every real node. Real nodes come first in ln, in this order
	edges []int // fgraph edges of this component

	ln     []lnode
	segs   []lseg
	chains [][]int // per edge: its nodes from the upper end to the lower end. nil for a self-loop
	first  []int   // per edge: its first segment. The segments of a chain are consecutive
	flip   []bool  // per edge: the chain runs against the edge
	late   []bool  // per segment: the first or last of an edge that spans more layers than it must
	moved  []moved // what follow did, to undo where it did not help
	loops  [][]int // per real node: its self-loops, as indices into edges
	shape  []loopShape
	layers [][]int
	double bool // some edge has a label: every edge spans two ranks and the odd ones hold labels

	edgeGap             float64
	bandY, bandH, exitY []float64 // per layer: top, thickness, and bottom including the room kept under it
	w, h                float64
}

const (
	attachStep = 16.0 // most space between two edges on one side of a node
	loopReach  = 22.0 // how far a self-loop sticks out of its node
)

type loopShape struct {
	port   bool    // between ports: hangs under the node. Otherwise it sits to the right
	start  float64 // right loop: where its room begins, from the node's right border
	half   float64 // right loop: half its height
	depth  float64 // port loop: how far it hangs down
	labelY float64 // port loop: top of the label, from the node's bottom border
}

func (L *layered) run() {
	L.edgeGap = max(L.fg.nodeGap/2, 6)
	L.rank()
	L.order()
	L.reserveLoops()
	L.attach()
	L.follow()
	L.positionX()
	L.unfollow()
	L.settle()
	L.positionY()
	L.route()
	L.finish()
}

func (L *layered) addNode(nd lnode) int {
	L.ln = append(L.ln, nd)
	return len(L.ln) - 1
}

// rank assigns layers and builds the chains.
func (L *layered) rank() {
	fg := L.fg
	m := len(L.nodes)
	L.ln = make([]lnode, m)
	for i, ni := range L.nodes {
		nd := fg.nodes[ni]
		L.ln[i] = lnode{kind: kReal, w: nd.w, h: nd.h, extL: nd.w / 2, extR: nd.w / 2}
	}
	L.loops = make([][]int, m)
	L.flip = make([]bool, len(L.edges))

	// Every edge as (upper, lower). top and bottom stand for the container's two borders.
	top, bottom := m, m+1
	up, lo := make([]int, len(L.edges)), make([]int, len(L.edges))
	hasTop, hasBottom := false, false
	for i, ei := range L.edges {
		e := &fg.edges[ei]
		switch {
		case e.from.node < 0 || e.to.node < 0:
			inner, side := e.to, e.from.side
			if e.to.node < 0 {
				inner, side = e.from, e.to.side
			}
			if side == sideNorth {
				up[i], lo[i], hasTop = top, L.local[inner.node], true
			} else {
				up[i], lo[i], hasBottom = L.local[inner.node], bottom, true
			}
			L.flip[i] = (e.from.node < 0) != (side == sideNorth)
		case e.from.node == e.to.node:
			up[i], lo[i] = -1, -1
			x := L.local[e.from.node]
			L.loops[x] = append(L.loops[x], i)
			continue
		default:
			up[i], lo[i] = L.local[e.from.node], L.local[e.to.node]
			if e.reversed {
				up[i], lo[i], L.flip[i] = lo[i], up[i], true
			}
		}
		if e.labelled() {
			L.double = true
		}
	}
	// The caller has already broken the cycles. Ranking must never see one, so make sure.
	for i, back := range backEdges(m+2, up, lo) {
		if back {
			up[i], lo[i], L.flip[i] = lo[i], up[i], !L.flip[i]
		}
	}

	step := 1
	if L.double {
		step = 2
	}
	var es []nsEdge
	merged := make(map[[2]int]int)
	add := func(u, v, weight int) {
		if j, ok := merged[[2]int{u, v}]; ok {
			es[j].weight += weight
			return
		}
		merged[[2]int{u, v}] = len(es)
		es = append(es, nsEdge{u, v, step, weight})
	}
	for i := range L.edges {
		if up[i] >= 0 {
			add(up[i], lo[i], 1)
		}
	}
	for x := 0; x < m; x++ {
		if hasTop {
			add(top, x, 0)
		}
		if hasBottom {
			add(x, bottom, 0)
		}
	}
	rank := networkSimplex(m+2, es)
	minR, maxR := rank[0], rank[0]
	for x := 1; x < m; x++ {
		minR, maxR = min(minR, rank[x]), max(maxR, rank[x])
	}
	rank[bottom] = maxR + step
	if hasTop {
		minR -= step
	}
	rank[top] = minR
	for x := 0; x < m; x++ {
		L.ln[x].rank = rank[x] - minR
	}

	L.chains = make([][]int, len(L.edges))
	L.first = make([]int, len(L.edges))
	for i, ei := range L.edges {
		if up[i] < 0 {
			continue
		}
		e := &fg.edges[ei]
		upEnd, loEnd := e.from, e.to
		if L.flip[i] {
			upEnd, loEnd = e.to, e.from
		}
		a, b := up[i], lo[i]
		if a == top {
			a = L.addNode(lnode{kind: kStub, rank: rank[top] - minR})
		}
		if b == bottom {
			b = L.addNode(lnode{kind: kStub, rank: rank[bottom] - minR})
		}
		ra, rb := L.ln[a].rank, L.ln[b].rank
		// The label goes in the odd layer nearest the middle of the edge.
		labelRank := -1
		if e.labelled() {
			mid := (rb - ra) / 2
			if mid%2 == 0 {
				mid--
			}
			labelRank = ra + max(mid, 1)
		}
		chain := []int{a}
		L.first[i] = len(L.segs)
		link := func(u, v int) {
			L.ln[u].out = append(L.ln[u].out, len(L.segs))
			L.ln[v].in = append(L.ln[v].in, len(L.segs))
			L.segs = append(L.segs, lseg{edge: i, u: u, v: v})
		}
		for r := ra + 1; r < rb; r++ {
			nd := lnode{kind: kDummy, rank: r}
			if r == labelRank {
				nd = lnode{kind: kLabel, rank: r, w: e.lw, h: e.lh, extL: e.lw / 2, extR: e.lw / 2}
			}
			d := L.addNode(nd)
			link(chain[len(chain)-1], d)
			chain = append(chain, d)
		}
		link(chain[len(chain)-1], b)
		L.chains[i] = append(chain, b)
		L.late = append(L.late, make([]bool, len(chain))...)
		if len(chain) > step {
			L.late[L.first[i]], L.late[len(L.segs)-1] = true, true
		}
		if s := &L.segs[L.first[i]]; upEnd.node >= 0 && upEnd.fixed {
			s.fu, s.offU = true, upEnd.off
		}
		if s := &L.segs[len(L.segs)-1]; loEnd.node >= 0 && loEnd.fixed {
			s.fv, s.offV = true, loEnd.off
		}
	}

	nr := 0
	for i := range L.ln {
		nr = max(nr, L.ln[i].rank+1)
	}
	L.layers = make([][]int, nr)
}

// key is where a segment's upper (or lower) end sits in its layer, for comparing with other
// segments: the node's place, plus the port's place on the node.
func (L *layered) key(s int, upper bool) float64 {
	sg := &L.segs[s]
	v, fixed, off := sg.v, sg.fv, sg.offV
	if upper {
		v, fixed, off = sg.u, sg.fu, sg.offU
	}
	nd := &L.ln[v]
	if !fixed || nd.w <= 0 {
		return float64(nd.order) + 0.5
	}
	return float64(nd.order) + 0.1 + 0.8*clamp(off/nd.w, 0, 1)
}

func (L *layered) setOrder(layers [][]int) {
	for r, layer := range layers {
		L.layers[r] = append(L.layers[r][:0], layer...)
		for j, v := range layer {
			L.ln[v].order = j
		}
	}
}

// order sorts the nodes of every layer so that few edges cross.
func (L *layered) order() {
	// Start from a depth-first walk from the top: it already untangles trees.
	byRank := make([]int, len(L.ln))
	for i := range byRank {
		byRank[i] = i
	}
	sort.SliceStable(byRank, func(a, b int) bool { return L.ln[byRank[a]].rank < L.ln[byRank[b]].rank })
	seen := make([]bool, len(L.ln))
	var stack []int
	for _, s := range byRank {
		stack = append(stack[:0], s)
		for len(stack) > 0 {
			v := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if seen[v] {
				continue
			}
			seen[v] = true
			nd := &L.ln[v]
			nd.order = len(L.layers[nd.rank])
			L.layers[nd.rank] = append(L.layers[nd.rank], v)
			for j := len(nd.out) - 1; j >= 0; j-- {
				stack = append(stack, L.segs[nd.out[j]].v)
			}
		}
	}

	clone := func() [][]int {
		c := make([][]int, len(L.layers))
		for r := range c {
			c[r] = append([]int(nil), L.layers[r]...)
		}
		return c
	}
	best, bestCross := clone(), L.crossings()
	for i, stale := 0, 0; stale < 4 && bestCross > 0; i, stale = i+1, stale+1 {
		L.sweep(i%2 == 0, i%4 >= 2)
		L.transpose()
		if c := L.crossings(); c < bestCross {
			best, bestCross, stale = clone(), c, 0
		}
	}
	L.setOrder(best)
}

// sweep walks the layers down (or up) and sorts each by where its nodes' neighbours in the
// layer before sit. Nodes without such neighbours keep their place. reverseTies flips nodes
// that tie, which gets some orderings unstuck.
func (L *layered) sweep(down, reverseTies bool) {
	nr := len(L.layers)
	var bary []float64
	var movable []int
	for k := 1; k < nr; k++ {
		r := k
		if !down {
			r = nr - 1 - k
		}
		layer := L.layers[r]
		bary, movable = bary[:0], movable[:0]
		for j, v := range layer {
			segs := L.ln[v].in
			if !down {
				segs = L.ln[v].out
			}
			sum := 0.0
			for _, s := range segs {
				sum += L.key(s, down)
			}
			if len(segs) > 0 {
				sum /= float64(len(segs))
				movable = append(movable, j)
			}
			bary = append(bary, sum)
		}
		slots := append([]int(nil), movable...)
		sort.SliceStable(movable, func(a, b int) bool {
			if bary[movable[a]] != bary[movable[b]] {
				return bary[movable[a]] < bary[movable[b]]
			}
			return reverseTies && movable[a] > movable[b]
		})
		sorted := append([]int(nil), layer...)
		for j, slot := range slots {
			sorted[slot] = layer[movable[j]]
		}
		for j, v := range sorted {
			layer[j] = v
			L.ln[v].order = j
		}
	}
}

// transpose swaps neighbours in a layer as long as that removes crossings.
func (L *layered) transpose() {
	count := func(a, b []int, upper bool) (ab, ba int) {
		for _, s := range a {
			ks := L.key(s, upper)
			for _, t := range b {
				if kt := L.key(t, upper); ks > kt {
					ab++
				} else if ks < kt {
					ba++
				}
			}
		}
		return
	}
	for round, improved := 0, true; improved && round < 20; round++ {
		improved = false
		for _, layer := range L.layers {
			for j := 0; j+1 < len(layer); j++ {
				v, w := &L.ln[layer[j]], &L.ln[layer[j+1]]
				ab1, ba1 := count(v.in, w.in, true)
				ab2, ba2 := count(v.out, w.out, false)
				if ba1+ba2 < ab1+ab2 {
					layer[j], layer[j+1] = layer[j+1], layer[j]
					v.order, w.order = w.order, v.order
					improved = true
				}
			}
		}
	}
}

// crossings counts the pairs of segments that cross between neighbouring layers.
func (L *layered) crossings() int {
	total := 0
	type ends struct{ a, b float64 }
	var pairs []ends
	var keys, tmp []float64
	for _, layer := range L.layers {
		pairs = pairs[:0]
		for _, v := range layer {
			for _, s := range L.ln[v].out {
				pairs = append(pairs, ends{L.key(s, true), L.key(s, false)})
			}
		}
		sort.Slice(pairs, func(i, j int) bool {
			if pairs[i].a != pairs[j].a {
				return pairs[i].a < pairs[j].a
			}
			return pairs[i].b < pairs[j].b
		})
		keys = keys[:0]
		for _, p := range pairs {
			keys = append(keys, p.b)
		}
		tmp = append(tmp[:0], keys...)
		total += inversions(keys, tmp)
	}
	return total
}

// inversions sorts a and returns the number of pairs that were out of order. tmp is scratch
// of the same length.
func inversions(a, tmp []float64) int {
	if len(a) < 2 {
		return 0
	}
	mid := len(a) / 2
	n := inversions(a[:mid], tmp[:mid]) + inversions(a[mid:], tmp[mid:])
	i, j, k := 0, mid, 0
	for i < mid && j < len(a) {
		if a[i] <= a[j] {
			tmp[k] = a[i]
			i++
		} else {
			tmp[k] = a[j]
			j++
			n += mid - i
		}
		k++
	}
	k += copy(tmp[k:], a[i:mid])
	copy(tmp[k:], a[j:])
	copy(a, tmp)
	return n
}

// reserveLoops makes room for self-loops. A loop between ports hangs under its node, into
// the gap to the next layer. Any other loop sits to the right of its node. Several loops on
// one node go further out, each around the ones before.
func (L *layered) reserveLoops() {
	L.shape = make([]loopShape, len(L.edges))
	for x, loops := range L.loops {
		nd := &L.ln[x]
		start, half, lastLabelH := 0.0, clamp(nd.h/4, 8, 14), 0.0
		right, hanging := 0, 0
		for _, i := range loops {
			e := &L.fg.edges[L.edges[i]]
			sh := &L.shape[i]
			if e.from.fixed || e.to.fixed {
				sh.port, sh.depth = true, 18+8*float64(hanging)
				hanging++
				continue
			}
			if right > 0 {
				half = max(half+8, lastLabelH/2+6)
			}
			sh.start, sh.half = start, half
			start += loopReach + 8
			if e.labelled() {
				start += 4 + e.lw
			}
			nd.minBand = max(nd.minBand, 2*half+4, e.lh)
			lastLabelH = e.lh
			right++
		}
		if right > 0 {
			nd.extR += start - 6
		}
		if hanging > 0 {
			y := 18 + 8*float64(hanging-1) + 4
			for _, i := range loops {
				e := &L.fg.edges[L.edges[i]]
				if sh := &L.shape[i]; sh.port && e.labelled() {
					sh.labelY = y
					y += e.lh + 4
					nd.extL, nd.extR = max(nd.extL, e.lw/2), max(nd.extR, e.lw/2)
				}
			}
			nd.below = y
		}
	}
}

// attach decides where on its node every segment ends. A fixed end keeps its place. The
// others on the same side are spread around the middle of the side, in the order of the
// nodes they lead to, so they do not cross and parallel edges stay apart.
func (L *layered) attach() {
	type pin struct {
		d     float64 // a fixed end's place
		order int     // and where its edge leads to
	}
	var free []int
	var pins []pin
	for v := range L.ln {
		nd := &L.ln[v]
		if nd.kind != kReal {
			continue // an edge goes through the centre of its dummies
		}
		for _, top := range [2]bool{true, false} {
			segs := nd.out
			if top {
				segs = nd.in
			}
			free, pins = free[:0], pins[:0]
			for _, s := range segs {
				sg := &L.segs[s]
				switch {
				case top && sg.fv:
					sg.dv = clamp(sg.offV, 0, nd.w) - nd.w/2
					pins = append(pins, pin{sg.dv, L.ln[sg.u].order})
				case !top && sg.fu:
					sg.du = clamp(sg.offU, 0, nd.w) - nd.w/2
					pins = append(pins, pin{sg.du, L.ln[sg.v].order})
				default:
					free = append(free, s)
				}
			}
			sort.SliceStable(pins, func(a, b int) bool { return pins[a].d < pins[b].d })
			// Where the other end of segment s is, for sorting.
			other := func(s int) (int, float64) {
				sg := &L.segs[s]
				if top {
					return L.ln[sg.u].order, sg.offU
				}
				return L.ln[sg.v].order, sg.offV
			}
			sort.SliceStable(free, func(a, b int) bool {
				oa, pa := other(free[a])
				ob, pb := other(free[b])
				if oa != ob {
					return oa < ob
				}
				return pa < pb
			})
			step := min(attachStep, nd.w/float64(len(free)+1))
			last := math.Inf(-1)
			for j, s := range free {
				d := (float64(j) - float64(len(free)-1)/2) * step
				// Not on top of a fixed end: step aside, to the side this edge leads to.
				for _, p := range pins {
					if o, _ := other(s); math.Abs(d-p.d) < step {
						d = p.d + step
						if o < p.order {
							d = p.d - step
						}
					}
				}
				d = clamp(max(d, last+step), -nd.w/2, nd.w/2)
				last = d
				if top {
					L.segs[s].dv = d
				} else {
					L.segs[s].du = d
				}
			}
		}
	}
}

type moved struct {
	v, u int  // the node, and the node above whose ends it followed
	up   bool // the ends on v's top side moved by d. Otherwise the one end on its bottom side, from 0
	d    float64
}

// follow moves attach points so that edges can be straight between boxes that are in line.
// attach spreads the ends on a side around its middle, so the two ends of an edge are
// rarely at the same place on their boxes, and a straight edge would need one box to sit a
// few px off the other. Instead, the ends on top of a box move, together, to where the
// middle ones are on the box they come from. And an edge that is alone on the bottom of its
// box goes where it lands on the box below.
func (L *layered) follow() {
	var ends []int
	for v := range L.ln {
		nd := &L.ln[v]
		if nd.kind != kReal || len(nd.in) == 0 {
			continue
		}
		ends = append(ends[:0], nd.in...)
		sort.SliceStable(ends, func(a, b int) bool { return L.segs[ends[a]].dv < L.segs[ends[b]].dv })
		k := len(ends)
		// The middle end, or the two middle ends if they come from the same box. Each is the
		// last segment of its edge; the place on the other box is with the first.
		m1, m2 := &L.segs[ends[(k-1)/2]], &L.segs[ends[k/2]]
		f1, f2 := &L.segs[L.first[m1.edge]], &L.segs[L.first[m2.edge]]
		fixed := false
		for _, s := range ends {
			fixed = fixed || L.segs[s].fv
		}
		if fixed || L.ln[f1.u].kind != kReal || f1.u != f2.u {
			continue
		}
		d := (f1.du+f2.du)/2 - (m1.dv+m2.dv)/2
		d = clamp(d, -nd.w/2-L.segs[ends[0]].dv, nd.w/2-L.segs[ends[k-1]].dv)
		for _, s := range ends {
			L.segs[s].dv += d
		}
		L.moved = append(L.moved, moved{v, f1.u, true, d})
	}
	for v := range L.ln {
		nd := &L.ln[v]
		if nd.kind != kReal || len(nd.out) != 1 || L.segs[nd.out[0]].fu {
			continue
		}
		sg := &L.segs[nd.out[0]]
		sg.du = clamp(L.segs[L.first[sg.edge]+len(L.chains[sg.edge])-2].dv, -nd.w/2, nd.w/2)
		L.moved = append(L.moved, moved{v: v})
	}
}

// unfollow takes back the moves of follow that neither made an edge straight nor go with two
// boxes in line: there, the middle of the side looks better.
func (L *layered) unfollow() {
	straight := func(s int) bool {
		sg := &L.segs[s]
		return math.Abs(L.ln[sg.u].x+sg.du-L.ln[sg.v].x-sg.dv) < 0.01
	}
	for _, m := range L.moved {
		nd := &L.ln[m.v]
		if !m.up {
			if !straight(nd.out[0]) {
				L.segs[nd.out[0]].du = 0
			}
			continue
		}
		keep := math.Abs(nd.x-L.ln[m.u].x) < 0.01
		for _, s := range nd.in {
			keep = keep || straight(s)
		}
		for _, s := range nd.in {
			if !keep {
				L.segs[s].dv -= m.d
			}
		}
	}
}

// positionY stacks the layers.
func (L *layered) positionY() {
	nr := len(L.layers)
	L.bandY, L.bandH, L.exitY = make([]float64, nr), make([]float64, nr), make([]float64, nr)
	below := make([]float64, nr)
	firstReal, lastReal := nr, -1
	for r, layer := range L.layers {
		for _, v := range layer {
			nd := &L.ln[v]
			L.bandH[r] = max(L.bandH[r], nd.h, nd.minBand)
			below[r] = max(below[r], nd.below)
			if nd.kind == kReal {
				firstReal, lastReal = min(firstReal, r), max(lastReal, r)
			}
		}
	}
	y := 0.0
	for r, layer := range L.layers {
		L.bandY[r] = y
		L.exitY[r] = y + L.bandH[r] + below[r]
		gap := L.fg.layerGap
		if L.double {
			gap /= 2
		}
		if r < firstReal || r >= lastReal {
			gap /= 2 // between the nodes and the container's border, half the room will do
		}
		// An edge that goes far sideways in a narrow gap is a flat Z, not a curve. Give it
		// more room, up to twice the gap.
		sideways := 0.0
		for _, v := range layer {
			nd := &L.ln[v]
			nd.y = y + (L.bandH[r]-nd.h)/2
			for _, s := range nd.out {
				sg := &L.segs[s]
				sideways = max(sideways, math.Abs(nd.x+sg.du-L.ln[sg.v].x-sg.dv))
			}
		}
		y = L.exitY[r] + clamp(sideways/4, gap, 2*gap)
	}
	L.h = L.exitY[nr-1]
}

// bumpX is the x at height y of the S-curve Smooth draws from p down to q.
func bumpX(p, q Point, y float64) float64 {
	s := (y - p.Y) / (q.Y - p.Y)
	if !(s > 0) {
		return p.X
	}
	if s >= 1 {
		return q.X
	}
	lo, hi := 0.0, 1.0
	for i := 0; i < 40; i++ {
		if t := (lo + hi) / 2; 1.5*t-1.5*t*t+t*t*t < s {
			lo = t
		} else {
			hi = t
		}
	}
	t := (lo + hi) / 2
	return p.X + (q.X-p.X)*(3*t*t-2*t*t*t)
}

// route turns every chain into a polyline. An edge runs straight down through a layer, at
// its dummy's x, and changes x only in the gaps between layers: that keeps it clear of the
// boxes of the layers it passes.
func (L *layered) route() {
	parity := L.ln[0].rank % 2 // of the layers that hold the real nodes
	const clear = 4.0          // least distance of a curve from a label it passes
	for i, chain := range L.chains {
		if chain == nil {
			continue
		}
		e := &L.fg.edges[L.edges[i]]
		last := len(chain) - 1
		a, b := &L.ln[chain[0]], &L.ln[chain[last]]
		xa := a.x + L.segs[L.first[i]].du
		xb := b.x + L.segs[L.first[i]+last-1].dv
		// The end of the chain, known up front because the pass below looks one step ahead.
		tail := []Point{{xb, b.y}}
		if b.kind == kReal && b.y-L.bandY[b.rank] > 0.5 {
			tail = []Point{{xb, L.bandY[b.rank]}, {xb, b.y}}
		}
		pts := []Point{{xa, a.y + a.h}}
		if a.kind == kReal && L.exitY[a.rank]-(a.y+a.h) > 0.5 {
			pts = append(pts, Point{xa, L.exitY[a.rank]})
		}
		for j := 1; j < last; j++ {
			d := &L.ln[chain[j]]
			top, exit := L.bandY[d.rank], L.exitY[d.rank]
			if d.kind == kLabel {
				e.label = Rect{d.x - d.w/2, d.y, d.w, d.h}
				e.hasLabel = true
			}
			// With labels in the drawing, an edge without one still has a dummy in each label
			// layer. Where the neighbours there leave room, skip it: one curve from node layer
			// to node layer looks better than two with a kink between.
			if L.double && d.kind == kDummy && d.rank%2 != parity {
				next := tail[0]
				if j+1 < last {
					next = Point{L.ln[chain[j+1]].x, L.bandY[d.rank+1]}
				}
				left, right := math.Inf(-1), math.Inf(1)
				layer := L.layers[d.rank]
				if d.order > 0 {
					nb := &L.ln[layer[d.order-1]]
					left = nb.x + nb.extR + clear
				}
				if d.order+1 < len(layer) {
					nb := &L.ln[layer[d.order+1]]
					right = nb.x - nb.extL - clear
				}
				prev := pts[len(pts)-1]
				x1, x2 := bumpX(prev, next, top), bumpX(prev, next, exit)
				if min(x1, x2) >= left && max(x1, x2) <= right {
					continue
				}
			}
			pts = append(pts, Point{d.x, top})
			if exit-top > 0.01 {
				pts = append(pts, Point{d.x, exit})
			}
		}
		e.pts = straighten(append(pts, tail...))
	}

	for x, loops := range L.loops {
		nd := &L.ln[x]
		left, right := nd.x-nd.w/2, nd.x+nd.w/2
		cy, bottom := nd.y+nd.h/2, nd.y+nd.h
		for _, i := range loops {
			e := &L.fg.edges[L.edges[i]]
			sh := L.shape[i]
			e.hasLabel = e.labelled()
			if !sh.port {
				far := right + sh.start + loopReach
				near := min(sh.half, max(nd.h/2-4, nd.h/4))
				e.pts = []Point{{right, cy - near}, {far, cy - sh.half}, {far, cy + sh.half}, {right, cy + near}}
				if sh.start > 0 { // around the loops before it
					e.pts = []Point{
						{right, cy - near}, {right + 8, cy - sh.half}, {right + sh.start, cy - sh.half}, {far, cy - sh.half},
						{far, cy + sh.half}, {right + sh.start, cy + sh.half}, {right + 8, cy + sh.half}, {right, cy + near},
					}
				}
				e.label = Rect{far + 4, cy - e.lh/2, e.lw, e.lh}
				continue
			}
			x1, x2 := left+clamp(e.from.off, 0, nd.w), left+clamp(e.to.off, 0, nd.w)
			if !e.to.fixed {
				x2 = x1 + 20
				if x2 > right {
					x2 = max(x1-20, left)
				}
			}
			if !e.from.fixed {
				x1 = x2 - 20
				if x1 < left {
					x1 = min(x2+20, right)
				}
			}
			c1, c2 := x1, x2
			if math.Abs(x2-x1) < 12 { // the same port twice, or nearly: open the loop up
				c1, c2 = max((x1+x2)/2-10, left), min((x1+x2)/2+10, right)
				if x2 < x1 {
					c1, c2 = c2, c1
				}
			}
			e.pts = []Point{{x1, bottom}, {c1, bottom + sh.depth}, {c2, bottom + sh.depth}, {x2, bottom}}
			room := max(nd.w, e.lw) / 2
			e.label = Rect{clamp((x1+x2)/2-e.lw/2, nd.x-room, nd.x+room-e.lw), bottom + sh.labelY, e.lw, e.lh}
		}
	}
}

// finish moves the drawing to the origin and hands the results to the flat graph.
func (L *layered) finish() {
	lo, hi := math.Inf(1), math.Inf(-1)
	for i := range L.ln {
		nd := &L.ln[i]
		lo, hi = min(lo, nd.x-nd.extL), max(hi, nd.x+nd.extR)
	}
	L.w = hi - lo
	for i, ni := range L.nodes {
		L.fg.pos[ni] = Point{L.ln[i].x - L.ln[i].w/2 - lo, L.ln[i].y}
	}
	for i, ei := range L.edges {
		e := &L.fg.edges[ei]
		for k := range e.pts {
			e.pts[k].X -= lo
		}
		e.label.X -= lo
		if L.flip[i] {
			for a, b := 0, len(e.pts)-1; a < b; a, b = a+1, b-1 {
				e.pts[a], e.pts[b] = e.pts[b], e.pts[a]
			}
		}
		if !e.hasLabel {
			e.label = Rect{}
		}
	}
}
