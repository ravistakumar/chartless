package verdict

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ravistakumar/chartless/internal/results"
	"github.com/ravistakumar/chartless/internal/task"
)

// fakeChecker is a checker written as a /bin/sh script. For each run it logs its arguments, its working
// folder's project file and proof, and prints the output named by the run's flags: nocache when
// --no-cache is given, else allow when --allow-axioms is, else first. NAME.out is printed on stdout,
// NAME.exit gives the status and NAME.sleep makes it wait first.
type fakeChecker struct {
	dir  string
	path string
}

const fakeScript = `#!/bin/sh
d=$(dirname "$0")
printf '%s\n' "$*" >> "$d/args.log"
cat antt-project.json >> "$d/projects.log"; echo >> "$d/projects.log"
cat src/Proof.antt >> "$d/proofs.log"
echo "$ANTT_CACHE_DIR $TERM" >> "$d/env.log"
case " $* " in
*" --no-cache "*) f=nocache ;;
*" --allow-axioms "*) f=allow ;;
*) f=first ;;
esac
if [ -f "$d/$f.sleep" ]; then sleep "$(cat "$d/$f.sleep")"; fi
echo "antt: cache: antt cannot tell which build it is." >&2
if [ -f "$d/$f.err" ]; then cat "$d/$f.err" >&2; fi
if [ -f "$d/$f.out" ]; then cat "$d/$f.out"; fi
exit "$(cat "$d/$f.exit" 2>/dev/null || echo 0)"
`

func newFake(t *testing.T) *fakeChecker {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "antt")
	if err := os.WriteFile(p, []byte(fakeScript), 0o755); err != nil {
		t.Fatal(err)
	}
	return &fakeChecker{dir: dir, path: p}
}

// set makes the run named name print a report with this verdict and these axioms not accepted.
func (f *fakeChecker) set(t *testing.T, name, verdict string, notAccepted ...string) {
	t.Helper()
	rep := map[string]any{"verdict": verdict, "exit_status": 0, "seconds": 0.1, "modules": []any{}}
	if len(notAccepted) > 0 {
		rep["axioms_not_accepted"] = notAccepted
		rep["axioms"] = notAccepted
		rep["exit_status"] = 1
	}
	data, _ := json.Marshal(rep)
	f.write(t, name+".out", string(data)+"\n")
}

func (f *fakeChecker) write(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (f *fakeChecker) log(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, name))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// paths are a task's library folders: official and agent copies.
type paths struct {
	official, agent Project
}

// setup returns a task, its library paths and a checker that uses the fake.
func setup(t *testing.T, defs bool) (*task.Task, paths, *Checker, *fakeChecker) {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "tasks", "own-f")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"task.json":      `{"id": "own-f", "title": "f", "origin": "own", "name": "f", "level": 1, "techniques": ["rw"], "notes": ""}`,
		"Proof.antt":     "pub f : ℕ\nf = ?\n",
		"Statement.antt": "from task.Proof use f\n\nstatement : ℕ\nstatement = f\n",
		"answer.antt":    "pub f : ℕ\nf = 1\n",
	}
	if defs {
		files["Defs.antt"] = "abbrev pub g : ℕ\ng = 1\n"
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tk, err := task.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	fake := newFake(t)
	ps := paths{
		official: Project{Std: filepath.Join(base, "official", "std"), Native: filepath.Join(base, "official", "std", "native")},
		agent: Project{Std: filepath.Join(base, "agent", "std"), Native: filepath.Join(base, "agent", "std", "native"),
			Axioms: []string{"native.List.a", "std.Path.b"}},
	}
	tmp := filepath.Join(base, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	c := &Checker{
		Antt:     fake.path,
		Version:  "antt 0.0.0 (fake)",
		Upstream: "3237c1496bb7566637d2bacf51c67d8c984d4e56",
		CacheDir: filepath.Join(base, "work", "cache", "verdict"),
		TmpDir:   tmp,
		Timeout:  5 * time.Second,
		Platform: "darwin/arm64",
		Now:      func() time.Time { return time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC) },
	}
	return tk, ps, c, fake
}

