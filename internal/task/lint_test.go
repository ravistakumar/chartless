package task

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const libHeaderPrefix = "-- Copyright 2026 Anthropic PBC\n-- SPDX-License-Identifier: Apache-2.0\n"

func libHeader(what string) string {
	return libHeaderPrefix + "-- Changed by chartless: " + what + ", from AnTT's lib/native/src/List.antt at upstream commit 3237c14.\n" + CanaryLine + "\n\n"
}

const ownHeader = "-- Copyright 2026 Ravi Subedi\n-- SPDX-License-Identifier: Apache-2.0\n" + CanaryLine + "\n\n"

const goodJSON = `{
  "id": "list-length-append",
  "title": "The length of an append",
  "origin": "library",
  "name": "length-append",
  "library": {"file": "antt/lib/native/src/List.antt", "module": "native.List", "cut_at": "length-append", "drop": []},
  "level": 1,
  "techniques": ["induction", "path algebra"],
  "notes": ""
}
`

const goodStarter = `from Prim.Native.Nat use suc, zero, ℕ, ◌+◌
from native.List use length
from std.List use List, [], ◌++◌, ◌∷◌
from std.Path use ◌≡◌

mod _ {ℓ} {A : Type ℓ} where
  pub length-append : (s t : List A) → length (s ++ t) ≡ length s + length t
  length-append [] t = ?
  length-append (x ∷ xs) t = ?
`

const goodStatement = `from task.Proof use length-append
from Prim.Native.Nat use ℕ, ◌+◌
from native.List use length
from std.List use List, ◌++◌
from std.Path use ◌≡◌

mod _ {ℓ} {A : Type ℓ} where
  statement : (s t : List A) → length (s ++ t) ≡ length s + length t
  statement = length-append
`

const goodAnswer = `from Prim.Native.Nat use suc, zero, ℕ, ◌+◌
from native.List use length
from native.Nat use suc-add, zero-add
from std.List use List, [], ◌++◌, ◌∷◌
from std.Path use ap, refl, sym, ◌∙◌, ◌≡◌

mod _ {ℓ} {A : Type ℓ} where
  pub length-append : (s t : List A) → length (s ++ t) ≡ length s + length t
  length-append [] t = sym (zero-add (length t))
  length-append (x ∷ xs) t = ap suc (length-append xs t) ∙ sym (suc-add (length xs) (length t))
`

// writeTask writes a task folder named id under root with the given files.
func writeTask(t *testing.T, root, id string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func goodLibraryFiles() map[string]string {
	return map[string]string{
		FileJSON:      goodJSON,
		FileProof:     libHeader("the statement of length-append, with its proof removed") + goodStarter,
		FileStatement: libHeader("the statement of length-append, made a check of task.Proof") + goodStatement,
		FileAnswer:    libHeader("length-append and its proof, as a stand-alone module") + goodAnswer,
	}
}

const ownJSON = `{"id": "own-double", "title": "Doubling", "origin": "own", "name": "double-even",
 "level": 2, "techniques": ["induction", "helper lemma"], "notes": "induction on n"}
`

func goodOwnFiles() map[string]string {
	return map[string]string{
		FileJSON: ownJSON,
		FileDefs: ownHeader + "from Prim.Native.Nat use ℕ, ◌+◌\n\nabbrev pub double : ℕ → ℕ\ndouble n = n + n\n",
		FileProof: ownHeader + "from Prim.Native.Nat use ℕ\nfrom task.Defs use double\nfrom std.Path use ◌≡◌\n\n" +
			"pub double-even : (n : ℕ) →\n    double n ≡ double n\ndouble-even n = ?\n",
		FileStatement: ownHeader + "from task.Proof use double-even\nfrom task.Defs use double\n\nstatement : (n : ℕ) → double n ≡ double n\nstatement = double-even\n",
		FileAnswer:    ownHeader + "pub double-even : (n : ℕ) →\n    double n ≡ double n\ndouble-even n = refl\n",
	}
}

func lintOne(t *testing.T, id string, files map[string]string) []Problem {
	t.Helper()
	root := t.TempDir()
	writeTask(t, root, id, files)
	ps, err := Lint(root)
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func TestLintGoodTasks(t *testing.T) {
	if ps := lintOne(t, "list-length-append", goodLibraryFiles()); len(ps) != 0 {
		t.Errorf("good library task: %v", ps)
	}
	if ps := lintOne(t, "own-double", goodOwnFiles()); len(ps) != 0 {
		t.Errorf("good own task: %v", ps)
	}
}

// expect checks that the problems hold one at file:line whose text contains want, and no problem in a
// file other than those named in also.
func expect(t *testing.T, ps []Problem, file string, line int, want string) {
	t.Helper()
	for _, p := range ps {
		if p.File == file && (line == 0 || p.Line == line) && strings.Contains(p.What, want) {
			return
		}
	}
	t.Errorf("want a problem %s:%d containing %q; got:\n%s", file, line, want, join(ps))
}

func join(ps []Problem) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString("  " + p.String() + "\n")
	}
	return b.String()
}

