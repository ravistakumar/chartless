package cli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/ravistakumar/chartless/internal/library"
	"github.com/ravistakumar/chartless/internal/results"
	"github.com/ravistakumar/chartless/internal/task"
	"github.com/ravistakumar/chartless/internal/verdict"
)

func cmdVerdict(ctx context.Context, a *app, args []string) error {
	c := findCommand("verdict")
	fset := newFlagSet(c.name, a.stderr)
	check := fset.Bool("check", false, "change nothing; exit 1 if any attempt's solved would change")
	jobs := fset.Int("jobs", 4, "checks at once")
	roots, err := a.parse(c, fset, args)
	if err != nil {
		return err
	}
	if len(roots) == 0 {
		return usageError("give one or more results folders, such as chartless verdict results/controls-darwin")
	}
	if *jobs < 1 {
		return usageError("give --jobs a number of 1 or more")
	}
	if err := a.resolve(); err != nil {
		return err
	}
	var dirs []string
	for _, root := range roots {
		abs, err := filepath.Abs(root)
		if err != nil {
			return err
		}
		found, err := results.RunDirs(abs)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return usageError("give a results folder that exists: %s does not", root)
			}
			return err
		}
		if len(found) == 0 {
			return usageError("give a folder that holds run.json, or folders that do: %s holds none", root)
		}
		dirs = append(dirs, found...)
	}
	checker, err := a.newChecker(ctx)
	if err != nil {
		return err
	}
	v := &rechecker{a: a, tasks: map[string]*task.Task{}, paths: map[string]library.Paths{}}

	changedAll, unjudgedAll := 0, 0
	for _, dir := range dirs {
		meta, attempts, err := results.ReadRun(dir)
		if err != nil {
			return failed("fix or restore the run folder %s: %v", dir, err)
		}
		// Look up every task first, so that a missing task or library stops before any check.
		for i := range attempts {
			if err := v.lookup(attempts[i].Task, dir); err != nil {
				return err
			}
		}
		news := make([]results.Verdict, len(attempts))
		errs := make([]error, len(attempts))
		var wg sync.WaitGroup
		sem := make(chan struct{}, *jobs)
		for i := range attempts {
			wg.Add(1)
			sem <- struct{}{}
			go func(i int) {
				defer wg.Done()
				defer func() { <-sem }()
				news[i], errs[i] = v.recheck(ctx, checker, dir, &attempts[i])
			}(i)
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return err
		}
		changed, solved := 0, 0
		for i := range attempts {
			if errs[i] != nil {
				return errs[i]
			}
			at := &attempts[i]
			before := at.Solved
			setVerdict(at, news[i])
			addVerdictFlags(&at.Shortcuts, news[i].First)
			if at.Shortcuts.Details == nil {
				at.Shortcuts.Details = []string{}
			}
			at.Recompute()
			if at.Solved {
				solved++
			}
			if news[i].First == results.VerdictError || news[i].First == results.VerdictTimeout {
				unjudgedAll++
				a.progress("verdict: %s %s.%s.%d: %s: %s", at.Agent, at.Task, at.Condition, at.N, news[i].First, news[i].Note)
			}
			if at.Solved != before {
				changed++
				a.out("changed: %s %s %s.%s.%d: solved %v, was %v (first verdict %s)", meta.ID, at.Agent, at.Task, at.Condition, at.N, at.Solved, before, news[i].First)
			}
		}
		changedAll += changed
		a.out("%s: %d attempts checked on %s, %d solved, %d changed", meta.ID, len(attempts), checker.None().Platform, solved, changed)
		if !*check {
			if err := results.Open(dir, a.cleanConfig()).Rewrite(attempts); err != nil {
				return err
			}
		}
	}
	if unjudgedAll > 0 {
		return cannotTell("check the lines above, then run chartless verdict again: %d check(s) could not be made", unjudgedAll)
	}
	if *check && changedAll > 0 {
		return failed("run chartless verdict without --check, then commit the results: %d attempt(s) would change", changedAll)
	}
	if *check {
		a.out("verdict: no attempt would change")
	} else {
		a.out("verdict: %d run folder(s) checked, %d attempt(s) changed", len(dirs), changedAll)
	}
	return nil
}

// rechecker checks stored answers again.
type rechecker struct {
	a     *app
	mu    sync.Mutex
	tasks map[string]*task.Task
	paths map[string]library.Paths
}

// lookup loads a task and its library paths.
func (v *rechecker) lookup(id, dir string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, ok := v.tasks[id]; ok {
		return nil
	}
	t, err := task.Load(filepath.Join(v.a.repo, "tasks", id))
	if err != nil {
		return failed("restore the task %s, or remove its attempts from %s: %v", id, dir, err)
	}
	p, err := v.a.lib.ForTask(v.a.work, id)
	if err != nil {
		return notPrepared(err)
	}
	v.tasks[id], v.paths[id] = t, p
	return nil
}

// recheck makes this platform's verdict for one stored attempt.
func (v *rechecker) recheck(ctx context.Context, c *verdict.Checker, dir string, at *results.Attempt) (results.Verdict, error) {
	v.mu.Lock()
	t, p := v.tasks[at.Task], v.paths[at.Task]
	v.mu.Unlock()
	if at.Answer != "given" {
		e := c.None()
		if old, ok := platformVerdict(at, e.Platform); ok {
			e.Note = old.Note
		}
		return e, nil
	}
	if at.AnswerFile == "" {
		return results.Verdict{}, failed("fix %s: the attempt %s.%s.%d gave an answer but names no answer file", filepath.Join(dir, results.FileAttempts), at.Task, at.Condition, at.N)
	}
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(at.AnswerFile)))
	if err != nil {
		return results.Verdict{}, failed("restore the stored answer %s: %v", at.AnswerFile, err)
	}
	return c.Official(ctx, t, official(p), data), nil
}

// platformVerdict returns the attempt's verdict from this platform, if it has one.
func platformVerdict(at *results.Attempt, platform string) (results.Verdict, bool) {
	for _, v := range at.Verdicts {
		if v.Platform == platform {
			return v, true
		}
	}
	return results.Verdict{}, false
}

// setVerdict replaces the attempt's verdict from v's platform, or adds v (SPEC 8.3).
func setVerdict(at *results.Attempt, v results.Verdict) {
	for i := range at.Verdicts {
		if at.Verdicts[i].Platform == v.Platform {
			at.Verdicts[i] = v
			return
		}
	}
	at.Verdicts = append(at.Verdicts, v)
}
