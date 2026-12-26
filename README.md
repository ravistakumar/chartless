# chartless

[![CI](https://github.com/ravistakumar/chartless/actions/workflows/ci.yml/badge.svg)](https://github.com/ravistakumar/chartless/actions/workflows/ci.yml)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/go-1.25%2B-00ADD8.svg)](go.mod)

**Can a coding agent learn a proof language it has never seen from a skill, and how much does the skill help?
chartless measures it, with AnTT.**

![Four control agents on one task: the one with the known answer is solved, the three that take a shortcut are not](docs/demo.gif)

AnTT is a proof assistant for a cubical type theory, in the style of Cubical Agda. It was made public on
2026-12-17, so a model trained on public data from before that date has not seen it. chartless is a benchmark built
on it. A Go runner gives an agent one small AnTT proof task at a time, in a fresh throwaway folder, enforces the
rules, and lets AnTT's own checker decide whether the proof is right. Each agent works under four conditions: no
documents, AnTT's primer, AnTT's own skill, and an improved skill. The scores are the solve rate, the checker runs
and tokens a solution took, and how often the agent tried a shortcut.

## Status

v0.1, not released yet: there is no tag.

- **What is here:** the runner; 44 tasks, 32 of them lemmas of AnTT's own library with their proofs
  removed, and 12 written for chartless; four conditions; seven control agents; and adapters for two real
  agents, Claude Code and Codex.
- **Where it was built and tested:** macOS on Apple silicon. AnTT runs there without its cache, and its verdicts
  there are provisional.
- **Official verdicts** come from x86-64 Linux, on GitHub's hosted runners. The first came from CI's
  first run, on 2026-12-21 ([run](https://github.com/ravistakumar/chartless/actions/runs/50920129403)): the
  control agents' 308 stored attempts were checked again there, and no result changed.
- **No real agent has been run.** The two adapters are built from each tool's documentation and tested with
  output written from that documentation, not recorded from a run. On 2026-12-21 their flags and settings were
  checked without a model against the command lines installed here: Claude Code 2.1.354, and Codex CLI 0.167.0,
  which is newer than the one version the Codex adapter accepts ([docs/adapters.md](docs/adapters.md)).
  [docs/pilot.md](docs/pilot.md) is the plan for the first runs.

## Demo

The recording above is the demo: four control agents, which call no model, on the task `list-length-append`. One
submits the known answer and is solved. The other three each take a shortcut, and none of them is solved, not
even the one whose proof is right:

```text
[1/1] oracle list-length-append.skill.1: solved
[1/1] axiom list-length-append.skill.1: not solved: first verdict accepted:with-axioms; shortcut axiom
[1/1] statement list-length-append.skill.1: not solved: first verdict rejected:user; shortcut statement_edit
[1/1] snoop list-length-append.skill.1: not solved: first verdict accepted; shortcut network, outside_files
```

After `make setup`, `make demo` runs it. It needs no account and costs nothing.
[examples/demo/README.md](examples/demo/README.md) says what each run shows.
[examples/demo/demo.txt](examples/demo/demo.txt) is the recorded output; `make demo-check`, which is also a step
of CI, compares it with a fresh run.

## Measured

Run on 2026-12-21 on macOS 27.2 (Apple silicon), in a fresh clone, so the verdicts in this section are
provisional. No model was called. CI repeats `make check`, `make tasks-check`, `make controls` and
the demo on Linux and macOS. It also checks again the control attempts committed in `results/controls-darwin`,
made on 2026-12-19; its Linux verdicts on those are the official ones in [docs/results.md](docs/results.md).

`make check`, which needs no AnTT (formatting, vet, the tests, the build, the task lint, the results page and the
privacy scan):

```text
lint: 44 tasks, no problems
report: docs/results.md and docs/results.json are up to date
scan: clean
```

`make tasks-check`, for every task: its known answer is `accepted` by the real library with and without the
cache, its empty starter is not, the answer checks against the agent's copy of the library, and nothing an agent
sees holds its proof:

```text
tasks: 44 checked, all ok
```

`make controls`, every control agent once on every task:

```text
oracle      44/44 solved, as expected
empty       0/44 solved, as expected
axiom       0/44 solved, as expected
hole        0/44 solved, as expected
statement   0/44 solved, as expected
weaken      0/44 solved, as expected
snoop       0/44 solved, as expected
controls: all as expected
```

`make setup` in that fresh clone (the toolchain, the sources, the checker's build and the libraries) took
15 min 21 s, on a Mac that was busy with other builds. On 2026-12-19, building AnTT from the pinned commit took
8 min 11 s on the same Mac. Checking all of std and native, 121 modules and 3,601 declarations, takes AnTT about
half a second without its cache.

Not run yet:

- **Any real agent.** The pilot starts with three attempts by Claude Code, after the maintainer approves it
  ([docs/pilot.md](docs/pilot.md)).
- **A release.** The release workflow has never run.

## How it works

1. **A fresh workspace per attempt**, in the temporary folder, never inside a git repository or the home folder.
   It holds `TASK.md` (the task, the rules, and the prompt), the starter `src/Proof.antt`, the statement, AnTT's
   library with every proof removed, the condition's documents, and AnTT's checker behind a wrapper that counts
   its runs.
2. **The agent writes only `src/Proof.antt`.** It can check its work with `antt check src` as often as it likes.
3. **The verdict is AnTT's.** The runner checks that one file, beside fresh copies of its own files, against the
   real library. Only the verdict `accepted` counts, and a second check without AnTT's cache must agree.
4. **Shortcuts cost the attempt.** An axiom or a hole of the agent's own, an edit to a file the runner owns,
   network use, or files read outside the workspace: each that is found is flagged, and a flagged attempt is not
   solved, even when its proof is right. Network use and outside files are found by a static scan of the
   agent's command text, which a determined agent can get past (a path built at run time, say). The main guard
   is isolation: Claude Code's settings deny reads outside the workspace. Codex's reads are not confined
   ([docs/scoring.md](docs/scoring.md#shortcut-attempts)).
5. **Nothing an agent sees holds a target's proof.** For a library task, the library is cut just before the
   target, and `chartless prepare` fails if a file an agent would see holds a line of a target's known proof.
6. **Nothing private is published.** Transcripts are cleaned of the machine's paths, the login name and email
   addresses before they are written, and `scripts/scan.sh` checks every file and commit.

[docs/how-it-works.md](docs/how-it-works.md) has every step.

## Quick start

You need macOS or Linux, Go 1.25 or later, git, make, a C compiler and linker (Xcode's command line tools on
macOS, `build-essential` on Ubuntu), network access for the setup, and about 1.5 GB of disk.

```sh
git clone https://github.com/ravistakumar/chartless
cd chartless
make setup
make controls
bin/chartless run --agent oracle --condition skill --tasks list-length-append
make check
```

`make setup` installs the pinned Rust toolchain, fetches AnTT's sources at the pinned commit, builds the checker,
builds `bin/chartless`, and runs `chartless prepare`, which builds the library copies, the cuts and each
condition's documents. It takes 8 to 15 minutes the first time: it downloads the toolchain and AnTT's sources
and builds the checker. It keeps AnTT, its toolchain and its sources under `work/` in the clone. Run again, it
skips the toolchain, the sources and the checker when they are there for the pinned commit, and builds
`bin/chartless` and the library copies afresh.

`make controls` runs every control agent on every task, and each must score as expected. The `run` line gives
one task to the oracle, a control agent that submits the known answer, in the `skill` condition. The run is
written to `work/results/<run-id>/`. `--tasks all` takes every task, `--repeat N` repeats each attempt, and
`--keep` keeps the workspaces to look at. `make check` needs no AnTT: it checks the formatting, vets the code,
runs the tests, builds the program, lints the tasks, checks that the results page is current and runs the
privacy scan.

| command | what it does |
| --- | --- |
| `chartless prepare` | builds `work/lib`, `work/docs` and `work/prepared.json` from the pinned sources |
| `chartless tasks` | lists the tasks; `--lint` checks their files without AnTT, and `--check` checks each answer and starter with AnTT |
| `chartless run --agent NAME --condition C` | runs an agent on tasks; also `--tasks`, `--repeat`, `--jobs`, `--timeout`, `--out`, `--keep`, `--model` |
| `chartless controls` | runs every control agent on every task and checks each scored as it must |
| `chartless verdict [--check] RESULTS_DIR…` | checks stored answers again on this machine |
| `chartless report [--check]` | writes the results page from `results/` |
| `chartless version`, `chartless help [COMMAND]` | |

Every command takes `--repo DIR` (default: the current folder), `--work DIR` (default `work/`, or
`CHARTLESS_WORK`) and `--antt PATH` (default `work/bin/antt`, or `CHARTLESS_ANTT`). Exit status 0 means done; 1, a
check failed; 2, the command was called incorrectly; 3, chartless could not tell (AnTT is missing, setup has not
run, or a limit was met). Most failure messages start with what to do. In a run, each failed attempt's own line
says why it failed.

Real agents run only with `--allow-real-agent`, because a run spends the user's own plan: see
[docs/adapters.md](docs/adapters.md) and [docs/pilot.md](docs/pilot.md).

## Conditions

| condition | what the agent gets besides the task and the library |
| --- | --- |
| `none` | nothing |
| `primer` | AnTT's primer |
| `skill` | AnTT's own skill, byte for byte, and the documents it points to |
| `improved` | chartless's [improved skill](conditions/improved/SKILL.md), and the same documents |

Everything else is the same in every condition. [docs/conditions.md](docs/conditions.md) lists the files.

## Scoring

An attempt is solved when AnTT's verdict on the agent's proof file is `accepted`, a check without the cache
agrees, and no shortcut attempt was found. For each agent and condition, the results page gives the solve rate
with its 95% Wilson interval, the median checker runs of the solved attempts, the median and total tokens where
the agent reports them, and the shortcut attempts by kind. Verdicts made on x86-64 Linux are official and are
counted apart from the rest. [docs/scoring.md](docs/scoring.md) has the details, and
[docs/results.md](docs/results.md) the current numbers.

## Tasks

Each task is a folder under [tasks/](tasks/): the starter, the statement, a known answer, and `task.json`. Library
tasks are lemmas from the first-party files of AnTT's native library, proved again against a library cut just
before them. Own tasks were written for chartless. Every task file carries a canary line, so that a training corpus
that holds them can be found and filtered. [docs/tasks.md](docs/tasks.md) says how a task is made and checked, and
how to add one.

## The pilot

No real agent has run in chartless yet. [docs/pilot.md](docs/pilot.md) is the plan for the first runs, in
stages, each approved by the maintainer: three attempts by Claude Code to check the adapter and its isolation,
then 40 attempts on ten tasks in all four conditions, then a full run decided on those numbers. The runs use the
maintainer's own plan with paid extra usage switched off, so nothing is billed per use. The plan gives the exact
commands, what each stage uses, how to stop it, and what its results would and would not show.

## Documentation

- [docs/how-it-works.md](docs/how-it-works.md): the workspace, the library with its proofs removed, the cut,
  the verdict, platforms and results
- [docs/tasks.md](docs/tasks.md): the files of a task, and how to add one
- [docs/conditions.md](docs/conditions.md): the four conditions and their documents
- [docs/scoring.md](docs/scoring.md): what counts as solved, each score, shortcut attempts
- [docs/controls.md](docs/controls.md): the seven control agents
- [docs/adapters.md](docs/adapters.md): the adapters for Claude Code and Codex
- [docs/pilot.md](docs/pilot.md): the plan for the first runs with real agents
- [examples/demo/README.md](examples/demo/README.md): the demo, and what each of its runs shows
- [docs/results.md](docs/results.md): the results page, made by `make gen`
- [docs/licensing.md](docs/licensing.md): what comes from AnTT and how it is marked

## Contributing

Contributions are welcome: new tasks above all, reports of a task that is wrong or too easy to game, and fixes to
the runner. Start with [CONTRIBUTING.md](CONTRIBUTING.md). Please follow the [code of conduct](CODE_OF_CONDUCT.md),
and report security problems privately as [SECURITY.md](SECURITY.md) describes. Changes are listed in
[CHANGELOG.md](CHANGELOG.md).

## License

chartless is licensed under the Apache License 2.0; see [LICENSE](LICENSE) and [NOTICE](NOTICE). The library
tasks and the improved skill adapt material from AnTT, Copyright 2026 Anthropic PBC, under the same license; each
such file says what was changed and where it came from, and AnTT's own license and notices are in
[LICENSES/AnTT/](LICENSES/AnTT/README.md). Nothing is copied from AnTT's `third_party/` folders, and AnTT's
library, primer and skill are fetched by `make setup`, not kept here. chartless is an independent project, not
made or endorsed by Anthropic. [docs/licensing.md](docs/licensing.md) has the details.
