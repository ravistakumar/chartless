# Measured

Run on 2026-12-21 on macOS 27.2 (Apple silicon), in a fresh clone, so the verdicts in this section are
provisional. No model was called. CI repeats `make check`, `make tasks-check`, `make controls` and
the demo on Linux and macOS. It also checks again the control attempts committed in `results/controls-darwin`,
made on 2026-12-19; its Linux verdicts on those are the official ones in [docs/results.md](results.md).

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
  ([docs/pilot.md](pilot.md)).
- **A release.** The release workflow has never run.
