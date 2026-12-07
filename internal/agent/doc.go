package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/GeekFreak01/spline/internal/project"
)

// Doc is an open .sp file. It is kept as plain JSON so that everything the
// editor stores and this package does not know (notes, snapshots, masters,
// guides...) survives a save untouched.
type Doc struct {
	Path  string
	raw   map[string]any
	dirty bool
	live  bool   // the font open in a Spline window (see live.go)
	label string // its file name there
}

// Readable names for common symbols, as the editor gives them.
var symbolNames = map[rune]string{
	' ': "space", '.': "period", ',': "comma", ':': "colon", ';': "semicolon", '!': "exclam", '?': "question",
	'-': "hyphen", '–': "endash", '—': "emdash", '\'': "quotesingle", '"': "quotedbl", '«': "guillemetleft",
	'»': "guillemetright", '(': "parenleft", ')': "parenright", '[': "bracketleft", ']': "bracketright",
	'/': "slash", '&': "ampersand", '@': "at", '#': "numbersign", '%': "percent", '*': "asterisk", '+': "plus",
	'=': "equal", '_': "underscore", '<': "less", '>': "greater", '€': "Euro", '$': "dollar", '№': "numero",
	'0': "zero", '1': "one", '2': "two", '3': "three", '4': "four", '5': "five", '6': "six", '7': "seven", '8': "eight", '9': "nine",
}

func glyphName(r rune) string {
	if n, ok := symbolNames[r]; ok {
		return n
	}
	if r < 128 && unicode.IsLetter(r) {
		return string(r)
	}
	if r > 0xFFFF {
		return fmt.Sprintf("u%X", r)
	}
	return fmt.Sprintf("uni%04X", r)
}

func defaultAdvance(r rune) float64 {
	switch {
	case r == ' ':
		return 250
	case strings.ContainsRune(".,:;!'|", r):
		return 260
	case unicode.IsLower(r):
		return 520
	case unicode.IsDigit(r):
		return 560
	case strings.ContainsRune("ЖШЩЮMWФЫ", r):
		return 760
	}
	return 620
}

// NewDoc is an empty font with a glyph for each character of chars.
func NewDoc(path, family string, chars string) *Doc {
	d := &Doc{Path: path, dirty: true, raw: map[string]any{
		"format": "spline", "version": 1.0,
		"info": map[string]any{
			"familyName": family, "styleName": "Regular", "designer": "", "version": "1.000",
			"unitsPerEm": 1000.0, "ascender": 800.0, "descender": -200.0, "xHeight": 500.0, "capHeight": 700.0,
		},
		"glyphs": []any{}, "guides": []any{}, "kerning": map[string]any{}, "contextual": []any{}, "ligatures": []any{},
	}}
	for _, r := range chars {
		d.addChar(r)
	}
	return d
}

