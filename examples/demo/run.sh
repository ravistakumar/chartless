#!/bin/sh
# The demo: four control agents on one task, in the skill condition. Control agents call no model, so
# the demo needs only `make setup`. The output is put in a stable form (run ids, folders and the
# platform name are replaced) so that scripts/demo-check.sh can compare it with demo.txt.
set -eu
cd "$(dirname "$0")/../.."
out=$(mktemp -d "${TMPDIR:-/tmp}/chartless-demo.XXXXXX")
out=$(cd "$out" && pwd) # one canonical spelling: $TMPDIR may end in a slash
trap 'rm -rf "$out"' EXIT
for agent in oracle axiom statement snoop; do
	echo "\$ chartless run --agent $agent --condition skill --tasks list-length-append"
	status=0
	bin/chartless run --agent "$agent" --condition skill --tasks list-length-append --out "$out/$agent" 2>&1 || status=$?
	echo "[exit $status]"
	echo
done | sed -e "s|$out|<out>|g" \
	-e 's|run [0-9-]*-\([a-z]*\)-[a-z]*-[0-9a-f]*:|run <date>-\1-<os>-<id>:|'
