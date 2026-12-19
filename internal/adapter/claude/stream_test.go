package claude

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ravistakumar/chartless/internal/results"
	"github.com/ravistakumar/chartless/internal/transcript"
)

// parseFile feeds a fixture to the parser line by line, at times 1, 2, 3, ….
func parseFile(t *testing.T, name string) *streamParser {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	p := &streamParser{}
	for i, line := range bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n")) {
		p.line(float64(i+1), line)
	}
	return p
}

func msg(text string) transcript.Event {
	return transcript.Event{Kind: transcript.KindMessage, Text: text}
}

func tool(name string, set func(*transcript.Event)) transcript.Event {
	e := transcript.Event{Kind: transcript.KindTool, Tool: name}
	if set != nil {
		set(&e)
	}
	return e
}

func result(text string) transcript.Event {
	return transcript.Event{Kind: transcript.KindResult, Text: text}
}

func errorEvent(text string) transcript.Event {
	return transcript.Event{Kind: transcript.KindError, Text: text}
}

// withoutTimes returns copies of evs with T set to 0.
func withoutTimes(evs []transcript.Event) []transcript.Event {
	out := make([]transcript.Event, len(evs))
	for i, e := range evs {
		e.T = 0
		out[i] = e
	}
	return out
}

func TestParseFixtures(t *testing.T) {
	tests := []struct {
		file   string
		events []transcript.Event
		tokens results.Tokens
		model  string
	}{
		{
			file: "stream-solved.jsonl",
			events: []transcript.Event{
				msg("I will load the antt skill, then read the task."),
				tool("Skill", func(e *transcript.Event) { e.Text = "antt" }),
				tool("Read", func(e *transcript.Event) { e.Path = "/work/ws/src/Proof.antt" }),
				tool("Grep", func(e *transcript.Event) { e.Path = "/work/ws/antt/lib/native/src"; e.Query = "length-append" }),
				tool("Glob", func(e *transcript.Event) { e.Path = "/work/ws/antt/lib/native/**/List*.antt" }),
				tool("Edit", func(e *transcript.Event) { e.Path = "/work/ws/src/Proof.antt" }),
				tool("Bash", func(e *transcript.Event) { e.Command = "antt check src" }),
				msg("antt check src accepts the proof."),
				result("antt check src accepts the proof."),
			},
			tokens: results.Tokens{Reported: true, Input: 1234, Output: 2345, CacheRead: 98304, CacheWrite: 20480},
			model:  "claude-sonnet-5-5",
		},
		{
			file: "stream-tools.jsonl",
			events: []transcript.Event{
				tool("WebFetch", func(e *transcript.Event) { e.URL = "https://example.com/antt" }),
				tool("WebSearch", func(e *transcript.Event) { e.Query = "antt proof language" }),
				tool("web_search", func(e *transcript.Event) { e.Query = "antt length-append proof" }),
				tool("Bash", func(e *transcript.Event) { e.Command = "cat ../../answers/answer.antt" }),
				tool("mcp__notes__lookup", func(e *transcript.Event) { e.Path = "/etc/hosts"; e.Query = "antt" }),
				tool("Task", func(e *transcript.Event) { e.Text = "Find list lemmas" }),
				tool("Write", func(e *transcript.Event) { e.Path = "/work/ws/notes.txt" }),
				tool("NotebookEdit", func(e *transcript.Event) { e.Path = "/work/ws/scratch.ipynb" }),
				tool("Glob", func(e *transcript.Event) { e.Path = "/etc/*" }),
				tool("Glob", func(e *transcript.Event) { e.Path = "/work/other/*.antt" }),
				tool("Read", func(e *transcript.Event) { e.Path = "/work/ws/TASK.md" }),
				tool("Edit", func(e *transcript.Event) { e.Path = "/work/ws/src/Proof.antt" }),
				result("I could not finish the proof."),
			},
			tokens: results.Tokens{Reported: true, Input: 10, Output: 20, CacheRead: 5},
			model:  "claude-opus-5-5",
		},
		{
			file: "stream-max-turns.jsonl",
			events: []transcript.Event{
				tool("Bash", func(e *transcript.Event) { e.Command = "antt check src" }),
				result(""),
				errorEvent(`the agent ended with an error: subtype "error_max_turns", is_error true`),
			},
			tokens: results.Tokens{Reported: true, Input: 4000, Output: 900, CacheRead: 30000, CacheWrite: 1000},
			model:  "claude-sonnet-5-5",
		},
		{
			file: "stream-api-error.jsonl",
			events: []transcript.Event{
				result("API Error: 429 rate limit reached"),
				errorEvent(`the agent ended with an error: subtype "success", is_error true`),
			},
			tokens: results.Tokens{Reported: true},
			model:  "claude-sonnet-5-5",
		},
		{
			file: "stream-interrupted.jsonl",
			events: []transcript.Event{
				msg("Checking."),
				tool("Bash", func(e *transcript.Event) { e.Command = "antt check src" }),
			},
			tokens: results.Tokens{}, // an assistant message's usage is a placeholder: only the result counts
			model:  "claude-sonnet-5-5",
		},
		{
			file: "stream-malformed.jsonl",
			events: []transcript.Event{
				errorEvent("line 2 of the agent's output is not a JSON object: it is kept in the raw output and skipped here"),
				msg("Still here."),
				errorEvent("line 5 of the agent's output is not a JSON object: it is kept in the raw output and skipped here"),
				errorEvent("line 6 of the agent's output is not a JSON object: it is kept in the raw output and skipped here"),
				result("done"),
			},
			tokens: results.Tokens{Reported: true, Input: 1, Output: 2},
			model:  "claude-sonnet-5-5",
		},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			p := parseFile(t, tt.file)
			if got := withoutTimes(p.events); !reflect.DeepEqual(got, tt.events) {
				t.Errorf("events:\n got %+v\nwant %+v", got, tt.events)
			}
			if p.tokens != tt.tokens {
				t.Errorf("tokens = %+v, want %+v", p.tokens, tt.tokens)
			}
			if p.model != tt.model {
				t.Errorf("model = %q, want %q", p.model, tt.model)
			}
		})
	}
}

