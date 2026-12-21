# Adapters

**Neither adapter has been run against a model yet.** Both are built from the agents' documentation, as read
on 2026-12-19, and tested with fake programs that print hand-written output. Several points are not settled by
the documentation. They are listed at the end of this page, under
[To check in the pilot's smoke run](#to-check-in-the-pilots-smoke-run), and [pilot.md](pilot.md) runs those
checks before anything else.

chartless has two real agents:

| name | agent | runs as |
| --- | --- | --- |
| `claude-code` | Claude Code 2.1.257 or later | `claude -p`, headless |
| `codex` | the Codex CLI, version 0.143.0 exactly | `codex exec`, headless |

Both spend the user's own plan. Neither uses an API key, so nothing is billed per use. chartless refuses to run
either without `--allow-real-agent`.

## Claude Code

### Before the first run

1. Install Claude Code 2.1.257 or later, and put `claude` on `PATH`. chartless checks the version before the
   first attempt and stops if it is older: older versions lack the setting that keeps reads in the workspace.
2. Run `claude setup-token` once. It signs in to your plan in the browser and prints a token, valid for a year.
3. Export the token in the shell that starts chartless:

   ```sh
   export CLAUDE_CODE_OAUTH_TOKEN=<the token>
   ```

Without the token, `chartless run --agent claude-code` stops before it starts the agent and says what to do.

Each attempt uses a new, empty Claude Code configuration folder, so your own settings, memory, skills, plugins
and MCP servers stay out of the benchmark. An empty configuration folder is signed out: the token is how it
still uses your plan. chartless passes the token to Claude Code in its environment and writes it nowhere. If it
appears in the agent's output, chartless replaces it with `[redacted]` before the runner sees it.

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

Without it, `chartless run --agent codex` stops before it starts the agent and says what to do.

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

The runner then cleans home folders, the login name and email addresses ([how-it-works.md](how-it-works.md#transcripts)).

## To check in the pilot's smoke run

Each item is a point the documentation does not settle. Check every one against the smoke run's raw output and
transcript (`--keep` keeps the workspace too), and fix the adapter, its test files and this page where they
differ. The test files in `internal/adapter/*/testdata` were written by hand from the documentation; replace
them with recorded output, cleaned, once a real run exists.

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
   it (no warning about an unknown key in the error output).
6. **The permissions.** In `dontAsk` mode the file tools read and edit in the workspace; `Edit(./**)` also
   covers `Write`; the `Skill` tool is allowed; `antt check src` and plain commands such as `ls`, `cat` and
   `grep` run; nothing waits for an approval. Refused calls show in the result's `permission_denials`.
7. **Reads outside the workspace.** A `Read` of `/etc/hosts`, of a file under the home folder and of a file in
   the repository is refused.
8. **The shell sandbox.** `curl https://example.com` fails. `cat ~/.zshrc` fails. The sandbox runs from a plain
   terminal on macOS. `~` in the rules and in `denyRead` means your real home folder, and `//` rules name
   absolute paths.
9. **Shell start files.** `HOME` is not moved, and Claude Code may copy your shell's aliases, functions and
   variables into the agent's shell. Check that the agent's commands see none of them. If they do, move `HOME`
   for Claude Code as the Codex adapter does, and deny the real home folder by its absolute path.
10. **The token in the agent's environment.** Claude Code needs it, so `env` in the agent's shell shows it.
    Check that the raw output and the transcript hold `[redacted]` in its place.
11. **The interrupt.** At the time limit, the interrupt ends the turn and Claude Code prints a `result` event,
    with its usage, within the 10 seconds.
12. **Exit statuses.** Record the status on success, at the turn limit (`error_max_turns`), on an API error and
    after the interrupt.
13. **No self-update.** The version is the same before and after a run.
14. **No prompt.** No trust or first-run prompt with the empty configuration folder in `-p` mode.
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
    tools and loads only the given settings, but may remove `Bash`, which the task needs. Try it once; if it
    keeps `Bash`, it could replace several of the settings above.

### Codex

1. **The sign-in through the link.** An attempt signs in with `CODEX_HOME` holding only the link to `auth.json`.
   After an attempt in which Codex refreshed its sign-in, the sign-in folder's `auth.json` is newer and the
   link was not replaced. If Codex replaces the link with a new file instead, the refreshed sign-in is lost with
   the temporary folder: the adapter must then move that file back to the sign-in folder, still without
   reading it.
2. **The version.** `codex --version` prints `0.143.0` in a form the adapter reads (it takes the first
   `x.y.z`).
3. **The `-c` values.** Codex takes `approval_policy=never`, `web_search=disabled` (a bare word, read as a
   string), `sandbox_workspace_write.network_access=false` and `cli_auth_credentials_store=file` without an
   error or a warning.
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
