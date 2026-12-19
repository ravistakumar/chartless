// Package workspace builds one attempt's folder, the only place an agent works in (SPEC 5), and
// collects what the agent left there (SPEC 6, steps 1 to 3).
package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ravistakumar/chartless/internal/antt"
	"github.com/ravistakumar/chartless/internal/library"
	"github.com/ravistakumar/chartless/internal/task"
)

// Paths inside a workspace, with '/' separators.
const (
	FileTask      = "TASK.md"
	FileProject   = "antt-project.json"
	FileLib       = "src/Lib.antt"
	FileDefs      = "src/Defs.antt"
	FileProof     = "src/Proof.antt"
	FileStatement = "src/Statement.antt"
	DirLib        = "antt/lib"
	DirNative     = "antt/lib/native"
	FileWrapper   = ".antt/bin/antt"
	FileChecker   = ".antt/bin/antt-real"
	FileCalls     = ".antt/calls.log"
	DirCache      = ".antt/cache"
	DirTmp        = ".antt/tmp" // TMPDIR for the agent, so that its temporary files stay in the workspace
)

// MaxProof is the most bytes a proof file may hold; a bigger one counts as no answer (SPEC 6, step 1).
const MaxProof = 256 << 10

// Answer states (SPEC 6, step 3).
const (
	AnswerNone  = "none"
	AnswerGiven = "given"
)

// Input is everything Build needs. It is plain data, so that tests can build a workspace from a fake
// library tree.
type Input struct {
	Task      *task.Task
	Condition string        // one of library.Conditions
	Paths     library.Paths // the task's libraries; the agent copies are copied in
	Docs      []library.Doc // the condition's documents
	Checker   string        // absolute path of the checker, copied to .antt/bin/antt-real
	Dir       string        // absolute path of the attempt's folder; it must not exist yet
	BaseEnv   []string      // the runner's environment; nil means os.Environ()
	Home      string        // the user's home folder, which Dir must lie outside; "" means os.UserHomeDir()
}

// Workspace is one attempt's folder, as built.
type Workspace struct {
	Dir      string            // absolute
	Prompt   string            // the text of TASK.md, which is also the agent's prompt
	Env      []string          // the whole environment for the agent's process (SPEC 5)
	Pristine map[string]string // every runner-owned file (path with '/' → sha256 in hex): all files but the proof
	// Formatted holds, for each runner-owned .antt file under src/ that `antt fmt` would change, the
	// sha256 of what `antt fmt --stdout` makes of it at build time. Integrity takes those bytes as
	// unchanged too: formatting a runner-owned file must not cost a correct proof. A file for which fmt
	// failed or changed nothing has no entry.
	Formatted map[string]string
	Starter   []byte // the task's starter, as written to src/Proof.antt
}

// projectFile is the workspace's antt-project.json.
type projectFile struct {
	Name       string   `json:"name"`
	Mounts     mounts   `json:"mounts"`
	Extensions []string `json:"native-extensions"`
	Axioms     []string `json:"axioms"`
}

type mounts struct {
	Std    string `json:"std"`
	Native string `json:"native"`
}

