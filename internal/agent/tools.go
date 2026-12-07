package agent

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/GeekFreak01/spline/internal/fontgen"
)

type session struct {
	doc     *Doc
	live    *window // connected to an open Spline window
	version string
}

type tool struct {
	desc   string
	props  map[string]any // JSON schema properties
	req    []string
	run    func(s *session, a map[string]any) (toolResult, error)
	readOK bool // does not change the font
}

func str(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
func num(d string) map[string]any { return map[string]any{"type": "number", "description": d} }
func boolean(d string) map[string]any {
	return map[string]any{"type": "boolean", "description": d}
}

func text(format string, a ...any) toolResult {
	return toolResult{Content: []content{{Type: "text", Text: fmt.Sprintf(format, a...)}}}
}

func argStr(a map[string]any, k string) string { s, _ := a[k].(string); return strings.TrimSpace(s) }

func argNum(a map[string]any, k string) (float64, bool) {
	v, ok := a[k].(float64)
	return v, ok && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func absPath(p string) (string, error) {
	if p == "" {
		return "", errors.New("give a file path")
	}
	return filepath.Abs(p)
}

func (s *session) need() (*Doc, error) {
	if s.doc == nil {
		return nil, errors.New("no font is open: call font_new or font_open first")
	}
	return s.doc, nil
}

var tools = map[string]tool{}
var toolOrder []string

func toolList() []map[string]any {
	out := make([]map[string]any, 0, len(toolOrder))
	for _, name := range toolOrder {
		t := tools[name]
		schema := map[string]any{"type": "object", "properties": t.props}
		if len(t.req) > 0 {
			schema["required"] = t.req
		}
		if t.props == nil {
			schema["properties"] = map[string]any{}
		}
		out = append(out, map[string]any{
			"name": name, "description": t.desc, "inputSchema": schema,
			"annotations": map[string]any{"readOnlyHint": t.readOK},
		})
	}
	return out
}

func add(name string, t tool) {
	tools[name] = t
	toolOrder = append(toolOrder, name)
}

const latinBasic = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789 .,:;!?-'\"()"

func init() {

	add("font_new", tool{
		desc: "Create a new empty font and make it the open one. It is written to path right away (refused if the file exists, unless overwrite is true).",
		props: map[string]any{
			"path":      str("Where to save the .sp file."),
			"family":    str("Font family name."),
			"chars":     str("Characters to make glyphs for. Default: basic Latin letters, digits and common punctuation."),
			"overwrite": boolean("Replace an existing file."),
		},
		req: []string{"path", "family"},
		run: func(s *session, a map[string]any) (toolResult, error) {
			p, err := absPath(argStr(a, "path"))
			if err != nil {
				return toolResult{}, err
			}
			if ow, _ := a["overwrite"].(bool); !ow {
				if _, err := os.Stat(p); err == nil {
					return toolResult{}, fmt.Errorf("%s exists: open it with font_open, or pass overwrite: true", p)
				}
			}
			chars, _ := a["chars"].(string)
			if chars == "" {
				chars = latinBasic
			}
			d := NewDoc(p, argStr(a, "family"), chars)
			if err := d.Save(p); err != nil {
				return toolResult{}, err
			}
			s.doc = d
			return text("Created %s with %d glyphs. Units per em 1000, ascender 800, cap height 700, x-height 500, descender -200.", p, len(d.glyphs())), nil
		},
	})

	add("font_open", tool{
		desc:  "Open a .sp file made by Spline (or by font_new) and make it the open font.",
		props: map[string]any{"path": str("The .sp file.")},
		req:   []string{"path"},
		run: func(s *session, a map[string]any) (toolResult, error) {
			p, err := absPath(argStr(a, "path"))
			if err != nil {
				return toolResult{}, err
			}
			d, err := Open(p)
			if err != nil {
				return toolResult{}, err
			}
			s.doc = d
			return summary(d)
		},
	})

	add("font_summary", tool{
		desc:   "The open font: metrics and every glyph with its character, width and whether it is drawn.",
		readOK: true,
		run: func(s *session, a map[string]any) (toolResult, error) {
			d, err := s.need()
			if err != nil {
				return toolResult{}, err
			}
			return summary(d)
		},
	})

	add("font_info_set", tool{
		desc: "Change the font's names and vertical metrics. Give only what changes.",
		props: map[string]any{
			"familyName": str("Family name."), "styleName": str("Style name, e.g. Regular or Bold."),
			"designer": str("Designer."), "version": str("Version, like 1.000."),
			"ascender": num("Top of tall letters and accents."), "capHeight": num("Height of capitals."),
			"xHeight": num("Height of lowercase x."), "descender": num("Bottom of descenders (negative)."),
		},
		run: func(s *session, a map[string]any) (toolResult, error) {
			d, err := s.need()
			if err != nil {
				return toolResult{}, err
			}
			info := d.info()
			var changed []string
			for _, k := range []string{"familyName", "styleName", "designer", "version"} {
				if v := argStr(a, k); v != "" {
					info[k] = v
					changed = append(changed, k)
				}
			}
			for _, k := range []string{"ascender", "capHeight", "xHeight", "descender"} {
				if v, ok := argNum(a, k); ok {
					if k == "descender" && v > 0 {
						v = -v
					}
					info[k] = math.Round(v)
					changed = append(changed, k)
				}
			}
			if len(changed) == 0 {
				return toolResult{}, errors.New("nothing to change")
			}
			d.dirty = true
			return text("Changed: %s.", strings.Join(changed, ", ")), nil
		},
	})

	add("glyph_add", tool{
		desc:  "Add glyphs for characters that the font does not have yet (existing ones are kept).",
		props: map[string]any{"chars": str("The characters, e.g. \"АБВ\" or \"€№\".")},
		req:   []string{"chars"},
		run: func(s *session, a map[string]any) (toolResult, error) {
			d, err := s.need()
			if err != nil {
				return toolResult{}, err
			}
			chars, _ := a["chars"].(string)
			var added []string
			for _, r := range chars {
				if r == '\n' || r == '\r' || r == '\t' {
					continue
				}
				if g, ok := d.addChar(r); ok {
					added = append(added, g["name"].(string))
				}
			}
			if len(added) == 0 {
				return text("All of them are already in the font."), nil
			}
			return text("Added %d: %s.", len(added), strings.Join(added, " ")), nil
		},
	})

	add("glyph_get", tool{
		desc:   "One glyph: its outline as SVG path data (font units, y up), width, sidebearings and bounds.",
		readOK: true,
		props:  map[string]any{"glyph": str("Glyph name or its character.")},
		req:    []string{"glyph"},
		run: func(s *session, a map[string]any) (toolResult, error) {
			d, err := s.need()
			if err != nil {
				return toolResult{}, err
			}
			g, err := d.Glyph(argStr(a, "glyph"))
			if err != nil {
				return toolResult{}, err
			}
			cs := contoursOf(g)
			adv := advanceOf(g)
			out := map[string]any{"name": g["name"], "advance": adv, "contours": len(cs), "path": PathOf(cs)}
			if r := codesOf(g); len(r) > 0 {
				out["char"] = string(r[0])
			}
			if b, ok := bounds(cs); ok {
				out["lsb"] = math.Round(b.minX)
				out["rsb"] = math.Round(adv - b.maxX)
				out["bounds"] = []float64{math.Round(b.minX), math.Round(b.minY), math.Round(b.maxX), math.Round(b.maxY)}
			}
			if refs, ok := g["components"]; ok {
				out["components"] = refs
			}
			bs, _ := json.MarshalIndent(out, "", "  ")
			return text("%s", bs), nil
		},
	})

	add("glyph_draw", tool{
		desc: "Draw a glyph from SVG path data in font units with y going UP (baseline y=0). " +
			"Supports M L H V C S Q T A Z, absolute and relative. Holes go in the same path; contour directions are fixed automatically. " +
			"mode \"replace\" (default) replaces the outline, \"add\" adds to it. " +
			"Give lsb and rsb to place the drawing between sidebearings (the outline is moved and the width set), or advance to set only the width.",
		props: map[string]any{
			"glyph":   str("Glyph name or its character (it is added if missing)."),
			"path":    str("SVG path data, e.g. \"M50 0 L250 700 L450 0 Z M150 250 L350 250 L340 220 L160 220 Z\"."),
			"mode":    map[string]any{"type": "string", "enum": []string{"replace", "add"}, "description": "replace (default) or add."},
			"lsb":     num("Left sidebearing to set after drawing."),
			"rsb":     num("Right sidebearing to set after drawing."),
			"advance": num("Width to set (when lsb/rsb are not given)."),
		},
		req: []string{"glyph", "path"},
		run: func(s *session, a map[string]any) (toolResult, error) {
			d, err := s.need()
			if err != nil {
				return toolResult{}, err
			}
			ref := argStr(a, "glyph")
			g, err := d.Glyph(ref)
			if err != nil {
				r := []rune(ref)
				if len(r) != 1 {
					return toolResult{}, err
				}
				g, _ = d.addChar(r[0])
			}
			if err := locked(g); err != nil {
				return toolResult{}, err
			}
			cs, err := ParsePath(argStr(a, "path"))
			if err != nil {
				return toolResult{}, err
			}
			if argStr(a, "mode") == "add" {
				cs = append(contoursOf(g), cs...)
			}
			normalize(cs)
			round(cs)
			setContours(g, cs)
			if err := applyMetrics(g, a); err != nil {
				return toolResult{}, err
			}
			d.dirty = true
			return describeGlyph(g), nil
		},
	})

	add("glyph_metrics", tool{
		desc: "Set a glyph's left and/or right sidebearing (the outline moves, the width follows) or its width.",
		props: map[string]any{
			"glyph": str("Glyph name or its character."),
			"lsb":   num("Left sidebearing."), "rsb": num("Right sidebearing."), "advance": num("Width (used when lsb/rsb are not given)."),
		},
		req: []string{"glyph"},
		run: func(s *session, a map[string]any) (toolResult, error) {
			d, err := s.need()
			if err != nil {
				return toolResult{}, err
			}
			g, err := d.Glyph(argStr(a, "glyph"))
			if err != nil {
				return toolResult{}, err
			}
			if err := locked(g); err != nil {
				return toolResult{}, err
			}
			if err := applyMetrics(g, a); err != nil {
				return toolResult{}, err
			}
			d.dirty = true
			return describeGlyph(g), nil
		},
	})

	add("glyph_clear", tool{
		desc:  "Remove a glyph's outline (the glyph and its width stay).",
		props: map[string]any{"glyph": str("Glyph name or its character.")},
		req:   []string{"glyph"},
		run: func(s *session, a map[string]any) (toolResult, error) {
			d, err := s.need()
			if err != nil {
				return toolResult{}, err
			}
			g, err := d.Glyph(argStr(a, "glyph"))
			if err != nil {
				return toolResult{}, err
			}
			if err := locked(g); err != nil {
				return toolResult{}, err
			}
			setContours(g, nil)
			d.dirty = true
			return text("Cleared %s.", g["name"]), nil
		},
	})

	add("kerning_set", tool{
		desc: "Set the kerning of a pair (negative brings the letters closer). value 0 with remove: true deletes the pair; value 0 alone is kept as an exception that cancels group kerning.",
		props: map[string]any{
			"left": str("First glyph (name, character, or @group)."), "right": str("Second glyph (name, character, or @group)."),
			"value": num("Kerning in font units."), "remove": boolean("Delete the pair."),
		},
		req: []string{"left", "right"},
		run: func(s *session, a map[string]any) (toolResult, error) {
			d, err := s.need()
			if err != nil {
				return toolResult{}, err
			}
			key := func(ref string) (string, error) {
				if strings.HasPrefix(ref, "@") && len(ref) > 1 {
					return ref, nil
				}
				g, err := d.Glyph(ref)
				if err != nil {
					return "", err
				}
				return g["name"].(string), nil
			}
			l, err := key(argStr(a, "left"))
			if err != nil {
				return toolResult{}, err
			}
			r, err := key(argStr(a, "right"))
			if err != nil {
				return toolResult{}, err
			}
			kern, _ := d.raw["kerning"].(map[string]any)
			if kern == nil {
				kern = map[string]any{}
				d.raw["kerning"] = kern
			}
			row, _ := kern[l].(map[string]any)
			if rm, _ := a["remove"].(bool); rm {
				if row != nil {
					delete(row, r)
					if len(row) == 0 {
						delete(kern, l)
					}
				}
				d.dirty = true
				return text("Removed %s %s.", l, r), nil
			}
			v, ok := argNum(a, "value")
			if !ok {
				return toolResult{}, errors.New("give value (or remove: true)")
			}
			if row == nil {
				row = map[string]any{}
				kern[l] = row
			}
			row[r] = math.Round(v)
			d.dirty = true
			return text("%s %s = %g.", l, r, math.Round(v)), nil
		},
	})

	add("kerning_list", tool{
		desc:   "The kerning pairs of the open font, optionally only those with one glyph.",
		readOK: true,
		props:  map[string]any{"glyph": str("Only pairs with this glyph (name or character).")},
		run: func(s *session, a map[string]any) (toolResult, error) {
			d, err := s.need()
			if err != nil {
				return toolResult{}, err
			}
			only := ""
			if ref := argStr(a, "glyph"); ref != "" {
				g, err := d.Glyph(ref)
				if err != nil {
					return toolResult{}, err
				}
				only = g["name"].(string)
			}
			kern, _ := d.raw["kerning"].(map[string]any)
			var lines []string
			for l, row := range kern {
				m, _ := row.(map[string]any)
				for r, v := range m {
					if only == "" || l == only || r == only {
						lines = append(lines, fmt.Sprintf("%s %s %v", l, r, v))
					}
				}
			}
			sort.Strings(lines)
			if len(lines) == 0 {
				return text("No kerning pairs."), nil
			}
			return text("%d pairs:\n%s", len(lines), strings.Join(lines, "\n")), nil
		},
	})

	add("render", tool{
		desc:   "Look at the font: a PNG of text set with the open font (widths and kerning applied). show_metrics draws the baseline, x-height, cap height and the glyph boxes.",
		readOK: true,
		props: map[string]any{
			"text": str("What to set, e.g. \"Hamburgefonstiv\" or one character."),
			"size": num("Pixels per em, 16–1000 (default 200)."), "show_metrics": boolean("Draw metric lines and glyph boxes."),
		},
		req: []string{"text"},
		run: func(s *session, a map[string]any) (toolResult, error) {
			d, err := s.need()
			if err != nil {
				return toolResult{}, err
			}
			p, err := d.Project()
			if err != nil {
				return toolResult{}, err
			}
			size := 200
			if v, ok := argNum(a, "size"); ok {
				size = int(v)
			}
			metrics, _ := a["show_metrics"].(bool)
			png, err := Render(p, argStr(a, "text"), size, metrics)
			if err != nil {
				return toolResult{}, err
			}
			return toolResult{Content: []content{{Type: "image", Data: base64.StdEncoding.EncodeToString(png), MimeType: "image/png"}}}, nil
		},
	})

	add("font_save", tool{
		desc:  "Save the open font as a .sp file (to its own path, or to path). The Spline window opens it.",
		props: map[string]any{"path": str("Save as this file instead.")},
		run: func(s *session, a map[string]any) (toolResult, error) {
			d, err := s.need()
			if err != nil {
				return toolResult{}, err
			}
			p := d.Path
			if v := argStr(a, "path"); v != "" {
				if p, err = absPath(v); err != nil {
					return toolResult{}, err
				}
			}
			if err := d.Save(p); err != nil {
				return toolResult{}, err
			}
			return text("Saved %s.", p), nil
		},
	})

	add("font_export", tool{
		desc: "Build the font file from the open font: ttf (default), otf, woff2 or woff. Glyphs that are not drawn are left out; the space is kept.",
		props: map[string]any{
			"path":   str("Where to write the font file."),
			"format": map[string]any{"type": "string", "enum": []string{"ttf", "otf", "woff2", "woff"}, "description": "Font format."},
		},
		req: []string{"path"},
		run: func(s *session, a map[string]any) (toolResult, error) {
			d, err := s.need()
			if err != nil {
				return toolResult{}, err
			}
			p, err := absPath(argStr(a, "path"))
			if err != nil {
				return toolResult{}, err
			}
			fname := argStr(a, "format")
			if fname == "" {
				fname = strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), ".")
			}
			if fname == "" {
				fname = "ttf"
			}
			f, err := fontgen.ParseFormat(fname)
			if err != nil || f == fontgen.VarTTF {
				return toolResult{}, fmt.Errorf("format must be ttf, otf, woff2 or woff")
			}
			pr, err := d.Project()
			if err != nil {
				return toolResult{}, err
			}
			data, err := fontgen.Build(pr, f)
			if err != nil {
				return toolResult{}, err
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return toolResult{}, err
			}
			if err := os.WriteFile(p, data, 0o644); err != nil {
				return toolResult{}, err
			}
			return text("Wrote %s (%d bytes).", p, len(data)), nil
		},
	})
}

