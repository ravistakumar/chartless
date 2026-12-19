// Package verdict computes the official verdict of an answer (SPEC 6, steps 5 to 7): AnTT checks the
// agent's proof file beside fresh copies of the task's other files, against the official library, and
// checks it again without the cache when the first check says "accepted".
package verdict

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ravistakumar/chartless/internal/antt"
	"github.com/ravistakumar/chartless/internal/results"
	"github.com/ravistakumar/chartless/internal/task"
)

// DefaultTimeout is the most one run of the checker may take (SPEC 6, step 5).
const DefaultTimeout = 10 * time.Minute

// Verdict words for the agent's own axioms and holes, which also flag a shortcut (SPEC 6, step 7).
const (
	AcceptedWithAxioms = "accepted:with-axioms"
	AcceptedWithHoles  = "accepted:with-holes"
)

// Checker runs verdict checks with one checker.
type Checker struct {
	Antt     string           // absolute path of the checker
	Version  string           // the checker's version line (antt.Version)
	Upstream string           // the upstream commit the checker was built from
	CacheDir string           // absolute; ANTT_CACHE_DIR for every check (<work>/cache/verdict)
	TmpDir   string           // where the check folders go; "" means os.TempDir()
	Timeout  time.Duration    // per run of the checker; 0 means DefaultTimeout
	Env      []string         // the environment to start from; nil means os.Environ()
	Platform string           // GOOS/GOARCH; "" means this machine's
	Now      func() time.Time // nil means time.Now
}

// Project is the libraries one check mounts.
type Project struct {
	Std    string   // absolute path of std
	Native string   // absolute path of native
	Axioms []string // whole names the project file accepts; none for the official check
}

// Official checks proof as the task's answer against the official copy of the libraries (whose
// Axioms must be empty) and returns this platform's verdict entry (SPEC 6, steps 5 and 6). It never
// fails: a check that cannot run gives the verdict "error", and one that meets its time limit the verdict
// "timeout", each with a note.
func (c *Checker) Official(ctx context.Context, t *task.Task, official Project, proof []byte) results.Verdict {
	v := c.entry()
	dir, err := c.folder(t, official, proof)
	if err != nil {
		v.First = results.VerdictError
		v.Note = antt.Cut("could not make the check's folder: "+err.Error(), 500)
		return v
	}
	defer os.RemoveAll(dir)

	var notes []string
	first, secs, note := c.firstCheck(ctx, dir)
	v.First, v.FirstSeconds = first, secs
	if note != "" {
		notes = append(notes, note)
	}
	if first == results.VerdictAccepted {
		word, secs, note := c.once(ctx, dir, "--allow-holes", "--no-cache")
		v.NoCache, v.NoCacheSeconds = word, secs
		if note != "" {
			notes = append(notes, "no-cache check: "+note)
		}
	}
	v.Note = strings.Join(notes, "; ")
	return v
}

// None returns this platform's verdict entry for an attempt that gave no answer: there is nothing to
// check, and the first verdict is "none".
func (c *Checker) None() results.Verdict {
	v := c.entry()
	v.First = results.VerdictNone
	return v
}

// AgentCopy checks proof against the agent's copy of the libraries, with their axioms accepted by the
// project file, as the agent's own strict check would. It returns the verdict word and a note.
func (c *Checker) AgentCopy(ctx context.Context, t *task.Task, agent Project, proof []byte) (word, note string) {
	dir, err := c.folder(t, agent, proof)
	if err != nil {
		return results.VerdictError, "could not make the check's folder: " + err.Error()
	}
	defer os.RemoveAll(dir)
	word, _, note = c.once(ctx, dir)
	return word, note
}

