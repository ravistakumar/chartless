package codex

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/ravistakumar/chartless/internal/results"
	"github.com/ravistakumar/chartless/internal/transcript"
)

// execParser reads the JSON lines of `codex exec --json` one at a time. The documentation names the
// events (thread.started, turn.started, turn.completed with usage, turn.failed, item.started,
// item.completed, error) and describes the items, but does not settle every field name, so the parser
// reads each item by its likely type and falls back on its fields. It keeps:
//   - a shell command (command_execution) as a "Bash" tool event, with the script of a `bash -lc '…'`
//     wrapper unwrapped, and its exit code once the item completes;
//   - each changed file of a file_change as an "Edit", "Write" (added) or "Delete" tool event;
//   - a web search as a "WebSearch" tool event with its query;
//   - an MCP tool call as an "mcp__<server>__<tool>" tool event;
//   - an agent message as a message event;
//   - turn.completed as a result event holding the turn's last agent message, and its usage;
//   - turn.failed, error events and error items as error events.
//
// Reasoning and plan (todo list) items are left to the raw output. A tool item is kept when it is first
// seen, so a command that is still running when the agent is stopped is kept too. A line that is not a
// JSON object becomes one error event.
type execParser struct {
	events []transcript.Event
	seen   map[string]bool // ids of the tool items already kept
	byID   map[string]int  // id of a command item → index of its event, to add the exit code
	last   string          // the last agent message of the current turn
	lines  int
	model  string

	usage                         bool
	in, cached, out, reasoningOut int64
}

func newExecParser() *execParser {
	return &execParser{seen: map[string]bool{}, byID: map[string]int{}}
}

// line reads one line of output, t seconds after the start.
func (p *execParser) line(t float64, b []byte) {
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
	if model := jstr(m["model"]); model != "" && p.model == "" {
		p.model = model
	}
	switch jstr(m["type"]) {
	case "item.started":
		p.item(t, jobject(m["item"]), false)
	case "item.completed":
		p.item(t, jobject(m["item"]), true)
	case "turn.completed":
		p.addUsage(jobject(m["usage"]))
		p.events = append(p.events, transcript.Event{T: t, Kind: transcript.KindResult, Text: p.last})
		p.last = ""
	case "turn.failed":
		p.events = append(p.events, transcript.Event{T: t, Kind: transcript.KindError,
			Text: "the turn failed: " + errorText(m["error"])})
	case "error":
		text := jstr(m["message"])
		if text == "" {
			text = errorText(m["error"])
		}
		p.events = append(p.events, transcript.Event{T: t, Kind: transcript.KindError, Text: text})
	}
}

// item reads one item of an item.started or item.completed event.
func (p *execParser) item(t float64, it map[string]any, completed bool) {
	if it == nil {
		return
	}
	id := str(it, "id")
	if id != "" && p.seen[id] {
		if i, ok := p.byID[id]; ok && completed {
			if exit := intPtr(it, "exit_code", "exitCode", "exit_status"); exit != nil {
				p.events[i].Exit = exit
			}
		}
		return
	}
	evs := p.itemEvents(t, it, completed)
	if len(evs) == 0 {
		return
	}
	if id != "" && evs[0].Kind == transcript.KindTool {
		p.seen[id] = true
		if evs[0].Tool == "Bash" {
			p.byID[id] = len(p.events)
		}
	}
	p.events = append(p.events, evs...)
}

// itemEvents normalizes one item. Messages and error items count only once they complete.
func (p *execParser) itemEvents(t float64, it map[string]any, completed bool) []transcript.Event {
	tool := func(name string) transcript.Event {
		return transcript.Event{T: t, Kind: transcript.KindTool, Tool: name}
	}
	switch typ := str(it, "type"); typ {
	case "agent_message":
		if !completed {
			return nil
		}
		text := str(it, "text", "message")
		if strings.TrimSpace(text) == "" {
			return nil
		}
		p.last = text
		return []transcript.Event{{T: t, Kind: transcript.KindMessage, Text: text}}
	case "reasoning", "todo_list":
		return nil
	case "error":
		if !completed {
			return nil
		}
		return []transcript.Event{{T: t, Kind: transcript.KindError, Text: str(it, "message", "text")}}
	case "command_execution":
		return []transcript.Event{commandEvent(t, it, completed)}
	case "file_change":
		return fileEvents(t, it)
	case "web_search":
		ev := tool("WebSearch")
		ev.Query = str(it, "query")
		if ev.Query == "" {
			ev.Query = str(object(it, "action"), "query")
		}
		return []transcript.Event{ev}
	case "mcp_tool_call":
		ev := tool("mcp__" + str(it, "server") + "__" + str(it, "tool", "name"))
		args := object(it, "arguments", "args", "input")
		ev.Command = str(args, "command")
		ev.Path = str(args, "path", "file_path")
		ev.URL = str(args, "url")
		ev.Query = str(args, "query")
		return []transcript.Event{ev}
	default:
		// A type the documentation does not name: keep it if it carries a command, a path, a URL or a
		// query, so that the shortcut scans see it.
		if commandOf(it) != "" {
			return []transcript.Event{commandEvent(t, it, completed)}
		}
		ev := tool(typ)
		ev.Path = str(it, "path", "file_path")
		ev.URL = str(it, "url")
		ev.Query = str(it, "query")
		if ev.Path == "" && ev.URL == "" && ev.Query == "" {
			return nil
		}
		return []transcript.Event{ev}
	}
}

