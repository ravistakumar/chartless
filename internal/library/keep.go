package library

import (
	"regexp"
	"sort"
	"strings"
)

// The bodies an agent's copy keeps besides the marked ones: every declaration that some `unfolding` line,
// `unfold … in` term or `unfoldable pub from` line names, in the libraries, the condition documents or a
// task's answer. A client can unfold only `abbrev` and `unfoldable pub` declarations, but to unfold one is to
// unfold what its own line names (primer-language.md §4.11), so those bodies are needed too. Names go by their
// last part, whatever module declares them: keeping too much costs nothing but a body.

// unfoldNames returns the names that the AnTT source src asks to unfold.
func unfoldNames(src string) []string {
	ls := splitSource(src)
	var names []string
	walkItems(parseFile(ls), nil, func(it *item, _ []string) {
		switch it.kind {
		case kindUnfolding, kindUnfoldingSet:
			names = append(names, unfoldingLineNames(itemCode(ls, it, it.start, it.end))...)
		case kindUse:
			if it.hasMark("unfoldable") {
				names = append(names, useListNames(itemCode(ls, it, it.start, it.end))...)
			}
		}
	})
	for _, l := range ls {
		names = append(names, unfoldInNames(l.code)...)
	}
	return names
}

// unfoldingLineNames reads `unfolding f g Q.h` or `unfolding K = (f, g)`.
func unfoldingLineNames(code string) []string {
	ws, _ := words(code, 0)
	var out []string
	seen := false
	for i, w := range ws {
		if !seen {
			if w.text == "unfolding" {
				seen = true
			}
			continue
		}
		if w.text == "=" && w.depth == 0 {
			out = nil // `unfolding K = (…)`: K names the set, not a definition
			continue
		}
		if i+1 < len(ws) && ws[i+1].text == "." {
			continue // a module in a path: the name is the path's last part
		}
		if isNameWord(w.text) {
			out = append(out, w.text)
		}
	}
	return out
}

// useListNames reads the items of `from M use a, b as c` (here a and b).
func useListNames(code string) []string {
	ws, _ := words(code, 0)
	var out []string
	in := false
	expect := false
	for i, w := range ws {
		if !in {
			if w.text == "use" && w.depth == 0 {
				in, expect = true, true
			}
			continue
		}
		switch {
		case w.text == ",":
			expect = true
		case expect && isNameWord(w.text):
			if i+1 < len(ws) && ws[i+1].text == "." {
				continue
			}
			out = append(out, w.text)
			expect = false
		}
	}
	return out
}

var unfoldInPattern = regexp.MustCompile(`(?:^|[\s(])unfold\s+(.+?)\s+in(?:\s|$)`)

// unfoldInNames reads `unfold f g in e` on one line of code.
func unfoldInNames(code string) []string {
	var out []string
	for _, m := range unfoldInPattern.FindAllStringSubmatch(code, -1) {
		ws, _ := words(m[1], 0)
		for i, w := range ws {
			if i+1 < len(ws) && ws[i+1].text == "." {
				continue
			}
			if isNameWord(w.text) {
				out = append(out, w.text)
			}
		}
	}
	return out
}

func isNameWord(s string) bool {
	if s == "" || s == "…" || s == "..." {
		return false
	}
	switch s {
	case "=", ":", "→", "×", "↦", "|", "[", "]", "(", ")", "{", "}", "⦃", "⦄", ".", ",", ";", "@", "as", "in", "unfold", "unfolding":
		return false
	}
	return !strings.HasPrefix(s, "\"")
}

// markdownCode returns the code in a Markdown document that may name something to unfold: each fenced
// block whole, and each inline code span that holds `unfold`.
func markdownCode(md string) []string {
	var out []string
	var block []string
	in := false
	for _, l := range strings.Split(md, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			if in {
				out = append(out, strings.Join(block, "\n"))
				block = nil
			}
			in = !in
			continue
		}
		if in {
			block = append(block, l)
			continue
		}
		for _, span := range inlineSpans(l) {
			if strings.Contains(span, "unfold") {
				out = append(out, span)
			}
		}
	}
	if in && len(block) > 0 {
		out = append(out, strings.Join(block, "\n"))
	}
	return out
}

// inlineSpans returns the texts between single backticks on a line.
func inlineSpans(l string) []string {
	var out []string
	for {
		i := strings.IndexByte(l, '`')
		if i < 0 {
			return out
		}
		j := strings.IndexByte(l[i+1:], '`')
		if j < 0 {
			return out
		}
		out = append(out, l[i+1:i+1+j])
		l = l[i+1+j+1:]
	}
}

// docUnfoldNames returns the names that a document asks to unfold: an .antt file as source, a Markdown file
// by its code.
func docUnfoldNames(path, text string) []string {
	if strings.HasSuffix(path, ".antt") {
		return unfoldNames(text)
	}
	if strings.HasSuffix(path, ".md") {
		var out []string
		for _, c := range markdownCode(text) {
			out = append(out, unfoldNames(c)...)
		}
		return out
	}
	return nil
}

// unfoldIndex maps the name of each declaration of a library's official source to the names on the
// `unfolding` lines that apply to it: its own, and those that open the blocks around it.
type unfoldIndex map[string][]string

// add reads one file into the index.
func (ix unfoldIndex) add(src string) {
	ls := splitSource(src)
	isUnfolding := func(it *item) bool { return it.kind == kindUnfolding || it.kind == kindUnfoldingSet }
	lineNames := func(it *item) []string { return unfoldingLineNames(itemCode(ls, it, it.start, it.end)) }
	var walk func(items []*item, inherited []string)
	walk = func(items []*item, inherited []string) {
		names := append([]string(nil), inherited...)
		for _, it := range items {
			if !isUnfolding(it) {
				break
			}
			names = append(names, lineNames(it)...)
		}
		for i, it := range items {
			if it.kind == kindSig {
				own := append([]string(nil), names...)
				for _, next := range items[i+1:] {
					if !isUnfolding(next) {
						break
					}
					own = append(own, lineNames(next)...)
				}
				ix[it.name] = append(ix[it.name], own...)
			}
			if len(it.body) > 0 {
				walk(it.body, names)
			}
		}
	}
	walk(parseFile(ls), nil)
}

// closure returns the names, and every name that their `unfolding` lines name, and so on: to unfold one is
// to unfold what its own line names.
func (ix unfoldIndex) closure(names []string) []string {
	seen := map[string]bool{}
	var out []string
	todo := append([]string(nil), names...)
	for len(todo) > 0 {
		n := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
		todo = append(todo, ix[n]...)
	}
	sort.Strings(out)
	return out
}

// axiomIn reports whether the first declaration of name in src is an axiom.
func axiomIn(src, name string) bool {
	sig, _, _ := findDecl(parseFile(splitSource(src)), name)
	return sig != nil && sig.hasMark("axiom")
}
