// Package cli is chartless's command line: prepare, tasks, run, controls, verdict, report, version and
// help (SPEC 9).
package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ravistakumar/chartless/internal/adapter/claude"
	"github.com/ravistakumar/chartless/internal/agent"
	"github.com/ravistakumar/chartless/internal/library"
	"github.com/ravistakumar/chartless/internal/transcript"
)

// Exit statuses (SPEC 9).
const (
	ExitDone       = 0 // done
	ExitFailed     = 1 // a check failed
	ExitUsage      = 2 // called incorrectly
	ExitCannotTell = 3 // could not tell: AnTT missing, setup not run, a limit met
)

// Env is what Main takes from the world outside. Tests fill it with fakes; a nil field means the real
// thing.
type Env struct {
	Stdout, Stderr io.Writer
	Getenv         func(string) string    // nil means os.Getenv
	Environ        func() []string        // the environment for checkers and agents; nil means os.Environ
	Getwd          func() (string, error) // nil means os.Getwd
	Home           string                 // the user's home folder; "" means os.UserHomeDir()
	User           string                 // the login name, for cleaning results; "" means the current user's
	Version        string                 // chartless's version; "" means "dev"
	Library        Library                // nil means the library package
	Agent          func(name string) agent.Agent
	Now            func() time.Time
	VerdictTimeout time.Duration // per check; 0 means verdict.DefaultTimeout
}

// exitError is an error with the exit status it calls for. Its message's first line says what to do.
type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

func usageError(format string, args ...any) error {
	return &exitError{code: ExitUsage, msg: fmt.Sprintf(format, args...)}
}

func failed(format string, args ...any) error {
	return &exitError{code: ExitFailed, msg: fmt.Sprintf(format, args...)}
}

func cannotTell(format string, args ...any) error {
	return &exitError{code: ExitCannotTell, msg: fmt.Sprintf(format, args...)}
}

// errSilent ends a command with a status whose lines are already printed.
type errSilent struct{ code int }

func (e errSilent) Error() string { return "" }

// command is one subcommand.
type command struct {
	name    string
	usage   string // the synopsis line
	summary string // one line
	run     func(ctx context.Context, a *app, args []string) error
}

var commands []*command

func init() {
	commands = []*command{
		{"prepare", "chartless prepare [--write-manifest] [--work DIR]", "build work/lib, work/docs and work/prepared.json from work/upstream", cmdPrepare},
		{"tasks", "chartless tasks [--lint | --check [--jobs N]]", "list the tasks; --lint checks their files; --check checks their answers with AnTT", cmdTasks},
		{"run", "chartless run --agent NAME --condition C [--tasks ID,…|all] [--repeat N] [--jobs N] [--timeout D] [--out DIR] [--keep] [--allow-real-agent] [--model M]", "run an agent on the tasks and store the results", cmdRun},
		{"controls", "chartless controls [--out DIR] [--jobs N] [--keep]", "run every control agent once on every task, and check that each scores as it must", cmdControls},
		{"verdict", "chartless verdict [--check] RESULTS_DIR…", "check stored answers again on this platform", cmdVerdict},
		{"report", "chartless report [--out DIR] [--check]", "write docs/results.md and docs/results.json from results/", cmdReport},
		{"version", "chartless version", "print chartless's version", cmdVersion},
		{"help", "chartless help [COMMAND]", "say how to use chartless or one command", cmdHelp},
	}
}

func findCommand(name string) *command {
	for _, c := range commands {
		if c.name == name {
			return c
		}
	}
	return nil
}

// Main runs chartless with args (without the program name) and returns the exit status.
func Main(ctx context.Context, args []string, env *Env) int {
	a := newApp(env)
	g := &globals{}
	fs := newFlagSet("chartless", a.stderr)
	g.register(fs)
	if err := fs.Parse(args); err != nil {
		a.globals = g
		if errors.Is(err, flag.ErrHelp) {
			cmdHelp(ctx, a, nil)
			return ExitDone
		}
		fmt.Fprintf(a.stderr, "run chartless help to see the commands and flags: %v\n", err)
		return ExitUsage
	}
	rest := fs.Args()
	if len(rest) == 0 {
		fmt.Fprintln(a.stderr, "give a command: chartless help lists them")
		return ExitUsage
	}
	c := findCommand(rest[0])
	if c == nil {
		fmt.Fprintf(a.stderr, "run chartless help to see the commands: %q is not one\n", rest[0])
		return ExitUsage
	}
	a.globals = g
	err := c.run(ctx, a, rest[1:])
	return a.finish(err)
}

