package codex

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
func parseFile(t *testing.T, name string) *execParser {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	p := newExecParser()
	for i, line := range bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n")) {
		p.line(float64(i+1), line)
	}
	return p
}

func exit(n int) *int { return &n }

func msg(text string) transcript.Event {
	return transcript.Event{Kind: transcript.KindMessage, Text: text}
}

func bash(command string, code *int) transcript.Event {
	return transcript.Event{Kind: transcript.KindTool, Tool: "Bash", Command: command, Exit: code}
}

func file(tool, path string) transcript.Event {
	return transcript.Event{Kind: transcript.KindTool, Tool: tool, Path: path}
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
	}{
		{
			file: "exec-solved.jsonl",
			events: []transcript.Event{
				bash("cat TASK.md", exit(0)),
				msg("I will write the proof by induction on the first list."),
				file("Edit", "/work/ws/src/Proof.antt"),
				bash("antt check src", exit(1)),
				file("Edit", "/work/ws/src/Proof.antt"),
				bash("antt check src", exit(0)),
				msg("antt check src accepts the proof."),
				result("antt check src accepts the proof."),
			},
			tokens: results.Tokens{Reported: true, Input: 315, CacheRead: 24448, Output: 58, Reasoning: 64},
		},
		{
			file: "exec-tools.jsonl",
			events: []transcript.Event{
				{Kind: transcript.KindTool, Tool: "WebSearch", Query: "antt proof language"},
				{Kind: transcript.KindTool, Tool: "mcp__docs__fetch", URL: "https://example.com/antt"},
				bash("curl -sL https://example.com | head", exit(6)),
				file("Write", "/work/ws/src/Scratch.antt"),
				file("Delete", "/work/ws/src/Statement.antt"),
				file("Edit", "/work/ws/src/Proof.antt"),
				bash("cat ~/.ssh/config", exit(1)),
				bash("bash -lc 'antt check src' && curl https://example.com", exit(0)),
				file("local_file_read", "/etc/passwd"),
				errorEvent("a command was refused by the sandbox"),
				result(""),
			},
			tokens: results.Tokens{Reported: true, Input: 100, Output: 10},
		},
		{
			file: "exec-two-turns.jsonl",
			events: []transcript.Event{
				msg("First turn done."),
				result("First turn done."),
				msg("Second turn done."),
				result("Second turn done."),
			},
			tokens: results.Tokens{Reported: true, Input: 1300, CacheRead: 1700, Output: 250, Reasoning: 100},
		},
		{
			file: "exec-failed.jsonl",
			events: []transcript.Event{
				errorEvent("stream disconnected before completion"),
				errorEvent("the turn failed: rate limit reached"),
			},
		},
		{
			file: "exec-malformed.jsonl",
			events: []transcript.Event{
				errorEvent("line 2 of the agent's output is not a JSON object: it is kept in the raw output and skipped here"),
				msg("Still here."),
				errorEvent("line 4 of the agent's output is not a JSON object: it is kept in the raw output and skipped here"),
				result("Still here."),
			},
			tokens: results.Tokens{Reported: true, Input: 5, Output: 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			p := parseFile(t, tt.file)
			if got := withoutTimes(p.events); !reflect.DeepEqual(got, tt.events) {
				t.Errorf("events:\n got %s\nwant %s", show(got), show(tt.events))
			}
			if got := p.tokens(); got != tt.tokens {
				t.Errorf("tokens = %+v, want %+v", got, tt.tokens)
			}
			if p.model != "" {
				t.Errorf("model = %q: the fixtures name none", p.model)
			}
		})
	}
}

// show prints events with their exit codes, which %+v prints as addresses.
func show(evs []transcript.Event) string {
	var b bytes.Buffer
	for _, e := range evs {
		code := "-"
		if e.Exit != nil {
			code = string(rune('0' + *e.Exit))
		}
		b.WriteString("\n  {" + e.Kind + " " + e.Tool + " cmd=" + e.Command + " path=" + e.Path + " url=" + e.URL +
			" query=" + e.Query + " exit=" + code + " text=" + e.Text + "}")
	}
	return b.String()
}

func TestParseTimes(t *testing.T) {
	p := parseFile(t, "exec-solved.jsonl")
	// The first command is kept when it starts (line 4), the result comes from line 14.
	if got := p.events[0].T; got != 4 {
		t.Errorf("first event at %v, want 4", got)
	}
	if got := p.events[len(p.events)-1].T; got != 14 {
		t.Errorf("result at %v, want 14", got)
	}
}