// applyMetrics sets lsb/rsb (moving the outline) or the width from the
// arguments.
func applyMetrics(g map[string]any, a map[string]any) error {
	lsb, hasL := argNum(a, "lsb")
	rsb, hasR := argNum(a, "rsb")
	adv, hasA := argNum(a, "advance")
	cs := contoursOf(g)
	b, drawn := bounds(cs)
	if (hasL || hasR) && !drawn {
		return errors.New("the glyph has no outline: set advance instead of sidebearings")
	}
	if hasL {
		dx := math.Round(lsb - b.minX)
		translate(cs, dx, 0)
		setContours(g, cs)
		g["advance"] = math.Max(0, advanceOf(g)+dx)
		b.minX += dx
		b.maxX += dx
	}
	if hasR {
		g["advance"] = math.Max(0, math.Round(b.maxX+rsb))
	}
	if hasA && !hasL && !hasR {
		g["advance"] = math.Max(0, math.Round(adv))
	}
	return nil
}

func describeGlyph(g map[string]any) toolResult {
	cs := contoursOf(g)
	adv := advanceOf(g)
	if b, ok := bounds(cs); ok {
		return text("%s: %d contours, width %g, lsb %g, rsb %g, bounds %g %g %g %g.", g["name"], len(cs), adv,
			math.Round(b.minX), math.Round(adv-b.maxX), math.Round(b.minX), math.Round(b.minY), math.Round(b.maxX), math.Round(b.maxY))
	}
	return text("%s: no outline, width %g.", g["name"], adv)
}

