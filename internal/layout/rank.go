package layout

// backEdges reports which edges of a directed multigraph a depth-first search finds
// pointing back at a node still on its stack. Reversing exactly those leaves no cycle.
// The search starts at the nodes nothing points to, then at the rest, in index order, and
// follows a node's edges in the order given: the result depends on the input order only.
// Edges with from == to are ignored.
func backEdges(n int, from, to []int) []bool {
	back := make([]bool, len(from))
	out := make([][]int, n)
	indeg := make([]int, n)
	for i := range from {
		if from[i] != to[i] {
			out[from[i]] = append(out[from[i]], i)
			indeg[to[i]]++
		}
	}
	state := make([]uint8, n) // 0 new, 1 on the stack, 2 done
	type frame struct{ v, next int }
	var stack []frame
	visit := func(s int) {
		if state[s] != 0 {
			return
		}
		state[s] = 1
		stack = append(stack[:0], frame{s, 0})
		for len(stack) > 0 {
			f := &stack[len(stack)-1]
			if f.next == len(out[f.v]) {
				state[f.v] = 2
				stack = stack[:len(stack)-1]
				continue
			}
			e := out[f.v][f.next]
			f.next++
			switch w := to[e]; state[w] {
			case 0:
				state[w] = 1
				stack = append(stack, frame{w, 0})
			case 1:
				back[e] = true
			}
		}
	}
	for v := 0; v < n; v++ {
		if indeg[v] == 0 {
			visit(v)
		}
	}
	for v := 0; v < n; v++ {
		visit(v)
	}
	return back
}

type nsEdge struct{ u, v, minlen, weight int }

