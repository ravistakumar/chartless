package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ravistakumar/chartless/internal/agent"
	"github.com/ravistakumar/chartless/internal/results"
)

// ControlsRunID is the run id of the controls run on this platform (SPEC 8.1).
func ControlsRunID() string { return "controls-" + runtime.GOOS }

func cmdControls(ctx context.Context, a *app, args []string) error {
	c := findCommand("controls")
	fs := newFlagSet(c.name, a.stderr)
	outDir := fs.String("out", "", "the run folder (default <work>/results/controls-<goos>); a run already there is replaced")
	jobs := fs.Int("jobs", 4, "attempts at once")
	keep := fs.Bool("keep", false, "keep the attempt folders")
	timeout := fs.Duration("timeout", DefaultTimeout, "an attempt's time limit")
	rest, err := a.parse(c, fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError("run chartless controls -h to see its flags: it takes no arguments, and got %q", rest[0])
	}
	if *jobs < 1 {
		return usageError("give --jobs a number of 1 or more")
	}
	if *timeout <= 0 {
		return usageError("give --timeout a time above zero, such as 30m")
	}
	if err := a.resolve(); err != nil {
		return err
	}
	tasks, err := a.loadTasks()
	if err != nil {
		return err
	}
	runID := ControlsRunID()
	dir := *outDir
	if dir == "" {
		dir = filepath.Join(a.work, "results", runID)
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return err
	}
	conditions := []string{"none"}
	r, err := a.newRunner(ctx, tasks, conditions, runID)
	if err != nil {
		return err
	}
	r.keep, r.timeout, r.several = *keep, *timeout, true
	if err := replaceRun(dir); err != nil {
		return err
	}
	if r.store, err = results.Create(dir, a.cleanConfig()); err != nil {
		return err
	}
	meta := r.runMeta("controls", conditions, tasks, 1)
	meta.Control = true
	meta.Note = "every control agent once on every task"
	if err := r.store.WriteRun(meta); err != nil {
		return err
	}

	var js []job
	for _, ag := range agent.Controls() {
		for _, t := range tasks {
			js = append(js, job{agent: ag, task: t, condition: "none", n: 1})
		}
	}
	a.progress("controls: %d attempts, %d controls on %d tasks, results in %s", len(js), len(agent.ControlNames), len(tasks), dir)
	ds, runErr := r.runAll(ctx, js, *jobs)
	meta.Finished = a.now().UTC().Format(time.RFC3339)
	if runErr != nil {
		meta.Note += "; stopped before it was done"
	}
	if err := r.store.WriteRun(meta); err != nil {
		return err
	}
	if runErr != nil {
		if errors.Is(runErr, context.Canceled) || errors.Is(runErr, context.DeadlineExceeded) {
			return cannotTell("run chartless controls again: it stopped before it was done")
		}
		return cannotTell("%v\nthe controls run stopped before it was done", runErr)
	}

	// One line per control, then the verdict on them all.
	notAsExpected := 0
	for _, name := range agent.ControlNames {
		e, _ := agent.Expected(name)
		solved, total := 0, 0
		var problems []string
		for _, d := range ds {
			if d.job.agent.Name() != name || d.attempt == nil {
				continue
			}
			total++
			v := d.attempt.Verdicts[len(d.attempt.Verdicts)-1]
			ok, why := e.Check(d.attempt, v)
			if ok {
				solved++
			}
			if d.agentErr != nil {
				why = append(why, "the control failed: "+d.agentErr.Error())
			}
			for _, w := range why {
				problems = append(problems, d.job.task.ID+": "+w)
			}
		}
		if len(problems) == 0 {
			a.out("%-12s%d/%d solved, as expected", name, solved, total)
			continue
		}
		notAsExpected++
		shown := problems
		if len(shown) > 2 {
			shown = append(append([]string(nil), shown[:2]...), fmt.Sprintf("and %d more", len(problems)-2))
		}
		a.out("%-12s%d/%d solved, not as expected: %s", name, solved, total, strings.Join(shown, "; "))
		for _, p := range problems {
			a.progress("controls: %s %s", name, p)
		}
	}
	if notAsExpected > 0 {
		a.out("controls: %d not as expected", notAsExpected)
		return errSilent{code: ExitFailed}
	}
	a.out("controls: all as expected")
	return nil
}

// replaceRun makes dir ready for a new run: it removes the run already there, and refuses a folder that
// holds other files.
func replaceRun(dir string) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil
	}
	if _, err := os.Stat(filepath.Join(dir, results.FileRun)); err != nil {
		return usageError("give --out a new folder, or a run folder: %s holds files but no run.json", dir)
	}
	return results.RemoveRun(dir)
}
