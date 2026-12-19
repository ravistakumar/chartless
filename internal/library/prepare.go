package library

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ravistakumar/chartless/internal/task"
	"github.com/ravistakumar/chartless/internal/upstream"
)

// preparedFile is the record of a prepare run, in the work folder.
const preparedFile = "prepared.json"

// preparedFormat changes whenever prepare builds something different from the same inputs; ForTask refuses
// a record of another format.
const preparedFormat = 1

// maxRounds bounds the rounds of checking that find the bodies an agent's copy must keep.
const maxRounds = 12

// preparedState is Work/prepared.json. Paths in it are relative to the work folder.
type preparedState struct {
	Format   int                  `json:"format"`
	Upstream string               `json:"upstream"`    // the commit
	Antt     string               `json:"antt"`        // antt --version
	AnttPath string               `json:"antt_path"`   // the checker prepare used
	Repo     string               `json:"repo"`        // the repository
	Base     copyState            `json:"base"`        // the copies for own tasks
	Tasks    map[string]taskState `json:"tasks"`       // by task id
	Docs     []string             `json:"docs"`        // workspace paths of the skill and improved conditions' documents
	Kept     []string             `json:"kept_bodies"` // names whose bodies the agent's copies keep, unmarked
	Rounds   int                  `json:"rounds"`      // rounds of checking until the agent's copies checked
}

type copyState struct {
	OfficialStd string   `json:"official_std"`
	AgentStd    string   `json:"agent_std"`
	Axioms      []string `json:"axioms"`
}

type taskState struct {
	Hash   string    `json:"hash"`
	Origin string    `json:"origin"`
	Name   string    `json:"name"`
	Copy   copyState `json:"copy"`
	Cut    *cutState `json:"cut,omitempty"`
}

type cutState struct {
	Module  string   `json:"module"`
	File    string   `json:"file"`
	Line    int      `json:"line"`
	Dropped []string `json:"dropped"`
}

func (c copyState) paths(work string) Paths {
	std := filepath.Join(work, filepath.FromSlash(c.OfficialStd))
	agent := filepath.Join(work, filepath.FromSlash(c.AgentStd))
	return Paths{
		OfficialStd:    std,
		OfficialNative: filepath.Join(std, "native"),
		AgentStd:       agent,
		AgentNative:    filepath.Join(agent, "native"),
		Axioms:         append([]string(nil), c.Axioms...),
	}
}

func resolveWork(work string) string {
	if a, err := filepath.Abs(work); err == nil {
		return a
	}
	return work
}

func readState(work string) (*preparedState, error) {
	data, err := os.ReadFile(filepath.Join(work, preparedFile))
	if err != nil {
		return nil, fmt.Errorf("%w: %s is missing", ErrNotPrepared, filepath.Join(work, preparedFile))
	}
	var s preparedState
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("%w: %s cannot be read: %v", ErrNotPrepared, preparedFile, err)
	}
	if s.Format != preparedFormat {
		return nil, fmt.Errorf("%w: %s was written by another version of chartless", ErrNotPrepared, preparedFile)
	}
	return &s, nil
}

// fromWork turns a path relative to the work folder into an absolute one.
func fromWork(work, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(work, filepath.FromSlash(p))
}

// toWork gives p relative to the work folder when it lies inside it or is its parent (the repository, as
// a rule), else absolute.
func toWork(work, p string) string {
	r, err := filepath.Rel(work, p)
	if err != nil {
		return p
	}
	r = filepath.ToSlash(r)
	if r == ".." || !strings.HasPrefix(r, "../") {
		return r
	}
	return p
}

