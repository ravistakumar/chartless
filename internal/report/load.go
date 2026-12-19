package report

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/ravistakumar/chartless/internal/results"
)

// runFolder is one run folder as read: its run.json and its attempts.
type runFolder struct {
	dir      string // absolute
	meta     results.Run
	attempts []results.Attempt
}

// load reads every run folder under the roots, each folder once, sorted by run id. A root that does not
// exist holds no runs. Two folders with the same run id, or one attempt stored twice, are errors: either
// would count attempts twice.
func load(roots []string) ([]runFolder, error) {
	seen := map[string]bool{}   // absolute folder → read
	byID := map[string]string{} // run id → absolute folder
	var out []runFolder
	for _, root := range roots {
		if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		dirs, err := results.RunDirs(root)
		if err != nil {
			return nil, fmt.Errorf("fix the results folder %s so that it can be read: %w", root, err)
		}
		for _, dir := range dirs {
			abs, err := filepath.Abs(dir)
			if err != nil {
				return nil, err
			}
			if seen[abs] {
				continue
			}
			seen[abs] = true
			meta, attempts, err := results.ReadRun(abs)
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil, fmt.Errorf("restore attempts.jsonl or remove the run folder %s: %w", abs, err)
				}
				return nil, err
			}
			if meta.ID == "" {
				return nil, fmt.Errorf("add the run's id to %s: it has none", filepath.Join(abs, "run.json"))
			}
			if other, ok := byID[meta.ID]; ok {
				a, b := other, abs
				if b < a {
					a, b = b, a
				}
				return nil, fmt.Errorf("remove one of the run folders %s and %s: both hold run %s", a, b, meta.ID)
			}
			byID[meta.ID] = abs
			if err := checkRepeats(abs, meta, attempts); err != nil {
				return nil, err
			}
			out = append(out, runFolder{dir: abs, meta: *meta, attempts: attempts})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].meta.ID < out[j].meta.ID })
	return out, nil
}

// checkRepeats fails when attempts.jsonl holds the same attempt twice: the same agent, task, condition
// and attempt number.
func checkRepeats(dir string, meta *results.Run, attempts []results.Attempt) error {
	type key struct {
		agent, task, condition string
		n                      int
	}
	seen := map[key]bool{}
	for i := range attempts {
		a := &attempts[i]
		k := key{agentOf(a, meta), a.Task, a.Condition, a.N}
		if seen[k] {
			return fmt.Errorf("remove the repeated line from %s: agent %s, task %s, condition %s, "+
				"attempt %d appears twice", filepath.Join(dir, "attempts.jsonl"), k.agent, k.task, k.condition, k.n)
		}
		seen[k] = true
	}
	return nil
}

// agentOf is the attempt's agent, or the run's when the attempt does not name one.
func agentOf(a *results.Attempt, meta *results.Run) string {
	if a.Agent != "" {
		return a.Agent
	}
	return meta.Agent
}

// modelOf is the model the attempt says it used, or the run's when the attempt does not say.
func modelOf(a *results.Attempt, meta *results.Run) string {
	if a.Model != "" {
		return a.Model
	}
	return meta.Model
}
