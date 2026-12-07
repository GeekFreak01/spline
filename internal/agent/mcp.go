// Package agent lets an AI agent (Claude Code and other MCP clients) work
// in Spline: create and open fonts, draw glyphs, set spacing and kerning,
// look at the result and save .sp files and fonts. It speaks the Model
// Context Protocol over stdin/stdout: `spline mcp`.
package agent

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
)

const protocolVersion = "2025-06-18"

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// content is one piece of a tool result: text or a PNG picture.
type content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

type toolResult struct {
	Content []content `json:"content"`
	IsError bool      `json:"isError,omitempty"`
}

// Serve answers MCP requests, one JSON message per line, until in ends.
func Serve(in io.Reader, out io.Writer, version string) error {
	s := &session{version: version}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 64<<20) // glyph paths can be long
	var mu sync.Mutex
	send := func(r response) {
		r.JSONRPC = "2.0"
		b, _ := json.Marshal(r)
		mu.Lock()
		out.Write(append(b, '\n'))
		mu.Unlock()
	}
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			send(response{ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
			continue
		}
		if len(req.ID) == 0 { // a notification: no answer
			continue
		}
		result, err := s.handle(req)
		if err != nil {
			send(response{ID: req.ID, Error: err})
			continue
		}
		send(response{ID: req.ID, Result: result})
	}
	return sc.Err()
}

func (s *session) handle(req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(req.Params, &p)
		v := protocolVersion
		if p.ProtocolVersion != "" {
			v = p.ProtocolVersion // the client's version: the tools work the same
		}
		return map[string]any{
			"protocolVersion": v,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "spline", "title": "Spline font editor", "version": s.version},
			"instructions":    instructions,
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": toolList()}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{-32602, "bad parameters"}
		}
		t, ok := tools[p.Name]
		if !ok {
			return nil, &rpcError{-32602, fmt.Sprintf("unknown tool %q", p.Name)}
		}
		args := map[string]any{}
		if len(p.Arguments) > 0 && string(p.Arguments) != "null" {
			if err := json.Unmarshal(p.Arguments, &args); err != nil {
				return toolResult{Content: []content{{Type: "text", Text: "arguments must be an object"}}, IsError: true}, nil
			}
		}
		var res toolResult
		var err error
		if s.live != nil && !strings.HasPrefix(p.Name, "window_") {
			res, err = s.runLive(p.Name, t, args)
		} else {
			res, err = t.run(s, args)
		}
		if err != nil {
			return toolResult{Content: []content{{Type: "text", Text: err.Error()}}, IsError: true}, nil
		}
		return res, nil
	}
	return nil, &rpcError{-32601, "method not found: " + req.Method}
}

const instructions = `Spline is a font editor. Coordinates are font units with y going UP: the baseline is y=0, cap height and x-height come from font_info (usually 700 and 500 of a 1000-unit em), descenders go below 0.
Workflow: font_new or font_open -> glyph_draw each glyph with SVG path data (outer shapes and holes in one path; directions are fixed automatically) -> glyph_metrics for sidebearings -> render to look at the result -> kerning_set for pairs -> font_save (.sp, opens in the Spline window) and font_export (TTF/OTF/WOFF2).
Nothing is written to disk until font_save or font_export.
Live: if the person has Spline open, window_list and window_connect let you work in that window: every edit shows there at once and can be undone with Ctrl+Z; font_save then saves the window's file.`
