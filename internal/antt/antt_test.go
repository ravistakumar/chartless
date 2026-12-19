package antt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A report as `antt report` prints it, cut down to a few modules, with neutral paths.
const sampleReport = `{
 "antt": {"kernel_build": "src-x.unidentified-1-2", "version": "0.0.0"},
 "arena": {"nodes": {"entries": 1, "room": 2}},
 "axioms": ["task.Proof.cheat", "task.Proof.other"],
 "axioms_not_accepted": ["task.Proof.cheat"],
 "axioms_reached": ["task.Proof.other", "task.Proof.cheat"],
 "cache_write_failure": null,
 "exit_status": 1,
 "libraries": [{"name": "task", "sums": {"dependencies": {"loaded": 0}}}],
 "modules": [
  {"name": "task", "library": "task", "file": "/w/src/Lib.antt", "verdict": "accepted",
   "counts": {"admitted": 0, "axioms": 0, "rejected": 0, "with_holes": 0, "undetermined": 0},
   "leads_to": [], "steps": {"kernel": 0}},
  {"name": "task.Proof", "library": "task", "file": "/w/src/Proof.antt", "verdict": "rejected:user",
   "counts": {"admitted": 1, "axioms": 2, "rejected": 0, "with_holes": 1},
   "leads_to": ["native.List", "std.Path"], "axioms_not_accepted": ["task.Proof.cheat"]}
 ],
 "seconds": 0.529,
 "sums": {"admitted": 2, "modules": 3},
 "trust": {"assumed": ["task.Proof.cheat"], "clean": false},
 "verdict": "rejected:user",
 "a_key_from_a_later_antt": {"x": [1, 2, 3]}
}
`

func TestParseReport(t *testing.T) {
	r, err := ParseReport([]byte(sampleReport))
	if err != nil {
		t.Fatal(err)
	}
	if r.Verdict != "rejected:user" || r.ExitStatus != 1 || r.Seconds != 0.529 || r.Antt.Version != "0.0.0" {
		t.Errorf("top level read wrong: %+v", r)
	}
	if strings.Join(r.Axioms, ",") != "task.Proof.cheat,task.Proof.other" || strings.Join(r.AxiomsNotAccepted, ",") != "task.Proof.cheat" || len(r.AxiomsReached) != 2 {
		t.Errorf("axiom lists read wrong: %+v", r)
	}
	if len(r.Modules) != 2 {
		t.Fatalf("modules: got %d, want 2", len(r.Modules))
	}
	m := r.Modules[1]
	if m.Name != "task.Proof" || m.Library != "task" || m.Verdict != "rejected:user" || m.Counts.Admitted != 1 || m.Counts.Axioms != 2 || m.Counts.WithHoles != 1 {
		t.Errorf("module read wrong: %+v", m)
	}
	if strings.Join(m.LeadsTo, ",") != "native.List,std.Path" || len(m.AxiomsNotAccepted) != 1 {
		t.Errorf("module lists read wrong: %+v", m)
	}
	if len(r.Sums) == 0 || len(r.Trust) == 0 {
		t.Errorf("sums and trust should be kept as raw JSON")
	}
}

