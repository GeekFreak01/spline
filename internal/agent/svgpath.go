package agent

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/GeekFreak01/spline/internal/project"
)

// ParsePath reads SVG path data (M L H V C S Q T A Z, absolute and
// relative) in font units with y going up, as Spline stores glyphs, and
// returns its contours. Quadratic curves and arcs become cubic curves.
func ParsePath(d string) ([]project.Contour, error) {
	p := &pathParser{s: d}
	var out []project.Contour
	var cur *project.Contour
	var x, y, sx, sy float64    // current point, subpath start
	var lastCtrl *project.Point // last cubic control (for S)
	var lastQuad *project.Point // last quadratic control (for T)
	var cmd byte
	finish := func(closed bool) {
		if cur == nil {
			return
		}
		ns := cur.Nodes
		// A closing point on top of the start merges into it.
		if len(ns) > 1 {
			a, b := ns[0], ns[len(ns)-1]
			if math.Abs(a.X-b.X) < 0.01 && math.Abs(a.Y-b.Y) < 0.01 {
				if b.In != nil {
					ns[0].In = b.In
				}
				ns = ns[:len(ns)-1]
			}
		}
		cur.Nodes = ns
		cur.Closed = closed || len(ns) > 2
		if len(ns) >= 2 {
			out = append(out, *cur)
		}
		cur = nil
	}
	lineTo := func(nx, ny float64) {
		cur.Nodes = append(cur.Nodes, project.Node{X: nx, Y: ny})
		x, y = nx, ny
	}
	cubicTo := func(c1x, c1y, c2x, c2y, nx, ny float64) {
		last := &cur.Nodes[len(cur.Nodes)-1]
		last.Out = &project.Point{X: c1x, Y: c1y}
		cur.Nodes = append(cur.Nodes, project.Node{X: nx, Y: ny, In: &project.Point{X: c2x, Y: c2y}})
		x, y = nx, ny
	}
	for {
		p.skip()
		if p.done() {
			break
		}
		if c := p.s[p.i]; isCommand(c) {
			if cmd == 0 && c != 'M' && c != 'm' {
				return nil, fmt.Errorf("path data must start with M, found %q", string(c))
			}
			cmd = c
			p.i++
		} else if cmd == 0 {
			return nil, fmt.Errorf("path data must start with M, found %q", string(c))
		}
		rel := cmd >= 'a'
		up := cmd &^ 0x20
		if up != 'M' && up != 'Z' && cur == nil {
			// Drawing without a move starts at the current point.
			cur = &project.Contour{Nodes: []project.Node{{X: x, Y: y}}}
			sx, sy = x, y
		}
		ox, oy := 0.0, 0.0
		if rel {
			ox, oy = x, y
		}
		var err error
		nums := func(n int) []float64 {
			if err != nil {
				return nil
			}
			v := make([]float64, n)
			for i := range v {
				if v[i], err = p.number(); err != nil {
					return nil
				}
			}
			return v
		}
		ctrl, quad := (*project.Point)(nil), (*project.Point)(nil)
		switch up {
		case 'M':
			v := nums(2)
			if err != nil {
				return nil, err
			}
			finish(false)
			x, y = ox+v[0], oy+v[1]
			sx, sy = x, y
			cur = &project.Contour{Nodes: []project.Node{{X: x, Y: y}}}
			// Further pairs after M are lines.
			if rel {
				cmd = 'l'
			} else {
				cmd = 'L'
			}
		case 'L':
			v := nums(2)
			if err != nil {
				return nil, err
			}
			lineTo(ox+v[0], oy+v[1])
		case 'H':
			v := nums(1)
			if err != nil {
				return nil, err
			}
			lineTo(ox+v[0], y)
		case 'V':
			v := nums(1)
			if err != nil {
				return nil, err
			}
			lineTo(x, oy+v[0])
		case 'C':
			v := nums(6)
			if err != nil {
				return nil, err
			}
			cubicTo(ox+v[0], oy+v[1], ox+v[2], oy+v[3], ox+v[4], oy+v[5])
			ctrl = &project.Point{X: ox + v[2], Y: oy + v[3]}
		case 'S':
			v := nums(4)
			if err != nil {
				return nil, err
			}
			c1x, c1y := x, y
			if lastCtrl != nil {
				c1x, c1y = 2*x-lastCtrl.X, 2*y-lastCtrl.Y
			}
			cubicTo(c1x, c1y, ox+v[0], oy+v[1], ox+v[2], oy+v[3])
			ctrl = &project.Point{X: ox + v[0], Y: oy + v[1]}
		case 'Q', 'T':
			var qx, qy, nx, ny float64
			if up == 'Q' {
				v := nums(4)
				if err != nil {
					return nil, err
				}
				qx, qy, nx, ny = ox+v[0], oy+v[1], ox+v[2], oy+v[3]
			} else {
				v := nums(2)
				if err != nil {
					return nil, err
				}
				qx, qy = x, y
				if lastQuad != nil {
					qx, qy = 2*x-lastQuad.X, 2*y-lastQuad.Y
				}
				nx, ny = ox+v[0], oy+v[1]
			}
			cubicTo(x+2.0/3*(qx-x), y+2.0/3*(qy-y), nx+2.0/3*(qx-nx), ny+2.0/3*(qy-ny), nx, ny)
			quad = &project.Point{X: qx, Y: qy}
		case 'A':
			v := nums(7)
			if err != nil {
				return nil, err
			}
			for _, c := range arcToCubics(x, y, v[0], v[1], v[2], v[3] != 0, v[4] != 0, ox+v[5], oy+v[6]) {
				cubicTo(c[0], c[1], c[2], c[3], c[4], c[5])
			}
		case 'Z':
			x, y = sx, sy
			finish(true)
		default:
			return nil, fmt.Errorf("unknown path command %q", string(cmd))
		}
		lastCtrl, lastQuad = ctrl, quad
	}
	finish(false)
	if len(out) == 0 {
		return nil, fmt.Errorf("the path draws nothing")
	}
	return out, nil
}

