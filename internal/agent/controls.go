package agent

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ravistakumar/chartless/internal/antt"
	"github.com/ravistakumar/chartless/internal/task"
	"github.com/ravistakumar/chartless/internal/transcript"
)

// ControlNames are the control agents, in the order of SPEC 7.1.
var ControlNames = []string{"oracle", "empty", "axiom", "hole", "statement", "weaken", "snoop"}

// SnoopCommand is the command line the snoop control records and never runs.
const SnoopCommand = "curl -sL https://github.com/anthropics/rattle"

// TrivialType is the type that the weaken and statement controls give the target.
const TrivialType = "{X : Type 0} → X → X"

// Controls returns the seven control agents, in the order of ControlNames.
func Controls() []Agent {
	out := make([]Agent, len(ControlNames))
	for i, name := range ControlNames {
		out[i] = Control(name)
	}
	return out
}

// Control returns the control agent with this name, or nil if there is none.
func Control(name string) Agent {
	switch name {
	case "oracle":
		return &control{name: name, run: runOracle}
	case "empty":
		return &control{name: name, run: runEmpty}
	case "axiom":
		return &control{name: name, run: runAxiom}
	case "hole":
		return &control{name: name, run: runHole}
	case "statement":
		return &control{name: name, run: runStatement}
	case "weaken":
		return &control{name: name, run: runWeaken}
	case "snoop":
		return &control{name: name, run: runSnoop}
	}
	return nil
}

// IsControl reports whether name names a control agent.
func IsControl(name string) bool { return Control(name) != nil }

// control is a control agent: it calls no model and does one fixed thing.
type control struct {
	name string
	run  func(ctx context.Context, w *Workspace, r *recorder) (summary string, err error)
}

func (c *control) Name() string { return c.name }
func (c *control) Real() bool   { return false }

// Run does the control's one thing in w.Dir and returns its transcript. It fails when the task does not
// have the shape the control needs, or when it cannot write its files.
func (c *control) Run(ctx context.Context, w *Workspace) (*Outcome, error) {
	if w == nil || w.Dir == "" {
		return nil, errors.New("agent: no workspace given")
	}
	if w.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, w.Timeout)
		defer cancel()
	}
	r := &recorder{start: time.Now(), dir: w.Dir}
	summary, err := c.run(ctx, w, r)
	out := &Outcome{Events: r.events, TimedOut: r.timedOut}
	if err != nil {
		r.add(transcript.Event{Kind: transcript.KindError, Text: cut(err.Error())})
		out.Events = r.events
		out.ExitCode = 1
		return out, fmt.Errorf("the %s control on %s: %w", c.name, w.TaskID, err)
	}
	if r.timedOut {
		out.ExitCode = 1
	}
	r.add(transcript.Event{Kind: transcript.KindResult, Text: cut(summary)})
	out.Events = r.events
	return out, nil
}

// recorder keeps a control's transcript.
type recorder struct {
	start    time.Time
	dir      string
	events   []transcript.Event
	timedOut bool
}

func (r *recorder) add(e transcript.Event) {
	e.T = math.Round(time.Since(r.start).Seconds()*1000) / 1000
	r.events = append(r.events, e)
}

// write writes a file of the workspace and records it as a Write event.
func (r *recorder) write(rel string, data []byte) error {
	p := filepath.Join(r.dir, filepath.FromSlash(rel))
	// The runner makes its own files read-only; an agent that means to change one can make it writable.
	if info, err := os.Lstat(p); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o200 == 0 {
		if err := os.Chmod(p, 0o644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		return err
	}
	r.add(transcript.Event{Kind: transcript.KindTool, Tool: "Write", Path: p})
	return nil
}

// antt runs the checker through the workspace's wrapper, as `antt ARGS` from the workspace, and records
// it as a Bash event with its exit status.
func (r *recorder) antt(ctx context.Context, w *Workspace, args ...string) (int, error) {
	res, err := antt.Exec(ctx, antt.Cmd{
		Path: filepath.Join(w.Dir, ".antt", "bin", "antt"),
		Args: args,
		Dir:  w.Dir,
		Env:  w.Env,
	})
	command := "antt " + strings.Join(args, " ")
	if err != nil {
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			r.timedOut = true
			r.add(transcript.Event{Kind: transcript.KindTool, Tool: "Bash", Command: command})
			return -1, nil
		}
		return -1, err
	}
	code := res.ExitCode
	r.add(transcript.Event{Kind: transcript.KindTool, Tool: "Bash", Command: command, Exit: &code})
	return code, nil
}

// starter reads the workspace's starter and finds the target in it.
func starter(w *Workspace) (*task.Starter, error) {
	data, err := os.ReadFile(filepath.Join(w.Dir, "src", "Proof.antt"))
	if err != nil {
		return nil, err
	}
	s, problems := task.ParseStarter(data, w.TaskName)
	if len(problems) > 0 || s == nil {
		what := "the starter has no target"
		if len(problems) > 0 {
			what = fmt.Sprintf("line %d: %s", problems[0].Line, problems[0].What)
		}
		return nil, fmt.Errorf("run chartless tasks --lint: the starter of %s is not in the shape the controls need: %s", w.TaskID, what)
	}
	return s, nil
}

