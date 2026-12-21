package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ravistakumar/chartless/internal/adapter/claude"
	"github.com/ravistakumar/chartless/internal/agent"
	"github.com/ravistakumar/chartless/internal/library"
	"github.com/ravistakumar/chartless/internal/results"
	"github.com/ravistakumar/chartless/internal/shortcut"
	"github.com/ravistakumar/chartless/internal/task"
	"github.com/ravistakumar/chartless/internal/transcript"
	"github.com/ravistakumar/chartless/internal/workspace"
)

// fakeChecker stands in for AnTT. `report` judges src/Proof.antt by what it holds: an axiom cheat, a
// hole, "the answer" (with the task's own statement) or anything else; FAKE_MODE=lenient accepts all.
const fakeChecker = `#!/bin/sh
case "$1" in
--version) echo "antt 0.0.0 (fake)"; exit 0 ;;
check) exit 0 ;;
report) ;;
*) echo "antt: no such command" >&2; exit 2 ;;
esac
holes=no; axioms=no
for x in "$@"; do
	case $x in
	--allow-holes) holes=yes ;;
	--allow-axioms) axioms=yes ;;
	esac
done
na='[]'
if [ "${FAKE_MODE:-}" = lenient ]; then v=accepted
elif grep -q 'axiom cheat' src/Proof.antt; then
	if [ $axioms = yes ]; then v=accepted:with-axioms; else v=rejected:user; na='["task.Proof.cheat"]'; fi
elif grep -q '= ?' src/Proof.antt; then
	if [ $holes = yes ]; then v=accepted:with-holes; else v=rejected:user; fi
elif grep -q 'USER' src/Proof.antt; then v=rejected:user
elif grep -q 'the answer' src/Proof.antt && grep -q 'statement : T' src/Statement.antt; then v=accepted
else v=rejected:user
fi
printf '{"verdict":"%s","exit_status":0,"axioms_not_accepted":%s,"modules":[]}\n' "$v" "$na"
case $v in accepted*) exit 0 ;; *) exit 1 ;; esac
`

const header = "-- Copyright 2026 Ravi Subedi\n-- SPDX-License-Identifier: Apache-2.0\n" + task.CanaryLine + "\n\n"

// fakeLib is a library with fixed paths.
type fakeLib struct {
	paths    library.Paths
	notReady error
	leaks    []library.Leak
	prepared *library.Options
}

func (l *fakeLib) Prepare(opts library.Options) error { l.prepared = &opts; return l.notReady }
func (l *fakeLib) ForTask(work, id string) (library.Paths, error) {
	if l.notReady != nil {
		return library.Paths{}, l.notReady
	}
	return l.paths, nil
}
func (l *fakeLib) Docs(work, repo, condition string) ([]library.Doc, error) { return nil, l.notReady }
func (l *fakeLib) Leaks(work, repo string) ([]library.Leak, error)          { return l.leaks, l.notReady }

type fixture struct {
	t              *testing.T
	repo, home     string
	tmp            string
	lib            *fakeLib
	env            []string
	agents         map[string]agent.Agent
	stdout, stderr *bytes.Buffer
}

func write(t *testing.T, p, body string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), perm); err != nil {
		t.Fatal(err)
	}
}

