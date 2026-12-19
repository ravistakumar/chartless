package library

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const testCommit = "3237c1496bb7566637d2bacf51c67d8c984d4e56"

// forTaskFixture is a repository with one task and a work folder inside it, prepared for that task.
func forTaskFixture(t *testing.T) (repo, work string) {
	t.Helper()
	repo = fakeTree(t, map[string]string{
		"upstream.lock":        "url https://example.org/x\ncommit " + testCommit + "\ntoolchain nightly-2026-08-15\n",
		"tasks/t1/task.json":   "{}\n",
		"tasks/t1/Proof.antt":  "pub f : ℕ\nf = ?\n",
		"tasks/t1/answer.antt": "pub f : ℕ\nf = zero\n",
	})
	work = filepath.Join(repo, "work")
	for _, p := range []string{"lib/official/t1/native/antt-project.json", "lib/agent/t1/native/antt-project.json"} {
		if err := writeFile(filepath.Join(work, filepath.FromSlash(p)), []byte("{}\n")); err != nil {
			t.Fatal(err)
		}
	}
	h, err := taskHash(filepath.Join(repo, "tasks", "t1"))
	if err != nil {
		t.Fatal(err)
	}
	st := preparedState{
		Format:   preparedFormat,
		Upstream: testCommit,
		Repo:     toWork(work, repo),
		Tasks: map[string]taskState{"t1": {Hash: h, Copy: copyState{
			OfficialStd: "lib/official/t1", AgentStd: "lib/agent/t1", Axioms: []string{"native.A.a", "std.B.b"},
		}}},
	}
	writeState(t, work, st)
	return repo, work
}

func writeState(t *testing.T, work string, st preparedState) {
	t.Helper()
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(work, preparedFile), data); err != nil {
		t.Fatal(err)
	}
}

