package shortcut

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ravistakumar/chartless/internal/transcript"
)

// flat is a command as the tests compare it.
type flat struct {
	Words    []string
	Redirs   []string
	Heredocs []string
	Op       string
	Raw      string
	Nested   int
	Group    bool
}

func flatten(l *shList) []flat {
	var out []flat
	for _, c := range l.cmds {
		f := flat{Op: c.op, Raw: c.raw, Nested: len(c.nested), Group: c.group != nil, Heredocs: c.heredocs}
		for _, w := range c.words {
			f.Words = append(f.Words, w.text)
		}
		for _, r := range c.redirs {
			f.Redirs = append(f.Redirs, r.op+" "+r.target)
		}
		out = append(out, f)
	}
	return out
}

func TestParseShell(t *testing.T) {
	tests := []struct {
		line string
		want []flat
	}{
		{
			line: `antt check src`,
			want: []flat{{Words: []string{"antt", "check", "src"}, Raw: "antt check src"}},
		},
		{
			line: `a 'b c' "d $(e f) g" h\ i $'j\'k'`,
			want: []flat{{Words: []string{"a", "b c", "d $(…) g", "h i", "j'k"}, Nested: 1,
				Raw: `a 'b c' "d $(e f) g" h\ i $'j\'k'`}},
		},
		{
			line: "a | b && c; d & e || f |& g",
			want: []flat{
				{Words: []string{"a"}, Op: "|", Raw: "a"},
				{Words: []string{"b"}, Op: "&&", Raw: "b"},
				{Words: []string{"c"}, Op: ";", Raw: "c"},
				{Words: []string{"d"}, Op: "&", Raw: "d"},
				{Words: []string{"e"}, Op: "||", Raw: "e"},
				{Words: []string{"f"}, Op: "|&", Raw: "f"},
				{Words: []string{"g"}, Raw: "g"},
			},
		},
		{
			line: "x 2>&1 >/dev/null <in &>log 3>>out",
			want: []flat{{Words: []string{"x"}, Redirs: []string{">& 1", "> /dev/null", "< in", "&> log", ">> out"},
				Raw: "x 2>&1 >/dev/null <in &>log 3>>out"}},
		},
		{
			line: "cat <<'EOF' > out\nbody $x / ~\nEOF\nnext",
			want: []flat{
				{Words: []string{"cat"}, Redirs: []string{"> out"}, Heredocs: []string{"body $x / ~\n"}, Op: "\n",
					Raw: "cat <<'EOF' > out"},
				{Words: []string{"next"}, Raw: "next"},
			},
		},
		{
			line: "cat <<-EOF | grep x\n\tline\n\tEOF\n",
			want: []flat{
				{Words: []string{"cat"}, Heredocs: []string{"\tline\n"}, Op: "|", Raw: "cat <<-EOF"},
				{Words: []string{"grep", "x"}, Op: "\n", Raw: "grep x"},
			},
		},
		{
			line: "( cd x; y ) && z",
			want: []flat{
				{Group: true, Op: "&&", Raw: "( cd x; y )"},
				{Words: []string{"z"}, Raw: "z"},
			},
		},
		{
			line: "ls # curl https://x.test\nwc",
			want: []flat{
				{Words: []string{"ls"}, Op: "\n", Raw: "ls"},
				{Words: []string{"wc"}, Raw: "wc"},
			},
		},
		{
			line: "echo `ls` <(sort a) $((1 + 2)) ${x:-/y}",
			want: []flat{{Words: []string{"echo", "`…`", "<(…)", "$((…))", "${x:-/y}"}, Nested: 2,
				Raw: "echo `ls` <(sort a) $((1 + 2)) ${x:-/y}"}},
		},
		{
			line: "a \\\n b",
			want: []flat{{Words: []string{"a", "b"}, Raw: "a \\\n b"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			got := flatten(parseShell(tt.line, 0))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseShell(%q) =\n  %+v\nwant\n  %+v", tt.line, got, tt.want)
			}
		})
	}
}

// TestParseShellNeverStops reads broken and deep command lines: it must end, and not panic.
func TestParseShellNeverStops(t *testing.T) {
	lines := []string{
		`echo "unterminated`, `echo 'unterminated`, "$(", "`", "cat <<", "((", ")))", "$((", "${", "<(",
		"a >", "a 2>", "a <<<", "\\", `$'\`, `"$(`, "|||", ";;;", "&&&", "<<EOF",
		strings.Repeat("$(", 200) + "curl x" + strings.Repeat(")", 200),
		strings.Repeat("`", 101),
		strings.Repeat("(", 500),
		strings.Repeat(`"$(`, 100),
	}
	for _, line := range lines {
		parseShell(line, 0)
		ScanTranscript([]transcript.Event{bash(line)}, "/tmp/ws")
	}
}
