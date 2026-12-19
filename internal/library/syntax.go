package library

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// This file reads AnTT source by layout, enough to find declarations and their parts. It is no parser of
// terms: it splits a file into lines, takes comments out, and groups lines into items by indentation
// (docs/primer-language.md §4.1, §4.2, §4.7, §4.11 upstream).

// srcLine is one line of a source file.
type srcLine struct {
	text   string // as written, without the newline
	code   string // with comments blanked and trailing blanks cut; "" for a blank or comment-only line
	indent int    // leading spaces of code, or of text for a comment-only line
}

func (l srcLine) isCode() bool { return l.code != "" }

func (l srcLine) isBlank() bool { return strings.TrimSpace(l.text) == "" }

// splitSource splits a file into lines and takes its comments out: "--" at the start of a word to the end
// of the line, and "{- … -}", which nest and may span lines. Nothing in a quoted text or a «name» begins a
// comment.
func splitSource(src string) []srcLine {
	raw := strings.Split(src, "\n")
	if len(raw) > 0 && raw[len(raw)-1] == "" {
		raw = raw[:len(raw)-1]
	}
	out := make([]srcLine, len(raw))
	depth := 0
	for i, t := range raw {
		t = strings.TrimSuffix(t, "\r")
		code := stripComments(t, &depth)
		l := srcLine{text: t, code: code}
		if code != "" {
			l.indent = leadingSpaces(code)
		} else {
			l.indent = leadingSpaces(t)
		}
		out[i] = l
	}
	return out
}

func leadingSpaces(s string) int {
	n := 0
	for n < len(s) && (s[n] == ' ' || s[n] == '\t') {
		n++
	}
	return n
}

// delimiters end a name (§4.1): a name is any run of characters other than spaces and these.
const delimiters = "(){}⦃⦄.;,@\"«»"

func wordStart(t string, i int) bool {
	if i == 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(t[:i])
	return unicode.IsSpace(r) || strings.ContainsRune(delimiters, r)
}

func stripComments(t string, depth *int) string {
	var b strings.Builder
	i := 0
	for i < len(t) {
		if *depth > 0 {
			switch {
			case strings.HasPrefix(t[i:], "{-"):
				*depth++
				b.WriteString("  ")
				i += 2
			case strings.HasPrefix(t[i:], "-}"):
				*depth--
				b.WriteString("  ")
				i += 2
			default:
				_, size := utf8.DecodeRuneInString(t[i:])
				b.WriteByte(' ')
				i += size
			}
			continue
		}
		switch {
		case t[i] == '"':
			j := i + 1
			for j < len(t) && t[j] != '"' {
				if t[j] == '\\' {
					j++
				}
				j++
			}
			if j < len(t) {
				j++
			} else {
				j = len(t)
			}
			b.WriteString(t[i:j])
			i = j
		case strings.HasPrefix(t[i:], "«"):
			j := strings.Index(t[i:], "»")
			if j < 0 {
				j = len(t)
			} else {
				j += i + len("»")
			}
			b.WriteString(t[i:j])
			i = j
		case strings.HasPrefix(t[i:], "{-"):
			*depth = 1
			b.WriteString("  ")
			i += 2
		case strings.HasPrefix(t[i:], "--") && wordStart(t, i):
			i = len(t)
		default:
			b.WriteByte(t[i])
			i++
		}
	}
	return strings.TrimRight(b.String(), " \t")
}

// word is a token of code outside quoted texts, with the depth of brackets around it.
type word struct {
	text  string
	depth int // 0 outside all brackets
}

// words splits code into words. Brackets ( ) { } ⦃ ⦄ [ ] and the marks . ; , @ are words of their own;
// a quoted text and a «name» are one word each. depth is the bracket depth at the start; the result's
// depth is the depth at the end.
func words(code string, depth int) ([]word, int) {
	var out []word
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, word{cur.String(), depth})
			cur.Reset()
		}
	}
	for i := 0; i < len(code); {
		r, size := utf8.DecodeRuneInString(code[i:])
		switch {
		case r == '"':
			flush()
			j := i + 1
			for j < len(code) && code[j] != '"' {
				if code[j] == '\\' {
					j++
				}
				j++
			}
			if j < len(code) {
				j++
			} else {
				j = len(code)
			}
			out = append(out, word{code[i:j], depth})
			i = j
			continue
		case r == '«':
			flush()
			j := strings.Index(code[i:], "»")
			if j < 0 {
				j = len(code)
			} else {
				j += i + len("»")
			}
			out = append(out, word{code[i:j], depth})
			i = j
			continue
		case unicode.IsSpace(r):
			flush()
		case strings.ContainsRune("({⦃[", r):
			flush()
			out = append(out, word{string(r), depth})
			depth++
		case strings.ContainsRune(")}⦄]", r):
			flush()
			if depth > 0 {
				depth--
			}
			out = append(out, word{string(r), depth})
		case strings.ContainsRune(".;,@", r):
			flush()
			out = append(out, word{string(r), depth})
		default:
			cur.WriteRune(r)
		}
		i += size
	}
	flush()
	return out, depth
}