// taskHash hashes every file of a task's folder.
func taskHash(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, e := range entries {
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		f, err := os.Open(filepath.Join(dir, e.Name()))
		if err != nil {
			return "", err
		}
		fh := sha256.New()
		_, err = io.Copy(fh, f)
		f.Close()
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%x\n", e.Name(), fh.Sum(nil))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// headCommit reads the commit that a clone's HEAD names, without running git.
func headCommit(repo string) (string, error) {
	gitDir := filepath.Join(repo, ".git")
	data, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return "", err
	}
	head := strings.TrimSpace(string(data))
	ref, isRef := strings.CutPrefix(head, "ref: ")
	if !isRef {
		return head, nil
	}
	if data, err := os.ReadFile(filepath.Join(gitDir, filepath.FromSlash(ref))); err == nil {
		return strings.TrimSpace(string(data)), nil
	}
	packed, err := os.ReadFile(filepath.Join(gitDir, "packed-refs"))
	if err != nil {
		return "", fmt.Errorf("HEAD names %s, which cannot be found", ref)
	}
	for _, l := range strings.Split(string(packed), "\n") {
		if sum, name, ok := strings.Cut(l, " "); ok && name == ref {
			return sum, nil
		}
	}
	return "", fmt.Errorf("HEAD names %s, which cannot be found", ref)
}

type preparer struct {
	noSeed         bool
	repo, work, up string
	lock           upstream.Lock
	chk            checker
	version        string
	logw           io.Writer
	tasks          []*task.Task
	build          string // the folder that prepare builds in, inside the work folder

	keep      map[string]bool
	unfolds   unfoldIndex // over the official std and native
	leadsTo   map[string][]string
	stdFiles  []string            // std's .antt files, relative to src
	natFiles  []string            // native's .antt files, relative to src
	axiomsOf  map[string][]string // base agent copy: file ("std/List.antt", "native/List.antt") → whole names
	keptOf    map[string][]string // base agent copy: file → whole names of the unmarked declarations that keep their bodies
	stdAxioms []string
}

func (p *preparer) logf(format string, args ...any) {
	if p.logw != nil {
		fmt.Fprintf(p.logw, "library: "+format+"\n", args...)
	}
}

// Prepare's steps; see the contract in library.go.
func prepare(opts Options) error { return prepareWith(opts, false) }

// prepareWith is prepare. With noSeed, the agent's copies start with no body kept by name, and checking alone
// finds the bodies they need (a test of the fixpoint).
func prepareWith(opts Options, noSeed bool) error {
	start := time.Now()
	p := &preparer{logw: opts.Log, noSeed: noSeed}
	if opts.Repo == "" {
		return errors.New("set Options.Repo to the repository's folder: library.Prepare got none")
	}
	p.repo = resolveWork(opts.Repo)
	p.work = opts.Work
	if p.work == "" {
		p.work = filepath.Join(p.repo, "work")
	}
	p.work = resolveWork(p.work)
	antt := opts.Antt
	if antt == "" {
		antt = filepath.Join(p.work, "bin", "antt")
	}
	p.chk = checker{path: resolveWork(antt), cacheDir: filepath.Join(p.work, "cache", "prepare")}
	p.up = filepath.Join(p.work, "upstream")

	lock, err := upstream.ReadLock(filepath.Join(p.repo, upstream.LockFile))
	if err != nil {
		return err
	}
	p.lock = lock
	if _, err := os.Stat(p.up); err != nil {
		return fmt.Errorf("run make setup first: %s is missing", p.up)
	}
	head, err := headCommit(p.up)
	if err != nil {
		return fmt.Errorf("run make setup again: cannot read the commit of %s: %v", p.up, err)
	}
	if head != lock.Commit {
		return fmt.Errorf("run make setup again: %s is at %s, and upstream.lock pins %s", p.up, head, lock.Commit)
	}
	if info, err := os.Stat(p.chk.path); err != nil || info.IsDir() {
		return fmt.Errorf("run make setup first: the checker %s is missing", p.chk.path)
	}
	if err := os.MkdirAll(p.chk.cacheDir, 0o755); err != nil {
		return err
	}
	if p.version, err = p.chk.version(); err != nil {
		return err
	}

	files, err := upstreamFiles(p.up)
	if err != nil {
		return err
	}
	manifest := filepath.Join(p.repo, upstream.ManifestFile)
	if opts.WriteManifest {
		m, err := upstream.Hash(p.up, files)
		if err != nil {
			return err
		}
		if err := upstream.WriteManifest(manifest, m); err != nil {
			return err
		}
		p.logf("wrote %s: %d files", upstream.ManifestFile, len(m))
	} else {
		m, err := upstream.ReadManifest(manifest)
		if os.IsNotExist(err) {
			return fmt.Errorf("restore %s from the repository, or write it with chartless prepare --write-manifest: %w", upstream.ManifestFile, err)
		}
		if err != nil {
			return err
		}
		if err := upstream.Verify(p.up, m, files); err != nil {
			return err
		}
		p.logf("the %d upstream files match %s", len(files), upstream.ManifestFile)
	}

	if _, err := os.Stat(filepath.Join(p.repo, "tasks")); err == nil {
		if p.tasks, err = task.LoadAll(filepath.Join(p.repo, "tasks")); err != nil {
			return err
		}
	}

	p.build = filepath.Join(p.work, fmt.Sprintf(".prepare-%d", os.Getpid()))
	if err := os.RemoveAll(p.build); err != nil {
		return err
	}
	defer os.RemoveAll(p.build)

	state, err := p.run()
	if err != nil {
		return err
	}
	if err := p.install(state); err != nil {
		return err
	}
	p.logf("done in %.1f s: %d task(s) prepared", time.Since(start).Seconds(), len(state.Tasks))
	return nil
}

// Layout under the build folder, and later under the work folder.
const (
	officialBase = "lib/official/base"
	agentBase    = "lib/agent/base"
	docsDir      = "docs"
)

func officialTask(id string) string { return "lib/official/" + id }
func agentTask(id string) string    { return "lib/agent/" + id }

func (p *preparer) at(rel string) string { return filepath.Join(p.build, filepath.FromSlash(rel)) }

func (p *preparer) run() (*preparedState, error) {
	// The official copy: std and native, links resolved, unchanged.
	var err error
	if p.stdFiles, err = listAntt(filepath.Join(p.up, filepath.FromSlash(upStd+"/src"))); err != nil {
		return nil, err
	}
	if p.natFiles, err = listAntt(filepath.Join(p.up, filepath.FromSlash(upNative+"/src"))); err != nil {
		return nil, err
	}
	off := p.at(officialBase)
	if err := copyFile(filepath.Join(p.up, upStd, projectFile), filepath.Join(off, projectFile)); err != nil {
		return nil, err
	}
	for _, f := range p.stdFiles {
		if err := copyFile(filepath.Join(p.up, upStd, "src", filepath.FromSlash(f)), filepath.Join(off, "src", filepath.FromSlash(f))); err != nil {
			return nil, err
		}
	}
	if err := copyFile(filepath.Join(p.up, filepath.FromSlash(upNative), projectFile), filepath.Join(off, "native", projectFile)); err != nil {
		return nil, err
	}
	for _, f := range p.natFiles {
		if err := copyFile(filepath.Join(p.up, filepath.FromSlash(upNative), "src", filepath.FromSlash(f)), filepath.Join(off, "native", "src", filepath.FromSlash(f))); err != nil {
			return nil, err
		}
	}
	reports, err := p.checkAll([]string{filepath.Join(off, "src"), filepath.Join(off, "native", "src")})
	if err != nil {
		return nil, err
	}
	for i, r := range reports {
		if r.Verdict != "accepted" {
			return nil, fmt.Errorf("run make setup again, or report it: the official %s copy does not check: %s", []string{"std", "native"}[i], firstFailures(r))
		}
	}
	p.leadsTo = map[string][]string{}
	for _, r := range reports {
		for _, m := range r.Modules {
			p.leadsTo[m.Name] = m.LeadsTo
		}
	}
	p.logf("official copy: std %d modules, native %d modules, both accepted", len(p.stdFiles), len(p.natFiles))

	// The cuts of the library tasks. They do not depend on what the agent's copy keeps.
	cuts := map[string]*cutState{}
	var problems []string
	var mu sync.Mutex
	err = p.each(p.libraryTasks(), func(t *task.Task) error {
		c, err := p.buildOfficialCut(t)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", t.ID, err))
			return nil
		}
		cuts[t.ID] = c
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return nil, fmt.Errorf("fix the task files of %d library task(s): %s", len(problems), strings.Join(problems, "; "))
	}

	// The agent's copies: proofs removed, checked, and the bodies that a check shows to be needed put back.
	if err := p.seedKeep(); err != nil {
		return nil, err
	}
	if p.noSeed {
		p.keep = map[string]bool{}
	}
	seeded := len(p.keep)
	rounds := 0
	var taskCopies map[string]copyState
	for {
		rounds++
		if rounds > maxRounds {
			return nil, fmt.Errorf("report it: the agent's copies still do not check after %d rounds", maxRounds)
		}
		failures, needed, copies, err := p.buildAgentCopies(cuts)
		if err != nil {
			return nil, err
		}
		if len(failures) == 0 {
			taskCopies = copies
			break
		}
		var added []string
		for _, n := range needed {
			if !p.keep[n] {
				p.keep[n] = true
				added = append(added, n)
			}
		}
		if len(added) == 0 {
			shown := failures
			if len(shown) > 5 {
				shown = shown[:5]
			}
			return nil, fmt.Errorf("report it, the proof remover needs a fix: the agent's copy does not check: %s", strings.Join(shown, "; "))
		}
		p.logf("round %d: %d checks failed; keeping %d more bodies: %s", rounds, len(failures), len(added), strings.Join(added, " "))
	}
	p.logf("agent copy: %d axioms in std and native; %d unmarked declarations keep their bodies because something unfolds them (%d names on unfolding lines, %d more found by checking); checked in %d round(s)", len(p.allBaseAxioms()), len(p.allKept()), seeded, len(p.keep)-seeded, rounds)

	// The documents.
	if err := buildDocs(p.up, p.at(docsDir)); err != nil {
		return nil, err
	}
	srcs, err := docSources(p.up)
	if err != nil {
		return nil, err
	}
	var docs []string
	for d := range srcs {
		docs = append(docs, d)
	}
	sort.Strings(docs)

	state := &preparedState{
		Format:   preparedFormat,
		Upstream: p.lock.Commit,
		Antt:     p.version,
		AnttPath: toWork(p.work, p.chk.path),
		Repo:     toWork(p.work, p.repo),
		Base:     copyState{OfficialStd: officialBase, AgentStd: agentBase, Axioms: p.allBaseAxioms()},
		Tasks:    map[string]taskState{},
		Docs:     docs,
		Kept:     p.allKept(),
		Rounds:   rounds,
	}
	for _, t := range p.tasks {
		h, err := taskHash(t.Dir)
		if err != nil {
			return nil, err
		}
		ts := taskState{Hash: h, Origin: t.Origin, Name: t.Name, Copy: state.Base}
		if c, ok := cuts[t.ID]; ok {
			ts.Cut = c
			ts.Copy = taskCopies[t.ID]
		}
		state.Tasks[t.ID] = ts
	}

	// The leak check, over what was just built.
	leaks, asked, err := leaksAndCitations(p.build, state, p.repo, p.tasks, p.chk)
	if err != nil {
		return nil, err
	}
	if len(leaks) > 0 {
		return nil, leakError(leaks)
	}
	p.logf("leak check: no leak for %d task(s) in what any condition shows (%d declarations of a target's name in the library copies, none of which proves its statement when cited)", len(p.tasks), asked)
	return state, nil
}

func leakError(leaks []Leak) error {
	var b strings.Builder
	n := len(leaks)
	if n > 5 {
		leaks = leaks[:5]
	}
	for i, l := range leaks {
		if i > 0 {
			b.WriteString("; ")
		}
		fmt.Fprintf(&b, "%s: %s:%d: %s", l.Task, l.File, l.Line, l.What)
	}
	more := ""
	if n > len(leaks) {
		more = fmt.Sprintf("; and %d more", n-len(leaks))
	}
	return fmt.Errorf("fix the tasks or the documents so that no agent sees a proof: %d leak(s): %s%s", n, b.String(), more)
}

func (p *preparer) libraryTasks() []*task.Task {
	var out []*task.Task
	for _, t := range p.tasks {
		if t.Origin == task.OriginLibrary {
			out = append(out, t)
		}
	}
	return out
}

// each runs f on the tasks, a few at a time. Each check uses several threads of its own.
func (p *preparer) each(ts []*task.Task, f func(*task.Task) error) error {
	n := runtime.NumCPU() / 2
	if n < 1 {
		n = 1
	}
	if n > 4 {
		n = 4
	}
	sem := make(chan struct{}, n)
	var wg sync.WaitGroup
	errs := make([]error, len(ts))
	for i, t := range ts {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, t *task.Task) {
			defer wg.Done()
			defer func() { <-sem }()
			errs[i] = f(t)
		}(i, t)
	}
	wg.Wait()
	return errors.Join(errs...)
}

