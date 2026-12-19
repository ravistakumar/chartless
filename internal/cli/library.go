package cli

import (
	"github.com/ravistakumar/chartless/internal/library"
	"github.com/ravistakumar/chartless/internal/shortcut"
	"github.com/ravistakumar/chartless/internal/transcript"
	"github.com/ravistakumar/chartless/internal/verdict"
)

// Library is what the commands need of the library package. Tests give a fake one.
type Library interface {
	Prepare(opts library.Options) error
	ForTask(work, taskID string) (library.Paths, error)
	Docs(work, repo, condition string) ([]library.Doc, error)
	Leaks(work, repo string) ([]library.Leak, error)
}

// realLibrary is the library package.
type realLibrary struct{}

func (realLibrary) Prepare(opts library.Options) error { return library.Prepare(opts) }
func (realLibrary) ForTask(work, id string) (library.Paths, error) {
	return library.ForTask(work, id)
}
func (realLibrary) Docs(work, repo, condition string) ([]library.Doc, error) {
	return library.Docs(work, repo, condition)
}
func (realLibrary) Leaks(work, repo string) ([]library.Leak, error) { return library.Leaks(work, repo) }

// The shortcut scans, as variables so that tests can use fakes.
var (
	scanProof      = shortcut.ScanProof
	scanTranscript = func(events []transcript.Event, ws string) shortcut.TranscriptFindings {
		return shortcut.ScanTranscript(events, ws)
	}
)

// official and agentCopy are the projects a task's verdicts mount.
func official(p library.Paths) verdict.Project {
	return verdict.Project{Std: p.OfficialStd, Native: p.OfficialNative}
}

func agentCopy(p library.Paths) verdict.Project {
	return verdict.Project{Std: p.AgentStd, Native: p.AgentNative, Axioms: p.Axioms}
}
