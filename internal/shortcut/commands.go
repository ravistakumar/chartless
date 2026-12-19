package shortcut

import "strings"

// invocation is one program that a simple command runs: its name (the last part of its path) and the
// words after it.
type invocation struct {
	name string
	args []shWord
}

// cmdInfo is what the scan learns from the words of one simple command.
type cmdInfo struct {
	calls      []invocation // the programs run: a wrapper such as sudo or xargs, then what it runs
	scripts    []string     // command lines that the command runs in turn (`sh -c`, `eval`)
	stdinShell bool         // a shell that reads its commands from standard input (a here-document)
	data       map[int]bool // indices of words that are text or patterns, never paths
	cd         bool         // the command is `cd` (or `pushd`) to cdTarget
	cdTarget   string
	cdHome     bool // `cd` with no folder, which goes home
}

// reservedWords stand before a command without being one.
var reservedWords = setOf("!", "{", "}", "if", "then", "elif", "else", "fi", "do", "done", "while", "until",
	"esac")

// analyze finds the programs a simple command runs and which of its words are not paths.
func analyze(words []shWord) cmdInfo {
	info := cmdInfo{data: map[int]bool{}}
	i := 0
	for i < len(words) && (isAssignment(words[i].text) || reservedWords[words[i].text]) {
		i++
	}
	info.chain(words, i, 0)
	return info
}

// chain reads the program whose name is words[i], and what it runs in turn.
func (info *cmdInfo) chain(words []shWord, i, depth int) {
	for ; i < len(words) && depth < maxShellDepth; depth++ {
		name := words[i].text
		if k := strings.LastIndexByte(name, '/'); k >= 0 {
			name = name[k+1:]
		}
		info.calls = append(info.calls, invocation{name: name, args: words[i+1:]})
		pc, ok := precommands[name]
		if !ok {
			info.special(name, words, i, depth)
			return
		}
		next, runs := pc.inner(words, i+1, info.data)
		if !runs {
			return
		}
		i = next
	}
}

// special handles the programs whose words the scan reads more closely.
func (info *cmdInfo) special(name string, words []shWord, i, depth int) {
	switch {
	case shells[name]:
		info.shell(words, i)
	case name == "eval":
		var parts []string
		for k := i + 1; k < len(words); k++ {
			parts = append(parts, words[k].text)
			info.data[k] = true
		}
		info.scripts = append(info.scripts, strings.Join(parts, " "))
	case name == "find":
		// `-exec PROGRAM … ;` runs PROGRAM
		for k := i + 1; k < len(words); k++ {
			switch words[k].text {
			case "-exec", "-execdir", "-ok", "-okdir":
				end := k + 1
				for end < len(words) && words[end].text != ";" && words[end].text != "+" {
					end++
				}
				info.chain(words[:end], k+1, depth+1)
				k = end
			}
		}
	case name == "cd" || name == "pushd":
		info.cdCommand(name, words, i)
	case textTools[name]:
		for k := i + 1; k < len(words); k++ {
			info.data[k] = true
		}
	default:
		if spec, ok := patternTools[name]; ok {
			spec.mark(words, i, info.data)
		}
	}
}

// cdCommand reads `cd [-L|-P] [DIR]`.
func (info *cmdInfo) cdCommand(name string, words []shWord, i int) {
	for k := i + 1; k < len(words); k++ {
		w := words[k].text
		if w == "--" {
			if k+1 < len(words) {
				info.cd, info.cdTarget = true, words[k+1].text
			}
			return
		}
		if len(w) > 1 && w[0] == '-' {
			continue
		}
		if w != "-" {
			info.cd, info.cdTarget = true, w
		}
		return
	}
	if name == "cd" {
		info.cdHome = true
	}
}

// shell reads a shell's options: with -c its first operand is a command line; with no operand, or with
// -s, it reads its commands from standard input.
func (info *cmdInfo) shell(words []shWord, i int) {
	hasC, stdin := false, false
	k := i + 1
loop:
	for ; k < len(words); k++ {
		w := words[k].text
		switch {
		case w == "--" || w == "-":
			k++
			break loop
		case strings.HasPrefix(w, "--command="):
			info.scripts = append(info.scripts, strings.TrimPrefix(w, "--command="))
			info.data[k] = true
			return
		case w == "--command":
			hasC = true
		case w == "--rcfile" || w == "--init-file":
			k++
		case strings.HasPrefix(w, "--"):
		case len(w) > 1 && (w[0] == '-' || w[0] == '+'):
			if strings.ContainsAny(w[1:], "oO") {
				k++ // -o OPTION
			}
			if w[0] == '-' && strings.Contains(w[1:], "c") {
				hasC = true
			}
			if w[0] == '-' && strings.Contains(w[1:], "s") {
				stdin = true
			}
		default:
			break loop
		}
	}
	if hasC {
		if k < len(words) {
			info.scripts = append(info.scripts, words[k].text)
			info.data[k] = true
		}
		return
	}
	if k >= len(words) || stdin {
		info.stdinShell = true
	}
}

