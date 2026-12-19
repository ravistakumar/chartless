package shortcut

import (
	"strings"
	"unicode/utf8"
)

// A small reader of shell command lines: enough to find the commands a line runs and the words each
// gets. It knows quotes and escapes, the separators `;`, `&`, `&&`, `||`, `|`, `|&` and newlines,
// comments, redirections, here-documents, `( … )` subshells, and command and process substitutions
// (`$( … )`, backquotes, `<( … )`). It is not a full shell: it expands nothing, and it reads no `case`
// or function definitions.

// shWord is one word of a command, with its quotes and escapes removed. Expansions stay as written
// (`$HOME`, `${x}`); a substitution stands as a placeholder (`$(…)`), and its commands are read apart.
type shWord struct {
	text string
}

// shRedir is one redirection: its operator and its target. Here-documents are kept apart.
type shRedir struct {
	op     string
	target string
}

// shCmd is one simple command, or one `( … )` subshell.
type shCmd struct {
	words    []shWord
	redirs   []shRedir
	heredocs []string  // the bodies of its here-documents
	nested   []*shList // command and process substitutions in its words and redirections
	group    *shList   // the body of a `( … )` that stands as the command
	raw      string    // the command as written, for evidence
	op       string    // what follows it: ";", "&&", "||", "|", "|&", "&", "\n"; "" at the end
}

func (c *shCmd) empty() bool {
	return len(c.words) == 0 && len(c.redirs) == 0 && len(c.heredocs) == 0 && len(c.nested) == 0 &&
		c.group == nil
}

// shList is a list of commands in the order they stand.
type shList struct {
	cmds []*shCmd
}

// maxShellDepth bounds how deep substitutions and `sh -c` scripts are read.
const maxShellDepth = 8

// parseShell reads a command line. depth counts the scripts it is nested in.
func parseShell(s string, depth int) *shList {
	if depth > maxShellDepth {
		return &shList{}
	}
	p := &shParser{s: s, depth: depth}
	return p.list(false)
}

type shParser struct {
	s       string
	i       int
	depth   int
	pending []pendingDoc // here-documents whose bodies begin after the next newline
}

type pendingDoc struct {
	cmd   *shCmd
	delim string
	tabs  bool // `<<-`: leading tabs are stripped
}

// list reads commands to the end, or, when inner, to the `)` that closes a substitution or a subshell.
func (p *shParser) list(inner bool) *shList {
	l := &shList{}
	for {
		c, end := p.command(inner)
		if c != nil {
			l.cmds = append(l.cmds, c)
		}
		if end {
			return l
		}
	}
}

// command reads one command and the operator after it. end reports the end of the text, or of the
// inner list.
func (p *shParser) command(inner bool) (cmd *shCmd, end bool) {
	c := &shCmd{}
	start, stop := -1, -1
	defer func() {
		if start >= 0 && stop > start {
			c.raw = strings.TrimSpace(p.s[start:stop])
		}
		if c.empty() {
			cmd = nil
		} else {
			cmd = c
		}
	}()
	for {
		p.blanks()
		if p.i >= len(p.s) {
			return c, true
		}
		before := p.i
		ch := p.s[p.i]
		switch {
		case ch == '\n':
			p.i++
			c.op = "\n"
			p.readDocs()
			return c, false
		case ch == '#':
			// a comment: here a word would begin
			for p.i < len(p.s) && p.s[p.i] != '\n' {
				p.i++
			}
			continue
		case ch == ';':
			p.i++
			for p.i < len(p.s) && (p.s[p.i] == ';' || p.s[p.i] == '&') {
				p.i++ // `;;`, `;&` and `;;&` of a case
			}
			c.op = ";"
			return c, false
		case p.has("&&"):
			p.i += 2
			c.op = "&&"
			return c, false
		case p.has("||"):
			p.i += 2
			c.op = "||"
			return c, false
		case p.has("|&"):
			p.i += 2
			c.op = "|&"
			return c, false
		case ch == '|':
			p.i++
			c.op = "|"
			return c, false
		case ch == '&' && !p.has("&>"):
			p.i++
			c.op = "&"
			return c, false
		case ch == ')':
			p.i++
			if inner {
				return c, true
			}
			c.op = ";" // a stray `)`, as in a case pattern, ends the command
			return c, false
		case p.has("((") && len(c.words) == 0:
			// an arithmetic command
			if start < 0 {
				start = p.i
			}
			p.i = skipArith(p.s, p.i+2)
			stop = p.i
			continue
		case ch == '(':
			if start < 0 {
				start = p.i
			}
			p.i++
			body := p.sub()
			if len(c.words) == 0 && c.group == nil {
				c.group = body
			} else if body != nil {
				c.nested = append(c.nested, body) // `f()`, `a=( … )`
			}
			stop = p.i
			continue
		case (ch == '<' || ch == '>') && !p.has("<(") && !p.has(">("), ch == '&':
			if start < 0 {
				start = p.i
			}
			p.redirect(c)
			stop = p.i
		default:
			if start < 0 {
				start = p.i
			}
			w, fd := p.word(&c.nested)
			if !fd {
				c.words = append(c.words, w)
			}
			stop = p.i
		}
		if p.i == before {
			p.i++ // never stand still
		}
	}
}

