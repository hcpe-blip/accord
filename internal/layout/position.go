package layout

import (
	"math"
	"sort"
)

// Horizontal coordinates, after Brandes and Köpf, "Fast and Simple Horizontal Coordinate
// Assignment" (2001). Nodes are joined into vertical blocks: a node lines up with its median
// neighbour in the layer before, so the edge between them is straight. The blocks are then
// pushed together as far as the gaps allow. That is done four times (lining up with the
// layer above or below, packing to the left or right) and every node gets the middle of its
// four positions.
//
// Two additions. "Lines up" means the attach points of the edge line up, not the centres of
// the nodes, so edges between ports come out straight too. And the blocks are packed along
// a graph of their gaps, as dagre does, which avoids the stray gaps of the original.

// gap is the room to keep between two neighbours in a layer: NodeGap between two boxes, less
// around the dummies of edges.
func (L *layered) gap(u, v int) float64 {
	g := 0.0
	for _, k := range [2]nodeKind{L.ln[u].kind, L.ln[v].kind} {
		if k == kReal {
			g += L.fg.nodeGap / 2
		} else {
			g += L.edgeGap / 2
		}
	}
	return g
}

func (L *layered) positionX() {
	n := len(L.ln)
	// A segment between two real nodes or a real node and a dummy must not be straightened
	// at the cost of one inside a long edge that it crosses: long edges stay straight.
	conflict := make([]bool, len(L.segs))
	inner := func(v int) int {
		if L.ln[v].kind != kReal {
			for _, s := range L.ln[v].in {
				if u := L.segs[s].u; L.ln[u].kind != kReal {
					return L.ln[u].order
				}
			}
		}
		return -1
	}
	for r := 1; r < len(L.layers); r++ {
		layer := L.layers[r]
		k0, scan := 0, 0
		for j, v := range layer {
			k1 := inner(v)
			if k1 < 0 && j < len(layer)-1 {
				continue
			}
			if k1 < 0 {
				k1 = len(L.layers[r-1])
			}
			for _, w := range layer[scan : j+1] {
				for _, s := range L.ln[w].in {
					u := &L.ln[L.segs[s].u]
					if (u.order < k0 || u.order > k1) && (u.kind == kReal || L.ln[w].kind == kReal) {
						conflict[s] = true
					}
				}
			}
			k0, scan = k1, j+1
		}
	}

	var xs [4][]float64
	var lo, hi [4]float64
	narrowest := 0
	for k := range xs {
		xs[k] = L.align(k >= 2, k%2 == 1, conflict)
		lo[k], hi[k] = math.Inf(1), math.Inf(-1)
		for v := range L.ln {
			lo[k], hi[k] = min(lo[k], xs[k][v]-L.ln[v].extL), max(hi[k], xs[k][v]+L.ln[v].extR)
		}
		if hi[k]-lo[k] < hi[narrowest]-lo[narrowest]-1e-9 {
			narrowest = k
		}
	}
	for v := 0; v < n; v++ {
		var c [4]float64
		for k := range xs {
			c[k] = xs[k][v] + lo[narrowest] - lo[k]
			if k%2 == 1 {
				c[k] = xs[k][v] + hi[narrowest] - hi[k]
			}
		}
		sort.Float64s(c[:])
		L.ln[v].x = (c[1] + c[2]) / 2
	}
}

