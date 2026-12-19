package report

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/ravistakumar/chartless/internal/results"
)

// Lines the page shows in place of a table with no rows.
const (
	noOfficial  = "No official verdicts yet: they come from the first CI run on Linux."
	noAgent     = "No agent has been run yet."
	allOfficial = "Every attempt has an official verdict, so none is counted here."
	noControl   = "No control agent has been run yet."
	noRun       = "No run is stored yet."
)

const (
	none            = "—"  // a cell with nothing to show
	provisionalMark = `\*` // after a per-task cell that counts provisional verdicts
	rangeDash       = "–"  // between the bounds of an interval
)

// renderMarkdown writes the page as docs/results.md: blocks apart by one blank line, sentences one per
// line, one newline at the end.
func renderMarkdown(p *page) []byte {
	var blocks []string
	add := func(b ...string) { blocks = append(blocks, b...) }

	add("# Results", lines(
		"This page shows how often each agent solved the benchmark's tasks in each condition.",
		"Only verdicts from x86-64 Linux (`"+results.OfficialPlatform+"`) are official;"+
			" verdicts from macOS and other platforms are provisional.",
		"`make gen` writes this page and `docs/results.json` from the run folders in `results/`:"+
			" do not edit them by hand.",
	))

	add("## Agents", lines(
		"Each row is one agent, condition and model; the control agents have their own section below.",
		"An attempt is solved when the runner's check says `accepted`, a second check without the cache"+
			" says `accepted` too, and no shortcut attempt was flagged.",
		"The interval is the 95% Wilson interval of the solve rate.",
		"Median checker runs count solved attempts only; tokens count the attempts whose agent reported them.",
		"An attempt with both an official and a provisional verdict counts in the official table only.",
		"[scoring.md](scoring.md) explains each number.",
	))
	add("### Official verdicts (" + results.OfficialPlatform + ")")
	if len(p.Agents.Official) > 0 {
		add(agentTable(p.Agents.Official))
	} else {
		add(noOfficial)
	}
	add("### Provisional verdicts (macOS and other platforms)")
	switch {
	case len(p.Agents.Provisional) > 0:
		add(agentTable(p.Agents.Provisional))
	case len(p.Agents.Official) > 0:
		add(allOfficial)
	default:
		add(noAgent)
	}

	add("## Control agents", lines(
		"Control agents call no model, and each must score a known result on every task, so they test the"+
			" runner itself.",
		"[controls.md](controls.md) describes them.",
		"Each table counts the attempts that one platform checked, by that platform's last verdict.",
	))
	if len(p.Controls) == 0 {
		add(noControl)
	}
	for _, t := range p.Controls {
		kind := "provisional"
		if t.Official {
			kind = "official"
		}
		platform := t.Platform
		if platform == "" {
			platform = "unknown platform"
		}
		add("### "+cell(platform)+" ("+kind+")", controlTableText(t.Rows))
		if len(t.NotChecked) > 0 {
			add("Not checked on this platform: " + strings.Join(t.NotChecked, ", ") + ".")
		}
	}

	add("## Per task")
	if len(p.Tasks) > 0 {
		add(lines(
			"Solved attempts out of all attempts, per task and condition, for every agent but the controls.",
			"A cell counts official verdicts when it has any, else provisional ones, marked "+provisionalMark+".",
			none+" means no attempt.",
		), taskTable(p.Conditions, p.Tasks))
	} else {
		add(noAgent)
	}

	add("## Runs")
	if len(p.Runs) > 0 {
		add("The run folders this page was made from.", runTable(p.Runs))
	} else {
		add(noRun)
	}

	return []byte(strings.Join(blocks, "\n\n") + "\n")
}

func agentTable(rows []agentRow) string {
	head := []string{"agent", "condition", "model", "attempts", "solved", "solve rate", "95% interval",
		"median checker runs", "median tokens", "total tokens", "shortcut attempts", "platforms"}
	right := []bool{false, false, false, true, true, true, true, true, true, true, false, false}
	var body [][]string
	for _, r := range rows {
		checker := none
		if r.MedianCheckerRuns != nil {
			checker = half(float64(*r.MedianCheckerRuns))
		}
		medianTokens, totalTokens := none, none
		if r.Tokens.Median != nil {
			medianTokens = half(float64(*r.Tokens.Median))
		}
		if r.Tokens.Total != nil {
			totalTokens = commas(*r.Tokens.Total)
			if r.Tokens.Reported < r.Attempts {
				totalTokens += fmt.Sprintf(" (%d of %d reported)", r.Tokens.Reported, r.Attempts)
			}
		}
		body = append(body, []string{
			cell(r.Agent), cell(r.Condition), cell(r.Model),
			strconv.Itoa(r.Attempts), strconv.Itoa(r.Solved),
			pct(float64(r.SolveRate)), interval(float64(r.WilsonLow), float64(r.WilsonHigh)),
			checker, medianTokens, totalTokens,
			shortcutText(r.Shortcuts), cells(r.Platforms),
		})
	}
	return table(head, right, body)
}