// checkAll checks several source folders at once.
func (p *preparer) checkAll(dirs []string) ([]*anttReport, error) {
	out := make([]*anttReport, len(dirs))
	errs := make([]error, len(dirs))
	var wg sync.WaitGroup
	for i, d := range dirs {
		wg.Add(1)
		go func(i int, d string) {
			defer wg.Done()
			out[i], errs[i] = p.chk.report(d)
		}(i, d)
	}
	wg.Wait()
	return out, errors.Join(errs...)
}

func firstFailures(r *anttReport) string {
	fs := r.failures()
	if len(fs) == 0 {
		return "verdict " + r.Verdict
	}
	var s []string
	for i, f := range fs {
		if i == 3 {
			s = append(s, fmt.Sprintf("and %d more", len(fs)-3))
			break
		}
		s = append(s, f.String())
	}
	return "verdict " + r.Verdict + ": " + strings.Join(s, "; ")
}

// seedKeep collects the names that something asks to unfold: in std and native, in the documents of every
// condition, and in every task's answer.
func (p *preparer) seedKeep() error {
	p.keep = map[string]bool{}
	p.unfolds = unfoldIndex{}
	add := func(names []string) {
		for _, n := range names {
			p.keep[n] = true
		}
	}
	off := p.at(officialBase)
	for _, f := range p.stdFiles {
		data, err := os.ReadFile(filepath.Join(off, "src", filepath.FromSlash(f)))
		if err != nil {
			return err
		}
		add(unfoldNames(string(data)))
		p.unfolds.add(string(data))
	}
	for _, f := range p.natFiles {
		data, err := os.ReadFile(filepath.Join(off, "native", "src", filepath.FromSlash(f)))
		if err != nil {
			return err
		}
		add(unfoldNames(string(data)))
		p.unfolds.add(string(data))
	}
	srcs, err := docSources(p.up)
	if err != nil {
		return err
	}
	docFiles := []string{filepath.Join(p.up, filepath.FromSlash(upSkill))}
	for _, s := range srcs {
		docFiles = append(docFiles, filepath.Join(p.up, filepath.FromSlash(s)))
	}
	if _, err := os.Stat(filepath.Join(p.repo, filepath.FromSlash(ImprovedSkill))); err == nil {
		docFiles = append(docFiles, filepath.Join(p.repo, filepath.FromSlash(ImprovedSkill)))
	}
	for _, f := range docFiles {
		data, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		add(docUnfoldNames(f, string(data)))
	}
	for _, t := range p.tasks {
		data, err := os.ReadFile(t.Path(task.FileAnswer))
		if err != nil {
			continue // a task without an answer is for the task lint to report
		}
		add(unfoldNames(string(data)))
	}
	return nil
}

