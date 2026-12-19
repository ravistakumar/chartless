package upstream

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodCommit = "3237c1496bb7566637d2bacf51c67d8c984d4e56"

func TestParseLock(t *testing.T) {
	in := "# a comment\n\nurl https://example.org/repo\n  commit " + goodCommit + "  \ntoolchain nightly-2026-08-15\n"
	l, err := ParseLock(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	want := Lock{URL: "https://example.org/repo", Commit: goodCommit, Toolchain: "nightly-2026-08-15"}
	if l != want {
		t.Fatalf("got %+v, want %+v", l, want)
	}
	if l.Short() != "3237c14" {
		t.Fatalf("Short: got %q", l.Short())
	}
}

func TestParseLockErrors(t *testing.T) {
	cases := map[string]struct{ in, want string }{
		"missing key": {"url u\ncommit " + goodCommit + "\n", "toolchain is missing"},
		"twice":       {"url u\nurl v\ncommit " + goodCommit + "\ntoolchain x\n", "url is given twice"},
		"unknown key": {"url u\ncommit " + goodCommit + "\ntoolchain x\nbranch main\n", `unknown key "branch"`},
		"no value":    {"url\ncommit " + goodCommit + "\ntoolchain x\n", `want "key value"`},
		"two values":  {"url u v\ncommit " + goodCommit + "\ntoolchain x\n", `want "key value"`},
		"short":       {"url u\ncommit 3237c14\ntoolchain x\n", "not 40 lowercase hex digits"},
		"upper case":  {"url u\ncommit " + strings.ToUpper(goodCommit) + "\ntoolchain x\n", "not 40 lowercase hex digits"},
	}
	for name, c := range cases {
		_, err := ParseLock(strings.NewReader(c.in))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error with %q", name, err, c.want)
		}
	}
}

func TestReadLock(t *testing.T) {
	dir := t.TempDir()
	_, err := ReadLock(filepath.Join(dir, LockFile))
	if err == nil || !strings.HasPrefix(err.Error(), "restore ") {
		t.Fatalf("missing file: got %v", err)
	}
	p := filepath.Join(dir, LockFile)
	if err := os.WriteFile(p, []byte("url u\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadLock(p); err == nil || !strings.HasPrefix(err.Error(), "fix ") {
		t.Fatalf("bad file: got %v", err)
	}
}

// TestRepositoryLock reads the repository's own upstream.lock.
func TestRepositoryLock(t *testing.T) {
	l, err := ReadLock(filepath.Join("..", "..", LockFile))
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("no upstream.lock")
	}
	if err != nil {
		t.Fatal(err)
	}
	if l.Commit != goodCommit || l.Toolchain != "nightly-2026-08-15" || l.URL != "https://github.com/anthropics/rattle" {
		t.Fatalf("upstream.lock: %+v", l)
	}
}
