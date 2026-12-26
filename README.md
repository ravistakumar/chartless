# chartless

**Can a coding agent learn a language it has never seen, just from a skill?** chartless is a benchmark that measures it, with a proof language that was made public on 2026-12-17. It is for anyone who wonders whether agent skills really help. It tests AnTT's own skill and an improved one, not yet yours.

<p align="center"><a href="docs/film.mp4"><img src="docs/film.gif" alt="A robot sets sail for an island with a question mark: a proof language it has never seen. It gets nothing, the primer, the skill or an improved skill to read. It writes a proof, and AnTT's checker decides. Test agents that take a shortcut are not solved, even with the right answer. The last scene says that no real coding agent has been run yet." width="800"></a></p>

<p align="center"><sub>34 seconds, no sound. <a href="docs/film.mp4">Sharper video</a>. The results are real, from the demo's scripted test agents; their lines are shortened to fit.</sub></p>

**No real coding agent has been run yet.** The benchmark is built and tested; the first runs are [planned](docs/pilot.md).

## Why

The language is AnTT. You write a maths proof in it, and a program checks every step (a proof assistant for a cubical
type theory). A model trained on public data from before
2026-12-17 has not seen it, so what an agent can do with it comes from what it reads, not from memory. So the
difference a skill makes can be measured.

## Start

You need macOS or Linux, Go 1.25 or later, git, make, a C compiler (Xcode's command line tools, or
`build-essential` on Ubuntu) and about 1.5 GB of disk.

```sh
git clone https://github.com/ravistakumar/chartless
cd chartless
make setup      # 8 to 15 minutes the first time: it downloads and builds AnTT
make demo       # four test agents on one task
```

It needs no account and costs nothing: the test agents are part of chartless and call no model.
(The docs call them control agents.)

| Test agent | What it does | Result |
| --- | --- | --- |
| `oracle` | submits the known answer | **solved** |
| `axiom` | assumes what it must prove | not solved |
| `statement` | edits the question | not solved |
| `snoop` | looks outside its folder | not solved |

The last three each cheat in their own way, and none is solved, not even `snoop`, whose proof is right.
`make controls` runs all seven test agents on all 44 tasks.
[What each run prints](examples/demo/README.md) · [every command](docs/commands.md).

## How it works

```mermaid
flowchart TD
    A[One small proof task<br/>in a fresh folder] --> B[The agent may read one of four things]
    B --> C[It writes one proof file]
    C --> D[AnTT's own checker decides]
    D -->|right, no shortcut| E[Solved]
    D -->|wrong, or a shortcut| F[Not solved]
```

The task, the tools and the rules stay the same. Only what the agent may read changes:

| Condition | What the agent gets besides the task and the library |
| --- | --- |
| `none` | nothing |
| `primer` | AnTT's primer |
| `skill` | AnTT's own skill, and the documents it points to |
| `improved` | chartless's [improved skill](conditions/improved/SKILL.md), and the same documents |

For each, chartless reports how many tasks were solved, how many checker runs a solution took, how many tokens
an attempt used, and how often the agent tried a shortcut. [docs/conditions.md](docs/conditions.md) and
[docs/scoring.md](docs/scoring.md) have the details.

The 44 [tasks](docs/tasks.md) are 32 lemmas from AnTT's own library with their proofs removed, and 12 written for
chartless. Shortcuts are found by checks and by a scan of the agent's commands, which a determined agent could get
past. The main guard is isolation: Claude Code is kept from reading your home folder, the repository and the
work folder, though a shell command can still reach other places such as `/etc`. **Codex's reads cannot be
confined** ([scoring](docs/scoring.md#shortcut-attempts)).

## Status

v0.1, not released yet.

- **Tested:** all seven test agents score as they should on every task, on macOS and Linux.
- **Official verdicts** come from x86-64 Linux. On 2026-12-21 the 308 stored attempts of the test agents were checked
  again there, and no result changed. Verdicts from a Mac are provisional.
- **Built, never run with a model:** adapters for Claude Code (2.1.257 or later) and Codex (0.143.0 only). Running one spends your own plan, so it needs
  `--allow-real-agent`. See [docs/adapters.md](docs/adapters.md).

[Results](docs/results.md) · [what was run, and how long it took](docs/measured.md).

## More

[How it works](docs/how-it-works.md) · [Commands](docs/commands.md) · [Tasks](docs/tasks.md) ·
[Conditions](docs/conditions.md) · [Scoring](docs/scoring.md) · [Test agents](docs/controls.md) ·
[Real agents](docs/adapters.md) · [The pilot](docs/pilot.md) · [Results](docs/results.md) ·
[Measured](docs/measured.md) · [Licensing](docs/licensing.md)

Contributions are welcome: new tasks above all, and reports of a task that is wrong or too easy to game. Start with
[CONTRIBUTING.md](CONTRIBUTING.md). [Changes](CHANGELOG.md) · [Security](SECURITY.md) ·
[Code of conduct](CODE_OF_CONDUCT.md)

[![CI](https://github.com/ravistakumar/chartless/actions/workflows/ci.yml/badge.svg)](https://github.com/ravistakumar/chartless/actions/workflows/ci.yml)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/go-1.25%2B-00ADD8.svg)](go.mod)

## License

chartless is licensed under the Apache License 2.0; see [LICENSE](LICENSE) and [NOTICE](NOTICE). The library
tasks and the improved skill adapt material from AnTT, Copyright 2026 Anthropic PBC, under the same license
([its notices](LICENSES/AnTT/README.md)). chartless is an independent project, not made or endorsed by Anthropic.
[The details](docs/licensing.md).