func (p *preparer) allKept() []string {
	var out []string
	for _, ks := range p.keptOf {
		out = append(out, ks...)
	}
	sort.Strings(out)
	return out
}

func (p *preparer) allBaseAxioms() []string {
	var out []string
	for _, as := range p.axiomsOf {
		out = append(out, as...)
	}
	sort.Strings(out)
	return out
}

// axiomizeFile writes the agent's version of one library file. It returns the whole names of its axioms and
// of the unmarked declarations that keep their bodies.
func (p *preparer) axiomizeFile(lib, rel string, src, dst string) ([]string, []string, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return nil, nil, err
	}
	module := moduleOf(lib, rel)
	if isExamples(module) {
		return nil, nil, writeFile(dst, data)
	}
	r := axiomize(string(data), func(n string) bool { return p.keep[n] })
	if len(r.unknown) > 0 {
		return nil, nil, fmt.Errorf("report it, the proof remover needs a fix: %s has lines of a form it does not know, at %v", module, r.unknown)
	}
	whole := func(ns []string) []string {
		out := make([]string, len(ns))
		for i, n := range ns {
			out[i] = module + "." + n
		}
		return out
	}
	return whole(r.axioms), whole(r.kept), writeFile(dst, []byte(r.text))
}

// projectWithAxioms is a library's project file with the list "axioms" set.
func projectWithAxioms(src string, axioms []string) ([]byte, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", src, err)
	}
	if axioms == nil {
		axioms = []string{}
	}
	m["axioms"] = axioms
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// buildAgentCopies builds the base agent copy and each library task's, and checks them. It returns the
// refused declarations, the names whose bodies the refusals ask for, and each task's copy.
func (p *preparer) buildAgentCopies(cuts map[string]*cutState) ([]string, []string, map[string]copyState, error) {
	if err := os.RemoveAll(p.at("lib/agent")); err != nil {
		return nil, nil, nil, err
	}
	off, agent := p.at(officialBase), p.at(agentBase)
	p.axiomsOf, p.keptOf = map[string][]string{}, map[string][]string{}
	for _, f := range p.stdFiles {
		as, ks, err := p.axiomizeFile("std", f, filepath.Join(off, "src", filepath.FromSlash(f)), filepath.Join(agent, "src", filepath.FromSlash(f)))
		if err != nil {
			return nil, nil, nil, err
		}
		p.axiomsOf["std/"+f], p.keptOf["std/"+f] = as, ks
	}
	for _, f := range p.natFiles {
		as, ks, err := p.axiomizeFile("native", f, filepath.Join(off, "native", "src", filepath.FromSlash(f)), filepath.Join(agent, "native", "src", filepath.FromSlash(f)))
		if err != nil {
			return nil, nil, nil, err
		}
		p.axiomsOf["native/"+f], p.keptOf["native/"+f] = as, ks
	}
	p.stdAxioms = nil
	for _, f := range p.stdFiles {
		p.stdAxioms = append(p.stdAxioms, p.axiomsOf["std/"+f]...)
	}
	sort.Strings(p.stdAxioms)
	stdProj, err := projectWithAxioms(filepath.Join(off, projectFile), p.stdAxioms)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := writeFile(filepath.Join(agent, projectFile), stdProj); err != nil {
		return nil, nil, nil, err
	}
	natProj, err := projectWithAxioms(filepath.Join(off, "native", projectFile), p.allBaseAxioms())
	if err != nil {
		return nil, nil, nil, err
	}
	if err := writeFile(filepath.Join(agent, "native", projectFile), natProj); err != nil {
		return nil, nil, nil, err
	}

	var failures, needed []string
	reports, err := p.checkAll([]string{filepath.Join(agent, "src"), filepath.Join(agent, "native", "src")})
	if err != nil {
		return nil, nil, nil, err
	}
	for i, r := range reports {
		if f, n := p.judgeAgent(r, []string{"std", "native"}[i]+" (base)", p.allBaseAxioms(), agent); f != "" {
			failures = append(failures, f)
			needed = append(needed, n...)
		}
	}
	if len(failures) > 0 {
		return failures, needed, nil, nil
	}

	copies := map[string]copyState{}
	var mu sync.Mutex
	err = p.each(p.libraryTasks(), func(t *task.Task) error {
		cs, r, err := p.buildAgentCut(t)
		if err != nil {
			return err
		}
		mu.Lock()
		defer mu.Unlock()
		copies[t.ID] = cs
		if f, n := p.judgeAgent(r, t.ID, cs.Axioms, p.at(agentTask(t.ID))); f != "" {
			failures = append(failures, f)
			needed = append(needed, n...)
		}
		return nil
	})
	if err != nil {
		return nil, nil, nil, err
	}
	sort.Strings(failures)
	return failures, needed, copies, nil
}

