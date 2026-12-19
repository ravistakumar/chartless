---
name: antt
description: Write, check and fix definitions and proofs in AnTT, a cubical type theory with Agda-like syntax. Use for .antt files, antt-project.json, and AnTT errors or goals, above all to prove a stated lemma against a library.
license: Apache-2.0
---
<!-- Copyright 2026 Anthropic PBC. SPDX-License-Identifier: Apache-2.0. Changed by chartless: reordered for a first-time user, with a tested toy worked file, grep patterns that also find axioms, quoted error messages and a plain rule for when a proof is done, from AnTT's skills/antt/SKILL.md at upstream commit 3237c14. -->

# Proving in AnTT

A proof is a term. There are no tactic scripts: `omega`, `grind`, `rw` and `simp` are terms that stand where a proof is expected. Lean and Agda habits give wrong text, so copy the shapes below and never guess a spelling. Paths here are relative to the AnTT folder, written `ANTT`. Run `antt` from the folder that holds `antt-project.json`.

## The loop

```
antt check --allow-holes src/Foo.antt   # while working: goals and errors of one file
antt check src                          # to finish: exit 0 means no hole and no error
antt report src | grep '^  "verdict"'   # the verdict word
antt type src/Foo.antt native.Nat.add_comm   # the type of any name, also an imported one
antt info src/Foo.antt:12:7             # what stands at a line and column: a goal, a name's type
antt nf src/Foo.antt NAME               # compute a definition
```

1. Write the signature and one clause `f x y = ?`. Check the file and read the goal: the context, then the line after `⊢`.
2. Split into clauses, put a named hole `?step` in each, check again. Fill from the outside in.
3. On a refusal, read its first sentence. It mostly says what to write: a `use` line, an `unfolding` line, a clause.
4. Done means: `antt check src` exits 0, and the file has no `?`, no `axiom` and no `postulate`-like trick. Nothing else counts.

`--allow-holes` exits 0 with holes left. It is for working, never proof of being done. Exit status: 0 accepted, 1 refused, 2 wrong call, 3 a limit was met. A `Parse` error voids the whole file and hides the others: fix it first. To try a term at a goal, write `{! e !}`; `rw e ?` and `simp L ?` show what is left. Ignore a stderr line starting `antt: cache:`; it says the run used no cache, and verdicts are unaffected.

## The shape of a file

```antt
from Prim.Native.Nat use suc, zero, ℕ, ◌*◌, ◌+◌
from native.List use length
from std.Bool use Bool, false, true
from std.List use List, [], ◌++◌, ◌∷◌
from std.Path use ap, refl, sym, ◌∙◌, ◌≡◌

-- A definition: signature, then clauses. No keyword.
stride : ℕ → ℕ
stride zero = 1
stride (suc n) = stride n + 3

-- Induction is recursion: the recursive call is the hypothesis.
-- `unfolding` lets the body see through `stride`. It sits under the signature.
stride-closed : (n : ℕ) → stride n ≡ 3 * n + 1
unfolding stride
stride-closed zero = refl
stride-closed (suc n) = omega (stride-closed n)

-- A section binds a level and a type for every line indented under it.
mod _ {ℓ} {A : Type ℓ} where
  spread : A → List A → List A
  spread s [] = []
  spread s (x ∷ xs) = x ∷ s ∷ spread s xs

  spread-length : (s : A) (xs : List A) → length (spread s xs) ≡ length xs + length xs
  unfolding spread
  spread-length s [] = refl
  spread-length s (x ∷ xs) = omega (spread-length s xs)

  spread-append : (s : A) (xs ys : List A) → spread s (xs ++ ys) ≡ spread s xs ++ spread s ys
  unfolding spread
  spread-append s [] ys = refl
  spread-append s (x ∷ xs) ys = ap (λ r. x ∷ s ∷ r) (spread-append s xs ys)

data Dial : Type 0 where
  low mid high : Dial

turn : Dial → Dial
turn low = mid
turn mid = high
turn high = low

turn-thrice : (d : Dial) → turn (turn (turn d)) ≡ d
unfolding turn
turn-thrice low = refl
turn-thrice mid = refl
turn-thrice high = refl

loud : Dial → Bool
loud high = true
loud _ = false

loud-turn : (d : Dial) → loud (turn d) ≡ true → d ≡ mid
unfolding loud turn
loud-turn d h = grind_qf

bridge : (f : ℕ → ℕ) (a b c : ℕ) → a ≡ b → c ≡ b → f a ≡ f c
bridge f a b c p q = ap f (p ∙ sym q)
```