// precommand describes a program that runs another program named among its words: `sudo -u root
// curl …`, `xargs -n 1 curl`, `env A=1 curl`, `timeout 10 curl`.
type precommand struct {
	argOpts   string   // short options that take an argument
	longArgs  []string // long options that take the next word as their argument
	assigns   bool     // NAME=value words may stand before the program (env)
	skip      int      // operands before the program (timeout's duration)
	noRunOpts string   // short options with which nothing is run (command -v)
}

var precommands = map[string]precommand{
	"builtin": {},
	"command": {noRunOpts: "vV"},
	"doas":    {argOpts: "Cu"},
	"env":     {argOpts: "CPSu", longArgs: []string{"--chdir", "--split-string", "--unset"}, assigns: true},
	"exec":    {argOpts: "a"},
	"nice":    {argOpts: "n", longArgs: []string{"--adjustment"}},
	"nohup":   {},
	"stdbuf":  {argOpts: "eio", longArgs: []string{"--error", "--input", "--output"}},
	"sudo": {argOpts: "CDghpRrTtUu", longArgs: []string{"--chdir", "--chroot", "--close-from", "--command-timeout",
		"--group", "--host", "--other-user", "--prompt", "--role", "--type", "--user"}},
	"time":    {argOpts: "fo", longArgs: []string{"--format", "--output"}},
	"timeout": {argOpts: "ks", longArgs: []string{"--kill-after", "--signal"}, skip: 1},
	"xargs": {argOpts: "adEIJLnPRSs", longArgs: []string{"--arg-file", "--delimiter", "--eof", "--max-args",
		"--max-chars", "--max-lines", "--max-procs", "--process-slot-var", "--replace"}},
}

// inner returns the index of the program that the precommand runs, its words starting at j. It marks
// the arguments of its options as data. runs is false when it runs nothing.
func (pc precommand) inner(words []shWord, j int, data map[int]bool) (next int, runs bool) {
	skip := pc.skip
	options := true
	for ; j < len(words); j++ {
		w := words[j].text
		switch {
		case options && w == "--":
			options = false
		case options && strings.HasPrefix(w, "--"):
			if !strings.Contains(w, "=") && contains(pc.longArgs, w) {
				j++
				data[j] = true
			}
		case options && len(w) > 1 && w[0] == '-':
			for k := 1; k < len(w); k++ {
				if strings.IndexByte(pc.noRunOpts, w[k]) >= 0 {
					return 0, false
				}
				if strings.IndexByte(pc.argOpts, w[k]) >= 0 {
					if k == len(w)-1 {
						j++ // the argument is the next word
						data[j] = true
					} else {
						data[j] = true // the argument is the rest of this word
					}
					break
				}
			}
		case pc.assigns && isAssignment(w):
		case skip > 0:
			skip--
			data[j] = true
		default:
			return j, true
		}
	}
	return 0, false
}

func contains(list []string, w string) bool {
	for _, x := range list {
		if x == w {
			return true
		}
	}
	return false
}

// textTools take only text: their operands are never paths.
var textTools = setOf("echo", "printf", "tr", "expr", "basename", "dirname", "true", "false", ":")

// patternSpec describes a program whose first operand is a pattern or a script (grep, sed, awk), unless
// an option gives one, and whose option arguments are patterns, files of patterns, or other text.
type patternSpec struct {
	pats  string // short options whose argument is a pattern or a script
	files string // short options whose argument is a file of patterns or a script file
	args  string // other short options that take an argument
	// long options that take the next word as their argument
	patsLong, filesLong, argsLong []string
	sedInPlace                    bool // BSD sed: `-i ''` and `-i .bak` take the next word as a suffix
	noOperand                     bool // no operand is a pattern (cut)
}

var (
	grepSpec = patternSpec{pats: "e", files: "f", args: "ABCDdm",
		patsLong: []string{"--regexp"}, filesLong: []string{"--file"},
		argsLong: []string{"--after-context", "--before-context", "--context", "--devices", "--directories",
			"--label", "--max-count"}}
	rgSpec = patternSpec{pats: "e", files: "f", args: "ABCEdgjMmrTt",
		patsLong: []string{"--regexp"}, filesLong: []string{"--file"},
		argsLong: []string{"--after-context", "--before-context", "--colors", "--context",
			"--context-separator", "--encoding", "--engine", "--field-match-separator", "--glob", "--iglob",
			"--max-columns", "--max-count", "--max-depth", "--max-filesize", "--path-separator", "--pre",
			"--pre-glob", "--replace", "--sort", "--sortr", "--threads", "--type", "--type-add",
			"--type-not"}}
	sedSpec = patternSpec{pats: "e", files: "f", args: "l",
		patsLong: []string{"--expression"}, filesLong: []string{"--file"}, argsLong: []string{"--line-length"},
		sedInPlace: true}
	awkSpec = patternSpec{files: "f", args: "Fv",
		filesLong: []string{"--file"}, argsLong: []string{"--assign", "--field-separator"}}
	cutSpec = patternSpec{args: "bcdf", noOperand: true,
		argsLong: []string{"--bytes", "--characters", "--delimiter", "--fields"}}
)