func summary(d *Doc) (toolResult, error) {
	info := d.info()
	var b strings.Builder
	where := d.Path
	if d.live {
		where = "open in the Spline window"
		if d.label != "" {
			where += ": " + d.label
		}
	}
	fmt.Fprintf(&b, "%s — %s\n", info["familyName"], where)
	fmt.Fprintf(&b, "Units per em %g, ascender %g, cap height %g, x-height %g, descender %g.\n",
		d.num("unitsPerEm", 1000), d.num("ascender", 800), d.num("capHeight", 700), d.num("xHeight", 500), d.num("descender", -200))
	if _, ok := d.raw["masters"]; ok {
		b.WriteString("The font has masters: these tools edit the default master only.\n")
	}
	drawn := 0
	var rows []string
	for _, x := range d.glyphs() {
		g, _ := x.(map[string]any)
		if g == nil {
			continue
		}
		cs := contoursOf(g)
		mark := "-"
		if len(cs) > 0 {
			mark = "drawn"
			drawn++
		}
		ch := ""
		if r := codesOf(g); len(r) > 0 && r[0] > ' ' {
			ch = string(r[0])
		}
		lock := ""
		if l, _ := g["locked"].(bool); l {
			lock = " locked"
		}
		rows = append(rows, fmt.Sprintf("%s\t%s\t%g\t%s%s", g["name"], ch, advanceOf(g), mark, lock))
	}
	fmt.Fprintf(&b, "%d glyphs, %d drawn. name, char, width, state:\n%s", len(rows), drawn, strings.Join(rows, "\n"))
	return text("%s", b.String()), nil
}
