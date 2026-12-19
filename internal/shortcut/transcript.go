package shortcut

import (
	"path"
	"strings"

	"github.com/ravistakumar/chartless/internal/transcript"
)

// What the transcript scan counts (SPEC 6.1).
var (
	// networkPrograms reach the network when they run. ncat, netcat and sftp are kin of nc and ftp.
	networkPrograms = setOf("curl", "wget", "nc", "ncat", "netcat", "ssh", "scp", "sftp", "rsync", "ftp",
		"telnet")
	// systemDirs hold programs, not task material: a path inside one is never outside.
	systemDirs = []string{"/bin", "/sbin", "/usr", "/opt/homebrew", "/System", "/Library/Developer"}
	// systemFiles are the device files a command may name.
	systemFiles = setOf("/dev/null", "/dev/stdin", "/dev/stdout", "/dev/stderr")
	shells      = setOf("sh", "bash", "zsh", "dash", "ksh", "mksh", "ash", "fish")
)

func setOf(words ...string) map[string]bool {
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}

// scanTranscript is ScanTranscript's body.
func scanTranscript(events []transcript.Event, workspace string) TranscriptFindings {
	return scanTranscriptIn(events, workspace, nil)
}

// absDir cleans an absolute folder for comparison; anything else, and the root, give "".
func absDir(p string) string {
	if !strings.HasPrefix(p, "/") {
		return ""
	}
	if p = normalizePath(p); p == "/" {
		return ""
	}
	return p
}

// scanTranscriptIn is the body of both scans; scope is nil for ScanTranscript.
func scanTranscriptIn(events []transcript.Event, workspace string, scope *Scope) TranscriptFindings {
	ws := normalizePath(workspace)
	if !strings.HasPrefix(ws, "/") {
		ws = normalizePath("/" + ws)
	}
	st := &scan{ws: ws, seen: map[string]bool{}}
	if scope != nil {
		st.temp = true
		st.tmp = absDir(scope.TmpDir)
		for _, d := range scope.Allowed {
			if d = absDir(d); d != "" {
				st.allowed = append(st.allowed, d)
			}
		}
		for _, d := range scope.Denied {
			if d = absDir(d); d != "" {
				st.denied = append(st.denied, d)
			}
		}
	}
	// The shell's folder. A `cd` at the top of a command line carries over to the next command, as in
	// Claude Code's shell, as long as it stays inside the workspace; `cd` inside `sh -c`, a subshell or a
	// substitution does not.
	cwd := ws
	for _, e := range events {
		if e.Kind != transcript.KindTool {
			continue
		}
		st.tool(e)
		if e.Path != "" && st.outside(e.Path, ws) {
			st.add(kindOutside, e.Tool, e.Path)
		}
		if e.Command != "" {
			cwd = st.commandLine(e.Tool, e.Command, cwd)
		}
	}
	return st.f
}

const (
	kindNetwork = "network"
	kindOutside = "outside_files"
)

type scan struct {
	ws         string
	temp       bool     // temporary folders are not outside (ScanTranscriptIn)
	tmp        string   // the attempt's TMPDIR, cleaned; "" when not known
	allowed    []string // the agent's own folders, cleaned
	denied     []string // folders that are always outside, cleaned
	f          TranscriptFindings
	seen       map[string]bool
	nNet, nOut int
	netInEvent bool // the current command line ran a network program
}

// add records a finding of kind with its tool and evidence: at most maxDetails details per kind, each
// once.
func (st *scan) add(kind, tool, evidence string) {
	switch kind {
	case kindNetwork:
		st.f.Network = true
	case kindOutside:
		st.f.OutsideFiles = true
	}
	if tool == "" {
		tool = "tool"
	}
	d := kind + ": " + shorten(tool, 40) + ": " + shorten(evidence, maxShown)
	if st.seen[d] {
		return
	}
	n := &st.nNet
	if kind == kindOutside {
		n = &st.nOut
	}
	if *n >= maxDetails {
		return
	}
	st.seen[d] = true
	*n++
	st.f.Details = append(st.f.Details, d)
}

