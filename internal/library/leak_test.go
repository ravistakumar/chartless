package library

import (
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/ravistakumar/chartless/internal/task"
)

func TestProofLines(t *testing.T) {
	src := lines(
		"from std.Path use refl",
		"",
		"pub tri-twice : (n : ℕ) → tri n + tri n ≡ n * suc n",
		"unfolding tri",
		"tri-twice zero = refl",
		"tri-twice (suc n) =   -- the step",
		"    ap suc   (tri-twice n) ∙ add-comm-assoc n (n * suc n)",
		"  where",
		"    helper : ℕ → ℕ",
		"    helper k = k + k + k + k + k + k",
		"",
		"pub other : ℕ",
		"other = zero + zero + zero + zero + zero",
	)
	got := proofLines(src, "tri-twice")
	want := []string{"ap suc (tri-twice n) ∙ add-comm-assoc n (n * suc n)", "helper k = k + k + k + k + k + k"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if all := proofLines(src, ""); len(all) != 3 {
		t.Fatalf("every declaration's: %q", all)
	}
}

func TestDeclarationLines(t *testing.T) {
	md := "Prose that names target-lemma.\n\n```\npub target-lemma : A\ntarget-lemma = a\n```\n\n    pub target-lemma : B\n"
	if got := declarationLines("antt/docs/primer.md", md, "target-lemma"); !reflect.DeepEqual(got, []int{4}) {
		t.Fatalf("Markdown: %v", got)
	}
	if got := declarationLines("antt/docs/primer/src/X.antt", "mod _ where\n  pub target-lemma : A\n", "target-lemma"); !reflect.DeepEqual(got, []int{2}) {
		t.Fatalf(".antt: %v", got)
	}
}

// leakFixture builds a prepared work folder and a repository with one own task and one library task, with
// leaks planted in what the agent sees.
func leakFixture(t *testing.T) (string, string, *preparedState, []*task.Task) {
	t.Helper()
	ownProof := "ap suc (tri-twice n) ∙ add-comm-assoc n (n * suc n)"
	libProof := "ylemma (x ∷ xs) = cong-cons x (ylemma xs) ∙ refl-refl"
	work := fakeTree(t, map[string]string{
		"docs/antt/docs/primer.md":          "Clean prose.\n\nIt holds `" + ownProof + "` inline.\n",
		"docs/antt/docs/primer-language.md": "```antt\npub tri-twice : A\n```\n",
		"docs/skills/antt/SKILL.md":         "The official skill.\n",
		// The official copy, where the library task's target is.
		"lib/official/base/native/src/Y.antt": lines("pub ylemma : (xs : List A) → P xs", "ylemma [] = refl", libProof),
		// The agent copies.
		"lib/agent/base/antt-project.json":    "{}\n",
		"lib/agent/base/src/X.antt":           lines("pub x : ℕ", "x = zero"),
		"lib/agent/base/native/src/Y.antt":    lines("axiom pub tri-twice : (n : ℕ) → P n"),
		"lib/agent/lib-x/src/X.antt":          lines("pub x : ℕ", "x = zero"),
		"lib/agent/lib-x/native/src/Z.antt":   lines("-- "+libProof, "axiom pub z : ℕ"),
		"lib/agent/lib-x/native/src/Lib.antt": lines("pub mod Z"),
	})
	repo := fakeTree(t, map[string]string{
		"conditions/improved/SKILL.md": "Try this:\n\n    " + ownProof + "\n",
		"tasks/own-x/answer.antt":      lines("pub tri-twice : (n : ℕ) → P n", "tri-twice zero = refl", "tri-twice (suc n) =", "    "+ownProof),
		"tasks/own-x/Proof.antt":       lines("pub tri-twice : (n : ℕ) → P n", "tri-twice n = ?"),
		"tasks/own-x/Statement.antt":   lines("statement : (n : ℕ) → P n", "statement = tri-twice"),
		"tasks/lib-x/answer.antt":      lines("pub ylemma : (xs : List A) → P xs", "ylemma [] = refl", libProof),
		"tasks/lib-x/Proof.antt":       lines("pub ylemma : (xs : List A) → P xs", "ylemma xs = ?"),
		"tasks/lib-x/Statement.antt":   lines("statement = ylemma"),
	})
	tasks := []*task.Task{
		{ID: "lib-x", Origin: task.OriginLibrary, Name: "ylemma", Library: &task.Library{File: "antt/lib/native/src/Y.antt", Module: "native.Y", CutAt: "ylemma"}, Dir: filepath.Join(repo, "tasks", "lib-x")},
		{ID: "own-x", Origin: task.OriginOwn, Name: "tri-twice", Dir: filepath.Join(repo, "tasks", "own-x")},
	}
	st := &preparedState{
		Format: preparedFormat,
		Base:   copyState{OfficialStd: "lib/official/base", AgentStd: "lib/agent/base"},
		Docs:   []string{"antt/docs/primer-language.md", "antt/docs/primer.md"},
		Tasks: map[string]taskState{
			"lib-x": {Copy: copyState{OfficialStd: "lib/official/lib-x", AgentStd: "lib/agent/lib-x"}},
			"own-x": {Copy: copyState{OfficialStd: "lib/official/base", AgentStd: "lib/agent/base"}},
		},
	}
	return work, repo, st, tasks
}

func TestLeaks(t *testing.T) {
	work, repo, st, tasks := leakFixture(t)
	leaks, err := leaksIn(work, st, repo, tasks, checker{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range leaks {
		got = append(got, l.Task+" "+l.File+":"+strconv.Itoa(l.Line))
	}
	want := []string{
		"lib-x antt/lib/native/src/Z.antt:1",
		"own-x .agents/skills/antt/SKILL.md:3",
		"own-x .claude/skills/antt/SKILL.md:3",
		"own-x antt/docs/primer-language.md:2",
		"own-x antt/docs/primer.md:3",
		"own-x antt/lib/native/src/Y.antt:1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, l := range leaks {
		if l.What == "" {
			t.Errorf("a leak says nothing: %+v", l)
		}
	}
	if !strings.Contains(leaks[1].What, "improved condition's skill") {
		t.Errorf("the improved skill's leak: %q", leaks[1].What)
	}
	if !strings.Contains(leaks[5].What, "proves the statement when cited") {
		t.Errorf("a declaration in the library copy: %q", leaks[5].What)
	}

	// Without the planted lines, nothing leaks; the starter's clause heads are no leak.
	clean, cleanRepo, st, tasks := leakFixture(t)
	for p, s := range map[string]string{
		filepath.Join(clean, "docs", "antt", "docs", "primer.md"):                "Clean prose.\n",
		filepath.Join(clean, "docs", "antt", "docs", "primer-language.md"):       "Clean.\n",
		filepath.Join(clean, "lib", "agent", "base", "native", "src", "Y.antt"):  "axiom pub y : ℕ\n",
		filepath.Join(clean, "lib", "agent", "lib-x", "native", "src", "Z.antt"): "axiom pub z : ℕ\n",
		filepath.Join(cleanRepo, "conditions", "improved", "SKILL.md"):           "Clean.\n",
	} {
		if err := writeFile(p, []byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	leaks, err = leaksIn(clean, st, cleanRepo, tasks, checker{})
	if err != nil {
		t.Fatal(err)
	}
	if len(leaks) != 0 {
		t.Fatalf("leaks in a clean fixture: %+v", leaks)
	}
}