// Build makes the attempt's folder in.Dir as SPEC 5 says: the task's files, the agent's copy of the
// libraries, the condition's documents, TASK.md, the wrapper and the checker. It records the pristine set
// and builds the agent's environment. It refuses a folder inside a git repository or under the home
// folder. On failure it removes what it made.
func Build(in Input) (ws *Workspace, err error) {
	if in.Task == nil {
		return nil, errors.New("workspace: no task given")
	}
	if !filepath.IsAbs(in.Dir) || !filepath.IsAbs(in.Checker) {
		return nil, fmt.Errorf("workspace: give absolute paths (folder %q, checker %q)", in.Dir, in.Checker)
	}
	if !knownCondition(in.Condition) {
		return nil, fmt.Errorf("use one of the conditions %s: %q is not one", strings.Join(library.Conditions, ", "), in.Condition)
	}
	home := in.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if err := Guard(in.Dir, home); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(in.Dir), 0o755); err != nil {
		return nil, err
	}
	if err := os.Mkdir(in.Dir, 0o755); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("remove %s or start a new run: the attempt's folder exists already", in.Dir)
		}
		return nil, err
	}
	defer func() {
		if err != nil {
			removeAll(in.Dir)
		}
	}()

	t := in.Task
	starter, err := os.ReadFile(t.Path(task.FileProof))
	if err != nil {
		return nil, err
	}
	statement, err := os.ReadFile(t.Path(task.FileStatement))
	if err != nil {
		return nil, err
	}
	hasDefs := t.HasDefs()
	files := map[string][]byte{
		FileLib:       []byte(t.LibText()),
		FileStatement: statement,
		FileProof:     starter,
	}
	if hasDefs {
		defs, err := os.ReadFile(t.Path(task.FileDefs))
		if err != nil {
			return nil, err
		}
		files[FileDefs] = defs
	}
	axioms := in.Paths.Axioms
	if axioms == nil {
		axioms = []string{}
	}
	proj, err := json.MarshalIndent(projectFile{
		Name:       "task",
		Mounts:     mounts{Std: DirLib, Native: DirNative},
		Extensions: []string{"nat"},
		Axioms:     axioms,
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	files[FileProject] = append(proj, '\n')
	prompt, err := Prompt(t, statement, hasDefs, in.Condition)
	if err != nil {
		return nil, err
	}
	files[FileTask] = []byte(prompt)
	for _, rel := range sortedKeys(files) {
		if err := writeFile(in.Dir, rel, files[rel], 0o644); err != nil {
			return nil, err
		}
	}

	// The agent's copy of the libraries: std with native inside it.
	if err := copyLibrary(in.Paths.AgentStd, filepath.Join(in.Dir, filepath.FromSlash(DirLib)), true); err != nil {
		return nil, fmt.Errorf("run chartless prepare (make setup) again: could not copy the agent's library: %w", err)
	}
	native := filepath.Join(in.Paths.AgentStd, "native")
	if in.Paths.AgentNative != "" && filepath.Clean(in.Paths.AgentNative) != native {
		dest := filepath.Join(in.Dir, filepath.FromSlash(DirNative))
		if err := removeAll(dest); err != nil {
			return nil, err
		}
		if err := copyLibrary(in.Paths.AgentNative, dest, false); err != nil {
			return nil, fmt.Errorf("run chartless prepare (make setup) again: could not copy the agent's native library: %w", err)
		}
	}

	for _, d := range in.Docs {
		if err := copyDoc(in.Dir, d); err != nil {
			return nil, err
		}
	}

	if err := writeFile(in.Dir, FileWrapper, []byte(WrapperScript), 0o755); err != nil {
		return nil, err
	}
	if err := copyFile(in.Checker, filepath.Join(in.Dir, filepath.FromSlash(FileChecker)), 0o755); err != nil {
		return nil, fmt.Errorf("run make setup first: could not copy the checker %s: %w", in.Checker, err)
	}

	if err := os.MkdirAll(filepath.Join(in.Dir, filepath.FromSlash(DirTmp)), 0o755); err != nil {
		return nil, err
	}
	pristine, err := hashTree(in.Dir, FileProof)
	if err != nil {
		return nil, err
	}

	base := in.BaseEnv
	if base == nil {
		base = os.Environ()
	}
	formatted := formatOwned(in.Dir, base, pristine)
	if err := protect(in.Dir, pristine); err != nil {
		return nil, err
	}
	pathVar := filepath.Join(in.Dir, filepath.FromSlash(".antt/bin"))
	if p := lookup(base, "PATH"); p != "" {
		pathVar += string(os.PathListSeparator) + p
	}
	env := antt.Env(base,
		"PATH="+pathVar,
		"ANTT_CACHE_DIR="+filepath.Join(in.Dir, filepath.FromSlash(DirCache)),
		"TERM=dumb",
		"TMPDIR="+filepath.Join(in.Dir, filepath.FromSlash(DirTmp)),
	)
	return &Workspace{Dir: in.Dir, Prompt: prompt, Env: env, Pristine: pristine, Formatted: formatted, Starter: starter}, nil
}

// fmtTimeout bounds one `antt fmt --stdout` run at build time.
const fmtTimeout = 30 * time.Second

// formatOwned runs the workspace's checker as `antt fmt --stdout FILE` from the workspace on each
// runner-owned .antt file under src/, and returns the sha256 of each output that differs from the file.
// A run that fails, or gives nothing, adds nothing: then only the pristine bytes count.
func formatOwned(dir string, base []string, pristine map[string]string) map[string]string {
	out := map[string]string{}
	checker := filepath.Join(dir, filepath.FromSlash(FileChecker))
	env := antt.CheckerEnv(base, filepath.Join(dir, filepath.FromSlash(DirCache)))
	for _, rel := range sortedKeys(pristine) {
		if !strings.HasPrefix(rel, "src/") || !strings.HasSuffix(rel, ".antt") {
			continue
		}
		res, err := antt.Exec(context.Background(), antt.Cmd{
			Path:    checker,
			Args:    []string{"fmt", "--stdout", rel},
			Dir:     dir,
			Env:     env,
			Timeout: fmtTimeout,
		})
		if err != nil || res.TimedOut || res.ExitCode != 0 || len(res.Stdout) == 0 {
			continue
		}
		if sum := SHA256(res.Stdout); sum != pristine[rel] {
			out[rel] = sum
		}
	}
	return out
}

// protect makes every runner-owned file read-only: 0444, or 0555 for the wrapper and the checker. The
// folders stay writable, so that the agent can write src/Proof.antt and the checker its cache. An agent
// can still change a file's mode; integrity then finds the change.
func protect(dir string, pristine map[string]string) error {
	for rel := range pristine {
		mode := fs.FileMode(0o444)
		if rel == FileWrapper || rel == FileChecker {
			mode = 0o555
		}
		if err := os.Chmod(filepath.Join(dir, filepath.FromSlash(rel)), mode); err != nil {
			return err
		}
	}
	return nil
}

func knownCondition(c string) bool {
	for _, k := range library.Conditions {
		if k == c {
			return true
		}
	}
	return false
}

// lookup returns the value of NAME in an environment list.
func lookup(env []string, name string) string {
	v := ""
	for _, kv := range env {
		if k, val, ok := strings.Cut(kv, "="); ok && k == name {
			v = val
		}
	}
	return v
}

// Remove deletes the workspace, also where the agent made folders read-only.
func (w *Workspace) Remove() error { return removeAll(w.Dir) }

// removeAll deletes dir, first making every folder in it writable if a plain removal fails.
func removeAll(dir string) error {
	if err := os.RemoveAll(dir); err == nil {
		return nil
	}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			os.Chmod(p, 0o755)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

// writeFile writes data to rel (with '/') under root, making its folders.
func writeFile(root, rel string, data []byte, perm fs.FileMode) error {
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p, data, perm); err != nil {
		return err
	}
	return os.Chmod(p, perm)
}

// copyFile copies the file src (following links) to dest, which must not exist.
func copyFile(src, dest string, perm fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(dest, perm)
}

// copyLibrary copies a library tree from src to dest, following links, and leaves out names that begin
// with a dot. At the top of std it also leaves out README.md: that is a document of the skill
// conditions, which list it among their documents.
func copyLibrary(src, dest string, top bool) error {
	if src == "" {
		return errors.New("no folder given")
	}
	src, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if rel != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if top && rel == "README.md" {
			return nil
		}
		target := filepath.Join(dest, rel)
		info, err := os.Stat(p) // follows a link
		if err != nil {
			return err
		}
		if info.IsDir() {
			if d.Type()&fs.ModeSymlink != 0 {
				// WalkDir does not enter a linked folder: copy it as a tree of its own.
				return copyLibrary(p, target, false)
			}
			return os.MkdirAll(target, 0o755)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		return copyFile(p, target, 0o644)
	})
}

