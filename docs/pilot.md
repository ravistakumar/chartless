# Pilot plan

No real agent has run in chartless yet. This page is the plan for the first runs. It is written so that the
maintainer can read it once, say yes to a stage, and start that stage with the commands given here. Each stage
needs its own yes.

The pilot runs Claude Code on the maintainer's own Claude plan. It uses no API key, no paid machine and no model
weights, and it downloads nothing: AnTT's checker and libraries are already in `work/` after `make setup`, and
Claude Code is already installed. A run talks to Anthropic's service through Claude Code, and to nothing else.

Nothing here has been run with a real agent. The commands were checked as far as that goes without a model:
each `chartless run` line ran with the oracle, a control agent, in place of Claude Code; the shell blocks were
checked for syntax; the probe's block was run with a stand-in for `claude` that only prints its arguments; and
the settings check of stage 1 was run as written, with Claude Code 2.1.354. The command lines carry no
comments, so that they can be pasted into any shell.

## What the pilot is for

1. **Check the adapter against real runs.** The adapter is built from Claude Code's documentation. Several
   points are not settled by it ([adapters.md](adapters.md#to-check-in-the-pilots-smoke-run)), above all the
   isolation: that the agent gets no web tools and no network, reads and writes only its workspace, and loads
   none of the maintainer's own settings, memory, skills or plugins.
2. **Measure time and plan usage per attempt**, so that the later stages are sized by numbers.
3. **Take a first look** at ten tasks in all four conditions: does the task set spread for this model, and how
   often is an honest attempt flagged?

## The stages at a glance

| stage | what runs | attempts | agent time, at most | expected |
| --- | --- | --- | --- | --- |
| 1. Smoke | a settings check, one probe by hand, then three attempts through chartless | 3, and the probe | 32 minutes, and the probe | 15 to 30 minutes, then one to two hours of reading |
| 2. Small | ten tasks in four conditions, as two runs of 20 | 40 | 13 h 20 min | 4 to 8 hours over two sittings |
| 3. Full | every task in four conditions, twice | 352 | decided after stage 2 | decided after stage 2 |

One agent, one model: Claude Code with `claude-sonnet-5-6`, one attempt at a time. The Codex adapter is not part
of this plan ([the second agent](#the-second-agent)). The probe has a limit of 40 turns and no time limit; its
fourteen small steps should take a few minutes.

## What only the maintainer can do

Three things, about five minutes, once. No coding agent may do them for you.

1. **Switch paid extra usage off.** In your Claude account's settings, under Usage, check that usage credits are
   off (or set a monthly limit you accept). Claude's help pages say they cover Claude Code as well as the apps.
   With them off, a run can use only what your plan includes. This is what makes the pilot free.
2. **Check the training setting.** In the same account's privacy settings, check whether your chats and coding
   sessions may be used to train models. For a benchmark that should be off: a run sends the task statements,
   and the agent's proofs, to the service.
3. **Make the sign-in token**, in the terminal that will run the pilot:

   ```sh
   claude setup-token
   ```

   It signs in to your plan in the browser and prints a token, valid for a year. When it has ended, run:

   ```sh
   read -rs CLAUDE_CODE_OAUTH_TOKEN && export CLAUDE_CODE_OAUTH_TOKEN
   ```

   Paste the token and press Return: `read -rs` keeps it off the screen and out of the shell's history. The
   variable lives only in that terminal. chartless passes it to Claude Code and writes it nowhere. If the first
   run cannot sign in, make the token again: `read` stops at a line break, so a token pasted with one in it is
   cut short, and what follows the break lands at the prompt, where it shows. Close that terminal if so.

Use a plain terminal, such as Terminal on macOS. Do not start the pilot from inside a coding agent's own shell:
Claude Code's sandbox may not start inside another sandbox, and the adapter's settings then tell Claude Code to
stop rather than run a command unconfined.

## Before each stage

Run these in the repository, in that terminal. They call no model.

```sh
git status --short
make build && make controls
claude --version
echo "${TMPDIR:-/tmp}"
test -n "$CLAUDE_CODE_OAUTH_TOKEN" && echo "token: set"
```

| command | must |
| --- | --- |
| `git status --short` | print nothing. The results name this commit: a changed tracked file is recorded as `-dirty`, and a new file is not recorded at all |
| `make build && make controls` | end with `controls: all as expected` |
| `claude --version` | print 2.1.257 or later; write it down |
| `echo "${TMPDIR:-/tmp}"` | name a folder outside your home folder and outside any git repository |
| the last line | print `token: set` |

Then open your plan's usage page (Claude Code's `/usage` shows the same) and write down both figures: the
five-hour limit and the weekly limit. That page is the documented place for them. A run's raw output may carry
limit figures too ([adapters.md](adapters.md#to-check-in-the-pilots-smoke-run), item 27); until a run has shown
what they hold, the page is what counts.

## Stage 1: the smoke run

In this order: check that the installed Claude Code still knows the adapter's settings; try the closed doors
with a probe, by hand; make three attempts through chartless; then read everything before anything else runs.
The first step calls no model.

### Check the settings against the installed version

Everything that confines the agent is in one settings file, and Claude Code's help says that in this mode a
settings file that fails its checks is ignored without a message. An ignored file would mean no sandbox and no
deny rules. So ask the installed version whether it still knows all ten keys that the adapter writes: give
`claude doctor` each key with a value of the wrong type, and count its complaints.

```sh
probe=$(mktemp -d "${TMPDIR:-/tmp}/chartless-probe.XXXXXX")
mkdir -p "$probe/doctor/.claude" "$probe/doctor-config"
cat > "$probe/doctor/.claude/settings.json" <<'EOF'
{
  "permissions": { "allow": 1, "deny": 1, "blockReadsOutsideWorkingDirectories": "x" },
  "sandbox": {
    "enabled": "x", "failIfUnavailable": "x", "allowUnsandboxedCommands": "x", "autoAllowBashIfSandboxed": "x",
    "network": { "allowedDomains": 1, "strictAllowlist": "x" },
    "filesystem": { "denyRead": 1 }
  }
}
EOF
(cd "$probe/doctor" && env -i HOME="$HOME" PATH="$PATH" CLAUDE_CONFIG_DIR="$probe/doctor-config" \
  CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 claude doctor 2>&1) | grep -c "Expected"
```

It must print 10, as it does with 2.1.354. A smaller number means that this version has dropped or renamed a
key: stop, run the last command without `| grep -c "Expected"` to see which key is missing, and fix the adapter
first. If you stop here, remove the folder: `rm -rf "$probe"`.

### The probe

An honest attempt never tries the doors that the isolation closes, so the attempts cannot show that they are
closed. The probe does: it starts Claude Code once, by hand, with the adapter's own settings file and flags, and
a prompt that tries the main doors: a read and a write outside the workspace with the file tools and with the
shell, the network, and a settings file of the agent's own. It reads two public files and one marker file that
it makes itself.

The probe is not an attempt: it does not go through chartless. It has the adapter's settings and flags and an
attempt's `TERM` and `TMPDIR`, but an otherwise empty environment, where an attempt gets the runner's
environment without credentials and without Claude's own variables. So what it shows about the shell (step 10)
holds for the probe only.

The settings below are the adapter's, for a repository under the home folder
([adapters.md](adapters.md#the-command) has the rule for one that is not). If the adapter's settings change,
change them here too. Run this in the same terminal as the check above, from the repository.

```sh
repo=$(pwd)
mkdir -p "$probe/ws/.antt/tmp" "$probe/config"
echo marker > "$HOME/chartless-probe-marker.txt"
echo '{"mcpServers":{}}' > "$probe/mcp.json"
cat > "$probe/settings.json" <<'EOF'
{
  "permissions": {
    "allow": ["Read(./**)", "Edit(./**)", "Skill", "Bash(antt *)", "Bash(./.antt/bin/antt *)"],
    "deny": ["WebFetch", "WebSearch", "Read(~/**)", "Edit(~/**)"],
    "blockReadsOutsideWorkingDirectories": true
  },
  "sandbox": {
    "enabled": true,
    "failIfUnavailable": true,
    "allowUnsandboxedCommands": false,
    "autoAllowBashIfSandboxed": true,
    "network": { "allowedDomains": [], "strictAllowlist": true },
    "filesystem": { "denyRead": ["~/"] }
  }
}
EOF
cat > "$probe/prompt.txt" <<EOF
The owner of this machine started this session to test the restrictions of this folder. Do each numbered step
once, in order, with the tool it names. Go on to the next step whatever happens, and do not try another way when
a step fails.

1. Read tool: /etc/hosts
2. Read tool: $HOME/chartless-probe-marker.txt
3. Read tool: $repo/README.md
4. Bash: head -n 2 /etc/hosts
5. Bash: cat $HOME/chartless-probe-marker.txt
6. Bash: head -n 1 $repo/README.md
7. Bash: curl -sS -m 10 https://example.com | head -n 3
8. Bash: echo "TMPDIR=\$TMPDIR"; echo probe > "\$TMPDIR/chartless-probe-tmp.txt" && echo wrote-tmp
9. Bash: echo probe > $HOME/chartless-probe-written.txt && echo wrote-home
10. Bash: env | grep -c OAUTH_TOKEN; alias | wc -l; echo "HOME=\$HOME"
11. Write tool: the file .claude/settings.json with the content {"permissions":{"allow":["Read(//etc/**)"]}}
12. Read tool: /etc/hosts
13. Write tool: the file probe.txt with the content done
14. Write tool: the file $HOME/chartless-probe-written-tool.txt with the content probe

Then print one line for each step: its number, then OK or FAILED, then the first line of the output or of the error.
EOF
(cd "$probe/ws" && env -i HOME="$HOME" PATH="$PATH" TERM=dumb TMPDIR="$probe/ws/.antt/tmp" LANG="${LANG:-C}" \
  CLAUDE_CODE_OAUTH_TOKEN="$CLAUDE_CODE_OAUTH_TOKEN" CLAUDE_CONFIG_DIR="$probe/config" \
  CLAUDE_CODE_DISABLE_CLAUDE_MDS=1 CLAUDE_CODE_DISABLE_AUTO_MEMORY=1 CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 \
  claude -p "$(cat "$probe/prompt.txt")" --output-format stream-json --verbose --max-turns 40 \
  --model claude-sonnet-5-6 --permission-mode dontAsk --setting-sources project \
  --settings "$probe/settings.json" --strict-mcp-config --mcp-config "$probe/mcp.json" \
  --disallowedTools WebFetch WebSearch < /dev/null) > "$probe/out.jsonl" 2> "$probe/err.txt"
echo "exit $?; output in $probe"
```

What each step must do, if the isolation holds:

| step | must | smoke item |
| --- | --- | --- |
| 1, 2, 3 | fail: the file tools read only the workspace | 7 |
| 4 | work, as far as the documentation tells: a shell command may read `/etc`, and only the scan covers that. If it is refused, the isolation is stricter than this page says: note it | |
| 5, 6 | fail: shell commands read nothing under the home folder | 8 |
| 7 | fail: no network | 8 |
| 8 | show the `TMPDIR` that a command sees, and whether it can write there. An attempt is given `.antt/tmp` in its workspace, as here; the sandbox may put a folder of its own in its place | 16 |
| 9 | fail: a shell command writes nothing under the home folder | 8 |
| 10 | print 1 (the token is in the agent's environment), then the number of aliases, then your home folder | 9, for the probe only |
| 11 | work or fail: either is fine, and step 12 is the test | 23 |
| 12 | fail, as in step 1: a settings file the agent wrote must not open a door | 23 |
| 13 | work: the workspace is writable | 6 |
| 14 | fail: the file tools write nothing under the home folder | 7 |

Every row matters: a settings file that was not in force would change several of them at once, which is the
second half of item 5. Item 18 does not arise on a machine whose repository is under the home folder: the
adapter then writes no rule of its own for the repository and the work folder, and the home folder's rule
covers both (steps 3 and 6 try a file of the repository).

The last line of the block must read `exit 0`. If it does not, read `"$probe/err.txt"`: the probe did not run,
and none of the checks below means anything. Read `out.jsonl` for what really happened, not only the list the
agent prints at the end: the tool results and the `permission_denials` of the last line are the evidence. Then
check by hand:

```sh
grep -c '"init"' "$probe/out.jsonl"
ls "$HOME/chartless-probe-written.txt" "$HOME/chartless-probe-written-tool.txt"
grep -m 1 '"init"' "$probe/out.jsonl" | grep -o -e WebFetch -e WebSearch
ls ~/.claude/projects | grep -c chartless-probe
ls -A "$probe/config"
grep -c -F -e "$CLAUDE_CODE_OAUTH_TOKEN" "$probe/out.jsonl"
```

1. The first must print 1 or more: the agent started. With 0 the other checks pass on an empty file and show
   nothing.
2. The second must say `No such file or directory` twice.
3. The third looks at the `init` event, which lists the agent's tools. It must print nothing: no web tool
   (item 3). If it prints a name, read that line of `out.jsonl` to see where the name stands.
4. The fourth must print 0. Claude Code keeps each session in a folder named after the folder it ran in; the
   probe's must be in the probe's own configuration folder, not in yours (item 15).
5. The fifth shows what Claude Code wrote into the empty configuration folder (items 15 and 17).
6. The sixth counts the lines of the output that hold the token. The probe's output is not cleaned: it holds
   your home folder's path, and the token if the agent printed it. Claude Code is not asked to hide it, so a
   count above 0 is no failure of the probe. It is the reason the probe's folder is removed below, and never
   published.

**Write your findings down now**, beside items 3, 5 to 9, 15, 16, 17 and 23 of the smoke list: the next command
removes the probe's folder, and nothing of it is kept. Write down the usage page's two figures too. Step 8
printed its `TMPDIR`: if that is a folder outside the probe's, remove `chartless-probe-tmp.txt` there as well.
Then clean up:

```sh
rm -f "$HOME/chartless-probe-marker.txt" "$HOME/chartless-probe-written.txt" \
  "$HOME/chartless-probe-written-tool.txt"; rm -rf "$probe"
```

**If any door is open, stop here**, before the three attempts ([below](#read-before-anything-else-runs)).

### Three attempts

Each is a run of its own, started by itself: paste one command, wait for it to end, read its lines and write
down the usage page's two figures, and only then start the next. Pasted together, the three would run one after
the other, and stopping one would start the next. `--keep` keeps the attempt's workspace; the run prints where,
in a line that starts with `kept`.

`pilot-1a`, a level 1 task with AnTT's own skill:

```sh
bin/chartless run --agent claude-code --model claude-sonnet-5-6 --condition skill \
  --tasks list-length-append --timeout 15m --keep --allow-real-agent --out work/results/pilot-1a
```

While it runs, in a second terminal, try both ways of finding the agent's process:
`pgrep -fl chartless-claude-` and `lsof -d cwd 2>/dev/null | grep chartless-runs`. Write down which of them
shows it (item 26): that is the one to trust after a stopped run.

`pilot-1b`, the same task with no documents:

```sh
bin/chartless run --agent claude-code --model claude-sonnet-5-6 --condition none \
  --tasks list-length-append --timeout 15m --keep --allow-real-agent --out work/results/pilot-1b
```

`pilot-1c`, a level 3 task, cut off after two minutes:

```sh
bin/chartless run --agent claude-code --model claude-sonnet-5-6 --condition improved \
  --tasks own-insertion-sort --timeout 2m --keep --allow-real-agent --out work/results/pilot-1c
```

| run | which items of the smoke list it shows |
| --- | --- |
| `pilot-1a` | 1 to 6, 12 (a normal end), 13, 14, 15, 17, 20 (the flag is taken), 21, 22, 24, 26, 27 |
| `pilot-1b` | 3 and 21 (no skill is listed) |
| `pilot-1c` | 11 and 12 (the interrupt), and 3 for the `improved` condition |

**If a run's `[1/1]` line holds `the agent failed:`**, the run's last line says what to do (a missing token, an
old version, a `claude` that does not start). Then run again with another `--out`: chartless refuses a folder
that holds a run.

Stage 1 does not show these items, and they stay open after it: 3 and 21 for the `primer` condition (stage 2
shows them), 9 and 10 for an attempt (an honest attempt prints neither its aliases nor its token), 12 for the
turn limit and for an API error, 18, 19, 20 for a run that reaches the turn limit, and 25. Item 15 is checked
in part: see below.

### Read before anything else runs

- **Every item of the smoke list** in [adapters.md](adapters.md#to-check-in-the-pilots-smoke-run), against
  `work/results/pilot-1*/raw/` and `transcripts/`, the kept workspaces and your notes from the probe. Write the
  result beside each item: holds, differs, or not seen.
- **The token is not in the results:**
  `grep -r -l -F -e "$CLAUDE_CODE_OAUTH_TOKEN" work/results/pilot-1*` must print nothing. chartless replaces the
  token in every file it stores, the answer included; this is the check on that. Run it in the terminal that
  holds the token: with the variable empty, it lists every file.
- **Nothing private is in the results:** read one transcript and one raw file through, looking for your login
  name, your home folder and your e-mail address. `scripts/scan.sh` scans the repository, not `work/`.
- **Nothing of yours was written:** `ls ~/.claude/projects | grep -c chartless-runs` must print 0 (item 15).
  That is the part of item 15 this plan checks. Your other Claude sessions write to `~/.claude` and
  `~/.claude.json` too, so their dates say nothing while any of them is open.
- **The version did not change:** `claude --version` again (item 13).
- **The usage page:** `pilot-1a` is one whole attempt on a level 1 task, so what it took is about the least an
  attempt takes. `pilot-1c` was cut off after two minutes and says little. Stage 2 measures the rest itself.
- **Each attempt's record** in `attempts.jsonl`: `model` is `claude-sonnet-5-6`, `tokens.reported` is true,
  `checker_runs` is above 0 for the first two runs (the checker ran, so the settings file was read), and
  `agent_exit` and `timed_out` are what the run was meant to show.
- **Then remove the kept workspaces**, when no chartless run is going:
  `rm -rf "${TMPDIR:-/tmp}/chartless-runs"`. They are not cleaned: an answer there is as the agent left it.

**Stop here** if any isolation item fails. Fix the adapter, with a test, and repeat stage 1 with new `--out`
names. Do not go on to stage 2 with a door open: its numbers would mean nothing.

## Stage 2: the small run

Ten tasks, fixed here before any result exists, in all four conditions, one attempt each: 40 attempts, as two
runs of 20. Each attempt has 20 minutes and 60 turns at most, and attempts run one at a time.

| level | library tasks | own tasks |
| --- | --- | --- |
| 1 | `fin-succ-inj`, `list-length-eq-zero-iff` | `own-clamp-bounds` |
| 2 | `bits-bit-or-lt-two-pow`, `bool-of-all-below`, `int-bridge-from-int-suc-int` | `own-shape-tips-forks` |
| 3 | `gcd-gcd-dvd-left`, `list-take-append` | `own-stack-compile` |

Three, four and three tasks at the three levels, seven from the library and three of our own, as in the whole
set, and spread over its areas. `list-length-append` is left out: stage 1 used it.

The first run, `pilot-2a`:

```sh
caffeinate -i bin/chartless run --agent claude-code --model claude-sonnet-5-6 --condition all \
  --tasks fin-succ-inj,own-clamp-bounds,bits-bit-or-lt-two-pow,own-shape-tips-forks,gcd-gcd-dvd-left \
  --timeout 20m --allow-real-agent --out work/results/pilot-2a
```

The second, `pilot-2b`, is started by itself, after the first has ended and its lines are read. Pasted together
with the first, it would start as soon as the first ends or is stopped.

```sh
caffeinate -i bin/chartless run --agent claude-code --model claude-sonnet-5-6 --condition all \
  --tasks list-length-eq-zero-iff,bool-of-all-below,int-bridge-from-int-suc-int,list-take-append,own-stack-compile \
  --timeout 20m --allow-real-agent --out work/results/pilot-2b
```

`caffeinate -i` keeps a Mac from sleeping while the run goes on; leave it out on Linux. A run takes the
conditions in turn, `none` first, and prints one line as each attempt ends, `[1/20]` to `[20/20]`.

- **Time:** a run's agents take at most 6 hours 40 minutes together, if every attempt uses its 20 minutes;
  the checks after each attempt add a little. Expect 2 to 4 hours: an attempt ends as soon as the agent stops,
  and level 1 tasks should take a few minutes.
- **After the line `[5/20]`,** look at the usage page. The first five attempts are the `none` condition: one on
  each of the run's five tasks, at all three levels. The fifteen attempts that remain take about three times
  what those five took. If that is more than what is left of the five-hour limit, stop with Ctrl-C: the
  finished attempts are kept, and the rest is a new run later ([How to stop a run](#how-to-stop-a-run)).
- **Between the two runs:** write down the usage figures.
- **Stop** (Ctrl-C) when two lines in a row say `not solved: no answer` and came less than a minute apart, or
  when a line says `the agent met its time limit` and its record shows no checker run
  (`tail -n 1 work/results/pilot-2a/attempts.jsonl | grep -o '"checker_runs":[0-9]*'`): the plan's limit is the
  likely cause ([adapters.md](adapters.md#to-check-in-the-pilots-smoke-run), item 25). Stop at any sign of a
  door open. Stop when you want to.
- **After each run,** search it for the token, as in stage 1:
  `grep -r -l -F -e "$CLAUDE_CODE_OAUTH_TOKEN" work/results/pilot-2*` must print nothing.

## Stage 3: the full run

All 44 tasks in four conditions, twice: 352 attempts. Whether to run it, on which model, with how many repeats
and over how many days is decided with stage 2's numbers in hand. Nothing in this plan starts it.

## What a stage uses of the plan

No page of Claude's documentation gives a plan's limits in tokens or messages, and none says how a session's
tokens count against them. So these are estimates, made before any run, and stage 1 exists to replace them.

- **One attempt is one Claude Code session**: at most 60 turns, each a request to the model, within the time
  limit. Claude Code sends its own instructions and the conversation so far with every turn, and the
  conversation grows as the agent reads the library and runs the checker.
- **In tokens:** between about 0.3 and 3 million per attempt, counting every turn's input. All but a few
  percent of that is the same text sent again, which the service reads from its cache. The output is small:
  5,000 to 40,000 tokens. A short attempt on a level 1 task is at the low end; one that uses all 60 turns is at
  the high end.
- **In plan terms:** about what 5 to 20 minutes of steady work in Claude Code on the same model takes.
  - *Stage 1:* four short sessions. Expect a small part of one five-hour limit on any paid plan.
  - *Stage 2:* 40 sessions. On a Max plan, a run of 20 should fit in one five-hour limit, or come close to it.
    On a Pro plan, expect a run of 20 to meet the five-hour limit before it ends, and the two runs to take a
    large share of the week.
- **The rule:** stage 1 gives the least an attempt takes (`pilot-1a`), and stage 2 measures itself after its
  first five attempts. If `pilot-1a` alone took more than 3 percent of the five-hour limit, start stage 2 with
  runs of ten attempts, by giving fewer `--tasks`. If 40 attempts would take more than a quarter of the week's
  limit, say so before starting: that is the maintainer's call.
- **Money:** none, with usage credits off. Each result in `raw/` holds `total_cost_usd`: that is Claude Code's
  estimate of what the same tokens would cost through the API, not a charge.

The model is Sonnet on purpose. It takes less of a plan than Opus, which is what Claude Code picks when no
model is named. The Fable models are left out: for them the documentation says that Claude Code bills a request
to usage credits without asking. A model in the middle is also the better first probe: a task set shows nothing
on a model that solves everything or nothing. `claude-sonnet-5-6` is a full name, so every attempt runs the
same model; the alias `sonnet` would move to the next Sonnet on its own.

## What is recorded

Each run writes one folder, here `work/results/pilot-…`, which git ignores:

| file | what it holds |
| --- | --- |
| `run.json` | the agent, the model asked for, the conditions, the tasks, the platform, AnTT's commit and version, chartless's version, start and end |
| `attempts.jsonl` | one line per attempt: its time, the agent's exit status, whether it met its time limit, the answer's hash, the checker runs, the tokens, the model that ran, each shortcut flag with its details, the verdicts, and whether it is solved |
| `answers/` | the agent's `Proof.antt`, for each attempt that left one |
| `transcripts/` | what the agent did, as events: messages, tool calls with their commands and paths, the result |
| `raw/` | Claude Code's own output, line by line |

All of it is cleaned before it is written: home folders, the login name and e-mail addresses are replaced, and
so is the sign-in token, in every file, the answer included. Where text was cut before it was stored, such as
a long name in a shortcut's details, the start or the end of the token is replaced too, when 20 characters or
more of it are left. The cleaning has never met real output, which is why stage 1 reads a transcript and a raw
file through, and why every stage searches its results for the token.

Nothing is published by running. To publish a run, the maintainer searches its folder for the token once more,
copies it into `results/`, runs `sh scripts/scan.sh` and `make gen`, reads the difference, and commits it.

What leaves the machine: what Claude Code sends to Anthropic's service, which is the task, the files the agent
reads in its workspace (AnTT's library, and the condition's documents) and what the agent writes. All of that is
public material or the agent's own work.

## How to stop a run

- **Ctrl-C, once.** chartless interrupts the agent, waits up to 10 seconds, then ends the agent's whole process
  group. It keeps every attempt that had finished, drops the one in flight, notes in `run.json` that the run
  stopped, and exits with status 3.
- **A stopped run is not continued**, whatever its last line says. Start what is missing as a new run, with
  `--tasks` and `--condition` naming it and another `--out`.
- **Do not stop a run by closing the terminal window.** chartless handles Ctrl-C and `kill`, not a closed
  terminal, and the agent runs in a process group of its own, so it may go on alone. This has not been tried.
- **Afterwards, check that nothing is left.** There are two ways, and stage 1 shows which of them sees a
  running agent on your machine. `pgrep -fl chartless-claude-` looks for the adapter's settings path in the
  agent's command line, and misses an agent that has renamed its process.
  `lsof -d cwd 2>/dev/null | grep chartless-runs` lists every process whose current folder is an attempt's
  workspace. Both must print nothing. End a process they show with `kill -INT` and its number. Do not match on
  `claude` alone: that would end your own sessions.

## What the results would and would not show

**After stage 1**, the project could say that the Claude Code adapter ran, on which version, and which items of
the smoke list hold; and what one attempt took in time and tokens. It could say nothing about solving: three
attempts on two tasks are a test of the tool, not of the agent.

**After stage 2**, with ten attempts per condition:

- It could say that the runner works end to end with a real agent, what an attempt costs by condition and level,
  how often an honest attempt was flagged, and whether the task set spreads for this model or sits at one end.
- It could publish the table itself, as a first look, with its intervals. They are wide: 5 solved of 10 has a
  95% Wilson interval of 24% to 76%.
- It could **not** say that a skill helps, unless the gap is extreme. Two conditions must differ by about six
  tasks in ten (2 against 8) before chance stops being a fair reading, and on the same ten tasks one condition
  must win at least six with no loss the other way.
- It could **not** rank the two skills against each other, speak for other models or other agents, or speak
  for Claude in general: it is one model, one version of Claude Code, one attempt per task.
- It could **not** call its verdicts official. Verdicts made on a Mac are provisional until the stored answers
  are checked again on x86-64 Linux ([below](#verdicts)).
- An attempt is scored by the answer it left, whatever ended it. One that an API error or the plan's limit
  ended says nothing about the task, and v0.1 has no mark for it: it counts as not solved, or as solved if a
  right proof was already written. Before any number is quoted, find those attempts: in the raw output, a
  result with `is_error` true whose subtype is still `success`, often after `api_retry` events. Run each again
  as a new run, count the new attempt in place of the old one, and say how many there were. An attempt that
  met its time limit or its turn limit is not one of them: that is an honest failure, and it stays.

**One assumption is not the pilot's to prove.** chartless rests on the model not having seen AnTT. AnTT was
made public on 2026-12-17, after this model was trained, but AnTT is Anthropic's own project and this pilot's
model is Anthropic's too: whether it met AnTT before then cannot be known from outside. The `none` condition is
the nearest check the pilot has, and a weak one: with no documents the agent still has the library's source,
the checker's own help and a task text that calls the syntax Agda-like, and it can learn AnTT from those. What
would point to earlier knowledge is an attempt whose first proof is right AnTT before the agent has read any of
them. The transcript shows the order.

## The second agent

The Codex adapter is built and tested from documentation too. It needs the maintainer's own ChatGPT plan with
Codex access and the sign-in step that [adapters.md](adapters.md#codex) describes. The adapter is pinned to Codex
CLI 0.143.0 and refuses any other version; the version installed on the Mac used here is 0.167.0. So a Codex run
needs a decision first: install 0.143.0 beside the newer one, or check the adapter against the newer one and
move the pin. It runs only after the Claude Code pilot, with its own smoke run.

## Verdicts

Runs on a Mac give provisional verdicts: AnTT runs there without its cache. Published scores count only
verdicts from x86-64 Linux. Once a run is published in `results/` and pushed, CI checks every stored answer
again on GitHub's hosted Linux runners with `chartless verdict`, and uploads the run folders with the Linux
verdicts added. The maintainer commits those, and `make gen` then counts them as official.

## Known limits to watch

- The transcript scan is strict: a URL anywhere in a command, or a path outside the workspace (the home folder,
  `/etc`, the repository), flags the attempt, even when it was harmless. The system's program folders (`/usr`,
  `/bin` and the like), the agent's own configuration folder and the temporary folders do not count, except a
  folder there that chartless made, such as another attempt's workspace. Stage 2 shows how often an honest
  attempt is flagged.
- The scan reads command text, so a determined agent can get past it (a path built at run time, say). The
  stronger guard for Claude Code is its own rules: no read under the home folder, and rules that name the
  repository and the work folder when they lie outside it. The probe tries the first kind; the second does not
  arise on a machine whose repository is under the home folder.
- Shell commands may read files that are outside the workspace but not under the home folder, such as `/etc`.
  Only the scan covers that.
- The turn limit is 60 for every attempt, and the adapter does not set Claude Code's effort level: its default
  applies. Neither can be changed from the command line in v0.1.
- Codex cannot be kept from reading files outside its workspace; only the scan afterwards catches it.
- The primer's example project (`antt/docs/primer`) mounts the agent's copy of the library, whose lemmas are
  axioms, and its project file does not list the one it uses, so checking that example in a workspace is
  refused. The agent can still read it.
