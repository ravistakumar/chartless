package library

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/ravistakumar/chartless/internal/task"
)

// minProofLine is the shortest line, in characters after spaces are collapsed, that the leak check looks for.
const minProofLine = 24

// collapse trims a line and turns each run of blanks into one space.
func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// proofLines returns the lines of the proofs in an AnTT file: in each declaration, every line below the
// signature that is no comment, no blank, no signature (a `where` helper's) and no lone `where`, comments
// taken out and blanks collapsed, of minProofLine characters or more. With name set, only that declaration's
// (the first of that name). A clause head alone on its line (`f a b =`, its body below) holds no proof, and
// the starter shows every clause head by design (`f a b = ?`), so such lines are left out.
func proofLines(src, name string) []string {
	ls := splitSource(src)
	var out []string
	done := false
	forEachDecl(parseFile(ls), nil, func(d *decl, _ []string) {
		if done || (name != "" && d.sig.name != name) {
			return
		}
		if name != "" {
			done = true
		}
		for _, part := range d.parts {
			for i := part.start; i < part.end; i++ {
				c := collapse(ls[i].code)
				if c == "" || c == "where" || c == "=" || strings.HasSuffix(c, " =") {
					continue
				}
				if _, sig := lineSignature(c); sig {
					continue
				}
				if utf8.RuneCountInString(c) >= minProofLine {
					out = append(out, c)
				}
			}
		}
	})
	return uniqueSorted(out)
}

// shownFile is a file that an agent sees, by its path in the workspace.
type shownFile struct {
	dest string // relative to the workspace root
	src  string // where it lies now
	cond string // the condition that shows it, "" for every condition
}

// lineCache keeps files' lines, read once.
type lineCache map[string][]string

func (c lineCache) lines(path string) ([]string, error) {
	if ls, ok := c[path]; ok {
		return ls, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	ls := strings.Split(string(data), "\n")
	for i := range ls {
		ls[i] = collapse(ls[i])
	}
	c[path] = ls
	return ls, nil
}

// leaksIn runs the leak check over the copies under root that state records (SPEC §4.4: no file that an agent
// sees in any condition holds the target's proof). It looks for the target's proof lines (its clauses in the
// upstream file, for a library task, and the proof lines of the task's answer.antt) in every file an agent
// sees: the task's library copy, the documents of every condition, and the task's own files; and for a
// declaration of the target's name in the documents, or one in the library copy that proves the statement
// (asked of the checker against the official copy).
func leaksIn(root string, st *preparedState, repo string, tasks []*task.Task, chk checker) ([]Leak, error) {
	leaks, _, err := leaksAndCitations(root, st, repo, tasks, chk)
	return leaks, err
}

// leaksAndCitations is leaksIn that also counts the declarations of a target's name in the library copies that
// it asked the checker about.
func leaksAndCitations(root string, st *preparedState, repo string, tasks []*task.Task, chk checker) ([]Leak, int, error) {
	cache := lineCache{}
	citations := 0
	var docs []shownFile
	seenDoc := map[string]bool{}
	for _, cond := range Conditions {
		ds, err := docsOf(filepath.Join(root, docsDir), repo, cond, st.Docs)
		if err != nil {
			if cond == "improved" {
				continue // no improved skill yet: nothing of it to check
			}
			return nil, 0, err
		}
		for _, d := range ds {
			key := d.Dest + "\x00" + d.Src
			if seenDoc[key] {
				continue
			}
			seenDoc[key] = true
			c := ""
			if d.Dest == skillDests[0] || d.Dest == skillDests[1] {
				c = cond
			}
			docs = append(docs, shownFile{dest: d.Dest, src: d.Src, cond: c})
		}
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].dest+docs[i].cond < docs[j].dest+docs[j].cond })

	var out []Leak
	for _, t := range tasks {
		ts, ok := st.Tasks[t.ID]
		if !ok {
			return nil, 0, fmt.Errorf("%w: task %s is new since prepare ran", ErrNotPrepared, t.ID)
		}
		proofs, err := targetProofLines(root, st, t)
		if err != nil {
			return nil, 0, err
		}
		shown, err := libraryFiles(filepath.Join(root, filepath.FromSlash(ts.Copy.AgentStd)))
		if err != nil {
			return nil, 0, err
		}
		shown = append(shown, docs...)
		for _, f := range []string{task.FileProof, task.FileStatement, task.FileDefs} {
			if _, err := os.Stat(t.Path(f)); err == nil {
				shown = append(shown, shownFile{dest: "src/" + f, src: t.Path(f)})
			}
		}
		for _, f := range shown {
			ls, err := cache.lines(f.src)
			if err != nil {
				return nil, 0, err
			}
			for i, l := range ls {
				if utf8.RuneCountInString(l) < minProofLine {
					continue
				}
				for _, p := range proofs {
					if strings.Contains(l, p) {
						out = append(out, Leak{Task: t.ID, File: f.dest, Line: i + 1, What: whereShown(f) + "a line of the proof of " + t.Name + ": " + clip(p)})
						break
					}
				}
			}
		}
		named, n, err := declarationsOf(t, ts, root, docs, chk)
		if err != nil {
			return nil, 0, err
		}
		citations += n
		out = append(out, named...)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Task != b.Task {
			return a.Task < b.Task
		}
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.What < b.What
	})
	return out, citations, nil
}

func whereShown(f shownFile) string {
	if f.cond != "" {
		return "the " + f.cond + " condition's skill holds "
	}
	return "it holds "
}

func clip(s string) string {
	if utf8.RuneCountInString(s) <= 80 {
		return s
	}
	r := []rune(s)
	return string(r[:77]) + "..."
}

