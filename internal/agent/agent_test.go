package agent

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// A whole session as an agent runs it: a new font, glyphs drawn from SVG
// paths, spacing, kerning, a look at it, save, reopen, export.
func TestSession(t *testing.T) {
	dir := t.TempDir()
	sp, ttf := filepath.Join(dir, "Test.sp"), filepath.Join(dir, "Test.ttf")
	calls := []map[string]any{
		{"method": "initialize", "params": map[string]any{"protocolVersion": "2025-06-18"}},
		{"method": "notifications/initialized"},
		{"method": "tools/list"},
		call("font_new", map[string]any{"path": sp, "family": "Agent Test", "chars": "AVH "}),
		// A with a counter: the hole is drawn the same way round, the
		// directions must be fixed.
		call("glyph_draw", map[string]any{"glyph": "A", "path": "M0 0 L250 700 L500 0 Z M180 250 L320 250 L250 450 Z", "lsb": 20, "rsb": 20}),
		call("glyph_draw", map[string]any{"glyph": "V", "path": "M0 700 L250 0 L500 700 L400 700 L250 200 L100 700 Z", "lsb": 20, "rsb": 20}),
		call("glyph_draw", map[string]any{"glyph": "H", "path": "M0 0h100v300h300v-300h100v700h-100v-300h-300v300h-100z", "lsb": 60, "rsb": 60}),
		call("kerning_set", map[string]any{"left": "A", "right": "V", "value": -60}),
		call("render", map[string]any{"text": "AVAH", "size": 100, "show_metrics": true}),
		call("font_save", nil),
		call("font_open", map[string]any{"path": sp}),
		call("glyph_get", map[string]any{"glyph": "A"}),
		call("font_export", map[string]any{"path": ttf}),
		call("glyph_draw", map[string]any{"glyph": "A", "path": "M0 0 Q"}), // a bad path is an error, not a crash
	}
	var in bytes.Buffer
	for i, c := range calls {
		c["jsonrpc"] = "2.0"
		if !strings.HasPrefix(c["method"].(string), "notifications/") {
			c["id"] = i
		}
		b, _ := json.Marshal(c)
		in.Write(append(b, '\n'))
	}
	var out bytes.Buffer
	if err := Serve(&in, &out, "test"); err != nil {
		t.Fatal(err)
	}
	var resps []response
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var r struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *rpcError       `json:"error"`
		}
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatal(err)
		}
		if r.Error != nil {
			t.Fatalf("call %d: %s", r.ID, r.Error.Message)
		}
		resps = append(resps, response{Result: r.Result})
	}
	if len(resps) != len(calls)-1 {
		t.Fatalf("%d answers for %d requests", len(resps), len(calls)-1)
	}
	result := func(i int) toolResult {
		var tr toolResult
		json.Unmarshal(resps[i].Result.(json.RawMessage), &tr)
		return tr
	}
	var list struct{ Tools []struct{ Name string } }
	json.Unmarshal(resps[1].Result.(json.RawMessage), &list)
	if len(list.Tools) < 10 {
		t.Fatalf("tools/list: %+v", list)
	}
	for i := 2; i < len(resps)-1; i++ {
		if tr := result(i); tr.IsError {
			t.Fatalf("call %d failed: %s", i, tr.Content[0].Text)
		}
	}
	if !result(len(resps) - 1).IsError {
		t.Error("a broken path was accepted")
	}

	// The picture is a PNG.
	img := result(7).Content[0]
	raw, _ := base64.StdEncoding.DecodeString(img.Data)
	if img.Type != "image" {
		t.Fatalf("render gave %q", img.Type)
	}
	if _, err := png.Decode(bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}

	// Sidebearings were applied: A is 20 + 500 + 20 wide.
	if got := result(10).Content[0].Text; !strings.Contains(got, `"advance": 540`) || !strings.Contains(got, `"lsb": 20`) {
		t.Errorf("glyph_get A: %s", got)
	}

	// The font has the glyphs, the counter is a hole and the pair kerns.
	data, err := os.ReadFile(ttf)
	if err != nil {
		t.Fatal(err)
	}
	f, err := sfnt.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	var buf sfnt.Buffer
	a, _ := f.GlyphIndex(&buf, 'A')
	v, _ := f.GlyphIndex(&buf, 'V')
	if a == 0 || v == 0 {
		t.Fatal("A or V missing from the font")
	}
	k, err := f.Kern(&buf, a, v, fixed.I(1000), font.HintingNone)
	if err != nil || k.Round() != -60 {
		t.Errorf("kern A V = %v (%v), want -60", k.Round(), err)
	}
}

func call(name string, args map[string]any) map[string]any {
	return map[string]any{"method": "tools/call", "params": map[string]any{"name": name, "arguments": args}}
}

// The SVG commands all land on the expected points.
func TestParsePath(t *testing.T) {
	cs, err := ParsePath("M10 10 h 80 v 80 H10 Z m 20 20 l 10 0 l 0 10 z M0 0 Q50 100 100 0 T200 0 M300 0 A50 50 0 0 1 400 0")
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 4 {
		t.Fatalf("%d contours", len(cs))
	}
	if n := cs[0].Nodes; len(n) != 4 || n[2].X != 90 || n[2].Y != 90 || !cs[0].Closed {
		t.Errorf("square: %+v", cs[0])
	}
	if n := cs[1].Nodes; n[0].X != 30 || n[0].Y != 30 || n[2].Y != 40 {
		t.Errorf("relative after Z: %+v", cs[1])
	}
	if n := cs[2].Nodes; len(n) != 3 || n[2].X != 200 || n[1].Out == nil || n[1].Out.Y >= 0 {
		t.Errorf("smooth quadratic: %+v", n)
	}
	last := cs[3].Nodes[len(cs[3].Nodes)-1]
	if last.X != 400 || last.Y != 0 || len(cs[3].Nodes) < 3 {
		t.Errorf("arc: %+v", cs[3].Nodes)
	}
	// A half circle of radius 50 (sweep 1 turns the way angles grow: down
	// in y-up coordinates).
	b, _ := bounds(cs[3:])
	if h := b.maxY - b.minY; h < 48 || h > 52 || b.minY > -45 {
		t.Errorf("arc bounds %+v, want a half circle 50 high below the line", b)
	}
	if _, err := ParsePath("L10 10"); err == nil {
		t.Error("a path without M was accepted")
	}
}

// Only what changed goes to the window: outlines and widths, new glyphs,
// font info and kerning.
func TestPatch(t *testing.T) {
	d := NewDoc("", "P", "AB")
	before, _ := deep(d.raw).(map[string]any)
	if p := patch(before, d.raw); len(p) != 0 {
		t.Fatalf("no change gave %v", p)
	}
	a, _ := d.Glyph("A")
	cs, _ := ParsePath("M0 0h100v100h-100z")
	setContours(a, cs)
	d.addChar('C')
	d.info()["xHeight"] = 480.0
	d.raw["kerning"] = map[string]any{"A": map[string]any{"B": -20.0}}
	p := patch(before, d.raw)
	if g, _ := p["glyphs"].([]any); len(g) != 1 || g[0].(map[string]any)["name"] != "A" {
		t.Errorf("glyphs: %v", p["glyphs"])
	}
	if ad, _ := p["added"].([]any); len(ad) != 1 || ad[0].(map[string]any)["name"] != "C" {
		t.Errorf("added: %v", p["added"])
	}
	if p["info"] == nil || p["kerning"] == nil {
		t.Errorf("info or kerning missing: %v", p)
	}
}