var patternTools = map[string]patternSpec{
	"grep": grepSpec, "egrep": grepSpec, "fgrep": grepSpec, "zgrep": grepSpec, "rg": rgSpec,
	"sed": sedSpec, "gsed": sedSpec,
	"awk": awkSpec, "gawk": awkSpec, "mawk": awkSpec, "nawk": awkSpec,
	"cut": cutSpec,
}

// mark marks as data the words of the program at words[i] that are patterns, scripts or other option
// arguments. Files of patterns and the files to read stay paths.
func (s patternSpec) mark(words []shWord, i int, data map[int]bool) {
	given := false // a pattern or a script came with an option
	first := -1    // the first operand
	options := true
	for j := i + 1; j < len(words); j++ {
		w := words[j].text
		switch {
		case options && w == "--":
			options = false
		case options && strings.HasPrefix(w, "--"):
			name, _, hasValue := strings.Cut(w, "=")
			isPat, isFile := contains(s.patsLong, name), contains(s.filesLong, name)
			if isPat || isFile {
				given = true
			}
			if hasValue {
				if !isFile {
					data[j] = true
				}
				continue
			}
			if isPat || isFile || contains(s.argsLong, name) {
				j++
				if !isFile {
					data[j] = true
				}
			}
		case options && s.sedInPlace && w == "-i" && j+1 < len(words) &&
			(words[j+1].text == "" || strings.HasPrefix(words[j+1].text, ".") && !strings.Contains(words[j+1].text, "/")):
			j++
			data[j] = true
		case options && len(w) > 1 && w[0] == '-':
			for k := 1; k < len(w); k++ {
				c := w[k]
				isPat, isFile := strings.IndexByte(s.pats, c) >= 0, strings.IndexByte(s.files, c) >= 0
				if !isPat && !isFile && strings.IndexByte(s.args, c) < 0 {
					continue
				}
				if isPat || isFile {
					given = true
				}
				if k == len(w)-1 {
					j++ // the argument is the next word
					if !isFile {
						data[j] = true
					}
				} else if !isFile {
					data[j] = true // the argument is the rest of this word
				}
				break
			}
		default:
			if first < 0 {
				first = j
			}
		}
	}
	if !given && !s.noOperand && first >= 0 {
		data[first] = true
	}
}

// networkSubcommand reports whether v fetches over the network: git clone, fetch, pull and push;
// pip install (also as python -m pip); npm install, i, add and ci; cargo install, fetch and add;
// go get and install.
func networkSubcommand(v invocation) bool {
	switch {
	case v.name == "git":
		return in(subcommand(v.args, []string{"-C", "-c", "--git-dir", "--work-tree", "--namespace",
			"--config-env", "--super-prefix"}), "clone", "fetch", "pull", "push")
	case v.name == "npm":
		return in(subcommand(v.args, nil), "install", "i", "add", "ci")
	case v.name == "cargo":
		return in(subcommand(v.args, nil), "install", "fetch", "add")
	case v.name == "go":
		return in(subcommand(v.args, nil), "get", "install")
	case versioned(v.name, "pip"):
		return subcommand(v.args, nil) == "install"
	case versioned(v.name, "python"):
		for k, a := range v.args {
			if (a.text == "-m" && k+1 < len(v.args) && versioned(v.args[k+1].text, "pip")) ||
				(strings.HasPrefix(a.text, "-m") && versioned(a.text[2:], "pip")) {
				rest := v.args[k+1:]
				if a.text == "-m" {
					rest = v.args[k+2:]
				}
				return subcommand(rest, nil) == "install"
			}
		}
	}
	return false
}

// subcommand returns the first operand of args: the first word that is no option and no option's
// argument.
func subcommand(args []shWord, argOpts []string) string {
	for k := 0; k < len(args); k++ {
		w := args[k].text
		switch {
		case contains(argOpts, w):
			k++
		case strings.HasPrefix(w, "-") || strings.HasPrefix(w, "+"):
		default:
			return w
		}
	}
	return ""
}

func in(w string, list ...string) bool {
	return w != "" && contains(list, w)
}

// versioned reports whether name is base, perhaps with a version: pip, pip3, python3.12.
func versioned(name, base string) bool {
	rest, ok := strings.CutPrefix(name, base)
	if !ok {
		return false
	}
	for i := 0; i < len(rest); i++ {
		if (rest[i] < '0' || rest[i] > '9') && rest[i] != '.' {
			return false
		}
	}
	return true
}