func TestLintTaskJSON(t *testing.T) {
	const id = "list-length-append"
	const f = "tasks/" + id + "/task.json"
	cases := []struct {
		name    string
		replace [2]string
		line    int
		want    string
	}{
		{"origin", [2]string{`"origin": "library"`, `"origin": "lib"`}, 4, `set "origin" to "library" or "own"`},
		{"level", [2]string{`"level": 1`, `"level": 4`}, 7, `set "level" to 1, 2 or 3`},
		{"no techniques", [2]string{`["induction", "path algebra"]`, `[]`}, 8, "list at least one technique"},
		{"bad technique", [2]string{`"path algebra"`, `"magic"`}, 8, `replace the technique "magic"`},
		{"no title", [2]string{`"The length of an append"`, `""`}, 3, `give the task a "title"`},
		{"no name", [2]string{`"name": "length-append"`, `"name": ""`}, 5, `give the task a "name"`},
		{"third party", [2]string{`native/src/List.antt`, `native/src/Nat.antt`}, 6, "link into upstream's third_party folder"},
		{"laws", [2]string{`native/src/List.antt`, `native/src/Laws.antt`}, 6, "third_party"},
		{"examples", [2]string{`native/src/List.antt`, `native/src/OmegaExamples.antt`}, 6, "examples modules"},
		{"outside native", [2]string{`antt/lib/native/src/List.antt`, `antt/lib/src/List.antt`}, 6, "a path under antt/lib/native/src/"},
		{"module", [2]string{`"module": "native.List"`, `"module": "native.Lists"`}, 6, `set "library"."module" to "native.List"`},
		{"cut_at", [2]string{`"cut_at": "length-append"`, `"cut_at": ""`}, 6, `set "library"."cut_at"`},
		{"drop missing", [2]string{`, "drop": []`, ``}, 6, `add "library"."drop"`},
		{"unknown key", [2]string{`"notes": ""`, `"notes": "", "extra": 1`}, 1, "unknown field"},
		{"id", [2]string{`"id": "list-length-append"`, `"id": "list-other"`}, 1, "rename the folder or fix the id"},
		{"not json", [2]string{`{`, `[`}, 1, "one JSON object"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := goodLibraryFiles()
			if !strings.Contains(files[FileJSON], c.replace[0]) {
				t.Fatalf("the fixture has no %q", c.replace[0])
			}
			files[FileJSON] = strings.Replace(files[FileJSON], c.replace[0], c.replace[1], 1)
			expect(t, lintOne(t, id, files), f, c.line, c.want)
		})
	}
}

func TestLintLibraryMissing(t *testing.T) {
	files := goodLibraryFiles()
	files[FileJSON] = `{"id": "list-length-append", "title": "t", "origin": "library", "name": "length-append", "level": 1, "techniques": ["rw"], "notes": ""}` + "\n"
	ps := lintOne(t, "list-length-append", files)
	expect(t, ps, "tasks/list-length-append/task.json", 1, `add "library" with "file", "module", "cut_at" and "drop"`)
}

