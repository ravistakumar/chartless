package library

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestTruncateAt(t *testing.T) {
	src := lines(
		"-- header",
		"from std.Path use refl",
		"",
		"pub a : ℕ",
		"a = zero",
		"",
		"-- About the target.",
		"-- It goes with it.",
		"pub target : a ≡ a",
		"unfolding a",
		"target = refl",
		"",
		"pub after : ℕ",
		"after = zero",
	)
	got, line, err := truncateAt(src, "target")
	if err != nil {
		t.Fatal(err)
	}
	want := lines("-- header", "from std.Path use refl", "", "pub a : ℕ", "a = zero")
	if got != want || line != 7 {
		t.Fatalf("got line %d and\n%s\nwant line 7 and\n%s", line, got, want)
	}
	if _, _, err := truncateAt(src, "missing"); err == nil {
		t.Fatal("a missing name: no error")
	}
}

func TestTruncateAtInSection(t *testing.T) {
	src := lines(
		"mod _ {ℓ} {A : Type ℓ} where",
		"  pub a : A → A",
		"  a x = x",
		"",
		"    -- a comment at another indentation stays",
		"  pub target : A → A",
		"  target x = x",
	)
	got, line, err := truncateAt(src, "target")
	if err != nil {
		t.Fatal(err)
	}
	want := lines("mod _ {ℓ} {A : Type ℓ} where", "  pub a : A → A", "  a x = x", "", "    -- a comment at another indentation stays")
	if got != want || line != 6 {
		t.Fatalf("got line %d and\n%s\nwant\n%s", line, got, want)
	}
}

func TestTruncateAtDropsEmptyBlocks(t *testing.T) {
	src := lines(
		"pub before : ℕ",
		"before = zero",
		"",
		"-- The section's comment goes with it.",
		"mod _ {ℓ} {A : Type ℓ} where",
		"  unfolding before",
		"",
		"  -- the target",
		"  pub target : A → A",
		"  target x = x",
		"",
		"  pub after : A → A",
		"  after x = x",
	)
	got, line, err := truncateAt(src, "target")
	if err != nil {
		t.Fatal(err)
	}
	want := lines("pub before : ℕ", "before = zero")
	if got != want || line != 4 {
		t.Fatalf("got line %d and\n%s\nwant line 4 and\n%s", line, got, want)
	}

	// A named block inside a section: the block goes, the section keeps what it declared before.
	src = lines(
		"mod _ {ℓ} {A : Type ℓ} where",
		"  pub a : A → A",
		"  a x = x",
		"",
		"  mod Inner where",
		"    pub target : A → A",
		"    target x = x",
	)
	got, line, err = truncateAt(src, "target")
	if err != nil {
		t.Fatal(err)
	}
	want = lines("mod _ {ℓ} {A : Type ℓ} where", "  pub a : A → A", "  a x = x")
	if got != want || line != 5 {
		t.Fatalf("got line %d and\n%s\nwant line 5 and\n%s", line, got, want)
	}
}

func TestDependents(t *testing.T) {
	leadsTo := map[string][]string{
		"native.M":      {"std.Path"},
		"native.X":      {"native.M", "std.Path"},
		"native.Y":      {"native.X"},
		"native.Z":      {"std.Path"},
		"native.Loop":   {"native.Loop2", "native.Y"},
		"native.Loop2":  {"native.Loop"},
		"std.Elsewhere": {"native.M"},
	}
	got := dependents(leadsTo, "native.M", "native.")
	want := []string{"native.Loop", "native.Loop2", "native.X", "native.Y"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// fakeTree writes files under a new folder and returns it.
func fakeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for p, s := range files {
		if err := writeFile(filepath.Join(root, filepath.FromSlash(p)), []byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func listFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDropModules(t *testing.T) {
	src := fakeTree(t, map[string]string{
		"Lib.antt":     "-- the root\npub mod A\npub mod B\nmod C -- a comment\npub mod D\n",
		"A.antt":       "pub a : ℕ\n",
		"B.antt":       "pub mod Sub\n",
		"B/Sub.antt":   "pub s : ℕ\n",
		"C.antt":       "pub c : ℕ\n",
		"D/Lib.antt":   "pub mod E\npub mod F\n",
		"D/E.antt":     "pub e : ℕ\n",
		"D/F.antt":     "pub f : ℕ\n",
		"D/F/G.antt":   "pub g : ℕ\n",
		"Other/X.antt": "pub x : ℕ\n",
	})
	// The base copy that a cut's files are hard links to must not change.
	base := filepath.Join(t.TempDir(), "Lib.antt")
	if err := os.Link(filepath.Join(src, "Lib.antt"), base); err != nil {
		t.Skip("no hard links here:", err)
	}
	if err := dropModules(src, "native", []string{"native.B", "native.B.Sub", "native.C", "native.D.F"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"A.antt", "D/E.antt", "D/Lib.antt", "Lib.antt", "Other/X.antt"}
	if got := listFiles(t, src); !reflect.DeepEqual(got, want) {
		t.Fatalf("files: got %q, want %q", got, want)
	}
	if got := readFile(t, filepath.Join(src, "Lib.antt")); got != "-- the root\npub mod A\npub mod D\n" {
		t.Fatalf("Lib.antt: %q", got)
	}
	if got := readFile(t, filepath.Join(src, "D", "Lib.antt")); got != "pub mod E\n" {
		t.Fatalf("D/Lib.antt: %q", got)
	}
	if got := readFile(t, base); !strings.Contains(got, "pub mod B") {
		t.Fatalf("the hard-linked base copy changed: %q", got)
	}
	if err := dropModules(src, "native", []string{"std.List"}); err == nil {
		t.Fatal("dropping a module of another library: no error")
	}
	if err := dropModules(src, "native", []string{"native.Other.X"}); err == nil || !strings.Contains(err.Error(), "found no file of native.Other") {
		t.Fatalf("a module without a parent file: got %v", err)
	}
	if err := dropModules(src, "native", []string{"native.A.Nested"}); err == nil || !strings.Contains(err.Error(), "found no `mod Nested` line in A.antt") {
		t.Fatalf("a module whose parent has no mod line: got %v", err)
	}
}

func TestModuleNames(t *testing.T) {
	for rel, want := range map[string]string{"Lib.antt": "native", "List.antt": "native.List", "Int/Defs.antt": "native.Int.Defs", "Int/Lib.antt": "native.Int"} {
		if got := moduleOf("native", rel); got != want {
			t.Errorf("moduleOf(%q) = %q, want %q", rel, got, want)
		}
	}
	src := fakeTree(t, map[string]string{"Lib.antt": "", "List.antt": "", "Int/Lib.antt": "", "Int/Defs.antt": ""})
	for module, want := range map[string]string{"native": "Lib.antt", "native.List": "List.antt", "native.Int": "Int/Lib.antt", "native.Int.Defs": "Int/Defs.antt"} {
		if got, ok := moduleFile(src, "native", module); !ok || got != want {
			t.Errorf("moduleFile(%q) = %q %v, want %q", module, got, ok, want)
		}
	}
	if _, ok := moduleFile(src, "native", "native.Nope"); ok {
		t.Error("moduleFile found a module that is not there")
	}
	if !isExamples("native.OmegaExamples") || !isExamples("native.Examples") || isExamples("native.ExamplesOf") || isExamples("native.List") {
		t.Error("isExamples")
	}
}
