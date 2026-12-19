package task

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Problem is one thing lint found in a task, with what to do about it.
type Problem struct {
	File string // relative to the repository, with '/' separators: tasks/<id>/<file>
	Line int    // 1-based
	What string // what to fix, remedy first
}

// String formats the problem as tasks/<id>/<file>:<line>: <what to fix>.
func (p Problem) String() string { return fmt.Sprintf("%s:%d: %s", p.File, p.Line, p.What) }

// Techniques are the words a task's "techniques" may use (SPEC 4.2).
var Techniques = []string{
	"induction", "cases", "omega", "grind", "grind_qf", "simp", "rw", "path algebra", "absurd",
	"helper lemma", "unfolding", "bool", "bits", "div-mod", "lists",
}

// MaxFileSize is the most bytes a task file may hold.
const MaxFileSize = 64 << 10

// UpstreamShort is the upstream commit that library-task headers name.
const UpstreamShort = "3237c14"

// The header lines of task files (SPEC 4.1).
const (
	headerLibraryCopyright = "-- Copyright 2026 Anthropic PBC"
	headerOwnCopyright     = "-- Copyright 2026 Ravi Subedi"
	headerSPDX             = "-- SPDX-License-Identifier: Apache-2.0"
	headerChangedPrefix    = "-- Changed by chartless: "
	nativeSrc              = "antt/lib/native/src/"
)

// allowedFiles are the files a task folder may hold.
var allowedFiles = map[string]bool{FileJSON: true, FileProof: true, FileStatement: true, FileDefs: true, FileAnswer: true}

// Lint checks every task folder under tasksDir without the checker (SPEC 4): task.json, the files and
// their headers, the text format and the starter's shape. Problems name files as tasks/<folder>/<file>.
// The error is not nil only when tasksDir cannot be read.
func Lint(tasksDir string) ([]Problem, error) {
	entries, err := os.ReadDir(tasksDir)
	if err != nil {
		return nil, err
	}
	var out []Problem
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		out = append(out, LintTask(filepath.Join(tasksDir, e.Name()), "tasks/"+e.Name())...)
	}
	return out, nil
}

// LintTask checks the task folder dir. rel names the folder in problems, as tasks/<folder>.
func LintTask(dir, rel string) []Problem {
	l := &linter{dir: dir, rel: rel}
	l.run()
	return l.problems
}

type linter struct {
	dir, rel string
	problems []Problem
}

func (l *linter) add(file string, line int, format string, args ...any) {
	l.problems = append(l.problems, Problem{File: l.rel + "/" + file, Line: line, What: fmt.Sprintf(format, args...)})
}

func (l *linter) run() {
	entries, err := os.ReadDir(l.dir)
	if err != nil {
		l.add(FileJSON, 1, "make the task folder readable: %v", err)
		return
	}
	present := map[string]bool{}
	for _, e := range entries {
		name := e.Name()
		if name == ".DS_Store" {
			continue
		}
		if e.IsDir() || !allowedFiles[name] {
			l.add(name, 1, "remove %s: a task folder holds only task.json, Proof.antt, Statement.antt, answer.antt and, for an own task, Defs.antt", name)
			continue
		}
		if !e.Type().IsRegular() {
			l.add(name, 1, "make %s a plain file, not a link", name)
			continue
		}
		present[name] = true
	}

	t := l.task(present[FileJSON])
	for _, f := range []string{FileProof, FileStatement, FileAnswer} {
		if !present[f] {
			l.add(f, 1, "add %s: every task has Proof.antt, Statement.antt and answer.antt", f)
		}
	}
	origin := ""
	var lib *Library
	if t != nil {
		origin = t.Origin
		lib = t.Library
	}
	if present[FileDefs] && origin == OriginLibrary {
		l.add(FileDefs, 1, "remove Defs.antt: only own tasks have one")
	}
	for _, f := range []string{FileProof, FileStatement, FileDefs, FileAnswer} {
		if !present[f] {
			continue
		}
		data, ok := l.text(f)
		if !ok {
			continue
		}
		l.header(f, data, origin, lib)
		if t == nil || t.Name == "" {
			continue
		}
		switch f {
		case FileProof:
			if _, ps := ParseStarter(data, t.Name); len(ps) > 0 {
				for _, p := range ps {
					l.add(f, p.Line, "%s", p.What)
				}
			}
		case FileStatement:
			l.statement(data, t.Name)
		}
	}
}