// entry starts a verdict entry for this platform.
func (c *Checker) entry() results.Verdict {
	platform := c.Platform
	if platform == "" {
		platform = runtime.GOOS + "/" + runtime.GOARCH
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	return results.Verdict{
		Platform: platform,
		Official: platform == results.OfficialPlatform,
		Upstream: c.Upstream,
		Antt:     c.Version,
		At:       now().UTC().Format(time.RFC3339),
	}
}

// firstCheck runs `antt report --allow-holes src`. When the report lists axioms that were not accepted
// (the agent's own), it runs once more accepting exactly those, and that run's verdict is the first
// verdict (SPEC 6, step 5). The seconds are those of both runs.
func (c *Checker) firstCheck(ctx context.Context, dir string) (word string, secs float64, note string) {
	rep, secs, word, note := c.report(ctx, dir, "--allow-holes")
	if rep == nil || len(rep.AxiomsNotAccepted) == 0 {
		return word, secs, note
	}
	names := strings.Join(rep.AxiomsNotAccepted, ",")
	_, secs2, word, note := c.report(ctx, dir, "--allow-holes", "--allow-axioms", names)
	return word, round(secs + secs2), joinNotes(antt.Cut("checked again accepting the axioms "+names, 300), note)
}

// once runs `antt report FLAGS src` and returns its verdict word.
func (c *Checker) once(ctx context.Context, dir string, flags ...string) (word string, secs float64, note string) {
	_, secs, word, note = c.report(ctx, dir, flags...)
	return word, secs, note
}

// report runs `antt report FLAGS src` in dir and reads the report. word is the report's verdict, or
// "timeout" or "error" (then rep is nil and note says why).
func (c *Checker) report(ctx context.Context, dir string, flags ...string) (rep *antt.Report, secs float64, word, note string) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	if err := os.MkdirAll(c.CacheDir, 0o755); err != nil {
		return nil, 0, results.VerdictError, "could not make the cache folder: " + err.Error()
	}
	args := append(append([]string{"report"}, flags...), "src")
	res, err := antt.Exec(ctx, antt.Cmd{
		Path:    c.Antt,
		Args:    args,
		Dir:     dir,
		Env:     antt.CheckerEnv(c.Env, c.CacheDir),
		Timeout: timeout,
	})
	if res != nil {
		secs = round(res.Duration.Seconds())
	}
	switch {
	case err != nil:
		return nil, secs, results.VerdictError, antt.Cut(err.Error(), 500)
	case res.TimedOut:
		return nil, secs, results.VerdictTimeout, fmt.Sprintf("the check took over %s and was stopped", timeout)
	}
	rep, perr := antt.ParseReport(res.Stdout)
	if perr != nil {
		note := fmt.Sprintf("%v (exit status %d)", perr, res.ExitCode)
		if s := antt.StderrNote(res.Stderr, 400); s != "" {
			note += ": " + s
		}
		return nil, secs, results.VerdictError, antt.Cut(note, 600)
	}
	return rep, secs, rep.Verdict, ""
}

// folder makes a fresh check folder under TmpDir: the project file, the task's runner-owned files from
// the task's own folder (never the workspace's) and the proof.
func (c *Checker) folder(t *task.Task, proj Project, proof []byte) (string, error) {
	if proj.Std == "" || proj.Native == "" {
		return "", fmt.Errorf("run chartless prepare (make setup) first: the task %s has no library paths", t.ID)
	}
	tmp := c.TmpDir
	if tmp == "" {
		tmp = os.TempDir()
	}
	dir, err := os.MkdirTemp(tmp, "chartless-verdict-")
	if err != nil {
		return "", err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(dir)
		}
	}()
	pf := struct {
		Name   string `json:"name"`
		Mounts struct {
			Std    string `json:"std"`
			Native string `json:"native"`
		} `json:"mounts"`
		Extensions []string `json:"native-extensions"`
		Axioms     []string `json:"axioms,omitempty"`
	}{Name: "task", Extensions: []string{"nat"}, Axioms: proj.Axioms}
	pf.Mounts.Std, pf.Mounts.Native = proj.Std, proj.Native
	data, err := json.Marshal(pf)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "antt-project.json"), append(data, '\n'), 0o644); err != nil {
		return "", err
	}
	src := filepath.Join(dir, "src")
	if err := os.Mkdir(src, 0o755); err != nil {
		return "", err
	}
	files := map[string][]byte{"Lib.antt": []byte(t.LibText()), "Proof.antt": proof}
	names := []string{task.FileStatement}
	if t.HasDefs() {
		names = append(names, task.FileDefs)
	}
	for _, name := range names {
		b, err := os.ReadFile(t.Path(name))
		if err != nil {
			return "", err
		}
		files[name] = b
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(src, name), b, 0o644); err != nil {
			return "", err
		}
	}
	ok = true
	return dir, nil
}

// Shortcuts returns the shortcut flags that a first verdict word implies (SPEC 6, step 7):
// accepted:with-axioms flags an axiom, accepted:with-holes a hole.
func Shortcuts(first string) (axiom, hole bool) {
	return first == AcceptedWithAxioms, first == AcceptedWithHoles
}

func joinNotes(a, b string) string {
	if b == "" {
		return a
	}
	return a + "; " + b
}

// round keeps three decimals.
func round(s float64) float64 { return math.Round(s*1000) / 1000 }
