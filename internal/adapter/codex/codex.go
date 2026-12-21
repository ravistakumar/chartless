// Package codex runs the Codex CLI, run headless with codex exec, as a real agent. It is built and unit-tested from the
// agent's documentation, and has not been run against a model.
//
// This file is the contract between the adapter and its callers. Its exported names and their meaning are
// fixed; their bodies are the adapter's own.
package codex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ravistakumar/chartless/internal/agent"
)

// Name is the agent's name on the command line and in results.
const Name = "codex"

// Options configure the adapter.
type Options struct {
	Binary   string // the agent's executable; "" means "codex" on PATH
	MaxTurns int    // the most turns, where the agent has such a limit; 0 for the adapter's default
}

// New returns the adapter as an agent.Agent.
func New(opts Options) agent.Agent {
	return &adapter{opts: opts}
}

type adapter struct {
	opts Options

	// For tests. Zero values mean the defaults.
	grace   time.Duration // from the interrupt at the time limit to the kill
	drain   time.Duration // how long to wait for the last output once the agent has ended
	tmpRoot string        // where the adapter makes its own folder; "" for the system's temporary folder

	mu        sync.Mutex
	versionOK bool // the executable's version was checked and is the pinned one
}

func (a *adapter) Name() string { return Name }

func (a *adapter) Real() bool { return true }

// Run starts `codex exec --json` in the workspace with the workspace-write sandbox and no network, web
// search off, a fresh CODEX_HOME that links to the user's sign-in for chartless, and a fresh HOME, gives
// it the prompt on standard input, and reads its JSON-lines output. Codex has no turn limit, so
// Options.MaxTurns is not used; the runner's time limit ends the attempt. See docs/adapters.md.
func (a *adapter) Run(ctx context.Context, w *agent.Workspace) (*agent.Outcome, error) {
	if err := checkWorkspace(w); err != nil {
		return nil, err
	}
	if strings.TrimSpace(w.Prompt) == "" {
		return nil, errors.New("write the task into the workspace's TASK.md: the prompt is empty")
	}
	base := baseEnv(w)
	login, err := loginFolder(base, w.Dir)
	if err != nil {
		return nil, err
	}
	name := a.opts.Binary
	if name == "" {
		name = "codex"
	}
	bin, err := lookPath(name, base, w.Dir)
	if err != nil {
		return nil, fmt.Errorf("install the Codex CLI %s first, or give the path of its executable: %w", pinnedVersion, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	root := a.tmpRoot
	if root == "" {
		root = os.TempDir()
	}
	if within(root, w.Dir) {
		return nil, fmt.Errorf("set TMPDIR to a folder outside the workspace: the adapter keeps its own files in %s, which must not be inside %s", root, w.Dir)
	}
	tmp, err := os.MkdirTemp(root, "chartless-codex-")
	if err != nil {
		return nil, fmt.Errorf("free some space in the temporary folder: %w", err)
	}
	defer os.RemoveAll(tmp)
	l, err := writeLayout(tmp, login, w.Prompt)
	if err != nil {
		return nil, fmt.Errorf("free some space in the temporary folder: %w", err)
	}
	env := buildEnv(base, w.Dir, l)
	if err := a.checkVersion(ctx, bin, env, tmp); err != nil {
		return nil, err
	}

	p := newExecParser()
	res, err := runProcess(ctx, procSpec{
		path:    bin,
		args:    buildArgs(w.Dir, w.Model),
		dir:     w.Dir,
		env:     env,
		stdin:   l.prompt,
		timeout: w.Timeout,
		grace:   a.grace,
		drain:   a.drain,
		onLine:  p.line,
	})
	if err != nil {
		return nil, fmt.Errorf("check that %s runs from a terminal: %w", bin, err)
	}

	// chartless never reads the sign-in file, so it cannot name its values: the redactor removes what
	// looks like a credential.
	red := newRedactor()
	return &agent.Outcome{
		ExitCode: res.exitCode,
		TimedOut: res.timedOut,
		Tokens:   p.tokens(),
		Events:   finishEvents(append(p.events, procEvents(res)...), red),
		Raw:      red.bytes(res.raw),
		Model:    red.string(p.model),
		// CODEX_HOME and the fresh HOME are the agent's own folders.
		AllowedDirs: []string{l.codexHome, l.home},
	}, nil
}

// checkVersion checks once per adapter that the executable is the pinned version.
func (a *adapter) checkVersion(ctx context.Context, bin string, env []string, dir string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.versionOK {
		return nil
	}
	v, err := toolVersion(ctx, bin, env, dir)
	if err != nil {
		return fmt.Errorf("check that the Codex CLI runs: %w", err)
	}
	if v != pinnedVersion {
		return fmt.Errorf("install the Codex CLI %s (found %s): the adapter is built from that version's documentation; "+
			"to move to another version, check the list in docs/adapters.md against it and change pinnedVersion in %s",
			pinnedVersion, v, filepath.Join("internal", "adapter", "codex"))
	}
	a.versionOK = true
	return nil
}