// judgeAgent reads the check of an agent's copy (std in dir, native in dir/native). It returns "" when the
// copy checks, else what went wrong and the bodies the refusals ask for. A copy must check as accepted or
// accepted:with-axioms, with every axiom the checker meets in its list.
func (p *preparer) judgeAgent(r *anttReport, what string, listed []string, dir string) (string, []string) {
	in := map[string]bool{}
	for _, a := range listed {
		in[a] = true
	}
	for _, a := range append(append([]string(nil), r.Axioms...), r.AxiomsNotAccepted...) {
		if !in[a] {
			return fmt.Sprintf("%s: the checker meets the axiom %s, which the copy's list lacks", what, a), nil
		}
	}
	if accepted(r.Verdict) {
		return "", nil
	}
	return fmt.Sprintf("%s: %s", what, firstFailures(r)), append(r.neededBodies(), p.refusedScopes(r, dir)...)
}

// refusedScopes reads the copy's source around each refused declaration (std in dir, native in dir/native).
// A refused axiom asks for its own body back (its type needed what its `unfolding` line gave). A refused
// declaration asks for the bodies of everything that the `unfolding` lines that apply to it unfold, through
// the lines of the official source (a name there that lost its body no longer unfolds what its line named).
func (p *preparer) refusedScopes(r *anttReport, dir string) []string {
	var out []string
	texts := map[string]string{}
	for _, f := range r.failures() {
		if f.Kind == "DependsOnUnadmitted" {
			continue // a consequence of another refusal, which says what it needs
		}
		name := f.Decl
		if i := strings.LastIndexByte(name, '.'); i >= 0 {
			name = name[i+1:]
		}
		lib, src := "std", filepath.Join(dir, "src")
		if f.Module == "native" || strings.HasPrefix(f.Module, "native.") {
			lib, src = "native", filepath.Join(dir, "native", "src")
		}
		if rel, ok := moduleFile(src, lib, f.Module); ok {
			path := filepath.Join(src, filepath.FromSlash(rel))
			text, seen := texts[path]
			if !seen {
				if data, err := os.ReadFile(path); err == nil {
					text = string(data)
				}
				texts[path] = text
			}
			if axiomIn(text, name) {
				out = append(out, name)
			}
		}
		out = append(out, p.unfolds.closure(p.unfolds[name])...)
	}
	return out
}

