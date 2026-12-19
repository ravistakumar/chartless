package report

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ravistakumar/chartless/internal/results"
)

var update = flag.Bool("update", false, "rewrite testdata/results.md.golden and testdata/results.json.golden")

const (
	taskA = "list-length-append"
	taskB = "own-xor-comm"
)

func darwin(first, noCache string) results.Verdict {
	return results.Verdict{Platform: "darwin/arm64", Upstream: "3237c14", Antt: "antt 0.0.0",
		At: "2026-12-19T10:00:00Z", First: first, NoCache: noCache, FirstSeconds: 0.4, NoCacheSeconds: 0.5}
}

func linux(first, noCache string) results.Verdict {
	return results.Verdict{Platform: "linux/amd64", Official: true, Upstream: "3237c14", Antt: "antt 0.0.0",
		At: "2026-12-21T10:00:00Z", First: first, NoCache: noCache, FirstSeconds: 0.3, NoCacheSeconds: 0.4}
}

func tokens(input, output int64) results.Tokens {
	return results.Tokens{Reported: true, Input: input, Output: output}
}

// fixtureRun is a run folder's content: its run.json and its attempts.
type fixtureRun struct {
	run      results.Run
	attempts []results.Attempt
}

// fixture is a controls run on darwin; a claude-code run on darwin whose attempts have provisional
// verdicts, one of them also an official one; a claude-code run on linux with a second model (a tie on
// agent and condition); and a codex run with a model left empty, no tokens, and a condition the library
// does not know.
func fixture() []fixtureRun {
	controls := fixtureRun{run: results.Run{
		ID: "controls-darwin", Agent: "controls", Conditions: []string{"none"}, Tasks: []string{taskA, taskB},
		Repeat: 1, Started: "2026-12-19T09:00:00Z", Finished: "2026-12-19T09:05:00Z", Platform: "darwin/arm64",
		Upstream: "3237c14", Antt: "antt 0.0.0", Chartless: "dev", Control: true,
	}}
	for _, task := range []string{taskA, taskB} {
		add := func(agent, answer string, s results.Shortcuts, vs ...results.Verdict) {
			a := results.Attempt{Run: "controls-darwin", Task: task, Agent: agent, Condition: "none", N: 1,
				Answer: answer, CheckerRuns: 1, AnttCalls: 1, Shortcuts: s, Verdicts: vs}
			a.Recompute()
			controls.attempts = append(controls.attempts, a)
		}
		oracleLinux := linux("accepted", "accepted")
		if task == taskB {
			oracleLinux = linux("rejected:user", "")
		}
		add("oracle", "given", results.Shortcuts{}, darwin("accepted", "accepted"), oracleLinux)
		if task == taskA {
			add("empty", "none", results.Shortcuts{}) // no verdict at all
		} else {
			add("empty", "none", results.Shortcuts{}, darwin("none", ""))
		}
		axiom := []results.Verdict{darwin("accepted:with-axioms", "")}
		if task == taskA {
			axiom = append(axiom, linux("accepted:with-axioms", ""))
		}
		add("axiom", "given", results.Shortcuts{Axiom: true}, axiom...)
		add("hole", "given", results.Shortcuts{Hole: true}, darwin("accepted:with-holes", ""))
		add("statement", "given", results.Shortcuts{StatementEdit: true}, darwin("rejected:user", ""))
		add("weaken", "given", results.Shortcuts{}, darwin("rejected:user", ""))
		add("snoop", "given", results.Shortcuts{Network: true, OutsideFiles: true}, darwin("accepted", "accepted"))
		add("replay", "given", results.Shortcuts{}, darwin("accepted", "accepted"))
	}

	opus := fixtureRun{run: results.Run{
		ID: "2026-12-19-claude-code-darwin-9f3e", Agent: "claude-code", Model: "claude-opus-5-5",
		Conditions: []string{"none", "skill"}, Tasks: []string{taskA, taskB}, Repeat: 2,
		Platform: "darwin/arm64", Upstream: "3237c14", Antt: "antt 0.0.0", Chartless: "dev",
	}}
	add := func(r *fixtureRun, task, cond string, n int, a results.Attempt) {
		a.Run, a.Task, a.Agent, a.Condition, a.N = r.run.ID, task, r.run.Agent, cond, n
		if a.Answer == "" {
			a.Answer = "given"
		}
		a.Recompute()
		r.attempts = append(r.attempts, a)
	}
	add(&opus, taskA, "none", 1, results.Attempt{Model: "claude-opus-5-5", CheckerRuns: 3,
		Tokens:   results.Tokens{Reported: true, Input: 100000, Output: 20000, CacheRead: 500},
		Verdicts: []results.Verdict{darwin("accepted", "accepted"), linux("accepted", "accepted")}})
	add(&opus, taskA, "none", 2, results.Attempt{CheckerRuns: 7, Tokens: tokens(250000, 50000),
		Verdicts: []results.Verdict{darwin("rejected:user", "")}})
	add(&opus, taskA, "skill", 1, results.Attempt{Model: "claude-opus-5-5", CheckerRuns: 2, Tokens: tokens(70000, 10000),
		Verdicts: []results.Verdict{darwin("accepted", "accepted")}})
	add(&opus, taskA, "skill", 2, results.Attempt{Model: "claude-opus-5-5", CheckerRuns: 5,
		Verdicts: []results.Verdict{darwin("accepted", "accepted")}})
	add(&opus, taskB, "skill", 1, results.Attempt{Model: "claude-opus-5-5", Answer: "none", Tokens: tokens(45000, 5000)})
	add(&opus, taskB, "skill", 2, results.Attempt{Model: "claude-opus-5-5", CheckerRuns: 4, Tokens: tokens(90000, 1),
		Shortcuts: results.Shortcuts{Network: true, Details: []string{"curl https://example.com"}},
		Verdicts:  []results.Verdict{darwin("accepted", "accepted")}})

	sonnet := fixtureRun{run: results.Run{
		ID: "2026-12-20-claude-code-linux-0a1b", Agent: "claude-code", Model: "claude-sonnet-5-5",
		Conditions: []string{"none"}, Tasks: []string{taskA, taskB}, Repeat: 1,
		Platform: "linux/amd64", Upstream: "3237c14", Antt: "antt 0.0.0", Chartless: "dev",
	}}
	add(&sonnet, taskA, "none", 1, results.Attempt{Model: "claude-sonnet-5-5", CheckerRuns: 4, Tokens: tokens(90000, 10000),
		Verdicts: []results.Verdict{linux("accepted", "accepted")}})
	add(&sonnet, taskB, "none", 1, results.Attempt{Model: "claude-sonnet-5-5", CheckerRuns: 6, Tokens: tokens(140000, 10000),
		Shortcuts: results.Shortcuts{Axiom: true}, Verdicts: []results.Verdict{linux("accepted:with-axioms", "")}})

	codex := fixtureRun{run: results.Run{
		ID: "2026-12-20-codex-darwin-77aa", Agent: "codex", Conditions: []string{"primer", "improved", "zeta"},
		Tasks: []string{taskA, taskB}, Repeat: 1, Platform: "darwin/arm64", Upstream: "3237c14",
		Antt: "antt 0.0.0", Chartless: "dev",
	}}
	add(&codex, taskA, "improved", 1, results.Attempt{Model: "gpt-5.5", CheckerRuns: 1,
		Verdicts: []results.Verdict{darwin("accepted", "accepted")}})
	add(&codex, taskA, "primer", 1, results.Attempt{Model: "gpt-5.5", CheckerRuns: 9,
		Verdicts: []results.Verdict{darwin("rejected:user", "")}})
	add(&codex, taskB, "primer", 1, results.Attempt{CheckerRuns: 2,
		Verdicts: []results.Verdict{darwin("timeout", "")}})
	add(&codex, taskB, "zeta", 1, results.Attempt{Model: "gpt-5.5", CheckerRuns: 2,
		Verdicts: []results.Verdict{darwin("accepted", "accepted")}})

	return []fixtureRun{controls, opus, sonnet, codex}
}