// finish prints err and returns its exit status.
func (a *app) finish(err error) int {
	if err == nil {
		return ExitDone
	}
	var silent errSilent
	if errors.As(err, &silent) {
		return silent.code
	}
	var ee *exitError
	if errors.As(err, &ee) {
		fmt.Fprintln(a.stderr, ee.msg)
		return ee.code
	}
	if errors.Is(err, context.Canceled) {
		fmt.Fprintln(a.stderr, "chartless: stopped before it was done")
		return ExitCannotTell
	}
	fmt.Fprintln(a.stderr, err)
	return ExitCannotTell
}

// app is one invocation's settings.
type app struct {
	env            *Env
	stdout, stderr io.Writer
	globals        *globals
	lib            Library
	now            func() time.Time

	// Set by resolve.
	repo, work, antt string
}

func newApp(env *Env) *app {
	if env == nil {
		env = &Env{}
	}
	a := &app{env: env, stdout: env.Stdout, stderr: env.Stderr, lib: env.Library, now: env.Now}
	if a.stdout == nil {
		a.stdout = os.Stdout
	}
	if a.stderr == nil {
		a.stderr = os.Stderr
	}
	if a.lib == nil {
		a.lib = realLibrary{}
	}
	if a.now == nil {
		a.now = time.Now
	}
	return a
}

func (a *app) getenv(k string) string {
	if a.env.Getenv != nil {
		return a.env.Getenv(k)
	}
	return os.Getenv(k)
}

func (a *app) environ() []string {
	if a.env.Environ != nil {
		return a.env.Environ()
	}
	return os.Environ()
}

func (a *app) version() string {
	if a.env.Version != "" {
		return a.env.Version
	}
	return "dev"
}

// tmpDir is $TMPDIR, or the system's temporary folder.
func (a *app) tmpDir() string {
	if t := a.getenv("TMPDIR"); t != "" {
		return filepath.Clean(t)
	}
	return os.TempDir()
}

func (a *app) home() string {
	if a.env.Home != "" {
		return a.env.Home
	}
	h, _ := os.UserHomeDir()
	return h
}

func (a *app) login() string {
	if a.env.User != "" {
		return a.env.User
	}
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	if u := a.getenv("USER"); u != "" {
		return u
	}
	return a.getenv("LOGNAME")
}

// cleanConfig names the private details to keep out of results.
func (a *app) cleanConfig() transcript.CleanConfig {
	return transcript.CleanConfig{Repo: a.repo, Work: a.work, TmpDir: a.tmpDir(), Home: a.home(), User: a.login(), Secrets: a.secrets()}
}

// secrets returns the credentials that an adapter hands to a real agent: Claude Code's sign-in token, when
// it is set. The adapter replaces it in the agent's own output. The cleaner replaces it in everything the
// runner stores, so that a token the agent wrote into its answer stays out of the results too.
func (a *app) secrets() []string {
	var out []string
	for _, name := range []string{claude.TokenVar} {
		if v := strings.TrimSpace(a.getenv(name)); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (a *app) progress(format string, args ...any) {
	fmt.Fprintf(a.stderr, format+"\n", args...)
}

func (a *app) out(format string, args ...any) {
	fmt.Fprintf(a.stdout, format+"\n", args...)
}

// globals are the flags every command takes.
type globals struct {
	repo, work, antt string
}

func (g *globals) register(fs *flag.FlagSet) {
	fs.StringVar(&g.repo, "repo", g.repo, "the repository, which holds tasks/ and upstream.lock (default: the current folder)")
	fs.StringVar(&g.work, "work", g.work, "the work folder (default: $CHARTLESS_WORK, else <repo>/work)")
	fs.StringVar(&g.antt, "antt", g.antt, "the checker (default: $CHARTLESS_ANTT, else <work>/bin/antt)")
}

// newFlagSet returns a flag set that prints nothing by itself: parse reports its errors.
func newFlagSet(name string, _ io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// parse parses a command's flags, with the global flags, and allows flags after the arguments. It
// returns the arguments.
func (a *app) parse(c *command, fs *flag.FlagSet, args []string) ([]string, error) {
	a.globals.register(fs)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "usage: %s\n", c.usage)
		fs.PrintDefaults()
	}
	var rest []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fs.SetOutput(a.stdout)
				fs.Usage()
				return nil, errSilent{code: ExitDone}
			}
			return nil, usageError("run chartless %s -h to see its flags: %v", c.name, err)
		}
		args = fs.Args()
		if len(args) == 0 {
			return rest, nil
		}
		if args[0] == "--" {
			return append(rest, args[1:]...), nil
		}
		rest = append(rest, args[0])
		args = args[1:]
	}
}

