package upstream

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	sumA = "ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb" // sha256 of "a"
	sumB = "3e23e8160039594a33894f6564e1b1348bbd7a0088d42c4acb73eeaed59c009d" // sha256 of "b"
)

func TestParseManifest(t *testing.T) {
	m, err := ParseManifest(strings.NewReader(sumB + "  x/b.antt\n\n" + sumA + "  a.md\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 || m["a.md"] != sumA || m["x/b.antt"] != sumB {
		t.Fatalf("got %v", m)
	}
	if got, want := string(m.Format()), sumA+"  a.md\n"+sumB+"  x/b.antt\n"; got != want {
		t.Fatalf("Format: got %q, want %q", got, want)
	}
	for name, in := range map[string]string{
		"one space":   sumA + " a.md\n",
		"short sum":   sumA[:63] + "  a.md\n",
		"upper hex":   strings.ToUpper(sumA) + "  a.md\n",
		"no path":     sumA + "  \n",
		"absolute":    sumA + "  /a.md\n",
		"backslashes": sumA + "  x\\a.md\n",
		"twice":       sumA + "  a.md\n" + sumB + "  a.md\n",
	} {
		if _, err := ParseManifest(strings.NewReader(in)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestWriteReadManifest(t *testing.T) {
	p := filepath.Join(t.TempDir(), ManifestFile)
	m := Manifest{"b": sumB, "a": sumA}
	if err := WriteManifest(p, m); err != nil {
		t.Fatal(err)
	}
	got, err := ReadManifest(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["a"] != sumA || got["b"] != sumB {
		t.Fatalf("got %v", got)
	}
	if _, err := os.Stat(p + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("the temporary file stayed: %v", err)
	}
}

// tree makes a small upstream: a.md, x/b.antt, and a link l.antt to x/b.antt.
func tree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	for p, s := range map[string]string{"a.md": "a", "x/b.antt": "b"} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(p)), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join("x", "b.antt"), filepath.Join(root, "l.antt")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	return root
}

func TestHashFollowsLinks(t *testing.T) {
	root := tree(t)
	m, err := Hash(root, []string{"a.md", "l.antt", "x/b.antt"})
	if err != nil {
		t.Fatal(err)
	}
	if m["a.md"] != sumA || m["x/b.antt"] != sumB || m["l.antt"] != sumB {
		t.Fatalf("got %v", m)
	}
}

func TestVerify(t *testing.T) {
	root := tree(t)
	paths := []string{"a.md", "l.antt", "x/b.antt"}
	want := Manifest{"a.md": sumA, "l.antt": sumB, "x/b.antt": sumB}
	if err := Verify(root, want, paths); err != nil {
		t.Fatalf("a matching tree: %v", err)
	}

	// The target of the link changes: both names differ.
	if err := os.WriteFile(filepath.Join(root, "x", "b.antt"), []byte("c"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := Verify(root, want, paths)
	if err == nil {
		t.Fatal("a changed file passed")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "delete work/upstream and run make setup again") {
		t.Errorf("the message does not begin with the remedy: %s", msg)
	}
	for _, s := range []string{"2 upstream file(s) differ", "l.antt (changed)", "x/b.antt (changed)", "chartless prepare --write-manifest"} {
		if !strings.Contains(msg, s) {
			t.Errorf("the message lacks %q: %s", s, msg)
		}
	}

	// A file goes, one is listed but no longer used, one is used but not listed.
	if err := os.Remove(filepath.Join(root, "a.md")); err != nil {
		t.Fatal(err)
	}
	err = Verify(root, Manifest{"a.md": sumA, "old.md": sumA, "x/b.antt": sumB}, []string{"a.md", "new.md", "x/b.antt"})
	if err == nil {
		t.Fatal("a missing file passed")
	}
	for _, s := range []string{"a.md (missing)", "new.md (not listed)", "old.md (listed, not in use)", "x/b.antt (changed)"} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("the message lacks %q: %s", s, err)
		}
	}
}

func TestVerifyNamesTheFirstFive(t *testing.T) {
	root := t.TempDir()
	var paths []string
	for _, p := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		paths = append(paths, p)
	}
	err := Verify(root, Manifest{}, paths)
	if err == nil {
		t.Fatal("no error")
	}
	if !strings.Contains(err.Error(), "e (not listed), and 2 more") || strings.Contains(err.Error(), "f (not listed)") {
		t.Fatalf("got %v", err)
	}
}