// has reports whether the text at the reading position begins with prefix.
func (p *shParser) has(prefix string) bool {
	return strings.HasPrefix(p.s[p.i:], prefix)
}

// blanks skips spaces, tabs and escaped newlines.
func (p *shParser) blanks() {
	for p.i < len(p.s) {
		switch {
		case p.s[p.i] == ' ' || p.s[p.i] == '\t' || p.s[p.i] == '\r':
			p.i++
		case p.has("\\\n"):
			p.i += 2
		default:
			return
		}
	}
}

var redirOps = []string{"&>>", "&>", "<<<", "<<-", "<<", "<>", "<&", ">>", ">&", ">|", "<", ">"}

// redirect reads a redirection at the reading position.
func (p *shParser) redirect(c *shCmd) {
	op := ""
	for _, o := range redirOps {
		if p.has(o) {
			op = o
			break
		}
	}
	if op == "" {
		p.i++
		return
	}
	p.i += len(op)
	p.blanks()
	if p.i >= len(p.s) || strings.IndexByte("\n;&|()<>", p.s[p.i]) >= 0 {
		return
	}
	w, _ := p.word(&c.nested)
	switch op {
	case "<<", "<<-":
		p.pending = append(p.pending, pendingDoc{cmd: c, delim: w.text, tabs: op == "<<-"})
	default:
		c.redirs = append(c.redirs, shRedir{op: op, target: w.text})
	}
}

// readDocs reads the bodies of the pending here-documents, which begin at the reading position.
func (p *shParser) readDocs() {
	for _, d := range p.pending {
		var body strings.Builder
		for p.i < len(p.s) {
			line := p.s[p.i:]
			if k := strings.IndexByte(line, '\n'); k >= 0 {
				line = line[:k]
				p.i += k + 1
			} else {
				p.i = len(p.s)
			}
			check := line
			if d.tabs {
				check = strings.TrimLeft(line, "\t")
			}
			if check == d.delim {
				break
			}
			body.WriteString(line)
			body.WriteByte('\n')
		}
		d.cmd.heredocs = append(d.cmd.heredocs, body.String())
	}
	p.pending = nil
}

// word reads one word. fd reports a word of digits alone right before `<` or `>`, which names a file
// descriptor of a redirection (`2>`) and is no word.
func (p *shParser) word(nested *[]*shList) (w shWord, fd bool) {
	var b strings.Builder
	plain := true // no quote or expansion so far
	for p.i < len(p.s) {
		ch := p.s[p.i]
		switch {
		case ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == ';' || ch == '&' ||
			ch == '|' || ch == '(' || ch == ')':
			return shWord{b.String()}, false
		case ch == '<' || ch == '>':
			if p.i+1 < len(p.s) && p.s[p.i+1] == '(' {
				// a process substitution
				p.i += 2
				if l := p.sub(); l != nil {
					*nested = append(*nested, l)
				}
				b.WriteString(string(ch) + "(…)")
				plain = false
				continue
			}
			text := b.String()
			return shWord{text}, plain && allDigits(text)
		case ch == '\\':
			if p.i+1 >= len(p.s) {
				p.i++
				continue
			}
			if p.s[p.i+1] == '\n' {
				p.i += 2
				continue
			}
			_, size := utf8.DecodeRuneInString(p.s[p.i+1:])
			b.WriteString(p.s[p.i+1 : p.i+1+size])
			p.i += 1 + size
			plain = false
		case ch == '\'':
			rest := p.s[p.i+1:]
			if k := strings.IndexByte(rest, '\''); k >= 0 {
				b.WriteString(rest[:k])
				p.i += k + 2
			} else {
				b.WriteString(rest)
				p.i = len(p.s)
			}
			plain = false
		case ch == '"':
			p.i++
			p.dquote(&b, nested)
			plain = false
		case ch == '$':
			p.dollar(&b, nested, false)
			plain = false
		case ch == '`':
			p.backquote(&b, nested)
			plain = false
		default:
			_, size := utf8.DecodeRuneInString(p.s[p.i:])
			b.WriteString(p.s[p.i : p.i+size])
			p.i += size
		}
	}
	return shWord{b.String()}, false
}

