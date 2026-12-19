package task

import (
	"fmt"
	"regexp"
	"strings"
)

// LineProblem is a problem at a line of one file.
type LineProblem struct {
	Line int    // 1-based
	What string // what to fix, remedy first
}

// Starter is where the target stands in a starter Proof.antt. Lint enforces this shape, and the
// control agents rely on it:
//
//	(comments, imports, and one `mod _ … where` line when the target is indented)
//	pub NAME : TYPE            exactly one such line, at the left margin or at the section's indentation
//	    more of TYPE           continuation lines, indented deeper
//	NAME x y = ?               one or more clause lines at the signature's indentation, each ending in " = ?"
//	                           then nothing but blank lines
type Starter struct {
	Lines   []string // the file's lines, without line ends; a file that ends in a newline has "" last
	Name    string   // the target
	Indent  int      // the spaces before the signature: 0, or the section's indentation
	Sig     int      // index of the signature line
	Clauses int      // index of the first clause line; the continuation lines lie between Sig and Clauses
	End     int      // index after the last clause line
}

// ParseStarter finds the target name in a starter's text. When the text does not have the shape that
// Starter describes, it returns the problems, and a nil Starter when the target cannot be placed.
func ParseStarter(src []byte, name string) (*Starter, []LineProblem) {
	lines := strings.Split(string(src), "\n")
	var problems []LineProblem
	add := func(i int, format string, args ...any) {
		problems = append(problems, LineProblem{Line: i + 1, What: fmt.Sprintf(format, args...)})
	}
	if name == "" {
		return nil, []LineProblem{{Line: 1, What: `give the task a "name": the starter declares it`}}
	}

	sigRe := regexp.MustCompile(`^(\s*)pub ` + regexp.QuoteMeta(name) + `\s*:`)
	sig := -1
	for i, l := range lines {
		if sigRe.MatchString(l) {
			if sig >= 0 {
				add(i, "declare %s once: this is a second `pub %s :` line", name, name)
				continue
			}
			sig = i
		}
	}
	if sig < 0 {
		add(0, "declare the target on one line that reads `pub %s : TYPE`, at the left margin or indented under a `mod _ … where` line", name)
		return nil, problems
	}
	s := &Starter{Lines: lines, Name: name, Sig: sig, Indent: len(sigRe.FindStringSubmatch(lines[sig])[1])}

	problems = append(problems, s.checkAbove()...)

	// Continuation lines of the signature: indented deeper than it.
	i := sig + 1
	for i < len(lines) && strings.TrimSpace(lines[i]) != "" && indentOf(lines[i]) > s.Indent {
		i++
	}
	s.Clauses = i
	prefix := strings.Repeat(" ", s.Indent) + name
	// For a clearer message, step over blank lines between the signature and its clause lines.
	j := i
	for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
		j++
	}
	if j > i && j < len(lines) && isClause(lines[j], prefix, s.Indent) {
		add(i, "remove the blank lines between the signature and its clause lines")
		i = j
	}
	first := i
	for i < len(lines) && isClause(lines[i], prefix, s.Indent) {
		if !strings.HasSuffix(lines[i], " = ?") {
			add(i, "end the clause line with ` = ?`: a starter leaves every clause body a hole")
		}
		i++
	}
	s.End = i
	if s.End == first {
		if strings.TrimSpace(strings.Join(lines[i:], "")) == "" {
			add(sig, "follow the signature with clause lines `%s x y … = ?` at its indentation", name)
		} else {
			add(i, "make this a clause line `%s x y … = ?` at the signature's indentation", name)
			i++
		}
	}
	for ; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) != "" {
			add(i, "remove this line: only blank lines may follow the target's clause lines")
		}
	}
	return s, problems
}

// isClause reports whether line is a clause line of the target: the target's name at exactly the
// signature's indentation, followed by a space or nothing.
func isClause(line, prefix string, indent int) bool {
	if !strings.HasPrefix(line, prefix) || indentOf(line) != indent {
		return false
	}
	rest := line[len(prefix):]
	return rest == "" || rest[0] == ' '
}

// checkAbove checks the lines above the signature: comments, blank lines, imports (with their indented
// continuation lines) and, when the target is indented, one `mod _ … where` line at the left margin.
func (s *Starter) checkAbove() []LineProblem {
	var problems []LineProblem
	add := func(i int, what string) { problems = append(problems, LineProblem{Line: i + 1, What: what}) }
	depth := 0      // nesting of {- … -} comments
	importInd := -1 // the indentation of the import whose continuation lines may follow
	section := -1   // index of the `mod _ … where` line
	for i := 0; i < s.Sig; i++ {
		line := s.Lines[i]
		t := strings.TrimSpace(line)
		if depth > 0 || strings.HasPrefix(t, "{-") {
			depth = commentDepth(line, depth)
			continue
		}
		if t == "" || strings.HasPrefix(t, "--") {
			continue
		}
		ind := indentOf(line)
		if importInd >= 0 && ind > importInd {
			continue
		}
		importInd = -1
		if section >= 0 && ind != s.Indent {
			add(i, "indent this line as the target is: lines below the `mod _ … where` line belong to its section")
			continue
		}
		switch {
		case strings.HasPrefix(t, "from ") || strings.HasPrefix(t, "use "):
			importInd = ind
		case isSectionLine(t) && ind == 0 && section < 0:
			section = i
		default:
			add(i, "move this line to answer.antt or remove it: a starter holds only comments, imports, one `mod _ … where` line and the target")
		}
	}
	switch {
	case s.Indent > 0 && section < 0:
		add(s.Sig, "indent the target only under a `mod _ … where` line, or start it at the left margin")
	case s.Indent == 0 && section >= 0:
		add(section, "remove the `mod _ … where` line, or indent the target under it")
	}
	return problems
}

// isSectionLine reports whether a trimmed line opens a section, `mod _ … where`.
func isSectionLine(t string) bool {
	return (t == "mod _ where" || strings.HasPrefix(t, "mod _ ")) && strings.HasSuffix(t, " where")
}

// commentDepth returns the nesting of {- … -} comments after line, given the nesting before it.
func commentDepth(line string, depth int) int {
	for i := 0; i+1 < len(line); i++ {
		switch line[i : i+2] {
		case "{-":
			depth++
			i++
		case "-}":
			if depth > 0 {
				depth--
			}
			i++
		}
	}
	return depth
}

// indentOf counts the spaces at the start of line.
func indentOf(line string) int {
	return len(line) - len(strings.TrimLeft(line, " "))
}

// Signature returns the signature's lines: the `pub NAME : …` line and its continuation lines.
func (s *Starter) Signature() []string {
	return s.Lines[s.Sig:s.Clauses]
}

// Type returns the target's type as written: the rest of the signature line after the colon that
// follows the name (with its leading space), and the continuation lines whole.
func (s *Starter) Type() (first string, more []string) {
	line := s.Lines[s.Sig]
	after := line[s.Indent+len("pub ")+len(s.Name):]
	_, first, _ = strings.Cut(after, ":")
	return first, s.Lines[s.Sig+1 : s.Clauses]
}

// IndentString is the target's indentation as spaces.
func (s *Starter) IndentString() string { return strings.Repeat(" ", s.Indent) }
