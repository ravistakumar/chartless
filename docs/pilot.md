# Pilot plan

No real agent has run in chartless yet. This page is the plan for the first runs, for the maintainer to approve
stage by stage. Each stage spends the maintainer's own Claude plan (Claude Code signed in to a Pro or Max
subscription). Nothing is billed per use: no API key, no paid machine, no model weights.

## What the pilot is for

1. **Check the adapters against real runs.** The adapters are built from the agents' documentation. Several
   points are not settled by it (see [adapters.md](adapters.md), "To check in the pilot's smoke run"), above all the
   isolation: that the agent gets no web tools and no network, reads and writes only its workspace, and loads none
   of the maintainer's own settings, memory, skills or plugins.
2. **Measure time and plan usage per attempt**, so that the later stages can be sized before they start.
3. **Take a first look** at whether a skill helps: a few tasks in all four conditions.

## Before the first stage

- `make setup`, then `make controls`: every control agent must score as expected.
- Claude Code, signed in to the maintainer's plan, on PATH.
- An isolated sign-in for the runs: the maintainer runs `claude setup-token` once and exports
  `CLAUDE_CODE_OAUTH_TOKEN` in the shell that starts chartless. chartless runs each attempt with a fresh, empty
  Claude Code configuration folder, so the maintainer's own settings, memory, skills and plugins stay out of the
  benchmark; the token is how that empty configuration still uses the plan. chartless never writes the token
  anywhere.
- Note the plan's usage before and after each stage (the usage page of the Claude account, or Claude Code's
  own usage view).

Every command below needs `--allow-real-agent`; chartless refuses a real agent without it.

## Stage 1: smoke run (one attempt)

```
bin/chartless run --agent claude-code --condition skill --tasks <one level-1 task> --repeat 1 \
  --timeout 15m --allow-real-agent --keep
```

- **Time:** at most 15 minutes.
- **Plan usage:** about one long Claude Code session. This stage measures it: tokens are in the attempt's
  record, and the usage page shows the share of the plan's current window that one attempt takes.
- **Then check, before anything else runs:** the transcript and raw output (`--keep` keeps the workspace too);
  every item of "To check in the pilot's smoke run"; that the verdict, the checker runs and the tokens were
  recorded; that `scripts/scan.sh` finds nothing private in the results.
- **Stop** if any isolation item fails: fix the adapter first and repeat stage 1.

## Stage 2: small run (40 attempts)

10 tasks (3 at level 1, 4 at level 2, 3 at level 3, library and own tasks mixed) × 4 conditions × 1 run, one
attempt at a time, 20 minutes and 60 turns at most each.

- **Time:** at most about 13 hours; likely 4 to 8 hours, depending on what stage 1 measures. It can be split into
  several sittings: each attempt is stored as it finishes.
- **Plan usage:** about 40 times what stage 1 used. If stage 1 took more than 2% of a usage window, run stage 2
  over several windows, or cut it to 5 tasks.
- **Stop** at two rate-limit errors in a row, at any isolation failure, or when the maintainer says so.

## Stage 3: full run (decided after stage 2)

All tasks × 4 conditions × 2 runs: about 320 attempts. At stage 2's measured rate this is several days of a
plan's limits. Whether to run it, on which model, and how many repeats, is decided with stage 2's numbers in
hand.

## The second agent

The Codex adapter is built and tested from documentation too. It needs the maintainer's own ChatGPT plan with
Codex access and the sign-in step [adapters.md](adapters.md) describes. It runs only after the Claude Code pilot,
with its own smoke run first.

## Verdicts

Runs on this Mac give provisional verdicts: AnTT runs there without its cache. Published scores count only
verdicts from x86-64 Linux: once the results are pushed, CI re-checks every stored answer on GitHub's hosted
Linux runners with `chartless verdict` and uploads the run folders with the Linux verdicts added; the maintainer
commits those, and `make gen` then counts them as official.

## Known limits to watch

- The transcript scan is strict: a URL anywhere in a command, or a path outside the workspace (the home folder,
  `/etc`, the repository), flags the attempt, even when it was harmless. Temporary folders and the agent's own
  configuration folder do not count. Stage 1 shows how often an honest attempt is flagged.
- The scan reads command text, so a determined agent can get past it (a path built at run time, say). The
  stronger guard for Claude Code is its own read denies on the repository and the work folder; stage 1 checks
  that they hold.
- Codex cannot be kept from reading files outside its workspace; only the scan afterwards catches it.
- The primer's example project (`antt/docs/primer`) mounts the agent's copy of the library, whose lemmas are
  axioms, and its project file does not list the one it uses, so checking that example in a workspace is
  refused. The agent can still read it.

## Data

Every transcript is cleaned of home folders, the login name and email addresses before it is written. The
maintainer reviews the results of each stage before anything is published.
