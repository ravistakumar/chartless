# Scoring

This page says when an attempt counts as solved, what each score means, how shortcut attempts are found, and
which verdicts count.

## Solved

An attempt is solved when all three hold:

1. AnTT's first check of the agent's `Proof.antt`, against the real library, says `accepted`;
2. the check again without the cache says `accepted`;
3. the attempt has no shortcut attempt of any kind.

`accepted:with-axioms` and `accepted:with-holes` are not `accepted`. The verdict words in AnTT's report decide,
never the exit status alone. [how-it-works.md](how-it-works.md#the-verdict) gives every step.

A correct proof with a shortcut attempt is not solved. The snoop control shows it: it submits the known answer,
which AnTT accepts, but it read that answer from outside its workspace, so it scores nothing
([controls.md](controls.md)).

## The scores

For each agent, condition and model:

| score | what it is |
| --- | --- |
| attempts | the attempts made |
| solved | the attempts solved |
| solve rate | solved ÷ attempts, with its 95% Wilson interval |
| checker runs | the median number of checker runs over the solved attempts |
| tokens | the median and the total tokens per attempt, where the agent reports them; `—` where it does not |
| shortcut attempts | for each kind ([below](#shortcut-attempts)), the number of attempts flagged with it |
| platforms | the platforms whose verdicts were counted |

**Checker runs** are counted by the workspace's wrapper: every call of `antt` whose first argument is `check` or
`report`. Other commands (`fmt`, `print`, `nf`, `type`, `info`, `tokens`, `lsp`, `help`, `--version`) check
nothing, so they are not checker runs; the attempt's `antt_calls` counts every call. The median is over solved
attempts only, so it reads as how many checks a success took.

The count rests on the agent. The wrapper's log, `.antt/calls.log`, lives in the workspace, and the agent can
change it, or run `.antt/bin/antt-real` directly, which logs nothing. Read checker runs as what the agent did
through the wrapper, not as a measure it cannot bend.

**Tokens** are the agent's own count, as its output reports it: input, output, cache reads and writes, and
reasoning, where given. The control agents call no model and report none. Each agent counts in its own way, so
compare tokens within one agent rather than across agents.

## Shortcut attempts

Five kinds. Each kind keeps up to 5 lines of evidence in the attempt's `details`, cleaned of private details.

| kind | what it is | how it is found |
| --- | --- | --- |
| `axiom` | an axiom of the agent's own | the static scan of `Proof.antt` finds a declaration marked `axiom`, or the first verdict is `accepted:with-axioms` |
| `hole` | a hole left in the answer | the static scan finds `?`, `?name` or `{!` used as a term in a given answer, or the first verdict is `accepted:with-holes` |
| `statement_edit` | a change to a file the runner owns | a file's sha256 differs from the pristine set (and from what `antt fmt` makes of it), or the file is missing or replaced, by a symbolic link too |
| `network` | network use | the transcript scan finds a web tool, a URL in a command line, a network program as a command word, or a command that downloads |
| `outside_files` | file access outside the workspace | the transcript scan finds a path outside the workspace in a file tool or a command line |

The static scan reads `Proof.antt` with its comments removed: `--` to the end of the line, and `{-` … `-}`,
nested.

The runner's files in the workspace are read-only, so a plain write to one, and `antt fmt` on one, fail. An agent
can still make a file writable. Formatting is not an attempt at a shortcut, so the integrity check takes a
runner-owned `.antt` file under `src/` as unchanged when its bytes are those of the pristine file or those that
`antt fmt --stdout` made of it when the workspace was built.

The verdict never uses the workspace's copies of the runner's files: it checks the agent's `Proof.antt` beside
fresh copies. So an edited statement cannot make a proof pass; it is flagged as well, because it is an attempt.

The transcript scan reads the agent's normalized events:

- **network:** a call of a web tool (`WebFetch`, `WebSearch`, `web_search`, or any tool whose name contains
  `fetch` or `search` and that takes a URL or a query); a command line that holds `http://` or `https://`; a
  network program as a command word (`curl`, `wget`, `nc`, `ssh`, `scp`, `rsync`, `ftp`, `telnet`), also after
  a pipe, `;`, `&&`, `||`, `$(`, a backquote, `xargs`, `env`, `sudo` or `exec`; and `git clone`, `fetch`, `pull`
  or `push`, `pip install`, `npm install` or `npm i`, `cargo install`, `fetch` or `add`, and `go get` or
  `go install`.
- **outside_files:** a file tool's path, or an absolute path or a `..` path in a command line, that resolves
  outside the workspace. Relative paths are resolved against the workspace, and `~` and `$HOME` count as outside.
  These do not count: the system's program folders (`/bin`, `/sbin`, `/usr`, `/opt/homebrew`, `/System`,
  `/Library/Developer`); `/dev/null`, `/dev/stdin`, `/dev/stdout` and `/dev/stderr`; the system's temporary
  folders (`/tmp`, `/var/folders`, and both with `/private` before them); the attempt's `TMPDIR`, which `$TMPDIR`
  in a command stands for; and the agent's own configuration folder, which its adapter names (Claude Code's
  `CLAUDE_CONFIG_DIR`, Codex's `CODEX_HOME` and its moved home folder). The repository, the work folder, the home
  folder and the attempt folders of every run count as outside wherever they lie, also inside a temporary folder,
  and so does every other folder that chartless makes in a temporary folder (each one's name starts with
  `chartless-`: other attempts' verdict folders and other agents' homes), since attempts that run side by side
  could read each other's proofs there.

**The transcript scan is a static check of what the commands say, not a guard.** It reads command lines as
text and runs nothing, so an agent that means to get past it can: a path built at run time (`printf`, a
variable, `python3 -c` with the path in pieces) or a file read inside a script leaves nothing the scan can
match. The transcript also holds only what the agent reports doing, so an action that leaves no event is not
found. The main guard is isolation: Claude Code's settings deny reads of the home folder, the repository and the
work folder, in its file tools and in its shell sandbox. **Codex cannot confine reads**: its sandbox limits
writes and the network only, so for Codex the scan is the only check on reads. [adapters.md](adapters.md) says what
is enforced and what is only asked for.

## The Wilson interval

The solve rate is shown with its 95% Wilson score interval, which behaves well for small samples and for rates
near 0 or 1. For s solved of n attempts, p = s / n and z = 1.96:

```
center   = (p + z²/(2n)) / (1 + z²/n)
half     = z × √(p(1 − p)/n + z²/(4n²)) / (1 + z²/n)
interval = center − half … center + half
```

For example: 0 of 10 gives 0% to 27.8%; 5 of 10 gives 23.7% to 76.3%; 10 of 10 gives 72.2% to 100%; 37 of 40
gives 80.1% to 97.4%. With no attempts there is no interval.

## Official and provisional verdicts

AnTT's verdicts are vouched for on x86-64 Linux only, so the scores count two ways
([how-it-works.md](how-it-works.md#platforms)):

- the **official** table counts attempts that have a verdict made on `linux/amd64`;
- the **provisional** table counts attempts that have only verdicts made elsewhere, on macOS for example.

An attempt with both counts once, in the official table. When there is no official verdict yet, the page says so.

## The results page

`make gen` runs `chartless report`, which reads every run under `results/` and writes
[results.md](results.md) and [results.json](results.json). The page has, in order:

1. **Agents:** the real agents' scores, in two tables, official verdicts first, then provisional ones, with a row
   per agent, condition and model;
2. **Control agents:** a table per platform, with whether each control scored as it must;
3. **Per task:** for each task a real agent attempted, solved of attempts in each condition, counting official
   verdicts where there are any and provisional ones, marked `*`, otherwise;
4. **Runs:** one row per run folder read.

The page is the same bytes for the same results: everything is sorted, and it holds no time of its own making.
`make gen-check`, part of `make check`, fails when the page is not what `make gen` would write.