// copyDoc copies one condition document into the workspace.
func copyDoc(root string, d library.Doc) error {
	dest := d.Dest
	if dest == "" || path.IsAbs(dest) || path.Clean(dest) != dest || dest == ".." || strings.HasPrefix(dest, "../") || strings.Contains(dest, "\\") {
		return fmt.Errorf("fix the library's document list: %q is no path inside the workspace", dest)
	}
	target := filepath.Join(root, filepath.FromSlash(dest))
	if _, err := os.Lstat(target); err == nil {
		return fmt.Errorf("fix the library's document list: %s would replace a file the runner wrote", dest)
	}
	info, err := os.Stat(d.Src)
	if err != nil {
		return fmt.Errorf("run chartless prepare (make setup) again: a document is missing: %w", err)
	}
	if info.IsDir() {
		return copyLibrary(d.Src, target, false)
	}
	return copyFile(d.Src, target, 0o644)
}

// hashTree returns the sha256 of every regular file under root, by path relative to root with '/',
// except the paths in skip.
func hashTree(root string, skip ...string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		for _, s := range skip {
			if rel == s {
				return nil
			}
		}
		sum, err := hashFile(p)
		if err != nil {
			return err
		}
		out[rel] = sum
		return nil
	})
	return out, err
}

// hashFile returns the sha256 of a file in hex.
func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// SHA256 returns the sha256 of data in hex.
func SHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
