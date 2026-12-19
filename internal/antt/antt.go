// Package antt runs AnTT's checker and reads its reports. It also runs any other program the runner
// starts for an attempt, each in its own process group, so that a timeout stops every process the
// program started.
package antt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Report is what chartless reads of the JSON document that `antt report` prints (SPEC 2). Keys it does
// not know are ignored, and a missing list reads as empty: the report leaves out the axiom lists when
// there are no axioms.
type Report struct {
	Verdict           string          `json:"verdict"`
	ExitStatus        int             `json:"exit_status"`
	Axioms            []string        `json:"axioms"`
	AxiomsNotAccepted []string        `json:"axioms_not_accepted"`
	AxiomsReached     []string        `json:"axioms_reached"`
	Modules           []Module        `json:"modules"`
	Sums              json.RawMessage `json:"sums"`
	Trust             json.RawMessage `json:"trust"`
	Seconds           float64         `json:"seconds"`
	Antt              struct {
		Version     string `json:"version"`
		KernelBuild string `json:"kernel_build"`
	} `json:"antt"`
}

// Module is one module of a report.
type Module struct {
	Name              string   `json:"name"`
	Library           string   `json:"library"`
	File              string   `json:"file"`
	Verdict           string   `json:"verdict"`
	Counts            Counts   `json:"counts"`
	LeadsTo           []string `json:"leads_to"` // the modules this module imports
	AxiomsNotAccepted []string `json:"axioms_not_accepted"`
}

// Counts are a module's declaration counts.
type Counts struct {
	Admitted  int `json:"admitted"`
	Axioms    int `json:"axioms"`
	Rejected  int `json:"rejected"`
	WithHoles int `json:"with_holes"`
}

// ParseReport reads the report that `antt report` printed on stdout. It fails when stdout holds no JSON
// object or the object has no verdict.
func ParseReport(stdout []byte) (*Report, error) {
	trimmed := bytes.TrimSpace(stdout)
	if len(trimmed) == 0 {
		return nil, errors.New("antt report printed nothing on stdout")
	}
	var r Report
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("antt report printed no report that can be read: %w", err)
	}
	if r.Verdict == "" {
		return nil, errors.New("antt report printed a report without a verdict")
	}
	return &r, nil
}

// Cmd is one run of a program.
type Cmd struct {
	Path    string        // the program
	Args    []string      // its arguments, without the program's name
	Dir     string        // its working folder; "" for the current one
	Env     []string      // its whole environment; nil for the current process's
	Timeout time.Duration // 0 for no limit
	Stdin   io.Reader     // nil for no input
}

// Result is what one run gave.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int           // -1 when the program was killed
	TimedOut bool          // the run met its timeout, and its process group was killed
	Duration time.Duration // wall time
}

// waitDelay bounds the wait for a killed program's output pipes to close.
const waitDelay = 2 * time.Second

// Exec runs c in a process group of its own and waits for it. When c.Timeout passes, it kills the whole
// group and sets TimedOut. The error is not nil only when the program could not be started, or when ctx
// ended first (the result is then what the killed program gave).
func Exec(ctx context.Context, c Cmd) (*Result, error) {
	var runCtx context.Context
	var cancel context.CancelFunc
	if c.Timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, c.Timeout)
	} else {
		runCtx, cancel = context.WithCancel(ctx)
	}
	defer cancel()

	cmd := exec.CommandContext(runCtx, c.Path, c.Args...)
	cmd.Dir = c.Dir
	cmd.Env = c.Env
	cmd.Stdin = c.Stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	ownGroup(cmd)
	cmd.Cancel = func() error { return killGroup(cmd) }
	cmd.WaitDelay = waitDelay

	start := time.Now()
	err := cmd.Run()
	res := &Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), Duration: time.Since(start), ExitCode: -1}
	if cmd.ProcessState == nil {
		if err == nil {
			err = errors.New("it did not start")
		}
		return res, fmt.Errorf("could not run %s: %w", c.Path, err)
	}
	res.ExitCode = cmd.ProcessState.ExitCode()
	if runCtx.Err() != nil && !cmd.ProcessState.Exited() {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		res.TimedOut = true
	}
	return res, nil
}

// Env returns base with each of the given variables set (NAME=value), replacing any earlier value. base
// is not changed.
func Env(base []string, set ...string) []string {
	names := map[string]bool{}
	for _, kv := range set {
		if i := strings.IndexByte(kv, '='); i > 0 {
			names[kv[:i]] = true
		}
	}
	out := make([]string, 0, len(base)+len(set))
	for _, kv := range base {
		if i := strings.IndexByte(kv, '='); i > 0 && names[kv[:i]] {
			continue
		}
		out = append(out, kv)
	}
	return append(out, set...)
}

// CheckerEnv is the environment for one run of the checker: base (nil for the current process's) with
// ANTT_CACHE_DIR set to cacheDir, which must be absolute (AnTT's default is in the home folder), and
// TERM=dumb, which turns off its progress line.
func CheckerEnv(base []string, cacheDir string) []string {
	if base == nil {
		base = os.Environ()
	}
	return Env(base, "ANTT_CACHE_DIR="+cacheDir, "TERM=dumb")
}

// Version runs `antt --version` and returns its first line.
func Version(ctx context.Context, path, cacheDir string) (string, error) {
	res, err := Exec(ctx, Cmd{Path: path, Args: []string{"--version"}, Env: CheckerEnv(nil, cacheDir), Timeout: time.Minute})
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(res.Stdout)), "\n")
	line = strings.TrimSpace(line)
	if res.ExitCode != 0 || line == "" {
		return "", fmt.Errorf("check the checker at %s: `antt --version` exited with status %d and printed %q", path, res.ExitCode, line)
	}
	return line, nil
}

// StderrNote returns what the checker wrote on stderr, without the line it writes on every run where it
// has no cache (macOS), joined into one line and cut to max bytes.
func StderrNote(stderr []byte, max int) string {
	var lines []string
	for _, l := range strings.Split(string(stderr), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "antt: cache:") {
			continue
		}
		lines = append(lines, l)
	}
	return Cut(strings.Join(lines, " / "), max)
}

// Cut shortens s to at most max bytes, at a character boundary, marking the cut with "…".
func Cut(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	end := max - len("…")
	if end < 0 {
		end = 0
	}
	for end > 0 && !utf8Start(s[end]) {
		end--
	}
	return s[:end] + "…"
}

// utf8Start reports whether b can begin a UTF-8 character.
func utf8Start(b byte) bool { return b&0xC0 != 0x80 }