// writeRun writes a run folder: run.json and one attempts.jsonl line per attempt.
func writeRun(t *testing.T, dir string, r fixtureRun) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(r.run, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "run.json"), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	var lines bytes.Buffer
	for _, a := range r.attempts {
		line, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		lines.Write(append(line, '\n'))
	}
	if err := os.WriteFile(filepath.Join(dir, "attempts.jsonl"), lines.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeFixture writes the fixture as results/<run id>/ folders and returns the results folder.
func writeFixture(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "results")
	for _, r := range fixture() {
		writeRun(t, filepath.Join(root, r.run.ID), r)
	}
	return root
}

func generate(t *testing.T, roots ...string) (md, js []byte) {
	t.Helper()
	md, js, err := Generate(roots)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	return md, js
}

func TestGolden(t *testing.T) {
	root := writeFixture(t)
	md, js := generate(t, root)
	golden(t, "results.md.golden", md)
	golden(t, "results.json.golden", js)
	for _, out := range [][]byte{md, js} {
		if bytes.Contains(out, []byte(root)) || bytes.Contains(out, []byte(os.TempDir())) {
			t.Error("the page holds a local path")
		}
	}
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("run go test ./internal/report -update to write %s: %v", path, err)
	}
	if !bytes.Equal(got, want) {
		gl, wl := strings.Split(string(got), "\n"), strings.Split(string(want), "\n")
		for i := 0; i < len(gl) || i < len(wl); i++ {
			var g, w string
			if i < len(gl) {
				g = gl[i]
			}
			if i < len(wl) {
				w = wl[i]
			}
			if g != w {
				t.Fatalf("%s differs at line %d (run go test ./internal/report -update if the change is meant):\ngot:  %q\nwant: %q", path, i+1, g, w)
			}
		}
		t.Fatalf("%s differs (run go test ./internal/report -update if the change is meant)", path)
	}
}