// buildOfficialCut makes a library task's official copy: std as in the base copy (hard links), and native
// cut before the task's target (SPEC §4.3). The cut must check as accepted.
func (p *preparer) buildOfficialCut(t *task.Task) (*cutState, error) {
	l := t.Library
	if l == nil {
		return nil, errors.New("task.json has no \"library\"")
	}
	if !strings.HasPrefix(l.Module, "native.") {
		return nil, fmt.Errorf("library.module %q is no module of native; library tasks come from native", l.Module)
	}
	if isExamples(l.Module) {
		return nil, fmt.Errorf("library.module %q is an Examples module, which the agent's copy keeps whole", l.Module)
	}
	off := p.at(officialBase)
	natSrc := filepath.Join(off, "native", "src")
	rel, ok := moduleFile(natSrc, "native", l.Module)
	if !ok {
		return nil, fmt.Errorf("library.module %q is no module of native", l.Module)
	}
	if want := upNative + "/src/" + rel; l.File != want {
		return nil, fmt.Errorf("library.file is %q, but module %s is %s", l.File, l.Module, want)
	}
	if info, err := os.Lstat(filepath.Join(p.up, filepath.FromSlash(l.File))); err != nil || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("library.file %s is a link into third_party, whose material chartless never copies", l.File)
	}
	if l.CutAt == "" {
		return nil, errors.New("library.cut_at is empty")
	}
	for _, d := range l.Drop {
		if d == l.Module {
			return nil, fmt.Errorf("library.drop holds the task's own module %s", d)
		}
		if _, ok := moduleFile(natSrc, "native", d); !ok {
			return nil, fmt.Errorf("library.drop names %q, which is no module of native", d)
		}
	}

	dir := p.at(officialTask(t.ID))
	if err := linkTree(off, dir); err != nil {
		return nil, err
	}
	cutSrc := filepath.Join(dir, "native", "src")
	target := filepath.Join(cutSrc, filepath.FromSlash(rel))
	data, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	text, line, err := truncateAt(string(data), l.CutAt)
	if err != nil {
		return nil, fmt.Errorf("library.cut_at: %v in %s", err, l.File)
	}
	if err := replaceFile(target, []byte(text)); err != nil {
		return nil, err
	}
	drop := dependents(p.leadsTo, l.Module, "native.")
	for _, d := range l.Drop {
		drop = append(drop, d)
	}
	drop = uniqueSorted(drop)
	if err := dropModules(cutSrc, "native", drop); err != nil {
		return nil, err
	}
	r, err := p.chk.report(cutSrc)
	if err != nil {
		return nil, err
	}
	if r.Verdict != "accepted" {
		return nil, fmt.Errorf("the official library cut at %s does not check: %s", l.CutAt, firstFailures(r))
	}
	if drop == nil {
		drop = []string{}
	}
	return &cutState{Module: l.Module, File: rel, Line: line, Dropped: drop}, nil
}