// resolve fills repo, work and antt from the flags, the environment and the current folder. The repository
// must hold tasks/ and upstream.lock.
func (a *app) resolve() error {
	repo := a.globals.repo
	if repo == "" {
		getwd := a.env.Getwd
		if getwd == nil {
			getwd = os.Getwd
		}
		wd, err := getwd()
		if err != nil {
			return err
		}
		repo = wd
	}
	var err error
	if a.repo, err = filepath.Abs(repo); err != nil {
		return err
	}
	for _, need := range []string{"tasks", "upstream.lock"} {
		if _, err := os.Stat(filepath.Join(a.repo, need)); err != nil {
			return usageError("run chartless in the chartless repository, or give --repo: %s has no %s", a.repo, need)
		}
	}
	work := a.globals.work
	if work == "" {
		work = a.getenv("CHARTLESS_WORK")
	}
	if work == "" {
		work = filepath.Join(a.repo, "work")
	}
	if a.work, err = filepath.Abs(work); err != nil {
		return err
	}
	checker := a.globals.antt
	if checker == "" {
		checker = a.getenv("CHARTLESS_ANTT")
	}
	if checker == "" {
		checker = filepath.Join(a.work, "bin", "antt")
	}
	a.antt, err = filepath.Abs(checker)
	return err
}

// needChecker fails when the checker is missing.
func (a *app) needChecker() error {
	info, err := os.Stat(a.antt)
	if err != nil || info.IsDir() {
		return cannotTell("run make setup first: the checker %s is missing", a.antt)
	}
	return nil
}

var commitLine = regexp.MustCompile(`^commit\s+([0-9a-f]{7,40})\s*$`)

// upstreamCommit reads the commit that upstream.lock pins: its line `commit <sha>`.
func (a *app) upstreamCommit() (string, error) {
	p := filepath.Join(a.repo, "upstream.lock")
	f, err := os.Open(p)
	if err != nil {
		return "", cannotTell("restore upstream.lock from the repository: %v", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if m := commitLine.FindStringSubmatch(strings.TrimSpace(sc.Text())); m != nil {
			return m[1], nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", cannotTell("fix upstream.lock: it has no line `commit <sha>`")
}

// notPrepared turns a library error into the right exit status.
func notPrepared(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if errors.Is(err, library.ErrNotPrepared) || strings.HasPrefix(msg, "run make setup") || strings.HasPrefix(msg, "run chartless prepare") {
		return cannotTell("%s", msg)
	}
	return failed("%s", msg)
}

func cmdVersion(ctx context.Context, a *app, args []string) error {
	fs := newFlagSet("version", a.stderr)
	rest, err := a.parse(findCommand("version"), fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError("run chartless version with no arguments")
	}
	a.out("chartless %s", a.version())
	return nil
}

func cmdHelp(ctx context.Context, a *app, args []string) error {
	if len(args) > 0 {
		c := findCommand(args[0])
		if c == nil {
			return usageError("run chartless help to see the commands: %q is not one", args[0])
		}
		a.out("usage: %s", c.usage)
		a.out("")
		a.out("%s.", strings.ToUpper(c.summary[:1])+c.summary[1:])
		if c.name != "help" && c.name != "version" {
			a.out("")
			a.out("chartless %s -h lists its flags. Every command also takes --repo DIR, --work DIR and --antt PATH.", c.name)
		}
		return nil
	}
	a.out("chartless measures whether a coding agent can learn AnTT, a proof language, from a skill.")
	a.out("")
	a.out("Commands:")
	for _, c := range commands {
		a.out("  %-9s %s", c.name, c.summary)
	}
	a.out("")
	a.out("Flags for every command:")
	a.out("  --repo DIR   the repository, which holds tasks/ and upstream.lock (default: the current folder)")
	a.out("  --work DIR   the work folder (default: $CHARTLESS_WORK, else <repo>/work)")
	a.out("  --antt PATH  the checker (default: $CHARTLESS_ANTT, else <work>/bin/antt)")
	a.out("")
	a.out("Exit status: 0 done, 1 a check failed, 2 called incorrectly, 3 could not tell.")
	a.out("chartless help COMMAND says more about one command.")
	return nil
}
