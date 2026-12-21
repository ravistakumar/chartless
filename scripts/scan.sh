#!/bin/sh
# Look for private details, and for what the maintainer's rules forbid in commits, before anything is
# published. `make scan` runs this, and `make check` runs `make scan`.
#
# It reads every file that git tracks, and every new file that git does not ignore (binary files are
# skipped; every file name is read too), and every commit: its author and committer, its message and
# the lines its patch adds. It finds:
#
#   - a macOS home folder path: a slash, the name of the folder that holds the home folders, a slash;
#   - the login name (id -un) as a word, unless it is shorter than 4 characters, and never in CI,
#     where the login name is the runner's;
#   - the home folder ($HOME), unless the first rule already covers it;
#   - any email address. Only the lines that past commits added to this file may hold the maintainer's:
#     it stood here once;
#   - a Claude Code sandbox temporary folder (tmp/, "claude-", a number), whose number is the user id of
#     whoever ran it;
#   - in commit messages only, a co-author trailer or a "generated with" line;
#   - a commit whose author or committer is not the author of the first commit. The maintainer's
#     name and address are read from that commit, so no file holds them.
# The last two are the maintainer's checks before publishing, so they are skipped in CI: once the
# project is public, merges by others (Dependabot, the web interface) would fail them for good.
#
# It prints one line per finding, "FILE:LINE: what to do", or "commit SHA ...: what to do", and never
# the private text itself. Exit status 0 and a last line "scan: clean" when it finds nothing; 1 and
# "scan: N finding(s)" when it finds something; 2 when it cannot run. The patterns are put together
# at run time, so this file does not hold them and passes its own scan.
#
#   sh scripts/scan.sh                     the files, and every commit of every ref (git log --all)
#   SCAN_COMMITS=head sh scripts/scan.sh   the files, and the commits that HEAD reaches
#   SCAN_COMMITS=none sh scripts/scan.sh   the files only
set -eu

root=$(cd "$(dirname "$0")/.." && pwd -P)
cd "$root"

fail() {
	echo "scan: $*"
	exit 2
}

command -v git >/dev/null 2>&1 || fail "install git and run this again: git was not found"
git rev-parse --is-inside-work-tree >/dev/null 2>&1 ||
	fail "run this in a git clone of chartless: $root is not a git work tree"

case ${SCAN_COMMITS:-all} in
all) revs=--all ;;
head) revs=HEAD ;;
none) revs= ;;
*) fail "set SCAN_COMMITS to all, head or none, or leave it unset: it is \"$SCAN_COMMITS\"" ;;
esac

# The patterns, from pieces.
# The maintainer is whoever wrote the first commit. Empty when there is no commit yet.
owner=
owner_email=
first=$(git rev-list --max-parents=0 HEAD 2>/dev/null | tail -n 1)
if [ -n "$first" ]; then
	owner=$(git -c log.showSignature=false log -1 --no-use-mailmap --format='%an <%ae>' "$first")
	owner_email=$(git -c log.showSignature=false log -1 --no-use-mailmap --format='%ae' "$first" |
		LC_ALL=C tr 'A-Z' 'a-z')
fi
macos_homes='/'"Users"'/'
coauthor='co-auth''ored-by'
generated='genera''ted with'
sandbox_re='tmp/clau''de-[0-9][0-9]*'
email_re='[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+([.][A-Za-z0-9-]+)*[.][A-Za-z][A-Za-z]+'

login=
if [ "${CI:-}" = true ]; then
	echo "scan: not looking for the login name: CI is true, and a CI runner's login name is not the maintainer's"
else
	login=$(id -un 2>/dev/null || true)
	if [ -z "$login" ]; then
		echo "scan: not looking for the login name: id -un printed nothing"
	elif [ "${#login}" -lt 4 ]; then
		echo "scan: not looking for the login name: it is shorter than 4 characters"
		login=
	fi
fi

homedir=${HOME:-}
homedir=${homedir%/}
case $homedir in
"" | "$macos_homes"*) homedir= ;;
esac

