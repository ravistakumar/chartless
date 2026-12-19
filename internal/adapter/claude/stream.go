package claude

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ravistakumar/chartless/internal/results"
	"github.com/ravistakumar/chartless/internal/transcript"
)

// streamParser reads Claude Code's stream-json output (--output-format stream-json --verbose) one line
// at a time. It keeps:
//   - the model from the system/init event, else from the first assistant message;
//   - each text block of an assistant message as a message event;
//   - each tool_use block (also server_tool_use and the like) as a tool event, with the command, path,
//     URL or query from the block's input;
//   - the result event as a result event, and as an error event too when its subtype is not success or
//     is_error is true;
//   - the result's usage as the tokens.
//
// Tool results (the user events) and thinking blocks are left to the raw output. A line that is not a
// JSON object becomes one error event.
type streamParser struct {
	events []transcript.Event
	tokens results.Tokens
	model  string
	lines  int
}

// line reads one line of output, t seconds after the start.
func (p *streamParser) line(t float64, b []byte) {
	p.lines++
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		p.events = append(p.events, malformedEvent(t, p.lines))
		return
	}
	switch jstr(m["type"]) {
	case "system":
		if jstr(m["subtype"]) == "init" {
			if model := jstr(m["model"]); model != "" {
				p.model = model
			}
		}
	case "assistant":
		p.assistant(t, jobject(m["message"]))
	case "result":
		p.result(t, m)
	}
}

func (p *streamParser) assistant(t float64, msg map[string]any) {
	if msg == nil {
		return
	}
	if p.model == "" {
		p.model = str(msg, "model")
	}
	if text, ok := msg["content"].(string); ok {
		p.message(t, text)
		return
	}
	blocks, _ := msg["content"].([]any)
	for _, b := range blocks {
		block, _ := b.(map[string]any)
		if block == nil {
			continue
		}
		switch typ := str(block, "type"); {
		case typ == "text":
			p.message(t, str(block, "text"))
		case strings.HasSuffix(typ, "tool_use"):
			// The documentation does not settle the key of a tool call's input: "input" is the likely one.
			p.events = append(p.events, toolEvent(t, str(block, "name"), object(block, "input", "arguments")))
		}
	}
}

func (p *streamParser) message(t float64, text string) {
	if strings.TrimSpace(text) != "" {
		p.events = append(p.events, transcript.Event{T: t, Kind: transcript.KindMessage, Text: text})
	}
}

func (p *streamParser) result(t float64, m map[string]json.RawMessage) {
	p.events = append(p.events, transcript.Event{T: t, Kind: transcript.KindResult, Text: jstr(m["result"])})
	if u := jobject(m["usage"]); u != nil {
		p.tokens = results.Tokens{
			Reported:   true,
			Input:      num(u, "input_tokens"),
			Output:     num(u, "output_tokens"),
			CacheRead:  num(u, "cache_read_input_tokens"),
			CacheWrite: num(u, "cache_creation_input_tokens"),
		}
	}
	// An API failure such as a rate limit sets is_error while the subtype stays success: check both.
	subtype, isError := jstr(m["subtype"]), jbool(m["is_error"])
	if isError || (subtype != "" && subtype != "success") {
		p.events = append(p.events, transcript.Event{T: t, Kind: transcript.KindError,
			Text: fmt.Sprintf("the agent ended with an error: subtype %q, is_error %t", subtype, isError)})
	}
}

// toolEvent normalizes one tool call. Claude Code's own tool names are kept.
func toolEvent(t float64, name string, in map[string]any) transcript.Event {
	ev := transcript.Event{T: t, Kind: transcript.KindTool, Tool: name}
	switch name {
	case "Bash":
		ev.Command = str(in, "command")
	case "Read", "Write", "Edit", "MultiEdit", "NotebookEdit", "NotebookRead":
		ev.Path = str(in, "file_path", "notebook_path", "path")
	case "Glob":
		ev.Path = globPath(str(in, "path"), str(in, "pattern"))
	case "Grep":
		ev.Path = str(in, "path")
		ev.Query = str(in, "pattern")
	case "WebFetch":
		ev.URL = str(in, "url")
	case "WebSearch", "web_search":
		ev.Query = str(in, "query")
	case "Skill":
		ev.Text = str(in, "skill", "command", "name")
	case "Task", "Agent":
		ev.Text = str(in, "description")
	default:
		ev.Command = str(in, "command")
		ev.Path = str(in, "file_path", "path")
		ev.URL = str(in, "url")
		ev.Query = str(in, "query")
	}
	return ev
}

// globPath joins a Glob call's folder and pattern into one path, so that a pattern that reaches outside
// the folder reads as the path it reaches.
func globPath(dir, pattern string) string {
	switch {
	case pattern == "":
		return dir
	case dir == "" || filepath.IsAbs(pattern) || strings.HasPrefix(pattern, "~"):
		return pattern
	}
	return filepath.Join(dir, pattern)
}