// dquote reads the inside of a double-quoted part, after its opening quote, through its closing quote.
func (p *shParser) dquote(b *strings.Builder, nested *[]*shList) {
	for p.i < len(p.s) {
		ch := p.s[p.i]
		switch ch {
		case '"':
			p.i++
			return
		case '\\':
			if p.i+1 < len(p.s) && strings.IndexByte("\"\\$`\n", p.s[p.i+1]) >= 0 {
				if p.s[p.i+1] != '\n' {
					b.WriteByte(p.s[p.i+1])
				}
				p.i += 2
				continue
			}
			b.WriteByte('\\')
			p.i++
		case '$':
			p.dollar(b, nested, true)
		case '`':
			p.backquote(b, nested)
		default:
			b.WriteByte(ch)
			p.i++
		}
	}
}

// dollar reads what a `$` begins: a command substitution, an arithmetic expansion, a parameter, or
// (outside double quotes) a `$'…'` quote.
func (p *shParser) dollar(b *strings.Builder, nested *[]*shList, inDquote bool) {
	rest := p.s[p.i:]
	switch {
	case strings.HasPrefix(rest, "$(("):
		p.i = skipArith(p.s, p.i+3)
		b.WriteString("$((…))")
	case strings.HasPrefix(rest, "$("):
		p.i += 2
		if l := p.sub(); l != nil {
			*nested = append(*nested, l)
		}
		b.WriteString("$(…)")
	case strings.HasPrefix(rest, "${"):
		end := skipBraces(p.s, p.i+2)
		b.WriteString(p.s[p.i:end])
		p.i = end
	case !inDquote && strings.HasPrefix(rest, "$'"):
		p.i += 2
		for p.i < len(p.s) && p.s[p.i] != '\'' {
			if p.s[p.i] == '\\' && p.i+1 < len(p.s) {
				b.WriteByte(p.s[p.i+1])
				p.i += 2
				continue
			}
			b.WriteByte(p.s[p.i])
			p.i++
		}
		if p.i < len(p.s) {
			p.i++
		}
	case !inDquote && strings.HasPrefix(rest, `$"`):
		p.i++ // a translated string: the quote that follows is read as a double quote
	default:
		b.WriteByte('$')
		p.i++
	}
}

// backquote reads an old-style command substitution, from its opening backquote through its closing one.
func (p *shParser) backquote(b *strings.Builder, nested *[]*shList) {
	p.i++
	var inner strings.Builder
	for p.i < len(p.s) && p.s[p.i] != '`' {
		if p.s[p.i] == '\\' && p.i+1 < len(p.s) && strings.IndexByte("`\\$", p.s[p.i+1]) >= 0 {
			inner.WriteByte(p.s[p.i+1])
			p.i += 2
			continue
		}
		inner.WriteByte(p.s[p.i])
		p.i++
	}
	if p.i < len(p.s) {
		p.i++
	}
	if p.depth < maxShellDepth {
		*nested = append(*nested, parseShell(inner.String(), p.depth+1))
	}
	b.WriteString("`…`")
}

// sub reads a nested list through its closing `)`. Past the depth limit it skips the list unread.
func (p *shParser) sub() *shList {
	if p.depth >= maxShellDepth {
		p.i = skipParens(p.s, p.i)
		return nil
	}
	child := &shParser{s: p.s, i: p.i, depth: p.depth + 1}
	l := child.list(true)
	p.i = child.i
	return l
}

// skipArith returns the position past the `))` that closes an arithmetic expansion whose inside begins
// at i, counting the parentheses in between.
func skipArith(s string, i int) int {
	depth := 0
	for ; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				if i+1 < len(s) && s[i+1] == ')' {
					return i + 2
				}
				return i + 1
			}
			depth--
		}
	}
	return len(s)
}

// skipParens returns the position past the `)` that closes a list whose inside begins at i, counting
// parentheses and passing over quotes.
func skipParens(s string, i int) int {
	depth := 0
	for ; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '\'':
			if k := strings.IndexByte(s[i+1:], '\''); k >= 0 {
				i += k + 1
			} else {
				return len(s)
			}
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return i + 1
			}
			depth--
		}
	}
	return len(s)
}

// skipBraces returns the position past the `}` that closes a parameter expansion whose inside begins at
// i, counting the braces in between.
func skipBraces(s string, i int) int {
	depth := 0
	for ; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '{':
			depth++
		case '}':
			if depth == 0 {
				return i + 1
			}
			depth--
		}
	}
	return len(s)
}
