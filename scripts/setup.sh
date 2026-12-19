#!/bin/sh
# Sets up what chartless needs to check proofs: the Rust toolchain that builds AnTT, AnTT's sources at the
# commit that upstream.lock pins, the checker built from them, bin/chartless, and the prepared libraries.
# Run it from the repository's root (make setup does). Running it again is safe: each step whose result is
# already there for the pinned commit is skipped. Everything goes under work/ and bin/; only in CI does the
# runner's own rustup install the toolchain where it lives.
#
# Settings, all optional:
#   CHARTLESS_TOOLCHAIN_DIR  the folder of the project's own rustup and cargo (default work/toolchain)
#   CHARTLESS_UPSTREAM_URL   the repository to fetch AnTT from (default: the url in upstream.lock)
#   CARGO_TARGET_DIR         cargo's build folder (default work/target)
#   CI=true                  install the toolchain with the rustup on PATH
set -eu

# rustup-init, pinned by version and by the sha256 that static.rust-lang.org publishes beside each file.
RUSTUP_VERSION=1.29.4
UPSTREAM_PATHS="antt/crates antt/kernels antt/tools/agda2antt antt/lib antt/docs antt/third_party skills/antt"

ROOT=$(pwd)
if [ ! -f "$ROOT/upstream.lock" ] || [ ! -d "$ROOT/cmd/chartless" ]; then
	echo "setup: run this from the repository's root (make setup does): upstream.lock and cmd/chartless are not here" >&2
	exit 2
fi

step="reading upstream.lock"
finish() {
	status=$?
	if [ "$status" -ne 0 ]; then
		echo "setup: failed while $step (exit status $status); fix that and run make setup again" >&2
	fi
}
trap finish EXIT

mkdir -p "$ROOT/work"
LOG=$ROOT/work/setup.log
LAST=$ROOT/work/setup.last
: >"$LOG"

# run runs a command with its output added to work/setup.log; when it fails, the end of its output is shown.
run() {
	if "$@" >"$LAST" 2>&1; then
		cat "$LAST" >>"$LOG"
		return 0
	fi
	cat "$LAST" >>"$LOG"
	echo "setup: this failed: $*" >&2
	tail -n 20 "$LAST" >&2
	return 1
}

# lock prints the value of a key in upstream.lock.
lock() {
	v=$(sed -n "s/^[[:space:]]*$1[[:space:]][[:space:]]*\([^[:space:]#]*\)[[:space:]]*$/\1/p" "$ROOT/upstream.lock" | head -n 1)
	if [ -z "$v" ]; then
		echo "setup: fix upstream.lock: it has no \"$1 <value>\" line" >&2
		return 1
	fi
	printf '%s\n' "$v"
}

# need stops the script when a tool is not on PATH.
need() {
	if ! command -v "$1" >/dev/null 2>&1; then
		echo "setup: install $1 first ($2): it is not on PATH" >&2
		exit 3
	fi
}

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d ' ' -f 1
	else
		shasum -a 256 "$1" | cut -d ' ' -f 1
	fi
}

step="looking for git and go"
need git "to fetch AnTT's sources"
need go "Go 1.25 or later, to build chartless"

step="reading upstream.lock"
COMMIT=$(lock commit)
TOOLCHAIN=$(lock toolchain)
URL=${CHARTLESS_UPSTREAM_URL:-$(lock url)}
SHORT=$(printf '%s' "$COMMIT" | cut -c 1-7)

# (a) The toolchain.
step="installing the Rust toolchain $TOOLCHAIN"
if [ "${CI:-}" = "true" ]; then
	if ! command -v rustup >/dev/null 2>&1; then
		echo "setup: install rustup on the runner first: CI=true uses the rustup on PATH, and there is none" >&2
		exit 3
	fi
	if rustup toolchain list | grep -q "^$TOOLCHAIN"; then
		echo "setup: toolchain: $TOOLCHAIN is installed already (the runner's rustup)"
	else
		run rustup toolchain install "$TOOLCHAIN" --profile minimal
		echo "setup: toolchain: installed $TOOLCHAIN with the runner's rustup"
	fi
else
	TOOLCHAIN_DIR=${CHARTLESS_TOOLCHAIN_DIR:-$ROOT/work/toolchain}
	shown_dir=${CHARTLESS_TOOLCHAIN_DIR:-work/toolchain}
	RUSTUP_HOME=$TOOLCHAIN_DIR/rustup
	CARGO_HOME=$TOOLCHAIN_DIR/cargo
	PATH=$CARGO_HOME/bin:$PATH
	export RUSTUP_HOME CARGO_HOME PATH
	if [ -x "$CARGO_HOME/bin/rustup" ] && rustup toolchain list | grep -q "^$TOOLCHAIN"; then
		echo "setup: toolchain: $TOOLCHAIN is in $shown_dir already"
	else
		if [ ! -x "$CARGO_HOME/bin/rustup" ]; then
			case "$(uname -s)/$(uname -m)" in
			Darwin/arm64 | Darwin/aarch64)
				target=aarch64-apple-darwin
				want=217d1f3386b158fa54c14e234bf59b060abfb955d511e2603e94ace0467796f8
				;;
			Darwin/x86_64)
				target=x86_64-apple-darwin
				want=f97e49b1b02ec47930267463c8f1167971e1cef8b664ef98eabb891cdd420d40
				;;
			Linux/x86_64 | Linux/amd64)
				target=x86_64-unknown-linux-gnu
				want=dd881cd289f588cae10e098b675fe77e2dc66cba7246a2ef2381f33a0f363c13
				;;
			Linux/aarch64 | Linux/arm64)
				target=aarch64-unknown-linux-gnu
				want=62688ed6e38d7331725d3d7d6029811188350be85d74f07f6edf22929a8a9125
				;;
			*)
				echo "setup: install rustup yourself and run CI=true sh scripts/setup.sh to use it: no rustup-init is pinned for $(uname -s) $(uname -m)" >&2
				exit 3
				;;
			esac
			need curl "to download rustup-init"
			init=$TOOLCHAIN_DIR/rustup-init-$RUSTUP_VERSION
			mkdir -p "$TOOLCHAIN_DIR"
			run curl --proto '=https' --tlsv1.2 -fsSL -o "$init.part" \
				"https://static.rust-lang.org/rustup/archive/$RUSTUP_VERSION/$target/rustup-init"
			got=$(sha256 "$init.part")
			if [ "$got" != "$want" ]; then
				rm -f "$init.part"
				echo "setup: check your network or proxy: rustup-init $RUSTUP_VERSION for $target has sha256 $got, not the pinned $want" >&2
				exit 1
			fi
			mv "$init.part" "$init"
			chmod +x "$init"
			run "$init" -y --no-modify-path --profile minimal --default-toolchain none
		fi
		run rustup toolchain install "$TOOLCHAIN" --profile minimal
		echo "setup: toolchain: installed $TOOLCHAIN in $shown_dir (rustup $RUSTUP_VERSION)"
	fi