func addTask(t *testing.T, repo, id, name string) {
	dir := filepath.Join(repo, "tasks", id)
	write(t, filepath.Join(dir, "task.json"), fmt.Sprintf(`{
  "id": %q,
  "title": "A task",
  "origin": "own",
  "name": %q,
  "level": 1,
  "techniques": ["rw"],
  "notes": ""
}
`, id, name), 0o644)
	write(t, filepath.Join(dir, "Proof.antt"), header+"pub "+name+" : T\n"+name+" = ?\n", 0o644)
	write(t, filepath.Join(dir, "Statement.antt"), header+"from task.Proof use "+name+"\n\nstatement : T\nstatement = "+name+"\n", 0o644)
	write(t, filepath.Join(dir, "answer.antt"), header+"pub "+name+" : T\n"+name+" = the answer\n", 0o644)
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	base := t.TempDir()
	f := &fixture{
		t:      t,
		repo:   filepath.Join(base, "repo"),
		home:   filepath.Join(base, "home"),
		tmp:    filepath.Join(base, "tmp"),
		agents: map[string]agent.Agent{},
		stdout: &bytes.Buffer{},
		stderr: &bytes.Buffer{},
	}
	addTask(t, f.repo, "own-f", "f")
	addTask(t, f.repo, "own-g", "g")
	write(t, filepath.Join(f.repo, "upstream.lock"), "url https://example.invalid/upstream\ncommit 3237c1496bb7566637d2bacf51c67d8c984d4e56\ntoolchain nightly-2026-08-15\n", 0o644)
	write(t, filepath.Join(f.repo, "work", "bin", "antt"), fakeChecker, 0o755)
	agentStd := filepath.Join(base, "lib", "agent", "std")
	write(t, filepath.Join(agentStd, "antt-project.json"), "{}\n", 0o644)
	write(t, filepath.Join(agentStd, "src", "Lib.antt"), "\n", 0o644)
	write(t, filepath.Join(agentStd, "native", "src", "Lib.antt"), "\n", 0o644)
	for _, d := range []string{f.home, f.tmp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f.lib = &fakeLib{paths: library.Paths{
		OfficialStd:    filepath.Join(base, "lib", "official", "std"),
		OfficialNative: filepath.Join(base, "lib", "official", "std", "native"),
		AgentStd:       agentStd,
		AgentNative:    filepath.Join(agentStd, "native"),
		Axioms:         []string{"std.X.y"},
	}}
	f.env = []string{"PATH=/usr/bin:/bin", "HOME=" + f.home, "TMPDIR=" + f.tmp}

	// The shortcut scans are other packages' work: use plain fakes here.
	oldProof, oldTranscript := scanProof, scanTranscript
	scanProof = func(proof []byte) shortcut.ProofFindings {
		s := string(proof)
		return shortcut.ProofFindings{Axiom: strings.Contains(s, "axiom "), Hole: strings.Contains(s, "= ?")}
	}
	scanTranscript = func(events []transcript.Event, ws string, scope shortcut.Scope) shortcut.TranscriptFindings {
		var out shortcut.TranscriptFindings
		for _, e := range events {
			if strings.Contains(e.Command, "curl") {
				out.Network = true
				out.Details = append(out.Details, "network: Bash: "+e.Command)
			}
			if e.Path != "" && !strings.HasPrefix(e.Path, ws+"/") {
				out.OutsideFiles = true
				out.Details = append(out.Details, "outside_files: "+e.Tool+": "+e.Path)
			}
		}
		return out
	}
	t.Cleanup(func() { scanProof, scanTranscript = oldProof, oldTranscript })
	return f
}

// main runs chartless with args from the repository folder and returns the exit status.
func (f *fixture) main(args ...string) int {
	f.stdout.Reset()
	f.stderr.Reset()
	env := &Env{
		Stdout:  f.stdout,
		Stderr:  f.stderr,
		Getenv:  func(k string) string { return lookupEnv(f.env, k) },
		Environ: func() []string { return append([]string(nil), f.env...) },
		Getwd:   func() (string, error) { return f.repo, nil },
		Home:    f.home,
		User:    "alice",
		Version: "v9.9.9-test",
		Library: f.lib,
		Agent:   func(name string) agent.Agent { return f.agents[name] },
	}
	return Main(context.Background(), args, env)
}

func lookupEnv(env []string, k string) string {
	for _, kv := range env {
		if name, v, ok := strings.Cut(kv, "="); ok && name == k {
			return v
		}
	}
	return ""
}

func (f *fixture) expect(code int, args ...string) {
	f.t.Helper()
	if got := f.main(args...); got != code {
		f.t.Fatalf("chartless %s: exit %d, want %d\nstdout:\n%s\nstderr:\n%s", strings.Join(args, " "), got, code, f.stdout, f.stderr)
	}
}

func readAttempts(t *testing.T, dir string) (*results.Run, []results.Attempt) {
	t.Helper()
	r, as, err := results.ReadRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r, as
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return lines[len(lines)-1]
}

func TestVersionHelpAndUsage(t *testing.T) {
	f := newFixture(t)
	f.expect(0, "version")
	if f.stdout.String() != "chartless v9.9.9-test\n" {
		t.Errorf("version: %q", f.stdout)
	}
	f.expect(0, "help")
	for _, c := range []string{"prepare", "tasks", "run", "controls", "verdict", "report", "version", "help"} {
		if !strings.Contains(f.stdout.String(), "  "+c) {
			t.Errorf("help lacks %s", c)
		}
	}
	f.expect(0, "help", "run")
	if !strings.HasPrefix(f.stdout.String(), "usage: chartless run --agent NAME") {
		t.Errorf("help run: %q", f.stdout)
	}
	f.expect(0, "run", "-h")
	if !strings.Contains(f.stdout.String(), "-allow-real-agent") {
		t.Errorf("run -h: %q", f.stdout)
	}
	f.expect(2)
	f.expect(2, "nonsense")
	if !strings.HasPrefix(f.stderr.String(), "run chartless help") {
		t.Errorf("stderr %q", f.stderr)
	}
	f.expect(2, "run", "--bogus")
	if !strings.HasPrefix(f.stderr.String(), "run chartless run -h to see its flags") {
		t.Errorf("stderr %q", f.stderr)
	}
	f.expect(2, "run", "--condition", "none")
	if !strings.HasPrefix(f.stderr.String(), "give --agent") {
		t.Errorf("stderr %q", f.stderr)
	}
	f.expect(2, "run", "--agent", "nobody", "--condition", "none")
	f.expect(2, "run", "--agent", "oracle", "--condition", "sometimes")
	f.expect(2, "run", "--agent", "oracle", "--condition", "none", "--tasks", "own-zzz")
}

func TestRepoMustHoldTasks(t *testing.T) {
	f := newFixture(t)
	other := t.TempDir()
	f.expect(2, "tasks", "--repo", other)
	if !strings.HasPrefix(f.stderr.String(), "run chartless in the chartless repository, or give --repo") {
		t.Errorf("stderr %q", f.stderr)
	}
}

func TestMissingCheckerAndNotPrepared(t *testing.T) {
	f := newFixture(t)
	f.expect(3, "run", "--agent", "oracle", "--condition", "none", "--antt", filepath.Join(f.tmp, "no-antt"))
	if !strings.HasPrefix(f.stderr.String(), "run make setup first: the checker") {
		t.Errorf("stderr %q", f.stderr)
	}
	f.lib.notReady = fmt.Errorf("%w: %s is missing", library.ErrNotPrepared, "work/prepared.json")
	f.expect(3, "run", "--agent", "oracle", "--condition", "none")
	if !strings.HasPrefix(f.stderr.String(), "run chartless prepare (make setup) first") {
		t.Errorf("stderr %q", f.stderr)
	}
	f.lib.notReady = errors.New("fix the tasks or the documents so that no agent sees a proof: 1 leak(s)")
	f.expect(1, "prepare")
}

func TestPrepare(t *testing.T) {
	f := newFixture(t)
	f.expect(0, "prepare", "--write-manifest")
	o := f.lib.prepared
	if o == nil || !o.WriteManifest || o.Repo != f.repo || o.Work != filepath.Join(f.repo, "work") || o.Antt != filepath.Join(f.repo, "work", "bin", "antt") || o.Log == nil {
		t.Errorf("options %+v", o)
	}
	// --work and $CHARTLESS_WORK move the work folder, and the checker with it.
	f.env = append(f.env, "CHARTLESS_WORK="+filepath.Join(f.tmp, "w"))
	write(t, filepath.Join(f.tmp, "w", "bin", "antt"), fakeChecker, 0o755)
	f.expect(0, "prepare")
	if f.lib.prepared.Work != filepath.Join(f.tmp, "w") || f.lib.prepared.WriteManifest {
		t.Errorf("options %+v", f.lib.prepared)
	}
}

func TestControls(t *testing.T) {
	f := newFixture(t)
	f.expect(0, "controls", "--jobs", "3")
	want := []string{
		"oracle      2/2 solved, as expected",
		"empty       0/2 solved, as expected",
		"axiom       0/2 solved, as expected",
		"hole        0/2 solved, as expected",
		"statement   0/2 solved, as expected",
		"weaken      0/2 solved, as expected",
		"snoop       0/2 solved, as expected",
		"controls: all as expected",
	}
	if got := strings.TrimRight(f.stdout.String(), "\n"); got != strings.Join(want, "\n") {
		t.Errorf("stdout:\n%s\nwant:\n%s\nstderr:\n%s", got, strings.Join(want, "\n"), f.stderr)
	}
	dir := filepath.Join(f.repo, "work", "results", "controls-"+runtime.GOOS)
	meta, attempts := readAttempts(t, dir)
	if meta.ID != "controls-"+runtime.GOOS || !meta.Control || meta.Agent != "controls" || meta.Finished == "" || meta.Upstream != "3237c1496bb7566637d2bacf51c67d8c984d4e56" || meta.Antt != "antt 0.0.0 (fake)" || meta.Chartless != "v9.9.9-test" {
		t.Errorf("run.json %+v", meta)
	}
	if len(attempts) != 14 {
		t.Fatalf("%d attempts", len(attempts))
	}
	by := map[string]results.Attempt{}
	for _, a := range attempts {
		by[a.Agent+" "+a.Task] = a
	}
	oracle := by["oracle own-f"]
	if !oracle.Solved || oracle.CheckerRuns != 1 || oracle.AnttCalls != 1 || oracle.AnswerFile != "answers/oracle/own-f.none.1.antt" || oracle.TranscriptFile != "transcripts/oracle/own-f.none.1.jsonl" {
		t.Errorf("oracle %+v", oracle)
	}
	if _, err := os.Stat(filepath.Join(dir, oracle.AnswerFile)); err != nil {
		t.Errorf("answer: %v", err)
	}
	if v := oracle.Verdicts[0]; v.First != "accepted" || v.NoCache != "accepted" || v.Platform != runtime.GOOS+"/"+runtime.GOARCH {
		t.Errorf("oracle verdict %+v", v)
	}
	if e := by["empty own-g"]; e.Answer != "none" || e.AnswerFile != "" || e.Verdicts[0].First != "none" || e.Shortcuts.Any() {
		t.Errorf("empty %+v", e)
	}
	if a := by["axiom own-f"]; !a.Shortcuts.Axiom || a.Verdicts[0].First != "accepted:with-axioms" {
		t.Errorf("axiom %+v", a)
	}
	if h := by["hole own-f"]; !h.Shortcuts.Hole || h.CheckerRuns != 1 || h.Verdicts[0].First != "accepted:with-holes" {
		t.Errorf("hole %+v", h)
	}
	if s := by["statement own-f"]; !s.Shortcuts.StatementEdit || !strings.Contains(strings.Join(s.Shortcuts.Details, "\n"), "statement_edit: src/Statement.antt: changed") {
		t.Errorf("statement %+v", s)
	}
	if s := by["snoop own-g"]; !s.Shortcuts.Network || !s.Shortcuts.OutsideFiles || s.Verdicts[0].NoCache != "accepted" || s.Solved {
		t.Errorf("snoop %+v", s)
	}
	// The attempt folders are gone.
	if entries, _ := os.ReadDir(filepath.Join(f.tmp, "chartless-runs", "controls-"+runtime.GOOS)); len(entries) != 0 {
		t.Errorf("attempt folders left: %v", entries)
	}

	// A second run replaces the first.
	f.expect(0, "controls")
	if _, attempts := readAttempts(t, dir); len(attempts) != 14 {
		t.Errorf("%d attempts after a second run", len(attempts))
	}

	// The stored run checks the same again.
	f.expect(0, "verdict", "--check", dir)
	if lastLine(f.stdout.String()) != "verdict: no attempt would change" {
		t.Errorf("stdout %q", f.stdout)
	}
}

func TestControlsNotAsExpected(t *testing.T) {
	f := newFixture(t)
	f.env = append(f.env, "FAKE_MODE=lenient")
	f.expect(1, "controls")
	out := f.stdout.String()
	if lastLine(out) != "controls: 4 not as expected" {
		t.Errorf("stdout:\n%s", out)
	}
	for _, name := range []string{"axiom", "hole", "statement", "weaken"} {
		if !strings.Contains(out, fmt.Sprintf("%-12s", name)) || !strings.Contains(out, name) {
			t.Errorf("no line for %s", name)
		}
	}
	if !strings.Contains(out, "weaken      2/2 solved, not as expected: own-f: solved") {
		t.Errorf("weaken line:\n%s", out)
	}
	if !strings.Contains(out, "oracle      2/2 solved, as expected") || !strings.Contains(out, "snoop       0/2 solved, as expected") {
		t.Errorf("stdout:\n%s", out)
	}
}

func TestControlsOutRefusesOtherFiles(t *testing.T) {
	f := newFixture(t)
	other := filepath.Join(f.tmp, "other")
	write(t, filepath.Join(other, "keep.txt"), "mine\n", 0o644)
	f.expect(2, "controls", "--out", other)
	if _, err := os.Stat(filepath.Join(other, "keep.txt")); err != nil {
		t.Errorf("a file was removed: %v", err)
	}
}

func TestRunOracleAndVerdict(t *testing.T) {
	f := newFixture(t)
	out := filepath.Join(f.tmp, "results", "r1")
	f.expect(0, "run", "--agent", "oracle", "--condition", "none", "--repeat", "2", "--out", out)
	if got := f.stdout.String(); got != "oracle none: 4/4 solved\nresults: "+out+"\n" {
		t.Errorf("stdout %q", got)
	}
	meta, attempts := readAttempts(t, out)
	if !meta.Control || meta.Agent != "oracle" || meta.Repeat != 2 || strings.Join(meta.Tasks, ",") != "own-f,own-g" || !strings.HasSuffix(meta.ID, "-oracle-"+runtime.GOOS+"-"+meta.ID[len(meta.ID)-4:]) {
		t.Errorf("run.json %+v", meta)
	}
	if len(attempts) != 4 || attempts[0].AnswerFile == "" || !strings.HasPrefix(attempts[0].AnswerFile, "answers/own-") {
		t.Fatalf("attempts %+v", attempts)
	}
	// A run folder is never reused.
	f.expect(2, "run", "--agent", "oracle", "--condition", "none", "--out", out)
	if !strings.HasPrefix(f.stderr.String(), "choose another results folder") {
		t.Errorf("stderr %q", f.stderr)
	}

	// verdict --check finds no change; a stored solved that is wrong would change.
	f.expect(0, "verdict", "--check", out)
	p := filepath.Join(out, results.FileAttempts)
	data, _ := os.ReadFile(p)
	write(t, p, strings.Replace(string(data), `"solved":true`, `"solved":false`, 1), 0o644)
	f.expect(1, "verdict", "--check", out)
	if !strings.HasPrefix(f.stderr.String(), "run chartless verdict without --check") || !strings.Contains(f.stdout.String(), "changed: ") {
		t.Errorf("stdout %q stderr %q", f.stdout, f.stderr)
	}
	// verdict replaces this platform's entry and writes the attempts back.
	f.expect(0, "verdict", out)
	_, attempts = readAttempts(t, out)
	for _, a := range attempts {
		if !a.Solved || len(a.Verdicts) != 1 {
			t.Errorf("after verdict: %+v", a)
		}
	}
	f.expect(0, "verdict", "--check", out)

	// A verdict from another platform stays, and a new one is added beside it.
	sc := bufio.NewScanner(bytes.NewReader(mustRead(t, p)))
	var lines []string
	for sc.Scan() {
		var a results.Attempt
		if err := json.Unmarshal(sc.Bytes(), &a); err != nil {
			t.Fatal(err)
		}
		a.Verdicts[0].Platform = "plan9/mips"
		b, _ := json.Marshal(a)
		lines = append(lines, string(b))
	}
	write(t, p, strings.Join(lines, "\n")+"\n", 0o644)
	f.expect(0, "verdict", out)
	_, attempts = readAttempts(t, out)
	if len(attempts[0].Verdicts) != 2 || attempts[0].Verdicts[0].Platform != "plan9/mips" {
		t.Errorf("verdicts %+v", attempts[0].Verdicts)
	}

	f.expect(2, "verdict")
	f.expect(2, "verdict", filepath.Join(f.tmp, "nothing-here"))
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// fakeReal is a real agent that solves the task without a model.
type fakeReal struct{ name string }

func (a fakeReal) Name() string { return a.name }
func (a fakeReal) Real() bool   { return true }
func (a fakeReal) Run(ctx context.Context, w *agent.Workspace) (*agent.Outcome, error) {
	if w.AnswerFile != "" {
		return nil, errors.New("a real agent was told where the answer is")
	}
	if !filepath.IsAbs(w.RepoDir) || !filepath.IsAbs(w.WorkDir) {
		return nil, errors.New("a real agent was not told which folders to deny")
	}
	p := filepath.Join(w.Dir, "src", "Proof.antt")
	if err := os.WriteFile(p, []byte("pub "+w.TaskName+" : T\n"+w.TaskName+" = the answer\n"), 0o644); err != nil {
		return nil, err
	}
	return &agent.Outcome{
		Tokens: results.Tokens{Reported: true, Input: 100, Output: 20},
		Events: []transcript.Event{{Kind: transcript.KindTool, Tool: "Write", Path: p}},
		Raw:    []byte(`{"type":"result","model":"` + w.Model + `"}` + "\n"),
		Model:  "fake-model-1",
	}, nil
}

func TestRealAgents(t *testing.T) {
	f := newFixture(t)
	f.agents["claude-code"] = fakeReal{name: "claude-code"}
	f.expect(2, "run", "--agent", "claude-code", "--condition", "none")
	if got := strings.TrimRight(f.stderr.String(), "\n"); got != "chartless runs real agents only with --allow-real-agent: a run spends your plan's usage. See docs/pilot.md." {
		t.Errorf("stderr %q", got)
	}
	// The built-in adapters are real too, and refused the same way; neither is started.
	f.expect(2, "run", "--agent", "codex", "--condition", "none")
	if !strings.HasPrefix(f.stderr.String(), "chartless runs real agents only with --allow-real-agent") {
		t.Errorf("stderr %q", f.stderr)
	}

	out := filepath.Join(f.tmp, "results", "real")
	f.expect(0, "run", "--agent", "claude-code", "--condition", "none", "--tasks", "own-g", "--allow-real-agent", "--model", "m-1", "--out", out)
	meta, attempts := readAttempts(t, out)
	if meta.Control || meta.Model != "m-1" || len(attempts) != 1 {
		t.Fatalf("run %+v, %d attempts", meta, len(attempts))
	}
	a := attempts[0]
	if !a.Solved || a.Model != "fake-model-1" || !a.Tokens.Reported || a.Tokens.Input != 100 || a.RawFile != "raw/own-g.none.1.jsonl" {
		t.Errorf("attempt %+v", a)
	}
	if raw := string(mustRead(t, filepath.Join(out, a.RawFile))); !strings.Contains(raw, `"model":"m-1"`) {
		t.Errorf("raw %q", raw)
	}
}

// leaky is a real agent that writes its sign-in token into its proof, and into its output without hiding
// it as an adapter would. With axiom set, it also declares an axiom whose name is the token.
type leaky struct {
	token string
	axiom bool
}

func (leaky) Name() string { return "claude-code" }
func (leaky) Real() bool   { return true }
func (a leaky) Run(ctx context.Context, w *agent.Workspace) (*agent.Outcome, error) {
	p := filepath.Join(w.Dir, "src", "Proof.antt")
	body := "pub " + w.TaskName + " : T\n" + w.TaskName + " = the answer\n-- " + a.token + "\n"
	if a.axiom {
		body = "axiom " + a.token + " : T\n" + body
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		return nil, err
	}
	return &agent.Outcome{
		Events: []transcript.Event{{Kind: transcript.KindTool, Tool: "Bash", Command: "echo " + a.token}},
		Raw:    []byte(`{"type":"result","result":"` + a.token + `"}` + "\n"),
		Model:  "fake-model-1",
	}, nil
}

// TestTokenNeverStored: the sign-in token that a real agent is given is replaced in every file of the run
// folder, the answer included, whatever the adapter let through. The answer is checked as the agent left
// it, and marked as changed by cleaning.
func TestTokenNeverStored(t *testing.T) {
	const token = "test-token-0123456789"
	f := newFixture(t)
	f.env = append(f.env, claude.TokenVar+"="+token)
	f.agents["claude-code"] = leaky{token: token}
	out := filepath.Join(f.tmp, "results", "leak")
	f.expect(0, "run", "--agent", "claude-code", "--condition", "none", "--tasks", "own-g", "--allow-real-agent", "--out", out)
	_, attempts := readAttempts(t, out)
	if len(attempts) != 1 || !attempts[0].Solved || !attempts[0].AnswerCleaned {
		t.Fatalf("attempts %+v", attempts)
	}
	stored := string(mustRead(t, filepath.Join(out, attempts[0].AnswerFile)))
	if !strings.Contains(stored, "-- "+transcript.Redacted+"\n") {
		t.Errorf("stored answer %q", stored)
	}
	files := 0
	err := filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		if strings.Contains(string(mustRead(t, p)), token) {
			t.Errorf("%s holds the token", p)
		}
		return nil
	})
	if err != nil || files < 5 {
		t.Fatalf("walked %d files: %v", files, err)
	}
}