- `use` lines name everything the file writes: types, functions, constructors (`[]`, `◌∷◌`, `zero`, `suc`, `true`), `refl`, and operators by their `◌` form (`◌+◌`, `◌≡◌`, `◌∙◌`). A constructor that is not imported is read as a variable in a pattern.
- Levels follow the name only: `f {ℓ} : {A : Type ℓ} → …`. Inside `mod _ {ℓ} {A : Type ℓ} where`, every line is indented the same, the `unfolding` line too, and the section's binders are implicit arguments of each member.
- `unfolding f g` stands on the line right under the signature, at its column, once per declaration.
- A name is visible only below its declaration. A `where` block under a clause holds helpers, each with its signature, indented under it.
- `pub` makes a name visible to other modules. A `pub` signature cannot name a private definition: mark it `pub` too.

## Characters

Write these exact characters. Copy them from here or from the library; no ASCII spelling works.

| write | code point | not |
|---|---|---|
| `→` arrow, `λ x. e` | U+2192, U+03BB | `->`, `fun x =>`, `λ x →` |
| `≡` path type | U+2261 | `=`, `==` |
| `∷` list cons | U+2237 | `::` |
| `∙` path join `p ∙ q` | U+2219 | `·` U+00B7, `•` U+2022 |
| `◌` in operator names `◌+◌` | U+25CC | `_+_` |
| `ℕ`, `ℓ` | U+2115, U+2113 | `Nat`, `l` |
| `↦` in `elim` cases | U+21A6 | `=>`, `->` |
| `×` pairs and Σ, `⊎` either | U+00D7, U+228E | `*`, `∧`, `∨`, `+` |
| `≤`, `≢`, `¬`, `⊥`, `↔` | U+2264, U+2262, U+00AC, U+22A5, U+2194 | `<=`, `/=`, `~`, `False`, `<->` |
| `⟨ ⟩`, `∎` in chains | U+27E8, U+27E9, U+220E | |

Put spaces around operators: `a+b` is one name. Brackets need spaces inside: `[ 1, 2 ]`, and a tactic's list goes in parentheses, `rw (a, b) t`. Indent with spaces; a tab is a `Parse` error.

## Proof shapes

| goal | write |
|---|---|
| both sides compute to the same thing | `refl` (under `unfolding` for your own definitions) |
| induction on a list or `ℕ` | one clause per constructor; the recursive call on the smaller argument is the hypothesis |
| `f a ≡ f b` from `p : a ≡ b` | `ap f p`; under a context, `ap (λ r. x ∷ r) ih` |
| turn a path around, chain two | `sym p`, `p ∙ q` |
| move a fact along a path | `subst P p u`, or `transport p a` between types |
| a chain to read | `a ≡⟨ p ⟩ b ≡⟨ q ⟩ c ∎` (import `◌≡⟨◌⟩◌`, `◌∎` from `std.Path`) |
| native numbers: `≤`, `<`, `≡`, `≢`, linear | `omega`, with facts listed: `omega (ih, h)` |
| clashing numbers prove anything | `absurd omega` |
| code that branches on `Bool` or on your own data | `grind_qf` under `unfolding` |
| numbers with `%`, `*`, tests like `ltb a b ≡ true` | `grind` |
| `a ≡ b` from equations; constructors apart | `cc` |
| rewrite with lemmas | `rw (l1, l2) t`, `rw l1 at h`; `simp (l1, l2)` until nothing fits |
| `A ↔ B` | a pair `(λ a. …, λ b. …)`; of a lemma, `.0` is `A → B`, `.1` is `B → A` |
| `(m : ℕ) × P m` | a pair `(witness, proof)`; `A × B × C` is one flat triple `(a, b, c)` |
| `A ⊎ B` | `inl a` or `inr b` (`std.Logic`) |