// align computes one of the four layouts: nodes line up with a neighbour in the layer
// above (or below, if down), and blocks are packed to the left (or right).
func (L *layered) align(down, right bool, conflict []bool) []float64 {
	n := len(L.ln)
	nl := len(L.layers)
	// The other three layouts are the first one on a mirrored drawing.
	seq := make([][]int, nl)
	pos := make([]int, n)
	for i := range seq {
		src := L.layers[i]
		if down {
			src = L.layers[nl-1-i]
		}
		seq[i] = append([]int(nil), src...)
		if right {
			for a, b := 0, len(src)-1; a < b; a, b = a+1, b-1 {
				seq[i][a], seq[i][b] = seq[i][b], seq[i][a]
			}
		}
		for j, v := range seq[i] {
			pos[v] = j
		}
	}
	sign := 1.0
	if right {
		sign = -1
	}

	root := make([]int, n)
	shift := make([]float64, n) // of a node's centre against its block's root
	for v := range root {
		root[v] = v
	}
	type neighbour struct {
		w, seg int
		dw, dv float64 // attach points of the segment at w and at v
	}
	var nbs []neighbour
	var done [][2]int // the pairs lined up so far between this layer and the one before
	for _, layer := range seq[1:] {
		done = done[:0]
		// Edges between neighbouring layers choose first, among themselves; the ends of long
		// edges take what is left. A chain of short edges then comes out straight, and a long
		// edge that shares a node with it bends once, at its end.
		for _, late := range [2]bool{false, true} {
			for _, v := range layer {
				if root[v] != v {
					continue
				}
				nbs = nbs[:0]
				segs := L.ln[v].in
				if down {
					segs = L.ln[v].out
				}
				for _, s := range segs {
					switch sg := &L.segs[s]; {
					case L.late[s] != late:
					case down:
						nbs = append(nbs, neighbour{sg.v, s, sign * sg.dv, sign * sg.du})
					default:
						nbs = append(nbs, neighbour{sg.u, s, sign * sg.du, sign * sg.dv})
					}
				}
				sort.SliceStable(nbs, func(a, b int) bool {
					if pos[nbs[a].w] != pos[nbs[b].w] {
						return pos[nbs[a].w] < pos[nbs[b].w]
					}
					return nbs[a].dw < nbs[b].dw
				})
				// The median neighbour, or the two medians, the left one first.
			medians:
				for j := (len(nbs) - 1) / 2; j <= len(nbs)/2 && j < len(nbs) && root[v] == v; j++ {
					c := nbs[j]
					if conflict[c.seg] {
						continue
					}
					for _, p := range done { // two straight segments must not cross or share a node
						if (pos[c.w]-p[0])*(pos[v]-p[1]) <= 0 {
							continue medians
						}
					}
					root[v] = root[c.w]
					shift[v] = shift[c.w] + c.dw - c.dv
					done = append(done, [2]int{pos[c.w], pos[v]})
				}
			}
		}
	}

	// Neighbours in a layer keep their distance. Between their blocks that is a least
	// distance of the roots. Blocks cannot cross, so these constraints form no cycle.
	type edge struct {
		to int
		d  float64
	}
	outs, ins := make([][]edge, n), make([][]edge, n)
	for _, layer := range seq {
		for j := 1; j < len(layer); j++ {
			u, v := layer[j-1], layer[j]
			d := L.ln[u].extR + L.ln[v].extL
			if right {
				d = L.ln[u].extL + L.ln[v].extR
			}
			d += L.gap(u, v) + shift[u] - shift[v]
			outs[root[u]] = append(outs[root[u]], edge{root[v], d})
			ins[root[v]] = append(ins[root[v]], edge{root[u], d})
		}
	}
	order := make([]int, 0, n)
	waiting := make([]int, n)
	for v := 0; v < n; v++ {
		if waiting[v] = len(ins[v]); root[v] == v && waiting[v] == 0 {
			order = append(order, v)
		}
	}
	for head := 0; head < len(order); head++ {
		for _, e := range outs[order[head]] {
			if waiting[e.to]--; waiting[e.to] == 0 {
				order = append(order, e.to)
			}
		}
	}
	x := make([]float64, n)
	for _, b := range order { // as far left as the blocks before allow
		for j, e := range ins[b] {
			if c := x[e.to] + e.d; j == 0 || c > x[b] {
				x[b] = c
			}
		}
	}
	for i := len(order) - 1; i >= 0; i-- { // then up against the blocks after: no loose gaps
		b := order[i]
		room := math.Inf(1)
		for _, e := range outs[b] {
			room = min(room, x[e.to]-e.d)
		}
		if room > x[b] && !math.IsInf(room, 1) {
			x[b] = room
		}
	}
	res := make([]float64, n)
	for v := range res {
		res[v] = sign * (x[root[v]] + shift[v])
	}
	return res
}