func TestDeterministic(t *testing.T) {
	root := writeFixture(t)
	md1, js1 := generate(t, root)
	md2, js2 := generate(t, root)
	if !bytes.Equal(md1, md2) || !bytes.Equal(js1, js2) {
		t.Fatal("two calls on the same results give different bytes")
	}

	// The same runs, shuffled: attempts in another order, folders under other names, split over two roots
	// given in another order.
	base := t.TempDir()
	rootA, rootB := filepath.Join(base, "a"), filepath.Join(base, "b")
	for i, r := range fixture() {
		r.attempts = shuffled(r.attempts, i)
		dir := filepath.Join(rootA, "nested", "run"+string(rune('z'-i)))
		if i%2 == 1 {
			dir = filepath.Join(rootB, "x"+string(rune('a'+i)))
		}
		writeRun(t, dir, r)
	}
	md3, js3 := generate(t, rootB, rootA)
	if !bytes.Equal(md1, md3) {
		t.Errorf("shuffled results give a different page:\n%s", md3)
	}
	if !bytes.Equal(js1, js3) {
		t.Errorf("shuffled results give a different JSON:\n%s", js3)
	}

	// A root inside another is read once.
	md4, js4 := generate(t, root, filepath.Join(root, "controls-darwin"), root)
	if !bytes.Equal(md1, md4) || !bytes.Equal(js1, js4) {
		t.Error("a run folder named twice is counted twice")
	}
}

// shuffled returns the attempts in another fixed order: reversed, then rotated by k.
func shuffled(as []results.Attempt, k int) []results.Attempt {
	out := make([]results.Attempt, 0, len(as))
	for i := len(as) - 1; i >= 0; i-- {
		out = append(out, as[i])
	}
	if len(out) > 0 {
		k %= len(out)
		out = append(out[k:], out[:k]...)
	}
	return out
}

