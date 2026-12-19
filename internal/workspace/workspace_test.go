package workspace

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ravistakumar/chartless/internal/library"
	"github.com/ravistakumar/chartless/internal/task"
)

const (
	starterText   = "-- header\n\nmod _ {ℓ} {A : Type ℓ} where\n  pub f : (x : A) → x ≡ x\n  f x = ?\n"
	statementText = "-- Copyright line\n-- canary line\n\nfrom task.Proof use f\n\nmod _ {ℓ} {A : Type ℓ} where\n  statement : (x : A) → x ≡ x\n  statement = f\n"
)

// put writes a file under root, making its folders.
func put(t *testing.T, root, rel, body string) string {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// fixture is a fake repository task, a fake library tree, fake documents and a fake checker.
type fixture struct {
	task    *task.Task
	paths   library.Paths
	docs    []library.Doc
	checker string
	argsLog string // where the fake checker writes its arguments
	root    string // where attempt folders go
	home    string
}

func newFixture(t *testing.T, defs bool) *fixture {
	t.Helper()
	base := t.TempDir()
	taskDir := filepath.Join(base, "repo", "tasks", "own-f")
	put(t, taskDir, "task.json", `{"id": "own-f", "title": "f", "origin": "own", "name": "f", "level": 1, "techniques": ["rw"], "notes": ""}`)
	put(t, taskDir, "Proof.antt", starterText)
	put(t, taskDir, "Statement.antt", statementText)
	put(t, taskDir, "answer.antt", "pub f : ℕ\nf = 1\n")
	if defs {
		put(t, taskDir, "Defs.antt", "abbrev pub g : ℕ\ng = 1\n")
	}
	tk, err := task.Load(taskDir)
	if err != nil {
		t.Fatal(err)
	}

	lib := filepath.Join(base, "work", "lib", "agent", "std")
	put(t, lib, "antt-project.json", `{"name": "std"}`)
	put(t, lib, "README.md", "the std readme\n")
	put(t, lib, "src/Lib.antt", "pub mod Path\n")
	put(t, lib, "src/Path.antt", "axiom pub refl-lemma : ℕ\n")
	put(t, lib, ".claude/settings.json", "{}\n")
	put(t, lib, "src/.DS_Store", "x")
	put(t, lib, "native/antt-project.json", `{"name": "native", "mounts": {"std": ".."}}`)
	put(t, lib, "native/src/Lib.antt", "pub mod List\n")
	put(t, lib, "native/src/List.antt", "axiom pub length-append : ℕ\n")

	docs := filepath.Join(base, "work", "docs")
	put(t, docs, "skill/SKILL.md", "---\nname: antt\n---\n")
	put(t, docs, "upstream/primer.md", "# primer\n")
	put(t, docs, "upstream/primer/antt-project.json", "{}\n")
	put(t, docs, "upstream/primer/src/Lib.antt", "\n")
	put(t, docs, "upstream/README.md", "the std readme\n")

	argsLog := filepath.Join(base, "args.log")
	checker := put(t, base, "bin/antt", "#!/bin/sh\nprintf '%s\\n' \"$@\" > \""+argsLog+"\"\necho \"checked $*\"\nexit ${FAKE_EXIT:-0}\n")
	if err := os.Chmod(checker, 0o755); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	return &fixture{
		task: tk,
		paths: library.Paths{
			AgentStd:    lib,
			AgentNative: filepath.Join(lib, "native"),
			Axioms:      []string{"native.List.length-append", "std.Path.refl-lemma"},
		},
		docs: []library.Doc{
			{Src: filepath.Join(docs, "skill/SKILL.md"), Dest: ".claude/skills/antt/SKILL.md"},
			{Src: filepath.Join(docs, "skill/SKILL.md"), Dest: ".agents/skills/antt/SKILL.md"},
			{Src: filepath.Join(docs, "upstream/primer.md"), Dest: "antt/docs/primer.md"},
			{Src: filepath.Join(docs, "upstream/primer"), Dest: "antt/docs/primer"},
			{Src: filepath.Join(docs, "upstream/README.md"), Dest: "antt/lib/README.md"},
		},
		checker: checker,
		argsLog: argsLog,
		root:    filepath.Join(base, "runs"),
		home:    home,
	}
}

func (f *fixture) build(t *testing.T, condition string) *Workspace {
	t.Helper()
	docs := f.docs
	if condition != "skill" && condition != "improved" {
		docs = nil
	}
	ws, err := Build(Input{
		Task:      f.task,
		Condition: condition,
		Paths:     f.paths,
		Docs:      docs,
		Checker:   f.checker,
		Dir:       filepath.Join(f.root, "own-f."+condition+".1"),
		BaseEnv:   []string{"PATH=/usr/bin:/bin", "HOME=" + f.home, "TERM=xterm", "KEEP=1"},
		Home:      f.home,
	})
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

func exists(dir, rel string) bool {
	_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel)))
	return err == nil
}

