package library

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ravistakumar/chartless/internal/task"
	"github.com/ravistakumar/chartless/internal/upstream"
)

// The tests in this file need AnTT's sources and checker (make setup). They run only when both are there and
// CHARTLESS_ANTT_TESTS=1 is set, so that make check stays hermetic.

func realRoot(t *testing.T) string {
	t.Helper()
	if os.Getenv("CHARTLESS_ANTT_TESTS") != "1" {
		t.Skip("set CHARTLESS_ANTT_TESTS=1 to run the tests that need AnTT (after make setup)")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"work/upstream/.git", "work/bin/antt", "upstream.lock", "upstream.sha256"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); err != nil {
			t.Skipf("run make setup first: %s is missing", p)
		}
	}
	return root
}

// realRepo makes a repository with the real upstream.lock, upstream.sha256 and improved skill and the given
// tasks of the real one, and a work folder whose upstream is the real one.
func realRepo(t *testing.T, root string, ids ...string) (repo, work string) {
	t.Helper()
	repo, work = t.TempDir(), t.TempDir()
	for _, f := range []string{"upstream.lock", "upstream.sha256", ImprovedSkill} {
		src := filepath.Join(root, filepath.FromSlash(f))
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if err := copyFile(src, filepath.Join(repo, filepath.FromSlash(f))); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range ids {
		dir := filepath.Join(root, "tasks", id)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Logf("the task %s is not there; going on without it", id)
			continue
		}
		for _, e := range entries {
			if err := copyFile(filepath.Join(dir, e.Name()), filepath.Join(repo, "tasks", id, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Symlink(filepath.Join(root, "work", "upstream"), filepath.Join(work, "upstream")); err != nil {
		t.Fatal(err)
	}
	return repo, work
}

type testLog struct{ t *testing.T }

func (w testLog) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

// checkTask checks a proof file of a task against a copy of the libraries, as the workspace does (with the
// copy's axioms accepted) or as the official verdict does (axioms is nil: holes allowed, and a second run that
// accepts the axioms the first one names).
func checkTask(t *testing.T, chk checker, tk *task.Task, std, native string, axioms []string, proof string) string {
	t.Helper()
	dir := t.TempDir()
	proj := map[string]any{"name": "task", "mounts": map[string]string{"std": std, "native": native}, "native-extensions": []string{"nat"}}
	if axioms != nil {
		proj["axioms"] = axioms
	}
	data, err := json.Marshal(proj)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{projectFile: data, "src/Lib.antt": []byte(tk.LibText())}
	for _, f := range []string{task.FileStatement, task.FileDefs} {
		if b, err := os.ReadFile(tk.Path(f)); err == nil {
			files["src/"+f] = b
		}
	}
	b, err := os.ReadFile(tk.Path(proof))
	if err != nil {
		t.Fatal(err)
	}
	files["src/"+task.FileProof] = b
	for p, b := range files {
		if err := writeFile(filepath.Join(dir, filepath.FromSlash(p)), b); err != nil {
			t.Fatal(err)
		}
	}
	src := filepath.Join(dir, "src")
	if axioms != nil {
		r, err := chk.report(src)
		if err != nil {
			t.Fatal(err)
		}
		return r.Verdict
	}
	r, err := chk.report(src, "--allow-holes")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.AxiomsNotAccepted) > 0 {
		if r, err = chk.report(src, "--allow-holes", "--allow-axioms", strings.Join(r.AxiomsNotAccepted, ",")); err != nil {
			t.Fatal(err)
		}
	}
	return r.Verdict
}

func TestRealPrepare(t *testing.T) {
	root := realRoot(t)
	repo, work := realRepo(t, root, "list-length-append", "own-triangle-twice")
	antt := filepath.Join(root, "work", "bin", "antt")
	start := time.Now()
	if err := Prepare(Options{Repo: repo, Work: work, Antt: antt, Log: testLog{t}}); err != nil {
		t.Fatal(err)
	}
	t.Logf("prepare took %.1f s", time.Since(start).Seconds())

	tasks, err := task.LoadAll(filepath.Join(repo, "tasks"))
	if err != nil {
		t.Fatal(err)
	}
	chk := checker{path: antt, cacheDir: filepath.Join(work, "cache", "test")}
	if err := os.MkdirAll(chk.cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tk := range tasks {
		p, err := ForTask(work, tk.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Axioms) == 0 {
			t.Errorf("%s: the agent's copy lists no axiom", tk.ID)
		}
		if v := checkTask(t, chk, tk, p.AgentStd, p.AgentNative, p.Axioms, task.FileAnswer); !accepted(v) {
			t.Errorf("%s: the answer against the agent's copy: %s", tk.ID, v)
		}
		if v := checkTask(t, chk, tk, p.OfficialStd, p.OfficialNative, nil, task.FileAnswer); v != "accepted" {
			t.Errorf("%s: the answer against the official copy: %s", tk.ID, v)
		}
		if v := checkTask(t, chk, tk, p.OfficialStd, p.OfficialNative, nil, task.FileProof); v == "accepted" {
			t.Errorf("%s: the starter is accepted", tk.ID)
		}
	}
	for _, cond := range Conditions {
		ds, err := Docs(work, repo, cond)
		if cond == "improved" && err != nil {
			t.Logf("improved: %v", err)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range ds {
			if _, err := os.Stat(d.Src); err != nil {
				t.Errorf("%s: %s: %v", cond, d.Dest, err)
			}
		}
	}
	leaks, err := Leaks(work, repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(leaks) > 0 {
		t.Fatalf("leaks: %+v", leaks)
	}

	// Prepared again, the copies are the same; a changed task needs prepare again.
	if err := Prepare(Options{Repo: repo, Work: work, Antt: antt}); err != nil {
		t.Fatal(err)
	}
	if len(tasks) > 0 {
		tk := tasks[0]
		if err := os.WriteFile(tk.Path(task.FileJSON), append(mustRead(t, tk.Path(task.FileJSON)), '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ForTask(work, tk.ID); !errors.Is(err, ErrNotPrepared) {
			t.Fatalf("a changed task: %v", err)
		}
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestRealFixpoint starts the agent's copies with no body kept by name: checking alone must find the bodies
// they need.
func TestRealFixpoint(t *testing.T) {
	root := realRoot(t)
	repo, work := realRepo(t, root)
	if err := prepareWith(Options{Repo: repo, Work: work, Antt: filepath.Join(root, "work", "bin", "antt"), Log: testLog{t}}, true); err != nil {
		t.Fatal(err)
	}
}

// TestRealManifest checks that upstream.sha256 matches work/upstream and lists every file in use.
func TestRealManifest(t *testing.T) {
	root := realRoot(t)
	files, err := upstreamFiles(filepath.Join(root, "work", "upstream"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := upstream.ReadManifest(filepath.Join(root, upstream.ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := upstream.Verify(filepath.Join(root, "work", "upstream"), m, files); err != nil {
		t.Fatal(err)
	}
}