fi

# (b) The sources: a sparse partial clone at the pinned commit.
step="fetching AnTT's sources at $SHORT from $URL"
UP=$ROOT/work/upstream
want_paths=$(printf '%s\n' $UPSTREAM_PATHS | sort)
if [ -d "$UP/.git" ] &&
	[ "$(git -C "$UP" rev-parse HEAD 2>/dev/null || true)" = "$COMMIT" ] &&
	[ "$(git -C "$UP" sparse-checkout list 2>/dev/null | sort || true)" = "$want_paths" ]; then
	echo "setup: fetch: work/upstream is at $SHORT already"
else
	if [ ! -d "$UP/.git" ]; then
		if [ -e "$UP" ]; then
			echo "setup: move work/upstream away: it is there, but it is no git clone" >&2
			exit 1
		fi
		run git clone --filter=blob:none --sparse --no-checkout "$URL" "$UP"
	fi
	# shellcheck disable=SC2086 # the paths are separate words on purpose
	run git -C "$UP" sparse-checkout set --cone $UPSTREAM_PATHS
	if ! git -C "$UP" cat-file -e "$COMMIT^{commit}" 2>/dev/null; then
		run git -C "$UP" fetch --filter=blob:none origin "$COMMIT"
	fi
	run git -C "$UP" -c advice.detachedHead=false checkout --detach "$COMMIT"
	head=$(git -C "$UP" rev-parse HEAD)
	if [ "$head" != "$COMMIT" ]; then
		echo "setup: delete work/upstream and run make setup again: it is at $head, not at $COMMIT" >&2
		exit 1
	fi
	echo "setup: fetch: work/upstream is at $SHORT, from $URL"
fi

# (c) The checker, built offline from the locked dependencies; they are fetched only when missing.
step="building AnTT's checker"
TARGET_DIR=${CARGO_TARGET_DIR:-$ROOT/work/target}
STAMP=$ROOT/work/bin/antt.stamp
want_stamp="commit $COMMIT
toolchain $TOOLCHAIN"
if [ -x "$ROOT/work/bin/antt" ] && [ -f "$STAMP" ] && [ "$(cat "$STAMP")" = "$want_stamp" ]; then
	echo "setup: build: work/bin/antt is built for $SHORT already"
else
	export CARGO_TARGET_DIR="$TARGET_DIR" RUSTUP_TOOLCHAIN="$TOOLCHAIN"
	if ! (cd "$UP/antt" && cargo build --release --locked --offline -p antt) >"$LAST" 2>&1; then
		cat "$LAST" >>"$LOG"
		(cd "$UP/antt" && run cargo fetch --locked)
		(cd "$UP/antt" && run cargo build --release --locked --offline -p antt)
	else
		cat "$LAST" >>"$LOG"
	fi
	mkdir -p "$ROOT/work/bin"
	# Others may be running work/bin/antt: replace it whole, and only when it changed.
	if ! cmp -s "$TARGET_DIR/release/antt" "$ROOT/work/bin/antt"; then
		cp "$TARGET_DIR/release/antt" "$ROOT/work/bin/antt.part"
		mv "$ROOT/work/bin/antt.part" "$ROOT/work/bin/antt"
	fi
	printf '%s\n' "$want_stamp" >"$STAMP.part"
	mv "$STAMP.part" "$STAMP"
	echo "setup: build: work/bin/antt is built for $SHORT with $TOOLCHAIN"
fi

# (d) chartless itself, with the local Go toolchain only, its caches in work/ unless set.
step="building bin/chartless"
GOTOOLCHAIN=local
GOCACHE=${GOCACHE:-$ROOT/work/cache/go-build}
GOMODCACHE=${GOMODCACHE:-$ROOT/work/cache/go-mod}
export GOTOOLCHAIN GOCACHE GOMODCACHE
version=$(GIT_OPTIONAL_LOCKS=0 git -C "$ROOT" describe --always --dirty 2>/dev/null || echo dev)
run go build -trimpath -ldflags "-X main.version=$version" -o "$ROOT/bin/chartless" ./cmd/chartless
echo "setup: chartless: bin/chartless is built ($version)"

# (e) The libraries and documents the runs use.
step="preparing the libraries (bin/chartless prepare)"
run "$ROOT/bin/chartless" prepare
echo "setup: prepare: work/lib, work/docs and work/prepared.json are ready"

step="finishing"
rm -f "$LAST"
echo "setup: done"
