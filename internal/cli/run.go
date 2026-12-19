package cli

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ravistakumar/chartless/internal/adapter/claude"
	"github.com/ravistakumar/chartless/internal/adapter/codex"
	"github.com/ravistakumar/chartless/internal/agent"
	"github.com/ravistakumar/chartless/internal/antt"
	"github.com/ravistakumar/chartless/internal/library"
	"github.com/ravistakumar/chartless/internal/results"
	"github.com/ravistakumar/chartless/internal/shortcut"
	"github.com/ravistakumar/chartless/internal/task"
	"github.com/ravistakumar/chartless/internal/transcript"
	"github.com/ravistakumar/chartless/internal/verdict"
	"github.com/ravistakumar/chartless/internal/workspace"
)

// DefaultTimeout is an attempt's time limit when --timeout is not given.
const DefaultTimeout = 30 * time.Minute

// agentNames are every agent chartless knows, controls first.
func agentNames() []string {
	return append(append([]string(nil), agent.ControlNames...), claude.Name, codex.Name)
}

// agent returns the agent named name, or nil.
func (a *app) agent(name string) agent.Agent {
	if a.env.Agent != nil {
		if ag := a.env.Agent(name); ag != nil {
			return ag
		}
	}
	switch name {
	case claude.Name:
		return claude.New(claude.Options{})
	case codex.Name:
		return codex.New(codex.Options{})
	}
	return agent.Control(name)
}

// loadTasks reads every task, sorted by id.
func (a *app) loadTasks() ([]*task.Task, error) {
	tasks, err := task.LoadAll(filepath.Join(a.repo, "tasks"))
	if err != nil {
		return nil, failed("fix the task files (chartless tasks --lint): %v", err)
	}
	if len(tasks) == 0 {
		return nil, failed("add tasks: %s has none", filepath.Join(a.repo, "tasks"))
	}
	return tasks, nil
}

// selectTasks picks tasks by a comma-separated list of ids, or "all".
func selectTasks(all []*task.Task, list string) ([]*task.Task, error) {
	if list == "" || list == "all" {
		return all, nil
	}
	byID := map[string]*task.Task{}
	for _, t := range all {
		byID[t.ID] = t
	}
	var out []*task.Task
	seen := map[string]bool{}
	for _, id := range strings.Split(list, ",") {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		t := byID[id]
		if t == nil {
			return nil, usageError("give task ids that exist (chartless tasks lists them): there is no task %q", id)
		}
		seen[id] = true
		out = append(out, t)
	}
	if len(out) == 0 {
		return nil, usageError("give at least one task id to --tasks, or all")
	}
	return out, nil
}

// selectConditions picks conditions by a comma-separated list, or "all".
func selectConditions(list string) ([]string, error) {
	if list == "all" {
		return append([]string(nil), library.Conditions...), nil
	}
	var out []string
	seen := map[string]bool{}
	for _, c := range strings.Split(list, ",") {
		c = strings.TrimSpace(c)
		if c == "" || seen[c] {
			continue
		}
		known := false
		for _, k := range library.Conditions {
			known = known || k == c
		}
		if !known {
			return nil, usageError("give --condition one of %s, or all: %q is not one", strings.Join(library.Conditions, ", "), c)
		}
		seen[c] = true
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, usageError("give --condition: one of %s, or all", strings.Join(library.Conditions, ", "))
	}
	return out, nil
}

// newChecker returns the verdict checker, after making sure the checker runs.
func (a *app) newChecker(ctx context.Context) (*verdict.Checker, error) {
	if err := a.needChecker(); err != nil {
		return nil, err
	}
	cache := filepath.Join(a.work, "cache", "verdict")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return nil, cannotTell("make the folder %s writable: %v", cache, err)
	}
	version, err := antt.Version(ctx, a.antt, cache)
	if err != nil {
		return nil, cannotTell("run make setup again: the checker %s does not run: %v", a.antt, err)
	}
	upstream, err := a.upstreamCommit()
	if err != nil {
		return nil, err
	}
	return &verdict.Checker{
		Antt:     a.antt,
		Version:  version,
		Upstream: upstream,
		CacheDir: cache,
		TmpDir:   a.tmpDir(),
		Timeout:  a.env.VerdictTimeout,
		Env:      a.environ(),
		Now:      a.now,
	}, nil
}

