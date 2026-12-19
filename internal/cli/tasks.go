package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ravistakumar/chartless/internal/library"
	"github.com/ravistakumar/chartless/internal/results"
	"github.com/ravistakumar/chartless/internal/task"
	"github.com/ravistakumar/chartless/internal/verdict"
)

func cmdTasks(ctx context.Context, a *app, args []string) error {
	c := findCommand("tasks")
	fs := newFlagSet(c.name, a.stderr)
	lint := fs.Bool("lint", false, "check the task files, without AnTT")
	check := fs.Bool("check", false, "check each task's answer and starter with AnTT, and look for leaks")
	jobs := fs.Int("jobs", 4, "tasks checked at once, with --check")
	rest, err := a.parse(c, fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError("run chartless tasks -h to see its flags: it takes no arguments, and got %q", rest[0])
	}
	if *lint && *check {
		return usageError("give --lint or --check, not both")
	}
	if *jobs < 1 {
		return usageError("give --jobs a number of 1 or more")
	}
	if err := a.resolve(); err != nil {
		return err
	}
	switch {
	case *lint:
		return a.lintTasks()
	case *check:
		return a.checkTasks(ctx, *jobs)
	}
	tasks, err := a.loadTasks()
	if err != nil {
		return err
	}
	for _, t := range tasks {
		a.out("%-34s %-7s %d  %s", t.ID, t.Origin, t.Level, t.Title)
	}
	return nil
}

// lintTasks runs the task lint (no AnTT) and prints one line per problem.
func (a *app) lintTasks() error {
	dir := filepath.Join(a.repo, "tasks")
	problems, err := task.Lint(dir)
	if err != nil {
		return failed("restore the tasks folder %s: %v", dir, err)
	}
	task.SortProblems(problems)
	n := 0
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				n++
			}
		}
	}
	for _, p := range problems {
		a.out("%s", p)
	}
	if len(problems) > 0 {
		return failed("fix the problems above: lint found %d in %d task(s)", len(problems), n)
	}
	a.out("lint: %d tasks, no problems", n)
	return nil
}

// taskCheck is the outcome of checking one task with AnTT.
type taskCheck struct {
	id       string
	problems []string
	err      error // the check could not be made
}

// checkTasks checks every task with AnTT (chartless tasks --check): the official verdict of the answer
// is accepted in both checks, the starter's first verdict is not accepted, and the answer checks against
// the agent's copy. Then no leak may be found.
func (a *app) checkTasks(ctx context.Context, jobs int) error {
	tasks, err := a.loadTasks()
	if err != nil {
		return err
	}
	checker, err := a.newChecker(ctx)
	if err != nil {
		return err
	}
	paths := map[string]library.Paths{}
	for _, t := range tasks {
		p, err := a.lib.ForTask(a.work, t.ID)
		if err != nil {
			return notPrepared(err)
		}
		paths[t.ID] = p
	}
	out := make([]taskCheck, len(tasks))
	var wg sync.WaitGroup
	sem := make(chan struct{}, jobs)
	for i, t := range tasks {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, t *task.Task) {
			defer wg.Done()
			defer func() { <-sem }()
			out[i] = checkTask(ctx, checker, t, paths[t.ID])
		}(i, t)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	failedTasks := map[string]bool{}
	unjudged := 0
	for _, tc := range out {
		switch {
		case tc.err != nil:
			unjudged++
			failedTasks[tc.id] = true
			a.out("FAIL %s: %v", tc.id, tc.err)
		case len(tc.problems) > 0:
			failedTasks[tc.id] = true
			a.out("FAIL %s: %s", tc.id, strings.Join(tc.problems, "; "))
		default:
			a.out("ok  %s", tc.id)
		}
	}
	leaks, err := a.lib.Leaks(a.work, a.repo)
	if err != nil {
		return notPrepared(err)
	}
	for _, l := range leaks {
		failedTasks[l.Task] = true
		a.out("FAIL %s: leak in %s:%d: %s", l.Task, l.File, l.Line, l.What)
	}
	if len(failedTasks) > 0 {
		msg := fmt.Sprintf("fix the tasks above: %d of %d failed", len(failedTasks), len(tasks))
		if len(leaks) > 0 {
			msg += fmt.Sprintf(", with %d leak(s)", len(leaks))
		}
		if unjudged > 0 {
			return cannotTell("%s; %d could not be checked", msg, unjudged)
		}
		return failed("%s", msg)
	}
	a.out("tasks: %d checked, all ok", len(tasks))
	return nil
}

// checkTask makes the three checks of one task.
func checkTask(ctx context.Context, c *verdict.Checker, t *task.Task, p library.Paths) taskCheck {
	tc := taskCheck{id: t.ID}
	answer, err := os.ReadFile(t.Path(task.FileAnswer))
	if err != nil {
		tc.err = err
		return tc
	}
	starter, err := os.ReadFile(t.Path(task.FileProof))
	if err != nil {
		tc.err = err
		return tc
	}
	v := c.Official(ctx, t, official(p), answer)
	if !v.Accepted() {
		why := "the answer's official verdict is " + v.First
		if v.NoCache != "" {
			why += ", without the cache " + v.NoCache
		}
		if v.Note != "" {
			why += " (" + v.Note + ")"
		}
		if v.First == results.VerdictError || v.First == results.VerdictTimeout {
			tc.err = errors.New(why)
			return tc
		}
		tc.problems = append(tc.problems, why)
	}
	s := c.Official(ctx, t, official(p), starter)
	switch s.First {
	case results.VerdictAccepted:
		tc.problems = append(tc.problems, "the starter's official verdict is accepted: it must leave something to prove")
	case results.VerdictError, results.VerdictTimeout:
		tc.err = fmt.Errorf("the starter could not be checked: %s %s", s.First, s.Note)
		return tc
	}
	word, note := c.AgentCopy(ctx, t, agentCopy(p), answer)
	switch word {
	case results.VerdictAccepted, verdict.AcceptedWithAxioms:
	case results.VerdictError, results.VerdictTimeout:
		tc.err = fmt.Errorf("the answer could not be checked against the agent's copy: %s %s", word, note)
	default:
		why := "the answer checks as " + word + " against the agent's copy"
		if note != "" {
			why += " (" + note + ")"
		}
		tc.problems = append(tc.problems, why)
	}
	return tc
}
