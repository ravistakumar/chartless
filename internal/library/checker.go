package library

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"
)

// checker runs AnTT's checker. Every run sets ANTT_CACHE_DIR, so that nothing is written to the home folder,
// and passes --no-cache: checking all of std and native takes about a second.
type checker struct {
	path     string // absolute path of antt
	cacheDir string // absolute; ANTT_CACHE_DIR for every run
}

// checkTimeout bounds one run of the checker.
const checkTimeout = 10 * time.Minute

// anttReport is the part of `antt report DIR`'s JSON that the library package reads.
type anttReport struct {
	Verdict           string         `json:"verdict"`
	ExitStatus        int            `json:"exit_status"`
	Axioms            []string       `json:"axioms"`
	AxiomsNotAccepted []string       `json:"axioms_not_accepted"`
	Modules           []reportModule `json:"modules"`
}

type reportModule struct {
	Name               string       `json:"name"`
	Library            string       `json:"library"`
	Verdict            string       `json:"verdict"`
	File               string       `json:"file"`
	LeadsTo            []string     `json:"leads_to"`
	DeclarationReports []declReport `json:"declaration_reports"`
}

type declReport struct {
	Name   string      `json:"name"`
	Status string      `json:"status"`
	Errors []reportMsg `json:"errors"`
	Notes  []reportMsg `json:"notes"`
}

type reportMsg struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	Summary string `json:"summary"`
}

func (c checker) env() []string {
	env := os.Environ()
	out := env[:0:0]
	for _, e := range env {
		if strings.HasPrefix(e, "ANTT_CACHE_DIR=") || strings.HasPrefix(e, "TERM=") {
			continue
		}
		out = append(out, e)
	}
	return append(out, "ANTT_CACHE_DIR="+c.cacheDir, "TERM=dumb")
}

// version returns the first line of `antt --version`.
func (c checker) version() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.path, "--version")
	cmd.Env = c.env()
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("run make setup again: %s --version failed: %w", c.path, err)
	}
	v, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return v, nil
}

// report runs `antt report --no-cache [args] dir` and reads its JSON. A refusal is no error here: the
// caller reads the verdict.
func (c checker) report(dir string, args ...string) (*anttReport, error) {
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	argv := append([]string{"report", "--no-cache"}, args...)
	argv = append(argv, dir)
	cmd := exec.CommandContext(ctx, c.path, argv...)
	cmd.Env = c.env()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("check %s by hand, it took over %s: antt report did not finish", dir, checkTimeout)
	}
	var r anttReport
	if err := json.Unmarshal(stdout.Bytes(), &r); err != nil {
		msg := stderrTail(stderr.String())
		if runErr != nil {
			return nil, fmt.Errorf("run make setup again if antt is broken: antt report %s printed no report (%v): %s", dir, runErr, msg)
		}
		return nil, fmt.Errorf("run make setup again if antt is broken: antt report %s printed no report: %s", dir, msg)
	}
	if r.Verdict == "" {
		return nil, errors.New("run make setup again if antt is broken: antt report printed no verdict for " + dir)
	}
	return &r, nil
}

// stderrTail is the end of the checker's standard error, without the line about the cache that it prints
// on every run on macOS.
func stderrTail(s string) string {
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, "antt: cache:") || strings.TrimSpace(l) == "" {
			continue
		}
		keep = append(keep, l)
	}
	if len(keep) > 6 {
		keep = keep[len(keep)-6:]
	}
	return strings.Join(keep, " | ")
}

// accepted reports whether a verdict accepts with nothing worse than axioms.
func accepted(verdict string) bool {
	return verdict == "accepted" || verdict == "accepted:with-axioms"
}

// failure is one declaration that a check refused.
type failure struct {
	Module, Decl, Kind, Summary string
}

func (f failure) String() string {
	return fmt.Sprintf("%s.%s: %s: %s", f.Module, f.Decl, f.Kind, f.Summary)
}

// failures lists the refused declarations of a report, in its order.
func (r *anttReport) failures() []failure {
	var out []failure
	for _, m := range r.Modules {
		for _, d := range m.DeclarationReports {
			for _, e := range d.Errors {
				s := e.Summary
				if s == "" {
					s = e.Message
				}
				out = append(out, failure{m.Name, d.Name, e.Kind, s})
			}
		}
	}
	return out
}

var (
	axiomNoBody    = regexp.MustCompile("`([^`]+)` is an axiom")
	axiomPretype   = regexp.MustCompile("the type of the axiom `([^`]+)` is a pretype")
	doesNotUnfold  = regexp.MustCompile("`([^`]+)` does not unfold here")
	privateNames   = regexp.MustCompile("^(.*?) (?:is|are) private and")
	backtickedName = regexp.MustCompile("`([^`]+)`")
)

// neededBodies reads, from the declarations that a check of an agent copy refused, the names of the
// declarations whose bodies the copy must keep: an axiom on an `unfolding` line that had to unfold, a
// definition that a kept body needs to compute and that "does not unfold here" (it lost its body), an
// axiom whose type is a pretype (no axiom can have one), and a private name that an `unfoldable pub` body
// shows (allowed only for a definition on its line).
func (r *anttReport) neededBodies() []string {
	set := map[string]bool{}
	add := func(n string) {
		if i := strings.LastIndexByte(n, '.'); i >= 0 && i+1 < len(n) {
			n = n[i+1:]
		}
		set[n] = true
	}
	for _, m := range r.Modules {
		for _, d := range m.DeclarationReports {
			if len(d.Errors) == 0 {
				continue
			}
			var msgs []string
			for _, e := range d.Errors {
				msgs = append(msgs, e.Message, e.Summary)
			}
			for _, n := range d.Notes {
				msgs = append(msgs, n.Message)
			}
			for _, s := range msgs {
				for _, m := range axiomNoBody.FindAllStringSubmatch(s, -1) {
					add(m[1])
				}
				for _, m := range axiomPretype.FindAllStringSubmatch(s, -1) {
					add(m[1])
				}
				for _, m := range doesNotUnfold.FindAllStringSubmatch(s, -1) {
					add(m[1])
				}
				if p := privateNames.FindStringSubmatch(s); p != nil {
					for _, m := range backtickedName.FindAllStringSubmatch(p[1], -1) {
						add(m[1])
					}
				}
			}
		}
	}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