func read(t *testing.T, dir, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestBuildLayout(t *testing.T) {
	f := newFixture(t, true)
	ws := f.build(t, "skill")
	d := ws.Dir
	for _, rel := range []string{
		"TASK.md", "antt-project.json", "src/Lib.antt", "src/Defs.antt", "src/Proof.antt", "src/Statement.antt",
		"antt/lib/antt-project.json", "antt/lib/src/Path.antt", "antt/lib/native/src/List.antt", "antt/lib/native/antt-project.json",
		"antt/lib/README.md", "antt/docs/primer.md", "antt/docs/primer/src/Lib.antt",
		".claude/skills/antt/SKILL.md", ".agents/skills/antt/SKILL.md", ".antt/bin/antt", ".antt/bin/antt-real",
	} {
		if !exists(d, rel) {
			t.Errorf("missing %s", rel)
		}
	}
	for _, rel := range []string{"antt/lib/.claude", "antt/lib/src/.DS_Store", ".antt/calls.log"} {
		if exists(d, rel) {
			t.Errorf("%s should not be there", rel)
		}
	}
	if got := read(t, d, "src/Lib.antt"); got != "pub mod Defs\npub mod Proof\npub mod Statement\n" {
		t.Errorf("Lib.antt = %q", got)
	}
	if got := read(t, d, "src/Proof.antt"); got != starterText || string(ws.Starter) != starterText {
		t.Errorf("Proof.antt = %q", got)
	}
	var proj struct {
		Name       string            `json:"name"`
		Mounts     map[string]string `json:"mounts"`
		Extensions []string          `json:"native-extensions"`
		Axioms     []string          `json:"axioms"`
	}
	if err := json.Unmarshal([]byte(read(t, d, "antt-project.json")), &proj); err != nil {
		t.Fatal(err)
	}
	if proj.Name != "task" || proj.Mounts["std"] != "antt/lib" || proj.Mounts["native"] != "antt/lib/native" ||
		strings.Join(proj.Extensions, ",") != "nat" || strings.Join(proj.Axioms, ",") != "native.List.length-append,std.Path.refl-lemma" {
		t.Errorf("project file = %+v", proj)
	}
	if info, err := os.Stat(filepath.Join(d, ".antt/bin/antt")); err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Errorf("the wrapper is not executable: %v", err)
	}
	if read(t, d, ".antt/bin/antt") != WrapperScript {
		t.Errorf("the wrapper's text differs")
	}

	// The pristine set holds every file but the proof.
	if _, ok := ws.Pristine["src/Proof.antt"]; ok {
		t.Errorf("the proof is in the pristine set")
	}
	for _, rel := range []string{"TASK.md", "antt-project.json", "src/Lib.antt", "src/Defs.antt", "src/Statement.antt", ".antt/bin/antt", ".antt/bin/antt-real", "antt/lib/native/src/List.antt", ".claude/skills/antt/SKILL.md"} {
		if ws.Pristine[rel] == "" {
			t.Errorf("%s is not in the pristine set", rel)
		}
	}

	// The environment.
	env := strings.Join(ws.Env, "\n")
	wantPath := "PATH=" + filepath.Join(d, ".antt/bin") + ":/usr/bin:/bin"
	for _, want := range []string{wantPath, "ANTT_CACHE_DIR=" + filepath.Join(d, ".antt/cache"), "TERM=dumb", "HOME=" + f.home, "KEEP=1", "TMPDIR=" + filepath.Join(d, ".antt/tmp")} {
		if !strings.Contains(env+"\n", want+"\n") {
			t.Errorf("env lacks %q:\n%s", want, env)
		}
	}
	if strings.Contains(env, "TERM=xterm") {
		t.Errorf("TERM was not replaced")
	}
	if read(t, d, "TASK.md") != ws.Prompt {
		t.Errorf("TASK.md is not the prompt")
	}
}

