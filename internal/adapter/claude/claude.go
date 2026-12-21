// Package claude runs Claude Code, run headless with claude -p, as a real agent. It is built and unit-tested from the
// agent's documentation, and has not been run against a model.
//
// This file is the contract between the adapter and its callers. Its exported names and their meaning are
// fixed; their bodies are the adapter's own.
package claude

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
const Name = "claude-code"

// Options configure the adapter.
type Options struct {
	Binary   string // the agent's executable; "" means "claude" on PATH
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
	versionOK bool // the executable's version was checked and is new enough
}

func (a *adapter) Name() string { return Name }

func (a *adapter) Real() bool { return true }

// Run starts Claude Code headless in the workspace with a fresh, empty configuration folder, the user's
// sign-in token, the adapter's settings (no web tools, the shell sandbox with no network, no reads
// outside the workspace) and no MCP servers, and reads its stream-json output. See docs/adapters.md.
func (a *adapter) Run(ctx context.Context, w *agent.Workspace) (*agent.Outcome, error) {
	if err := checkWorkspace(w); err != nil {
		return nil, err
	}
	base := baseEnv(w)
	token, _ := envLookup(base, tokenVar)
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("run `claude setup-token` once and export " + tokenVar +
			" in the shell that starts chartless: each attempt uses a fresh, empty Claude Code configuration folder, " +
			"which is signed out (see docs/adapters.md)")
	}
	if err := checkPrompt(w.Prompt); err != nil {
		return nil, err
	}
	home, _ := envLookup(base, "HOME")
	if home != "" && filepath.Clean(home) != "/" && within(w.Dir, home) {
		return nil, fmt.Errorf("build the workspace outside the home folder: %s denies the agent every read under %s", Name, home)
	}
	name := a.opts.Binary
	if name == "" {
		name = "claude"
	}
	bin, err := lookPath(name, base, w.Dir)
	if err != nil {
		return nil, fmt.Errorf("install Claude Code first, or give the path of its executable: %w", err)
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
	tmp, err := os.MkdirTemp(root, "chartless-claude-")
	if err != nil {
		return nil, fmt.Errorf("free some space in the temporary folder: %w", err)
	}
	defer os.RemoveAll(tmp)
	var denied []string
	for _, d := range []string{w.RepoDir, w.WorkDir} {
		// A folder that holds the workspace cannot be denied: the agent would lose its own files.
		if d != "" && !within(w.Dir, d) {
			denied = append(denied, d)
		}
	}
	settings, err := settingsJSON(home, denied...)
	if err != nil {
		return nil, err
	}
	l, err := writeLayout(tmp, settings)
	if err != nil {
		return nil, fmt.Errorf("free some space in the temporary folder: %w", err)
	}
	env := buildEnv(base, w.Dir, l.configDir)
	if err := a.checkVersion(ctx, bin, env, tmp); err != nil {
		return nil, err
	}

	maxTurns := a.opts.MaxTurns
	if maxTurns <= 0 {
		maxTurns = defaultMaxTurns
	}
	p := &streamParser{}
	res, err := runProcess(ctx, procSpec{
		path:    bin,
		args:    buildArgs(w.Prompt, w.Model, maxTurns, l),
		dir:     w.Dir,
		env:     env,
		timeout: w.Timeout,
		grace:   a.grace,
		drain:   a.drain,
		onLine:  p.line,
	})
	if err != nil {
		return nil, fmt.Errorf("check that %s runs from a terminal: %w", bin, err)
	}

	red := newRedactor(token)
	return &agent.Outcome{
		ExitCode: res.exitCode,
		TimedOut: res.timedOut,
		Tokens:   p.tokens,
		Events:   finishEvents(append(p.events, procEvents(res)...), red),
		Raw:      red.bytes(res.raw),
		Model:    red.string(p.model),
		// The configuration folder is the agent's own: it keeps the session and saved tool output there.
		AllowedDirs: []string{l.configDir},
	}, nil
}

// checkVersion checks once per adapter that the executable is at least minVersion.
func (a *adapter) checkVersion(ctx context.Context, bin string, env []string, dir string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.versionOK {
		return nil
	}
	v, err := toolVersion(ctx, bin, env, dir)
	if err != nil {
		return fmt.Errorf("check that Claude Code runs: %w", err)
	}
	if compareVersions(v, minVersion) < 0 {
		return fmt.Errorf("update Claude Code to %s or later (found %s): older versions lack a setting that keeps the agent's reads in its workspace", minVersion, v)
	}
	a.versionOK = true
	return nil
}