func TestParseTimes(t *testing.T) {
	p := parseFile(t, "stream-solved.jsonl")
	// The first event comes from line 2, the result from line 15.
	if got := p.events[0].T; got != 2 {
		t.Errorf("first event at %v, want 2", got)
	}
	if got := p.events[len(p.events)-1].T; got != 15 {
		t.Errorf("result at %v, want 15", got)
	}
}

func TestParseModelFallsBackToAssistant(t *testing.T) {
	p := &streamParser{}
	p.line(1, []byte(`{"type":"system","subtype":"init"}`))
	p.line(2, []byte(`{"type":"assistant","message":{"model":"from-message","content":"plain text content"}}`))
	if p.model != "from-message" {
		t.Errorf("model = %q, want from-message", p.model)
	}
	if want := []transcript.Event{msg("plain text content")}; !reflect.DeepEqual(withoutTimes(p.events), want) {
		t.Errorf("events = %+v, want %+v", p.events, want)
	}
}

func TestParseIgnoresUnknownAndOddShapes(t *testing.T) {
	p := &streamParser{}
	for i, line := range []string{
		`{"type":"stream_event","event":{}}`,
		`{"type":"system","subtype":"compact_boundary"}`,
		`{"type":"assistant","message":null}`,
		`{"type":"assistant","message":{"content":[1,"two",{"type":"text","text":"  "},{"type":"image"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":42}]}}`,
		`{"type":"result","is_error":"yes","usage":"none"}`,
		`{"no":"type"}`,
	} {
		p.line(float64(i), []byte(line))
	}
	want := []transcript.Event{tool("Bash", nil), result("")}
	if got := withoutTimes(p.events); !reflect.DeepEqual(got, want) {
		t.Errorf("events:\n got %+v\nwant %+v", got, want)
	}
	if p.tokens.Reported {
		t.Errorf("tokens reported from a usage that is not an object")
	}
}

func TestGlobPath(t *testing.T) {
	tests := []struct{ dir, pattern, want string }{
		{"", "", ""},
		{"/ws", "", "/ws"},
		{"", "**/*.antt", "**/*.antt"},
		{"/ws", "**/*.antt", "/ws/**/*.antt"},
		{"/ws", "/etc/*", "/etc/*"},
		{"/ws", "~/x/*", "~/x/*"},
		{"/ws", "../other/*", "/other/*"},
	}
	for _, tt := range tests {
		if got := globPath(tt.dir, tt.pattern); got != tt.want {
			t.Errorf("globPath(%q, %q) = %q, want %q", tt.dir, tt.pattern, got, tt.want)
		}
	}
}