// The marks that may stand before a signature (§4.2): `pattern unfoldable abbrev pub`, or `axiom pub`, with
// `instance` first.
var markWords = map[string]bool{"pub": true, "abbrev": true, "unfoldable": true, "instance": true, "pattern": true, "axiom": true}

type itemKind int

const (
	kindOther        itemKind = iota // kept as written: fixity, open, ruleset, instances
	kindUnknown                      // kept as written, and counted: no form that this reader knows
	kindSig                          // a signature: marks, name, levels, ':' and the type
	kindClause                       // a clause, or `name = term`
	kindUnfolding                    // an `unfolding f g` line
	kindUnfoldingSet                 // an `unfolding K = (f, g)` line
	kindUse                          // `use …` or `from … use …`
	kindModLine                      // `mod X`: a child module
	kindMod                          // `mod … where` with its body: a section or a named block
	kindData                         // `data` or `record`, with its constructors or fields
	kindMutual                       // `mutual` with its body
)

// item is a line at a block's indentation with the lines below it that are indented further.
type item struct {
	kind      itemKind
	start     int // first line
	end       int // one past the last line
	indent    int
	marks     []string
	name      string  // kindSig: the declared name; kindMod: the block's name ("_" for a section)
	headerEnd int     // kindMod, kindMutual: one past the header; the body is [headerEnd, end)
	body      []*item // kindMod, kindMutual: the items of the body
}

func (it *item) hasMark(m string) bool {
	for _, x := range it.marks {
		if x == m {
			return true
		}
	}
	return false
}

