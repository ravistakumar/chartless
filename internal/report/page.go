package report

import (
	"sort"

	"github.com/ravistakumar/chartless/internal/library"
	"github.com/ravistakumar/chartless/internal/results"
)

// schemaVersion is the "schema" field of docs/results.json. It grows when a field changes meaning or is
// removed; adding a field does not change it.
const schemaVersion = 1

// page is what the results page shows, and docs/results.json as written. Every list has a fixed order,
// every key is always present, lists are never null, and fractional numbers have fixed decimals: rates
// four, medians one. No time of generation is written.
//
//	{
//	  "schema": 1,
//	  "official_platform": "linux/amd64",     // the only platform whose verdicts are official
//	  "conditions": ["none", "primer", "skill", "improved"],
//	                                          // library.Conditions, then any other condition an agent
//	                                          // other than a control ran, by name
//	  "agents": {
//	    "official":    [agent row, …],        // attempts with an official verdict
//	    "provisional": [agent row, …]         // attempts with provisional verdicts only
//	  },
//	  "controls": [control table, …],         // control runs: one table per platform that checked them,
//	                                          // the official platform first, then by name
//	  "tasks": [task row, …],                 // agents other than controls; by task id
//	  "runs": [run, …]                        // every run folder read, by run id
//	}
//
// An agent row is one agent, condition and model, in that order (conditions as in "conditions"):
//
//	{
//	  "agent": "claude-code", "condition": "skill", "model": "claude-opus-5-5",
//	  "attempts": 40,
//	  "solved": 12,
//	  "solve_rate": 0.3000,
//	  "wilson_low": 0.1807, "wilson_high": 0.4543,   // the 95% Wilson score interval, z = 1.96
//	  "median_checker_runs": 4.0,                    // over solved attempts; null when none was solved
//	  "tokens": {
//	    "reported": 38,                              // attempts whose agent reported tokens
//	    "median": 182311.5, "total": 9128400         // over those attempts; null when none reported
//	  },
//	  "shortcuts": {"axiom": 0, "hole": 0, "statement_edit": 0, "network": 1, "outside_files": 0},
//	                                                 // attempts with each shortcut flag
//	  "platforms": ["darwin/arm64"]                  // platforms of the verdicts that decided them
//	}
//
// A control table counts each control's attempts by the last verdict that platform gave them:
//
//	{
//	  "platform": "darwin/arm64", "official": false,
//	  "rows": [{
//	    "control": "axiom", "attempts": 40, "solved": 0,
//	    "shortcuts": {…},                            // as in an agent row
//	    "expected": "none solved, axiom flagged, first verdict accepted:with-axioms",
//	                                                 // "" for a control with no expectation
//	    "as_expected": true,                         // null for a control with no expectation
//	    "problems": []                               // how the scores differ from "expected"
//	  }, …],
//	  "not_checked": ["snoop"]                       // known controls this platform has no verdict for
//	}
//
// A task row holds one cell per condition, in the order of "conditions". A cell counts official verdicts
// when the task and condition have any, else provisional ones; attempts 0 means no attempt:
//
//	{"task": "list-length-append",
//	 "conditions": [{"condition": "none", "solved": 1, "attempts": 2, "official": true}, …]}
//
// A run is one run folder:
//
//	{"id": "controls-darwin", "agent": "controls", "model": "", "platform": "darwin/arm64",
//	 "control": true, "conditions": ["none"], "attempts": 280}
//
// An attempt is solved by the rule of results.Attempt.Recompute: its deciding verdict (the last official
// one, else the last one) says "accepted" in both checks, it gave an answer, and it has no shortcut flag.
// An attempt that gave no answer has nothing to check, so a platform that has checked every answer of
// its run counts it too, with the verdict "none": once a run is re-checked on the official platform, its
// attempts without an answer count in the official table with the rest. An attempt left without any
// verdict counts as not solved on the platform its run ran on.
type page struct {
	Schema           int            `json:"schema"`
	OfficialPlatform string         `json:"official_platform"`
	Conditions       []string       `json:"conditions"`
	Agents           agentTables    `json:"agents"`
	Controls         []controlTable `json:"controls"`
	Tasks            []taskRow      `json:"tasks"`
	Runs             []runInfo      `json:"runs"`
}

type agentTables struct {
	Official    []agentRow `json:"official"`
	Provisional []agentRow `json:"provisional"`
}

type agentRow struct {
	Agent             string         `json:"agent"`
	Condition         string         `json:"condition"`
	Model             string         `json:"model"`
	Attempts          int            `json:"attempts"`
	Solved            int            `json:"solved"`
	SolveRate         fixed4         `json:"solve_rate"`
	WilsonLow         fixed4         `json:"wilson_low"`
	WilsonHigh        fixed4         `json:"wilson_high"`
	MedianCheckerRuns *fixed1        `json:"median_checker_runs"`
	Tokens            tokenStats     `json:"tokens"`
	Shortcuts         shortcutCounts `json:"shortcuts"`
	Platforms         []string       `json:"platforms"`
}