func TestParseReportWithoutAxiomLists(t *testing.T) {
	r, err := ParseReport([]byte(`{"verdict": "accepted", "exit_status": 0, "modules": []}` + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Verdict != "accepted" || len(r.AxiomsNotAccepted) != 0 || len(r.Axioms) != 0 {
		t.Errorf("got %+v", r)
	}
}

func TestParseReportRefuses(t *testing.T) {
	for name, out := range map[string]string{
		"empty":      "",
		"spaces":     "  \n",
		"not json":   "antt: error: no such file\n",
		"no verdict": `{"exit_status": 2}`,
		"cut short":  `{"verdict": "accepted", "modules": [`,
		"wrong type": `{"verdict": 3}`,
	} {
		if _, err := ParseReport([]byte(out)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

// script writes an executable /bin/sh script into dir.
func script(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExecCapturesBothStreamsAndStatus(t *testing.T) {
	dir := t.TempDir()
	p := script(t, dir, "prog", `echo "out $1"; echo "err $FOO" >&2; pwd; exit 3`)
	res, err := Exec(context.Background(), Cmd{Path: p, Args: []string{"a b"}, Dir: dir, Env: []string{"FOO=bar"}})
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(dir)
	want := "out a b\n"
	if got := string(res.Stdout); !strings.HasPrefix(got, want) || !strings.Contains(got, real) && !strings.Contains(got, dir) {
		t.Errorf("stdout = %q", got)
	}
	if string(res.Stderr) != "err bar\n" {
		t.Errorf("stderr = %q", res.Stderr)
	}
	if res.ExitCode != 3 || res.TimedOut {
		t.Errorf("exit %d, timed out %v", res.ExitCode, res.TimedOut)
	}
}

func TestExecStdin(t *testing.T) {
	dir := t.TempDir()
	p := script(t, dir, "prog", `cat`)
	res, err := Exec(context.Background(), Cmd{Path: p, Stdin: strings.NewReader("hello")})
	if err != nil || string(res.Stdout) != "hello" {
		t.Fatalf("got %q, %v", res.Stdout, err)
	}
}

func TestExecMissingProgram(t *testing.T) {
	_, err := Exec(context.Background(), Cmd{Path: filepath.Join(t.TempDir(), "nothing")})
	if err == nil {
		t.Fatal("want an error for a missing program")
	}
}

// alive reports whether a process with this id runs (a zombie counts as gone once its parent reaps it).
func alive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

func TestExecTimeoutKillsTheWholeGroup(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	// The program starts a child that would outlive it, records the child's id, then waits.
	p := script(t, dir, "prog", `sleep 30 &
echo $! > "`+pidFile+`"
echo started
sleep 30
`)
	start := time.Now()
	res, err := Exec(context.Background(), Cmd{Path: p, Timeout: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if !res.TimedOut || res.ExitCode != -1 {
		t.Errorf("timed out %v, exit %d", res.TimedOut, res.ExitCode)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("Exec returned after %v; the timeout was 300ms", took)
	}
	if !strings.Contains(string(res.Stdout), "started") {
		t.Errorf("output before the kill was lost: %q", res.Stdout)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for alive(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if alive(pid) {
		syscall.Kill(pid, syscall.SIGKILL)
		t.Errorf("the program's child %d still runs after the timeout", pid)
	}
}

func TestExecContextEnded(t *testing.T) {
	dir := t.TempDir()
	p := script(t, dir, "prog", "sleep 30\n")
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	res, err := Exec(ctx, Cmd{Path: p, Timeout: time.Minute})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if res.TimedOut {
		t.Errorf("an ended context is not a timeout")
	}
}

func TestExecQuickProgramIsNotATimeout(t *testing.T) {
	dir := t.TempDir()
	p := script(t, dir, "prog", "exit 0\n")
	res, err := Exec(context.Background(), Cmd{Path: p, Timeout: 10 * time.Second})
	if err != nil || res.TimedOut || res.ExitCode != 0 {
		t.Fatalf("res %+v, err %v", res, err)
	}
}

func TestEnv(t *testing.T) {
	base := []string{"PATH=/bin", "TERM=xterm", "HOME=/h", "ODD", "ANTT_CACHE_DIR=/old"}
	got := Env(base, "TERM=dumb", "ANTT_CACHE_DIR=/new")
	want := []string{"PATH=/bin", "HOME=/h", "ODD", "TERM=dumb", "ANTT_CACHE_DIR=/new"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q, want %q", got, want)
	}
	if base[1] != "TERM=xterm" {
		t.Errorf("Env changed its input")
	}
	ce := CheckerEnv([]string{"A=1"}, "/c")
	if strings.Join(ce, "|") != "A=1|ANTT_CACHE_DIR=/c|TERM=dumb" {
		t.Errorf("CheckerEnv = %q", ce)
	}
}

func TestVersion(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "cache")
	p := script(t, dir, "antt", `[ "$1" = --version ] || exit 2
[ "$ANTT_CACHE_DIR" = "`+cache+`" ] || exit 4
echo "antt 0.0.0 (build fake)"
echo "second line"
`)
	v, err := Version(context.Background(), p, cache)
	if err != nil || v != "antt 0.0.0 (build fake)" {
		t.Fatalf("got %q, %v", v, err)
	}
	bad := script(t, dir, "bad", "exit 1\n")
	if _, err := Version(context.Background(), bad, cache); err == nil {
		t.Errorf("want an error from a checker that fails")
	}
}

func TestStderrNoteAndCut(t *testing.T) {
	stderr := "antt: cache: antt cannot tell which build it is.\nsrc/Proof.antt:3:1: error: no such name\n\nsecond\n"
	if got := StderrNote([]byte(stderr), 0); got != "src/Proof.antt:3:1: error: no such name / second" {
		t.Errorf("StderrNote = %q", got)
	}
	if got := Cut("abcdef", 4); got != "a…" {
		// "…" is three bytes: one byte of text fits.
		t.Errorf("Cut = %q", got)
	}
	if got := Cut("λλλλ", 6); got != "λ…" && len(got) > 6 {
		t.Errorf("Cut = %q (%d bytes)", got, len(got))
	}
	if got := Cut("short", 10); got != "short" {
		t.Errorf("Cut = %q", got)
	}
}
