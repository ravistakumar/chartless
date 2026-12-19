package shortcut

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxDetails is the most detail lines a scan keeps for each kind of finding.
const maxDetails = 5

// maxShown is the most bytes of a name, a path or a command that a detail line shows.
const maxShown = 160

// scanProof is ScanProof's body. It reads the text the way AnTT's lexer does, as far as the scan
// needs: comments, quoted texts and byte literals are passed over, and the rest is cut into words.
// The rules follow AnTT's lexer (crates/antt-elab/src/token.rs at the pinned upstream commit).
func scanProof(src string) ProofFindings {
	var f ProofFindings
	toks := lexWords(maskComments(src))
	axioms, holes := 0, 0
	for k, t := range toks {
		switch {
		case t.text == "axiom":
			f.Axiom = true
			if axioms < maxDetails {
				d := fmt.Sprintf("line %d: axiom", t.line)
				if name := axiomName(toks, k); name != "" {
					d += " " + shorten(name, 80)
				}
				f.Details = append(f.Details, d)
			}
			axioms++
		case t.text == "{!" || isHole(t.text):
			f.Hole = true
			if holes < maxDetails {
				f.Details = append(f.Details, fmt.Sprintf("line %d: hole %s", t.line, shorten(t.text, 40)))
			}
			holes++
		}
	}
	return f
}