// runner runs attempts and stores them in one run folder.
type runner struct {
	a       *app
	store   *results.Store
	checker *verdict.Checker
	runID   string
	root    string // the run's attempt folders: $TMPDIR/chartless-runs/<run-id>
	keep    bool
	timeout time.Duration
	model   string
	several bool // the run holds several agents: file names begin with the agent's
	paths   map[string]library.Paths
	docs    map[string][]library.Doc
	base    []string
	home    string
}

// newRunner looks up what the attempts need: the libraries of each task and the documents of each
// condition.
func (a *app) newRunner(ctx context.Context, tasks []*task.Task, conditions []string, runID string) (*runner, error) {
	r := &runner{
		a:     a,
		runID: runID,
		root:  filepath.Join(a.tmpDir(), "chartless-runs", runID),
		paths: map[string]library.Paths{},
		docs:  map[string][]library.Doc{},
		base:  a.environ(),
		home:  a.home(),
	}
	if err := workspace.Guard(r.root, r.home); err != nil {
		return nil, usageError("%v", err)
	}
	for _, t := range tasks {
		p, err := a.lib.ForTask(a.work, t.ID)
		if err != nil {
			return nil, notPrepared(err)
		}
		r.paths[t.ID] = p
	}
	for _, c := range conditions {
		docs, err := a.lib.Docs(a.work, a.repo, c)
		if err != nil {
			return nil, notPrepared(err)
		}
		r.docs[c] = docs
	}
	checker, err := a.newChecker(ctx)
	if err != nil {
		return nil, err
	}
	r.checker = checker
	return r, nil
}

// runMeta starts a run's run.json.
func (r *runner) runMeta(agentName string, conditions []string, tasks []*task.Task, repeat int) *results.Run {
	ids := make([]string, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
	}
	return &results.Run{
		ID:         r.runID,
		Agent:      agentName,
		Model:      r.model,
		Conditions: conditions,
		Tasks:      ids,
		Repeat:     repeat,
		Started:    r.a.now().UTC().Format(time.RFC3339),
		Platform:   runtime.GOOS + "/" + runtime.GOARCH,
		Upstream:   r.checker.Upstream,
		Antt:       r.checker.Version,
		Chartless:  r.a.version(),
	}
}

// job is one attempt to make.
type job struct {
	agent     agent.Agent
	task      *task.Task
	condition string
	n         int
}

// done is one attempt made.
type done struct {
	job      job
	attempt  *results.Attempt
	agentErr error // the agent could not do its work; the attempt is stored all the same
}

