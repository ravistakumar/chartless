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
	"io"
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
	return errors.New("library.Prepare: not implemented yet")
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
	return Paths{}, errors.New("library.ForTask: not implemented yet")
}

// Doc is one document to copy into a workspace.
type Doc struct {
	Src  string // absolute path of the prepared file
	Dest string // path relative to the workspace root, with '/' separators
}

// Docs lists the documents a condition puts in the workspace (SPEC 5.1), skill files included. "none"
// has none.
func Docs(work, repo, condition string) ([]Doc, error) {
	return nil, errors.New("library.Docs: not implemented yet")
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
	return nil, errors.New("library.Leaks: not implemented yet")
}