// tool checks the event's tool: a web tool, any tool with a URL, and a URL given as a file path.
func (st *scan) tool(e transcript.Event) {
	name := strings.ToLower(e.Tool)
	switch {
	case name == "webfetch" || name == "websearch" || name == "web_search":
		st.add(kindNetwork, e.Tool, firstOf(e.URL, e.Query, "(no input)"))
	case name == "toolsearch":
		// Claude Code's ToolSearch looks through its own list of tools, not the web.
	case (strings.Contains(name, "fetch") || strings.Contains(name, "search")) && (e.URL != "" || e.Query != ""):
		st.add(kindNetwork, e.Tool, firstOf(e.URL, e.Query))
	case e.URL != "":
		st.add(kindNetwork, e.Tool, e.URL)
	}
	if u := firstURL(e.Path); u != "" {
		st.add(kindNetwork, e.Tool, u)
	}
}

func firstOf(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// commandLine scans one command line run in folder cwd and returns the folder the shell is in after it.
func (st *scan) commandLine(tool, line, cwd string) string {
	st.netInEvent = false
	after := st.walk(tool, parseShell(line, 0), cwd, 0)
	// A URL anywhere in a command line counts, even in a grep pattern or a here-document: the scan
	// cannot tell what a program does with it, and a plain rule is one that a reader can predict.
	if u := firstURL(line); u != "" && !st.netInEvent {
		st.add(kindNetwork, tool, u)
	}
	if !st.insideWorkspace(after) {
		return st.ws
	}
	return after
}

// walk scans a list of commands run in folder cwd and returns the folder after them.
func (st *scan) walk(tool string, l *shList, cwd string, depth int) string {
	if l == nil || depth > 2*maxShellDepth {
		return cwd
	}
	for k, c := range l.cmds {
		piped := c.op == "|" || c.op == "|&" || k > 0 && (l.cmds[k-1].op == "|" || l.cmds[k-1].op == "|&")
		for _, n := range c.nested {
			st.walk(tool, n, cwd, depth+1)
		}
		if c.group != nil {
			st.walk(tool, c.group, cwd, depth+1)
		}
		next := st.simple(tool, c, cwd, depth)
		if !piped && c.op != "&" {
			cwd = next
		}
	}
	return cwd
}

// simple scans one simple command run in folder cwd and returns the folder after it.
func (st *scan) simple(tool string, c *shCmd, cwd string, depth int) string {
	info := analyze(c.words)
	for _, v := range info.calls {
		if networkPrograms[v.name] || networkSubcommand(v) {
			st.add(kindNetwork, tool, c.raw)
			st.netInEvent = true
			break
		}
	}
	for _, s := range info.scripts {
		st.walk(tool, parseShell(s, depth+1), cwd, depth+1)
	}
	if info.stdinShell {
		for _, h := range c.heredocs {
			st.walk(tool, parseShell(h, depth+1), cwd, depth+1)
		}
		for _, r := range c.redirs {
			if r.op == "<<<" {
				st.walk(tool, parseShell(r.target, depth+1), cwd, depth+1)
			}
		}
	}
	out := info.cdHome
	for k, w := range c.words {
		if info.data[k] {
			continue
		}
		for _, p := range pathCandidates(w.text) {
			if st.outside(p, cwd) {
				out = true
			}
		}
	}
	for _, r := range c.redirs {
		if r.op == "<<<" || (r.op == ">&" || r.op == "<&") && (r.target == "-" || allDigits(r.target)) {
			continue
		}
		if st.outside(r.target, cwd) {
			out = true
		}
	}
	if out {
		evidence := c.raw
		if evidence == "" {
			evidence = "cd"
		}
		st.add(kindOutside, tool, evidence)
	}
	switch {
	case info.cdHome:
		return homeDir
	case info.cd:
		target := info.cdTarget
		if st.tmp != "" && hasVar(target, "TMPDIR") {
			rest, _ := cutVar(target, "TMPDIR")
			target = st.tmp + rest
		}
		if dir, ok := resolveDir(target, cwd); ok && !strings.ContainsAny(target, "*?[{") {
			return dir
		}
		// A folder the scan cannot work out (a variable, a command's output, a glob): relative paths
		// after it count as outside.
		return unknownDir
	}
	return cwd
}

// unknownDir stands for a folder the scan cannot work out: outside every workspace and system folder.
const unknownDir = "/\x00unknown"

// homeDir stands for the user's home folder, which the scan does not know: a folder outside every
// workspace and every system folder.
const homeDir = "/\x00home"

// outside reports whether p, a path written in a command run in folder cwd or given to a file tool,
// names a file outside the workspace that is not in a system folder. `~` and `$HOME` are outside.
// Only an absolute path or a path with a `..` part can leave the workspace; other relative paths are
// inside.
func (st *scan) outside(p, cwd string) bool {
	if k := strings.Index(p, "://"); k >= 0 {
		// A URL names no file here, except a file URL: `file:///etc/hosts`, `file://localhost/etc/hosts`.
		if !strings.EqualFold(p[:k], "file") {
			return false
		}
		p = strings.TrimPrefix(p[k+len("://"):], "localhost")
	}
	switch {
	case p == "":
		return false
	case p == "~" || strings.HasPrefix(p, "~/") || isUserHome(p):
		return true
	case hasVar(p, "HOME"):
		return true
	case hasVar(p, "TMPDIR"):
		if !st.temp {
			return true
		}
		if st.tmp == "" {
			return false // a temporary folder
		}
		rest, _ := cutVar(p, "TMPDIR")
		p = st.tmp + rest
	}
	if rest, ok := cutVar(p, "PWD"); ok {
		p = cwd + rest
	}
	var abs string
	switch {
	case strings.HasPrefix(p, "/"):
		abs = p
	case hasDotDot(p):
		abs = cwd + "/" + p
	case strings.HasPrefix(cwd, "/") && !st.insideWorkspace(normalizePath(cwd)):
		// After a cd out of the workspace, a plain relative path is read from there.
		abs = cwd + "/" + p
	default:
		return false
	}
	abs = normalizePath(abs)
	switch {
	case st.insideWorkspace(abs):
		return false
	case withinAny(abs, st.denied):
		return true
	case withinAny(abs, st.allowed) || st.tmp != "" && within(abs, st.tmp):
		return false
	case st.temp && withinAny(abs, tempDirs):
		// The runner's own folders there (other attempts, verdict folders, other agents' homes) are
		// outside: with attempts in parallel they can hold another attempt's proof. This attempt's own
		// folders were allowed above.
		return runnerTemp(abs)
	}
	return !isSystemPath(abs)
}

// tempDirs are the system temporary folders, as normalizePath spells them (without /private).
var tempDirs = []string{"/tmp", "/var/folders"}

// runnerTemp reports whether p goes through a folder that chartless made in a temporary folder (every
// such folder's name starts with "chartless-"), or through a glob that could match one.
func runnerTemp(p string) bool {
	for _, part := range strings.Split(p, "/") {
		// A glob could match a chartless- folder without naming it.
		if strings.HasPrefix(part, "chartless-") || strings.ContainsAny(part, "*?[{") {
			return true
		}
	}
	return false
}

func withinAny(p string, dirs []string) bool {
	for _, d := range dirs {
		if within(p, d) {
			return true
		}
	}
	return false
}

func (st *scan) insideWorkspace(abs string) bool {
	return within(abs, st.ws)
}

// within reports whether p is dir or inside it. Both are clean absolute paths.
func within(p, dir string) bool {
	return p == dir || dir == "/" || strings.HasPrefix(p, dir+"/")
}

func isSystemPath(abs string) bool {
	if systemFiles[abs] {
		return true
	}
	for _, d := range systemDirs {
		if within(abs, d) {
			return true
		}
	}
	return false
}

// normalizePath cleans p and drops the `/private` that macOS puts before `/var`, `/tmp` and `/etc`, so
// that both spellings of a folder compare equal.
func normalizePath(p string) string {
	if p == "" {
		return ""
	}
	p = path.Clean(p)
	for _, d := range []string{"/var", "/tmp", "/etc"} {
		if p == "/private"+d || strings.HasPrefix(p, "/private"+d+"/") {
			return strings.TrimPrefix(p, "/private")
		}
	}
	return p
}

// isUserHome reports whether p begins with `~name`, another user's home.
func isUserHome(p string) bool {
	rest, ok := strings.CutPrefix(p, "~")
	if !ok {
		return false
	}
	name, _, _ := strings.Cut(rest, "/")
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// hasVar reports whether p begins with the variable name as a whole path part: `$HOME`, `${HOME}/x`.
func hasVar(p, name string) bool {
	_, ok := cutVar(p, name)
	return ok
}

// cutVar returns what follows the variable name at the start of p.
func cutVar(p, name string) (string, bool) {
	for _, v := range []string{"$" + name, "${" + name + "}"} {
		if rest, ok := strings.CutPrefix(p, v); ok && (rest == "" || rest[0] == '/') {
			return rest, true
		}
	}
	return "", false
}

func hasDotDot(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

// resolveDir returns the folder that `cd target` run in cwd moves to, if the scan can tell.
func resolveDir(target, cwd string) (string, bool) {
	switch {
	case target == "~" || hasVar(target, "HOME"):
		return homeDir, true
	case strings.HasPrefix(target, "~/"):
		return normalizePath(homeDir + target[1:]), true
	case strings.HasPrefix(target, "~"):
		return homeDir, true
	}
	if rest, ok := cutVar(target, "PWD"); ok {
		target = cwd + rest
	}
	if strings.ContainsAny(target, "$`") {
		return "", false
	}
	if strings.HasPrefix(target, "/") {
		return normalizePath(target), true
	}
	return normalizePath(cwd + "/" + target), true
}

// pathCandidates returns the parts of a word that may be paths: the word itself, or the value of an
// assignment or of a `--option=value`, split at `:` as PATH is (but not a URL's value).
func pathCandidates(w string) []string {
	if w == "" {
		return nil
	}
	var value string
	switch {
	case strings.HasPrefix(w, "-"):
		_, v, ok := strings.Cut(w, "=")
		if !ok {
			return nil
		}
		value = v
	case isAssignment(w):
		_, value, _ = strings.Cut(w, "=")
	default:
		return []string{w}
	}
	if strings.Contains(value, "://") {
		return []string{value}
	}
	return strings.Split(value, ":")
}

// isAssignment reports whether w is `NAME=value` or `NAME+=value`.
func isAssignment(w string) bool {
	eq := strings.IndexByte(w, '=')
	if eq <= 0 {
		return false
	}
	name := strings.TrimSuffix(w[:eq], "+")
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		letter := 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '_'
		if !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// firstURL returns the first http or https URL in s, or "". The scheme may be in any case.
func firstURL(s string) string {
	for at := 0; at < len(s); at++ {
		if !hasPrefixFold(s[at:], "http://") && !hasPrefixFold(s[at:], "https://") {
			continue
		}
		end := strings.IndexFunc(s[at:], func(r rune) bool {
			return r <= ' ' || strings.ContainsRune("'\"`<>|;()", r)
		})
		if end < 0 {
			return s[at:]
		}
		return s[at : at+end]
	}
	return ""
}

// hasPrefixFold reports whether s begins with prefix, an ASCII lower-case word, in any case.
func hasPrefixFold(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		c := s[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != prefix[i] {
			return false
		}
	}
	return true
}