// task reads and checks task.json. It returns the task as far as it could be read, or nil.
func (l *linter) task(present bool) *Task {
	if !present {
		l.add(FileJSON, 1, "add task.json: SPEC 4.2 says what it holds")
		return nil
	}
	data, ok := l.text(FileJSON)
	if !ok {
		return nil
	}
	lineOf := func(key string) int {
		re := regexp.MustCompile(`"` + regexp.QuoteMeta(key) + `"\s*:`)
		for i, line := range strings.Split(string(data), "\n") {
			if re.MatchString(line) {
				return i + 1
			}
		}
		return 1
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		l.add(FileJSON, 1, "fix task.json so that it is one JSON object: %v", err)
		return nil
	}
	t, err := Load(l.dir)
	if err != nil {
		l.add(FileJSON, 1, "%v", err)
		// Read it leniently to check the rest.
		t = &Task{}
		if json.Unmarshal(data, t) != nil {
			return nil
		}
		t.Dir = l.dir
	}

	switch t.Origin {
	case OriginLibrary:
		l.library(t, raw, lineOf)
		if strings.HasPrefix(t.ID, "own-") {
			l.add(FileJSON, lineOf("id"), "rename the task: ids that start with own- are for own tasks")
		}
	case OriginOwn:
		if _, ok := raw["library"]; ok {
			l.add(FileJSON, lineOf("library"), `remove "library": an own task has none`)
		}
		if !strings.HasPrefix(t.ID, "own-") {
			l.add(FileJSON, lineOf("id"), "rename the task to an id that starts with own-: it is an own task")
		}
	default:
		l.add(FileJSON, lineOf("origin"), `set "origin" to "library" or "own"`)
	}
	if strings.TrimSpace(t.Title) == "" {
		l.add(FileJSON, lineOf("title"), `give the task a "title"`)
	}
	if strings.TrimSpace(t.Name) == "" {
		l.add(FileJSON, lineOf("name"), `give the task a "name": the declaration to prove`)
	} else if strings.ContainsAny(t.Name, " \t()") {
		l.add(FileJSON, lineOf("name"), `set "name" to one AnTT name: %q has spaces or brackets`, t.Name)
	}
	if t.Level < 1 || t.Level > 3 {
		l.add(FileJSON, lineOf("level"), `set "level" to 1, 2 or 3`)
	}
	if len(t.Techniques) == 0 {
		l.add(FileJSON, lineOf("techniques"), `list at least one technique in "techniques": %s`, strings.Join(Techniques, ", "))
	}
	for _, w := range t.Techniques {
		if !isTechnique(w) {
			l.add(FileJSON, lineOf("techniques"), `replace the technique %q with one of: %s`, w, strings.Join(Techniques, ", "))
		}
	}
	return t
}

func isTechnique(w string) bool {
	for _, t := range Techniques {
		if t == w {
			return true
		}
	}
	return false
}

// library checks a library task's "library" object.
func (l *linter) library(t *Task, raw map[string]json.RawMessage, lineOf func(string) int) {
	libRaw, ok := raw["library"]
	if !ok || t.Library == nil {
		l.add(FileJSON, lineOf("origin"), `add "library" with "file", "module", "cut_at" and "drop": a library task says where it comes from`)
		return
	}
	var keys map[string]json.RawMessage
	if json.Unmarshal(libRaw, &keys) != nil {
		l.add(FileJSON, lineOf("library"), `make "library" an object with "file", "module", "cut_at" and "drop"`)
		return
	}
	for _, k := range []string{"file", "module", "cut_at", "drop"} {
		if _, ok := keys[k]; !ok {
			l.add(FileJSON, lineOf("library"), `add "library"."%s"`, k)
		}
	}
	lib := t.Library
	file := lib.File
	line := lineOf("file")
	switch {
	case !strings.HasPrefix(file, nativeSrc) || !strings.HasSuffix(file, ".antt") || path.Clean(file) != file:
		l.add(FileJSON, line, `set "library"."file" to a path under %s that ends in .antt`, nativeSrc)
	case file == nativeSrc+"Nat.antt" || file == nativeSrc+"Laws.antt":
		l.add(FileJSON, line, "choose another module: %s is a link into upstream's third_party folder, whose material is never copied", file)
	case strings.HasSuffix(file, "Examples.antt"):
		l.add(FileJSON, line, "choose another module: tasks never come from the examples modules (%s)", file)
	default:
		want := "native." + strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(file, nativeSrc), ".antt"), "/", ".")
		if lib.Module != want {
			l.add(FileJSON, lineOf("module"), `set "library"."module" to %q: it is the module of %s`, want, file)
		}
	}
	if strings.TrimSpace(lib.CutAt) == "" {
		l.add(FileJSON, lineOf("cut_at"), `set "library"."cut_at" to the declaration where the module is cut (normally the task's name)`)
	}
}