No tactic does induction. Split by clauses and pass the recursive call: `omega (spread-length s xs)`. Try `omega`, then `grind`, before a proof by hand. `omega`, `grind`, `grind_qf` and `cc` also read the hypotheses in scope; `rw` and `simp` use only their list. A lemma in a list may take arguments: `rw (add_comm a b)`. To split on a value and keep the equation, pass it and `refl` to a `where` helper with clauses (`go (f n) refl`).

## Definitions are shut

A definition does not compute for its users, not even in its own file, until `unfolding f` stands under the signature. Tactics obey this too: to `omega` and `grind` a shut call is an unknown.

- `abbrev f` unfolds everywhere. Outside its module, `f` can be unfolded only if it is `abbrev pub` or `unfoldable pub`; else use its lemmas. `grep` the definition to see which it is.
- A goal says what a stuck call waits for, as "`length xs` computes no further: `length` matches on `xs`". Split on that variable.

## Two kinds of ℕ

The native `ℕ` (`Prim.Native.Nat`) is the one to use: `omega` and `grind` read it, and closed terms compute (`2 * 3 + 1 ≡ 7` by `refl`). `n + 0` and `n + 1` do not compute with a variable `n`: use `omega`. The unary `ℕ` of `std.Nat` is slow and the tactics refuse it. Each has its own `length`: `native.List` counts in native numbers, `std.List` in unary ones. Mixing them gives "expected type `ℕ`, but this has type `std.Nat.ℕ`": take the function from `native`.

Match on `zero` and `suc n`, never `0` or `n + 1`. `n < m` is `suc n ≤ m`. Subtraction stops at 0, and `n / 0` is 0. Decide with `dec_le`, `dec_lt` (`native.Decide`), or test with `leb`, `ltb`, `eqb` (`native.Bool`).

## Finding a lemma

There is no `exact?`. Search the library's sources; signatures stay readable even where proofs are not there, and a lemma may stand as `axiom pub`:

```
grep -rnE '^ *((instance|pattern|unfoldable|abbrev|axiom|pub) )*length-append( \{[^}]*\})? :' ANTT/lib/src ANTT/lib/native/src
grep -rnE -A2 '^ *((instance|pattern|unfoldable|abbrev|axiom|pub) )*[^ ]*replicate[^ ]*( \{[^}]*\})? :' ANTT/lib/native/src
grep -rnE '^ *((instance|pattern|unfoldable|abbrev|axiom|pub) )*[^ ]+( \{[^}]*\})? :.*length \(take' ANTT/lib/native/src
antt type src/Foo.antt native.Nat.add_comm
```

The first finds a name, the second every name with a piece in it (`-A2` shows signatures that go on for lines), the third a lemma by what it states. Then ask `antt type` for the exact type.

Names follow Lean's, respelled: snake case inside a word, a dash between two names. So `add_comm`, `le_refl`, but `zero-add`, `length-append`, `add-suc`. A `Scope` error for an unknown name offers the `use` lines that would bring it in: pick the module of your type. `ANTT/lib/README.md` lists the modules. The common ones:

| module | holds |
|---|---|
| `std.Path` | `◌≡◌`, `refl`, `sym`, `◌∙◌`, `ap`, `subst`, `transport`, `fun_ext`, chains |
| `std.Logic` | `◌⊎◌`, `inl`, `inr`, `◌↔◌`, `◌≢◌` (`absurd` is built in: never import it) |
| `std.List` | `List`, `[]`, `◌∷◌`, `◌++◌`, `map`, `foldr`, `reverse`, `filter` and their lemmas |
| `std.Bool` | `Bool`, `true`, `false`, `cond`, `not`, `◌&&◌`, `◌||◌` |
| `Prim.Native.Nat` | native `ℕ`, `zero`, `suc`, `◌+◌`, `◌*◌`, `◌-◌`, `◌/◌`, `◌%◌`, `◌≤◌`, `◌<◌`, `min`, `max`, `pred` |
| `native.Nat` | laws of native numbers: `add_comm`, `add-suc`, `suc-add`, `le_trans`, … |
| `native.List` | native `length`, `take`, `drop`, `get_or`, and their lemmas |
| `native.Bool`, `native.Decide` | `leb`, `ltb`, `eqb`; `dec_le`, `dec_lt` |

## First errors and their fixes

Each line is the start of a message AnTT printed.

