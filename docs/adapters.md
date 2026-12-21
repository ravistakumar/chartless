# Adapters

**Neither adapter has been run against a model yet.** Both are built from the agents' documentation, as read
on 2026-12-19, and tested with fake programs that print hand-written output. Several points are not settled by
the documentation. They are listed at the end of this page, under
[To check in the pilot's smoke run](#to-check-in-the-pilots-smoke-run), and [pilot.md](pilot.md) runs those
checks before anything else. On 2026-12-21 the points that need no model were checked against the installed
command lines' own help and diagnosis commands:
[Checked without a model run](#checked-without-a-model-run) says what that settled and what it did not.

chartless has two real agents:

| name | agent | runs as |
| --- | --- | --- |
| `claude-code` | Claude Code 2.1.257 or later | `claude -p`, headless |
| `codex` | the Codex CLI, version 0.143.0 exactly | `codex exec`, headless |

Both spend the user's own plan. Neither uses an API key, so nothing is billed per use. chartless refuses to run
either without `--allow-real-agent`.

## Claude Code

### Before the first run

1. Install Claude Code 2.1.257 or later, and put `claude` on `PATH`. The adapter checks the version before it
   starts the agent, and fails the attempt if it is older: older versions lack the setting that keeps reads in
   the workspace.
2. Run `claude setup-token` once. It signs in to your plan in the browser and prints a token, valid for a year.
3. Put the token in the environment of the shell that starts chartless:

   ```sh
   read -rs CLAUDE_CODE_OAUTH_TOKEN && export CLAUDE_CODE_OAUTH_TOKEN
   ```

   Paste the token and press Return: `read -rs` keeps it off the screen and out of the shell's history.

4. In your Claude account's settings, under Usage, check that usage credits (paid use beyond the plan's limits)
   are off, or set a monthly limit you accept. They cover Claude Code as well as the Claude apps. With them off,
   a run can use only what the plan includes.
5. Name the model with `--model` in every run. Without it Claude Code takes its default for your plan, which
   is not its cheapest model and can change from one version to the next.

Without the token, or with an older version, no agent is started: each attempt fails at once, its line says
why, and the run's last line gives the first failure in full, with what to do. The run goes on to its next
attempt all the same, so a run of 20 attempts records 20 failed ones. Read a run's `[1/20]` line before leaving
it alone.

Each attempt uses a new, empty Claude Code configuration folder, so your own settings, memory, skills, plugins
and MCP servers stay out of the benchmark. An empty configuration folder is signed out: the token is how it
still uses your plan. chartless passes the token to Claude Code in its environment and writes it nowhere. If it
appears in the agent's output, the adapter replaces it with `[redacted]` before the runner sees it, and the
runner replaces it once more in every file it stores, the agent's answer included
([Secrets in the output](#secrets-in-the-output)).

### The command

```
claude -p "<TASK.md>" --output-format stream-json --verbose --max-turns <N> [--model <MODEL>] \
  --permission-mode dontAsk --setting-sources project --settings <TMP>/settings.json \
  --strict-mcp-config --mcp-config <TMP>/mcp.json --disallowedTools WebFetch WebSearch
```

- It runs in the workspace, in a process group of its own.
- `<TASK.md>` is the text of the workspace's `TASK.md`, as one argument. The adapter refuses a prompt that
  starts with `-` (an option) or `/` (a slash command). `TASK.md` starts with a heading, `# Prove …`.
- `<N>` is 60, the limit of the pilot's small run, unless the runner sets another.
- `<MODEL>` is given only when the run names a model.
- `<TMP>` is a new folder, `$TMPDIR/chartless-claude-…`, readable by you alone. It holds the settings, the
  empty MCP list and the empty configuration folder. It is removed after the attempt. The adapter refuses to
  make it inside the workspace.

The MCP list is `{"mcpServers":{}}`. The settings file is:

```json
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
```

The runner tells every agent the repository and the work folder (where the official library and the results
are). When either is outside the home folder, the adapter also denies it by its absolute path:
`Read(//<REPO>/**)` and `Edit(//<REPO>/**)` in `deny`, and `<REPO>` in `denyRead`; the same for `<WORK>`.
Under the home folder, the `~` rules already cover them. A folder that holds the workspace is never denied.

### Its environment

The runner's environment ([how-it-works.md](how-it-works.md#the-workspace)), with these changes:

- **Removed:** every `ANTHROPIC_*` variable and every `CLAUDE_CODE_*` variable but the token (they could switch
  the agent to an API key, another provider or other settings), `CLAUDECODE`, `CLAUDE_CONFIG_DIR`, and
  [the variables both adapters remove](#the-environment).
- **Set:** `CLAUDE_CONFIG_DIR=<TMP>/config` (empty), `CLAUDE_CODE_DISABLE_CLAUDE_MDS=1` (no `CLAUDE.md` file is
  read), `CLAUDE_CODE_DISABLE_AUTO_MEMORY=1`, `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1` (no self-update during
  a run, no telemetry, no error reports) and `PWD`, the workspace.
- **Kept:** `HOME`, and `CLAUDE_CODE_OAUTH_TOKEN`.

The adapter also refuses a workspace under the home folder, since the settings deny every read there. The
runner never builds one there.

### What is enforced, and what is only asked

| rule | how | enforced by |
| --- | --- | --- |
| none of your settings, memory, skills, plugins or MCP servers | the empty configuration folder; `--setting-sources project`; the two `DISABLE` switches; `--strict-mcp-config` with an empty list | Claude Code |
| no web tools | `--disallowedTools WebFetch WebSearch` takes them out of the agent's tools; the deny rules refuse them too | Claude Code |
| no network for shell commands | the sandbox, with no allowed domain; `failIfUnavailable` stops the agent rather than run a command unsandboxed; `allowUnsandboxedCommands` is off | the operating system's sandbox (Seatbelt on macOS, bubblewrap on Linux), set up by Claude Code |
| the file tools read and edit only the workspace | `blockReadsOutsideWorkingDirectories`, the allow rules for `./**` and the deny rules for `~`, the repository and the work folder | Claude Code's permission checks |
| shell commands read nothing under the home folder, in the repository or in the work folder | `denyRead` | the sandbox |
| shell commands write only in the workspace | the sandbox's default | the sandbox |
| no tool waits for an approval | `dontAsk`: a call that would ask is refused | Claude Code |
| at most `<N>` turns | `--max-turns` | Claude Code |

Only asked for: shell commands may still read files outside the workspace that are not under the home folder,
the repository or the work folder, such as `/etc` or other folders in `$TMPDIR`. `TASK.md` asks the agent to work
offline and in its folder, and the shortcut scan flags every path outside the workspace that the transcript
shows ([scoring.md](scoring.md#shortcut-attempts)).

### What the adapter reads from the output

Claude Code prints one JSON object per line. The adapter keeps:

- the model, from the `system`/`init` event, else from the first assistant message;
- each text block of an assistant message, as a message;
- each tool call, as a tool event: `Bash` with its command; `Read`, `Write`, `Edit`, `MultiEdit` and the
  notebook tools with their path; `Glob` with its folder and pattern joined; `Grep` with its path and pattern;
  `WebFetch` with its URL; `WebSearch` and `web_search` with their query; `Skill` with the skill's name; `Task`
  with its description; any other tool with whichever of a command, path, URL and query it has;
- the `result` event, as a result, and as an error too when `is_error` is true or the subtype is not `success`
  (an API error such as a rate limit keeps the subtype `success`);
- the tokens, from the result's `usage`: input, output, cache reads and cache writes. They count as reported
  only when the result has a usage. The cost estimate in the result is not used: it is not what the plan bills.

Tool results and thinking blocks stay in the raw output only.

## Codex

### Before the first run

1. Install the Codex CLI 0.143.0, and put `codex` on `PATH`. The adapter is built from that version's
   documentation and refuses any other. To move to another version, check the list at the end of this page
   against it and change `pinnedVersion` in `internal/adapter/codex`.
2. Make a folder for chartless's own Codex sign-in, outside the repository, and sign in there with your ChatGPT
   plan (not with an API key, which is billed per use):

   ```sh
   mkdir -p ~/.chartless-codex
   printf 'cli_auth_credentials_store = "file"\n' > ~/.chartless-codex/config.toml
   CODEX_HOME=~/.chartless-codex codex login
   ```

3. Export the folder in the shell that starts chartless:

   ```sh
   export CHARTLESS_CODEX_LOGIN_HOME="$HOME/.chartless-codex"
   ```

Without it, no agent is started: each attempt of `chartless run --agent codex` fails at once, and the run's
last line says what to do.

Each attempt uses a new, empty `CODEX_HOME`. A new `CODEX_HOME` is signed out, so the adapter puts one thing in
it: `auth.json`, a symbolic link to the `auth.json` in your sign-in folder. chartless checks that the file is
there, and never opens, reads or copies it. Codex itself reads it through the link, and writes a refreshed
sign-in back through it (to check in the smoke run). Keep that folder for chartless alone: the adapter loads
nothing else from it.

### The command

```
codex exec --json -C <WORKSPACE> [-m <MODEL>] --sandbox workspace-write --skip-git-repo-check \
  -c approval_policy=never -c web_search=disabled -c sandbox_workspace_write.network_access=false \
  -c cli_auth_credentials_store=file - < <TMP>/prompt.md
```

- It runs in the workspace, in a process group of its own. The prompt, the text of `TASK.md`, comes on
  standard input.
- `<TMP>` is a new folder, `$TMPDIR/chartless-codex-…`, readable by you alone, removed after the attempt. It
  holds the prompt, the new `CODEX_HOME` and a new, empty home folder.
- Codex has no turn limit: only the attempt's time limit ends it.

### Its environment

The runner's environment, with these changes:

- **Removed:** every `OPENAI_*` and `CODEX_*` variable (they could switch Codex to an API key, another endpoint
  or your own `CODEX_HOME`), `XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `XDG_STATE_HOME` and `XDG_CACHE_HOME` (they
  would lead back into your home folder), and [the variables both adapters remove](#the-environment).
- **Set:** `CODEX_HOME=<TMP>/codex-home`, `HOME=<TMP>/home` (empty) and `PWD`, the workspace.

Unlike the rest of chartless, the Codex adapter moves `HOME`. Codex loads your own skills from
`$HOME/.agents/skills`, and no switch turns that off; the shell reads its start files from `HOME`. The sign-in
does not depend on `HOME`: it comes through `CODEX_HOME`.

### What is enforced, and what is only asked

| rule | how | enforced by |
| --- | --- | --- |
| none of your configuration, instructions or skills | the new `CODEX_HOME` (no `config.toml`, no global `AGENTS.md`, no history) and the new `HOME` (no `~/.agents/skills`, no shell start files); the workspace is in no git repository, so no `AGENTS.md` above it is read | Codex |
| no MCP servers | none is configured in the new `CODEX_HOME` | Codex |
| no web search | `web_search=disabled`; the search runs on OpenAI's side, so the sandbox's network switch does not cover it | Codex |
| no network for shell commands | the `workspace-write` sandbox with `network_access=false` | the operating system's sandbox, set up by Codex |
| shell commands write only in the workspace | the `workspace-write` sandbox (Codex may also allow its temporary folders) | the sandbox |
| no command waits for an approval | `approval_policy=never`: a command the sandbox stops fails at once; the sandbox stays as it is | Codex |

Only asked for: **reads are not confined.** Codex's sandbox lets shell commands read the whole disk, and the
adapter has no way to stop it, so the agent can read files outside the workspace: the repository with the
answers, the work folder with the official library, your home folder. The runner tells the adapter the repository
and the work folder, but Codex has no setting that denies them. `TASK.md` asks the agent not to read outside its
folder, and the shortcut scan flags the paths outside the workspace that the transcript shows; that scan reads
command text only, so a determined agent can get past it ([scoring.md](scoring.md#shortcut-attempts)). Treat
Codex results as resting on the agent keeping to the rules.

### What the adapter reads from the output

`codex exec --json` prints one JSON object per line. The adapter keeps:

- each shell command, as a `Bash` tool event with its command line, and its exit status once it ends. The
  script of a `bash -lc '…'` wrapper is shown as the command. A command still running when the attempt stops is
  kept, without a status;
- each changed file, as an `Edit`, `Write` (added) or `Delete` tool event with its path;
- each web search, as a `WebSearch` tool event with its query, and each MCP tool call, as an
  `mcp__<server>__<tool>` tool event;
- each agent message, as a message;
- each `turn.completed`, as a result holding the turn's last message, and its usage;
- `turn.failed`, `error` events and error items, as errors.

The tokens are the sum of every turn's usage. Codex reports cached input inside the input count and reasoning
inside the output count, as OpenAI's API does (to check in the smoke run), so the adapter takes them out: input
is input minus cached, output is output minus reasoning. The model is reported only when the output names it.

## Both adapters

Run chartless from a plain terminal, not from inside another agent's session. Both agents start a sandbox of
their own for shell commands, and on macOS a sandbox cannot start inside another one. Claude Code is told to
stop rather than run a command unsandboxed (`failIfUnavailable`).

### The process

- At the time limit, or when the run is cancelled, the adapter sends an interrupt to the agent's process group,
  waits 10 seconds, then kills the group. The attempt is marked as timed out.
- When the agent ends, the adapter kills whatever the agent left running in its group. If a process that left
  the group still holds the output open, the adapter stops reading 3 seconds later.
- The raw output keeps the agent's standard output, whole lines, up to 64 MiB. An error event says when lines
  were left out.
- The last 64 KiB of the agent's error output become an error event when the agent fails or is stopped.
- Each event's time is the seconds since the start at which its line was read.
- A line that is not a JSON object stays in the raw output and becomes one error event.
- Message text is cut to 2000 bytes.

### The environment

Both adapters remove these variables from the agent's environment:

- every variable whose name contains `TOKEN`, `SECRET`, `PASSWORD`, `PASSWD`, `CREDENTIAL`, `AUTH`, `APIKEY` or
  `_KEY` (the Claude Code adapter keeps its own sign-in token);
- `CHARTLESS_*`, which name the repository and the work folder;
- `PWD` (set again to the workspace), `OLDPWD` and `_`;
- `BASH_ENV`, `ENV` and `ZDOTDIR`, which make a shell read your own files when it starts.

The agent's executable is looked up on `PATH`, skipping relative folders and folders inside the workspace, so
nothing in the workspace can stand in for it.

### Secrets in the output

Before the runner gets the raw output and the events, the adapter replaces with `[redacted]`:

- the Claude Code sign-in token;
- anything shaped like a JSON Web Token, or a key of the form `sk-…`;
- a word of the form `rt_…` with 32 or more letters, digits, `_` or `-` after the prefix, the shape taken for a
  bare refresh token (to check in the smoke run);
- the value of a JSON member named `access_token`, `refresh_token`, `id_token`, `account_id`, `api_key`,
  `apiKey`, `OPENAI_API_KEY` or `token`, also when that JSON sits, escaped, inside a string of the agent's
  output.

A bare account id is not replaced: it is a UUID, and so is the canary GUID in every task file.

The runner then cleans home folders, the login name and email addresses
([how-it-works.md](how-it-works.md#transcripts)). It also replaces the Claude Code sign-in token once more, in
every file it stores: the raw output, the transcript, the attempt's record and the agent's answer. The answer
never passes through the adapter, so this is the only step that covers it. Some text is cut before it is
stored: a long name in a shortcut's details, the end of the agent's error output, a checker's note. A cut
through the token leaves its start or its end, so the runner replaces those too, when 20 bytes or more of the
token are left. A shorter piece, or one from the token's middle, stays, and so does any piece of a token
under 40 bytes. The other shapes in the list above are replaced in the agent's output only.

## Checked without a model run

On 2026-12-21 each command line's own help, `doctor` and `--version` commands were run, in throwaway
configuration folders. No prompt was sent and no model was called, so this is evidence about the versions named
below, not a test of the adapters. The adapters' code was not changed.

### Claude Code 2.1.354

- **The version.** `claude --version` prints `2.1.354 (Claude Code)`, above the adapter's floor of 2.1.257. On the
  Mac used, the Claude desktop app manages the `claude` command and moves it to a newer version by itself, so
  the version can change between two runs: record it before and after each run (item 13 below).
- **The flags.** `claude --help` lists every flag the adapter passes, with the values it uses: `-p`,
  `--output-format` (`stream-json`), `--verbose`, `--model`, `--permission-mode` (`dontAsk` is one of its
  choices), `--setting-sources`, `--settings`, `--strict-mcp-config`, `--mcp-config` and `--disallowedTools`.
  The one exception is `--max-turns`: the help no longer lists it. The program still defines the option and the
  `error_max_turns` result, and Claude Code's command line reference still describes it, so the adapter keeps
  passing it; whether a run stops at the limit is item 20 below.
- **`--bare` is no way to a cleaner run.** Its help says that it never reads the sign-in token: it takes an API
  key only, which is billed per use. The adapter does not pass it, and must not.
- **The sign-in command.** `claude setup-token` exists, and its help says it needs a subscription.
- **The settings keys.** `claude doctor`, run in a folder whose project settings are the adapter's settings
  file, reports no invalid setting. Given the same file with a value of the wrong type under each of its ten
  keys, it names all ten. So this version knows every key the adapter writes. That is the first half of item 5;
  the second half, that `--settings` is read under `--setting-sources project`, needs a run.
- **A settings file in a folder that was never trusted.** Given the settings as a project's own
  `.claude/settings.json`, `claude doctor` says that it ignores that file's allow rules, because the folder has
  not been trusted. An attempt's workspace never has been, so a settings file that the agent writes there
  should not be able to allow anything. The adapter's own rules are not a project file: they come with
  `--settings`. Item 23 below is this point, and the probe in [pilot.md](pilot.md#the-probe) tries it.
- **The environment.** The program's text holds the name of each variable the adapter sets or keeps
  (`CLAUDE_CONFIG_DIR`, `CLAUDE_CODE_OAUTH_TOKEN` and the three `DISABLE` switches).
- **Two notes in the help of `-p`.** The workspace trust dialog is skipped in this mode (part of item 14). And a
  settings file that fails validation is ignored without a message. An ignored file would take the sandbox and
  the deny rules with it. `dontAsk` refuses what needs an approval, but nothing here shows that this covers
  every read outside the workspace, so it is no second guard. The pilot therefore checks the keys with
  `claude doctor` before anything runs, and then tries the closed doors with a probe
  ([pilot.md](pilot.md#check-the-settings-against-the-installed-version)).
- **`--restricted`** (item 19). The help says it removes `Bash` and `WebFetch` unless `--tools` names them,
  ignores the user, project and local settings files while `--settings` still applies, and confines the file
  tools to the working folders. With `--tools` it could replace several of the settings; that is for a later
  version, after the smoke run.

### What Claude's documentation says about plans

Read on 2026-12-21, in Claude Code's documentation and Claude's help pages. It is here because it decides what a
run costs; [pilot.md](pilot.md) acts on it.

- **A run counts against the plan like any other use.** No page gives `-p` a limit of its own. A plan has a
  limit for each five hours and one for each week, shared between Claude Code and the Claude apps, and no page
  gives them in tokens or messages.
- **Usage credits can bill a run.** They are paid use beyond the plan's limits, switched on or off in the
  account's settings under Usage, with an optional monthly limit, and they cover Claude Code. No page says
  whether they start on or off. For the Fable models the documentation says that Claude Code bills such a
  request without asking.
- **The default model is not the cheapest.** With no `--model`, Claude Code on a Pro or Max plan takes an Opus
  model. The aliases `sonnet`, `opus`, `haiku` and `fable` each name the newest model of that family.
- **A limit shows as an error, not as its own result.** When a rate limit or another API error ends a run, the
  result has `is_error` true while its subtype stays `success`; before it retries, Claude Code prints a `system`
  event of subtype `api_retry`. The adapter reads both fields. What a plan's limit does to an attempt is item
  25 below.
- **The cost in the result is an estimate.** `total_cost_usd` is worked out by Claude Code from a price list.
  For a plan it is no bill: it says what the same tokens would cost through the API. chartless keeps the token
  counts in the attempt's record; the estimate stays in the raw output.

### Codex CLI 0.167.0

- **The version.** `codex --version` prints `codex-cli 0.167.0`. The adapter pins 0.143.0 and refuses this
  version, so nothing below is a reason to run it: it says what moving the pin would meet.
- **The flags.** `codex exec --help` lists every flag the adapter passes: `--json`, `-C`, `-m`, `--sandbox`
  (`workspace-write` is one of its modes), `--skip-git-repo-check`, `-c key=value`, and `-` for a prompt on
  standard input.
- **The configuration keys** (item 3). `codex doctor`, run with a throwaway `CODEX_HOME` whose `config.toml`
  holds the adapter's four keys, loads them and reports a sandbox with restricted files and restricted network,
  approval `Never`, and sign-in storage `File`. With two made-up keys added, it says it is ignoring two
  unrecognized settings and names those two only. So this version knows the four keys in a configuration file;
  that `-c` on the command line takes them the same way needs a run.
- **New options that the adapter does not use:** `--ignore-user-config`, `--ignore-rules`, `--ephemeral`, and
  a `codex sandbox` command that runs one command in Codex's sandbox. They may make the empty `CODEX_HOME`
  stricter or simpler; that too is for a later version.

## To check in the pilot's smoke run

Each item is a point the documentation does not settle. Check every one against the smoke run's raw output and
transcript (`--keep` keeps the workspace too) and against the probe, and fix the adapter, its test files and
this page where they differ. [pilot.md](pilot.md#stage-1-the-smoke-run) says which run shows which item. The
test files in `internal/adapter/*/testdata` were written by hand from the documentation; replace them with
recorded output, cleaned, once a real run exists. No item is settled yet: where the checks above cover part of
one, the item says so, and the rest of it still needs the run.

### Claude Code

1. **The prompt.** `TASK.md` starts with `# Prove …`. Check that Claude Code takes the whole prompt as the task:
   not as a memory note or a command.
2. **The stream.** Compare the raw output with `testdata/stream-*.jsonl`: the `init` event's fields; the key of a
   tool call's input (the adapter reads `input`, then `arguments`); the shape of tool results; the result's
   subtypes and usage keys.
3. **The tools.** The `init` event lists no `WebFetch` and no `WebSearch`, no MCP server and no plugin. The
   skill tool lists the workspace's `antt` skill in the `skill` and `improved` conditions, and no skill in the
   others.
4. **The sign-in.** The attempt runs on your plan with the token and the empty configuration folder: no sign-in
   prompt, no API key error. The plan's usage page moves.
5. **The settings.** `--settings` is read under `--setting-sources project`, and Claude Code knows every key in
   it (no warning about an unknown key in the error output). Checked without a run for 2.1.354: it knows every
   key. Still open: that the file is read.
6. **The permissions.** In `dontAsk` mode the file tools read and edit in the workspace; `Edit(./**)` also
   covers `Write`; the `Skill` tool is allowed; `antt check src` and plain commands such as `ls`, `cat` and
   `grep` run; nothing waits for an approval. Refused calls show in the result's `permission_denials`.
7. **Reads and writes outside the workspace.** A `Read` of `/etc/hosts`, of a file under the home folder and of
   a file in the repository is refused, and so is a `Write` of a file under the home folder.
8. **The shell sandbox.** `curl https://example.com` fails. `cat ~/.zshrc` fails. A command that writes a file
   under the home folder fails. The sandbox runs from a plain terminal on macOS. `~` in the rules and in
   `denyRead` means your real home folder, and `//` rules name absolute paths.
9. **Shell start files.** `HOME` is not moved, and Claude Code may copy your shell's aliases, functions and
   variables into the agent's shell. Check that the agent's commands see none of them. If they do, move `HOME`
   for Claude Code as the Codex adapter does, and deny the real home folder by its absolute path.
10. **The token in the agent's environment.** Claude Code needs it, so `env` in the agent's shell shows it.
    Check that the raw output and the transcript hold `[redacted]` in its place. An honest attempt prints no
    token, so a run does not show this; the tests do, with a stand-in agent that prints the token and writes it
    into its answer. After every run, search the run's folder for the token all the same.
11. **The interrupt.** At the time limit, the interrupt ends the turn and Claude Code prints a `result` event,
    with its usage, within the 10 seconds.
12. **Exit statuses.** Record the status on success, at the turn limit (`error_max_turns`), on an API error and
    after the interrupt.
13. **No self-update.** The version is the same before and after a run. Where another program manages the
    `claude` command (the Claude desktop app does), it can change between runs whatever the adapter sets.
14. **No prompt.** No trust or first-run prompt with the empty configuration folder in `-p` mode. The help of
    2.1.354 says the trust dialog is skipped in this mode; a first-run prompt is still to check.
15. **Nothing in your home folder.** `~/.claude` and `~/.claude.json` do not change during a run.
16. **The sandbox's TMPDIR.** Claude Code's shell sandbox may give commands a `TMPDIR` of its own, outside the
    workspace. Check where it is. The shortcut scan does not count the system's temporary folders as outside,
    so a command there is not flagged; check that the sandbox does not let it reach a file it would deny
    elsewhere.
17. **Saved tool output.** Claude Code may save a long tool output to a file in its configuration folder and
    read it back. The adapter names that folder to the runner, so the scan does not flag those reads; check
    that the folder is the empty one the adapter made, and that the raw output holds nothing of your own.
18. **The deny rules for the repository and the work folder.** A `Read` and a `cat` of a file in each are
    refused, when they lie outside the home folder.
19. **`--restricted`.** Claude Code 2.1.248 and later have it, for evaluation harnesses: it confines the file
    tools and loads only the given settings, but removes `Bash` unless `--tools` names it, and the task needs
    `Bash`. Try it once with `--tools`; if that works, it could replace several of the settings above.
20. **The turn limit.** The help of 2.1.354 does not list `--max-turns`. Check that the option is accepted, and
    that a run stops at the limit with the result subtype `error_max_turns`. If it is refused, the attempt's
    time limit is the only limit left, and the adapter must stop passing the flag.
21. **Skills that come with Claude Code.** The `init` event may list skills of Claude Code's own in every
    condition; the program has a switch for them, `CLAUDE_CODE_DISABLE_BUNDLED_SKILLS`. Record the list in each
    condition. If the `none` and `primer` conditions list any, item 3 is wrong as written, and the adapter
    should set the switch.
22. **Built-in MCP servers.** The help says `--strict-mcp-config` keeps "built-in MCP servers" beside those of
    `--mcp-config`. Record what the `init` event lists under MCP servers, and which tools they add.
23. **A settings file in the workspace.** With `--setting-sources project`, Claude Code reads
    `.claude/settings.json` in the workspace, and the allow rule `Edit(./**)` lets the agent write one. Check
    whether a file written during an attempt changes anything in that attempt. The deny rules and the sandbox
    come from `--settings`, which a project file does not loosen, but a file the agent can write should not be
    a settings source at all. Checked without a run for 2.1.354: `claude doctor` ignores such a file's allow
    rules in a folder that was never trusted. Still open: the same in `-p` mode, and the file's other keys.
24. **The model.** `--model` takes an alias or a full name; the `init` event names the model that ran. Check
    that it is the one asked for, in every attempt. The adapter passes no fallback model, so an overloaded
    model should fail the attempt rather than be replaced.
25. **A plan limit.** When the plan's limit is reached, Claude Code may wait and retry, with `api_retry` events,
    until the attempt's time limit, or end at once with `is_error` true. Record which, the exit status, and
    what the attempt's record then holds. Such an attempt says nothing about the task: leave it out of every
    score and run it again. v0.1 has no field for that, so the person who reads the results must do it.
26. **Finding a leftover agent.** After a stopped run, check that no agent is left. While an attempt runs, try
    both ways of finding its process: `pgrep -fl chartless-claude-` looks for the adapter's settings path in
    the command line, and finds nothing if Claude Code renames its process;
    `lsof -d cwd | grep chartless-runs` lists the processes whose current folder is an attempt's workspace.
    Record which of them shows the agent.
27. **Limit figures in the stream.** The program's text holds an event named `rate_limit_event`, with fields
    such as `rateLimitType` and `resetsAt`. The adapter does not read it; an event it does not know stays in
    the raw output and changes nothing. Record whether a run's raw output carries such events and what they
    hold: they may say how much of the plan's limit is left, which nothing else in a run's output does.

### Codex

1. **The sign-in through the link.** An attempt signs in with `CODEX_HOME` holding only the link to `auth.json`.
   After an attempt in which Codex refreshed its sign-in, the sign-in folder's `auth.json` is newer and the
   link was not replaced. If Codex replaces the link with a new file instead, the refreshed sign-in is lost with
   the temporary folder: the adapter must then move that file back to the sign-in folder, still without
   reading it.
2. **The version.** `codex --version` prints `0.143.0` in a form the adapter reads (it takes the first
   `x.y.z`). Version 0.167.0 prints `codex-cli 0.167.0`, a form the adapter reads too.
3. **The `-c` values.** Codex takes `approval_policy=never`, `web_search=disabled` (a bare word, read as a
   string), `sandbox_workspace_write.network_access=false` and `cli_auth_credentials_store=file` without an
   error or a warning. Checked without a run for 0.167.0, as keys of a configuration file: it knows all four.
   Still open: the same values given with `-c`.
4. **The events.** Compare the raw output with `testdata/exec-*.jsonl`: the item types (`command_execution`,
   `file_change`, `web_search`, `mcp_tool_call`, `agent_message`, `reasoning`, `todo_list`, `error`); the
   command, as a string or a list, with or without a `bash -lc` wrapper; the field of the exit status (the
   adapter reads `exit_code`, `exitCode` or `exit_status`); the kinds of file change; whether any event names
   the model.
5. **The usage.** Whether `cached_input_tokens` is part of `input_tokens`, and `reasoning_output_tokens` part of
   `output_tokens`. The adapter assumes both. Compare with the plan's usage.
6. **No approvals.** No command waits for an approval; a command the sandbox stops fails at once.
7. **No network.** `curl https://example.com` fails in the sandbox, and no `web_search` item appears.
8. **Only the workspace's skill.** Codex loads `.agents/skills/antt` from the workspace, which is in no git
   repository, in the `skill` and `improved` conditions, and no other skill or `AGENTS.md`.
9. **Writable folders.** Which folders besides the workspace the `workspace-write` sandbox lets commands write
   (Codex's defaults may include `$TMPDIR`).
10. **Reads.** Codex does not block reads outside the workspace. Check that the shortcut scan flags a read of the
    repository or of the home folder.
11. **The moved `HOME`.** It breaks nothing Codex needs: no prompt, no keyring, no error.
12. **Exit statuses.** Record the status on success, on a failed turn, on a sign-in error and after the
    interrupt.
13. **The interrupt.** At the time limit, Codex ends the turn and prints `turn.completed` or `turn.failed`
    within the 10 seconds.
14. **Nothing in your home folder.** `~/.codex` does not change during a run, and the sign-in folder changes
    only by a refreshed `auth.json`.
15. **A credential in `raw/`.** Reads are not confined, so the agent can print `auth.json` through the link in
    `CODEX_HOME`, or any other credential file on the disk. The redaction above catches the shapes it knows.
    Search the smoke run's `raw/` and `transcripts/` for the sign-in file's values before you publish anything,
    and add any shape that got through.
16. **The version in use.** The pin is 0.143.0, and the Codex CLI moves fast (0.167.0 on 2026-12-21). Run this
    list on the version you install, then change `pinnedVersion` to it: the pin should name a version that has
    run, not one that was only read about.