tmp=$(mktemp -d "${TMPDIR:-/tmp}/chartless-scan.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
trap 'exit 2' INT TERM
: >"$tmp/findings"

# The rules, in awk (POSIX awk, run with LC_ALL=C). mode is "names" (a list of paths), "files" (the
# files themselves) or "log" (the output of the git log command below). Nothing in the patterns
# needs a backslash, since awk reads -v values as strings with escapes.
prog='
function found(loc, what) {
	print loc ": " what
}
function wordchar(c) {
	return c != "" && index("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_", c) > 0
}
function content(loc, text, allow,    low, at, i, before, after, rest, e) {
	if (match(text, sandbox_re))
		found(loc, "remove the sandbox temporary folder: write a neutral path")
	if (index(text, homes) > 0)
		found(loc, "remove the macOS home folder path: write ~, or build the path at run time")
	if (homedir != "" && index(text, homedir) > 0)
		found(loc, "remove the home folder path: write ~")
	if (login != "") {
		low = tolower(text)
		at = 0
		while ((i = index(substr(low, at + 1), login)) > 0) {
			at += i
			before = at > 1 ? substr(low, at - 1, 1) : ""
			after = substr(low, at + length(login), 1)
			if (!wordchar(before) && !wordchar(after)) {
				found(loc, "remove the login name")
				break
			}
		}
	}
	rest = text
	while (match(rest, email_re)) {
		e = tolower(substr(rest, RSTART, RLENGTH))
		if (allow == "" || e != allow) {
			found(loc, "remove the email address: no file or commit message holds one")
			break
		}
		rest = substr(rest, RSTART + RLENGTH)
	}
}
function identity(role, id) {
	if (ci == "true")
		return
	if (owner != "" && id != owner)
		found("commit " sha, "commit as the author of the first commit: the " role " is someone else")
}
function hunk_start(    s) {
	s = $0
	sub(/^@@ -[0-9,]+ [+]/, "", s)
	sub(/[^0-9].*$/, "", s)
	line = s + 0
	hunk = 1
}
BEGIN {
	login = tolower(login)
	mark = sprintf("%c", 1)
	coauthor_re = "^[ ]*" coauthor "[ ]*:"
	generated_re = "^[^a-z0-9]*" generated
}
mode == "names" {
	content($0 " (file name)", $0, "")
	next
}
mode == "files" {
	f = $0
	ln = 0
	while ((r = (getline text < f)) > 0) {
		ln++
		content(f ":" ln, text, "")
	}
	close(f)
	if (r < 0) {
		print "scan: cannot read " f > "/dev/stderr"
		unread = 1
	}
	next
}
substr($0, 1, 1) == mark {
	tag = substr($0, 2)
	if (substr(tag, 1, 7) == "commit ") {
		sha = substr(tag, 8, 12)
		state = ""
	} else if (substr(tag, 1, 7) == "author ") {
		identity("author", substr(tag, 8))
	} else if (substr(tag, 1, 10) == "committer ") {
		identity("committer", substr(tag, 11))
	} else if (tag == "message") {
		state = "message"
		n = 0
	} else if (tag == "patch") {
		state = "patch"
		path = ""
		hunk = 0
	}
	next
}
state == "message" {
	n++
	loc = "commit " sha " message:" n
	low = tolower($0)
	if (ci != "true" && low ~ coauthor_re)
		found(loc, "drop the co-author trailer")
	if (ci != "true" && low ~ generated_re)
		found(loc, "drop the line that says what generated the commit")
	content(loc, $0, "")
	next
}
state == "patch" {
	if (substr($0, 1, 11) == "diff --git ") {
		path = ""
		hunk = 0
	} else if (!hunk) {
		if (substr($0, 1, 4) == "+++ ") {
			path = substr($0, 5)
			sub(/^b\//, "", path)
		} else if (substr($0, 1, 3) == "@@ ") {
			hunk_start()
		}
	} else {
		c = substr($0, 1, 1)
		if (c == "+") {
			content("commit " sha " " path ":" line, substr($0, 2), path == "scripts/scan.sh" ? owner_email : "")
			line++
		} else if (c == " ") {
			line++
		} else if (c == "@") {
			hunk_start()
		} else if (c != "-" && c != "\\") {
			hunk = 0
		}
	}
	next
}
END {
	if (unread)
		exit 3
}
'

rules() {
	mode=$1
	shift
	LC_ALL=C awk -v mode="$mode" -v homes="$macos_homes" -v homedir="$homedir" -v login="$login" \
		-v owner="$owner" -v owner_email="$owner_email" -v email_re="$email_re" -v sandbox_re="$sandbox_re" \
		-v coauthor="$coauthor" -v generated="$generated" -v ci="${CI:-}" "$prog" "$@"
}

# File names: everything tracked, and new files that are not ignored.
git -c core.quotepath=off ls-files -co --exclude-standard >"$tmp/names" ||
	fail "run this in a git clone of chartless: git ls-files failed"
rules names "$tmp/names" >>"$tmp/findings" || fail "check that awk works: the scan of the file names failed"

# File contents: the same files, but for binary and empty ones, which git grep -I leaves out.
st=0
git -c core.quotepath=off grep --untracked -I -l -e '' >"$tmp/text" || st=$?
[ "$st" -le 1 ] || fail "run this in a git clone of chartless: git grep failed"
nfiles=$(wc -l <"$tmp/text" | tr -d ' ')
rules files "$tmp/text" >>"$tmp/findings" ||
	fail "make every file that git lists readable, then run this again: the scan of the files failed"

# Commits: author, committer, message, and the lines each patch adds. Every line that any commit
# holds was added by some commit, so the added lines are enough. Merges show what they changed
# against their first parent.
ncommits=0
if [ -z "$revs" ]; then
	echo "scan: not reading commits: SCAN_COMMITS is none"
elif ! git rev-parse --verify -q HEAD >/dev/null; then
	echo "scan: not reading commits: there are none yet"
else
	if [ "$(git rev-parse --is-shallow-repository)" = true ]; then
		echo "scan: this clone is shallow, so only the commits it holds are read"
	fi
	LC_ALL=C git -c core.quotepath=off -c log.showSignature=false log $revs --no-use-mailmap --no-color \
		--no-ext-diff --no-textconv --diff-merges=first-parent --src-prefix=a/ --dst-prefix=b/ -p \
		--format='%x01commit %H%n%x01author %an <%ae>%n%x01committer %cn <%ce>%n%x01message%n%B%n%x01patch' \
		>"$tmp/log" || fail "use git 2.31 or later and run this again: git log failed"
	ncommits=$(LC_ALL=C grep -c "^$(printf '\001')commit " "$tmp/log" || true)
	rules log "$tmp/log" >>"$tmp/findings" || fail "check that awk works: the scan of the commits failed"
fi

cat "$tmp/findings"
n=$(wc -l <"$tmp/findings" | tr -d ' ')
echo "scan: read $nfiles file(s) and $ncommits commit(s)"
if [ "$n" -gt 0 ]; then
	echo "scan: $n finding(s)"
	exit 1
fi
echo "scan: clean"
