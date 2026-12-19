// Package library prepares the AnTT libraries a task is checked against, from the pinned upstream
// sources: the official copy (unchanged, links resolved) for the runner's verdict, and the agent's copy,
// with every proof removed, for the agent to read and check against. For a library task both copies are
// cut before the task's target. It also gathers each condition's documents and checks that nothing an
// agent sees gives a target's proof away.
//
// This file is the contract between the library package and its callers. Its exported names and their
// meaning are fixed; their bodies are the library package's own.
package library

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ravistakumar/chartless/internal/task"
	"github.com/ravistakumar/chartless/internal/upstream"
)

// Conditions are the four conditions, in the order the results page lists them.
var Conditions = []string{"none", "primer", "skill", "improved"}

// Options for Prepare.
type Options struct {
	Repo          string    // absolute path of the repository: tasks/, conditions/, upstream.lock, upstream.sha256
	Work          string    // absolute path of the work folder; "" means Repo/work
	Antt          string    // absolute path of the checker; "" means Work/bin/antt
	Log           io.Writer // progress lines; nil for none
	WriteManifest bool      // write upstream.sha256 from the files used, instead of checking against it
}

// ErrNotPrepared is returned, wrapped, by ForTask and Docs when prepare has not run or is out of date.
var ErrNotPrepared = errors.New("run chartless prepare (make setup) first")

// Prepare builds Work/lib, Work/docs and Work/prepared.json from Work/upstream, the sparse clone that
// scripts/setup.sh fetched at the commit upstream.lock pins. It checks every upstream file it uses against
// upstream.sha256, builds the official and agent copies (and each library task's cut), checks each copy
// with the checker, and runs the leak check. It fails with a message whose first line says what to do.
func Prepare(opts Options) error {
	return prepare(opts)
}

// Paths are the absolute folders of one task's two copies of the libraries. In each copy, native lies
// inside std (StdDir/native), as upstream lays them out, and native's project file mounts std as "..".
type Paths struct {
	OfficialStd    string   // std, unchanged; only the runner's verdict uses it
	OfficialNative string   // OfficialStd/native, cut for a library task
	AgentStd       string   // std with proofs removed: copy this folder whole to the workspace's antt/lib
	AgentNative    string   // AgentStd/native, cut for a library task, with proofs removed
	Axioms         []string // whole names of every axiom in AgentStd and AgentNative, sorted
}

// ForTask returns the prepared paths for the task with this id. It fails, wrapping ErrNotPrepared, when
// Work/prepared.json is missing or older than the task's files.
func ForTask(work, taskID string) (Paths, error) {
	work = resolveWork(work)
	st, err := readState(work)
	if err != nil {
		return Paths{}, err
	}
	ts, ok := st.Tasks[taskID]
	if !ok {
		return Paths{}, fmt.Errorf("%w: task %s is new since prepare ran", ErrNotPrepared, taskID)
	}
	repo := fromWork(work, st.Repo)
	lock, err := upstream.ReadLock(filepath.Join(repo, upstream.LockFile))
	if err != nil {
		return Paths{}, err
	}
	if lock.Commit != st.Upstream {
		return Paths{}, fmt.Errorf("%w: upstream.lock pins %s, and prepare used %s", ErrNotPrepared, lock.Short(), short(st.Upstream))
	}
	h, err := taskHash(filepath.Join(repo, "tasks", taskID))
	if err != nil {
		return Paths{}, fmt.Errorf("%w: cannot read task %s: %v", ErrNotPrepared, taskID, err)
	}
	if h != ts.Hash {
		return Paths{}, fmt.Errorf("%w: the files of task %s changed since prepare ran", ErrNotPrepared, taskID)
	}
	p := ts.Copy.paths(work)
	for _, d := range []string{p.OfficialNative, p.AgentNative} {
		if _, err := os.Stat(filepath.Join(d, "antt-project.json")); err != nil {
			return Paths{}, fmt.Errorf("%w: %s is missing", ErrNotPrepared, d)
		}
	}
	return p, nil
}

func short(commit string) string {
	if len(commit) > 7 {
		return commit[:7]
	}
	return commit
}

// Doc is one document to copy into a workspace.
type Doc struct {
	Src  string // absolute path of the prepared file
	Dest string // path relative to the workspace root, with '/' separators
}

// Docs lists the documents a condition puts in the workspace (SPEC 5.1), skill files included. "none"
// has none.
func Docs(work, repo, condition string) ([]Doc, error) {
	if condition == "none" {
		return nil, nil
	}
	work = resolveWork(work)
	st, err := readState(work)
	if err != nil {
		return nil, err
	}
	return docsOf(filepath.Join(work, docsDir), resolveWork(repo), condition, st.Docs)
}

// Leak is something an agent would see that gives a task's proof away.
type Leak struct {
	Task string // the task's id
	File string // the file the agent would see, relative to the workspace root
	Line int    // 1-based
	What string // what was found
}

// Leaks runs the leak check over every task and every condition's documents. Prepare runs it too.
func Leaks(work, repo string) ([]Leak, error) {
	work, repo = resolveWork(work), resolveWork(repo)
	st, err := readState(work)
	if err != nil {
		return nil, err
	}
	tasks, err := task.LoadAll(filepath.Join(repo, "tasks"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	chk := checker{path: fromWork(work, st.AnttPath), cacheDir: filepath.Join(work, "cache", "prepare")}
	if _, err := os.Stat(chk.path); err != nil {
		return nil, fmt.Errorf("run make setup first: the checker %s is missing", chk.path)
	}
	if err := os.MkdirAll(chk.cacheDir, 0o755); err != nil {
		return nil, err
	}
	return leaksIn(work, st, repo, tasks, chk)
}
