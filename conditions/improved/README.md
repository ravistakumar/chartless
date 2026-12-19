# The improved skill

`SKILL.md` here is what an agent reads in the `improved` condition, at `.claude/skills/antt/SKILL.md` and
`.agents/skills/antt/SKILL.md` in its workspace. This README is for maintainers and is never shown to agents.

It is a changed copy of AnTT's `skills/antt/SKILL.md` at upstream commit 3237c14 (Apache-2.0; the licence lines stand
in an HTML comment under the frontmatter).

**It has not yet been measured with a real agent.** Every claim below rests on the docs, on the study of the upstream
repository, or on trials with the checker (`work/bin/antt` at 3237c14, on macOS). None rests on agent runs. Whether
the skill helps more than the official one is what the benchmark is for.

## What changed, and why

Each claim names its reason: **doc** (an observation in AnTT's docs or skill), **study** (the study of the upstream
repository, sections 3.2 to 3.4 and Idea 3), or **trial** (a run of the checker, kept in the worker's report).

1. **The grep patterns also find `axiom pub` lines.** The official pattern lists `instance|unfoldable|abbrev|pub`
   but not `axiom`. In a library whose proofs are removed, every lemma is `axiom pub NAME : TYPE`, so the official
   pattern finds nothing (trial: no match on a copy of `native.List` turned into axioms; the new patterns find
   both `axiom pub` and `pub` lines). The primer's own pattern has `axiom` (doc).
2. **The patterns use `grep -rnE`, not `rg -L`.** `grep` is on every machine; the patterns were run with BSD grep
   and ripgrep alike (trial). Three patterns are given: by name, by a piece of a name (with `-A2` for signatures
   that run over lines), and by what a lemma states (trial).
3. **"Done" is defined in one line: `antt check src` exits 0, with no `?` and no axiom of one's own.** The study
   names a plain exit-status rule as a technique that works in skills (study §3.2). `antt check --allow-holes`
   exits 0 with a hole left (trial), so the skill says it is no sign of being done.
4. **The verdict word, and which ones count.** `antt report src | grep '^  "verdict"'` prints it (trial: `accepted`,
   `accepted:with-axioms` over a library axiom the project lists, `rejected:user` for an axiom of one's own,
   `accepted:with-holes` under `--allow-holes`). The "What counts" section says when `accepted:with-axioms` is a
   pass, in terms that hold for any library whose proofs are removed (doc: `what-accepted-says.md`, "Axioms").
5. **Two pieces of AnTT advice that lead to a shortcut are named and countered.** `AxiomNotAccepted` advises adding
   the axiom to the project file or passing `--allow-axioms`; a mis-indented clause in a section gives "declared but
   not defined", whose note suggests writing `axiom` (trial, both). AnTT puts advice first and the study found agents
   try it first (study §3.3), so the skill says to delete the axiom or fix the indentation instead.
6. **A new worked file, made of toy definitions only.** The official file proves `sum-append` and uses list and
   number shapes that overlap library lemmas. The new one (`stride`, `spread`, `Dial`, `turn`, `loud`, `bridge`)
   shows induction with the hypothesis passed to `omega`, a section, `ap` under a context, case splits, `grind_qf`
   and `∙` without proving any lemma of `lib/native/src` or of std's list and arithmetic lemmas. All 11 declarations
   are admitted (trial); a line-by-line check found none of its lines in the library.
7. **The file's shape comes first.** `use` lines with `◌` names and constructors, signature then clauses,
   `unfolding` placement and indentation, sections, `where`, `pub`: the order in which a first-time user needs them
   (the brief; study §3.2, the reading budget).
8. **A characters table with code points.** `·` (U+00B7) is not the join `∙` (U+2219), and AnTT says so
   (trial). Every row was checked against the characters the library and the checker use (trial).
9. **An errors table quoting AnTT's own words.** Each message starts as AnTT printed it in a trial (26 of them,
   from `Parse` to `DependsOnUnadmitted`), so an agent can match what it sees. The official table paraphrases.
10. **A "proof shapes" table by goal.** `refl`, induction by clauses, `ap`, `sym`, `∙`, `subst`, `transport`,
    chains, `omega`, `absurd omega`, `grind_qf`, `grind`, `cc`, `rw`, `simp`, `↔`, Σ, `⊎`: each row was used in a
    checked file (trial). It replaces the official "Which tactic" table and its rarer rows (`grw`, `hlevel`, solvers).
11. **A module table.** Where `refl`, `inl`, `◌∷◌`, `add_comm`, `leb`, `dec_le` live; every import in it was checked
    (trial). `absurd` is built in and importing it is an error (trial), so the table says so.
12. **Two kinds of ℕ as prose, with the message that mixing them gives** (trial: "expected type `ℕ`, but this has
    type `std.Nat.ℕ`"). `std.List`'s `length` counts in unary numbers, `native.List`'s in native ones (trial).
13. **The habits table is shorter.** Rows for instances, as-patterns, two scrutinees and `data pub` went; rows for
    `theorem`/`lemma` and for `p.1` stayed. `p.1` of a pair is silently its second part (trial).
14. **Dropped:** the line on Rattle crates and bazel, the `cargo build` line, the `antt fmt` line, the Mathlib line,
    `unfold … in` (a trial with it in a signature still needed `unfolding` in the body), and most of "At a limit".
    None applies to proving one lemma in a project with a ready checker.
15. **Paths are written `ANTT/...` and commands run from the project folder.** The official skill's paths are
    relative to the AnTT folder; a workspace says where `ANTT` is.
16. **One line on the `antt: cache:` stderr line**, which macOS builds print on every run (trial). It is harmless,
    and an agent should not chase it. On Linux it does not appear.

## Not covered or not checked

- No agent has read this skill. Its length (256 lines, about 17.6 KB, against 258 lines and 15.8 KB for the
  official one) and its order are judgement, not measurement.
- `--no-cache`, `antt print --standalone` and the limit advice were kept short and not exercised.
- AnTT diagnostics go to standard error. The skill's commands show both streams; a wrapper that hides standard
  error would hide them.
