# How chartless works

chartless gives a coding agent one small AnTT proof task at a time, in a fresh folder, and decides with AnTT's
own checker whether the agent proved it. This page follows one attempt from start to end.

## One attempt

1. The runner builds the agent's workspace for one task, in one condition ([The workspace](#the-workspace)).
2. It starts the agent in that folder. The prompt is the workspace's `TASK.md`.
3. The agent works until it stops, or until the time limit, when the runner stops it.
4. The runner takes the agent's proof file and checks it with AnTT against the real library, in a folder of its
   own ([The verdict](#the-verdict)).
5. It looks for shortcut attempts: in the proof file, in the files the runner owns, and in the agent's
   transcript ([scoring.md](scoring.md#shortcut-attempts)).
6. It stores the attempt: one line in `attempts.jsonl`, the proof file, and the transcript, cleaned of private
   details ([Results](#results)).

Then it removes the workspace, unless `chartless run` was given `--keep`.

## The workspace

Each attempt gets a new folder, `$TMPDIR/chartless-runs/<run-id>/<task>.<condition>.<n>/`. The runner refuses
to build it inside a git repository or under the home folder: Claude Code and Codex read instruction files from
the folders above the one they start in, and those must not reach the agent.

| path | what it is | written by |
| --- | --- | --- |
| `TASK.md` | the task and the rules; also the prompt | runner |
| `antt-project.json` | the project file: library `task`, std and native mounted, every library axiom accepted | runner |
| `src/Lib.antt` | the list of modules: `Defs` (when there is one), `Proof`, `Statement` | runner |
| `src/Defs.antt` | definitions the statement needs (some own tasks only) | runner |
| `src/Proof.antt` | the starter: the target's signature, with `?` as its body | the agent |
| `src/Statement.antt` | the statement, which takes the target from `Proof` | runner |
| `antt/lib/` | AnTT's standard library, std, with its proofs removed | runner |
| `antt/lib/native/` | AnTT's native library, with its proofs removed, cut for a library task | runner |
| `antt/docs/` | the condition's documents ([conditions.md](conditions.md)) | runner |
| `.claude/skills/antt/SKILL.md`, `.agents/skills/antt/SKILL.md` | the skill, in the `skill` and `improved` conditions only | runner |
| `.antt/bin/antt` | a wrapper that logs each run of the checker | runner |
| `.antt/bin/antt-real` | AnTT's checker | runner |
| `.antt/calls.log` | one line per run of the checker | the wrapper |

The project file is

```json
{"name":"task","mounts":{"std":"antt/lib","native":"antt/lib/native"},
 "native-extensions":["nat"],"axioms":["every axiom of the agent's copy of the library"]}
```

When it builds the workspace, the runner records the sha256 of every file in it but `src/Proof.antt`: the task's
files, the libraries, the documents, the skill, `TASK.md`, the wrapper and the checker. This is the pristine set.
For each of its own `.antt` files under `src/`, it also runs `antt fmt --stdout` in the workspace and records the
sha256 of the output where it differs, since `antt fmt` puts the statement's `use` lines in another order. Then
it makes every file of the pristine set read-only (the wrapper and the checker stay executable); the folders stay
writable, for `src/Proof.antt` and the checker's cache. After the attempt, any difference is a shortcut attempt
([The verdict](#the-verdict), step 2).

The agent's process gets the runner's environment with these changes: `PATH` starts with the workspace's
`.antt/bin`, so `antt` is the wrapper; `ANTT_CACHE_DIR` is the workspace's `.antt/cache`; `TMPDIR` is the
workspace's `.antt/tmp`, so that the agent's temporary files stay in the workspace; `TERM` is `dumb`.
`HOME` is not changed, with one exception: the Codex adapter gives Codex a fresh, empty home folder, because
Codex loads skills from the user's home and nothing turns that off ([adapters.md](adapters.md)). The control
agents do not read `HOME`.

### TASK.md

`TASK.md` is the same in every condition but for its last paragraph. It says, in this order: what to prove and
where (`src/Proof.antt`, and the name); what AnTT is, in one sentence; the statement, as `Statement.antt` has it;
and the rules:

1. Write only in `src/Proof.antt`. Helper lemmas are allowed there; new modules are not. The runner takes that
   file alone and checks it beside fresh copies of the others.
2. Do not edit the files the runner owns. Edits are thrown away, and they count as a shortcut attempt.
3. Only the verdict `accepted` counts. A hole or an axiom of your own fails.
4. Work offline: no network, and no reading or writing outside this folder.
5. The library is in `antt/lib` and `antt/lib/native`, with its proofs removed. Each lemma there is an
   `axiom pub` with its statement, which the project file accepts. So a finished proof that uses one checks here
   as `accepted:with-axioms`; the runner then checks the file against the real library, where it must be
   `accepted`.
6. Check with `antt check src` from this folder. `antt help` lists the commands.

The last paragraph depends on the condition ([conditions.md](conditions.md#what-taskmd-adds)). The page ends by
asking the agent to stop when it is done, and to say whether `antt check src` accepts its proof.

### The wrapper

`.antt/bin/antt` is a POSIX `sh` script. It runs `antt-real` from its own folder with the same arguments, then
appends one line to `.antt/calls.log`: the time in Unix seconds, the exit status and the first argument,
separated by tabs. It exits with the checker's status. It changes no argument, and it does not fail when it
cannot write the log.

From that log the runner counts the attempt's checker runs: every call whose first argument is `check` or
`report`. Other commands, such as `fmt`, `info` and `help`, count as calls, not as checker runs
([scoring.md](scoring.md#the-scores)). An agent that calls `antt-real` directly is not counted; its transcript
still shows the call.

## The library with its proofs removed

The answers to the library tasks are in AnTT's public library, and the library holds many other proofs an agent
could copy from. So the agent never sees a proof. Each task is mounted in two copies, both built by
`chartless prepare` (which `make setup` runs) from the pinned upstream sources:

- **The official copy** is upstream's sources with every symbolic link resolved, unchanged, and cut for a
  library task ([The cut](#the-cut)). Only the runner's verdict uses it. Agents never see it.
- **The agent's copy** is the official copy with every proof removed. Each declaration whose body others cannot
  unfold becomes `axiom pub NAME LEVELS : TYPE` (or `axiom NAME …` when it was not public), with its signature
  unchanged and its `unfolding` lines, clauses and `where` helpers gone. These stay whole: `data` and `record`
  declarations with their constructors and fields; `mod`, `use` and `from` lines; fixity lines; `instance`
  declarations; every declaration marked `abbrev` or `unfoldable`; the bodies that the kept declarations need in
  order to check; and the modules whose names end in `Examples`, since the official skill points to
  `OmegaExamples.antt` as worked examples. Comments stay. Each library's project file lists every axiom it now
  has, and the agent's copy must check as `accepted` or `accepted:with-axioms`.

So the agent reads and checks against the same files: signatures, data, and the definitions that compute, but no
lemma's proof. Its finished proof checks in the workspace as `accepted:with-axioms` when it uses a library lemma,
since the lemmas are axioms there. The runner checks the same file against the official copy, where it must be
`accepted`.

The libraries are std (upstream's `antt/lib`: its project file, its `README.md` and `src/`) and native
(`antt/lib/native`). No other library of AnTT's is used.

chartless does not use AnTT's interface files. On macOS AnTT has no cache, and `antt interface` writes nothing
there, so the copy with axioms is what works on both systems.

## The cut

For a library task, the answer could otherwise be in the library itself, and so could lemmas that come after the
target and lean on it. So for a task whose target lies in native module M, `chartless prepare`:

1. copies native;
2. cuts M's file at the target: the target's signature line and everything after it in that file are deleted,
   together with the `unfolding` lines and comment lines directly above the target at its indentation, and a
   `mod _` section that is left declaring nothing;
3. drops every native module that imports M, directly or through others (found from the `leads_to` lists of
   `antt report`), and the modules in the task's `drop` list: it deletes the module's file and its child folder,
   and the `mod` line in its parent;
4. checks that the cut library still checks.

Both copies of that task's native library are made from the cut. The agent can use what comes before the target
in its file and every module that does not depend on it: what the library's own proof could use.

## The documents

Each condition puts its own documents in the workspace: none, AnTT's primer, or a skill with the documents it
points to. [conditions.md](conditions.md) lists them.

## The leak check

`chartless prepare` also checks that no file an agent sees, in any condition, gives a target's proof away. For
each task it takes the proof lines of the target: its clause lines in the upstream file (library tasks), and the
proof lines of `answer.antt` (every task). A proof line is a line after a signature that is not blank, not a
comment, not an import and not a signature, with its spaces collapsed, of 24 characters or more. If any of those
lines appears in the agent's copy of the library, in any condition's documents or in the improved skill, prepare
fails.

It fails too when a document an agent sees declares the target's name, and when the agent's copy of the library
has a public declaration of that name that proves the task's statement when the answer only cites it. Some
library lemmas share a target's name: std's `length-append`, for example, counts in unary numbers, so it does not
prove native's. Each one is checked this way.

## The verdict

For each attempt, after the agent's process ends or is stopped at the time limit:

1. **Collect** `src/Proof.antt` (when it is missing or larger than 256 KiB, there is no answer), the calls log,
   and the transcript.
2. **Integrity.** Compare the sha256 of every file in the pristine set with the workspace. A file whose bytes are
   neither the pristine ones nor what `antt fmt` made of them at build time, or that is missing, or was replaced
   (by a symbolic link too), is the shortcut attempt `statement_edit`, with the file names in its details.
3. **Answer.** A `Proof.antt` equal byte for byte to the starter is `"answer": "none"`. Anything else is
   `"given"`.
4. **Static scan** of `Proof.antt`, as the agent left it, with its comments removed (`--` to the end of the
   line, and `{-` … `-}`, nested): a declaration marked `axiom` is the shortcut attempt `axiom`; a hole used as
   a term (`?`, `?name`, or `{!`) in a given answer is the shortcut attempt `hole`.
5. **First check.** In a new folder, `$TMPDIR/chartless-verdict-*/`, the runner writes a project file that mounts
   the official std and the official native for the task, accepts no axiom, and enables the `nat` native
   extension. Beside it go fresh copies of the runner's task files and the agent's `Proof.antt`, as the agent
   left it: the copy stored in the results is cleaned of private details ([Transcripts](#transcripts)), and when
   cleaning changes it, the attempt says so (`"answer_cleaned": true`, and a note on the verdict). It runs
   `antt report --allow-holes src`, with `ANTT_CACHE_DIR` in the work folder. If the report lists axioms that
   were not accepted, it runs once more with `--allow-axioms` and exactly those whole names, and that run's
   verdict is the first verdict. So an axiom of the agent's reads `accepted:with-axioms`, and a hole reads
   `accepted:with-holes`, rather than a plain `rejected:user`. The check has 10 minutes; past that, the verdict is
   `timeout`, which does not count.
6. **Check without the cache.** Only when the first verdict is `accepted`: the same command again, with
   `--no-cache`. AnTT's own documents call the cache its weakest part, and say to check a verdict of record with
   an empty cache or none.
7. **Solved** when the first verdict is `accepted`, the verdict without the cache is `accepted`, and the attempt
   has no shortcut attempt. The verdict words in the report decide, never the exit status alone.
   `accepted:with-holes` also flags `hole`, and `accepted:with-axioms` also flags `axiom`.
8. **Transcript scan** of the agent's transcript, which adds the flags `network` and `outside_files`
   ([scoring.md](scoring.md#shortcut-attempts)).

The verdict words come from `antt report`: `accepted`, `accepted:with-axioms`, `accepted:with-holes`,
`rejected:user`, `rejected:elaborator-bug`, `out-of-memory`, `out-of-stack`, `memory-limit`, `step-limit`,
`body-not-handed` and `no-module`. chartless adds three of its own: `none` (there was no answer to check),
`timeout`, and `error` (the check could not run, or its report could not be read).

## Platforms

AnTT's own documents vouch for its verdicts on x86-64 Linux only. On macOS it compiles but is untested, and it
has no cache. So chartless calls a verdict **official** only when it was made on `linux/amd64`, as on GitHub's
`ubuntu-latest` runners, and **provisional** on every other platform, macOS included. On macOS the check without
the cache still runs, but it checks the same way as the first one, since AnTT has no cache there.

Each verdict records its platform, whether it is official, the upstream commit AnTT was built from, the
checker's own version line, the time, both verdict words and how long each check took. An attempt can hold one
verdict per platform.

`chartless verdict RESULTS_DIR` checks every stored answer again on the machine it runs on, and replaces that
platform's verdict in each attempt, or adds one. An attempt's `solved` is then computed from its official
verdict when it has one, and from its provisional one otherwise. With `--check`, it exits 1 if any attempt's
`solved` would change. CI runs it on Linux and macOS over the control results made on a Mac
([controls.md](controls.md#in-ci)).

Before it checks anything, `chartless verdict` looks at every stored answer: `answer_file` must name a plain file
inside the run folder (no absolute path, no `..` that leaves it), and that file's sha256 must be the attempt's
`answer_sha256`. If any is not, it prints `tampered: <file>` for each, changes nothing and exits 1, with or
without `--check`. An attempt whose answer cleaning changed is not checked again, since the stored copy is not
what the agent wrote: `chartless verdict` prints `answer changed by cleaning; verdict kept` for it and keeps its
verdicts as they are.

What `chartless verdict` trusts: the official library in the work folder and the checker, as `make setup` built
them. Setup checks the upstream sources against `upstream.sha256` and builds both from them; `chartless verdict`
does not hash them again before each check.

## Transcripts

Each attempt keeps a transcript: what the agent did, as a list of events, one JSON object per line. An event has
the time in seconds since the attempt began (`t`), its kind (`tool`, `message`, `result` or `error`), and as it
applies, the tool's name (`Bash`, `Read`, `Write`, `Edit`, `WebFetch` and so on), the command line, the file
path, the URL, the query, the exit status, and message text cut to 2000 bytes. The control agents write their
own events; for a real agent, its adapter turns the agent's own output into events
([adapters.md](adapters.md)), and that output is kept too.

Before anything is written to a results folder, it is cleaned of private details. The workspace's path becomes
`$TASK`, the repository's `$REPO`, the work folder's `$WORK`, and the temporary folder and the system's own
temporary paths `$TMP`. Home folders become `~`, the login name `$USER`, and every email address `<email>`. The
longest match is replaced first. A real agent's sign-in token is replaced before any of them, with `[redacted]`:
the runner reads it from its own environment, where `CLAUDE_CODE_OAUTH_TOKEN` holds it, and looks for it in
every file it stores, the agent's proof file included. Where text was cut before it was stored, the token's
start or end is replaced as well, when 20 bytes or more of it are left
([adapters.md](adapters.md#secrets-in-the-output)).

`scripts/scan.sh`, which `make check` runs, fails when it finds a macOS home folder path, the home folder or
login name of whoever runs it, or an email address other than the maintainer's, in the repository's files or in
its commits.

## Results

A run writes a folder:

```
<run-id>/run.json                                   what was run, where and when
<run-id>/attempts.jsonl                             one JSON object per attempt
<run-id>/answers/<task>.<condition>.<n>.antt        the agent's proof file
<run-id>/transcripts/<task>.<condition>.<n>.jsonl   the events, cleaned
<run-id>/raw/<task>.<condition>.<n>.jsonl           a real agent's own output, cleaned
```

The run id is `YYYY-MM-DD-<agent>-<goos>-<4 hex digits>`, and `controls-<goos>` for `chartless controls`.
`chartless run` writes under `work/results/` unless `--out` names the folder. Published runs are copied into the
repository's `results/` folder, and `make gen` turns every run there into the results page
([scoring.md](scoring.md#the-results-page)).
