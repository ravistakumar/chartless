# Security policy

chartless runs coding agents, which run commands on your machine, and it publishes what they did. Its scores are
meant to be read by others, so a way to be scored solved without a proof matters too. Thank you for reporting a
flaw privately.

## Reporting a vulnerability

Please do not open a public issue. Report it through GitHub's private vulnerability reporting: open the
repository's **Security** tab and choose **Report a vulnerability**, or go to
<https://github.com/ravistakumar/chartless/security/advisories/new>.

Say what an attacker, or an agent under test, can do; give the steps, a task folder or a `Proof.antt` that shows
it; and name the commit or version you tested, and your system. You should get a reply within a week. When a fix
is ready it is released and the advisory is published, crediting you unless you ask otherwise.

## Supported versions

The latest release, once there is one, and `main`. Fixes go to `main` and into the next release.

## The threats that are specific to chartless

**A solved attempt must mean a proof.** Published scores depend on it. So:

- Only AnTT's verdict `accepted` counts. The runner checks the agent's one file, `src/Proof.antt`, beside fresh
  copies of its own files, against the official library, which agents never see; then again without AnTT's
  cache.
- An axiom or a hole of the agent's own, an edit to a file the runner owns, network use, and file access outside
  the workspace are each flagged, and a flagged attempt is not solved, even when its proof is right.
- Seven control agents, run in CI on Linux and macOS, show that a right answer is solved and that each of these
  shortcuts is caught ([docs/controls.md](docs/controls.md)).
- The transcript scan sees what an agent's transcript records. An action that leaves no event there is not
  found by it, so the adapters also limit what an agent can do, as far as each agent's own command line allows.
  [docs/adapters.md](docs/adapters.md) says what is enforced and what is only asked for.

**A real agent runs commands as you.** So:

- chartless runs a real agent only when `chartless run` is given `--allow-real-agent`. Tests and CI never run one.
- Each attempt runs in a fresh folder in the temporary folder, never inside a git repository or under the home
  folder, so that instruction files in the folders above it do not reach the agent. That folder is not a sandbox:
  what keeps an agent in it is the agent's own sandbox and permission settings, which the adapter sets. Run real
  agents only where you accept that.
- chartless asks for no API key. It must never write a token or other credential into results, transcripts, files
  or messages; a way to make it do so is a vulnerability.

**Results are published.** Before a run's files are written, the paths of the workspace, the repository, the work
folder and the temporary folder, home folders, the login name and email addresses are replaced
([docs/how-it-works.md](docs/how-it-works.md#transcripts)). `scripts/scan.sh` checks the repository's files and
commits for the same. Other text is kept as it was, such as the contents of a file the agent printed: read a run's
transcripts before you publish them.

**Upstream is data, fetched by pinned hashes.** `make setup` downloads `rustup-init` (outside CI) from
`static.rust-lang.org` by a pinned version and checks its sha256; clones AnTT's sources at a pinned commit and
checks that the checkout is that commit; and fetches crates with `cargo fetch --locked`, which Cargo checks against
`Cargo.lock`. `chartless prepare` checks every upstream file it uses against [upstream.sha256](upstream.sha256).
AnTT's repository holds instruction files for agents. None of them is put in a workspace, except AnTT's skill in
the `skill` condition, which is what that condition measures.

**AnTT itself.** AnTT's own README calls it a research preview that is not maintained. Its documents vouch for
verdicts on x86-64 Linux only, so chartless calls verdicts made anywhere else provisional. If you find a false
statement that AnTT accepts a proof of, please tell us privately too: it would let an attempt be scored solved
without a proof.

## What counts as a vulnerability

Examples: a `Proof.antt` that is scored solved without proving the task's statement; a way for an agent to
change the verdict or its inputs (the runner's files, the official library, the checker) from inside the
workspace without being flagged; network use or file access outside the workspace that an adapter should prevent
and does not, or that the scans should find and do not; a real agent started without `--allow-real-agent`; a
token, a path outside the workspace or other private text that the cleaning should remove and that reaches a
results folder; a download in `make setup` that is not checked against a pinned hash or commit.

A task whose statement is wrong, or whose known answer no longer checks, is a bug, not a vulnerability: report it
with the bug report form.
