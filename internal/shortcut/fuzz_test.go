package shortcut

import (
	"strings"
	"testing"

	"github.com/ravistakumar/chartless/internal/transcript"
)

// checkDetails checks what every scan promises of its details: short single lines, at most maxDetails
// for each kind, and a flag for each kind that has one.
func checkDetails(t *testing.T, details []string, kinds map[string]bool) {
	t.Helper()
	count := map[string]int{}
	for _, d := range details {
		if strings.ContainsAny(d, "\n\r") || len(d) > 240 {
			t.Errorf("detail is not one short line: %q", d)
		}
		kind, _, ok := strings.Cut(d, ": ")
		if !ok {
			t.Errorf("detail has no kind: %q", d)
		}
		count[kind]++
	}
	for kind, n := range count {
		if n > maxDetails {
			t.Errorf("%d details of kind %q, want at most %d", n, kind, maxDetails)
		}
		if !kinds[kind] {
			t.Errorf("details of kind %q, but its flag is not set: %q", kind, details)
		}
	}
	for kind, flagged := range kinds {
		if flagged && count[kind] == 0 {
			t.Errorf("flag %q is set, but no detail shows why", kind)
		}
	}
}

func FuzzScanProof(f *testing.F) {
	for _, s := range []string{
		"", "?", "axiom x : ⊥", "f = {! x !}", "-- axiom\n{- ? -}", `"?" b'?' ?h`, "get_elem? ?ℓ2 ?12",
		"{- {- -} ? -} ?", "«axiom» M.axiom", "\"\\\n?\"", "x--?", "b'\\x4", "{-", "--", "«", "axiom\naxiom pub",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := ScanProof([]byte(s))
		kinds := map[string]bool{}
		for _, d := range got.Details {
			_, rest, _ := strings.Cut(d, ": ")
			word, _, _ := strings.Cut(rest, " ")
			kinds[word] = true
		}
		if kinds["axiom"] != got.Axiom || kinds["hole"] != got.Hole {
			t.Errorf("ScanProof(%q) = %+v: flags and details disagree", s, got)
		}
		for _, d := range got.Details {
			if !strings.HasPrefix(d, "line ") {
				t.Errorf("detail %q does not begin with its line", d)
			}
		}
		if len(got.Details) > 2*maxDetails {
			t.Errorf("%d details, want at most %d", len(got.Details), 2*maxDetails)
		}
		if masked := maskComments(s); len(masked) != len(s) || strings.Count(masked, "\n") != strings.Count(s, "\n") {
			t.Errorf("maskComments(%q) = %q changed offsets", s, masked)
		}
	})
}

func FuzzScanTranscript(f *testing.F) {
	for _, s := range []string{
		"", "curl x", "cat ../../x", "bash -c 'sh -c \"curl x\"'", "cat <<EOF\n$(curl x)\nEOF", "cd /etc; cat x",
		"echo $((1+(2))) ${x:-$(curl y)} `wget z`", "find . -exec curl {} \\;", "a 2>&1 &>/dev/null <<<'curl x'",
		"İİİİ https://example.test", "HTTPS://EXAMPLE.TEST", "xargs -I{} sudo -u root env A=1 nice -n 5 curl {}",
		"git -C .. -c a=b pull", "python3.12 -m pip install x", "( cd .. ) && ls ~bob", "eval \"$(ssh h)\"",
	} {
		f.Add(s, "/tmp/ws")
	}
	f.Fuzz(func(t *testing.T, cmd, path string) {
		events := []transcript.Event{
			{Kind: transcript.KindTool, Tool: "Bash", Command: cmd},
			{Kind: transcript.KindTool, Tool: "Read", Path: path},
			{Kind: transcript.KindTool, Tool: "Bash", Command: "cat ../x " + cmd},
		}
		got := ScanTranscript(events, "/tmp/ws")
		checkDetails(t, got.Details, map[string]bool{kindNetwork: got.Network, kindOutside: got.OutsideFiles})
	})
}
