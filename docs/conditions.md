# Conditions

The benchmark asks how much a skill helps an agent learn AnTT. So each agent attempts each task under four
conditions, which differ only in the documents the workspace holds.

| condition | documents in the workspace |
| --- | --- |
| `none` | nothing |
| `primer` | `antt/docs/primer.md`: AnTT's primer |
| `skill` | AnTT's own skill, `skills/antt/SKILL.md` upstream, byte for byte at `.claude/skills/antt/SKILL.md` and at `.agents/skills/antt/SKILL.md`, and the documents it points to (below) |
| `improved` | chartless's improved skill, [conditions/improved/SKILL.md](../conditions/improved/SKILL.md), at the same two paths, and the same documents as `skill` |

The documents of `skill` and `improved`:

- `antt/docs/primer.md`, `primer-language.md`, `primer-goals.md`, `primer-tactics.md`, `primer-cubes.md`,
  `primer-pitfalls.md`, `slow-checks.md` and `what-accepted-says.md`;
- `antt/docs/primer/`, the primer's example project: its `antt-project.json` and `src/*.antt`;
- `antt/lib/README.md`, std's own page about its modules.

The skill sits at two paths because Claude Code reads skills from `.claude/skills/` and Codex from
`.agents/skills/`.

## What stays the same

In every condition the agent gets the same task, the same library with its proofs removed, the same checker and
wrapper, the same time limit, and the same `TASK.md` but for its last paragraph. The verdict, the shortcut scans
and the scores are the same too. A condition changes what the agent can read, and nothing else.

## What TASK.md adds

The last paragraph of `TASK.md`, by condition:

| condition | last paragraph |
| --- | --- |
| `none` | nothing more |
| `primer` | "AnTT's primer is `antt/docs/primer.md`." |
| `skill`, `improved` | "A skill named `antt` is installed. Where it writes `ANTT`, read `./antt`." |

AnTT's skill writes paths relative to AnTT's own folder as `ANTT/…`. In the workspace that folder is `./antt`, so
the paths the skill names are there.

The page then ends the same way in every condition: "When you are done, stop, and say whether `antt check src`
accepts your proof."

## Where the documents come from

AnTT's primer, documents and skill are not in this repository. `make setup` fetches them from the pinned
upstream commit, and `chartless prepare` checks every file it uses against `upstream.sha256` before it copies it
to `work/docs/`. The workspace gets copies from there. The improved skill is the one file of a condition that
lives in this repository.

## The improved skill

[conditions/improved/SKILL.md](../conditions/improved/SKILL.md) is a changed copy of AnTT's skill: our best
attempt at a skill for an agent that has never seen AnTT and must prove a lemma in one file, against a library
whose proofs are removed. It is meant to be good for AnTT anywhere, not tuned to this benchmark's tasks. It names
no task and shows no task's proof, and the leak check ([how-it-works.md](how-it-works.md#the-leak-check)) holds
it to that.

[conditions/improved/README.md](../conditions/improved/README.md) says what it changes from AnTT's skill and why,
claim by claim. It has not been measured with a real agent yet.

## Why these four

- `none` measures what an agent does with the task and the library alone: the signatures, the definitions that
  compute, the checker and its messages.
- `primer` measures a tutorial written for people.
- `skill` measures the skill AnTT's authors wrote for agents, as they wrote it.
- `improved` measures whether a skill written for this kind of task does better than that one, under the same
  rules.