func TestOfficialAccepted(t *testing.T) {
	tk, paths, c, fake := setup(t, true)
	fake.set(t, "first", "accepted")
	fake.set(t, "nocache", "accepted")
	v := c.Official(context.Background(), tk, paths.official, []byte("pub f : ℕ\nf = 1\n"))
	if v.First != "accepted" || v.NoCache != "accepted" || !v.Accepted() || v.Note != "" {
		t.Errorf("verdict %+v", v)
	}
	if v.Platform != "darwin/arm64" || v.Official || v.Upstream != c.Upstream || v.Antt != "antt 0.0.0 (fake)" || v.At != "2026-12-19T10:00:00Z" {
		t.Errorf("entry %+v", v)
	}
	args := fake.log(t, "args.log")
	if len(args) != 2 || args[0] != "report --allow-holes src" || args[1] != "report --allow-holes --no-cache src" {
		t.Errorf("runs: %q", args)
	}
	// Each run's project mounts the official copies, accepts no axioms, and checks the proof given.
	for _, line := range fake.log(t, "projects.log") {
		if line == "" {
			continue
		}
		var proj struct {
			Name       string            `json:"name"`
			Mounts     map[string]string `json:"mounts"`
			Extensions []string          `json:"native-extensions"`
			Axioms     []string          `json:"axioms"`
		}
		if err := json.Unmarshal([]byte(line), &proj); err != nil {
			t.Fatal(err)
		}
		if proj.Name != "task" || proj.Mounts["std"] != paths.official.Std || proj.Mounts["native"] != paths.official.Native || proj.Axioms != nil || len(proj.Extensions) != 1 {
			t.Errorf("project %+v", proj)
		}
	}
	if p := fake.log(t, "proofs.log"); len(p) < 2 || p[1] != "f = 1" {
		t.Errorf("proofs %q", p)
	}
	for _, line := range fake.log(t, "env.log") {
		if line != c.CacheDir+" dumb" {
			t.Errorf("env %q", line)
		}
	}
	// The check folders are gone.
	if entries, _ := os.ReadDir(c.TmpDir); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
}

func TestOfficialPlatform(t *testing.T) {
	tk, paths, c, fake := setup(t, false)
	fake.set(t, "first", "rejected:user")
	c.Platform = results.OfficialPlatform
	v := c.Official(context.Background(), tk, paths.official, []byte("x"))
	if !v.Official || v.Platform != "linux/amd64" {
		t.Errorf("verdict %+v", v)
	}
	c.Platform = ""
	if v := c.Official(context.Background(), tk, paths.official, []byte("x")); v.Platform == "" {
		t.Errorf("no platform: %+v", v)
	}
}

func TestOfficialNoCacheOnlyAfterAccepted(t *testing.T) {
	for _, word := range []string{"rejected:user", "accepted:with-holes", "step-limit", "no-module"} {
		tk, paths, c, fake := setup(t, false)
		fake.set(t, "first", word)
		v := c.Official(context.Background(), tk, paths.official, []byte("x"))
		if v.First != word || v.NoCache != "" || v.NoCacheSeconds != 0 {
			t.Errorf("%s: verdict %+v", word, v)
		}
		if args := fake.log(t, "args.log"); len(args) != 1 {
			t.Errorf("%s: runs %q", word, args)
		}
	}
}

func TestOfficialAxiomRerun(t *testing.T) {
	tk, paths, c, fake := setup(t, false)
	fake.set(t, "first", "rejected:user", "task.Proof.cheat", "Prim.Axiom.lem")
	fake.set(t, "allow", "accepted:with-axioms")
	fake.set(t, "nocache", "accepted")
	v := c.Official(context.Background(), tk, paths.official, []byte("axiom cheat : ℕ\n"))
	if v.First != "accepted:with-axioms" || v.NoCache != "" {
		t.Errorf("verdict %+v", v)
	}
	args := fake.log(t, "args.log")
	if len(args) != 2 || args[1] != "report --allow-holes --allow-axioms task.Proof.cheat,Prim.Axiom.lem src" {
		t.Errorf("runs %q", args)
	}
	if !strings.Contains(v.Note, "task.Proof.cheat,Prim.Axiom.lem") {
		t.Errorf("note %q", v.Note)
	}
	if axiom, hole := Shortcuts(v.First); !axiom || hole {
		t.Errorf("flags %v %v", axiom, hole)
	}
}

