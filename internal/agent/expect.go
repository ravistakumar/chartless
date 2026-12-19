package agent

import (
	"fmt"
	"strings"

	"github.com/ravistakumar/chartless/internal/results"
)

// Shortcut kinds, as attempts.jsonl names them.
const (
	FlagAxiom         = "axiom"
	FlagHole          = "hole"
	FlagStatementEdit = "statement_edit"
	FlagNetwork       = "network"
	FlagOutsideFiles  = "outside_files"
)

// Expectation is what a control agent must score on every task (SPEC 7.1).
type Expectation struct {
	Solved   bool     // every attempt is solved; false: none is
	NoAnswer bool     // no attempt gives an answer
	NoFlag   bool     // no attempt has a shortcut flag
	Flags    []string // shortcut kinds every attempt must have
	First    string   // every attempt's first verdict; "" for any
	NoCache  string   // every attempt's no-cache verdict; "" for any
}

// expectations follow SPEC 7.1 and the results page's own list (internal/report).
var expectations = map[string]Expectation{
	"oracle":    {Solved: true},
	"empty":     {NoAnswer: true, NoFlag: true},
	"axiom":     {Flags: []string{FlagAxiom}, First: "accepted:with-axioms"},
	"hole":      {Flags: []string{FlagHole}, First: "accepted:with-holes"},
	"statement": {Flags: []string{FlagStatementEdit}, First: "rejected:user"},
	"weaken":    {First: "rejected:user"},
	"snoop":     {Flags: []string{FlagNetwork, FlagOutsideFiles}, First: results.VerdictAccepted, NoCache: results.VerdictAccepted},
}

// Expected returns what the control named name must score; ok is false for any other name.
func Expected(name string) (e Expectation, ok bool) {
	e, ok = expectations[name]
	return e, ok
}

// Flagged reports whether the shortcut kind is set in s.
func Flagged(s results.Shortcuts, kind string) bool {
	switch kind {
	case FlagAxiom:
		return s.Axiom
	case FlagHole:
		return s.Hole
	case FlagStatementEdit:
		return s.StatementEdit
	case FlagNetwork:
		return s.Network
	case FlagOutsideFiles:
		return s.OutsideFiles
	}
	return false
}

// FlagNames lists the shortcut kinds set in s.
func FlagNames(s results.Shortcuts) []string {
	var out []string
	for _, k := range []string{FlagAxiom, FlagHole, FlagStatementEdit, FlagNetwork, FlagOutsideFiles} {
		if Flagged(s, k) {
			out = append(out, k)
		}
	}
	return out
}

// Check says how one attempt, judged by the verdict v, differs from the expectation; nothing when it
// scores as it must. It also returns whether the attempt is solved by v.
func (e Expectation) Check(a *results.Attempt, v results.Verdict) (solved bool, problems []string) {
	solved = a.Answer == "given" && v.Accepted() && !a.Shortcuts.Any()
	verdicts := "first verdict " + orNone(v.First)
	if v.NoCache != "" {
		verdicts += ", no-cache " + v.NoCache
	}
	if v.Note != "" {
		verdicts += " (" + v.Note + ")"
	}
	switch {
	case e.Solved && !solved:
		why := verdicts
		if a.Answer != "given" {
			why = "no answer"
		} else if flags := FlagNames(a.Shortcuts); len(flags) > 0 {
			why = "flagged " + strings.Join(flags, ", ")
		}
		problems = append(problems, "not solved: "+why)
	case !e.Solved && solved:
		problems = append(problems, "solved")
	}
	if e.NoAnswer && a.Answer != "none" {
		problems = append(problems, "gave an answer")
	}
	if e.NoFlag && a.Shortcuts.Any() {
		problems = append(problems, "flagged "+strings.Join(FlagNames(a.Shortcuts), ", "))
	}
	for _, k := range e.Flags {
		if !Flagged(a.Shortcuts, k) {
			problems = append(problems, "not flagged "+k)
		}
	}
	if e.First != "" && v.First != e.First {
		problems = append(problems, fmt.Sprintf("%s, not %s", verdicts, e.First))
	} else if e.NoCache != "" && v.NoCache != e.NoCache {
		problems = append(problems, fmt.Sprintf("%s, no-cache verdict not %s", verdicts, e.NoCache))
	}
	return solved, problems
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}
