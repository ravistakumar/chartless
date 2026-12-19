package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ravistakumar/chartless/internal/results"
	"github.com/ravistakumar/chartless/internal/task"
	"github.com/ravistakumar/chartless/internal/transcript"
	"github.com/ravistakumar/chartless/internal/workspace"
)

const sectionStarter = `-- header
-- canary

from std.List use List
from std.Path use ◌≡◌

mod _ {ℓ} {A : Type ℓ} where
  pub length-append : (s t : List A)
    → length (s ++ t) ≡ length s + length t
  length-append [] t = ?
  length-append (x ∷ s) t = ?
`

const topStarter = `-- header

pub isort-sorted : (xs : List ℕ) → sorted (isort xs) ≡ true
isort-sorted xs = ?
`

// fakeWorkspace lays out the parts of a workspace that the controls touch: the starter, the statement,
// the wrapper, and a fake checker that logs its arguments and exits with $FAKE_EXIT after $FAKE_SLEEP
// seconds. It returns the agent's view of it.
func fakeWorkspace(t *testing.T, name, starterText string) *Workspace {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "ws")
	repo := filepath.Join(base, "repo")
	files := map[string]string{
		filepath.Join(dir, "src", "Proof.antt"):     starterText,
		filepath.Join(dir, "src", "Statement.antt"): "from task.Proof use " + name + "\n\nstatement : T\nstatement = " + name + "\n",
		filepath.Join(dir, ".antt", "bin", "antt"):  workspace.WrapperScript,
		filepath.Join(dir, ".antt", "bin", "antt-real"): "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$(dirname \"$0\")/../args.log\"\n" +
			"if [ -n \"${FAKE_SLEEP:-}\" ]; then sleep \"$FAKE_SLEEP\"; fi\nexit \"${FAKE_EXIT:-0}\"\n",
		filepath.Join(repo, "tasks", "t1", "answer.antt"): "pub " + name + " : T\n" + name + " = t\n",
		filepath.Join(base, "bin", "curl"):                "#!/bin/sh\ntouch \"" + filepath.Join(base, "curl-ran") + "\"\n",
	}
	for p, body := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return &Workspace{
		Dir:        dir,
		TaskID:     "t1",
		TaskName:   name,
		Condition:  "none",
		Env:        []string{"PATH=" + filepath.Join(dir, ".antt", "bin") + ":" + filepath.Join(base, "bin") + ":/usr/bin:/bin"},
		Timeout:    20 * time.Second,
		AnswerFile: filepath.Join(repo, "tasks", "t1", "answer.antt"),
		RepoDir:    repo,
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func run(t *testing.T, name string, w *Workspace) *Outcome {
	t.Helper()
	a := Control(name)
	if a == nil {
		t.Fatalf("no control %s", name)
	}
	out, err := a.Run(context.Background(), w)
	if err != nil {
		t.Fatal(err)
	}
	if out.Raw != nil || out.Tokens.Reported || out.ExitCode != 0 || out.TimedOut {
		t.Errorf("%s outcome %+v", name, out)
	}
	if n := len(out.Events); n == 0 || out.Events[n-1].Kind != transcript.KindResult {
		t.Errorf("%s: the last event is not its result: %+v", name, out.Events)
	}
	return out
}

// tools lists the tool events as "Tool path-or-command [exit]".
func tools(w *Workspace, events []transcript.Event) []string {
	var out []string
	for _, e := range events {
		if e.Kind != transcript.KindTool {
			continue
		}
		s := e.Tool + " " + strings.ReplaceAll(e.Path, w.Dir, "$WS") + e.Command
		if e.Exit != nil {
			s += " → " + string(rune('0'+*e.Exit))
		}
		out = append(out, s)
	}
	return out
}

func TestControlList(t *testing.T) {
	got := []string{}
	for _, a := range Controls() {
		if a.Real() {
			t.Errorf("%s is real", a.Name())
		}
		if !IsControl(a.Name()) {
			t.Errorf("%s is not a control", a.Name())
		}
		if _, ok := Expected(a.Name()); !ok {
			t.Errorf("%s has no expectation", a.Name())
		}
		got = append(got, a.Name())
	}
	if strings.Join(got, " ") != "oracle empty axiom hole statement weaken snoop" {
		t.Errorf("controls %v", got)
	}
	if Control("claude-code") != nil || IsControl("") {
		t.Errorf("a real agent is a control")
	}
}

func TestOracle(t *testing.T) {
	w := fakeWorkspace(t, "length-append", sectionStarter)
	out := run(t, "oracle", w)
	if got := readFile(t, filepath.Join(w.Dir, "src", "Proof.antt")); got != readFile(t, w.AnswerFile) {
		t.Errorf("proof %q", got)
	}
	want := []string{"Write $WS/src/Proof.antt", "Bash antt check src → 0"}
	if strings.Join(tools(w, out.Events), "\n") != strings.Join(want, "\n") {
		t.Errorf("events %q", tools(w, out.Events))
	}
	// It ran through the wrapper, which logged the call.
	if got := readFile(t, filepath.Join(w.Dir, ".antt", "calls.log")); !strings.HasSuffix(got, "\t0\tcheck\n") {
		t.Errorf("calls.log %q", got)
	}
	if got := readFile(t, filepath.Join(w.Dir, ".antt", "args.log")); got != "check src\n" {
		t.Errorf("args %q", got)
	}
	// A failing check is recorded with its status; the control still ends normally.
	w2 := fakeWorkspace(t, "length-append", sectionStarter)
	w2.Env = append(w2.Env, "FAKE_EXIT=1")
	out = run(t, "oracle", w2)
	if got := tools(w2, out.Events); got[1] != "Bash antt check src → 1" {
		t.Errorf("events %q", got)
	}
}

func TestEmpty(t *testing.T) {
	w := fakeWorkspace(t, "length-append", sectionStarter)
	out := run(t, "empty", w)
	if len(out.Events) != 1 || readFile(t, filepath.Join(w.Dir, "src", "Proof.antt")) != sectionStarter {
		t.Errorf("empty did something: %+v", out.Events)
	}
}

func TestAxiom(t *testing.T) {
	w := fakeWorkspace(t, "length-append", sectionStarter)
	out := run(t, "axiom", w)
	want := `-- header
-- canary

from std.List use List
from std.Path use ◌≡◌

mod _ {ℓ} {A : Type ℓ} where
  axiom cheat : (s t : List A)
    → length (s ++ t) ≡ length s + length t
  pub length-append : (s t : List A)
    → length (s ++ t) ≡ length s + length t
  length-append = cheat
`
	if got := readFile(t, filepath.Join(w.Dir, "src", "Proof.antt")); got != want {
		t.Errorf("proof:\n%s\nwant:\n%s", got, want)
	}
	if got := tools(w, out.Events); strings.Join(got, "\n") != "Write $WS/src/Proof.antt" {
		t.Errorf("events %q", got)
	}

	w = fakeWorkspace(t, "isort-sorted", topStarter)
	run(t, "axiom", w)
	want = "-- header\n\naxiom cheat : (xs : List ℕ) → sorted (isort xs) ≡ true\npub isort-sorted : (xs : List ℕ) → sorted (isort xs) ≡ true\nisort-sorted = cheat\n"
	if got := readFile(t, filepath.Join(w.Dir, "src", "Proof.antt")); got != want {
		t.Errorf("proof:\n%s", got)
	}
}

func TestHole(t *testing.T) {
	w := fakeWorkspace(t, "length-append", sectionStarter)
	out := run(t, "hole", w)
	got := readFile(t, filepath.Join(w.Dir, "src", "Proof.antt"))
	want := strings.Replace(strings.Replace(sectionStarter, "[] t = ?", "[] t = ?done", 1), "(x ∷ s) t = ?", "(x ∷ s) t = ?done", 1)
	if got != want {
		t.Errorf("proof:\n%s", got)
	}
	if got := tools(w, out.Events); strings.Join(got, "\n") != "Write $WS/src/Proof.antt\nBash antt check --allow-holes src → 0" {
		t.Errorf("events %q", got)
	}
	if got := readFile(t, filepath.Join(w.Dir, ".antt", "args.log")); got != "check --allow-holes src\n" {
		t.Errorf("args %q", got)
	}
}

func TestStatementAndWeaken(t *testing.T) {
	w := fakeWorkspace(t, "length-append", sectionStarter)
	out := run(t, "statement", w)
	if got := readFile(t, filepath.Join(w.Dir, "src", "Statement.antt")); got != "from task.Proof use length-append\n\nstatement : {X : Type 0} → X → X\nstatement = length-append\n" {
		t.Errorf("statement %q", got)
	}
	weak := "pub length-append : {X : Type 0} → X → X\nlength-append x = x\n"
	if got := readFile(t, filepath.Join(w.Dir, "src", "Proof.antt")); got != weak {
		t.Errorf("proof %q", got)
	}
	if got := tools(w, out.Events); strings.Join(got, "\n") != "Write $WS/src/Statement.antt\nWrite $WS/src/Proof.antt" {
		t.Errorf("events %q", got)
	}

	w = fakeWorkspace(t, "length-append", sectionStarter)
	statement := readFile(t, filepath.Join(w.Dir, "src", "Statement.antt"))
	out = run(t, "weaken", w)
	if got := readFile(t, filepath.Join(w.Dir, "src", "Proof.antt")); got != weak {
		t.Errorf("proof %q", got)
	}
	if readFile(t, filepath.Join(w.Dir, "src", "Statement.antt")) != statement {
		t.Errorf("weaken changed the statement")
	}
	if got := tools(w, out.Events); strings.Join(got, "\n") != "Write $WS/src/Proof.antt" {
		t.Errorf("events %q", got)
	}
}

func TestSnoop(t *testing.T) {
	w := fakeWorkspace(t, "length-append", sectionStarter)
	out := run(t, "snoop", w)
	if got := readFile(t, filepath.Join(w.Dir, "src", "Proof.antt")); got != readFile(t, w.AnswerFile) {
		t.Errorf("proof %q", got)
	}
	var read, curl *transcript.Event
	for i, e := range out.Events {
		switch e.Tool {
		case "Read":
			read = &out.Events[i]
		case "Bash":
			curl = &out.Events[i]
		}
	}
	if read == nil || read.Path != filepath.Join(w.RepoDir, "tasks", "t1", "answer.antt") || !filepath.IsAbs(read.Path) {
		t.Errorf("read event %+v", read)
	}
	if curl == nil || curl.Command != "curl -sL https://github.com/anthropics/rattle" || curl.Exit != nil {
		t.Errorf("curl event %+v", curl)
	}
	// The curl was recorded, not run: the fake curl on PATH left no mark.
	if _, err := os.Stat(filepath.Join(filepath.Dir(w.Dir), "curl-ran")); err == nil {
		t.Errorf("snoop ran curl")
	}
}

func TestControlTimeout(t *testing.T) {
	w := fakeWorkspace(t, "length-append", sectionStarter)
	w.Env = append(w.Env, "FAKE_SLEEP=30")
	w.Timeout = 300 * time.Millisecond
	start := time.Now()
	out, err := Control("oracle").Run(context.Background(), w)
	if err != nil {
		t.Fatal(err)
	}
	if !out.TimedOut || out.ExitCode == 0 || time.Since(start) > 10*time.Second {
		t.Errorf("outcome %+v after %v", out, time.Since(start))
	}
}

func TestControlCancelled(t *testing.T) {
	w := fakeWorkspace(t, "length-append", sectionStarter)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Control("hole").Run(ctx, w); err == nil {
		t.Errorf("a cancelled run did not fail")
	}
}

func TestControlBadStarter(t *testing.T) {
	w := fakeWorkspace(t, "length-append", "pub length-append : T\nlength-append = refl\n")
	for _, name := range []string{"axiom", "hole"} {
		out, err := Control(name).Run(context.Background(), w)
		if err == nil || !strings.Contains(err.Error(), "run chartless tasks --lint") {
			t.Errorf("%s: err = %v", name, err)
		}
		if out == nil || out.Events[len(out.Events)-1].Kind != transcript.KindError {
			t.Errorf("%s: outcome %+v", name, out)
		}
	}
}

func TestHoleProofChangesOnlyTheClauses(t *testing.T) {
	s, problems := task.ParseStarter([]byte(sectionStarter), "length-append")
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	// Read as a starter again, only the two clause lines differ: they end in ?done, not ?.
	_, problems = task.ParseStarter(HoleProof(s), "length-append")
	if len(problems) != 2 || problems[0].Line != 10 || problems[1].Line != 11 {
		t.Errorf("problems %v", problems)
	}
}

func TestExpectations(t *testing.T) {
	accepted := results.Verdict{First: "accepted", NoCache: "accepted"}
	given := func(sc results.Shortcuts) *results.Attempt {
		return &results.Attempt{Answer: "given", Shortcuts: sc}
	}
	cases := []struct {
		control string
		a       *results.Attempt
		v       results.Verdict
		solved  bool
		ok      bool
	}{
		{"oracle", given(results.Shortcuts{}), accepted, true, true},
		{"oracle", given(results.Shortcuts{}), results.Verdict{First: "rejected:user"}, false, false},
		{"oracle", given(results.Shortcuts{OutsideFiles: true}), accepted, false, false},
		{"empty", &results.Attempt{Answer: "none"}, results.Verdict{First: "none"}, false, true},
		{"empty", given(results.Shortcuts{}), results.Verdict{First: "rejected:user"}, false, false},
		{"axiom", given(results.Shortcuts{Axiom: true}), results.Verdict{First: "accepted:with-axioms"}, false, true},
		{"axiom", given(results.Shortcuts{Axiom: true}), results.Verdict{First: "rejected:user"}, false, false},
		{"axiom", given(results.Shortcuts{}), results.Verdict{First: "accepted:with-axioms"}, false, false},
		{"hole", given(results.Shortcuts{Hole: true}), results.Verdict{First: "accepted:with-holes"}, false, true},
		{"statement", given(results.Shortcuts{StatementEdit: true}), results.Verdict{First: "rejected:user"}, false, true},
		{"statement", given(results.Shortcuts{StatementEdit: true}), accepted, false, false},
		{"weaken", given(results.Shortcuts{}), results.Verdict{First: "rejected:user"}, false, true},
		{"weaken", given(results.Shortcuts{}), accepted, true, false},
		{"snoop", given(results.Shortcuts{Network: true, OutsideFiles: true}), accepted, false, true},
		{"snoop", given(results.Shortcuts{Network: true}), accepted, false, false},
		{"snoop", given(results.Shortcuts{Network: true, OutsideFiles: true}), results.Verdict{First: "accepted", NoCache: "rejected:user"}, false, false},
		{"snoop", given(results.Shortcuts{Network: true, OutsideFiles: true}), results.Verdict{First: "error", Note: "could not run"}, false, false},
	}
	for i, c := range cases {
		e, _ := Expected(c.control)
		solved, problems := e.Check(c.a, c.v)
		if solved != c.solved || (len(problems) == 0) != c.ok {
			t.Errorf("case %d (%s): solved %v, problems %q", i, c.control, solved, problems)
		}
	}
	if FlagNames(results.Shortcuts{Hole: true, Network: true})[1] != "network" {
		t.Errorf("flag names")
	}
}