| message | fix |
|---|---|
| `Parse: tab character (U+0009): write spaces` | indent with spaces |
| ``Parse: `,` cannot continue the declaration here (note: `[1` was read as one name`` | `[ 1, 2 ]`, spaces inside brackets |
| ``Parse: `=` cannot continue the declaration here`` | a path type is `≡` |
| ``Parse: this line was read as a continuation of the declaration above, which cannot go on with `pub` `` | a new declaration starts at the block's column: fix the indentation |
| `Parse: this is neither a signature `f : A` nor a definition` | no `theorem`, `lemma`, `def`: write `f : A`, then clauses |
| ``Scope: `->` is not in scope; a function type is written with `→` `` | `→`; likewise `fun` → `λ x. e`, `sorry` → `?`, `by` → nothing |
| ``Scope: `a+b` is not in scope: it was read as one name`` | `a + b` |
| ``Scope: `add_comm` is not in scope; if you mean a library's `add_comm`, add `from native.Int use add_comm`, `from native.Nat use add_comm` or …`` | add the `use` line for your type's module |
| ``Scope: `·` is not in scope`` | the join is `∙` U+2219 |
| ``Scope: a numeral cannot stand in a pattern`` | `zero`, `suc n` |
| ``OverlappingClauses: … `zero` names no constructor here, so it is a variable`` | import the constructor: `from Prim.Native.Nat use zero` |
| ``Scope: … `∷` was read as a variable in this pattern, because the constructor `◌∷◌` is not in scope`` | `from std.List use ◌∷◌` |
| ``ConstructorOfWrongType: … bring in the `refl` of paths with a `use` line`` | `from std.Path use refl` |
| ``Scope: module `std.Logic` has no `absurd` that can be named from here`` | `absurd` is built in: take it off the `use` line |
| ``Scope: … `double` is private and stands in the signature of `double-twice`, which is `pub` `` | mark `double` `pub` |
| ``TypeMismatch: … write the line `unfolding double` under the signature`` | add that line |
| ``TypeMismatch: expected type `n + 1 ≡ suc n`, but this has type `n + 1 ≡ n + 1` `` | not by `refl`: `omega` |
| ``TypeMismatch: expected type `ℕ`, but this has type `std.Nat.ℕ` `` | take the function from `native` |
| ``TacticRefused: … `omega`: the goal does not follow from what it read. All of that holds, and the goal fails, at …`` | it shows values that break the goal: list the fact it lacks, often the recursive call, `omega (ih)` |
| ``unsolved ?1 … was not determined`` + "to decide it, write: ◌≡◌ {A = ▢}" | give the type: `◌≡◌ {A = List ℕ} [] []`, or a typed `let` |
| ``CannotInfer: … the numeral `1` takes its meaning from the type expected here`` | write `zero` for `0`, or fix the type with `{A = ℕ}` |
| ``RewriteNoOccurrence: … no part of the goal … is an instance of`` | look at the goal with `?`; give the lemma arguments, or another lemma |
| ``MissingCases: no clause covers the case `r (_ ∷ _)` `` | write that clause |
| ``NotStructural: … write the pattern's own variable at the argument that gets smaller`` | recurse on a variable of the pattern |
| ``DependsOnUnadmitted: … depends on `helper`, which was rejected`` | fix `helper` first |
| `(not in scope)` after a name in a goal's context | bind it on the left: `f {a} {b} h = …` |

Two messages suggest something you must not do. ``Scope: … `p` is declared but not defined: … `axiom p : …` `` mostly means a clause is indented at the wrong column, out of its section: fix the indentation, never write `axiom`. `AxiomNotAccepted: … add "…" to the list "axioms" … or pass --allow-axioms` means you wrote an axiom: delete it and prove the statement.

## Habits to drop

| Lean or Agda | AnTT |
|---|---|
| `theorem`, `lemma`, `def`, `example` | a named signature, then clauses |
| `by simp [a, b]`, `rw [a] at h` | `simp (a, b)`, `rw a at h`: terms, no `by` |
| `sorry`, `{!!}` | `?name`; `_` asks AnTT to infer and is no hole |
| `import`, `open import`, `_+_` | `from M use a, ◌+◌` |
| `Prop`, `Set`, `Type`, `Type u` | `Type 0`, `Type ℓ` |
| `rfl`, `symm`, `trans`, `cong`, `funext` | `refl`, `sym`, `p ∙ q`, `ap f p`, `fun_ext` |
| `∧`, `Σ`, `∃`, `∨`, `True`, `False` | `×`, `(x : A) × P x`, `⊎`, `Unit {0}`, `⊥` |
| `>`, `≥`, `≠` | `b < a`, `b ≤ a`, `≢` |
| `p.1`, `fst`, `⟨a, b⟩` | `p.0` is the first field, `p.1` the second; `(a, b)` |
| `f {ℕ}`, `@f` | `f {A = ℕ}`; bare braces hold levels |
| `(e : T)` | `let x : T = e in …` |
| `match`, `cases`, `if then else` | clauses, `elim e [ p ↦ a \| q ↦ b ]`, `cond c a b` |
| absurd pattern `()` | `elim h [ ]` for `h : ⊥`, or `absurd omega` |
| `variable`, `section` | `mod _ {ℓ} {A : Type ℓ} where`, indented |
| `termination_by` | structural recursion only |
| `postulate` | `axiom`, which a proof must never add |

Slips that AnTT may accept with another meaning: a pattern name that is no constructor in scope binds a variable; `yes` and `no` are constructors; `elim t [ … ]` does not put the constructor in place of `t` in the goal (use clauses); `p.1` of a pair is its second part.

## What counts

"Accepted" means the kernel checked every declaration, with no hole, against the axioms the project file lists. `antt check src` exits 0, and `antt report` says `accepted`, or `accepted:with-axioms` when the proof uses lemmas that the project accepts as axioms (as when a library's proofs are removed); either is a pass if the axioms are the library's. It fails when anything is left open: a hole `?`, an axiom you wrote, a statement or project file you changed, a refused declaration it rests on. Never edit `antt-project.json` or the statement you were given.

## At a limit

`ResourceLimit` (exit 3) says nothing against the text. Give the tactic less: lemmas with their arguments, `only (…)`, a step stated as a lemma. Shorten the `unfolding` line. If it compares two big types that should be equal, prove that as a lemma at variables and rewrite.

## Where to read more

Search by heading, `grep -n '^#' ANTT/docs/primer*.md`, and read only that section.

| for | open |
|---|---|
| syntax, implicits, records, `data`, modules | `ANTT/docs/primer.md` §4, `ANTT/docs/primer-language.md` |
| goals, holes, an error's exact meaning | `ANTT/docs/primer-goals.md` |
| what a tactic reads and why it refused | `ANTT/docs/primer-tactics.md` |
| arithmetic and native lists | `ANTT/docs/primer.md` §6; `ANTT/lib/native/src/OmegaExamples.antt` |
| slow checks | `ANTT/docs/slow-checks.md`, `ANTT/docs/primer-pitfalls.md` |
| what a verdict means | `ANTT/docs/what-accepted-says.md` |