// targetProofLines are the lines that give a task's proof away: the target's clauses upstream (library tasks)
// and the proof lines of its answer.
func targetProofLines(root string, st *preparedState, t *task.Task) ([]string, error) {
	var lines []string
	if t.Origin == task.OriginLibrary && t.Library != nil {
		rel, ok := moduleFile(filepath.Join(root, filepath.FromSlash(st.Base.OfficialStd), "native", "src"), "native", t.Library.Module)
		if ok {
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(st.Base.OfficialStd), "native", "src", filepath.FromSlash(rel)))
			if err != nil {
				return nil, err
			}
			lines = append(lines, proofLines(string(data), t.Name)...)
		}
	}
	if data, err := os.ReadFile(t.Path(task.FileAnswer)); err == nil {
		lines = append(lines, proofLines(string(data), "")...)
	}
	return uniqueSorted(lines), nil
}

// libraryFiles lists the files of a library copy as the workspace has them, under antt/lib.
func libraryFiles(std string) ([]shownFile, error) {
	var out []shownFile
	err := filepath.WalkDir(std, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(std, path)
		if err != nil {
			return err
		}
		out = append(out, shownFile{dest: "antt/lib/" + filepath.ToSlash(rel), src: path})
		return nil
	})
	return out, err
}

// declarationsOf finds declarations of the target's name that an agent sees: in the documents, any; in the
// library copy, a `pub` one that the agent could cite, if citing it proves the statement against the
// official copy.
func declarationsOf(t *task.Task, ts taskState, root string, docs []shownFile, chk checker) ([]Leak, int, error) {
	var out []Leak
	asked := 0
	for _, f := range docs {
		data, err := os.ReadFile(f.src)
		if err != nil {
			return nil, 0, err
		}
		for _, line := range declarationLines(f.dest, string(data), t.Name) {
			out = append(out, Leak{Task: t.ID, File: f.dest, Line: line, What: whereShown(f) + "a declaration of " + t.Name})
		}
	}
	std := filepath.Join(root, filepath.FromSlash(ts.Copy.AgentStd))
	for _, lib := range []struct{ name, src string }{{"std", filepath.Join(std, "src")}, {"native", filepath.Join(std, "native", "src")}} {
		files, err := listAntt(lib.src)
		if err != nil {
			return nil, 0, err
		}
		for _, f := range files {
			data, err := os.ReadFile(filepath.Join(lib.src, filepath.FromSlash(f)))
			if err != nil {
				return nil, 0, err
			}
			ls := splitSource(string(data))
			module := moduleOf(lib.name, f)
			var found []struct {
				line int
				path []string
			}
			walkItems(parseFile(ls), nil, func(it *item, path []string) {
				if it.kind == kindSig && it.name == t.Name && it.hasMark("pub") {
					found = append(found, struct {
						line int
						path []string
					}{it.start + 1, path})
				}
			})
			for _, c := range found {
				from := module
				if len(c.path) > 0 {
					from += "." + strings.Join(c.path, ".")
				}
				asked++
				cited, err := citationProves(t, ts, root, from, chk)
				if err != nil {
					return nil, 0, err
				}
				dest := "antt/lib/src/" + f
				if lib.name == "native" {
					dest = "antt/lib/native/src/" + f
				}
				if cited {
					out = append(out, Leak{Task: t.ID, File: dest, Line: c.line, What: fmt.Sprintf("a declaration of %s that proves the statement when cited (from %s use %s)", t.Name, from, t.Name)})
				}
			}
		}
	}
	return out, asked, nil
}

// declarationLines finds signatures of name in a document: an .antt file, or the code blocks of Markdown.
func declarationLines(dest, text, name string) []int {
	var out []int
	if strings.HasSuffix(dest, ".antt") {
		ls := splitSource(text)
		walkItems(parseFile(ls), nil, func(it *item, _ []string) {
			if it.kind == kindSig && it.name == name {
				out = append(out, it.start+1)
			}
		})
		return out
	}
	if !strings.HasSuffix(dest, ".md") {
		return nil
	}
	in := false
	depth := 0
	for i, l := range strings.Split(text, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			in = !in
			depth = 0
			continue
		}
		if !in {
			continue
		}
		code := stripComments(l, &depth)
		if n, ok := lineSignature(code); ok && n == name {
			out = append(out, i+1)
		}
	}
	return out
}

// citationProves asks the checker whether a proof file that only passes on `from` NAME proves the task's
// statement against the task's official copy: the agent could submit that.
func citationProves(t *task.Task, ts taskState, root, from string, chk checker) (bool, error) {
	if chk.path == "" {
		return true, nil // no checker to ask: count it
	}
	dir, err := os.MkdirTemp(root, ".leak-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	std := filepath.Join(root, filepath.FromSlash(ts.Copy.OfficialStd))
	proj, err := json.Marshal(map[string]any{
		"name":              "task",
		"mounts":            map[string]string{"std": std, "native": filepath.Join(std, "native")},
		"native-extensions": []string{"nat"},
	})
	if err != nil {
		return false, err
	}
	if err := writeFile(filepath.Join(dir, projectFile), proj); err != nil {
		return false, err
	}
	src := filepath.Join(dir, "src")
	if err := writeFile(filepath.Join(src, "Lib.antt"), []byte(t.LibText())); err != nil {
		return false, err
	}
	for _, f := range []string{task.FileStatement, task.FileDefs} {
		data, err := os.ReadFile(t.Path(f))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return false, err
		}
		if err := writeFile(filepath.Join(src, f), data); err != nil {
			return false, err
		}
	}
	if err := writeFile(filepath.Join(src, task.FileProof), []byte("pub from "+from+" use "+t.Name+"\n")); err != nil {
		return false, err
	}
	r, err := chk.report(src, "--allow-holes")
	if err != nil {
		return false, err
	}
	return r.Verdict == "accepted", nil
}