// networkSimplex gives every node of an acyclic graph a rank such that every edge u->v has
// rank[v]-rank[u] >= minlen and the sum of weight*(rank[v]-rank[u]) is as small as it gets:
// short edges, so a compact drawing with no node stranded far from its neighbours.
// Gansner, Koutsofios, North, Vo: "A Technique for Drawing Directed Graphs" (1993).
// There must be at most one edge per pair of nodes. The graph need not be connected.
func networkSimplex(n int, es []nsEdge) []int {
	rank := make([]int, n)
	adj := make([][]int, n)
	indeg := make([]int, n)
	for i, e := range es {
		adj[e.u] = append(adj[e.u], i)
		adj[e.v] = append(adj[e.v], i)
		indeg[e.v]++
	}
	other := func(e, v int) int {
		if es[e].u == v {
			return es[e].v
		}
		return es[e].u
	}
	slack := func(e int) int { return rank[es[e].v] - rank[es[e].u] - es[e].minlen }

	// A first ranking that respects every minlen: the longest path from the sources.
	queue := make([]int, 0, n)
	for v := 0; v < n; v++ {
		if indeg[v] == 0 {
			queue = append(queue, v)
		}
	}
	for head := 0; head < len(queue); head++ {
		u := queue[head]
		for _, e := range adj[u] {
			if v := es[e].v; v != u {
				rank[v] = max(rank[v], rank[u]+es[e].minlen)
				if indeg[v]--; indeg[v] == 0 {
					queue = append(queue, v)
				}
			}
		}
	}
	if len(queue) < n {
		return rank // a cycle: not ours to rank. The caller breaks cycles first
	}

	// A spanning tree (per connected part) of tight edges, those with no slack: grow it over
	// tight edges, and when it is stuck, move it as a whole until the nearest outside node
	// becomes reachable.
	inTree := make([]bool, n)
	treeEdge := make([]bool, len(es))
	var cur, stack []int
	for s := 0; s < n; s++ {
		if inTree[s] {
			continue
		}
		inTree[s] = true
		cur = append(cur[:0], s)
		for {
			stack = append(stack[:0], cur...)
			for len(stack) > 0 {
				v := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				for _, e := range adj[v] {
					if w := other(e, v); !inTree[w] && slack(e) == 0 {
						inTree[w], treeEdge[e] = true, true
						cur = append(cur, w)
						stack = append(stack, w)
					}
				}
			}
			best := -1
			for e := range es {
				if inTree[es[e].u] != inTree[es[e].v] && (best < 0 || slack(e) < slack(best)) {
					best = e
				}
			}
			if best < 0 {
				break
			}
			delta := slack(best)
			if inTree[es[best].v] {
				delta = -delta
			}
			for _, v := range cur {
				rank[v] += delta
			}
		}
	}

	// The tree, rooted: parents, a postorder, and for every node the postorder numbers its
	// subtree covers (low..lim), which makes "is x under y" a comparison.
	parent, parentEdge := make([]int, n), make([]int, n)
	low, lim := make([]int, n), make([]int, n)
	cut := make([]int, n) // cut value of the tree edge between a node and its parent
	post := make([]int, 0, n)
	type frame struct{ v, next int }
	var frames []frame
	seen := make([]bool, n)
	rebuild := func() {
		post = post[:0]
		for i := range seen {
			seen[i], parent[i], parentEdge[i] = false, -1, -1
		}
		for r := 0; r < n; r++ {
			if seen[r] {
				continue
			}
			seen[r] = true
			low[r] = len(post)
			frames = append(frames[:0], frame{r, 0})
			for len(frames) > 0 {
				f := &frames[len(frames)-1]
				v := f.v
				if f.next == len(adj[v]) {
					lim[v] = len(post)
					post = append(post, v)
					frames = frames[:len(frames)-1]
					continue
				}
				e := adj[v][f.next]
				f.next++
				if w := other(e, v); treeEdge[e] && !seen[w] {
					seen[w] = true
					parent[w], parentEdge[w] = v, e
					low[w] = len(post)
					frames = append(frames, frame{w, 0})
				}
			}
		}
		// Ranks follow from the tree: all its edges are tight.
		for i := n - 1; i >= 0; i-- {
			v := post[i]
			if e := parentEdge[v]; e >= 0 {
				if es[e].u == v {
					rank[v] = rank[parent[v]] - es[e].minlen
				} else {
					rank[v] = rank[parent[v]] + es[e].minlen
				}
			}
		}
		// Cut values, leaves first. Taking a tree edge out splits the tree in two; its cut
		// value is the weight of all edges going the same way between the halves minus the
		// weight of those going the other way. Negative means: lengthening this edge and
		// shortening the others is a gain.
		for _, v := range post {
			te := parentEdge[v]
			if te < 0 {
				continue
			}
			childIsTail := es[te].u == v
			c := es[te].weight
			for _, e := range adj[v] {
				if e == te {
					continue
				}
				sameWay := (es[e].u == v) == childIsTail
				w := es[e].weight
				if treeEdge[e] {
					w -= cut[other(e, v)]
				}
				if sameWay {
					c += w
				} else {
					c -= w
				}
			}
			cut[v] = c
		}
	}
	rebuild()

	under := func(x, root int) bool { return low[root] <= lim[x] && lim[x] <= lim[root] }
	// Each round is O(nodes+edges). Optimal rankings arrive long before the cap; the cap only
	// bounds the time on huge or degenerate inputs, and any ranking reached is a valid one.
	rounds := min(20*n+100, 100_000_000/(n+len(es)+1)+1)
	for ; rounds > 0; rounds-- {
		leave := -1
		for v := 0; v < n; v++ {
			if parentEdge[v] >= 0 && cut[v] < 0 {
				leave = parentEdge[v]
				break
			}
		}
		if leave < 0 {
			break
		}
		// Replace it by the edge with the least slack that reconnects the two halves the
		// other way round.
		tail, flip := es[leave].u, false
		if lim[es[leave].u] > lim[es[leave].v] {
			tail, flip = es[leave].v, true
		}
		enter := -1
		for e := range es {
			if flip == under(es[e].u, tail) && flip != under(es[e].v, tail) && (enter < 0 || slack(e) < slack(enter)) {
				enter = e
			}
		}
		if enter < 0 {
			break
		}
		treeEdge[leave], treeEdge[enter] = false, true
		rebuild()
	}
	return rank
}