func TestLintOwnRules(t *testing.T) {
	files := goodOwnFiles()
	files[FileJSON] = strings.Replace(ownJSON, `"own-double"`, `"double"`, 1)
	expect(t, lintOne(t, "double", files), "tasks/double/task.json", 1, "rename the task to an id that starts with own-")

	files = goodOwnFiles()
	files[FileJSON] = strings.Replace(ownJSON, `"origin": "own",`, `"origin": "own", "library": {"file": "x", "module": "y", "cut_at": "z", "drop": []},`, 1)
	expect(t, lintOne(t, "own-double", files), "tasks/own-double/task.json", 1, `remove "library"`)

	files = goodLibraryFiles()
	files[FileJSON] = strings.Replace(goodJSON, `"list-length-append"`, `"own-length-append"`, 1)
	expect(t, lintOne(t, "own-length-append", files), "tasks/own-length-append/task.json", 2, "ids that start with own- are for own tasks")
}

func TestLintFiles(t *testing.T) {
	files := goodLibraryFiles()
	delete(files, FileAnswer)
	files[FileDefs] = libHeader("x") + "abbrev pub x : ℕ\nx = 1\n"
	files["notes.txt"] = "hi\n"
	ps := lintOne(t, "list-length-append", files)
	expect(t, ps, "tasks/list-length-append/answer.antt", 1, "add answer.antt")
	expect(t, ps, "tasks/list-length-append/Defs.antt", 1, "remove Defs.antt: only own tasks have one")
	expect(t, ps, "tasks/list-length-append/notes.txt", 1, "remove notes.txt")

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "own-empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	ps, err := Lint(root)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, ps, "tasks/own-empty/task.json", 1, "add task.json")
	expect(t, ps, "tasks/own-empty/Proof.antt", 1, "add Proof.antt")
}

func TestLintHeaders(t *testing.T) {
	const p = "tasks/list-length-append/Proof.antt"
	cases := []struct {
		name string
		edit func(string) string
		line int
		want string
	}{
		{"copyright", func(s string) string { return strings.Replace(s, "Anthropic PBC", "Someone", 1) }, 1, "-- Copyright 2026 Anthropic PBC"},
		{"spdx", func(s string) string { return strings.Replace(s, "Apache-2.0", "MIT", 1) }, 2, "SPDX-License-Identifier: Apache-2.0"},
		{"changed file", func(s string) string { return strings.Replace(s, "src/List.antt at", "src/Bool.antt at", 1) }, 3, "lib/native/src/List.antt at upstream commit 3237c14."},
		{"changed commit", func(s string) string { return strings.Replace(s, "3237c14.", "3237c15.", 1) }, 3, "Changed by chartless"},
		{"changed empty what", func(s string) string {
			return strings.Replace(s, "the statement of length-append, with its proof removed", " ", 1)
		}, 3, "Changed by chartless"},
		{"canary", func(s string) string { return strings.Replace(s, Canary, "00000000", 1) }, 4, CanaryLine},
		{"blank after header", func(s string) string { return strings.Replace(s, Canary+"\n\n", Canary+"\n", 1) }, 5, "leave one blank line after the header"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := goodLibraryFiles()
			files[FileProof] = c.edit(files[FileProof])
			expect(t, lintOne(t, "list-length-append", files), p, c.line, c.want)
		})
	}

	// An own task with a library header.
	files := goodOwnFiles()
	files[FileAnswer] = libHeader("x") + "pub double-even : ℕ\ndouble-even = 1\n"
	ps := lintOne(t, "own-double", files)
	expect(t, ps, "tasks/own-double/answer.antt", 1, "-- Copyright 2026 Ravi Subedi")
	expect(t, ps, "tasks/own-double/answer.antt", 3, CanaryLine)
}