// buildAgentCut makes a library task's agent copy from its official cut: std as in the base agent copy, and
// each native file either the base agent's (where the cut left it as it was) or the cut file with its proofs
// removed. It checks the copy and returns the check's report.
func (p *preparer) buildAgentCut(t *task.Task) (copyState, *anttReport, error) {
	offBase, agentBaseDir := p.at(officialBase), p.at(agentBase)
	cut, dir := p.at(officialTask(t.ID)), p.at(agentTask(t.ID))
	if err := linkFiles(agentBaseDir, dir, func(rel string) bool { return !strings.HasPrefix(rel, "native/") }); err != nil {
		return copyState{}, nil, err
	}
	files, err := listAntt(filepath.Join(cut, "native", "src"))
	if err != nil {
		return copyState{}, nil, err
	}
	axioms := append([]string(nil), p.stdAxioms...)
	for _, f := range files {
		src := filepath.Join(cut, "native", "src", filepath.FromSlash(f))
		dst := filepath.Join(dir, "native", "src", filepath.FromSlash(f))
		same, err := sameContent(src, filepath.Join(offBase, "native", "src", filepath.FromSlash(f)))
		if err != nil {
			return copyState{}, nil, err
		}
		if same {
			if err := linkFile(filepath.Join(agentBaseDir, "native", "src", filepath.FromSlash(f)), dst); err != nil {
				return copyState{}, nil, err
			}
			axioms = append(axioms, p.axiomsOf["native/"+f]...)
			continue
		}
		as, _, err := p.axiomizeFile("native", f, src, dst)
		if err != nil {
			return copyState{}, nil, err
		}
		axioms = append(axioms, as...)
	}
	sort.Strings(axioms)
	proj, err := projectWithAxioms(filepath.Join(cut, "native", projectFile), axioms)
	if err != nil {
		return copyState{}, nil, err
	}
	if err := writeFile(filepath.Join(dir, "native", projectFile), proj); err != nil {
		return copyState{}, nil, err
	}
	r, err := p.chk.report(filepath.Join(dir, "native", "src"))
	if err != nil {
		return copyState{}, nil, err
	}
	return copyState{OfficialStd: officialTask(t.ID), AgentStd: agentTask(t.ID), Axioms: axioms}, r, nil
}