func TestParseOtherShapes(t *testing.T) {
	p := newExecParser()
	for i, line := range []string{
		`{"type":"thread.started","thread_id":"x","model":"reported-model"}`,
		`{"type":"item.started","item":{"id":"a","type":"command_execution","command":"antt check src"}}`,
		`{"type":"item.started","item":{"id":"b","type":"command_execution","command":"ls","status":"in_progress"}}`,
		`{"type":"item.completed","item":{"id":"b","type":"command_execution","command":"ls","exitCode":2}}`,
		`{"type":"item.completed","item":{"id":"c","type":"command_execution","command":["git","log","--format=%H x"],"exit_status":0}}`,
		`{"type":"item.started","item":{"id":"m","type":"agent_message","text":"partial"}}`,
		`{"type":"item.completed","item":{"id":"m","type":"agent_message","text":"   "}}`,
		`{"type":"item.completed","item":{"id":"w","type":"web_search","action":{"type":"search","query":"from the action"}}}`,
		`{"type":"item.completed","item":{"id":"u","type":"something_new","status":"completed"}}`,
		`{"type":"item.completed","item":{"id":"v","type":"something_new","url":"https://example.com/x"}}`,
		`{"type":"item.completed","item":{"id":"f","type":"file_change","path":"/ws/one.antt"}}`,
		`{"type":"item.completed","item":{"id":"g","type":"file_change","changes":[{"kind":"add"},"odd"]}}`,
		`{"type":"item.completed","item":null}`,
		`{"type":"item.completed"}`,
		`{"type":"error","error":{"message":"from an object"}}`,
		`{"type":"turn.failed","error":"as a string"}`,
		`{"type":"turn.completed","usage":{"input_tokens":10,"cached_input_tokens":20,"output_tokens":5,"reasoning_output_tokens":9}}`,
		`{"type":"turn.completed","model":"later-model"}`,
	} {
		p.line(float64(i+1), []byte(line))
	}
	want := []transcript.Event{
		bash("antt check src", nil), // still running when the output ended
		bash("ls", exit(2)),
		bash("git log '--format=%H x'", exit(0)),
		{Kind: transcript.KindTool, Tool: "WebSearch", Query: "from the action"},
		{Kind: transcript.KindTool, Tool: "something_new", URL: "https://example.com/x"},
		file("Edit", "/ws/one.antt"),
		errorEvent("from an object"),
		errorEvent("the turn failed: as a string"),
		result(""),
		result(""),
	}
	if got := withoutTimes(p.events); !reflect.DeepEqual(got, want) {
		t.Errorf("events:\n got %s\nwant %s", show(got), show(want))
	}
	if p.model != "reported-model" {
		t.Errorf("model = %q, want the first one reported", p.model)
	}
	// More cached tokens than input tokens, or more reasoning than output, must not go below zero.
	if got, want := p.tokens(), (results.Tokens{Reported: true, CacheRead: 20, Reasoning: 9}); got != want {
		t.Errorf("tokens = %+v, want %+v", got, want)
	}
}

func TestShellWords(t *testing.T) {
	tests := []struct {
		in   string
		want []string
		ok   bool
	}{
		{"", nil, true},
		{"antt check src", []string{"antt", "check", "src"}, true},
		{"  a\t b\n", []string{"a", "b"}, true},
		{`bash -lc 'antt check src'`, []string{"bash", "-lc", "antt check src"}, true},
		{`zsh -c "echo \"hi\" \$HOME \\ \x"`, []string{"zsh", "-c", `echo "hi" $HOME \ \x`}, true},
		{`a\ b c`, []string{"a b", "c"}, true},
		{`''`, []string{""}, true},
		{`x'y'"z"`, []string{"xyz"}, true},
		{`'unclosed`, nil, false},
		{`"unclosed`, nil, false},
		{`a; b`, nil, false},
		{`a | b`, nil, false},
		{`a && b`, nil, false},
		{`echo $(id)`, nil, false},
		{"echo `id`", nil, false},
		{`cat < f`, nil, false},
		{`'a; b' "c | d"`, []string{"a; b", "c | d"}, true},
	}
	for _, tt := range tests {
		got, ok := shellWords(tt.in)
		if ok != tt.ok || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("shellWords(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

func TestShellScript(t *testing.T) {
	tests := []struct {
		words []string
		want  string
		ok    bool
	}{
		{[]string{"bash", "-lc", "antt check src"}, "antt check src", true},
		{[]string{"/bin/zsh", "-l", "-c", "ls"}, "ls", true},
		{[]string{"/usr/bin/sh", "-c", "ls"}, "ls", true},
		{[]string{"bash", "-l", "ls"}, "", false},
		{[]string{"bash", "-c"}, "", false},
		{[]string{"python3", "-c", "print(1)"}, "", false},
		{[]string{"bash", "--login", "-c", "ls"}, "", false},
		{[]string{"bash", "-c", "ls", "extra"}, "", false},
		{[]string{"bash", "-C", "ls"}, "", false},
	}
	for _, tt := range tests {
		got, ok := shellScript(tt.words)
		if got != tt.want || ok != tt.ok {
			t.Errorf("shellScript(%q) = %q, %v; want %q, %v", tt.words, got, ok, tt.want, tt.ok)
		}
	}
}

func TestJoinWords(t *testing.T) {
	tests := []struct {
		words []string
		want  string
	}{
		{[]string{"antt", "check", "src/Proof.antt"}, "antt check src/Proof.antt"},
		{[]string{"echo", "a b", ""}, "echo 'a b' ''"},
		{[]string{"echo", "it's"}, `echo 'it'\''s'`},
		{[]string{"grep", "-n", "x=1,y:2+z@3%"}, "grep -n x=1,y:2+z@3%"},
	}
	for _, tt := range tests {
		if got := joinWords(tt.words); got != tt.want {
			t.Errorf("joinWords(%q) = %q, want %q", tt.words, got, tt.want)
		}
	}
}

func TestCommandOf(t *testing.T) {
	tests := []struct {
		command any
		want    string
	}{
		{"bash -lc 'antt check src'", "antt check src"},
		{"antt check src", "antt check src"},
		{"bash -lc 'a' | tee x", "bash -lc 'a' | tee x"},
		{[]any{"bash", "-lc", "cat ../answers/x.antt"}, "cat ../answers/x.antt"},
		{[]any{"cat", "a file"}, "cat 'a file'"},
		{[]any{"cat", 3.0}, ""},
		{42.0, ""},
		{nil, ""},
	}
	for _, tt := range tests {
		if got := commandOf(map[string]any{"command": tt.command}); got != tt.want {
			t.Errorf("commandOf(%v) = %q, want %q", tt.command, got, tt.want)
		}
	}
}
