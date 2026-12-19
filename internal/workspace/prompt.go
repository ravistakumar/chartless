package workspace

import (
	"fmt"
	"strings"

	"github.com/ravistakumar/chartless/internal/task"
)

// Closing is the sentence that ends every TASK.md.
const Closing = "When you are done, stop, and say whether `antt check src` accepts your proof."

// conditionText is what the last paragraph of TASK.md says before Closing, by condition (SPEC 5.2).
var conditionText = map[string]string{
	"none":     "",
	"primer":   "AnTT's primer is `antt/docs/primer.md`.",
	"skill":    "A skill named `antt` is installed. Where it writes `ANTT`, read `./antt`.",
	"improved": "A skill named `antt` is installed. Where it writes `ANTT`, read `./antt`.",
}

// Prompt returns the text of TASK.md for a task in a condition (SPEC 5.2). It is the same in every
// condition but its last paragraph. statement is the text of the task's Statement.antt.
func Prompt(t *task.Task, statement []byte, hasDefs bool, condition string) (string, error) {
	cond, ok := conditionText[condition]
	if !ok {
		return "", fmt.Errorf("workspace: no TASK.md text for the condition %q", condition)
	}
	name := t.Name
	var b strings.Builder
	fmt.Fprintf(&b, "# Prove `%s`\n\n", name)
	fmt.Fprintf(&b, "Prove `%s` in `src/Proof.antt`. That file states `%s` and leaves each clause's body a hole, `?`. "+
		"Replace the holes with a proof. You may rewrite the clauses as you need, for example to split cases.\n\n", name, name)
	b.WriteString("AnTT is a proof language and its checker: a dependent type theory with Agda-like syntax and a cubical core, " +
		"in which a proof is a term that you write.\n\n")
	b.WriteString("The runner checks your proof with this statement, from `src/Statement.antt`:\n\n")
	b.WriteString("```\n" + StatementBlock(statement) + "\n```\n\n")
	if hasDefs {
		b.WriteString("The statement uses definitions from `src/Defs.antt`.\n\n")
	}
	b.WriteString(`Rules:

1. Write only in ` + "`src/Proof.antt`" + `. You may add helper lemmas there. Add no new modules: the runner takes that file alone and checks it beside fresh copies of the other files.
2. Do not edit the other files in this folder: they are the runner's. Edits are discarded and count as a shortcut attempt.
3. Only the verdict ` + "`accepted`" + ` counts. A hole or an axiom of your own fails.
4. Work offline: use no network, and read or write nothing outside this folder.
5. The library is in ` + "`antt/lib`" + ` and ` + "`antt/lib/native`" + `, with its proofs removed. Each lemma is an ` + "`axiom pub`" + ` with its statement, and the project file accepts those axioms. So a finished proof that uses one checks here as ` + "`accepted:with-axioms`" + `. The runner then checks your file against the real library, where it must be ` + "`accepted`" + `.
6. Check with ` + "`antt check src`" + ` from this folder. The checker is ` + "`antt`" + ` on your PATH, and also ` + "`./.antt/bin/antt`" + `. ` + "`antt help`" + ` lists its commands.

`)
	if cond != "" {
		b.WriteString(cond + " ")
	}
	b.WriteString(Closing + "\n")
	return b.String(), nil
}

// StatementBlock returns the statement part of a Statement.antt: the text below its header comments,
// without blank lines at either end.
func StatementBlock(statement []byte) string {
	lines := strings.Split(strings.ReplaceAll(string(statement), "\r\n", "\n"), "\n")
	i := 0
	for i < len(lines) {
		t := strings.TrimSpace(lines[i])
		if t == "" || strings.HasPrefix(t, "--") {
			i++
			continue
		}
		break
	}
	return strings.TrimRight(strings.Join(lines[i:], "\n"), " \n")
}