// isHole reports whether a word is a hole: `?` alone, or `?name`. AnTT reads `?12` (a question mark and
// digits, as it prints an open blank) as `_`, and `?ℓ3` where a level is read: neither is a hole there,
// and AnTT never prints `?ℓ3` where a term stands, so neither counts. A `?` inside a name, as in
// `get_elem?`, is a letter of the name.
func isHole(w string) bool {
	rest, ok := strings.CutPrefix(w, "?")
	if !ok {
		return false
	}
	if rest == "" {
		return true
	}
	if allDigits(rest) {
		return false
	}
	if level, ok := strings.CutPrefix(rest, "ℓ"); ok && allDigits(level) {
		return false
	}
	return true
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// axiomName is the name declared by the `axiom` mark at toks[k]: the next word on its line, past `pub`.
func axiomName(toks []token, k int) string {
	for j := k + 1; j < len(toks) && toks[j].line == toks[k].line; j++ {
		if toks[j].text == "pub" {
			continue
		}
		if toks[j].text == "{!" {
			return ""
		}
		return toks[j].text
	}
	return ""
}

// token is one word of the code, or `{!`, with the line it stands on.
type token struct {
	text string
	line int
}

// lexWords cuts code that has its comments and texts masked into words: runs of name characters,
// escapes `«…»` and dots that join two runs (`L.get_elem?`). It also yields each `{!`, the opener of a
// probe, which is a hole. Everything else (spaces, brackets, `;`, `,`, `@`) only separates words.
func lexWords(code string) []token {
	var toks []token
	line := 1
	for i := 0; i < len(code); {
		c := code[i]
		if c == '\n' {
			line++
			i++
			continue
		}
		// `{!` opens a probe, but right after a dot the brace opens a group: `use M.{!}` brings `!`.
		if c == '{' && i+1 < len(code) && code[i+1] == '!' && (i == 0 || code[i-1] != '.') {
			toks = append(toks, token{"{!", line})
			i += 2
			continue
		}
		r, size := utf8.DecodeRuneInString(code[i:])
		if isNameChar(r) || r == '«' {
			end := scanName(code, i)
			toks = append(toks, token{code[i:end], line})
			i = end
			continue
		}
		i += size
	}
	return toks
}

// scanName returns the end of the name that starts at i: segments of name characters and escapes,
// joined by a dot that has a name character or an escape right after it.
func scanName(code string, i int) int {
	for {
		for i < len(code) {
			r, size := utf8.DecodeRuneInString(code[i:])
			if r == '«' {
				i = scanEscape(code, i)
				continue
			}
			if !isNameChar(r) {
				break
			}
			i += size
		}
		if i+1 < len(code) && code[i] == '.' {
			if r, _ := utf8.DecodeRuneInString(code[i+1:]); isNameChar(r) || r == '«' {
				i++
				continue
			}
		}
		return i
	}
}

// scanEscape returns the end of the escape `«…»` that starts at i. One that is not closed on its line
// ends at the line's end.
func scanEscape(code string, i int) int {
	j := i + len("«")
	for j < len(code) {
		r, size := utf8.DecodeRuneInString(code[j:])
		if r == '»' {
			return j + size
		}
		if r == '\n' {
			return j
		}
		j += size
	}
	return j
}

// maskComments returns src with each comment, quoted text and byte literal replaced by spaces, byte for
// byte, so that offsets and line numbers stay as they were. It walks the text as AnTT's rule for
// comments does: `--` begins a comment to the line's end where nothing, a space, a newline or a
// delimiter other than `«` stands before it; `{-` opens a comment anywhere, and those nest; in a quoted
// text and in a byte literal nothing begins.
func maskComments(src string) string {
	var b []byte // a copy, made at the first mask
	mask := func(from, to int) {
		if b == nil {
			b = []byte(src)
		}
		for i := from; i < to; i++ {
			if b[i] != '\n' {
				b[i] = ' '
			}
		}
	}
	for at := 0; at < len(src); {
		if c := src[at]; c == '-' || c == '{' {
			if end, ok := commentAt(src, at); ok {
				mask(at, end)
				at = end
				continue
			}
		}
		if end, ok := textAt(src, at); ok {
			mask(at, end)
			at = end
			continue
		}
		at++
	}
	if b == nil {
		return src
	}
	return string(b)
}

// commentAt returns the end of the comment that begins at byte at, if one does.
func commentAt(src string, at int) (int, bool) {
	rest := src[at:]
	switch {
	case strings.HasPrefix(rest, "{-"):
		return blockCommentEnd(src, at), true
	case strings.HasPrefix(rest, "--") && dashesBeginComment(src, at):
		if k := strings.IndexByte(rest, '\n'); k >= 0 {
			return at + k, true
		}
		return len(src), true
	}
	return 0, false
}

// blockCommentEnd returns the end of the block comment whose `{-` stands at start, past its `-}`, or the
// text's end if nothing closes it. Inside, only `{-` and `-}` count, byte by byte.
func blockCommentEnd(src string, start int) int {
	depth := 0
	for at := start; at < len(src); {
		switch {
		case strings.HasPrefix(src[at:], "{-"):
			depth++
			at += 2
		case strings.HasPrefix(src[at:], "-}"):
			depth--
			at += 2
			if depth == 0 {
				return at
			}
		default:
			at++
		}
	}
	return len(src)
}

func dashesBeginComment(src string, at int) bool {
	if at == 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(src[:at])
	return r == ' ' || r == '\n' || (isDelimiter(r) && r != '«')
}

// textAt returns the end of the quoted text or byte literal that begins at byte at, if one does. A `"`
// begins a text only if a `"` that no backslash takes along closes it on its line.
func textAt(src string, at int) (int, bool) {
	if end, ok := byteLiteralAt(src, at); ok {
		return end, true
	}
	if src[at] != '"' {
		return 0, false
	}
	for i := at + 1; i < len(src); {
		switch src[i] {
		case '\n':
			return 0, false
		case '"':
			return i + 1, true
		case '\\':
			if i+1 < len(src) && src[i+1] == '\n' {
				i++
			} else {
				i += 2
			}
		default:
			i++
		}
	}
	return 0, false
}

// byteLiteralAt returns the end of the byte literal (`b'a'`, `b'\n'`, `b'\xEF'`) that stands at byte at
// as a word of its own, if one does.
func byteLiteralAt(src string, at int) (int, bool) {
	if src[at] != 'b' {
		return 0, false
	}
	if at > 0 {
		if r, _ := utf8.DecodeLastRuneInString(src[:at]); isNameChar(r) || r == '.' || r == '«' {
			return 0, false
		}
	}
	n := byteLiteralLen(src[at:])
	if n == 0 {
		return 0, false
	}
	end := at + n
	if end < len(src) {
		if r, _ := utf8.DecodeRuneInString(src[end:]); isNameChar(r) {
			return 0, false
		}
	}
	return end, true
}

// byteLiteralLen is the length of the byte literal that s begins with, or 0. Between the quotes stands
// one printable ASCII character other than `'` and `\`, or an escape: `\xHH`, or `\` and one of
// `\ " ' n r t 0`.
func byteLiteralLen(s string) int {
	if len(s) < 3 || !strings.HasPrefix(s, "b'") {
		return 0
	}
	var n int
	c := s[2]
	switch {
	case c == '\\' && len(s) > 3 && s[3] == 'x':
		if len(s) < 6 || !isHexDigit(s[4]) || !isHexDigit(s[5]) {
			return 0
		}
		n = 4
	case c == '\\' && len(s) > 3 && s[3] == 'u', c == '\'':
		return 0
	case c == '\\':
		if len(s) < 4 || !strings.ContainsRune(`\"'nrt0`, rune(s[3])) {
			return 0
		}
		n = 2
	case c >= ' ' && c <= '~':
		n = 1
	default:
		return 0
	}
	if len(s) <= 2+n || s[2+n] != '\'' {
		return 0
	}
	return 3 + n
}

func isHexDigit(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

// isDelimiter reports whether r ends a name: `( ) { } ⦃ ⦄ . ; , @ " « »`.
func isDelimiter(r rune) bool {
	switch r {
	case '(', ')', '{', '}', '⦃', '⦄', '.', ';', ',', '@', '"', '«', '»':
		return true
	}
	return false
}

// isNameChar reports whether r may stand in a name: any character but a space, a delimiter and the
// characters AnTT allows in no text (controls, other white space, invisible characters).
func isNameChar(r rune) bool {
	if r < utf8.RuneSelf {
		return r > ' ' && r < 0x7f && !isDelimiter(r)
	}
	return !isDelimiter(r) && !isForbidden(r)
}

func isForbidden(r rune) bool {
	return unicode.IsControl(r) || unicode.IsSpace(r) ||
		unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// shorten cuts s to at most n bytes at a character boundary, marking a cut with `…`, and puts a space
// in place of each control character, so that a detail stays on one line.
func shorten(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}
