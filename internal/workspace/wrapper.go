package workspace

import (
	"strconv"
	"strings"
)

// WrapperScript is .antt/bin/antt (SPEC 5.3): a POSIX sh script that runs the checker beside it with the
// same arguments, logs the call, and exits with the checker's status. The first argument is logged with
// its tabs and line ends turned into spaces, so that each call stays one line.
const WrapperScript = `#!/bin/sh
# Written by chartless. It runs the checker beside it, antt-real, with the same arguments. Then it
# appends one line to ../calls.log: unix seconds, exit status and first argument, separated by tabs.
# It exits with the checker's status, and never fails because the log cannot be written.
case $0 in
*/*) here=${0%/*} ;;
*) here=. ;;
esac
"$here/antt-real" "$@"
status=$?
first=$(printf '%s' "${1-}" | tr '\t\n\r' '   ')
{ printf '%s\t%s\t%s\n' "$(date +%s)" "$status" "$first" >>"$here/../calls.log"; } 2>/dev/null
exit "$status"
`

// Call is one line of the wrapper's log.
type Call struct {
	Unix  int64  // when it ended
	Exit  int    // the checker's exit status
	First string // the first argument
}

// checks are the first arguments that run a check: check and report. The checker takes no bare path as a
// check (`antt src` says "`src` is not a command"), so a call that starts with a path checks nothing.
var checks = map[string]bool{"check": true, "report": true}

// IsCheck reports whether a call ran a check: its first argument is check or report. Other commands
// (fmt, print, nf, type, info, tokens, lsp, help, …) count as calls, not checker runs.
func (c Call) IsCheck() bool { return checks[c.First] }

// ParseCalls reads the wrapper's log. A line it cannot read is left out.
func ParseCalls(data []byte) []Call {
	var out []Call
	for _, line := range strings.Split(string(data), "\n") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 2 {
			continue
		}
		unix, err1 := strconv.ParseInt(parts[0], 10, 64)
		exit, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil {
			continue
		}
		c := Call{Unix: unix, Exit: exit}
		if len(parts) == 3 {
			c.First = parts[2]
		}
		out = append(out, c)
	}
	return out
}