func TestForTask(t *testing.T) {
	repo, work := forTaskFixture(t)
	p, err := ForTask(work, "t1")
	if err != nil {
		t.Fatal(err)
	}
	want := Paths{
		OfficialStd:    filepath.Join(work, "lib", "official", "t1"),
		OfficialNative: filepath.Join(work, "lib", "official", "t1", "native"),
		AgentStd:       filepath.Join(work, "lib", "agent", "t1"),
		AgentNative:    filepath.Join(work, "lib", "agent", "t1", "native"),
		Axioms:         []string{"native.A.a", "std.B.b"},
	}
	if !reflect.DeepEqual(p, want) {
		t.Fatalf("got %+v, want %+v", p, want)
	}

	if _, err := ForTask(work, "t2"); !errors.Is(err, ErrNotPrepared) {
		t.Fatalf("a task prepare did not see: %v", err)
	}

	// A task's file changes: prepare is out of date for it.
	if err := os.WriteFile(filepath.Join(repo, "tasks", "t1", "Proof.antt"), []byte("pub f : ℕ\nf = zero\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ForTask(work, "t1"); !errors.Is(err, ErrNotPrepared) || !strings.Contains(err.Error(), "changed since prepare ran") {
		t.Fatalf("a changed task: %v", err)
	}
}

func TestForTaskOutOfDate(t *testing.T) {
	repo, work := forTaskFixture(t)
	if err := os.WriteFile(filepath.Join(repo, "upstream.lock"), []byte("url u\ncommit "+strings.Repeat("a", 40)+"\ntoolchain x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ForTask(work, "t1"); !errors.Is(err, ErrNotPrepared) || !strings.Contains(err.Error(), "upstream.lock pins aaaaaaa") {
		t.Fatalf("another pinned commit: %v", err)
	}

	_, work = forTaskFixture(t)
	writeState(t, work, preparedState{Format: preparedFormat + 1})
	if _, err := ForTask(work, "t1"); !errors.Is(err, ErrNotPrepared) || !strings.Contains(err.Error(), "another version") {
		t.Fatalf("another format: %v", err)
	}

	if _, err := ForTask(t.TempDir(), "t1"); !errors.Is(err, ErrNotPrepared) {
		t.Fatalf("no prepared.json: %v", err)
	}

	_, work = forTaskFixture(t)
	if err := os.RemoveAll(filepath.Join(work, "lib", "agent")); err != nil {
		t.Fatal(err)
	}
	if _, err := ForTask(work, "t1"); !errors.Is(err, ErrNotPrepared) || !strings.Contains(err.Error(), "is missing") {
		t.Fatalf("a copy is gone: %v", err)
	}
}

func TestTaskHash(t *testing.T) {
	dir := fakeTree(t, map[string]string{"a.antt": "a", "b.json": "b", ".hidden": "h"})
	h1, err := taskHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".hidden"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if h2, _ := taskHash(dir); h2 != h1 {
		t.Fatal("a hidden file changed the hash")
	}
	if err := os.WriteFile(filepath.Join(dir, "a.antt"), []byte("A"), 0o644); err != nil {
		t.Fatal(err)
	}
	if h3, _ := taskHash(dir); h3 == h1 {
		t.Fatal("a changed file kept the hash")
	}
}

func TestHeadCommit(t *testing.T) {
	other := strings.Repeat("b", 40)
	for name, files := range map[string]map[string]string{
		"branch":   {".git/HEAD": "ref: refs/heads/main\n", ".git/refs/heads/main": testCommit + "\n"},
		"packed":   {".git/HEAD": "ref: refs/heads/main\n", ".git/packed-refs": "# pack-refs\n" + other + " refs/heads/other\n" + testCommit + " refs/heads/main\n"},
		"detached": {".git/HEAD": testCommit + "\n"},
	} {
		got, err := headCommit(fakeTree(t, files))
		if err != nil || got != testCommit {
			t.Errorf("%s: got %q %v", name, got, err)
		}
	}
	if _, err := headCommit(fakeTree(t, map[string]string{".git/HEAD": "ref: refs/heads/gone\n"})); err == nil {
		t.Error("a missing ref: no error")
	}
}

func TestToWork(t *testing.T) {
	work := filepath.Join(string(filepath.Separator), "home", "alice", "repo", "work")
	for p, want := range map[string]string{
		filepath.Join(work, "bin", "antt"): "bin/antt",
		filepath.Dir(work):                 "..",
		filepath.Join(string(filepath.Separator), "home", "alice", "elsewhere"): filepath.Join(string(filepath.Separator), "home", "alice", "elsewhere"),
	} {
		if got := toWork(work, p); got != want {
			t.Errorf("toWork(%q) = %q, want %q", p, got, want)
		}
		if got := fromWork(work, toWork(work, p)); got != p {
			t.Errorf("fromWork(toWork(%q)) = %q", p, got)
		}
	}
}

func TestPrepareNeedsSetup(t *testing.T) {
	if err := Prepare(Options{}); err == nil {
		t.Fatal("no repository: no error")
	}
	repo, _ := forTaskFixture(t)
	work := t.TempDir()
	err := Prepare(Options{Repo: repo, Work: work, Antt: filepath.Join(work, "bin", "antt")})
	if err == nil || !strings.HasPrefix(err.Error(), "run make setup first") {
		t.Fatalf("no upstream: %v", err)
	}
	if err := writeFile(filepath.Join(work, "upstream", ".git", "HEAD"), []byte(strings.Repeat("c", 40)+"\n")); err != nil {
		t.Fatal(err)
	}
	err = Prepare(Options{Repo: repo, Work: work, Antt: filepath.Join(work, "bin", "antt")})
	if err == nil || !strings.HasPrefix(err.Error(), "run make setup again") || !strings.Contains(err.Error(), "upstream.lock pins "+testCommit) {
		t.Fatalf("upstream at another commit: %v", err)
	}
	if err := writeFile(filepath.Join(work, "upstream", ".git", "HEAD"), []byte(testCommit+"\n")); err != nil {
		t.Fatal(err)
	}
	err = Prepare(Options{Repo: repo, Work: work, Antt: filepath.Join(work, "bin", "antt")})
	if err == nil || !strings.HasPrefix(err.Error(), "run make setup first: the checker") {
		t.Fatalf("no checker: %v", err)
	}
}