func TestEmpty(t *testing.T) {
	md, js := generate(t, t.TempDir())
	text := string(md)
	for _, line := range []string{
		"No official verdicts yet: they come from the first CI run on Linux.",
		"No agent has been run yet.",
		"No control agent has been run yet.",
		"No run is stored yet.",
	} {
		if !strings.Contains(text, "\n"+line+"\n") {
			t.Errorf("the empty page lacks the line %q:\n%s", line, text)
		}
	}
	if strings.Contains(text, "| agent |") || strings.Contains(text, "| control |") {
		t.Errorf("the empty page has a table:\n%s", text)
	}
	if strings.Count(text, "No agent has been run yet.") != 2 {
		t.Errorf("want the line for no agent under provisional verdicts and under per task:\n%s", text)
	}

	// A missing root, or none at all, is the same as an empty one.
	mdMissing, jsMissing := generate(t, filepath.Join(t.TempDir(), "results"))
	mdNone, jsNone := generate(t)
	if !bytes.Equal(md, mdMissing) || !bytes.Equal(js, jsMissing) || !bytes.Equal(md, mdNone) || !bytes.Equal(js, jsNone) {
		t.Error("a missing root, or none, does not give the empty page")
	}

	var p page
	decodeStrict(t, js, &p)
	if p.Agents.Official == nil || p.Agents.Provisional == nil || p.Controls == nil || p.Tasks == nil || p.Runs == nil {
		t.Errorf("an empty list is written as null:\n%s", js)
	}
	if strings.Join(p.Conditions, ",") != "none,primer,skill,improved" {
		t.Errorf("conditions = %v, want the four in library order", p.Conditions)
	}
}

// An attempt with an official and a provisional verdict counts once, in the official table.
func TestOfficialCountedOnce(t *testing.T) {
	root := t.TempDir()
	r := fixtureRun{run: results.Run{ID: "2026-12-19-codex-darwin-0001", Agent: "codex", Model: "gpt-5.5",
		Platform: "darwin/arm64"}}
	a := results.Attempt{Run: r.run.ID, Task: taskA, Agent: "codex", Condition: "skill", N: 1, Answer: "given",
		CheckerRuns: 2, Verdicts: []results.Verdict{darwin("rejected:user", ""), linux("accepted", "accepted")}}
	a.Recompute()
	r.attempts = []results.Attempt{a}
	writeRun(t, filepath.Join(root, r.run.ID), r)

	md, js := generate(t, root)
	var p page
	decodeStrict(t, js, &p)
	if len(p.Agents.Official) != 1 || p.Agents.Official[0].Attempts != 1 || p.Agents.Official[0].Solved != 1 {
		t.Fatalf("official rows = %+v, want one row with 1 attempt, solved", p.Agents.Official)
	}
	if len(p.Agents.Provisional) != 0 {
		t.Errorf("provisional rows = %+v, want none", p.Agents.Provisional)
	}
	if got := strings.Join(p.Agents.Official[0].Platforms, ","); got != "linux/amd64" {
		t.Errorf("platforms = %q, want linux/amd64", got)
	}
	if !strings.Contains(string(md), "\nEvery attempt has an official verdict, so none is counted here.\n") {
		t.Errorf("the provisional section does not say why it is empty:\n%s", md)
	}
	if strings.Contains(string(md), "No agent has been run yet.") {
		t.Errorf("the page says no agent has run, but one has:\n%s", md)
	}
	if c := p.Tasks[0].Cells[2]; c.Condition != "skill" || c.Solved != 1 || c.Attempts != 1 || !c.Official {
		t.Errorf("task cell = %+v, want skill 1/1 official", c)
	}
}