// text reads a task file and checks its format: size, UTF-8, LF line ends, a final newline, no tabs and
// no trailing spaces. ok is false when the file cannot be read.
func (l *linter) text(f string) (data []byte, ok bool) {
	data, err := os.ReadFile(filepath.Join(l.dir, f))
	if err != nil {
		l.add(f, 1, "make the file readable: %v", err)
		return nil, false
	}
	if len(data) > MaxFileSize {
		l.add(f, 1, "shorten the file: it has %d bytes, and a task file has at most %d", len(data), MaxFileSize)
	}
	if len(data) == 0 {
		l.add(f, 1, "write the file: it is empty")
		return data, true
	}
	if !utf8.Valid(data) {
		line := 1 + bytes.Count(data[:firstInvalid(data)], []byte("\n"))
		l.add(f, line, "save the file as UTF-8: this line holds bytes that are not UTF-8")
	}
	lines := strings.Split(string(data), "\n")
	crlf := 0
	for i, line := range lines {
		if strings.HasSuffix(line, "\r") {
			if crlf == 0 {
				l.add(f, i+1, "end every line with LF alone, not CR LF")
			}
			crlf++
			line = strings.TrimSuffix(line, "\r")
		}
		if strings.Contains(line, "\t") {
			l.add(f, i+1, "replace the tab characters with spaces")
		}
		if strings.TrimRight(line, " \t") != line {
			l.add(f, i+1, "remove the spaces at the end of the line")
		}
	}
	if data[len(data)-1] != '\n' {
		l.add(f, len(lines), "end the file with a newline")
	}
	return data, true
}

// firstInvalid returns the offset of the first byte that is not part of valid UTF-8.
func firstInvalid(data []byte) int {
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && size == 1 {
			return i
		}
		i += size
	}
	return len(data)
}

// header checks the header lines of an .antt task file (SPEC 4.1), then a blank line.
func (l *linter) header(f string, data []byte, origin string, lib *Library) {
	lines := strings.Split(string(data), "\n")
	var want []string
	switch origin {
	case OriginLibrary:
		want = []string{headerLibraryCopyright, headerSPDX, "", CanaryLine}
	case OriginOwn:
		want = []string{headerOwnCopyright, headerSPDX, CanaryLine}
	default:
		return // task.json's problem says what to fix
	}
	for i, w := range want {
		got := ""
		if i < len(lines) {
			got = lines[i]
		}
		if origin == OriginLibrary && i == 2 {
			l.changedLine(f, got, lib)
			continue
		}
		if got != w {
			l.add(f, i+1, "make line %d of the header read `%s`", i+1, w)
		}
	}
	if n := len(want); n < len(lines) && lines[n] != "" {
		l.add(f, n+1, "leave one blank line after the header")
	}
}

// changedLine checks a library task's third header line:
// -- Changed by chartless: <what>, from AnTT's lib/native/src/<File>.antt at upstream commit 3237c14.
func (l *linter) changedLine(f, got string, lib *Library) {
	src := "lib/native/src/<File>.antt"
	if lib != nil && strings.HasPrefix(lib.File, nativeSrc) {
		src = strings.TrimPrefix(lib.File, "antt/")
	}
	suffix := ", from AnTT's " + src + " at upstream commit " + UpstreamShort + "."
	want := headerChangedPrefix + "<what changed>" + suffix
	if !strings.HasPrefix(got, headerChangedPrefix) || !strings.HasSuffix(got, suffix) ||
		strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(got, headerChangedPrefix), suffix)) == "" {
		l.add(f, 3, "make line 3 of the header read `%s`", want)
	}
}

var (
	fromProofRe = regexp.MustCompile(`^\s*from task\.Proof use (.*)$`)
)

// statement checks that Statement.antt imports the target from task.Proof and states it.
func (l *linter) statement(data []byte, name string) {
	imported, stated := false, false
	stmt := "statement = " + name
	for _, line := range strings.Split(string(data), "\n") {
		if m := fromProofRe.FindStringSubmatch(line); m != nil {
			for _, item := range strings.Split(m[1], ",") {
				if strings.TrimSpace(item) == name {
					imported = true
				}
			}
		}
		if strings.TrimSpace(line) == stmt {
			stated = true
		}
	}
	if !imported {
		l.add(FileStatement, 1, "add the line `from task.Proof use %s`", name)
	}
	if !stated {
		l.add(FileStatement, 1, "add the line `%s` after the statement's signature", stmt)
	}
}

// SortProblems sorts problems by file, then line.
func SortProblems(ps []Problem) {
	sort.SliceStable(ps, func(i, j int) bool {
		if ps[i].File != ps[j].File {
			return ps[i].File < ps[j].File
		}
		return ps[i].Line < ps[j].Line
	})
}