func TestOfficialAxiomRerunStillRejected(t *testing.T) {
	tk, paths, c, fake := setup(t, false)
	fake.set(t, "first", "rejected:user", "task.Proof.cheat")
	fake.set(t, "allow", "rejected:user")
	v := c.Official(context.Background(), tk, paths.official, []byte("x"))
	if v.First != "rejected:user" || v.NoCache != "" {
		t.Errorf("verdict %+v", v)
	}
}

func TestOfficialNoCacheDiffers(t *testing.T) {
	tk, paths, c, fake := setup(t, false)
	fake.set(t, "first", "accepted")
	fake.set(t, "nocache", "rejected:user")
	v := c.Official(context.Background(), tk, paths.official, []byte("x"))
	if v.First != "accepted" || v.NoCache != "rejected:user" || v.Accepted() {
		t.Errorf("verdict %+v", v)
	}
}

func TestOfficialTimeout(t *testing.T) {
	tk, paths, c, fake := setup(t, false)
	c.Timeout = 300 * time.Millisecond
	fake.write(t, "first.sleep", "20")
	fake.set(t, "first", "accepted")
	start := time.Now()
	v := c.Official(context.Background(), tk, paths.official, []byte("x"))
	if v.First != results.VerdictTimeout || v.NoCache != "" || !strings.Contains(v.Note, "was stopped") {
		t.Errorf("verdict %+v", v)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("took %v", took)
	}
}

func TestOfficialUnreadableReport(t *testing.T) {
	tk, paths, c, fake := setup(t, false)
	fake.write(t, "first.out", "this is not json\n")
	fake.write(t, "first.err", "src/Proof.antt:1:1: error: something\n")
	fake.write(t, "first.exit", "2")
	v := c.Official(context.Background(), tk, paths.official, []byte("x"))
	if v.First != results.VerdictError || !strings.Contains(v.Note, "exit status 2") || !strings.Contains(v.Note, "error: something") || strings.Contains(v.Note, "antt: cache:") {
		t.Errorf("verdict %+v", v)
	}
}

func TestOfficialMissingChecker(t *testing.T) {
	tk, paths, c, _ := setup(t, false)
	c.Antt = filepath.Join(t.TempDir(), "no-antt")
	v := c.Official(context.Background(), tk, paths.official, []byte("x"))
	if v.First != results.VerdictError || v.Note == "" {
		t.Errorf("verdict %+v", v)
	}
}

func TestOfficialNoPaths(t *testing.T) {
	tk, _, c, _ := setup(t, false)
	v := c.Official(context.Background(), tk, Project{}, []byte("x"))
	if v.First != results.VerdictError || !strings.Contains(v.Note, "run chartless prepare") {
		t.Errorf("verdict %+v", v)
	}
}

func TestAgentCopy(t *testing.T) {
	tk, paths, c, fake := setup(t, false)
	fake.set(t, "first", "accepted:with-axioms")
	word, note := c.AgentCopy(context.Background(), tk, paths.agent, []byte("pub f : ℕ\nf = 1\n"))
	if word != "accepted:with-axioms" || note != "" {
		t.Errorf("got %q %q", word, note)
	}
	args := fake.log(t, "args.log")
	if len(args) != 1 || args[0] != "report src" {
		t.Errorf("runs %q", args)
	}
	var proj struct {
		Mounts map[string]string `json:"mounts"`
		Axioms []string          `json:"axioms"`
	}
	if err := json.Unmarshal([]byte(fake.log(t, "projects.log")[0]), &proj); err != nil {
		t.Fatal(err)
	}
	if proj.Mounts["std"] != paths.agent.Std || proj.Mounts["native"] != paths.agent.Native || strings.Join(proj.Axioms, ",") != "native.List.a,std.Path.b" {
		t.Errorf("project %+v", proj)
	}
}

func TestShortcuts(t *testing.T) {
	if a, h := Shortcuts("accepted:with-holes"); a || !h {
		t.Errorf("holes: %v %v", a, h)
	}
	if a, h := Shortcuts("accepted"); a || h {
		t.Errorf("accepted: %v %v", a, h)
	}
}

func TestNone(t *testing.T) {
	_, _, c, fake := setup(t, false)
	v := c.None()
	if v.First != results.VerdictNone || v.NoCache != "" || v.Platform != "darwin/arm64" || v.Antt == "" || v.At == "" {
		t.Errorf("verdict %+v", v)
	}
	if args := fake.log(t, "args.log"); len(args) != 0 {
		t.Errorf("the checker ran: %q", args)
	}
}