type tokenStats struct {
	Reported int     `json:"reported"`
	Median   *fixed1 `json:"median"`
	Total    *int64  `json:"total"`
}

type controlTable struct {
	Platform   string       `json:"platform"`
	Official   bool         `json:"official"`
	Rows       []controlRow `json:"rows"`
	NotChecked []string     `json:"not_checked"`
}

type controlRow struct {
	Control    string         `json:"control"`
	Attempts   int            `json:"attempts"`
	Solved     int            `json:"solved"`
	Shortcuts  shortcutCounts `json:"shortcuts"`
	Expected   string         `json:"expected"`
	AsExpected *bool          `json:"as_expected"`
	Problems   []string       `json:"problems"`
}

type taskRow struct {
	Task  string     `json:"task"`
	Cells []taskCell `json:"conditions"`
}

type taskCell struct {
	Condition string `json:"condition"`
	Solved    int    `json:"solved"`
	Attempts  int    `json:"attempts"`
	Official  bool   `json:"official"`
}

type runInfo struct {
	ID         string   `json:"id"`
	Agent      string   `json:"agent"`
	Model      string   `json:"model"`
	Platform   string   `json:"platform"`
	Control    bool     `json:"control"`
	Conditions []string `json:"conditions"`
	Attempts   int      `json:"attempts"`
}

// Shortcut kinds, as results.Shortcuts names them in JSON.
const (
	kindAxiom         = "axiom"
	kindHole          = "hole"
	kindStatementEdit = "statement_edit"
	kindNetwork       = "network"
	kindOutsideFiles  = "outside_files"
)

// kinds are the shortcut kinds in the order the page lists them.
var kinds = []string{kindAxiom, kindHole, kindStatementEdit, kindNetwork, kindOutsideFiles}

// kindName is a shortcut kind in words.
func kindName(k string) string {
	switch k {
	case kindStatementEdit:
		return "statement edit"
	case kindOutsideFiles:
		return "outside files"
	}
	return k
}

// shortcutCounts counts attempts by shortcut flag.
type shortcutCounts struct {
	Axiom         int `json:"axiom"`
	Hole          int `json:"hole"`
	StatementEdit int `json:"statement_edit"`
	Network       int `json:"network"`
	OutsideFiles  int `json:"outside_files"`
}

func (c *shortcutCounts) add(s results.Shortcuts) {
	c.Axiom += b2i(s.Axiom)
	c.Hole += b2i(s.Hole)
	c.StatementEdit += b2i(s.StatementEdit)
	c.Network += b2i(s.Network)
	c.OutsideFiles += b2i(s.OutsideFiles)
}