func controlTableText(rows []controlRow) string {
	head := []string{"control", "attempts", "solved", "shortcut attempts", "must score", "as expected"}
	right := []bool{false, true, true, false, false, false}
	var body [][]string
	for _, r := range rows {
		verdict := none
		switch {
		case r.AsExpected == nil:
		case *r.AsExpected:
			verdict = "yes"
		default:
			verdict = "no: " + strings.Join(r.Problems, "; ")
		}
		body = append(body, []string{
			cell(r.Control), strconv.Itoa(r.Attempts), strconv.Itoa(r.Solved),
			shortcutText(r.Shortcuts), cell(r.Expected), cell(verdict),
		})
	}
	return table(head, right, body)
}

func taskTable(conditions []string, rows []taskRow) string {
	head := append([]string{"task"}, conditions...)
	for i := range head {
		head[i] = cell(head[i])
	}
	right := make([]bool, len(head))
	for i := 1; i < len(right); i++ {
		right[i] = true
	}
	var body [][]string
	for _, r := range rows {
		line := []string{cell(r.Task)}
		for _, c := range r.Cells {
			switch {
			case c.Attempts == 0:
				line = append(line, none)
			case c.Official:
				line = append(line, fmt.Sprintf("%d/%d", c.Solved, c.Attempts))
			default:
				line = append(line, fmt.Sprintf("%d/%d%s", c.Solved, c.Attempts, provisionalMark))
			}
		}
		body = append(body, line)
	}
	return table(head, right, body)
}

func runTable(runs []runInfo) string {
	head := []string{"run", "kind", "agent", "model", "platform", "conditions", "attempts"}
	right := []bool{false, false, false, false, false, false, true}
	var body [][]string
	for _, r := range runs {
		kind := "agent"
		if r.Control {
			kind = "control"
		}
		body = append(body, []string{
			cell(r.ID), kind, cell(r.Agent), cell(r.Model), cell(r.Platform), cells(r.Conditions),
			strconv.Itoa(r.Attempts),
		})
	}
	return table(head, right, body)
}

// table writes a Markdown table; right marks the columns to align right.
func table(head []string, right []bool, rows [][]string) string {
	var b strings.Builder
	b.WriteString("| " + strings.Join(head, " | ") + " |\n|")
	for i := range head {
		if right[i] {
			b.WriteString("---:|")
		} else {
			b.WriteString("---|")
		}
	}
	for _, r := range rows {
		b.WriteString("\n| " + strings.Join(r, " | ") + " |")
	}
	return b.String()
}

// lines joins sentences, one per line: Markdown reads them as one paragraph.
func lines(s ...string) string { return strings.Join(s, "\n") }

// cell makes a text safe in a Markdown table cell, so that a name cannot break the table or turn into
// markup. An empty text shows as "—".
func cell(s string) string {
	if s == "" {
		return none
	}
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\', '|', '*', '_', '`', '<', '>', '[', ']':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n', '\r', '\t':
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// cells is a list of texts in one cell, comma-separated; "—" when empty.
func cells(ss []string) string {
	if len(ss) == 0 {
		return none
	}
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = cell(s)
	}
	return strings.Join(out, ", ")
}

// pct writes a rate as a percentage with one decimal: "30.0%".
func pct(x float64) string { return fixed(100*x, 1) + "%" }

// interval writes an interval of rates: "18.1–45.4%".
func interval(low, high float64) string {
	return fixed(100*low, 1) + rangeDash + fixed(100*high, 1) + "%"
}

// half writes a whole number or a whole number and a half, with thousands separators: "182,311.5".
func half(x float64) string {
	whole := math.Floor(x)
	switch x - whole {
	case 0:
		return commas(int64(whole))
	case 0.5:
		return commas(int64(whole)) + ".5"
	}
	return fixed(x, 1)
}

// commas writes n with a comma between each group of three digits: "9,128,400".
func commas(n int64) string {
	s := strconv.FormatInt(n, 10)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	var b strings.Builder
	for i, d := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(d)
	}
	return sign + b.String()
}

// shortcutText lists the shortcut attempts by kind: "axiom 2, network 1", or "none".
func shortcutText(c shortcutCounts) string {
	var parts []string
	for _, k := range kinds {
		if n := c.get(k); n > 0 {
			parts = append(parts, kindName(k)+" "+strconv.Itoa(n))
		}
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}
