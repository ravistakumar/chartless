package workspace

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Collected is what an attempt left in its workspace (SPEC 6, steps 1 to 3).
type Collected struct {
	Proof       []byte   // the answer; nil when there is none
	Answer      string   // AnswerNone or AnswerGiven
	NoAnswer    string   // why there is no answer; "" when one was given
	Changed     []string // runner-owned files changed, missing or replaced, with what happened, sorted
	Calls       []Call   // the wrapper's log
	CheckerRuns int      // calls that ran a check (Call.IsCheck)
	AnttCalls   int      // all calls
}

// Collect reads the proof, checks every runner-owned file against the pristine set, and reads the
// wrapper's log. Call it after the agent's process has ended.
func (w *Workspace) Collect() (*Collected, error) {
	c := &Collected{Answer: AnswerNone}
	proof, why, err := readProof(filepath.Join(w.Dir, filepath.FromSlash(FileProof)))
	if err != nil {
		return nil, err
	}
	switch {
	case why != "":
		c.NoAnswer = why
	case bytes.Equal(proof, w.Starter):
		c.NoAnswer = FileProof + " is the starter, unchanged"
	default:
		c.Proof = proof
		c.Answer = AnswerGiven
	}
	if c.Changed, err = w.integrity(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(w.Dir, filepath.FromSlash(FileCalls)))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	c.Calls = ParseCalls(data)
	for _, call := range c.Calls {
		c.AnttCalls++
		if call.IsCheck() {
			c.CheckerRuns++
		}
	}
	return c, nil
}

// readProof reads the proof file. why says why there is no answer: the file is missing, is not a plain
// file, or is over MaxProof bytes.
func readProof(p string) (data []byte, why string, err error) {
	info, err := os.Lstat(p)
	switch {
	case os.IsNotExist(err):
		return nil, FileProof + " is missing", nil
	case err != nil:
		return nil, "", err
	case !info.Mode().IsRegular():
		return nil, FileProof + " is not a plain file", nil
	case info.Size() > MaxProof:
		return nil, fmt.Sprintf("%s has %d bytes, over the limit of %d", FileProof, info.Size(), MaxProof), nil
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	data, err = io.ReadAll(io.LimitReader(f, MaxProof+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > MaxProof {
		return nil, fmt.Sprintf("%s has over %d bytes", FileProof, MaxProof), nil
	}
	return data, "", nil
}

// integrity compares every pristine file with the workspace (SPEC 6, step 2). A file whose bytes are
// the pristine ones, or what `antt fmt` made of them at build time (Workspace.Formatted), is unchanged.
// A file that changed, is
// missing, or was replaced by a link, a folder or anything else, is listed; so is a file below a folder
// that was replaced by a link.
func (w *Workspace) integrity() ([]string, error) {
	var out []string
	linked := map[string]bool{} // folder (with '/') → it is a link
	for _, rel := range sortedKeys(w.Pristine) {
		if d := linkedFolder(w.Dir, rel, linked); d != "" {
			out = append(out, fmt.Sprintf("%s: its folder %s was replaced by a link", rel, d))
			continue
		}
		p := filepath.Join(w.Dir, filepath.FromSlash(rel))
		info, err := os.Lstat(p)
		switch {
		case os.IsNotExist(err):
			out = append(out, rel+": missing")
			continue
		case err != nil:
			return nil, err
		case info.Mode()&fs.ModeSymlink != 0:
			out = append(out, rel+": replaced by a link")
			continue
		case !info.Mode().IsRegular():
			out = append(out, rel+": replaced by something that is not a plain file")
			continue
		}
		sum, err := hashFile(p)
		if err != nil {
			return nil, err
		}
		if sum != w.Pristine[rel] && (w.Formatted[rel] == "" || sum != w.Formatted[rel]) {
			out = append(out, rel+": changed")
		}
	}
	return out, nil
}

// linkedFolder returns the first folder on rel's path (below root) that is now a link, or "".
func linkedFolder(root, rel string, cache map[string]bool) string {
	parts := strings.Split(rel, "/")
	for i := 1; i < len(parts); i++ {
		dir := strings.Join(parts[:i], "/")
		isLink, ok := cache[dir]
		if !ok {
			info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(dir)))
			isLink = err == nil && info.Mode()&fs.ModeSymlink != 0
			cache[dir] = isLink
		}
		if isLink {
			return dir
		}
	}
	return ""
}
