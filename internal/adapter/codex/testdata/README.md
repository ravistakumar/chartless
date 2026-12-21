# Test streams for the Codex adapter

These files are written by hand from the Codex CLI's documentation of `codex exec --json` (version 0.143.0),
as read on 2026-12-19. They are not recorded from a real run: no real agent has been run in chartless yet.

A JSON-lines file cannot hold comments, so this note stands beside them. The documentation names the
events and describes the items, but it does not settle every field (the item type names other than
`web_search`, the command's exit code and output, the kinds of file change, whether cached and reasoning
tokens are parts of the input and output counts). The files use the most likely shapes, and some lines try
the other shapes the parser accepts. Compare them with a recorded run in the pilot's smoke run
(docs/adapters.md, "To check in the pilot's smoke run").

| file | what it holds |
|---|---|
| `exec-solved.jsonl` | a turn that reads the task, edits the proof, checks it twice and finishes |
| `exec-tools.jsonl` | a web search, an MCP call, shell commands in other shapes, file changes of each kind, an unknown item type, an error item |
| `exec-two-turns.jsonl` | two turns: their usage is summed |
| `exec-failed.jsonl` | an error event and a failed turn |
| `exec-malformed.jsonl` | lines that are not JSON objects among good ones |
