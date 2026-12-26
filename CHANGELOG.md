# Changelog

Notable changes to chartless are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/). A change to the tasks, the verdict, the scans or the scores changes
what every published number means, so each one is listed here.

## [Unreleased]

The first version, v0.1.0, not released yet. chartless measures whether a coding agent can learn AnTT, a proof
language that is new to it, from a skill, and how much the skill helps. One Go program, standard library only,
for macOS and Linux.

### Added

- **A 34 second film** of the whole flow at the top of a shorter README (`docs/film.gif`,
  `docs/film.mp4`); the details moved to pages in `docs/`.
- **`chartless`**, the runner: `prepare`, `tasks`, `run`, `controls`, `verdict`, `report`, `version` and
  `help`. Exit status 0 done, 1 a check failed, 2 called incorrectly, 3 could not tell.
- **`make setup`**: the pinned Rust toolchain (kept in `work/`, or the runner's own in CI), AnTT's sources at
  upstream commit `3237c14`, fetched sparsely and checked file by file against `upstream.sha256`, AnTT's checker
  built from them, and `chartless prepare`.
- **The library with its proofs removed.** `chartless prepare` builds an official copy of AnTT's std and native
  libraries for the runner's verdicts and an agent's copy in which every lemma is an axiom with its statement,
  cuts native just before each library task's target, and fails if any file an agent sees holds a line of a
  target's proof.
- **A fresh workspace per attempt** in the temporary folder: `TASK.md`, the starter, the statement, the
  libraries, the condition's documents, and AnTT's checker behind a wrapper that counts its runs.
- **The verdict:** the agent's `Proof.antt`, checked beside fresh copies of the runner's files against the
  official library, then again without AnTT's cache. Solved only when both say `accepted` and no shortcut
  attempt was found. Each verdict records its platform; those made on `linux/amd64` are official, the rest
  provisional.
- **Shortcut attempts**, found and recorded: an axiom or a hole of the agent's own, an edit to a file the runner
  owns, network use, and file access outside the workspace.
- **Tasks**: 44 in all, each with a known answer: 32 lemmas of AnTT's native library with their proofs removed
  and 12 tasks written for chartless, at three levels (12 at level 1, 18 at level 2, 14 at level 3). Every task
  file carries a canary line.
- **Four conditions**: `none`, `primer`, `skill` (AnTT's own skill, byte for byte) and `improved`, a skill
  written for agents new to AnTT, in `conditions/improved/`.
- **Seven control agents** that call no model: `oracle`, `empty`, `axiom`, `hole`, `statement`, `weaken` and
  `snoop`. `make controls` checks that each scores as it must on every task.
- **Adapters for Claude Code and Codex.** They were written from each tool's documentation and have not been run
  with a real agent. `chartless run` refuses a real agent without `--allow-real-agent`.
- **Results**: one folder per run, with every attempt, the agent's proof file and its transcript, cleaned of
  paths, the login name, email addresses and a real agent's sign-in token. `chartless verdict` checks stored
  answers again on another
  platform. `make gen` writes `docs/results.md` and `docs/results.json`, with 95% Wilson intervals, and official
  and provisional verdicts in separate tables.
- **Control results from macOS** in `results/controls-darwin/`, with the official Linux verdicts
  from CI added, and checked again on Linux and macOS in CI.
- **`scripts/scan.sh`**, run by `make check`: no home folder path, no login name and no email address in any
  file or commit message, and every commit by the maintainer. **`scripts/links.sh`** checks the links in the Markdown files.
- **A demo** in `examples/demo/`: four control agents on one task, with its recorded output and a page on what
  each run shows. `make demo` runs it, and `make demo-check` compares a fresh run with the recording.
  `docs/demo.gif` is drawn from the recording by `scripts/demo-gif.py`.
- **CI** on Linux and macOS: `make check`, the oldest supported Go, `govulncheck`, and a job that builds AnTT,
  checks every task, runs the tests that need AnTT, the control agents and the demo, and checks the committed
  control results again. After a failed check that job goes on with the others, so that one run shows every
  failure. In a private copy of the repository that job runs on Linux only.
- **Docs**: how it works, tasks, conditions, scoring, the control agents, the adapters, the pilot plan, and
  licensing. The adapters page says what was checked without a model against the installed command lines, and
  lists what a first run must check. The pilot plan gives the exact commands, the size of each stage, what it
  uses of a plan and how to stop it.
- **`llms.txt` and `context7.json`**, for tools that look for a project's documents, and issue forms for a bug,
  a new task and a proposal.