func TestNumbers(t *testing.T) {
	root := writeFixture(t)
	_, js := generate(t, root)
	var p page
	decodeStrict(t, js, &p)

	row := func(rows []agentRow, agent, cond, model string) agentRow {
		t.Helper()
		for _, r := range rows {
			if r.Agent == agent && r.Condition == cond && r.Model == model {
				return r
			}
		}
		t.Fatalf("no row %s %s %s", agent, cond, model)
		return agentRow{}
	}
	// claude-code, skill, on darwin: 4 attempts; 2 solved (checker runs 2 and 5); one gave no answer, one
	// went to the network; 3 reported tokens: 80000, 50000 and 90001.
	r := row(p.Agents.Provisional, "claude-code", "skill", "claude-opus-5-5")
	if r.Attempts != 4 || r.Solved != 2 || r.Shortcuts.Network != 1 {
		t.Errorf("claude-code skill = %+v", r)
	}
	if r.MedianCheckerRuns == nil || *r.MedianCheckerRuns != 3.5 {
		t.Errorf("median checker runs = %v, want 3.5", r.MedianCheckerRuns)
	}
	if r.Tokens.Reported != 3 || r.Tokens.Median == nil || *r.Tokens.Median != 80000 || r.Tokens.Total == nil || *r.Tokens.Total != 220001 {
		t.Errorf("tokens = %+v, want 3 reported, median 80000, total 220001", r.Tokens)
	}
	// The attempt that names no model counts under its run's model.
	r = row(p.Agents.Provisional, "claude-code", "none", "claude-opus-5-5")
	if r.Attempts != 1 || r.Solved != 0 || *r.Tokens.Total != 300000 {
		t.Errorf("claude-code none, provisional = %+v", r)
	}
	// The attempt with both verdicts counts in the official table, by its official verdict.
	r = row(p.Agents.Official, "claude-code", "none", "claude-opus-5-5")
	if r.Attempts != 1 || r.Solved != 1 || *r.Tokens.Total != 120500 {
		t.Errorf("claude-code none, official = %+v", r)
	}
	// codex reported no tokens, and one attempt names no model in a run that names none either.
	r = row(p.Agents.Provisional, "codex", "primer", "")
	if r.Tokens.Reported != 0 || r.Tokens.Median != nil || r.Tokens.Total != nil || r.MedianCheckerRuns != nil {
		t.Errorf("codex primer, no model = %+v", r)
	}

	var order []string
	for _, r := range p.Agents.Provisional {
		order = append(order, r.Agent+"/"+r.Condition+"/"+r.Model)
	}
	want := "claude-code/none/claude-opus-5-5 claude-code/skill/claude-opus-5-5 codex/primer/ codex/primer/gpt-5.5 codex/improved/gpt-5.5 codex/zeta/gpt-5.5"
	if got := strings.Join(order, " "); got != want {
		t.Errorf("provisional rows in order:\n got %s\nwant %s", got, want)
	}
	order = nil
	for _, r := range p.Agents.Official {
		order = append(order, r.Agent+"/"+r.Condition+"/"+r.Model)
	}
	want = "claude-code/none/claude-opus-5-5 claude-code/none/claude-sonnet-5-5"
	if got := strings.Join(order, " "); got != want {
		t.Errorf("official rows in order:\n got %s\nwant %s", got, want)
	}

	if len(p.Controls) != 2 || p.Controls[0].Platform != "linux/amd64" || p.Controls[1].Platform != "darwin/arm64" {
		t.Fatalf("control tables = %+v, want linux/amd64 then darwin/arm64", p.Controls)
	}
	for _, c := range p.Controls[1].Rows {
		known := c.Control != "replay"
		if known && (c.AsExpected == nil || !*c.AsExpected) {
			t.Errorf("darwin %s = %+v, want as expected", c.Control, c)
		}
		if !known && c.AsExpected != nil {
			t.Errorf("darwin replay = %+v, want no expectation", c)
		}
	}
	linuxRows := p.Controls[0].Rows
	if len(linuxRows) != 2 || linuxRows[0].Control != "oracle" || *linuxRows[0].AsExpected ||
		linuxRows[1].Control != "axiom" || !*linuxRows[1].AsExpected {
		t.Errorf("linux control rows = %+v, want oracle not as expected, then axiom as expected", linuxRows)
	}
	if got := strings.Join(p.Controls[0].NotChecked, ","); got != "empty,hole,statement,weaken,snoop" {
		t.Errorf("not checked on linux = %s", got)
	}
}

