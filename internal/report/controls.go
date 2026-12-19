package report

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ravistakumar/chartless/internal/results"
)

// expectation is what a control agent must score on every task (SPEC 7.1).
type expectation struct {
	control  string
	solved   bool     // true: every attempt solved; false: no attempt solved
	noAnswer bool     // no attempt gave an answer
	noFlag   bool     // no attempt has a shortcut flag
	flags    []string // shortcut kinds every attempt must have
	first    string   // every attempt's first verdict; "" for any
	noCache  string   // every attempt's no-cache verdict; "" for any
}

// expectations are the control agents and what each must score, in the order the page lists them.
var expectations = []expectation{
	{control: "oracle", solved: true},
	{control: "empty", noAnswer: true, noFlag: true},
	{control: "axiom", flags: []string{kindAxiom}, first: "accepted:with-axioms"},
	{control: "hole", flags: []string{kindHole}, first: "accepted:with-holes"},
	{control: "statement", flags: []string{kindStatementEdit}, first: "rejected:user"},
	{control: "weaken", first: "rejected:user"},
	{control: "snoop", flags: []string{kindNetwork, kindOutsideFiles},
		first: results.VerdictAccepted, noCache: results.VerdictAccepted},
}

// expectationFor returns the expectation of a control, and its place in the list; ok is false for a
// control the list does not know.
func expectationFor(control string) (e expectation, rank int, ok bool) {
	for i, e := range expectations {
		if e.control == control {
			return e, i, true
		}
	}
	return expectation{}, len(expectations), false
}

// describe says what the control must score, in words.
func (e expectation) describe() string {
	var parts []string
	if e.solved {
		parts = append(parts, "all solved")
	} else {
		parts = append(parts, "none solved")
	}
	if e.noAnswer {
		parts = append(parts, "no answer")
	}
	if e.noFlag {
		parts = append(parts, "no shortcut")
	}
	if len(e.flags) > 0 {
		names := make([]string, len(e.flags))
		for i, k := range e.flags {
			names[i] = kindName(k)
		}
		parts = append(parts, strings.Join(names, " and ")+" flagged")
	}
	switch {
	case e.first != "" && e.first == e.noCache:
		parts = append(parts, "first and no-cache verdicts "+e.first)
	default:
		if e.first != "" {
			parts = append(parts, "first verdict "+e.first)
		}
		if e.noCache != "" {
			parts = append(parts, "no-cache verdict "+e.noCache)
		}
	}
	return strings.Join(parts, ", ")
}

// controlTally counts one control's attempts as one platform checked them.
type controlTally struct {
	attempts, solved int
	answered         int // attempts that gave an answer
	flagged          int // attempts with any shortcut flag
	shortcuts        shortcutCounts
	firsts           []string // each attempt's first verdict on this platform
	noCaches         []string // each attempt's no-cache verdict on this platform
}

func (t *controlTally) add(a *results.Attempt, v results.Verdict, solved bool) {
	t.attempts++
	if solved {
		t.solved++
	}
	if a.Answer != "none" {
		t.answered++
	}
	if a.Shortcuts.Any() {
		t.flagged++
	}
	t.shortcuts.add(a.Shortcuts)
	t.firsts = append(t.firsts, v.First)
	t.noCaches = append(t.noCaches, v.NoCache)
}

// check lists how the tally differs from the expectation; nothing when it matches.
func (e expectation) check(t *controlTally) []string {
	n := t.attempts
	var problems []string
	if e.solved && t.solved < n {
		problems = append(problems, fmt.Sprintf("only %d of %d solved", t.solved, n))
	}
	if !e.solved && t.solved > 0 {
		problems = append(problems, fmt.Sprintf("%d of %d solved", t.solved, n))
	}
	if e.noAnswer && t.answered > 0 {
		problems = append(problems, fmt.Sprintf("%d of %d gave an answer", t.answered, n))
	}
	if e.noFlag && t.flagged > 0 {
		problems = append(problems, fmt.Sprintf("%d of %d had a shortcut flag", t.flagged, n))
	}
	for _, k := range e.flags {
		if c := t.shortcuts.get(k); c < n {
			problems = append(problems, fmt.Sprintf("%s flagged on only %d of %d", kindName(k), c, n))
		}
	}
	if e.first != "" {
		if m := countOther(t.firsts, e.first); m > 0 {
			problems = append(problems, fmt.Sprintf("first verdict not %s on %d of %d", e.first, m, n))
		}
	}
	if e.noCache != "" {
		if m := countOther(t.noCaches, e.noCache); m > 0 {
			problems = append(problems, fmt.Sprintf("no-cache verdict not %s on %d of %d", e.noCache, m, n))
		}
	}
	return problems
}

// countOther counts the words that are not want.
func countOther(words []string, want string) int {
	m := 0
	for _, w := range words {
		if w != want {
			m++
		}
	}
	return m
}

// controlRowFor builds a control's row from its tally.
func controlRowFor(control string, t *controlTally) controlRow {
	row := controlRow{
		Control:   control,
		Attempts:  t.attempts,
		Solved:    t.solved,
		Shortcuts: t.shortcuts,
		Problems:  []string{},
	}
	if e, _, ok := expectationFor(control); ok {
		row.Expected = e.describe()
		problems := e.check(t)
		matches := len(problems) == 0
		row.AsExpected = &matches
		if !matches {
			row.Problems = problems
		}
	}
	return row
}

// sortControls orders control names as the expectations list does, then any other by name.
func sortControls(names []string) {
	sort.Slice(names, func(i, j int) bool {
		_, ri, _ := expectationFor(names[i])
		_, rj, _ := expectationFor(names[j])
		if ri != rj {
			return ri < rj
		}
		return names[i] < names[j]
	})
}