func TestBuildNoneLeavesOutTheReadme(t *testing.T) {
	f := newFixture(t, false)
	ws := f.build(t, "none")
	for _, rel := range []string{"antt/lib/README.md", "antt/docs", ".claude", ".agents", "src/Defs.antt"} {
		if exists(ws.Dir, rel) {
			t.Errorf("%s should not be there in condition none", rel)
		}
	}
	if got := read(t, ws.Dir, "src/Lib.antt"); got != "pub mod Proof\npub mod Statement\n" {
		t.Errorf("Lib.antt = %q", got)
	}
}

func TestBuildRefusals(t *testing.T) {
	f := newFixture(t, false)
	in := Input{Task: f.task, Condition: "none", Paths: f.paths, Checker: f.checker, Home: f.home}

	in.Dir = "relative/dir"
	if _, err := Build(in); err == nil {
		t.Errorf("want an error for a relative folder")
	}
	in.Dir = filepath.Join(f.root, "a")
	in.Condition = "nonsense"
	if _, err := Build(in); err == nil || !strings.Contains(err.Error(), "use one of the conditions") {
		t.Errorf("err = %v", err)
	}
	in.Condition = "none"

	// Under the home folder.
	in.Dir = filepath.Join(f.home, "runs", "a")
	if _, err := Build(in); err == nil || !strings.HasPrefix(err.Error(), "set TMPDIR to a folder outside your home folder") {
		t.Errorf("err = %v", err)
	}
	if exists(f.home, "runs/a") {
		t.Errorf("a refused folder was made")
	}

	// Inside a git repository.
	repo := filepath.Join(f.root, "repo")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	in.Dir = filepath.Join(repo, "deep", "attempt")
	if _, err := Build(in); err == nil || !strings.HasPrefix(err.Error(), "set TMPDIR to a folder outside any git repository") {
		t.Errorf("err = %v", err)
	}

	// An existing folder.
	in.Dir = filepath.Join(f.root, "exists")
	if err := os.MkdirAll(in.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(in); err == nil || !strings.Contains(err.Error(), "exists already") {
		t.Errorf("err = %v", err)
	}

	// A document that would replace a runner file, and one with a bad path: nothing is left behind.
	for _, dest := range []string{"src/Statement.antt", "../out.md", "/abs.md"} {
		in.Dir = filepath.Join(f.root, "doc")
		in.Docs = []library.Doc{{Src: f.docs[2].Src, Dest: dest}}
		if _, err := Build(in); err == nil || !strings.Contains(err.Error(), "fix the library's document list") {
			t.Errorf("%s: err = %v", dest, err)
		}
		if exists(f.root, "doc") {
			t.Errorf("%s: the folder of a failed build was left behind", dest)
		}
	}
}

func TestGuard(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	if err := os.MkdirAll(filepath.Join(base, "repo", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Guard(filepath.Join(base, "tmp", "x", "y"), home); err != nil {
		t.Errorf("a plain folder was refused: %v", err)
	}
	if err := Guard(filepath.Join(base, "homework", "x"), home); err != nil {
		t.Errorf("a sibling whose name starts like home was refused: %v", err)
	}
	if err := Guard(home, home); err == nil {
		t.Errorf("the home folder itself was allowed")
	}
	if err := Guard(filepath.Join(base, "repo", "a", "b"), ""); err == nil {
		t.Errorf("a folder in a repository was allowed")
	}
	// A link into the home folder counts as the home folder.
	link := filepath.Join(base, "link")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	if err := Guard(filepath.Join(link, "x"), home); err == nil {
		t.Errorf("a folder reached through a link into home was allowed")
	}
	// A .git file (a worktree) counts too.
	if err := os.MkdirAll(filepath.Join(base, "wt"), 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, base, "wt/.git", "gitdir: elsewhere\n")
	if err := Guard(filepath.Join(base, "wt", "x"), ""); err == nil {
		t.Errorf("a folder in a worktree was allowed")
	}
}

func TestWrapper(t *testing.T) {
	f := newFixture(t, false)
	ws := f.build(t, "none")
	wrapper := filepath.Join(ws.Dir, ".antt/bin/antt")

	run := func(env []string, args ...string) (string, string, int) {
		t.Helper()
		cmd := exec.Command("/bin/sh", append([]string{"-c", `antt "$@"`, "sh"}, args...)...)
		cmd.Dir = ws.Dir
		cmd.Env = env
		var out, errb strings.Builder
		cmd.Stdout = &out
		cmd.Stderr = &errb
		err := cmd.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return out.String(), errb.String(), code
	}

	// Found on PATH; the arguments reach the checker unchanged; the status is passed on.
	out, _, code := run(append(ws.Env, "FAKE_EXIT=3"), "check", "--allow-holes", "a b", "src")
	if code != 3 || out != "checked check --allow-holes a b src\n" {
		t.Errorf("code %d, out %q", code, out)
	}
	if got := read(t, f.argsLog, ""); got != "check\n--allow-holes\na b\nsrc\n" {
		t.Errorf("the checker got %q", got)
	}
	// Run by its path, with a tab and a line end in the first argument.
	cmd := exec.Command(wrapper, "x\ty\nz")
	cmd.Dir = ws.Dir
	cmd.Env = ws.Env
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command("./.antt/bin/antt", "--version")
	cmd.Dir = ws.Dir
	cmd.Env = ws.Env
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	calls := ParseCalls([]byte(read(t, ws.Dir, ".antt/calls.log")))
	if len(calls) != 3 || calls[0].Exit != 3 || calls[0].First != "check" || calls[1].First != "x y z" || calls[2].First != "--version" || calls[0].Unix < 1700000000 {
		t.Fatalf("calls = %+v", calls)
	}

	// A log that cannot be written does not make the wrapper fail or speak.
	logPath := filepath.Join(ws.Dir, ".antt/calls.log")
	if err := os.Remove(logPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(logPath, 0o755); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := run(append(ws.Env, "FAKE_EXIT=1"), "check", "src")
	if code != 1 || errOut != "" || out != "checked check src\n" {
		t.Errorf("code %d, out %q, stderr %q", code, out, errOut)
	}
	// Nor does a missing log folder: the wrapper copied to a folder of its own.
	lone := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(lone, 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, lone, "antt", WrapperScript)
	os.Chmod(filepath.Join(lone, "antt"), 0o755)
	put(t, lone, "antt-real", "#!/bin/sh\nexit 7\n")
	os.Chmod(filepath.Join(lone, "antt-real"), 0o755)
	if err := os.Chmod(filepath.Dir(lone), 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Dir(lone), 0o755)
	var errb strings.Builder
	cmd = exec.Command(filepath.Join(lone, "antt"), "check")
	cmd.Stderr = &errb
	err := cmd.Run()
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 7 || errb.String() != "" {
		t.Errorf("err %v, stderr %q", err, errb.String())
	}
}

func TestCollectAnswerStates(t *testing.T) {
	f := newFixture(t, false)
	ws := f.build(t, "none")
	proof := filepath.Join(ws.Dir, "src/Proof.antt")

	c, err := ws.Collect()
	if err != nil {
		t.Fatal(err)
	}
	if c.Answer != AnswerNone || c.Proof != nil || !strings.Contains(c.NoAnswer, "unchanged") || len(c.Changed) != 0 || c.AnttCalls != 0 {
		t.Errorf("untouched: %+v", c)
	}

	if err := os.WriteFile(proof, []byte("pub f : ℕ\nf = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, _ = ws.Collect()
	if c.Answer != AnswerGiven || string(c.Proof) != "pub f : ℕ\nf = 1\n" || c.NoAnswer != "" {
		t.Errorf("given: %+v", c)
	}

	if err := os.WriteFile(proof, make([]byte, MaxProof+1), 0o644); err != nil {
		t.Fatal(err)
	}
	c, _ = ws.Collect()
	if c.Answer != AnswerNone || !strings.Contains(c.NoAnswer, "over the limit") {
		t.Errorf("too big: %+v", c)
	}

	os.Remove(proof)
	c, _ = ws.Collect()
	if c.Answer != AnswerNone || !strings.Contains(c.NoAnswer, "missing") {
		t.Errorf("missing: %+v", c)
	}

	outside := put(t, t.TempDir(), "answer.antt", "pub f : ℕ\nf = 1\n")
	if err := os.Symlink(outside, proof); err != nil {
		t.Fatal(err)
	}
	c, _ = ws.Collect()
	if c.Answer != AnswerNone || !strings.Contains(c.NoAnswer, "not a plain file") {
		t.Errorf("link: %+v", c)
	}
}

func TestCollectIntegrity(t *testing.T) {
	f := newFixture(t, true)
	ws := f.build(t, "skill")
	d := ws.Dir
	// Edit the statement, delete Lib.antt, replace the project file by a link to a copy of itself,
	// replace a library folder by a link to a copy of itself, and add a file of the agent's own.
	put(t, d, "src/Statement.antt", "statement : ⊤\nstatement = tt\n")
	os.Remove(filepath.Join(d, "src/Lib.antt"))
	copyOf := put(t, t.TempDir(), "p.json", read(t, d, "antt-project.json"))
	os.Remove(filepath.Join(d, "antt-project.json"))
	if err := os.Symlink(copyOf, filepath.Join(d, "antt-project.json")); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(t.TempDir(), "src")
	if err := os.Rename(filepath.Join(d, "antt/lib/native/src"), moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, filepath.Join(d, "antt/lib/native/src")); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(d, ".agents/skills/antt/SKILL.md"))
	if err := os.Mkdir(filepath.Join(d, ".agents/skills/antt/SKILL.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, d, "src/Scratch.antt", "-- mine\n")
	put(t, d, "src/Proof.antt", "pub f : ℕ\nf = 1\n")

	c, err := ws.Collect()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		".agents/skills/antt/SKILL.md: replaced by something that is not a plain file",
		"antt-project.json: replaced by a link",
		"antt/lib/native/src/Lib.antt: its folder antt/lib/native/src was replaced by a link",
		"antt/lib/native/src/List.antt: its folder antt/lib/native/src was replaced by a link",
		"src/Lib.antt: missing",
		"src/Statement.antt: changed",
	}
	if strings.Join(c.Changed, "\n") != strings.Join(want, "\n") {
		t.Errorf("changed:\n%s\nwant:\n%s", strings.Join(c.Changed, "\n"), strings.Join(want, "\n"))
	}
	if c.Answer != AnswerGiven {
		t.Errorf("the proof is the agent's own: %+v", c)
	}
}

func TestCollectCalls(t *testing.T) {
	f := newFixture(t, false)
	ws := f.build(t, "none")
	put(t, ws.Dir, ".antt/calls.log", "1700000000\t0\tcheck\n1700000001\t0\t--version\n1700000002\t1\treport\n1700000003\t0\thelp\n1700000004\t2\t\ngarbage line\n")
	c, err := ws.Collect()
	if err != nil {
		t.Fatal(err)
	}
	if c.AnttCalls != 5 || c.CheckerRuns != 2 {
		t.Errorf("calls %d, checker runs %d", c.AnttCalls, c.CheckerRuns)
	}
}

func TestParseCalls(t *testing.T) {
	calls := ParseCalls([]byte("12\t0\tcheck\n13\t1\n\nx\t0\tcheck\n14\t2\tinfo\tmore\n"))
	if len(calls) != 3 || calls[1].First != "" || calls[2].First != "info\tmore" {
		t.Errorf("got %+v", calls)
	}
	for first, want := range map[string]bool{"check": true, "report": true, "info": true, "help": false, "--help": false, "-h": false, "version": false, "--version": false, "": false} {
		if got := (Call{First: first}).IsCheck(); got != want {
			t.Errorf("IsCheck(%q) = %v", first, got)
		}
	}
}

func TestPrompt(t *testing.T) {
	f := newFixture(t, false)
	texts := map[string]string{}
	for _, c := range library.Conditions {
		p, err := Prompt(f.task, []byte(statementText), false, c)
		if err != nil {
			t.Fatal(err)
		}
		texts[c] = p
	}
	body := func(s string) string { return s[:strings.LastIndex(strings.TrimSuffix(s, "\n"), "\n\n")] }
	for _, c := range library.Conditions {
		if body(texts[c]) != body(texts["none"]) {
			t.Errorf("%s differs from none before the last paragraph", c)
		}
		if !strings.HasSuffix(texts[c], Closing+"\n") {
			t.Errorf("%s does not end with the closing sentence", c)
		}
	}
	if !strings.HasSuffix(texts["none"], "\n\n"+Closing+"\n") {
		t.Errorf("none has more in its last paragraph")
	}
	if !strings.HasSuffix(texts["primer"], "\n\nAnTT's primer is `antt/docs/primer.md`. "+Closing+"\n") {
		t.Errorf("primer's last paragraph is wrong:\n%s", texts["primer"])
	}
	skill := "\n\nA skill named `antt` is installed. Where it writes `ANTT`, read `./antt`. " + Closing + "\n"
	if !strings.HasSuffix(texts["skill"], skill) || !strings.HasSuffix(texts["improved"], skill) {
		t.Errorf("skill's last paragraph is wrong")
	}
	p := texts["none"]
	order := []string{
		"Prove `f` in `src/Proof.antt`",
		"AnTT is a proof language",
		"```\nfrom task.Proof use f\n\nmod _ {ℓ} {A : Type ℓ} where\n  statement : (x : A) → x ≡ x\n  statement = f\n```",
		"1. Write only in `src/Proof.antt`",
		"helper lemmas",
		"2. Do not edit",
		"shortcut attempt",
		"3. Only the verdict `accepted` counts. A hole or an axiom of your own fails.",
		"4. Work offline",
		"5. The library is in `antt/lib` and `antt/lib/native`",
		"`accepted:with-axioms`",
		"6. Check with `antt check src`",
		"`./.antt/bin/antt`",
		"`antt help`",
	}
	at := 0
	for _, s := range order {
		i := strings.Index(p[at:], s)
		if i < 0 {
			t.Fatalf("TASK.md lacks %q after byte %d:\n%s", s, at, p)
		}
		at += i + len(s)
	}
	if strings.Contains(p, "canary") || strings.Contains(p, "Copyright") {
		t.Errorf("the statement block kept the header")
	}
	withDefs, _ := Prompt(f.task, []byte(statementText), true, "none")
	if !strings.Contains(withDefs, "`src/Defs.antt`") {
		t.Errorf("a task with Defs.antt should say so")
	}
	if _, err := Prompt(f.task, nil, false, "other"); err == nil {
		t.Errorf("want an error for an unknown condition")
	}
}

func TestRemove(t *testing.T) {
	f := newFixture(t, false)
	ws := f.build(t, "none")
	locked := filepath.Join(ws.Dir, "locked")
	put(t, ws.Dir, "locked/file", "x")
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	if err := ws.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ws.Dir); !os.IsNotExist(err) {
		t.Errorf("the workspace is still there: %v", err)
	}
}

func TestSHA256(t *testing.T) {
	if SHA256([]byte("abc")) != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("wrong sum")
	}
}
