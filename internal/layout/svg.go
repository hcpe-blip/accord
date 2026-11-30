package layout

import (
	"fmt"
	"html"
	"math"
	"sort"
	"strconv"
	"strings"
)

func num(v float64) string { return strconv.FormatFloat(round2(v), 'f', -1, 64) }

// Smooth turns a polyline into SVG path data ("M x y C ...") that passes through the
// first and last points and bends gently near the inner ones, the way layered-graph
// edges are normally drawn. Two points give a straight line or a single S-curve that
// leaves and enters along the layer direction.
//
// A polyline that keeps advancing along dir (or keeps going back) is drawn through all its
// points: straight where two points are in line with dir, an S-curve otherwise, so it only
// moves sideways between the two points. Layout relies on that to keep edges off boxes.
// Any other polyline, such as a self-loop, becomes a B-spline that rounds off its corners.
func Smooth(points []Point, dir Direction) string {
	if len(points) == 0 {
		return ""
	}
	// Work top-down: u runs along the layers, v across them.
	uv := func(p Point) (u, v float64) {
		if dir == LeftRight {
			return p.Y, p.X
		}
		return p.X, p.Y
	}
	var b strings.Builder
	put := func(cmd string, pts ...Point) {
		b.WriteString(cmd)
		for _, p := range pts {
			b.WriteString(" " + num(p.X) + " " + num(p.Y))
		}
	}
	xy := func(u, v float64) Point {
		if dir == LeftRight {
			return Point{v, u}
		}
		return Point{u, v}
	}
	put("M", points[0])

	const eps = 1e-6
	monotone, way := true, 0.0
	for i := 1; i < len(points); i++ {
		_, v0 := uv(points[i-1])
		_, v1 := uv(points[i])
		if d := v1 - v0; math.Abs(d) < eps || d*way < 0 {
			monotone = false
			break
		} else {
			way = d
		}
	}
	switch {
	case monotone:
		for i := 1; i < len(points); i++ {
			u0, v0 := uv(points[i-1])
			u1, v1 := uv(points[i])
			if math.Abs(u1-u0) < eps {
				put(" L", points[i])
			} else {
				put(" C", xy(u0, (v0+v1)/2), xy(u1, (v0+v1)/2), points[i])
			}
		}
	case len(points) == 2:
		put(" L", points[1])
	default:
		// A uniform cubic B-spline with the polyline as its control points, made to start and
		// end on the first and last.
		mix := func(a, b Point, t float64) Point { return Point{a.X + (b.X-a.X)*t, a.Y + (b.Y-a.Y)*t} }
		for i := 1; i < len(points); i++ {
			p0, p1 := points[i-1], points[i]
			end := p1
			if i < len(points)-1 {
				end = mix(mix(p0, p1, 2.0/3), mix(p1, points[i+1], 1.0/3), 0.5)
			}
			put(" C", mix(p0, p1, 1.0/3), mix(p0, p1, 2.0/3), end)
		}
	}
	return b.String()
}

// DebugSVG draws a layout as a standalone SVG document: boxes with their IDs, ports as
// dots, edges through Smooth with arrowheads, label boxes outlined. For eyeballing only.
func DebugSVG(g Graph, r Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%s" height="%s" viewBox="0 0 %s %s" font-family="Helvetica, Arial, sans-serif" font-size="11">`+"\n",
		num(r.W), num(r.H), num(r.W), num(r.H))
	b.WriteString(`<defs><marker id="arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto"><path d="M0 0L10 5L0 10z" fill="#3b4a66"/></marker></defs>` + "\n")
	b.WriteString(`<rect width="100%" height="100%" fill="#ffffff"/>` + "\n")

	// Parents before children, so children are drawn on top.
	index := make(map[string]int, len(g.Nodes))
	compound := make(map[string]bool)
	for i, nd := range g.Nodes {
		index[nd.ID] = i
		compound[nd.Parent] = true
	}
	depth := make([]int, len(g.Nodes))
	order := make([]int, len(g.Nodes))
	for i := range g.Nodes {
		order[i] = i
		for j, ok := index[g.Nodes[i].Parent]; ok && depth[i] <= len(g.Nodes); j, ok = index[g.Nodes[j].Parent] {
			depth[i]++
		}
	}
	sort.SliceStable(order, func(a, b int) bool { return depth[order[a]] < depth[order[b]] })
	for _, i := range order {
		nd := g.Nodes[i]
		box, ok := r.Nodes[nd.ID]
		if !ok {
			continue
		}
		fill, textY, anchor, textX := "#ffffff", box.Y+box.H/2+4, "middle", box.X+box.W/2
		switch {
		case compound[nd.ID]:
			fill, textY, anchor, textX = "#f2f5fa", box.Y+max(nd.HeaderH, 20)/2+4, "start", box.X+8
		case len(nd.Ports) > 0:
			textY = box.Y + 14
		}
		fmt.Fprintf(&b, `<rect x="%s" y="%s" width="%s" height="%s" rx="4" fill="%s" stroke="#3b4a66"/>`+"\n",
			num(box.X), num(box.Y), num(box.W), num(box.H), fill)
		fmt.Fprintf(&b, `<text x="%s" y="%s" text-anchor="%s" fill="#1c2433">%s</text>`+"\n",
			num(textX), num(textY), anchor, html.EscapeString(nd.ID))
		for _, pt := range nd.Ports {
			a, c := Point{box.X + pt.Offset, box.Y}, Point{box.X + pt.Offset, box.Y + box.H}
			if g.Direction == LeftRight {
				a, c = Point{box.X, box.Y + pt.Offset}, Point{box.X + box.W, box.Y + pt.Offset}
			}
			fmt.Fprintf(&b, `<circle cx="%s" cy="%s" r="2.5" fill="#c2410c"/><circle cx="%s" cy="%s" r="2.5" fill="#c2410c"/>`+"\n",
				num(a.X), num(a.Y), num(c.X), num(c.Y))
		}
	}
	for _, e := range g.Edges {
		path, ok := r.Edges[e.ID]
		if !ok {
			continue
		}
		fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="#3b4a66" stroke-width="1.2" marker-end="url(#arrow)"/>`+"\n",
			Smooth(path.Points, g.Direction))
		if l := path.Label; l.W > 0 || l.H > 0 {
			fmt.Fprintf(&b, `<rect x="%s" y="%s" width="%s" height="%s" fill="#fffbe6" stroke="#b08900" stroke-width="0.6"/>`+"\n",
				num(l.X), num(l.Y), num(l.W), num(l.H))
			fmt.Fprintf(&b, `<text x="%s" y="%s" text-anchor="middle" font-size="10" fill="#5c4700">%s</text>`+"\n",
				num(l.X+l.W/2), num(l.Y+l.H/2+3.5), html.EscapeString(e.ID))
		}
	}
	b.WriteString("</svg>\n")
	return b.String()
}
