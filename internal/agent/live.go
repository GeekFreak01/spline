package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"
)

// Working in an open Spline window: each open window leaves a note (port
// and key) in the user's settings folder; the agent connects to one and
// every edit goes to the window, where it shows at once and is an undo
// step. Without a connection the tools work on .sp files.

type window struct {
	Port int    `json:"port"`
	Key  string `json:"key"`
	PID  int    `json:"pid"`
	File string `json:"-"`
	Page bool   `json:"-"` // the page is there to take commands
}

var httpClient = &http.Client{Timeout: 130 * time.Second}

func liveDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "Spline", "live")
}

// windows are the open Spline windows that answer; notes of closed ones
// are removed.
func windows() []window {
	dir := liveDir()
	entries, _ := os.ReadDir(dir)
	var out []window
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(path)
		var w window
		if err != nil || json.Unmarshal(b, &w) != nil || w.Port == 0 {
			continue
		}
		var ping struct {
			File string `json:"file"`
			Page bool   `json:"page"`
		}
		if err := w.get("/agent/ping", &ping); err != nil {
			os.Remove(path) // a window that is gone
			continue
		}
		w.File, w.Page = ping.File, ping.Page
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out
}

func (w window) url(path string) string { return fmt.Sprintf("http://127.0.0.1:%d%s", w.Port, path) }

func (w window) get(path string, out any) error {
	req, _ := http.NewRequest(http.MethodGet, w.url(path), nil)
	req.Header.Set("X-Spline-Agent", w.Key)
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// call runs a command in the window's page.
func (w window) call(op string, data any, out any) error {
	body, _ := json.Marshal(map[string]any{"op": op, "data": data})
	req, _ := http.NewRequest(http.MethodPost, w.url("/agent/call"), bytes.NewReader(body))
	req.Header.Set("X-Spline-Agent", w.Key)
	req.Header.Set("X-Spline", "1")
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("the Spline window is not reachable: %w", err)
	}
	defer resp.Body.Close()
	var rep struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rep); err != nil {
		return fmt.Errorf("the Spline window answered %s", resp.Status)
	}
	if !rep.OK {
		if rep.Error == "" {
			rep.Error = "the window refused"
		}
		return errors.New(rep.Error)
	}
	if out != nil {
		return json.Unmarshal(rep.Result, out)
	}
	return nil
}

type snapshot struct {
	Project  map[string]any `json:"project"`
	File     string         `json:"file"`
	FileName string         `json:"fileName"`
	Editable bool           `json:"editable"`
	Current  string         `json:"current"`
}

// pull takes the window's font as it is now.
func (w window) pull() (*Doc, snapshot, error) {
	var s snapshot
	if err := w.call("snapshot", nil, &s); err != nil {
		return nil, s, err
	}
	if s.Project == nil {
		return nil, s, errors.New("the window has no font open")
	}
	name := s.File
	if name == "" {
		name = s.FileName
	}
	return &Doc{Path: s.File, raw: s.Project, live: true, label: name}, s, nil
}

// patch is what changed between the window's font and the edited copy:
// outlines and widths of glyphs, new glyphs, font info and kerning.
func patch(before, after map[string]any) map[string]any {
	byName := func(m map[string]any) (map[string]map[string]any, []string) {
		out := map[string]map[string]any{}
		var order []string
		gs, _ := m["glyphs"].([]any)
		for _, x := range gs {
			if g, ok := x.(map[string]any); ok {
				if n, _ := g["name"].(string); n != "" {
					out[n] = g
					order = append(order, n)
				}
			}
		}
		return out, order
	}
	old, _ := byName(before)
	now, order := byName(after)
	var glyphs, added []any
	for _, n := range order {
		g := now[n]
		o, ok := old[n]
		if !ok {
			added = append(added, g)
			continue
		}
		if !reflect.DeepEqual(o["contours"], g["contours"]) || !reflect.DeepEqual(o["advance"], g["advance"]) {
			glyphs = append(glyphs, map[string]any{"name": n, "contours": g["contours"], "advance": g["advance"]})
		}
	}
	out := map[string]any{}
	if len(glyphs) > 0 {
		out["glyphs"] = glyphs
	}
	if len(added) > 0 {
		out["added"] = added
	}
	if !reflect.DeepEqual(before["info"], after["info"]) {
		out["info"] = after["info"]
	}
	if !reflect.DeepEqual(before["kerning"], after["kerning"]) {
		k := after["kerning"]
		if k == nil {
			k = map[string]any{}
		}
		out["kerning"] = k
	}
	return out
}