// code joins the code of the item's lines.
func itemCode(ls []srcLine, it *item, from, to int) string {
	var b strings.Builder
	for i := from; i < to; i++ {
		if ls[i].isCode() {
			b.WriteString(ls[i].code)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// parseFile reads a whole file into its top-level items.
func parseFile(ls []srcLine) []*item { return parseBlock(ls, 0, len(ls)) }

// parseBlock reads the items of lines [from, to). The block's indentation is that of its first line of code.
func parseBlock(ls []srcLine, from, to int) []*item {
	k := -1
	for i := from; i < to; i++ {
		if ls[i].isCode() {
			k = ls[i].indent
			break
		}
	}
	if k < 0 {
		return nil
	}
	var items []*item
	for i := from; i < to; {
		if !ls[i].isCode() {
			i++
			continue
		}
		it := &item{start: i, indent: ls[i].indent}
		ind := ls[i].indent
		if ind < k {
			ind = k // a line left of the block: take it as the block's own
		}
		// The item goes on over lines indented further, and over every line while a bracket that it opened is
		// still open: a closing `]` or `}` may stand at the item's own column.
		last := i
		_, depth := words(ls[i].code, 0)
		for j := i + 1; j < to; j++ {
			if !ls[j].isCode() {
				continue
			}
			if depth > 0 || ls[j].indent > ind {
				last = j
				_, depth = words(ls[j].code, depth)
				continue
			}
			break
		}
		end := last + 1
		// Comments indented below the item's last line belong to it; so do blank lines between them.
		for m := last + 1; m < to && !ls[m].isCode(); m++ {
			if ls[m].isBlank() {
				continue
			}
			if ls[m].indent > ind {
				end = m + 1
				continue
			}
			break
		}
		it.end = end
		classify(ls, it)
		switch it.kind {
		case kindMod:
			it.headerEnd = modHeaderEnd(ls, it)
			it.body = parseBlock(ls, it.headerEnd, it.end)
		case kindMutual:
			it.headerEnd = it.start + 1
			it.body = parseBlock(ls, it.headerEnd, it.end)
		}
		items = append(items, it)
		i = end
	}
	return items
}

// modHeaderEnd finds the line that ends a `mod … where` header: the first whose last word outside brackets
// is `where`. The header may run over several lines.
func modHeaderEnd(ls []srcLine, it *item) int {
	depth := 0
	for i := it.start; i < it.end; i++ {
		if !ls[i].isCode() {
			continue
		}
		ws, d := words(ls[i].code, depth)
		depth = d
		if depth == 0 && len(ws) > 0 && ws[len(ws)-1].text == "where" && ws[len(ws)-1].depth == 0 {
			return i + 1
		}
	}
	return it.end
}

// classify sets the item's kind, marks and name from its code.
func classify(ls []srcLine, it *item) {
	ws, _ := words(itemCode(ls, it, it.start, it.end), 0)
	n := 0
	for n < len(ws) && ws[n].depth == 0 && markWords[ws[n].text] {
		it.marks = append(it.marks, ws[n].text)
		n++
	}
	rest := ws[n:]
	if len(rest) == 0 {
		it.kind = kindUnknown
		return
	}
	first := rest[0].text
	switch first {
	case "mod":
		if hasTopWord(rest, "where") {
			it.kind = kindMod
			if len(rest) > 1 {
				it.name = rest[1].text
			}
		} else {
			it.kind = kindModLine
			if len(rest) > 1 {
				it.name = rest[1].text
			}
		}
		return
	case "use":
		it.kind = kindUse
		return
	case "from":
		if useBeforeColonOrEquals(rest) {
			it.kind = kindUse
			return
		}
	case "data", "record":
		it.kind = kindData
		if len(rest) > 1 {
			it.name = rest[1].text
		}
		return
	case "mutual":
		it.kind = kindMutual
		return
	case "unfolding":
		if hasTopWord(rest, "=") {
			it.kind = kindUnfoldingSet
		} else {
			it.kind = kindUnfolding
		}
		return
	case "ruleset", "infix", "infixl", "infixr", "open", "instances", "where", "deriving", "module", "package":
		it.kind = kindOther
		return
	}
	it.kind, it.name = sigOrClause(rest)
}

// sigOrClause tells a signature from a clause, given the words after the marks. A signature is one name
// (and levels in braces) before the first ':' outside brackets; a clause has '=' outside brackets before any
// such ':'. Anything else is unknown.
func sigOrClause(rest []word) (itemKind, string) {
	count := 0
	for _, w := range rest {
		if w.depth != 0 {
			continue
		}
		if w.text == ":" {
			if count == 1 {
				return kindSig, rest[0].text
			}
			break
		}
		if w.text == "=" {
			return kindClause, ""
		}
		if !strings.ContainsAny(w.text, "({⦃[)}⦄]") {
			count++
		}
	}
	return kindUnknown, ""
}

// lineSignature reports whether one line of code reads as a signature, and of what name.
func lineSignature(code string) (string, bool) {
	ws, _ := words(code, 0)
	n := 0
	for n < len(ws) && ws[n].depth == 0 && markWords[ws[n].text] {
		n++
	}
	if n == len(ws) {
		return "", false
	}
	k, name := sigOrClause(ws[n:])
	return name, k == kindSig
}

// forEachDecl calls f on every declaration of a file: each signature with the `unfolding` lines and clauses
// below it, in every block, with the names of the named blocks around it.
func forEachDecl(items []*item, path []string, f func(d *decl, path []string)) {
	for i := 0; i < len(items); i++ {
		it := items[i]
		if it.kind == kindSig {
			d := &decl{sig: it}
			for i+1 < len(items) {
				k := items[i+1].kind
				if k == kindClause || (k == kindUnfolding && !hasClause(d.parts)) {
					d.parts = append(d.parts, items[i+1])
					i++
					continue
				}
				break
			}
			f(d, path)
			continue
		}
		if len(it.body) > 0 {
			p := path
			if it.kind == kindMod && it.name != "_" && it.name != "" {
				p = append(append([]string(nil), path...), it.name)
			}
			forEachDecl(it.body, p, f)
		}
	}
}

func hasTopWord(ws []word, s string) bool {
	for _, w := range ws {
		if w.depth == 0 && w.text == s {
			return true
		}
	}
	return false
}

func useBeforeColonOrEquals(ws []word) bool {
	for _, w := range ws {
		if w.depth != 0 {
			continue
		}
		switch w.text {
		case "use":
			return true
		case ":", "=":
			return false
		}
	}
	return false
}

// walkItems calls f on every item of the file, depth first, with the names of the named blocks around it.
func walkItems(items []*item, path []string, f func(it *item, path []string)) {
	for _, it := range items {
		f(it, path)
		if len(it.body) > 0 {
			p := path
			if it.kind == kindMod && it.name != "_" && it.name != "" {
				p = append(append([]string(nil), path...), it.name)
			}
			walkItems(it.body, p, f)
		}
	}
}