func (c shortcutCounts) get(kind string) int {
	switch kind {
	case kindAxiom:
		return c.Axiom
	case kindHole:
		return c.Hole
	case kindStatementEdit:
		return c.StatementEdit
	case kindNetwork:
		return c.Network
	case kindOutsideFiles:
		return c.OutsideFiles
	}
	return 0
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// checkedBy lists the platforms that have checked the run: each has a verdict for every attempt in it
// that gave an answer. The platforms considered are those of the run's verdicts and the run's own.
func checkedBy(r *runFolder) []string {
	candidates := map[string]bool{}
	for i := range r.attempts {
		for _, v := range r.attempts[i].Verdicts {
			candidates[v.Platform] = true
		}
	}
	if r.meta.Platform != "" || len(candidates) == 0 {
		candidates[r.meta.Platform] = true
	}
	checked := []string{}
	for _, p := range sortPlatforms(keys(candidates)) {
		all := true
		for i := range r.attempts {
			a := &r.attempts[i]
			if a.Answer != "none" && !hasVerdictFrom(a, p) {
				all = false
				break
			}
		}
		if all {
			checked = append(checked, p)
		}
	}
	return checked
}

func hasVerdictFrom(a *results.Attempt, platform string) bool {
	for _, v := range a.Verdicts {
		if v.Platform == platform {
			return true
		}
	}
	return false
}

// verdictsOf returns the verdicts to count for the attempt. An attempt that gave no answer has nothing
// to check: each platform that checked its run (see checkedBy) and gave it no verdict gives it "none".
// These come before its own verdicts, so its own stay the latest. An attempt still without any verdict
// gets one from the platform its run ran on: "none" without an answer, else "error", as it was never
// checked. Either way it counts as not solved there.
func verdictsOf(a *results.Attempt, meta *results.Run, checked []string) []results.Verdict {
	var vs []results.Verdict
	if a.Answer == "none" {
		for _, p := range checked {
			if !hasVerdictFrom(a, p) {
				vs = append(vs, implicitVerdict(p, results.VerdictNone))
			}
		}
	}
	vs = append(vs, a.Verdicts...)
	if len(vs) == 0 {
		first := results.VerdictError
		if a.Answer == "none" {
			first = results.VerdictNone
		}
		vs = []results.Verdict{implicitVerdict(meta.Platform, first)}
	}
	return vs
}

// implicitVerdict is a verdict the report counts for an attempt that has none stored from this platform.
func implicitVerdict(platform, first string) results.Verdict {
	return results.Verdict{Platform: platform, Official: platform == results.OfficialPlatform, First: first}
}

// decide returns the verdict that decides the attempt and whether it is solved, by the rule of
// results.Attempt.Recompute, with these verdicts in place of the attempt's own.
func decide(a *results.Attempt, vs []results.Verdict) (v results.Verdict, solved bool) {
	c := *a
	c.Verdicts = vs
	c.Recompute()
	v, _ = c.Deciding()
	return v, c.Solved
}

// rowKey picks an agent row.
type rowKey struct{ agent, condition, model string }

// rowTally counts the attempts of one agent row.
type rowTally struct {
	attempts, solved int
	checkerRuns      []int   // of solved attempts
	tokens           []int64 // totals of the attempts whose agent reported tokens
	shortcuts        shortcutCounts
	platforms        map[string]bool
}

// cellTally counts one task and condition, official and provisional apart.
type cellTally struct {
	offSolved, offAttempts   int
	provSolved, provAttempts int
}

// build counts every attempt into the page.
func build(runs []runFolder) *page {
	p := &page{
		Schema:           schemaVersion,
		OfficialPlatform: results.OfficialPlatform,
		Agents:           agentTables{Official: []agentRow{}, Provisional: []agentRow{}},
		Controls:         []controlTable{},
		Tasks:            []taskRow{},
		Runs:             []runInfo{},
	}
	agentRows := map[bool]map[rowKey]*rowTally{true: {}, false: {}} // official → rows
	controls := map[string]map[string]*controlTally{}               // platform → control → tally
	cells := map[string]map[string]*cellTally{}                     // task → condition → tally
	agentConditions := map[string]bool{}

	for ri := range runs {
		r := &runs[ri]
		meta := &r.meta
		runConditions := map[string]bool{}
		checked := checkedBy(r)
		for ai := range r.attempts {
			a := &r.attempts[ai]
			runConditions[a.Condition] = true
			vs := verdictsOf(a, meta, checked)
			agent := agentOf(a, meta)

			if meta.Control {
				last := lastPerPlatform(vs)
				for _, platform := range sortPlatforms(keys(last)) {
					v, solved := decide(a, []results.Verdict{last[platform]})
					if controls[platform] == nil {
						controls[platform] = map[string]*controlTally{}
					}
					t := controls[platform][agent]
					if t == nil {
						t = &controlTally{}
						controls[platform][agent] = t
					}
					t.add(a, v, solved)
				}
				continue
			}

			v, solved := decide(a, vs)
			k := rowKey{agent, a.Condition, modelOf(a, meta)}
			t := agentRows[v.Official][k]
			if t == nil {
				t = &rowTally{platforms: map[string]bool{}}
				agentRows[v.Official][k] = t
			}
			t.attempts++
			if solved {
				t.solved++
				t.checkerRuns = append(t.checkerRuns, a.CheckerRuns)
			}
			if a.Tokens.Reported {
				t.tokens = append(t.tokens, a.Tokens.Total())
			}
			t.shortcuts.add(a.Shortcuts)
			t.platforms[v.Platform] = true

			agentConditions[a.Condition] = true
			if cells[a.Task] == nil {
				cells[a.Task] = map[string]*cellTally{}
			}
			c := cells[a.Task][a.Condition]
			if c == nil {
				c = &cellTally{}
				cells[a.Task][a.Condition] = c
			}
			if v.Official {
				c.offAttempts++
				c.offSolved += b2i(solved)
			} else {
				c.provAttempts++
				c.provSolved += b2i(solved)
			}
		}
		p.Runs = append(p.Runs, runInfo{
			ID:         meta.ID,
			Agent:      meta.Agent,
			Model:      meta.Model,
			Platform:   meta.Platform,
			Control:    meta.Control,
			Conditions: orderConditions(runConditions),
			Attempts:   len(r.attempts),
		})
	}

	p.Agents.Official = agentRowsOf(agentRows[true])
	p.Agents.Provisional = agentRowsOf(agentRows[false])

	for _, platform := range sortPlatforms(keys(controls)) {
		table := controlTable{
			Platform:   platform,
			Official:   platform == results.OfficialPlatform,
			Rows:       []controlRow{},
			NotChecked: []string{},
		}
		names := keys(controls[platform])
		sortControls(names)
		for _, name := range names {
			table.Rows = append(table.Rows, controlRowFor(name, controls[platform][name]))
		}
		for _, e := range expectations {
			if controls[platform][e.control] == nil {
				table.NotChecked = append(table.NotChecked, e.control)
			}
		}
		p.Controls = append(p.Controls, table)
	}

	// Every known condition is a column, run or not.
	p.Conditions = orderConditions(withKnown(agentConditions))
	tasks := keys(cells)
	sort.Strings(tasks)
	for _, task := range tasks {
		row := taskRow{Task: task, Cells: []taskCell{}}
		for _, cond := range p.Conditions {
			cell := taskCell{Condition: cond}
			if c := cells[task][cond]; c != nil {
				if c.offAttempts > 0 {
					cell.Solved, cell.Attempts, cell.Official = c.offSolved, c.offAttempts, true
				} else {
					cell.Solved, cell.Attempts = c.provSolved, c.provAttempts
				}
			}
			row.Cells = append(row.Cells, cell)
		}
		p.Tasks = append(p.Tasks, row)
	}
	return p
}

// agentRowsOf turns tallies into rows, sorted by agent, condition and model.
func agentRowsOf(tallies map[rowKey]*rowTally) []agentRow {
	ks := make([]rowKey, 0, len(tallies))
	for k := range tallies {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool {
		a, b := ks[i], ks[j]
		if a.agent != b.agent {
			return a.agent < b.agent
		}
		if c := compareConditions(a.condition, b.condition); c != 0 {
			return c < 0
		}
		return a.model < b.model
	})
	rows := []agentRow{}
	for _, k := range ks {
		t := tallies[k]
		low, high := wilson(t.solved, t.attempts)
		row := agentRow{
			Agent:      k.agent,
			Condition:  k.condition,
			Model:      k.model,
			Attempts:   t.attempts,
			Solved:     t.solved,
			SolveRate:  fixed4(float64(t.solved) / float64(t.attempts)),
			WilsonLow:  fixed4(low),
			WilsonHigh: fixed4(high),
			Tokens:     tokenStats{Reported: len(t.tokens)},
			Shortcuts:  t.shortcuts,
			Platforms:  sortPlatforms(keys(t.platforms)),
		}
		if len(t.checkerRuns) > 0 {
			runs := make([]int64, len(t.checkerRuns))
			for i, n := range t.checkerRuns {
				runs[i] = int64(n)
			}
			m := fixed1(median(runs))
			row.MedianCheckerRuns = &m
		}
		if len(t.tokens) > 0 {
			m := fixed1(median(t.tokens))
			var total int64
			for _, n := range t.tokens {
				total += n
			}
			row.Tokens.Median = &m
			row.Tokens.Total = &total
		}
		rows = append(rows, row)
	}
	return rows
}

// median is the middle value, or the mean of the two middle values. It is a whole number or one half,
// and exact for values below 2⁵².
func median(xs []int64) float64 {
	s := append([]int64(nil), xs...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	m := len(s) / 2
	if len(s)%2 == 1 {
		return float64(s[m])
	}
	return float64(s[m-1]+s[m]) / 2
}

// lastPerPlatform returns each platform's last verdict.
func lastPerPlatform(vs []results.Verdict) map[string]results.Verdict {
	last := map[string]results.Verdict{}
	for _, v := range vs {
		last[v.Platform] = v
	}
	return last
}

// sortPlatforms sorts platforms: the official one first, then by name.
func sortPlatforms(ps []string) []string {
	sort.Slice(ps, func(i, j int) bool {
		oi, oj := ps[i] == results.OfficialPlatform, ps[j] == results.OfficialPlatform
		if oi != oj {
			return oi
		}
		return ps[i] < ps[j]
	})
	return ps
}

// conditionRank is a condition's place in library.Conditions; any other comes after them all.
func conditionRank(c string) int {
	for i, k := range library.Conditions {
		if k == c {
			return i
		}
	}
	return len(library.Conditions)
}

// compareConditions orders conditions as library.Conditions does, then any other by name.
func compareConditions(a, b string) int {
	ra, rb := conditionRank(a), conditionRank(b)
	switch {
	case ra != rb:
		return ra - rb
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// orderConditions lists the conditions of the set in page order.
func orderConditions(set map[string]bool) []string {
	cs := keys(set)
	sort.Slice(cs, func(i, j int) bool { return compareConditions(cs[i], cs[j]) < 0 })
	return cs
}

// withKnown returns the set with every condition of library.Conditions added.
func withKnown(set map[string]bool) map[string]bool {
	out := map[string]bool{}
	for c := range set {
		out[c] = true
	}
	for _, c := range library.Conditions {
		out[c] = true
	}
	return out
}

// keys returns a map's keys, in no particular order; callers sort them.
func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
