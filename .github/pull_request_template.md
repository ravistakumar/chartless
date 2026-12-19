## What and why

<!-- What this changes and the problem it solves. Link the issue if there is one. -->

## How it was checked

<!-- For a task: the system you ran make tasks-check and make controls on, and the near misses you tried
     (an answer that should fail, a library lemma that would give the answer away).
     For code: the test that fails without this change. -->

## Checklist

- [ ] `make check` passes. Its last line: <!-- paste it -->
- [ ] For a task: `make lint-tasks`, then `make prepare` and `make tasks-check`, pass. System: <!-- macOS or Linux -->
- [ ] For a task, or a change to the workspace, the verdict, the library or the control agents: `make controls` says `controls: all as expected`.
- [ ] For a task: its answer is not in the library an agent sees, nor in the skill or the documents.
- [ ] For a change to the verdict, the scans or the scores: an issue agreed on it first, and `CHANGELOG.md` says what it changes.
- [ ] No test or CI step runs a real agent.
- [ ] No new module: standard library only, and no `go.sum`.
- [ ] Docs and `CHANGELOG.md` say what changed.
- [ ] A person has read and run everything here. Commits have subjects like `area: lower-case sentence`.