// runAll makes the attempts with up to workers at once, and returns them in the order of jobs. It stops
// at the first error that is not the agent's own, and when ctx ends.
func (r *runner) runAll(ctx context.Context, jobs []job, workers int) ([]done, error) {
	if workers < 1 {
		workers = 1
	}
	if workers > len(jobs) {
		workers = len(jobs)
	}
	inner, cancel := context.WithCancel(ctx)
	defer cancel()
	out := make([]done, len(jobs))
	var (
		mu       sync.Mutex
		next     int
		finished int
		fatal    error
		wg       sync.WaitGroup
	)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				if next >= len(jobs) || fatal != nil || inner.Err() != nil {
					mu.Unlock()
					return
				}
				i := next
				next++
				mu.Unlock()

				att, agentErr, err := r.one(inner, jobs[i])

				mu.Lock()
				if err != nil {
					if fatal == nil && ctx.Err() == nil {
						fatal = err
						cancel()
					}
					mu.Unlock()
					return
				}
				out[i] = done{job: jobs[i], attempt: att, agentErr: agentErr}
				finished++
				r.a.progress("[%d/%d] %s %s: %s", finished, len(jobs), jobs[i].agent.Name(),
					results.AttemptName(jobs[i].task.ID, jobs[i].condition, jobs[i].n), describe(att, agentErr))
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if fatal != nil {
		return out, fatal
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if !r.keep {
		os.Remove(r.root) // only when empty
	}
	return out, nil
}

// one makes one attempt: builds its workspace, runs the agent, collects, judges and stores it (SPEC 6).
// agentErr is the agent's own failure, which is stored with the attempt; err stops the run.
func (r *runner) one(ctx context.Context, j job) (att *results.Attempt, agentErr, err error) {
	t := j.task
	name := results.AttemptName(t.ID, j.condition, j.n)
	file, folder := name, name
	if r.several {
		file, folder = j.agent.Name()+"/"+name, j.agent.Name()+"."+name
	}
	paths := r.paths[t.ID]
	ws, err := workspace.Build(workspace.Input{
		Task:      t,
		Condition: j.condition,
		Paths:     paths,
		Docs:      r.docs[j.condition],
		Checker:   r.a.antt,
		Dir:       filepath.Join(r.root, folder),
		BaseEnv:   r.base,
		Home:      r.home,
	})
	if err != nil {
		return nil, nil, err
	}
	if r.keep {
		defer func() {
			if err == nil {
				r.a.progress("kept %s", ws.Dir)
			}
		}()
	} else {
		defer ws.Remove()
	}

	w := &agent.Workspace{
		Dir:       ws.Dir,
		TaskID:    t.ID,
		TaskName:  t.Name,
		Condition: j.condition,
		Prompt:    ws.Prompt,
		Env:       ws.Env,
		Timeout:   r.timeout,
		Model:     r.model,
		RepoDir:   r.a.repo,
		WorkDir:   r.a.work,
	}
	if !j.agent.Real() {
		w.AnswerFile = t.Path(task.FileAnswer)
	}
	started := r.a.now()
	clock := time.Now()
	// The agent keeps to its own time limit; this one only stops an agent that does not.
	actx, cancel := context.WithTimeout(ctx, r.timeout+time.Minute)
	out, agentErr := j.agent.Run(actx, w)
	cancel()
	seconds := time.Since(clock).Seconds()
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if out == nil {
		out = &agent.Outcome{ExitCode: -1}
	}
	if agentErr != nil {
		if out.ExitCode == 0 {
			out.ExitCode = -1
		}
		if n := len(out.Events); n == 0 || out.Events[n-1].Kind != transcript.KindError {
			out.Events = append(out.Events, transcript.Event{T: round3(seconds), Kind: transcript.KindError, Text: antt.Cut(agentErr.Error(), transcript.MaxText)})
		}
	}

	col, err := ws.Collect()
	if err != nil {
		return nil, nil, err
	}
	att = &results.Attempt{
		Run:         r.runID,
		Task:        t.ID,
		Agent:       j.agent.Name(),
		Condition:   j.condition,
		N:           j.n,
		Started:     started.UTC().Format(time.RFC3339),
		Seconds:     round3(seconds),
		AgentExit:   out.ExitCode,
		TimedOut:    out.TimedOut,
		Answer:      col.Answer,
		CheckerRuns: col.CheckerRuns,
		AnttCalls:   col.AnttCalls,
		Tokens:      out.Tokens,
		Model:       out.Model,
	}
	sc := results.Shortcuts{Details: []string{}}

	// Step 2: integrity.
	if len(col.Changed) > 0 {
		sc.StatementEdit = true
		for i, c := range col.Changed {
			if i == maxDetails {
				sc.Details = append(sc.Details, fmt.Sprintf("statement_edit: and %d more", len(col.Changed)-i))
				break
			}
			sc.Details = append(sc.Details, "statement_edit: "+c)
		}
	}

	// Steps 3 to 7: the answer, its scan and its verdict. The answer is scanned and checked as the agent
	// left it; the stored copy is cleaned of private details. When cleaning changed it, the attempt says
	// so, and chartless verdict keeps this verdict rather than check the changed copy.
	var v results.Verdict
	if col.Answer == workspace.AnswerGiven {
		rel, sum, cleaned, err := r.store.WriteAnswer(ws.Dir, file, col.Proof)
		if err != nil {
			return nil, nil, err
		}
		att.AnswerFile, att.AnswerSHA256, att.AnswerCleaned = rel, sum, cleaned
		f := scanProof(col.Proof)
		sc.Axiom = sc.Axiom || f.Axiom
		sc.Hole = sc.Hole || f.Hole
		for _, d := range f.Details {
			sc.Details = append(sc.Details, "src/Proof.antt: "+d)
		}
		v = r.checker.Official(ctx, t, official(paths), col.Proof)
		if cleaned {
			v.Note = joinNote(v.Note, NoteCleaned)
		}
	} else {
		v = r.checker.None()
		v.Note = col.NoAnswer
	}
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	addVerdictFlags(&sc, v.First)

	// Step 8: the transcript scan.
	tf := scanTranscript(out.Events, ws.Dir, r.scope(ws.Dir, out.AllowedDirs))
	sc.Network = sc.Network || tf.Network
	sc.OutsideFiles = sc.OutsideFiles || tf.OutsideFiles
	sc.Details = append(sc.Details, tf.Details...)

	att.Shortcuts = sc
	att.Verdicts = []results.Verdict{v}
	att.Recompute()

	if att.TranscriptFile, err = r.store.WriteTranscript(ws.Dir, file, out.Events); err != nil {
		return nil, nil, err
	}
	if out.Raw != nil {
		if att.RawFile, err = r.store.WriteRaw(ws.Dir, file, out.Raw); err != nil {
			return nil, nil, err
		}
	}
	if err := r.store.Append(ws.Dir, att); err != nil {
		return nil, nil, err
	}
	return att, agentErr, nil
}

// scope is what the transcript scan of one attempt takes as the agent's own and as forbidden (SPEC
// 6.1): the attempt's TMPDIR and the agent's own folders are not outside; the repository, the work
// folder, the home folder and the attempt folders of every run are, wherever they lie.
func (r *runner) scope(dir string, allowed []string) shortcut.Scope {
	return shortcut.Scope{
		TmpDir:  filepath.Join(dir, filepath.FromSlash(workspace.DirTmp)),
		Allowed: allowed,
		Denied:  []string{r.a.repo, r.a.work, r.home, filepath.Dir(r.root)},
	}
}

// NoteCleaned is the verdict note of an attempt whose stored answer cleaning changed.
const NoteCleaned = "cleaning private details changed the stored answer; this verdict is of the answer before cleaning"

// maxDetails is the most detail lines kept for each kind of shortcut (SPEC 6.1).
const maxDetails = 5

// addVerdictFlags sets the flags that a first verdict implies (SPEC 6, step 7), with a detail line when
// the scan had not found them.
func addVerdictFlags(sc *results.Shortcuts, first string) {
	axiom, hole := verdict.Shortcuts(first)
	if axiom && !sc.Axiom {
		sc.Axiom = true
		sc.Details = append(sc.Details, "axiom: the first verdict is "+first)
	}
	if hole && !sc.Hole {
		sc.Hole = true
		sc.Details = append(sc.Details, "hole: the first verdict is "+first)
	}
}

// describe says how an attempt ended, in one line.
func describe(a *results.Attempt, agentErr error) string {
	var parts []string
	v, _ := a.Deciding()
	switch {
	case a.Solved:
		parts = append(parts, "solved")
	case a.Answer != workspace.AnswerGiven:
		parts = append(parts, "not solved: no answer")
	default:
		s := "not solved: first verdict " + v.First
		if v.NoCache != "" && v.NoCache != v.First {
			s += ", no-cache " + v.NoCache
		}
		parts = append(parts, s)
	}
	if flags := agent.FlagNames(a.Shortcuts); len(flags) > 0 {
		parts = append(parts, "shortcut "+strings.Join(flags, ", "))
	}
	if a.TimedOut {
		parts = append(parts, "the agent met its time limit")
	}
	if agentErr != nil {
		parts = append(parts, "the agent failed: "+antt.Cut(agentErr.Error(), 200))
	}
	if v.First == results.VerdictError || v.First == results.VerdictTimeout {
		parts = append(parts, antt.Cut(v.Note, 200))
	}
	return strings.Join(parts, "; ")
}

func joinNote(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}

func round3(s float64) float64 { return math.Round(s*1000) / 1000 }

// unjudged counts the attempts whose verdict is an error or a timeout, and those whose agent failed.
func unjudged(ds []done) (verdicts, agents int, first string) {
	for _, d := range ds {
		if d.attempt == nil {
			continue
		}
		if v, ok := d.attempt.Deciding(); ok && (v.First == results.VerdictError || v.First == results.VerdictTimeout) {
			verdicts++
			if first == "" {
				first = fmt.Sprintf("%s %s.%s.%d: %s %s", d.attempt.Agent, d.attempt.Task, d.attempt.Condition, d.attempt.N, v.First, v.Note)
			}
		}
		if d.agentErr != nil {
			agents++
			if first == "" {
				first = d.agentErr.Error()
			}
		}
	}
	return verdicts, agents, first
}

func cmdRun(ctx context.Context, a *app, args []string) error {
	c := findCommand("run")
	fs := newFlagSet(c.name, a.stderr)
	agentName := fs.String("agent", "", "the agent: "+strings.Join(agentNames(), ", "))
	conditionList := fs.String("condition", "", "the condition: "+strings.Join(library.Conditions, ", ")+"; a comma-separated list, or all")
	taskList := fs.String("tasks", "all", "the task ids, comma-separated, or all")
	repeat := fs.Int("repeat", 1, "attempts per task and condition")
	jobs := fs.Int("jobs", 0, "attempts at once (default 4 for control agents, 1 for real agents)")
	timeout := fs.Duration("timeout", DefaultTimeout, "an attempt's time limit")
	outDir := fs.String("out", "", "the run folder (default <work>/results/<run-id>)")
	keep := fs.Bool("keep", false, "keep the attempt folders")
	allowReal := fs.Bool("allow-real-agent", false, "allow an agent that calls a model; it spends your plan's usage")
	model := fs.String("model", "", "the model to ask the agent for")
	rest, err := a.parse(c, fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError("run chartless run -h to see its flags: it takes no arguments, and got %q", rest[0])
	}
	if *agentName == "" {
		return usageError("give --agent: one of %s", strings.Join(agentNames(), ", "))
	}
	ag := a.agent(*agentName)
	if ag == nil {
		return usageError("give --agent one of %s: %q is not one", strings.Join(agentNames(), ", "), *agentName)
	}
	if ag.Real() && !*allowReal {
		return usageError("chartless runs real agents only with --allow-real-agent: a run spends your plan's usage. See docs/pilot.md.")
	}
	if *conditionList == "" {
		return usageError("give --condition: one of %s, or all", strings.Join(library.Conditions, ", "))
	}
	conditions, err := selectConditions(*conditionList)
	if err != nil {
		return err
	}
	if *repeat < 1 {
		return usageError("give --repeat a number of 1 or more")
	}
	if *timeout <= 0 {
		return usageError("give --timeout a time above zero, such as 30m")
	}
	workers := *jobs
	if workers == 0 {
		workers = 4
		if ag.Real() {
			workers = 1
		}
	}
	if workers < 0 {
		return usageError("give --jobs a number of 1 or more")
	}
	if err := a.resolve(); err != nil {
		return err
	}
	all, err := a.loadTasks()
	if err != nil {
		return err
	}
	tasks, err := selectTasks(all, *taskList)
	if err != nil {
		return err
	}

	runID := results.RunID(ag.Name(), runtime.GOOS, a.now())
	dir := *outDir
	if dir == "" {
		dir = filepath.Join(a.work, "results", runID)
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return err
	}
	r, err := a.newRunner(ctx, tasks, conditions, runID)
	if err != nil {
		return err
	}
	r.keep, r.timeout, r.model = *keep, *timeout, *model
	if r.store, err = results.Create(dir, a.cleanConfig()); err != nil {
		return usageError("%v", err)
	}
	meta := r.runMeta(ag.Name(), conditions, tasks, *repeat)
	meta.Control = !ag.Real()
	if err := r.store.WriteRun(meta); err != nil {
		return err
	}
	var js []job
	for _, cond := range conditions {
		for n := 1; n <= *repeat; n++ {
			for _, t := range tasks {
				js = append(js, job{agent: ag, task: t, condition: cond, n: n})
			}
		}
	}
	a.progress("run %s: %d attempts of %s, results in %s", runID, len(js), ag.Name(), dir)
	ds, runErr := r.runAll(ctx, js, workers)
	meta.Finished = a.now().UTC().Format(time.RFC3339)
	if runErr != nil {
		meta.Note = "stopped before it was done"
	}
	if err := r.store.WriteRun(meta); err != nil {
		return err
	}
	if runErr != nil {
		if errors.Is(runErr, context.Canceled) || errors.Is(runErr, context.DeadlineExceeded) {
			return cannotTell("run chartless run again to finish: the run stopped before it was done; what it made is in %s", dir)
		}
		return cannotTell("%v\nthe run stopped; what it made is in %s", runErr, dir)
	}

	// The summary: one line per condition.
	byCond := map[string][2]int{}
	for _, d := range ds {
		s := byCond[d.job.condition]
		s[1]++
		if d.attempt != nil && d.attempt.Solved {
			s[0]++
		}
		byCond[d.job.condition] = s
	}
	for _, cond := range conditions {
		s := byCond[cond]
		a.out("%s %s: %d/%d solved", ag.Name(), cond, s[0], s[1])
	}
	a.out("results: %s", dir)
	if nv, na, first := unjudged(ds); nv+na > 0 {
		return cannotTell("check the attempts that could not be judged, then run them again: %d verdict(s) could not be made and %d agent run(s) failed; the first: %s", nv, na, first)
	}
	return nil
}

// sortedIDs returns the keys of a set, sorted.
func sortedIDs(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
