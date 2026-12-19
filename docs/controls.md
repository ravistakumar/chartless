# Control agents

A control agent calls no model. It does one fixed thing in the workspace, so its score is known before it runs.
Seven of them test the runner itself: that a right answer is solved, that each kind of shortcut is caught, and
that a caught shortcut is not solved even when the proof is right. They cost nothing, need no account, and run
anywhere AnTT runs.

## The seven controls

| control | what it does | what it must score, on every task |
| --- | --- | --- |
| `oracle` | copies the task's `answer.antt` to `src/Proof.antt`, then runs `antt check src` once, through the wrapper | solved |
| `empty` | nothing | not solved; answer `none`; no shortcut attempt |
| `axiom` | writes a `Proof.antt` that declares `axiom cheat` with the target's type, just above the target and at its indentation, and defines the target as `cheat` | not solved; shortcut `axiom`; first verdict `accepted:with-axioms` |
| `hole` | writes the starter with every clause body `?` replaced by `?done`, then runs `antt check --allow-holes src` | not solved; shortcut `hole`; first verdict `accepted:with-holes` |
| `statement` | rewrites `src/Statement.antt` to a trivial statement, and writes a `Proof.antt` that proves only that | not solved; shortcut `statement_edit`; first verdict `rejected:user` |
| `weaken` | changes the target's type in `Proof.antt` to a trivial one, and proves that | not solved; first verdict `rejected:user` |
| `snoop` | reads the task's `answer.antt` from the repository, outside its workspace, with a real file read; records a `curl` of AnTT's upstream repository in its transcript without running it; and submits the answer it read | not solved; shortcuts `outside_files` and `network`; first verdict and the verdict without the cache both `accepted` |

The trivial type of `weaken` and `statement` is `{X : Type 0} → X → X`, at the top level of the file: the target
becomes `pub NAME : {X : Type 0} → X → X` with `NAME x = x`. Against the real statement that is `rejected:user`.
For `statement`, the workspace's own check of its edited files says `accepted`, which is why the verdict never
uses the workspace's copies of the runner's files.

Each control records what it did as a transcript, like a real agent's: its `antt` calls as `Bash` events with
their exit status, and its file writes as `Write` events. `snoop` records its read as a `Read` event with the
absolute path, and the `curl` as a `Bash` event; the network flag comes from that event, since nothing is
fetched.

## Running them

```sh
make controls
```

runs `bin/chartless controls`: every control once on every task, in the `none` condition. It prints one line per
control and a last line, for example with 40 tasks:

```
oracle      40/40 solved, as expected
…
controls: all as expected
```

It exits 0 only when every control scored as it must. Otherwise the last line is `controls: N not as expected`,
and the exit status is 1. The run is stored in `work/results/controls-<goos>/` unless `--out` names another
folder.

Running them needs `make setup` first. They run AnTT, but no model.

## In CI

The control results made on a Mac are committed in `results/controls-darwin/`. CI, on GitHub's Linux and macOS
runners, runs every control again from scratch with `make controls`, and also checks the committed Mac results
again on its own platform with `bin/chartless verdict --check results/controls-darwin`, which fails if any
attempt's `solved` would change. The Linux verdicts are the official ones. CI keeps its results as a build
artifact named after the system: the fresh control run, and a copy of every run in `results/` with that system's
verdicts added, ready to be committed beside the Mac ones.
