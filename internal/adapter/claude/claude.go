// Package claude runs Claude Code, run headless with claude -p, as a real agent. It is built and unit-tested from the
// agent's documentation, and has not been run against a model.
//
// This file is the contract between the adapter and its callers. Its exported names and their meaning are
// fixed; their bodies are the adapter's own.
package claude

import (
	"context"
	"errors"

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
}

func (a *adapter) Name() string { return Name }

func (a *adapter) Real() bool { return true }

func (a *adapter) Run(ctx context.Context, w *agent.Workspace) (*agent.Outcome, error) {
	return nil, errors.New(Name + ": not implemented yet")
}
