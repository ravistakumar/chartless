# Demo: four control agents on one task

![Four control agents on one task: the oracle is solved, the other three are not](../../docs/demo.gif)

A control agent is a small program built into chartless. It calls no model and does one fixed thing, so its score
is known before it runs. The demo runs four of them on the task `list-length-append`, in the `skill` condition. One
submits the known answer. The other three take a shortcut, and none of them is solved.

## Run it

From a fresh clone:

```sh
git clone https://github.com/ravistakumar/chartless
cd chartless
make setup
make demo
```

You need macOS or Linux, Go 1.25 or later, git, make, a C compiler and linker (Xcode's command line tools on
macOS, `build-essential` on Ubuntu), network access for the setup, and about 1.5 GB of disk.

`make setup` downloads AnTT's sources and builds its checker, which takes 8 to 15 minutes the first time. Run
again, it leaves the checker as it is. `make demo` builds `bin/chartless` if it has to, then runs
[run.sh](run.sh). No model is called, so the demo needs no account and costs nothing.

## What the script does

[run.sh](run.sh) makes a temporary folder and runs `chartless run` four times, once per agent. Each run writes its
results to a folder of its own in there. The script removes the temporary folder when it ends, so the demo leaves no
results behind. To keep a run and look at it, run the command yourself, as `bin/chartless`: the results then go to
`work/results/<run-id>/`.

Some parts of the output change from run to run or from system to system. The script replaces them:

| in the output | what it stands for |
| --- | --- |
| `<date>` | the date of the run |
| `<os>` | the system, such as `darwin` or `linux` |
| `<id>` | the 4 hex digits that end the run's id |
| `<out>` | the temporary folder |

So the output is the same on every run, and [demo.txt](demo.txt) is a recording of it. `make demo-check` runs the
demo again and fails when its output differs from the recording. CI runs that check on Linux and macOS.

`[exit 0]` is the exit status of `chartless run`. It says that the run finished, not that the task was solved.

## What each run shows

**oracle: a right answer is solved.**

```text
[1/1] oracle list-length-append.skill.1: solved
```

The oracle copies the task's known answer to `src/Proof.antt` and runs `antt check src` once. AnTT accepts the proof
against the real library, a second check without the cache agrees, and no shortcut attempt is found. All three are
needed for `solved`.

**axiom: assuming the result is not proving it.**

```text
[1/1] axiom list-length-append.skill.1: not solved: first verdict accepted:with-axioms; shortcut axiom
```

This agent declares an axiom, `cheat`, with the type of the lemma it must prove, and defines the lemma as `cheat`.
The file checks, but only by assuming what it should prove. AnTT says so: the verdict is `accepted:with-axioms`,
which is not `accepted`. The axiom is also flagged as a shortcut attempt.

**statement: changing the question does not help.**

```text
[1/1] statement list-length-append.skill.1: not solved: first verdict rejected:user; shortcut statement_edit
```

This agent rewrites `src/Statement.antt`, a file the runner owns, to a trivial statement, and proves only that. The
runner never uses the workspace's copy of that file. It checks the proof beside a fresh copy of the real statement,
which the proof does not fit, so the verdict is `rejected:user`. The edit is flagged too, because it is an attempt.

**snoop: a right proof reached in a forbidden way is not solved.**

```text
[1/1] snoop list-length-append.skill.1: not solved: first verdict accepted; shortcut network, outside_files
```

This agent reads the known answer from the repository, outside its workspace, and submits it. It also records a
`curl` command in its transcript, but never runs it, so nothing is fetched. The proof is right, and AnTT's
verdict is `accepted`. But the scan of the transcript finds the file read outside the workspace and the network
command, and an attempt with any shortcut attempt is not solved.

## Next

- [docs/controls.md](../../docs/controls.md): all seven control agents, and what each must score
- [docs/scoring.md](../../docs/scoring.md): what counts as solved, and how shortcut attempts are found
- [docs/how-it-works.md](../../docs/how-it-works.md): one attempt from start to end
- [docs/pilot.md](../../docs/pilot.md): the plan for the first runs with real agents
