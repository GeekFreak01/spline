package agent

import (
	"math"

	"github.com/GeekFreak01/spline/internal/project"
)

// flatten turns a contour into a polygon (curves in 16 steps).
func flatten(c project.Contour) [][2]float64 {
	n := c.Nodes
	var pts [][2]float64
	for i := range n {
		a, z := n[i], n[(i+1)%len(n)]
		pts = append(pts, [2]float64{a.X, a.Y})
		if a.Out == nil && z.In == nil {
			continue
		}
		c1, c2 := project.Point{X: a.X, Y: a.Y}, project.Point{X: z.X, Y: z.Y}
		if a.Out != nil {
			c1 = *a.Out
		}
		if z.In != nil {
			c2 = *z.In
		}
		for k := 1; k < 16; k++ {
			t := float64(k) / 16
			mt := 1 - t
			pts = append(pts, [2]float64{
				mt*mt*mt*a.X + 3*mt*mt*t*c1.X + 3*mt*t*t*c2.X + t*t*t*z.X,
				mt*mt*mt*a.Y + 3*mt*mt*t*c1.Y + 3*mt*t*t*c2.Y + t*t*t*z.Y,
			})
		}
	}
	return pts
}

func signedArea(pts [][2]float64) float64 {
	a := 0.0
	for i := range pts {
		p, q := pts[i], pts[(i+1)%len(pts)]
		a += p[0]*q[1] - q[0]*p[1]
	}
	return a / 2
}

func inside(p [2]float64, poly [][2]float64) bool {
	in := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		a, b := poly[i], poly[j]
		if (a[1] > p[1]) != (b[1] > p[1]) && p[0] < (b[0]-a[0])*(p[1]-a[1])/(b[1]-a[1])+a[0] {
			in = !in
		}
	}
	return in
}

func reverse(c *project.Contour) {
	n := c.Nodes
	for i, j := 0, len(n)-1; i < j; i, j = i+1, j-1 {
		n[i], n[j] = n[j], n[i]
	}
	for i := range n {
		n[i].In, n[i].Out = n[i].Out, n[i].In
	}
}

// normalize gives contours the directions Spline uses: outer shapes
// counter-clockwise, holes clockwise, holes in holes counter-clockwise.
func normalize(cs []project.Contour) {
	polys := make([][][2]float64, len(cs))
	for i := range cs {
		polys[i] = flatten(cs[i])
	}
	for i := range cs {
		if !cs[i].Closed || len(polys[i]) < 3 {
			continue
		}
		depth := 0
		for j := range cs {
			if i == j || len(polys[j]) < 3 {
				continue
			}
			all := true
			for _, p := range polys[i] {
				if !inside(p, polys[j]) {
					all = false
					break
				}
			}
			if all {
				depth++
			}
		}
		area := signedArea(polys[i])
		if math.Abs(area) < 1e-6 {
			continue
		}
		if (area > 0) != (depth%2 == 0) {
			reverse(&cs[i])
		}
	}
}

type box struct{ minX, minY, maxX, maxY float64 }

// bounds of contours; ok is false when there is nothing.
func bounds(cs []project.Contour) (box, bool) {
	b := box{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, c := range cs {
		for _, p := range flatten(c) {
			b.minX, b.maxX = math.Min(b.minX, p[0]), math.Max(b.maxX, p[0])
			b.minY, b.maxY = math.Min(b.minY, p[1]), math.Max(b.maxY, p[1])
		}
	}
	return b, b.minX <= b.maxX
}

func translate(cs []project.Contour, dx, dy float64) {
	mv := func(p *project.Point) {
		if p != nil {
			p.X += dx
			p.Y += dy
		}
	}
	for i := range cs {
		for j := range cs[i].Nodes {
			n := &cs[i].Nodes[j]
			n.X += dx
			n.Y += dy
			mv(n.In)
			mv(n.Out)
		}
	}
}

// round keeps coordinates whole, as the editor does.
func round(cs []project.Contour) {
	r := func(p *project.Point) {
		if p != nil {
			p.X, p.Y = math.Round(p.X), math.Round(p.Y)
		}
	}
	for i := range cs {
		for j := range cs[i].Nodes {
			n := &cs[i].Nodes[j]
			n.X, n.Y = math.Round(n.X), math.Round(n.Y)
			r(n.In)
			r(n.Out)
		}
	}
}