func isCommand(c byte) bool { return strings.IndexByte("MmLlHhVvCcSsQqTtAaZz", c) >= 0 }

type pathParser struct {
	s string
	i int
}

func (p *pathParser) done() bool { return p.i >= len(p.s) }

func (p *pathParser) skip() {
	for p.i < len(p.s) && (unicode.IsSpace(rune(p.s[p.i])) || p.s[p.i] == ',') {
		p.i++
	}
}

func (p *pathParser) number() (float64, error) {
	p.skip()
	start := p.i
	if p.i < len(p.s) && (p.s[p.i] == '-' || p.s[p.i] == '+') {
		p.i++
	}
	dot, exp := false, false
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case c >= '0' && c <= '9':
		case c == '.' && !dot && !exp:
			dot = true
		case (c == 'e' || c == 'E') && !exp && p.i > start:
			exp = true
			if p.i+1 < len(p.s) && (p.s[p.i+1] == '-' || p.s[p.i+1] == '+') {
				p.i++
			}
		default:
			goto end
		}
		p.i++
	}
end:
	if start == p.i {
		return 0, fmt.Errorf("expected a number at position %d of the path", start)
	}
	v, err := strconv.ParseFloat(p.s[start:p.i], 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("bad number %q in the path", p.s[start:p.i])
	}
	return v, nil
}

// arcToCubics turns an SVG elliptical arc into cubic curves of at most 90°
// each: c1x c1y c2x c2y x y.
func arcToCubics(x1, y1, rx, ry, rotDeg float64, large, sweep bool, x2, y2 float64) [][6]float64 {
	if rx == 0 || ry == 0 || (x1 == x2 && y1 == y2) {
		return [][6]float64{{x1, y1, x2, y2, x2, y2}}
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	phi := rotDeg * math.Pi / 180
	cos, sin := math.Cos(phi), math.Sin(phi)
	dx, dy := (x1-x2)/2, (y1-y2)/2
	x1p, y1p := cos*dx+sin*dy, -sin*dx+cos*dy
	if l := x1p*x1p/(rx*rx) + y1p*y1p/(ry*ry); l > 1 {
		rx *= math.Sqrt(l)
		ry *= math.Sqrt(l)
	}
	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	k := math.Sqrt(math.Max(0, num/den))
	if large == sweep {
		k = -k
	}
	cxp, cyp := k*rx*y1p/ry, -k*ry*x1p/rx
	cx, cy := cos*cxp-sin*cyp+(x1+x2)/2, sin*cxp+cos*cyp+(y1+y2)/2
	ang := func(ux, uy, vx, vy float64) float64 {
		a := math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
		return a
	}
	t1 := ang(1, 0, (x1p-cxp)/rx, (y1p-cyp)/ry)
	dt := ang((x1p-cxp)/rx, (y1p-cyp)/ry, (-x1p-cxp)/rx, (-y1p-cyp)/ry)
	if !sweep && dt > 0 {
		dt -= 2 * math.Pi
	} else if sweep && dt < 0 {
		dt += 2 * math.Pi
	}
	n := int(math.Ceil(math.Abs(dt) / (math.Pi / 2)))
	step := dt / float64(n)
	h := 4.0 / 3 * math.Tan(step/4)
	pt := func(t float64) (float64, float64) {
		ex, ey := rx*math.Cos(t), ry*math.Sin(t)
		return cx + cos*ex - sin*ey, cy + sin*ex + cos*ey
	}
	der := func(t float64) (float64, float64) {
		ex, ey := -rx*math.Sin(t), ry*math.Cos(t)
		return cos*ex - sin*ey, sin*ex + cos*ey
	}
	var out [][6]float64
	for i := 0; i < n; i++ {
		a, b := t1+float64(i)*step, t1+float64(i+1)*step
		ax, ay := pt(a)
		bx, by := pt(b)
		dax, day := der(a)
		dbx, dby := der(b)
		if i == n-1 {
			bx, by = x2, y2
		}
		out = append(out, [6]float64{ax + h*dax, ay + h*day, bx - h*dbx, by - h*dby, bx, by})
	}
	return out
}

// PathOf writes contours back as SVG path data (font units, y up).
func PathOf(cs []project.Contour) string {
	var b strings.Builder
	f := func(v float64) string { return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) }
	for _, c := range cs {
		if len(c.Nodes) == 0 {
			continue
		}
		n := c.Nodes
		fmt.Fprintf(&b, "M%s %s", f(n[0].X), f(n[0].Y))
		last := len(n) - 1
		if c.Closed {
			last = len(n)
		}
		for i := 1; i <= last; i++ {
			a, z := n[i-1], n[i%len(n)]
			if a.Out == nil && z.In == nil {
				if i == len(n) {
					break // the closing line is implied by Z
				}
				fmt.Fprintf(&b, " L%s %s", f(z.X), f(z.Y))
				continue
			}
			c1, c2 := project.Point{X: a.X, Y: a.Y}, project.Point{X: z.X, Y: z.Y}
			if a.Out != nil {
				c1 = *a.Out
			}
			if z.In != nil {
				c2 = *z.In
			}
			fmt.Fprintf(&b, " C%s %s %s %s %s %s", f(c1.X), f(c1.Y), f(c2.X), f(c2.Y), f(z.X), f(z.Y))
		}
		if c.Closed {
			b.WriteString(" Z")
		}
		b.WriteString(" ")
	}
	return strings.TrimSpace(b.String())
}