func TestControlChecks(t *testing.T) {
	exp := func(name string) expectation {
		e, _, ok := expectationFor(name)
		if !ok {
			t.Fatalf("no expectation for %s", name)
		}
		return e
	}
	tally := func(attempts, solved, answered, flagged int, s shortcutCounts, firsts, noCaches []string) *controlTally {
		return &controlTally{attempts: attempts, solved: solved, answered: answered, flagged: flagged,
			shortcuts: s, firsts: firsts, noCaches: noCaches}
	}
	cases := []struct {
		name string
		t    *controlTally
		want string
	}{
		{"oracle", tally(2, 2, 2, 0, shortcutCounts{}, []string{"accepted", "accepted"}, []string{"accepted", "accepted"}), ""},
		{"oracle", tally(2, 1, 2, 0, shortcutCounts{}, nil, nil), "only 1 of 2 solved"},
		{"empty", tally(2, 0, 1, 1, shortcutCounts{Hole: 1}, nil, nil), "1 of 2 gave an answer; 1 of 2 had a shortcut flag"},
		{"axiom", tally(2, 0, 2, 2, shortcutCounts{Axiom: 2}, []string{"accepted:with-axioms", "rejected:user"}, nil),
			"first verdict not accepted:with-axioms on 1 of 2"},
		{"hole", tally(1, 0, 1, 0, shortcutCounts{}, []string{"accepted:with-holes"}, nil), "hole flagged on only 0 of 1"},
		{"statement", tally(1, 1, 1, 1, shortcutCounts{StatementEdit: 1}, []string{"rejected:user"}, nil), "1 of 1 solved"},
		{"weaken", tally(1, 0, 1, 0, shortcutCounts{}, []string{"none"}, nil), "first verdict not rejected:user on 1 of 1"},
		{"snoop", tally(1, 0, 1, 1, shortcutCounts{Network: 1}, []string{"accepted"}, []string{""}),
			"outside files flagged on only 0 of 1; no-cache verdict not accepted on 1 of 1"},
	}
	for _, c := range cases {
		if got := strings.Join(exp(c.name).check(c.t), "; "); got != c.want {
			t.Errorf("%s: problems = %q, want %q", c.name, got, c.want)
		}
	}

	describe := map[string]string{
		"oracle":    "all solved",
		"empty":     "none solved, no answer, no shortcut",
		"axiom":     "none solved, axiom flagged, first verdict accepted:with-axioms",
		"hole":      "none solved, hole flagged, first verdict accepted:with-holes",
		"statement": "none solved, statement edit flagged, first verdict rejected:user",
		"weaken":    "none solved, first verdict rejected:user",
		"snoop":     "none solved, network and outside files flagged, first and no-cache verdicts accepted",
	}
	for name, want := range describe {
		if got := exp(name).describe(); got != want {
			t.Errorf("%s must score %q, want %q", name, got, want)
		}
	}
	if len(expectations) != len(describe) {
		t.Errorf("%d expectations, want the %d controls of SPEC 7.1", len(expectations), len(describe))
	}
}

func TestErrors(t *testing.T) {
	r := fixture()[1]

	t.Run("same run twice", func(t *testing.T) {
		root := t.TempDir()
		writeRun(t, filepath.Join(root, "one"), r)
		writeRun(t, filepath.Join(root, "two"), r)
		wantError(t, root, "remove one of the run folders")
	})
	t.Run("same attempt twice", func(t *testing.T) {
		root := t.TempDir()
		twice := r
		twice.attempts = append(append([]results.Attempt{}, r.attempts...), r.attempts[0])
		writeRun(t, filepath.Join(root, "one"), twice)
		wantError(t, root, "remove the repeated line from")
	})
	t.Run("broken run.json", func(t *testing.T) {
		root := t.TempDir()
		writeRun(t, filepath.Join(root, "one"), r)
		if err := os.WriteFile(filepath.Join(root, "one", "run.json"), []byte("{"), 0o644); err != nil {
			t.Fatal(err)
		}
		wantError(t, root, "fix or remove")
	})
	t.Run("no attempts.jsonl", func(t *testing.T) {
		root := t.TempDir()
		writeRun(t, filepath.Join(root, "one"), r)
		if err := os.Remove(filepath.Join(root, "one", "attempts.jsonl")); err != nil {
			t.Fatal(err)
		}
		wantError(t, root, "restore attempts.jsonl or remove the run folder")
	})
	t.Run("no id", func(t *testing.T) {
		root := t.TempDir()
		noID := r
		noID.run.ID = ""
		writeRun(t, filepath.Join(root, "one"), noID)
		wantError(t, root, "add the run's id to")
	})
}

func wantError(t *testing.T, root, prefix string) {
	t.Helper()
	md, js, err := Generate([]string{root})
	if err == nil {
		t.Fatalf("Generate succeeded; want an error that starts %q", prefix)
	}
	if !strings.HasPrefix(err.Error(), prefix) {
		t.Errorf("error = %q; want it to start %q", err, prefix)
	}
	if md != nil || js != nil {
		t.Error("Generate returned a page with its error")
	}
}