// deep copies JSON-like data, so the edited copy can be compared with the
// window's font.
func deep(v any) any {
	b, _ := json.Marshal(v)
	var out any
	json.Unmarshal(b, &out)
	return out
}

// runLive runs a tool on the window's font and sends what changed back.
func (s *session) runLive(name string, t tool, args map[string]any) (toolResult, error) {
	w := *s.live
	switch name {
	case "font_new", "font_open":
		return toolResult{}, errors.New("connected to a Spline window: open or create files in the window, or call window_disconnect first")
	case "font_save":
		if argStr(args, "path") == "" {
			var r struct{ File string }
			if err := w.call("save", nil, &r); err != nil {
				return toolResult{}, err
			}
			return text("The window saved %s.", r.File), nil
		}
	}
	d, snap, err := w.pull()
	if err != nil {
		return toolResult{}, err
	}
	if !t.readOK && name != "font_save" && name != "font_export" && !snap.Editable {
		return toolResult{}, errors.New("in the window, another master or a smart part is being edited: switch back to the default master first")
	}
	before, _ := deep(d.raw).(map[string]any)
	s.doc = d
	defer func() { s.doc = nil }()
	res, err := t.run(s, args)
	if err != nil || t.readOK || name == "font_save" || name == "font_export" {
		return res, err
	}
	p := patch(before, d.raw)
	if len(p) == 0 {
		return res, nil
	}
	if err := w.call("apply", p, nil); err != nil {
		return toolResult{}, fmt.Errorf("the window did not take the change: %w", err)
	}
	return res, nil
}

func init() {
	add("window_list", tool{
		desc:   "The open Spline windows on this computer and their files. Connect to one with window_connect to work in it live.",
		readOK: true,
		run: func(s *session, a map[string]any) (toolResult, error) {
			ws := windows()
			if len(ws) == 0 {
				return text("No Spline window is open. Ask the person to open Spline (with the font), or work on .sp files with font_open / font_new."), nil
			}
			var b strings.Builder
			for i, w := range ws {
				file := w.File
				if file == "" {
					file = "(a font not saved to a file yet)"
				}
				state := ""
				if !w.Page {
					state = " — the editor page is not open"
				}
				fmt.Fprintf(&b, "%d. %s%s\n", i+1, file, state)
			}
			return text("%s", strings.TrimSpace(b.String())), nil
		},
	})
	add("window_connect", tool{
		desc: "Work live in an open Spline window: from now on every tool acts on the font open there, the person sees each change at once, and each change is an undo step (Ctrl+Z) in the window. " +
			"Give the window's number from window_list or part of its file name; with one window open, nothing is needed.",
		props: map[string]any{"window": str("Number from window_list, or part of the file name.")},
		run: func(s *session, a map[string]any) (toolResult, error) {
			ws := windows()
			if len(ws) == 0 {
				return toolResult{}, errors.New("no Spline window is open")
			}
			pick := argStr(a, "window")
			var w *window
			switch {
			case pick == "" && len(ws) == 1:
				w = &ws[0]
			case pick == "":
				return toolResult{}, errors.New("several windows are open: give a number from window_list")
			default:
				var n int
				if _, err := fmt.Sscanf(pick, "%d", &n); err == nil && n >= 1 && n <= len(ws) && fmt.Sprint(n) == pick {
					w = &ws[n-1]
				} else {
					for i := range ws {
						if strings.Contains(strings.ToLower(ws[i].File), strings.ToLower(pick)) {
							w = &ws[i]
							break
						}
					}
				}
			}
			if w == nil {
				return toolResult{}, fmt.Errorf("no window matches %q", pick)
			}
			if !w.Page {
				return toolResult{}, errors.New("that window's editor page is not open")
			}
			d, snap, err := w.pull()
			if err != nil {
				return toolResult{}, err
			}
			s.live, s.doc = w, nil
			res, _ := summary(d)
			note := "Connected. Changes now go straight into the window."
			if snap.Current != "" {
				note += fmt.Sprintf(" The person has glyph %s open.", snap.Current)
			}
			if !snap.Editable {
				note += " Note: another master or a smart part is being edited there, so edits are refused until the default master is back."
			}
			res.Content = append([]content{{Type: "text", Text: note}}, res.Content...)
			return res, nil
		},
	})
	add("window_disconnect", tool{
		desc:   "Stop working in the Spline window; the tools go back to working on .sp files.",
		readOK: true,
		run: func(s *session, a map[string]any) (toolResult, error) {
			if s.live == nil {
				return text("Not connected to a window."), nil
			}
			s.live = nil
			return text("Disconnected from the window."), nil
		},
	})
}