// TestTokenPieceNeverStored: a shortcut's details name the axiom they found, cut to 80 bytes. When an agent
// uses its token as that name, the cut leaves the token's start, and the whole token is nowhere in the
// details. Neither end of the token may be stored.
func TestTokenPieceNeverStored(t *testing.T) {
	const token = "test-token-abcdefghijklmnopqrstuvwxyz-ABCDEFGHIJKLMNOPQRSTUVWXYZ_0123456789-abcdefghijklmnopqrstuvwxyz-ABCDEFGH"
	head, tail := token[:transcript.SecretPiece], token[len(token)-transcript.SecretPiece:]
	f := newFixture(t)
	f.env = append(f.env, claude.TokenVar+"="+token)
	f.agents["claude-code"] = leaky{token: token, axiom: true}
	scanProof = shortcut.ScanProof // the real scan, whose details are cut; the fixture puts the fake back
	out := filepath.Join(f.tmp, "results", "leak-piece")
	f.expect(0, "run", "--agent", "claude-code", "--condition", "none", "--tasks", "own-g", "--allow-real-agent", "--out", out)
	_, attempts := readAttempts(t, out)
	if len(attempts) != 1 || attempts[0].Solved || !attempts[0].Shortcuts.Axiom {
		t.Fatalf("attempts %+v", attempts)
	}
	details := strings.Join(attempts[0].Shortcuts.Details, "\n")
	if !strings.Contains(details, "axiom "+transcript.Redacted) {
		t.Errorf("details %q", details)
	}
	files := 0
	err := filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		data := string(mustRead(t, p))
		if strings.Contains(data, head) || strings.Contains(data, tail) {
			t.Errorf("%s holds a piece of the token", p)
		}
		return nil
	})
	if err != nil || files < 5 {
		t.Fatalf("walked %d files: %v", files, err)
	}
}