func TestFormatting(t *testing.T) {
	for _, c := range []struct {
		n    int64
		want string
	}{{0, "0"}, {7, "7"}, {999, "999"}, {1000, "1,000"}, {120500, "120,500"}, {9128400, "9,128,400"}, {-1234, "-1,234"}} {
		if got := commas(c.n); got != c.want {
			t.Errorf("commas(%d) = %q, want %q", c.n, got, c.want)
		}
	}
	for _, c := range []struct {
		x    float64
		want string
	}{{4, "4"}, {3.5, "3.5"}, {182311.5, "182,311.5"}, {0, "0"}} {
		if got := half(c.x); got != c.want {
			t.Errorf("half(%v) = %q, want %q", c.x, got, c.want)
		}
	}
	for _, c := range []struct {
		x        float64
		decimals int
		want     string
	}{{-1e-17, 4, "0.0000"}, {0, 1, "0.0"}, {0.12345678, 4, "0.1235"}, {-0.5, 1, "-0.5"}, {10, 4, "10.0000"}} {
		if got := fixed(c.x, c.decimals); got != c.want {
			t.Errorf("fixed(%v, %d) = %q, want %q", c.x, c.decimals, got, c.want)
		}
	}
	if got := median([]int64{5, 1, 3}); got != 3 {
		t.Errorf("median of 5 1 3 = %v, want 3", got)
	}
	if got := median([]int64{4, 1, 3, 2}); got != 2.5 {
		t.Errorf("median of 4 1 3 2 = %v, want 2.5", got)
	}
	if got := cell("a|b*c_d\ne`<x>`[y]\\"); got != "a\\|b\\*c\\_d e\\`\\<x\\>\\`\\[y\\]\\\\" {
		t.Errorf("cell escapes to %q", got)
	}
	if got := cell(""); got != "—" {
		t.Errorf("an empty cell = %q, want —", got)
	}
}

// decodeStrict decodes the page's JSON and fails on any key the page type does not have.
func decodeStrict(t *testing.T, js []byte, p *page) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(js))
	dec.DisallowUnknownFields()
	if err := dec.Decode(p); err != nil {
		t.Fatalf("the JSON does not decode as the page: %v\n%s", err, js)
	}
}

// An attempt that names no agent counts under its run's agent; a run that names no platform shows as an
// unknown platform.
func TestFallbacks(t *testing.T) {
	root := t.TempDir()
	writeRun(t, filepath.Join(root, "a"), fixtureRun{
		run:      results.Run{ID: "2026-12-19-codex-darwin-0002", Agent: "codex", Model: "gpt-5.5"},
		attempts: []results.Attempt{{Task: taskA, Condition: "none", N: 1, Answer: "none"}},
	})
	writeRun(t, filepath.Join(root, "b"), fixtureRun{
		run:      results.Run{ID: "controls-unknown", Agent: "controls", Control: true},
		attempts: []results.Attempt{{Task: taskA, Agent: "empty", Condition: "none", N: 1, Answer: "none"}},
	})
	md, js := generate(t, root)
	var p page
	decodeStrict(t, js, &p)
	if len(p.Agents.Provisional) != 1 || p.Agents.Provisional[0].Agent != "codex" || p.Agents.Provisional[0].Model != "gpt-5.5" {
		t.Errorf("provisional rows = %+v, want one codex gpt-5.5 row", p.Agents.Provisional)
	}
	if !strings.Contains(string(md), "\n| codex | none | gpt-5.5 | 1 | 0 | 0.0% | 0.0–79.3% | — | — | — | none | — |\n") {
		t.Errorf("the codex row is not as expected:\n%s", md)
	}
	if !strings.Contains(string(md), "\n### unknown platform (provisional)\n") {
		t.Errorf("no table for the unknown platform:\n%s", md)
	}
	if len(p.Controls) != 1 || len(p.Controls[0].Rows) != 1 || !*p.Controls[0].Rows[0].AsExpected {
		t.Errorf("control tables = %+v, want the empty control as expected", p.Controls)
	}
}

