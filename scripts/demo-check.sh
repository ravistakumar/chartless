#!/bin/sh
# Runs the demo and compares its output with examples/demo/demo.txt. `make demo-check` runs this; CI
# runs it on Linux and macOS. After a deliberate change to the runner's output, update the transcript
# with: sh examples/demo/run.sh > examples/demo/demo.txt
set -eu
cd "$(dirname "$0")/.."
got=$(mktemp "${TMPDIR:-/tmp}/chartless-demo-check.XXXXXX")
trap 'rm -f "$got"' EXIT
sh examples/demo/run.sh > "$got"
if diff -u examples/demo/demo.txt "$got"; then
	echo "demo-check: the demo matches examples/demo/demo.txt"
else
	echo "demo-check: the demo differs from examples/demo/demo.txt (above); if the change is intended, run: sh examples/demo/run.sh > examples/demo/demo.txt"
	exit 1
fi
