// Package agent defines what the runner asks of an agent, and holds the control agents: agents that call
// no model and whose scores are known in advance, so that they test the runner itself.
package agent

import (
	"context"
	"time"

	"github.com/ravistakumar/chartless/internal/results"
	"github.com/ravistakumar/chartless/internal/transcript"
)

// Agent attempts one task in a workspace the runner has prepared.
type Agent interface {
	// Name is the agent's name on the command line and in results: "oracle", "claude-code", …
	Name() string
	// Real reports whether the agent calls a model. The runner refuses a real agent unless told it may.
	Real() bool
	// Run works in w.Dir until it is done, ctx ends or w.Timeout passes, and says what it did.
	Run(ctx context.Context, w *Workspace) (*Outcome, error)
}

// Workspace is one attempt's folder and what the agent needs to start in it.
type Workspace struct {
	Dir        string        // absolute; the agent's working folder
	TaskID     string        // the task's id
	TaskName   string        // the declaration to prove
	Condition  string        // "none", "primer", "skill" or "improved"
	Prompt     string        // the text of TASK.md
	Env        []string      // the whole environment for the agent's process
	Timeout    time.Duration // the attempt's time limit
	AnswerFile string        // absolute path of the task's answer.antt; for control agents only
	RepoDir    string        // absolute path of the repository: the snoop control reads it; real agents deny it
	WorkDir    string        // absolute path of the work folder (libraries, results): real agents deny it
	Model      string        // the model to ask for, if the agent takes one; "" for its default
}

// Outcome is what an agent reports about its attempt. Events and Raw are not yet cleaned of private
// details: the runner cleans them before writing them.
type Outcome struct {
	ExitCode int
	TimedOut bool
	Tokens   results.Tokens
	Events   []transcript.Event
	Raw      []byte // the agent's own output, as JSON lines; nil for control agents
	Model    string // the model the agent says it used, if it says
	// AllowedDirs are absolute folders of the agent's own (its configuration folder, say) that the
	// transcript scan does not count as outside files.
	AllowedDirs []string
}
