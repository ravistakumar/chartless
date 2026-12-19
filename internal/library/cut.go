package library

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// findDecl finds the first signature of name in a file, at any depth. It returns the signature item and the
// items of the blocks around it, outermost first, each with the list of items of the block that holds it.
func findDecl(items []*item, name string) (*item, []*item, [][]*item) {
	var found *item
	var path []*item
	var blocks [][]*item
	var walk func(its []*item, outer []*item, outerBlocks [][]*item) bool
	walk = func(its []*item, outer []*item, outerBlocks [][]*item) bool {
		for _, it := range its {
			if it.kind == kindSig && it.name == name {
				found, path, blocks = it, outer, append(outerBlocks, its)
				return true
			}
			if len(it.body) > 0 {
				if walk(it.body, append(append([]*item(nil), outer...), it), append(append([][]*item(nil), outerBlocks...), its)) {
					return true
				}
			}
		}
		return false
	}
	walk(items, nil, nil)
	return found, path, blocks
}

// truncateAt cuts a module's text at the declaration of name (SPEC §4.3): the signature's line and every line
// after it go. The cut moves up over the `unfolding` lines and the comment lines directly above the
// signature at its indentation. A block that is left with no declaration goes too, with its header, since
// AnTT refuses a `mod _` block that declares nothing. It returns the new text and the 1-based line where the
// cut begins.
func truncateAt(src, name string) (string, int, error) {
	ls := splitSource(src)
	items := parseFile(ls)
	sig, outer, blocks := findDecl(items, name)
	if sig == nil {
		return "", 0, fmt.Errorf("%s is not declared there", name)
	}
	cut := sig.start
	// Move up over unfolding items and comment lines at the signature's indentation, directly above it.
	own := blocks[len(blocks)-1]
	idx := -1
	for i, it := range own {
		if it == sig {
			idx = i
		}
	}
	for {
		moved := false
		if cut > 0 && !ls[cut-1].isCode() && !ls[cut-1].isBlank() && ls[cut-1].indent == sig.indent {
			cut--
			moved = true
		} else if idx > 0 && own[idx-1].kind == kindUnfolding && own[idx-1].end == cut && own[idx-1].indent == sig.indent {
			idx--
			cut = own[idx].start
			moved = true
		}
		if !moved {
			break
		}
	}
	// Drop the blocks around the cut that are left with nothing declared, innermost first.
	for i := len(outer) - 1; i >= 0; i-- {
		b := outer[i]
		if declaresBefore(b.body, cut) {
			break
		}
		cut = b.start
		// Comments directly above a dropped header go with it.
		for cut > 0 && !ls[cut-1].isCode() && !ls[cut-1].isBlank() && ls[cut-1].indent == b.indent {
			cut--
		}
	}
	line := cut + 1
	for cut > 0 && ls[cut-1].isBlank() {
		cut--
	}
	var b strings.Builder
	for i := 0; i < cut; i++ {
		b.WriteString(ls[i].text)
		b.WriteByte('\n')
	}
	return b.String(), line, nil
}

// declaresBefore reports whether a block declares something above line cut: a definition, an axiom, a
// type, a mutual block, or a block that itself does.
func declaresBefore(items []*item, cut int) bool {
	for _, it := range items {
		if it.start >= cut {
			return false
		}
		switch it.kind {
		case kindSig, kindData, kindMutual:
			return true
		case kindMod:
			if declaresBefore(it.body, cut) {
				return true
			}
		}
	}
	return false
}

// dependents returns the modules whose imports reach target, through leadsTo (a module and the modules
// it imports), transitively, among the modules that begin with prefix. target is not among them.
func dependents(leadsTo map[string][]string, target, prefix string) []string {
	rev := map[string][]string{}
	for m, deps := range leadsTo {
		for _, d := range deps {
			rev[d] = append(rev[d], m)
		}
	}
	seen := map[string]bool{target: true}
	todo := []string{target}
	var out []string
	for len(todo) > 0 {
		m := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, d := range rev[m] {
			if seen[d] || !strings.HasPrefix(d, prefix) {
				continue
			}
			seen[d] = true
			out = append(out, d)
			todo = append(todo, d)
		}
	}
	sort.Strings(out)
	return out
}

// dropModules deletes modules from a library's src folder: each module's file, its folder of children, and
// its `mod` line in its parent's file. Parents that are dropped too are skipped.
func dropModules(src, lib string, modules []string) error {
	drop := map[string]bool{}
	for _, m := range modules {
		drop[m] = true
	}
	for _, m := range modules {
		if m == lib || !strings.HasPrefix(m, lib+".") {
			return fmt.Errorf("cannot drop %s: it is no module below %s", m, lib)
		}
		rel := strings.ReplaceAll(strings.TrimPrefix(m, lib+"."), ".", "/")
		f, ok := moduleFile(src, lib, m)
		if ok {
			if err := os.Remove(filepath.Join(src, filepath.FromSlash(f))); err != nil {
				return err
			}
		}
		if err := os.RemoveAll(filepath.Join(src, filepath.FromSlash(rel))); err != nil {
			return err
		}
	}
	for _, m := range modules {
		parent := m[:strings.LastIndexByte(m, '.')]
		if dropped(drop, parent) {
			continue
		}
		pf, ok := moduleFile(src, lib, parent)
		if !ok {
			return fmt.Errorf("found no file of %s, which should hold `mod %s`", parent, m[strings.LastIndexByte(m, '.')+1:])
		}
		p := filepath.Join(src, filepath.FromSlash(pf))
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		child := m[strings.LastIndexByte(m, '.')+1:]
		out, n := removeModLine(string(data), child)
		if n == 0 {
			return fmt.Errorf("found no `mod %s` line in %s", child, pf)
		}
		if err := replaceFile(p, []byte(out)); err != nil {
			return err
		}
	}
	return nil
}

// dropped reports whether a module or one of the modules above it is dropped.
func dropped(drop map[string]bool, m string) bool {
	for {
		if drop[m] {
			return true
		}
		i := strings.LastIndexByte(m, '.')
		if i < 0 {
			return false
		}
		m = m[:i]
	}
}

// removeModLine removes the lines `mod child` and `pub mod child` from a module's text.
func removeModLine(src, child string) (string, int) {
	ls := splitSource(src)
	var b strings.Builder
	n := 0
	for _, l := range ls {
		f := strings.Fields(l.code)
		if (len(f) == 2 && f[0] == "mod" && f[1] == child) || (len(f) == 3 && f[0] == "pub" && f[1] == "mod" && f[2] == child) {
			n++
			continue
		}
		b.WriteString(l.text)
		b.WriteByte('\n')
	}
	return b.String(), n
}