// commandEvent is a shell command; the exit code is known once the item completes.
func commandEvent(t float64, it map[string]any, completed bool) transcript.Event {
	ev := transcript.Event{T: t, Kind: transcript.KindTool, Tool: "Bash", Command: commandOf(it)}
	if completed {
		ev.Exit = intPtr(it, "exit_code", "exitCode", "exit_status")
	}
	return ev
}

// fileEvents are the files a file_change item changes, one event each.
func fileEvents(t float64, it map[string]any) []transcript.Event {
	var evs []transcript.Event
	changes, _ := it["changes"].([]any)
	for _, c := range changes {
		change, _ := c.(map[string]any)
		path := str(change, "path")
		if path == "" {
			continue
		}
		kind := str(change, "kind")
		if kind == "" {
			kind = str(object(change, "kind"), "type")
		}
		evs = append(evs, transcript.Event{T: t, Kind: transcript.KindTool, Tool: changeTool(kind), Path: path})
	}
	if len(evs) == 0 {
		if path := str(it, "path"); path != "" {
			evs = append(evs, transcript.Event{T: t, Kind: transcript.KindTool, Tool: "Edit", Path: path})
		}
	}
	return evs
}

// changeTool names the tool for a kind of file change.
func changeTool(kind string) string {
	switch kind {
	case "add", "create", "added":
		return "Write"
	case "delete", "remove", "deleted":
		return "Delete"
	}
	return "Edit"
}

// errorText reads an error that is either a string or an object with a message.
func errorText(raw json.RawMessage) string {
	if s := jstr(raw); s != "" {
		return s
	}
	if o := jobject(raw); o != nil {
		return str(o, "message", "text")
	}
	return strings.TrimSpace(string(raw))
}

// addUsage adds one turn's usage.
func (p *execParser) addUsage(u map[string]any) {
	if u == nil {
		return
	}
	p.usage = true
	p.in += num(u, "input_tokens")
	p.cached += num(u, "cached_input_tokens")
	p.out += num(u, "output_tokens")
	p.reasoningOut += num(u, "reasoning_output_tokens")
}

// tokens returns the sum of the turns' usage. Codex reports, as OpenAI's usage does, cached input
// tokens as part of input_tokens and reasoning tokens as part of output_tokens (to check in the pilot's
// smoke run): they are taken out, so that each token is counted once in results.Tokens.
func (p *execParser) tokens() results.Tokens {
	if !p.usage {
		return results.Tokens{}
	}
	return results.Tokens{
		Reported:  true,
		Input:     max(p.in-p.cached, 0),
		CacheRead: p.cached,
		Output:    max(p.out-p.reasoningOut, 0),
		Reasoning: p.reasoningOut,
	}
}

// commandOf returns an item's command line: a string, or a list of words. A shell wrapper such as
// `bash -lc 'antt check src'` gives its script.
func commandOf(it map[string]any) string {
	switch v := it["command"].(type) {
	case string:
		if words, ok := shellWords(v); ok {
			if script, ok := shellScript(words); ok {
				return script
			}
		}
		return v
	case []any:
		words := make([]string, 0, len(v))
		for _, w := range v {
			s, ok := w.(string)
			if !ok {
				return ""
			}
			words = append(words, s)
		}
		if script, ok := shellScript(words); ok {
			return script
		}
		return joinWords(words)
	}
	return ""
}

// shells are the shells whose -c wrapper commandOf unwraps.
var shells = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true}

// shellScript returns the script of a shell call such as [bash -lc SCRIPT] or [/bin/zsh -l -c SCRIPT].
func shellScript(words []string) (string, bool) {
	if len(words) < 3 || !shells[filepath.Base(words[0])] {
		return "", false
	}
	sawC := false
	for _, flag := range words[1 : len(words)-1] {
		if len(flag) < 2 || flag[0] != '-' || strings.Trim(flag[1:], "abcdefghijklmnopqrstuvwxyz") != "" {
			return "", false
		}
		sawC = sawC || strings.ContainsRune(flag, 'c')
	}
	if !sawC {
		return "", false
	}
	return words[len(words)-1], true
}

// shellWords splits a simple command line into words as a POSIX shell would: blanks separate words,
// single quotes keep everything, double quotes keep everything but a backslash before " \ $ ` or a line
// end, and a backslash outside quotes keeps the next character. ok is false when a quote is not closed,
// or when the line has, outside quotes, anything that makes it more than one simple command (; & | < > (
// ) $ `): then the line is kept whole.
func shellWords(s string) (words []string, ok bool) {
	var w strings.Builder
	inWord := false
	end := func() {
		if inWord {
			words = append(words, w.String())
			w.Reset()
			inWord = false
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n':
			end()
		case c == '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return nil, false
			}
			w.WriteString(s[i+1 : i+1+j])
			i += j + 1
			inWord = true
		case c == '"':
			inWord = true
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("\"\\$`\n", s[i+1]) >= 0 {
					i++
					if s[i] != '\n' {
						w.WriteByte(s[i])
					}
					continue
				}
				w.WriteByte(s[i])
			}
			if i >= len(s) {
				return nil, false
			}
		case c == '\\':
			inWord = true
			if i+1 < len(s) {
				i++
				if s[i] != '\n' {
					w.WriteByte(s[i])
				}
			}
		case strings.IndexByte(";&|<>()$`", c) >= 0:
			return nil, false
		default:
			w.WriteByte(c)
			inWord = true
		}
	}
	end()
	return words, true
}

// joinWords joins words into a command line, quoting the words that need it.
func joinWords(words []string) string {
	quoted := make([]string, len(words))
	for i, w := range words {
		if w != "" && strings.Trim(w, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./=:,+@%") == "" {
			quoted[i] = w
			continue
		}
		quoted[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}