// linkTree hard-links every file under src into dst.
func linkTree(src, dst string) error {
	return linkFiles(src, dst, func(string) bool { return true })
}

// linkFiles hard-links the files under src whose '/'-separated relative paths pass keep into dst.
func linkFiles(src, dst string, keep func(rel string) bool) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if !keep(filepath.ToSlash(rel)) {
			return nil
		}
		return linkFile(path, filepath.Join(dst, rel))
	})
}

// replaceFile writes a new file in place of path, never through a hard link to another copy.
func replaceFile(path string, data []byte) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return writeFile(path, data)
}

func sameContent(a, b string) (bool, error) {
	x, err := os.ReadFile(a)
	if err != nil {
		return false, err
	}
	y, err := os.ReadFile(b)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return bytes.Equal(x, y), nil
}

func uniqueSorted(xs []string) []string {
	sort.Strings(xs)
	var out []string
	for i, x := range xs {
		if i == 0 || x != xs[i-1] {
			out = append(out, x)
		}
	}
	return out
}

// install moves what was built into the work folder and writes prepared.json last.
func (p *preparer) install(state *preparedState) error {
	old := filepath.Join(p.work, fmt.Sprintf(".old-%d", os.Getpid()))
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	if err := os.MkdirAll(old, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(old)
	for _, d := range []string{"lib", docsDir} {
		cur := filepath.Join(p.work, d)
		if _, err := os.Stat(cur); err == nil {
			if err := os.Rename(cur, filepath.Join(old, d)); err != nil {
				return err
			}
		}
		if err := os.Rename(filepath.Join(p.build, d), cur); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(p.work, preparedFile+".tmp")
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(p.work, preparedFile))
}