// settle repairs what averaging four layouts leaves behind. Nodes joined by straight
// segments form a group, and a group only moves as one, as far as the neighbours in its
// layers leave room: nothing that is straight gets bent.
//
// First, what is nowhere in particular goes where its edges want it: a group that hangs on
// one edge to where that edge is straight, a node without any straight edge to the middle
// of its edges. Then every segment that is nearly straight is made exactly straight,
// because a line a few px off straight looks like a mistake.
func (L *layered) settle() {
	const eps = 0.01
	// off is how far the lower end of a segment is to the left of its upper end.
	off := func(s int) float64 {
		sg := &L.segs[s]
		return L.ln[sg.u].x + sg.du - L.ln[sg.v].x - sg.dv
	}
	group := make([]int, len(L.ln))
	members := make([][]int, len(L.ln))
	find := func(v int) int {
		for group[v] != v {
			group[v] = group[group[v]]
			v = group[v]
		}
		return v
	}
	join := func(a, b int) {
		if a, b = find(a), find(b); a != b {
			group[b] = a
			members[a] = append(members[a], members[b]...)
		}
	}
	regroup := func() {
		for v := range group {
			group[v], members[v] = v, append(members[v][:0], v)
		}
		for s := range L.segs {
			if math.Abs(off(s)) < eps {
				join(L.segs[s].u, L.segs[s].v)
			}
		}
		// Two boxes in line with a short edge between them belong together too, also when
		// that edge has to bow around another one.
		for i, chain := range L.chains {
			if chain == nil || L.late[L.first[i]] {
				continue
			}
			a, b := chain[0], chain[len(chain)-1]
			if L.ln[a].kind == kReal && L.ln[b].kind == kReal && math.Abs(L.ln[a].x-L.ln[b].x) < eps {
				join(a, b)
			}
		}
	}
	// room is how far group g can move left (a negative number) and right.
	room := func(g int) (left, right float64) {
		left, right = math.Inf(-1), math.Inf(1)
		for _, v := range members[g] {
			nd := &L.ln[v]
			layer := L.layers[nd.rank]
			if nd.order > 0 {
				if w := layer[nd.order-1]; find(w) != g {
					left = max(left, min(0, L.ln[w].x+L.ln[w].extR+L.gap(w, v)+nd.extL-nd.x))
				}
			}
			if nd.order+1 < len(layer) {
				if w := layer[nd.order+1]; find(w) != g {
					right = min(right, max(0, L.ln[w].x-L.ln[w].extL-L.gap(v, w)-nd.extR-nd.x))
				}
			}
		}
		return left, right
	}
	move := func(g int, d float64) {
		for _, v := range members[g] {
			L.ln[v].x += d
		}
	}

	var want []float64
	for pass := 0; pass < 2; pass++ {
		regroup()
		for g := range group {
			if find(g) != g {
				continue
			}
			// Where the segments that leave the group would like it to be.
			want = want[:0]
			for _, v := range members[g] {
				for _, s := range L.ln[v].in {
					if find(L.segs[s].u) != g {
						want = append(want, off(s))
					}
				}
				for _, s := range L.ln[v].out {
					if find(L.segs[s].v) != g {
						want = append(want, -off(s))
					}
				}
			}
			// A group with several ways out stays: the four layouts balanced it between them.
			k := len(want)
			if k == 0 || (k > 1 && len(members[g]) > 1) {
				continue
			}
			// The middle one: as many edges pull one way as the other. With an even number,
			// anywhere between the middle two is as good, so stay if already there.
			sort.Float64s(want)
			left, right := room(g)
			move(g, clamp(clamp(0, want[(k-1)/2], want[k/2]), left, right))
		}
	}

	regroup()
	for pass := 0; pass < 3; pass++ {
		for s := range L.segs {
			d := off(s)
			u, v := find(L.segs[s].u), find(L.segs[s].v)
			if u == v || math.Abs(d) < eps || math.Abs(d) > attachStep {
				continue
			}
			if left, right := room(v); d >= left-1e-9 && d <= right+1e-9 {
				move(v, d)
			} else if left, right := room(u); -d >= left-1e-9 && -d <= right+1e-9 {
				move(u, -d)
			} else {
				continue
			}
			join(u, v)
		}
	}
}