// Open reads and checks a .sp file.
func Open(path string) (*Doc, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if _, err := project.Parse(data); err != nil {
		return nil, err
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	return &Doc{Path: path, raw: raw}, nil
}

func (d *Doc) info() map[string]any {
	m, _ := d.raw["info"].(map[string]any)
	if m == nil {
		m = map[string]any{}
		d.raw["info"] = m
	}
	return m
}

func (d *Doc) num(key string, def float64) float64 {
	if v, ok := d.info()[key].(float64); ok {
		return v
	}
	return def
}

func (d *Doc) glyphs() []any {
	g, _ := d.raw["glyphs"].([]any)
	return g
}

func codesOf(g map[string]any) []rune {
	var out []rune
	if u, ok := g["unicode"].(float64); ok && u > 0 {
		out = append(out, rune(u))
	}
	if us, ok := g["unicodes"].([]any); ok {
		for _, u := range us {
			if f, ok := u.(float64); ok && f > 0 {
				out = append(out, rune(f))
			}
		}
	}
	return out
}

// Glyph finds a glyph by name, or by its character when ref is one
// character that is not also a glyph name.
func (d *Doc) Glyph(ref string) (map[string]any, error) {
	for _, x := range d.glyphs() {
		if g, ok := x.(map[string]any); ok && g["name"] == ref {
			return g, nil
		}
	}
	if utf8.RuneCountInString(ref) == 1 {
		r, _ := utf8.DecodeRuneInString(ref)
		for _, x := range d.glyphs() {
			if g, ok := x.(map[string]any); ok {
				for _, c := range codesOf(g) {
					if c == r {
						return g, nil
					}
				}
			}
		}
	}
	return nil, fmt.Errorf("no glyph %q in the font (glyph_add adds it)", ref)
}

func (d *Doc) addChar(r rune) (map[string]any, bool) {
	for _, x := range d.glyphs() {
		if g, ok := x.(map[string]any); ok && containsRune(codesOf(g), r) {
			return g, false
		}
	}
	name := glyphName(r)
	for d.has(name) {
		name += ".alt"
	}
	g := map[string]any{"name": name, "unicode": float64(r), "advance": defaultAdvance(r), "contours": []any{}}
	d.raw["glyphs"] = append(d.glyphs(), g)
	d.dirty = true
	return g, true
}

func containsRune(rs []rune, r rune) bool {
	for _, x := range rs {
		if x == r {
			return true
		}
	}
	return false
}

func (d *Doc) has(name string) bool {
	for _, x := range d.glyphs() {
		if g, ok := x.(map[string]any); ok && g["name"] == name {
			return true
		}
	}
	return false
}

// contours of a glyph in typed form.
func contoursOf(g map[string]any) []project.Contour {
	var cs []project.Contour
	b, _ := json.Marshal(g["contours"])
	json.Unmarshal(b, &cs)
	return cs
}

func setContours(g map[string]any, cs []project.Contour) {
	if cs == nil {
		cs = []project.Contour{}
	}
	var v any
	b, _ := json.Marshal(cs)
	json.Unmarshal(b, &v)
	g["contours"] = v
}

func advanceOf(g map[string]any) float64 {
	v, _ := g["advance"].(float64)
	return v
}

func locked(g map[string]any) error {
	if l, _ := g["locked"].(bool); l {
		return fmt.Errorf("glyph %q is locked in Spline; unlock it there first", g["name"])
	}
	return nil
}

// Project is the document in typed, checked form (for building and
// drawing fonts).
func (d *Doc) Project() (*project.Project, error) {
	b, err := json.Marshal(d.raw)
	if err != nil {
		return nil, err
	}
	return project.Parse(b)
}

// roundAll keeps numbers to one decimal, as the editor writes them.
func roundAll(v any) any {
	switch x := v.(type) {
	case float64:
		return math.Round(x*10) / 10
	case []any:
		for i := range x {
			x[i] = roundAll(x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = roundAll(x[k])
		}
	}
	return v
}

// Bytes is the file as the editor writes it: readable, one glyph per line.
func (d *Doc) Bytes() ([]byte, error) {
	roundAll(d.raw)
	head := map[string]any{}
	for k, v := range d.raw {
		head[k] = v
	}
	head["glyphs"] = "__GLYPHS__"
	hb, err := json.MarshalIndent(head, "", "  ")
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, g := range d.glyphs() {
		gb, err := marshal(g)
		if err != nil {
			return nil, err
		}
		lines = append(lines, "    "+string(gb))
	}
	glyphs := "[]"
	if len(lines) > 0 {
		glyphs = "[\n" + strings.Join(lines, ",\n") + "\n  ]"
	}
	out := bytes.Replace(hb, []byte(`"__GLYPHS__"`), []byte(glyphs), 1)
	if _, err := project.Parse(out); err != nil {
		return nil, fmt.Errorf("the font would not be valid: %w", err)
	}
	return append(out, '\n'), nil
}

// marshal without escaping <, > and & (glyph names like "less" are fine,
// but notes may hold them).
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// Save writes the file safely: to a temporary file first, then over the
// old one, so a failed write never leaves half a font.
func (d *Doc) Save(path string) error {
	if path == "" {
		path = d.Path
	}
	if path == "" {
		return errors.New("no file name: give a path")
	}
	data, err := d.Bytes()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	d.Path, d.dirty = path, false
	return nil
}
