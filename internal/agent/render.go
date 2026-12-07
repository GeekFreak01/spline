package agent

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"

	"golang.org/x/image/vector"

	"github.com/GeekFreak01/spline/internal/project"
)

// placed is a glyph at a pen position in a line of text.
type placed struct {
	g *project.Glyph
	x float64
}

// lineOf lays out text with the font's widths and kerning (glyph pairs and
// groups, the most specific rule winning). Characters missing from the
// font are skipped with the width of half an em.
func lineOf(p *project.Project, text string) ([]placed, float64) {
	byCode := map[rune]*project.Glyph{}
	for i := range p.Glyphs {
		g := &p.Glyphs[i]
		for _, u := range append([]int{g.Unicode}, g.Unicodes...) {
			if u > 0 {
				if _, ok := byCode[rune(u)]; !ok {
					byCode[rune(u)] = g
				}
			}
		}
	}
	kern := func(a, b *project.Glyph) float64 {
		for _, l := range []string{a.Name, "@" + a.KernRight} {
			for _, r := range []string{b.Name, "@" + b.KernLeft} {
				if l == "@" || r == "@" {
					continue
				}
				if v, ok := p.Kerning[l][r]; ok {
					return v
				}
			}
		}
		return 0
	}
	var out []placed
	x := 0.0
	var prev *project.Glyph
	for _, r := range text {
		g := byCode[r]
		if g == nil {
			x += float64(p.Info.UnitsPerEm) / 2
			prev = nil
			continue
		}
		if prev != nil {
			x += kern(prev, g)
		}
		out = append(out, placed{g, x})
		x += g.Advance
		prev = g
	}
	return out, x
}

// Render draws a line of text (or one glyph with its metric lines) as a
// PNG, sizePx pixels per em, dark ink on white.
func Render(p *project.Project, text string, sizePx int, metrics bool) ([]byte, error) {
	if sizePx < 16 {
		sizePx = 16
	}
	if sizePx > 1000 {
		sizePx = 1000
	}
	upm := float64(p.Info.UnitsPerEm)
	if upm <= 0 {
		upm = 1000
	}
	s := float64(sizePx) / upm
	line, width := lineOf(p, text)
	asc, desc := math.Max(float64(p.Info.Ascender), upm*0.8), math.Min(float64(p.Info.Descender), -upm*0.2)
	pad := 16.0
	w := int(math.Ceil(width*s + 2*pad))
	h := int(math.Ceil((asc-desc)*s + 2*pad))
	if w < 64 {
		w = 64
	}
	if w > 4000 {
		w = 4000
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	base := pad + asc*s // baseline in pixels from the top
	X := func(x float64) float32 { return float32(pad + x*s) }
	Y := func(y float64) float32 { return float32(base - y*s) }

	if metrics {
		lineCol := color.RGBA{0xB8, 0xC8, 0xE0, 0xFF}
		hline := func(y float64) {
			py := int(math.Round(float64(Y(y))))
			for px := 0; px < w; px++ {
				if py >= 0 && py < h {
					img.Set(px, py, lineCol)
				}
			}
		}
		for _, y := range []float64{0, float64(p.Info.XHeight), float64(p.Info.CapHeight), float64(p.Info.Ascender), float64(p.Info.Descender)} {
			hline(y)
		}
		boxCol := color.RGBA{0xE6, 0xB0, 0xB0, 0xFF}
		for _, pl := range line {
			for _, x := range []float64{pl.x, pl.x + pl.g.Advance} {
				px := int(math.Round(float64(X(x))))
				for py := 0; py < h; py++ {
					if px >= 0 && px < w {
						img.Set(px, py, boxCol)
					}
				}
			}
		}
	}

	r := vector.NewRasterizer(w, h)
	for _, pl := range line {
		for _, c := range pl.g.Outline() {
			n := c.Nodes
			if len(n) < 2 {
				continue
			}
			r.MoveTo(X(pl.x+n[0].X), Y(n[0].Y))
			for i := 1; i <= len(n); i++ {
				a, z := n[i-1], n[i%len(n)]
				if a.Out == nil && z.In == nil {
					r.LineTo(X(pl.x+z.X), Y(z.Y))
					continue
				}
				c1, c2 := project.Point{X: a.X, Y: a.Y}, project.Point{X: z.X, Y: z.Y}
				if a.Out != nil {
					c1 = *a.Out
				}
				if z.In != nil {
					c2 = *z.In
				}
				r.CubeTo(X(pl.x+c1.X), Y(c1.Y), X(pl.x+c2.X), Y(c2.Y), X(pl.x+z.X), Y(z.Y))
			}
			r.ClosePath()
		}
	}
	ink := image.NewUniform(color.RGBA{0x1C, 0x1C, 0x1C, 0xFF})
	r.Draw(img, img.Bounds(), ink, image.Point{})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
