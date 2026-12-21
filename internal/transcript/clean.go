package transcript

import (
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// CleanConfig names the private places and names to replace (SPEC 8.2). Empty fields are skipped.
type CleanConfig struct {
	Workspace string // the attempt's folder, replaced with $TASK
	Repo      string // the repository, replaced with $REPO
	Work      string // the work folder, replaced with $WORK
	TmpDir    string // $TMPDIR, replaced with $TMP
	Home      string // the user's home, replaced with ~
	User      string // the login name, replaced with $USER
	// Secrets are values replaced with Redacted wherever they stand, such as a real agent's sign-in
	// token. A value shorter than minSecret bytes is skipped: replacing it would damage ordinary text.
	Secrets []string
}

// Redacted stands in for a secret value in cleaned text.
const Redacted = "[redacted]"

// minSecret is the length of the shortest value that is replaced as a secret.
const minSecret = 8

// SecretPiece is the length of the shortest start or end of a secret that is replaced when the rest of
// the secret is missing. Text is sometimes cut before it reaches the cleaner: a long name in a shortcut's
// details, the end of an agent's error output, a checker's note. A cut through a secret leaves its start or
// its end, and the whole value is then nowhere to be found.
const SecretPiece = 20

// Cleaner replaces private details in text. It is safe for use by several goroutines at once.
//
// It replaces, in this order:
//   - the configured secret values, wherever they stand, with Redacted, the longest first; and of a
//     secret at least two SecretPiece long, also its start or its end alone, when SecretPiece bytes or
//     more of it are there;
//   - the configured folders, at the start of a path and ending at a path's end (so `/tmp/ws` is not
//     found in `/tmp/ws-other`), the longest first, so that a workspace inside $TMPDIR becomes $TASK;
//     each as written, without a trailing slash, with or without the `/private` that macOS puts before
//     `/var`, `/tmp` and `/etc`, and JSON-escaped (`\/`);
//   - any macOS per-user temporary folder (`/var/folders/XX/NAME` and its `T`) and `/tmp`, with $TMP;
//   - any other home folder, `/home/NAME` and the macOS Users folder and a name, with `~` (the Users
//     folder alone becomes `~/..`);
//   - every email address, with `<email>`;
//   - the login name as a word, with $USER.
type Cleaner struct {
	cfg     CleanConfig
	paths   []replacement // the configured folders in every spelling, longest first
	secrets []string      // the configured secret values that are long enough, longest first
}

type replacement struct {
	old, new string
}

// NewCleaner returns a Cleaner for cfg.
func NewCleaner(cfg CleanConfig) *Cleaner {
	c := &Cleaner{cfg: cfg}
	for _, f := range []replacement{
		{cfg.Workspace, "$TASK"}, {cfg.Repo, "$REPO"}, {cfg.Work, "$WORK"}, {cfg.TmpDir, "$TMP"}, {cfg.Home, "~"},
	} {
		for _, s := range spellings(f.old) {
			c.paths = append(c.paths, replacement{s, f.new})
		}
	}
	sort.SliceStable(c.paths, func(i, j int) bool { return len(c.paths[i].old) > len(c.paths[j].old) })
	for _, s := range cfg.Secrets {
		if len(s) >= minSecret {
			c.secrets = append(c.secrets, s)
		}
	}
	sort.SliceStable(c.secrets, func(i, j int) bool { return len(c.secrets[i]) > len(c.secrets[j]) })
	return c
}

// spellings returns the ways a configured folder may be written: clean, with or without `/private`,
// and JSON-escaped. A relative path, and the root, are skipped: replacing them would mangle text.
func spellings(p string) []string {
	if !strings.HasPrefix(p, "/") {
		return nil
	}
	p = path.Clean(p)
	if p == "/" {
		return nil
	}
	forms := []string{p}
	for _, d := range []string{"/var", "/tmp", "/etc"} {
		switch {
		case p == "/private"+d || strings.HasPrefix(p, "/private"+d+"/"):
			forms = append(forms, strings.TrimPrefix(p, "/private"))
		case p == d || strings.HasPrefix(p, d+"/"):
			forms = append(forms, "/private"+p)
		}
	}
	n := len(forms)
	for _, f := range forms[:n] {
		forms = append(forms, strings.ReplaceAll(f, "/", `\/`))
	}
	return forms
}

// String cleans one string.
func (c *Cleaner) String(s string) string {
	var paths []replacement
	var user string
	if c != nil {
		paths, user = c.paths, c.cfg.User
		// First, so that a secret that holds a path or a name goes whole.
		for _, secret := range c.secrets {
			s = redactSecret(s, secret)
		}
	}
	if len(paths) > 0 {
		s = rewrite(s, func(s string, i int) (int, string, bool) {
			if !pathStart(s, i) {
				return 0, "", false
			}
			for _, r := range paths {
				if strings.HasPrefix(s[i:], r.old) && pathEnd(s, i+len(r.old)) {
					return i + len(r.old), r.new, true
				}
			}
			return 0, "", false
		})
	}
	s = rewrite(s, matchTemp)
	s = rewrite(s, matchHome)
	if strings.IndexByte(s, '@') >= 0 {
		s = emailPattern.ReplaceAllLiteralString(s, "<email>")
	}
	if user != "" {
		s = replaceWord(s, user, "$USER")
	}
	return s
}

// redactSecret replaces secret in s with Redacted: the whole value wherever it stands, and for a secret
// at least two SecretPiece long also what a cut leaves of it, which is its start or its end.
func redactSecret(s, secret string) string {
	s = strings.ReplaceAll(s, secret, Redacted)
	if len(secret) < 2*SecretPiece {
		return s
	}
	return redactEnds(redactStarts(s, secret), secret)
}

// redactStarts replaces every run of bytes in s that is the start of secret and SecretPiece bytes or more
// long.
func redactStarts(s, secret string) string {
	head := secret[:SecretPiece]
	if !strings.Contains(s, head) {
		return s
	}
	var b strings.Builder
	for {
		i := strings.Index(s, head)
		if i < 0 {
			break
		}
		n := SecretPiece
		for i+n < len(s) && n < len(secret) && s[i+n] == secret[n] {
			n++
		}
		b.WriteString(s[:i])
		b.WriteString(Redacted)
		s = s[i+n:]
	}
	b.WriteString(s)
	return b.String()
}

// redactEnds replaces every run of bytes in s that is the end of secret and SecretPiece bytes or more long.
func redactEnds(s, secret string) string {
	tail := secret[len(secret)-SecretPiece:]
	if !strings.Contains(s, tail) {
		return s
	}
	var b strings.Builder
	for {
		i := strings.Index(s, tail)
		if i < 0 {
			break
		}
		from := i
		for k := len(secret) - SecretPiece - 1; from > 0 && k >= 0 && s[from-1] == secret[k]; k-- {
			from--
		}
		b.WriteString(s[:from])
		b.WriteString(Redacted)
		s = s[i+SecretPiece:]
	}
	b.WriteString(s)
	return b.String()
}

// Bytes cleans a byte slice, such as an agent's raw JSON-lines output.
func (c *Cleaner) Bytes(b []byte) []byte {
	if b == nil {
		return nil
	}
	return []byte(c.String(string(b)))
}

// Events cleans every text field of every event and returns the cleaned copies. The events given are
// not changed. Text stays within MaxText bytes.
func (c *Cleaner) Events(events []Event) []Event {
	if events == nil {
		return nil
	}
	out := make([]Event, len(events))
	for i, e := range events {
		e.Kind = c.String(e.Kind)
		e.Tool = c.String(e.Tool)
		e.Command = c.String(e.Command)
		e.Path = c.String(e.Path)
		e.URL = c.String(e.URL)
		e.Query = c.String(e.Query)
		e.Text = cutText(c.String(e.Text), MaxText)
		if e.Exit != nil {
			exit := *e.Exit
			e.Exit = &exit
		}
		out[i] = e
	}
	return out
}

// cutText cuts s to at most n bytes at a character boundary.
func cutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// emailPattern matches an email address. Its local part neither begins nor ends with a dot, so that
// AnTT names that put a dot right before an at sign (a module name, then a name) stay as they are.
var emailPattern = regexp.MustCompile(
	`[A-Za-z0-9_%+-](?:[A-Za-z0-9._%+-]*[A-Za-z0-9_%+-])?\x40[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`)

// rewrite calls match at each `/` and `\` of s, and replaces what it matches. A match returns the end
// of the text it replaces and the replacement.
func rewrite(s string, match func(s string, i int) (end int, repl string, ok bool)) string {
	var b strings.Builder
	last, changed := 0, false
	for i := 0; i < len(s); i++ {
		if s[i] != '/' && s[i] != '\\' {
			continue
		}
		end, repl, ok := match(s, i)
		if !ok || end <= i {
			continue
		}
		b.WriteString(s[last:i])
		b.WriteString(repl)
		last, changed = end, true
		i = end - 1
	}
	if !changed {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// sepAt returns the path separator that stands at byte i: `/`, or `\/` in JSON-escaped text.
func sepAt(s string, i int) (string, bool) {
	switch {
	case s[i] == '/':
		return "/", true
	case strings.HasPrefix(s[i:], `\/`):
		return `\/`, true
	}
	return "", false
}

// matchTemp matches a macOS per-user temporary folder, `/var/folders/XX/NAME` with its `T` if it
// follows, or `/tmp`; either with `/private` before it.
func matchTemp(s string, i int) (int, string, bool) {
	sep, ok := sepAt(s, i)
	if !ok || !pathStart(s, i) {
		return 0, "", false
	}
	j := i
	if strings.HasPrefix(s[j:], sep+"private"+sep) {
		j += len(sep + "private")
	}
	if pre := sep + "var" + sep + "folders" + sep; strings.HasPrefix(s[j:], pre) {
		k := j + len(pre)
		a := pathRun(s, k)
		if a == k {
			return 0, "", false
		}
		end := a
		if strings.HasPrefix(s[a:], sep) {
			if b := pathRun(s, a+len(sep)); b > a+len(sep) {
				end = b
				if t := end + len(sep) + 1; strings.HasPrefix(s[end:], sep+"T") && pathEnd(s, t) {
					end = t
				}
			}
		}
		return end, "$TMP", true
	}
	if pre := sep + "tmp"; strings.HasPrefix(s[j:], pre) && pathEnd(s, j+len(pre)) {
		return j + len(pre), "$TMP", true
	}
	return 0, "", false
}

// matchHome matches a home folder: the macOS Users folder and a name, anywhere (also inside a longer
// path such as the data volume's), or `/home/NAME` at the start of a path. The Users folder with no
// name becomes `~/..`, so that no text keeps it.
func matchHome(s string, i int) (int, string, bool) {
	sep, ok := sepAt(s, i)
	if !ok {
		return 0, "", false
	}
	for _, dir := range []string{"Users", "home"} {
		pre := sep + dir + sep
		if !strings.HasPrefix(s[i:], pre) || dir == "home" && !pathStart(s, i) {
			continue
		}
		k := i + len(pre)
		if end := pathRun(s, k); end > k {
			return end, "~", true
		}
		return i + len(sep+dir), "~" + sep + "..", true
	}
	return 0, "", false
}

// pathRun returns the end of the run of path bytes that starts at k, without a trailing dot that ends
// a sentence.
func pathRun(s string, k int) int {
	end := k
	for end < len(s) && isPathByte(s[end]) {
		end++
	}
	for end > k && s[end-1] == '.' {
		end--
	}
	return end
}

// isPathByte reports whether b may stand inside a file name as the scan sees one: letters, digits,
// `_ - . ~ +`, and any byte of a non-ASCII character.
func isPathByte(b byte) bool {
	return b >= utf8.RuneSelf || 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' || '0' <= b && b <= '9' ||
		b == '_' || b == '-' || b == '.' || b == '~' || b == '+'
}

// pathStart reports whether a path may begin at byte i: nothing that belongs to a name stands before it.
func pathStart(s string, i int) bool {
	return i == 0 || !isPathByte(s[i-1])
}

// pathEnd reports whether a path may end at byte j: the text ends, or a separator or other non-name
// byte follows, or a dot that ends a sentence.
func pathEnd(s string, j int) bool {
	if j >= len(s) || !isPathByte(s[j]) {
		return true
	}
	return s[j] == '.' && (j+1 >= len(s) || !isPathByte(s[j+1]))
}

// replaceWord replaces each whole-word w in s with repl. A word's neighbours are not ASCII letters,
// digits or `_`.
func replaceWord(s, w, repl string) string {
	var b strings.Builder
	last := 0
	for i := 0; i <= len(s)-len(w); {
		k := strings.Index(s[i:], w)
		if k < 0 {
			break
		}
		k += i
		end := k + len(w)
		if (k == 0 || !isWordByte(s[k-1])) && (end == len(s) || !isWordByte(s[end])) {
			b.WriteString(s[last:k])
			b.WriteString(repl)
			last, i = end, end
			continue
		}
		i = k + 1
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

func isWordByte(b byte) bool {
	return 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' || '0' <= b && b <= '9' || b == '_'
}