func TestLintTextFormat(t *testing.T) {
	const p = "tasks/list-length-append/answer.antt"
	cases := []struct {
		name string
		edit func(string) string
		line int
		want string
	}{
		{"crlf", func(s string) string { return strings.Replace(s, "\n", "\r\n", -1) }, 1, "LF alone"},
		{"no final newline", func(s string) string { return strings.TrimSuffix(s, "\n") }, 15, "end the file with a newline"},
		{"tab", func(s string) string { return strings.Replace(s, "  pub length-append", "\tpub length-append", 1) }, 13, "tab characters"},
		{"trailing space", func(s string) string { return strings.Replace(s, "◌≡◌\n", "◌≡◌ \n", 1) }, 10, "spaces at the end"},
		{"not utf-8", func(s string) string { return strings.Replace(s, "ℕ", "\xff", 1) }, 6, "UTF-8"},
		{"too big", func(s string) string { return s + "-- " + strings.Repeat("x", MaxFileSize) + "\n" }, 1, "shorten the file"},
		{"empty", func(string) string { return "" }, 1, "it is empty"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := goodLibraryFiles()
			files[FileAnswer] = c.edit(files[FileAnswer])
			expect(t, lintOne(t, "list-length-append", files), p, c.line, c.want)
		})
	}
	// task.json is held to the same format.
	files := goodLibraryFiles()
	files[FileJSON] = strings.Replace(goodJSON, "  \"level\"", "\t\"level\"", 1)
	expect(t, lintOne(t, "list-length-append", files), "tasks/list-length-append/task.json", 7, "tab characters")
}

func TestLintStatement(t *testing.T) {
	const p = "tasks/list-length-append/Statement.antt"
	files := goodLibraryFiles()
	files[FileStatement] = strings.Replace(files[FileStatement], "from task.Proof use length-append", "from task.Proof use other", 1)
	expect(t, lintOne(t, "list-length-append", files), p, 1, "add the line `from task.Proof use length-append`")

	files = goodLibraryFiles()
	files[FileStatement] = strings.Replace(files[FileStatement], "statement = length-append", "statement = other", 1)
	expect(t, lintOne(t, "list-length-append", files), p, 1, "add the line `statement = length-append`")

	// Several names on the import line, and the statement at the left margin, are fine.
	files = goodLibraryFiles()
	files[FileStatement] = strings.Replace(files[FileStatement], "from task.Proof use length-append", "from task.Proof use x, length-append, y", 1)
	if ps := lintOne(t, "list-length-append", files); len(ps) != 0 {
		t.Errorf("got %v", ps)
	}
}

func TestLintStarterProblemsAreReported(t *testing.T) {
	files := goodLibraryFiles()
	files[FileProof] = strings.Replace(files[FileProof], "length-append [] t = ?", "length-append [] t = refl", 1)
	expect(t, lintOne(t, "list-length-append", files), "tasks/list-length-append/Proof.antt", 13, "end the clause line with ` = ?`")
}

func TestLintSkipsFilesAndDotFolders(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, "list-length-append", goodLibraryFiles())
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("tasks\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if ps, err := Lint(root); err != nil || len(ps) != 0 {
		t.Errorf("got %v, %v", ps, err)
	}
	if _, err := Lint(filepath.Join(root, "missing")); err == nil {
		t.Errorf("want an error for a missing tasks folder")
	}
}

func TestProblemString(t *testing.T) {
	p := Problem{File: "tasks/a/Proof.antt", Line: 3, What: "fix it"}
	if p.String() != "tasks/a/Proof.antt:3: fix it" {
		t.Errorf("got %q", p.String())
	}
	ps := []Problem{{File: "b", Line: 2}, {File: "a", Line: 9}, {File: "a", Line: 1}}
	SortProblems(ps)
	if ps[0].File != "a" || ps[0].Line != 1 || ps[2].File != "b" {
		t.Errorf("sorted wrong: %v", ps)
	}
}