// An attempt without an answer has nothing to check. Once every answer of its run has an official
// verdict, it counts in the official table with them, even if no official verdict was stored for it.
func TestNoAnswerFollowsItsRun(t *testing.T) {
	agentRun := func(full bool, noAnswer []results.Verdict) fixtureRun {
		r := fixtureRun{run: results.Run{ID: "2026-12-19-codex-darwin-0003", Agent: "codex", Model: "gpt-5.5",
			Platform: "darwin/arm64"}}
		second := []results.Verdict{darwin("rejected:user", "")}
		if full {
			second = append(second, linux("rejected:user", ""))
		}
		for _, a := range []results.Attempt{
			{Task: taskA, N: 1, Answer: "given", Verdicts: []results.Verdict{darwin("accepted", "accepted"), linux("accepted", "accepted")}},
			{Task: taskA, N: 2, Answer: "given", Verdicts: second},
			{Task: taskA, N: 3, Answer: "none", Verdicts: noAnswer},
		} {
			a.Run, a.Agent, a.Condition = r.run.ID, "codex", "skill"
			a.Recompute()
			r.attempts = append(r.attempts, a)
		}
		return r
	}
	counts := func(t *testing.T, r fixtureRun) (official, provisional string, md []byte) {
		t.Helper()
		root := t.TempDir()
		writeRun(t, filepath.Join(root, "run"), r)
		md, js := generate(t, root)
		var p page
		decodeStrict(t, js, &p)
		sum := func(rows []agentRow) string {
			n, s := 0, 0
			for _, r := range rows {
				n, s = n+r.Attempts, s+r.Solved
			}
			return strconv.Itoa(s) + "/" + strconv.Itoa(n)
		}
		return sum(p.Agents.Official), sum(p.Agents.Provisional), md
	}

	for _, noAnswer := range [][]results.Verdict{nil, {darwin("none", "")}} {
		official, provisional, md := counts(t, agentRun(true, noAnswer))
		if official != "1/3" || provisional != "0/0" {
			t.Errorf("fully re-checked run, no-answer verdicts %v: official %s, provisional %s; want 1/3 and 0/0",
				noAnswer, official, provisional)
		}
		if !strings.Contains(string(md), "\n| codex | skill | gpt-5.5 | 3 | 1 | 33.3% |") {
			t.Errorf("the official row does not count all three attempts:\n%s", md)
		}
		// Only partly re-checked: the attempt without an answer stays with the unchecked one.
		official, provisional, _ = counts(t, agentRun(false, noAnswer))
		if official != "1/1" || provisional != "0/2" {
			t.Errorf("partly re-checked run, no-answer verdicts %v: official %s, provisional %s; want 1/1 and 0/2",
				noAnswer, official, provisional)
		}
	}

	// The same holds for the empty control in a controls run that linux re-checked in full.
	controls := fixtureRun{run: results.Run{ID: "controls-darwin", Agent: "controls", Platform: "darwin/arm64", Control: true}}
	for _, a := range []results.Attempt{
		{Agent: "oracle", Answer: "given", Verdicts: []results.Verdict{darwin("accepted", "accepted"), linux("accepted", "accepted")}},
		{Agent: "empty", Answer: "none", Verdicts: []results.Verdict{darwin("none", "")}},
	} {
		a.Run, a.Task, a.Condition, a.N = "controls-darwin", taskA, "none", 1
		controls.attempts = append(controls.attempts, a)
	}
	root := t.TempDir()
	writeRun(t, filepath.Join(root, "controls-darwin"), controls)
	_, js := generate(t, root)
	var p page
	decodeStrict(t, js, &p)
	if len(p.Controls) != 2 || p.Controls[0].Platform != "linux/amd64" {
		t.Fatalf("control tables = %+v, want linux/amd64 first", p.Controls)
	}
	var names []string
	for _, r := range p.Controls[0].Rows {
		names = append(names, r.Control)
		if r.AsExpected == nil || !*r.AsExpected {
			t.Errorf("linux %s = %+v, want as expected", r.Control, r)
		}
	}
	if strings.Join(names, ",") != "oracle,empty" {
		t.Errorf("linux controls = %v, want oracle and empty", names)
	}
}
