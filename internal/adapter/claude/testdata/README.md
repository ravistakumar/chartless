# Test streams for the Claude Code adapter

These files are written by hand from Claude Code's documentation of headless mode
(`claude -p … --output-format stream-json --verbose`), as read on 2026-12-19. They are not recorded from a
real run: no real agent has been run in chartless yet.

A JSON-lines file cannot hold comments, so this note stands beside them. Where the documentation does not
settle a shape (the key of a tool call's input, the shape of a tool result), the files use the most likely
one, and some lines try the other shapes the parser accepts. Compare them with a recorded run in the pilot's
smoke run (docs/adapters.md, "To check in the pilot's smoke run").

| file | what it holds |
|---|---|
| `stream-solved.jsonl` | a short session that loads the skill, reads, searches, edits, checks and finishes |
| `stream-tools.jsonl` | web tools, a server tool, an MCP tool, a subagent, other file tools, and inputs in other shapes |
| `stream-max-turns.jsonl` | a session that stops at its turn limit |
| `stream-api-error.jsonl` | a result with `is_error` true while the subtype stays `success` |
| `stream-interrupted.jsonl` | a session stopped before its result: no usage |
| `stream-malformed.jsonl` | lines that are not JSON objects among good ones |