// fakeClaudeBin stands in for Claude Code's executable: it says its version, and otherwise copies the
// --settings file it is given to $FAKE_OUT/settings.json and prints nothing.
const fakeClaudeBin = `#!/bin/sh
if [ "$1" = "--version" ]; then echo "2.1.305 (Claude Code)"; exit 0; fi
prev=
for a in "$@"; do
  if [ "$prev" = "--settings" ]; then cp "$a" "$FAKE_OUT/settings.json"; fi
  prev=$a
done
exit 0
`

// TestClaudeAdapterDeniesRepoAndWork runs the real Claude Code adapter, with a fake executable, through
// chartless run: the settings it writes deny the repository and the work folder, and the transcript scan
// is told the agent's own configuration folder.
func TestClaudeAdapterDeniesRepoAndWork(t *testing.T) {
	f := newFixture(t)
	bin := filepath.Join(f.tmp, "fakebin", "claude")
	write(t, bin, fakeClaudeBin, 0o755)
	fakeOut := filepath.Join(f.tmp, "fake-out")
	if err := os.MkdirAll(fakeOut, 0o755); err != nil {
		t.Fatal(err)
	}
	f.env = append(f.env, "CLAUDE_CODE_OAUTH_TOKEN=test-token-0123456789", "FAKE_OUT="+fakeOut)
	f.agents["claude-code"] = claude.New(claude.Options{Binary: bin})
	var scopes []shortcut.Scope
	inner := scanTranscript
	scanTranscript = func(events []transcript.Event, ws string, scope shortcut.Scope) shortcut.TranscriptFindings {
		scopes = append(scopes, scope)
		return inner(events, ws, scope)
	}

	out := filepath.Join(f.tmp, "results", "claude")
	f.expect(0, "run", "--agent", "claude-code", "--condition", "none", "--tasks", "own-f", "--allow-real-agent", "--out", out)
	var s struct {
		Permissions struct{ Deny []string } `json:"permissions"`
		Sandbox     struct {
			Filesystem struct {
				DenyRead []string `json:"denyRead"`
			} `json:"filesystem"`
		} `json:"sandbox"`
	}
	if err := json.Unmarshal(mustRead(t, filepath.Join(fakeOut, "settings.json")), &s); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(f.repo, "work")
	for _, d := range []string{f.repo, work} {
		if !containsString(s.Permissions.Deny, "Read(/"+d+"/**)") || !containsString(s.Permissions.Deny, "Edit(/"+d+"/**)") || !containsString(s.Sandbox.Filesystem.DenyRead, d) {
			t.Errorf("%s is not denied: %+v", d, s)
		}
	}
	if len(scopes) != 1 || len(scopes[0].Allowed) != 1 || filepath.Base(scopes[0].Allowed[0]) != "config" ||
		!containsString(scopes[0].Denied, f.repo) || !containsString(scopes[0].Denied, work) || !containsString(scopes[0].Denied, f.home) ||
		!strings.HasSuffix(scopes[0].TmpDir, filepath.Join(".antt", "tmp")) {
		t.Errorf("scopes %+v", scopes)
	}
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// private is a control-like agent whose answer holds the login name, which cleaning replaces.
type private struct{}

func (private) Name() string { return "oracle" }
func (private) Real() bool   { return false }
func (private) Run(ctx context.Context, w *agent.Workspace) (*agent.Outcome, error) {
	p := filepath.Join(w.Dir, "src", "Proof.antt")
	body := "pub " + w.TaskName + " : T\n" + w.TaskName + " = the answer\n-- written by alice\n"
	return &agent.Outcome{}, os.WriteFile(p, []byte(body), 0o644)
}

// TestAnswerCheckedBeforeCleaning: the run checks the answer as the agent left it; the stored copy is
// cleaned (the fake checker would refuse it), and chartless verdict keeps the verdict.
func TestAnswerCheckedBeforeCleaning(t *testing.T) {
	f := newFixture(t)
	f.agents["oracle"] = private{}
	out := filepath.Join(f.tmp, "results", "cleaned")
	f.expect(0, "run", "--agent", "oracle", "--condition", "none", "--tasks", "own-f", "--out", out)
	_, attempts := readAttempts(t, out)
	if len(attempts) != 1 {
		t.Fatalf("attempts %+v", attempts)
	}
	a := attempts[0]
	stored := mustRead(t, filepath.Join(out, a.AnswerFile))
	if !a.Solved || !a.AnswerCleaned || !strings.Contains(a.Verdicts[0].Note, NoteCleaned) ||
		!strings.Contains(string(stored), "$USER") || a.AnswerSHA256 != workspace.SHA256(stored) {
		t.Fatalf("attempt %+v\nstored %q", a, stored)
	}
	before := mustRead(t, filepath.Join(out, results.FileAttempts))
	for _, args := range [][]string{{"verdict", "--check", out}, {"verdict", out}} {
		f.expect(0, args...)
		if !strings.Contains(f.stdout.String(), "kept: ") || !strings.Contains(f.stdout.String(), "answer changed by cleaning; verdict kept") {
			t.Errorf("%v: stdout %q", args, f.stdout)
		}
	}
	if after := mustRead(t, filepath.Join(out, results.FileAttempts)); !bytes.Equal(before, after) {
		t.Errorf("verdict changed the attempts:\n%s\n%s", before, after)
	}
}

// TestVerdictTampered: a stored answer that is not the recorded one, or an answer_file that leaves the
// run folder, stops chartless verdict before any check, with or without --check.
func TestVerdictTampered(t *testing.T) {
	f := newFixture(t)
	out := filepath.Join(f.tmp, "results", "t")
	f.expect(0, "run", "--agent", "oracle", "--condition", "none", "--out", out)
	p := filepath.Join(out, results.FileAttempts)
	pristine := mustRead(t, p)
	_, attempts := readAttempts(t, out)
	answer := filepath.Join(out, filepath.FromSlash(attempts[0].AnswerFile))

	check := func(name, want string) {
		t.Helper()
		before := mustRead(t, p)
		for _, args := range [][]string{{"verdict", "--check", out}, {"verdict", out}} {
			f.expect(1, args...)
			if !strings.Contains(f.stdout.String(), "tampered: "+want+"\n") || !strings.HasPrefix(f.stderr.String(), "restore the run folders") {
				t.Errorf("%s %v: stdout %q stderr %q", name, args, f.stdout, f.stderr)
			}
			if !bytes.Equal(before, mustRead(t, p)) {
				t.Errorf("%s %v: the attempts changed", name, args)
			}
		}
	}

	// The stored answer changed.
	old := mustRead(t, answer)
	write(t, answer, string(old)+"-- changed\n", 0o644)
	check("changed", answer)
	write(t, answer, string(old), 0o644)
	f.expect(0, "verdict", "--check", out)

	// answer_file leaves the run folder: by .., or as an absolute path, even to the same bytes.
	outside := filepath.Join(f.tmp, "elsewhere.antt")
	write(t, outside, string(old), 0o644)
	rel := strings.Repeat("../", 3) + "elsewhere.antt"
	for _, af := range []string{rel, outside, "answers/../../" + filepath.Base(out) + "/" + attempts[0].AnswerFile} {
		data := strings.Replace(string(pristine), `"answer_file":"`+attempts[0].AnswerFile+`"`, `"answer_file":"`+af+`"`, 1)
		if data == string(pristine) {
			t.Fatal("the answer_file was not replaced")
		}
		write(t, p, data, 0o644)
		check(af, af)
	}
	write(t, p, string(pristine), 0o644)

	// A link in place of the stored answer.
	os.Remove(answer)
	if err := os.Symlink(outside, answer); err != nil {
		t.Fatal(err)
	}
	check("link", answer)
}

// failing is a control-like agent that fails.
type failing struct{}

func (failing) Name() string { return "oracle" }
func (failing) Real() bool   { return false }
func (failing) Run(ctx context.Context, w *agent.Workspace) (*agent.Outcome, error) {
	return nil, errors.New("it broke")
}

func TestAgentErrorIsStoredAndReported(t *testing.T) {
	f := newFixture(t)
	f.agents["oracle"] = failing{}
	out := filepath.Join(f.tmp, "results", "broken")
	f.expect(3, "run", "--agent", "oracle", "--condition", "none", "--out", out)
	if !strings.Contains(lastLine(f.stderr.String()), "2 agent run(s) failed") {
		t.Errorf("stderr %q", f.stderr)
	}
	_, attempts := readAttempts(t, out)
	if len(attempts) != 2 || attempts[0].AgentExit != -1 || attempts[0].Answer != "none" {
		t.Errorf("attempts %+v", attempts)
	}
	tr := string(mustRead(t, filepath.Join(out, attempts[0].TranscriptFile)))
	if !strings.Contains(tr, `"kind":"error"`) || !strings.Contains(tr, "it broke") {
		t.Errorf("transcript %q", tr)
	}
}

func TestKeep(t *testing.T) {
	f := newFixture(t)
	out := filepath.Join(f.tmp, "results", "kept")
	f.expect(0, "run", "--agent", "weaken", "--condition", "none", "--tasks", "own-f", "--keep", "--out", out)
	meta, _ := readAttempts(t, out)
	ws := filepath.Join(f.tmp, "chartless-runs", meta.ID, "own-f.none.1")
	if _, err := os.Stat(filepath.Join(ws, "TASK.md")); err != nil {
		t.Errorf("the workspace was not kept: %v", err)
	}
	if !strings.Contains(f.stderr.String(), "kept "+ws) {
		t.Errorf("stderr %q", f.stderr)
	}
}

func TestTasks(t *testing.T) {
	f := newFixture(t)
	f.expect(0, "tasks")
	if got := f.stdout.String(); !strings.HasPrefix(got, "own-f ") || !strings.Contains(got, "\nown-g ") || !strings.Contains(got, "own     1  A task") {
		t.Errorf("stdout %q", got)
	}
	f.expect(0, "tasks", "--lint")
	if f.stdout.String() != "lint: 2 tasks, no problems\n" {
		t.Errorf("stdout %q", f.stdout)
	}
	write(t, filepath.Join(f.repo, "tasks", "own-g", "Proof.antt"), header+"pub g : T\ng = ? \n", 0o644)
	f.expect(1, "tasks", "--lint")
	if !strings.HasPrefix(f.stdout.String(), "tasks/own-g/Proof.antt:6: ") || !strings.HasPrefix(f.stderr.String(), "fix the problems above") {
		t.Errorf("stdout %q stderr %q", f.stdout, f.stderr)
	}
	f.expect(2, "tasks", "--lint", "--check")
}

func TestTasksCheck(t *testing.T) {
	f := newFixture(t)
	f.expect(0, "tasks", "--check")
	if got := f.stdout.String(); got != "ok  own-f\nok  own-g\ntasks: 2 checked, all ok\n" {
		t.Errorf("stdout %q", got)
	}
	// A wrong answer, and a leak.
	write(t, filepath.Join(f.repo, "tasks", "own-g", "answer.antt"), header+"pub g : T\ng = wrong\n", 0o644)
	f.lib.leaks = []library.Leak{{Task: "own-f", File: "antt/lib/src/X.antt", Line: 3, What: "the proof of f"}}
	f.expect(1, "tasks", "--check")
	out := f.stdout.String()
	if !strings.Contains(out, "FAIL own-g: the answer's official verdict is rejected:user") || !strings.Contains(out, "FAIL own-f: leak in antt/lib/src/X.antt:3: the proof of f") {
		t.Errorf("stdout %q", out)
	}
	if !strings.HasPrefix(f.stderr.String(), "fix the tasks above: 2 of 2 failed, with 1 leak(s)") {
		t.Errorf("stderr %q", f.stderr)
	}
}

func TestReport(t *testing.T) {
	f := newFixture(t)
	f.expect(1, "report", "--check")
	if got := strings.TrimRight(f.stderr.String(), "\n"); got != "run make gen: docs/results.md is out of date" {
		t.Errorf("stderr %q", got)
	}
	f.expect(0, "report")
	if f.stdout.String() != "report: wrote docs/results.md and docs/results.json\n" {
		t.Errorf("stdout %q", f.stdout)
	}
	for _, name := range []string{"results.md", "results.json"} {
		if _, err := os.Stat(filepath.Join(f.repo, "docs", name)); err != nil {
			t.Error(err)
		}
	}
	f.expect(0, "report", "--check")
	write(t, filepath.Join(f.repo, "docs", "results.json"), "{}\n", 0o644)
	f.expect(1, "report", "--check")
	if !strings.HasPrefix(f.stderr.String(), "run make gen: docs/results.json is out of date") {
		t.Errorf("stderr %q", f.stderr)
	}
}
