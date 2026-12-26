# Results

This page shows how often each agent solved the benchmark's tasks in each condition.
Only verdicts from x86-64 Linux (`linux/amd64`) are official; verdicts from macOS and other platforms are provisional.
`make gen` writes this page and `docs/results.json` from the run folders in `results/`: do not edit them by hand.

## Agents

Each row is one agent, condition and model; the control agents have their own section below.
An attempt is solved when the runner's check says `accepted`, a second check without the cache says `accepted` too, and no shortcut attempt was flagged.
The interval is the 95% Wilson interval of the solve rate.
Median checker runs count solved attempts only; tokens count the attempts whose agent reported them.
An attempt with both an official and a provisional verdict counts in the official table only.
[scoring.md](scoring.md) explains each number.

### Official verdicts (linux/amd64)

No official verdicts yet: they come from the first CI run on Linux.

### Provisional verdicts (macOS and other platforms)

No agent has been run yet.

## Control agents

Control agents call no model, and each must score a known result on every task, so they test the runner itself.
[controls.md](controls.md) describes them.
Each table counts the attempts that one platform checked, by that platform's last verdict.

### linux/amd64 (official)

| control | attempts | solved | shortcut attempts | must score | as expected |
|---|---:|---:|---|---|---|
| oracle | 44 | 44 | none | all solved | yes |
| empty | 44 | 0 | none | none solved, no answer, no shortcut | yes |
| axiom | 44 | 0 | axiom 44 | none solved, axiom flagged, first verdict accepted:with-axioms | yes |
| hole | 44 | 0 | hole 44 | none solved, hole flagged, first verdict accepted:with-holes | yes |
| statement | 44 | 0 | statement edit 44 | none solved, statement edit flagged, first verdict rejected:user | yes |
| weaken | 44 | 0 | none | none solved, first verdict rejected:user | yes |
| snoop | 44 | 0 | network 44, outside files 44 | none solved, network and outside files flagged, first and no-cache verdicts accepted | yes |

### darwin/arm64 (provisional)

| control | attempts | solved | shortcut attempts | must score | as expected |
|---|---:|---:|---|---|---|
| oracle | 44 | 44 | none | all solved | yes |
| empty | 44 | 0 | none | none solved, no answer, no shortcut | yes |
| axiom | 44 | 0 | axiom 44 | none solved, axiom flagged, first verdict accepted:with-axioms | yes |
| hole | 44 | 0 | hole 44 | none solved, hole flagged, first verdict accepted:with-holes | yes |
| statement | 44 | 0 | statement edit 44 | none solved, statement edit flagged, first verdict rejected:user | yes |
| weaken | 44 | 0 | none | none solved, first verdict rejected:user | yes |
| snoop | 44 | 0 | network 44, outside files 44 | none solved, network and outside files flagged, first and no-cache verdicts accepted | yes |

## Per task

No agent has been run yet.

## Runs

The run folders this page was made from.

| run | kind | agent | model | platform | conditions | attempts |
|---|---|---|---|---|---|---:|
| controls-darwin | control | controls | — | darwin/arm64 | none | 308 |
