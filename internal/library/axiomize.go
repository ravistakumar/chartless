package library

import (
	"sort"
	"strings"
)

// axiomized is one file with its proofs removed.
type axiomized struct {
	text    string
	axioms  []string // the axioms it declares: the names of named blocks around each, then its name ("Blk.f")
	kept    []string // the declarations whose bodies stay although no mark asks for it
	unknown []int    // 1-based lines that begin items of no form this reader knows; they stay as written
}

// axiomize removes the proofs from one file (SPEC §3). Each declaration whose body a client cannot unfold
// becomes `axiom NAME LEVELS : TYPE` (`axiom pub` when it was `pub`), with its signature, continuation lines
// included, unchanged; its `unfolding` lines, clauses and `where` helpers go, and so do the comments and blank
// lines among them. Kept as written: `data` and `record` declarations, `mod`, `use` and `from` lines, fixity
// and `open` lines, rulesets, `unfolding` lines of a block or a set, every declaration marked `abbrev`,
// `unfoldable`, `pattern`, `instance` or `axiom`, every `mutual` block that is marked or holds a type, and
// every declaration whose name keep reports. Comments outside the declarations that go stay.
func axiomize(src string, keep func(name string) bool) axiomized {
	ls := splitSource(src)
	items := parseFile(ls)
	a := &axiomizer{ls: ls, keep: keep}
	a.block(items, 0, len(ls), nil)
	sort.Strings(a.axioms)
	sort.Strings(a.kept)
	text := strings.Join(a.out, "\n")
	if len(a.out) > 0 {
		text += "\n"
	}
	return axiomized{text: text, axioms: a.axioms, kept: a.kept, unknown: a.unknown}
}

type axiomizer struct {
	ls      []srcLine
	keep    func(string) bool
	out     []string
	axioms  []string
	kept    []string
	unknown []int
}

func (a *axiomizer) copy(from, to int) {
	for i := from; i < to; i++ {
		a.out = append(a.out, a.ls[i].text)
	}
}

// decl is a signature with the `unfolding` lines and clauses below it.
type decl struct {
	sig   *item
	parts []*item // the unfolding lines and clauses, in order
}

func (d *decl) end() int {
	if len(d.parts) > 0 {
		return d.parts[len(d.parts)-1].end
	}
	return d.sig.end
}

// block writes the items of lines [from, to), and the comments and blank lines between them.
func (a *axiomizer) block(items []*item, from, to int, path []string) {
	pos := from
	for i := 0; i < len(items); {
		it := items[i]
		a.copy(pos, it.start)
		if it.kind == kindSig {
			d := &decl{sig: it}
			j := i + 1
			for j < len(items) {
				k := items[j].kind
				if k == kindClause || (k == kindUnfolding && !hasClause(d.parts)) {
					d.parts = append(d.parts, items[j])
					j++
					continue
				}
				break
			}
			a.decl(d, path)
			pos = d.end()
			i = j
			continue
		}
		switch it.kind {
		case kindMod:
			a.copy(it.start, it.headerEnd)
			p := path
			if it.name != "_" && it.name != "" {
				p = append(append([]string(nil), path...), it.name)
			}
			a.block(it.body, it.headerEnd, it.end, p)
		case kindMutual:
			a.mutual(it, path)
		case kindUnknown:
			a.unknown = append(a.unknown, it.start+1)
			a.copy(it.start, it.end)
		default:
			a.copy(it.start, it.end)
		}
		pos = it.end
		i++
	}
	a.copy(pos, to)
}

func hasClause(parts []*item) bool {
	for _, p := range parts {
		if p.kind == kindClause {
			return true
		}
	}
	return false
}

// keepsBody says whether a declaration stays whole.
func (a *axiomizer) keepsBody(sig *item) bool {
	for _, m := range []string{"abbrev", "unfoldable", "pattern", "instance", "axiom"} {
		if sig.hasMark(m) {
			return true
		}
	}
	return false
}

func (a *axiomizer) decl(d *decl, path []string) {
	if d.sig.hasMark("axiom") {
		a.axioms = append(a.axioms, qualify(path, d.sig.name)) // the library's own axiom: the copy lists it too
	}
	if a.keepsBody(d.sig) || len(d.parts) == 0 {
		a.copy(d.sig.start, d.end())
		return
	}
	if a.keep(d.sig.name) {
		a.kept = append(a.kept, qualify(path, d.sig.name))
		a.copy(d.sig.start, d.end())
		return
	}
	a.out = append(a.out, axiomLine(a.ls[d.sig.start].text, d.sig.hasMark("pub")))
	a.copy(d.sig.start+1, d.sig.end)
	a.axioms = append(a.axioms, qualify(path, d.sig.name))
}

func qualify(path []string, name string) string {
	if len(path) == 0 {
		return name
	}
	return strings.Join(path, ".") + "." + name
}

// axiomLine rewrites a signature's first line: its marks become `axiom`, or `axiom pub`.
func axiomLine(text string, pub bool) string {
	ind := leadingSpaces(text)
	rest := text[ind:]
	for {
		w, after, ok := strings.Cut(rest, " ")
		if !ok || !markWords[w] {
			break
		}
		rest = strings.TrimLeft(after, " ")
	}
	marks := "axiom "
	if pub {
		marks = "axiom pub "
	}
	return text[:ind] + marks + rest
}

// mutual writes a `mutual` block. A marked block, a block that holds a type, and a block one of whose
// members is kept stay whole (a block unfolds as a whole); otherwise each function becomes an axiom at the
// block's indentation.
func (a *axiomizer) mutual(it *item, path []string) {
	if len(it.marks) > 0 {
		a.copy(it.start, it.end)
		return
	}
	var sigs []*item
	for _, b := range it.body {
		switch b.kind {
		case kindSig:
			if a.keep(b.name) || a.keepsBody(b) {
				for _, m := range it.body {
					if m.kind == kindSig && !a.keepsBody(m) {
						a.kept = append(a.kept, qualify(path, m.name))
					}
				}
				a.copy(it.start, it.end)
				return
			}
			sigs = append(sigs, b)
		case kindClause, kindUnfolding:
		default:
			a.copy(it.start, it.end)
			return
		}
	}
	if len(sigs) == 0 {
		a.copy(it.start, it.end)
		return
	}
	shift := sigs[0].indent - it.indent
	for _, s := range sigs {
		first := axiomLine(a.ls[s.start].text, s.hasMark("pub"))
		a.out = append(a.out, dedent(first, shift))
		for i := s.start + 1; i < s.end; i++ {
			a.out = append(a.out, dedent(a.ls[i].text, shift))
		}
		a.axioms = append(a.axioms, qualify(path, s.name))
	}
}

func dedent(s string, n int) string {
	if n <= 0 {
		return s
	}
	k := leadingSpaces(s)
	if k > n {
		k = n
	}
	return s[k:]
}