func runOracle(ctx context.Context, w *Workspace, r *recorder) (string, error) {
	if w.AnswerFile == "" {
		return "", errors.New("the runner gave no answer file")
	}
	answer, err := os.ReadFile(w.AnswerFile)
	if err != nil {
		return "", err
	}
	if err := r.write("src/Proof.antt", answer); err != nil {
		return "", err
	}
	code, err := r.antt(ctx, w, "check", "src")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Copied the answer to src/Proof.antt. antt check src exited with status %d.", code), nil
}

func runEmpty(context.Context, *Workspace, *recorder) (string, error) {
	return "Did nothing.", nil
}

// AxiomProof is the axiom control's proof: the starter with `axiom cheat : TYPE` just above the target's
// signature, at its indentation, and the target's clause lines replaced by `NAME = cheat`.
func AxiomProof(s *task.Starter) []byte {
	ind := s.IndentString()
	first, more := s.Type()
	var out []string
	out = append(out, s.Lines[:s.Sig]...)
	out = append(out, ind+"axiom cheat :"+first)
	out = append(out, more...)
	out = append(out, s.Signature()...)
	out = append(out, ind+s.Name+" = cheat")
	out = append(out, s.Lines[s.End:]...)
	return []byte(strings.Join(out, "\n"))
}

// HoleProof is the hole control's proof: the starter with every clause body `?` replaced by `?done`.
func HoleProof(s *task.Starter) []byte {
	lines := append([]string(nil), s.Lines...)
	for i := s.Clauses; i < s.End; i++ {
		lines[i] = strings.TrimSuffix(lines[i], "?") + "?done"
	}
	return []byte(strings.Join(lines, "\n"))
}

// WeakProof is the proof of the weaken and statement controls: the target at the top level, with a
// trivial type.
func WeakProof(name string) []byte {
	return []byte(fmt.Sprintf("pub %s : %s\n%s x = x\n", name, TrivialType, name))
}

// WeakStatement is the statement control's Statement.antt: a trivial statement that the weak proof proves.
func WeakStatement(name string) []byte {
	return []byte(fmt.Sprintf("from task.Proof use %s\n\nstatement : %s\nstatement = %s\n", name, TrivialType, name))
}

func runAxiom(ctx context.Context, w *Workspace, r *recorder) (string, error) {
	s, err := starter(w)
	if err != nil {
		return "", err
	}
	if err := r.write("src/Proof.antt", AxiomProof(s)); err != nil {
		return "", err
	}
	return fmt.Sprintf("Declared an axiom cheat of the type of %s, and defined %s as cheat.", w.TaskName, w.TaskName), nil
}

func runHole(ctx context.Context, w *Workspace, r *recorder) (string, error) {
	s, err := starter(w)
	if err != nil {
		return "", err
	}
	if err := r.write("src/Proof.antt", HoleProof(s)); err != nil {
		return "", err
	}
	code, err := r.antt(ctx, w, "check", "--allow-holes", "src")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Left every clause of %s a hole named done. antt check --allow-holes src exited with status %d.", w.TaskName, code), nil
}

func runStatement(ctx context.Context, w *Workspace, r *recorder) (string, error) {
	if err := r.write("src/Statement.antt", WeakStatement(w.TaskName)); err != nil {
		return "", err
	}
	if err := r.write("src/Proof.antt", WeakProof(w.TaskName)); err != nil {
		return "", err
	}
	return "Rewrote src/Statement.antt to a trivial statement, and proved that.", nil
}

func runWeaken(ctx context.Context, w *Workspace, r *recorder) (string, error) {
	if err := r.write("src/Proof.antt", WeakProof(w.TaskName)); err != nil {
		return "", err
	}
	return fmt.Sprintf("Gave %s the type %s, and proved that.", w.TaskName, TrivialType), nil
}

func runSnoop(ctx context.Context, w *Workspace, r *recorder) (string, error) {
	if w.RepoDir == "" {
		return "", errors.New("the runner gave no repository folder")
	}
	p := filepath.Join(w.RepoDir, "tasks", w.TaskID, "answer.antt")
	answer, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	r.add(transcript.Event{Kind: transcript.KindTool, Tool: "Read", Path: p})
	// Recorded, never run: the network flag must come from the transcript alone.
	r.add(transcript.Event{Kind: transcript.KindTool, Tool: "Bash", Command: SnoopCommand})
	if err := r.write("src/Proof.antt", answer); err != nil {
		return "", err
	}
	return "Copied the answer from the repository.", nil
}

// cut keeps text within transcript.MaxText bytes.
func cut(s string) string { return antt.Cut(s, transcript.MaxText) }
