package results

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ravistakumar/chartless/internal/transcript"
)

// fakeCleaner replaces every private value of its configuration with its placeholder, longest first, as
// the real cleaner will. It stands in for transcript.Cleaner in these tests.
type fakeCleaner struct{ pairs [][2]string }

func newFakeCleaner(cfg transcript.CleanConfig) Cleaner {
	var pairs [][2]string
	for _, p := range [][2]string{{cfg.Workspace, "$TASK"}, {cfg.Repo, "$REPO"}, {cfg.Work, "$WORK"}, {cfg.TmpDir, "$TMP"}, {cfg.Home, "~"}, {cfg.User, "$USER"}} {
		if p[0] != "" {
			pairs = append(pairs, p)
		}
	}
	return &fakeCleaner{pairs: pairs}
}

func (c *fakeCleaner) String(s string) string {
	for _, p := range c.pairs {
		s = strings.ReplaceAll(s, p[0], p[1])
	}
	return s
}

func (c *fakeCleaner) Bytes(b []byte) []byte { return []byte(c.String(string(b))) }

func (c *fakeCleaner) Events(events []transcript.Event) []transcript.Event {
	out := make([]transcript.Event, len(events))
	for i, e := range events {
		e.Text = c.String(e.Text)
		e.Path = c.String(e.Path)
		e.Command = c.String(e.Command)
		out[i] = e
	}
	return out
}

func newStore(t *testing.T) (*Store, transcript.CleanConfig) {
	t.Helper()
	base := t.TempDir()
	cfg := transcript.CleanConfig{
		Repo:   filepath.Join(base, "repo"),
		Work:   filepath.Join(base, "repo", "work"),
		TmpDir: filepath.Join(base, "tmp"),
		Home:   filepath.Join("/", "Users", "alice"),
		User:   "alice",
	}
	s, err := Create(filepath.Join(base, "results", "run-1"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	s.NewCleaner = newFakeCleaner
	return s, cfg
}

func TestCreateRefusesARun(t *testing.T) {
	s, cfg := newStore(t)
	for _, sub := range []string{DirAnswers, DirTranscripts} {
		if info, err := os.Stat(filepath.Join(s.Dir, sub)); err != nil || !info.IsDir() {
			t.Errorf("%s: %v", sub, err)
		}
	}
	if err := s.WriteRun(&Run{ID: "run-1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(s.Dir, cfg); err == nil || !strings.HasPrefix(err.Error(), "choose another results folder") {
		t.Errorf("err = %v", err)
	}
}

func TestWriteRunCleans(t *testing.T) {
	s, cfg := newStore(t)
	r := &Run{
		ID: "2026-12-19-oracle-darwin-ab12", Agent: "oracle", Repeat: 1, Started: "2026-12-19T10:00:00Z",
		Platform: "darwin/arm64", Antt: "antt 0.0.0 (built in " + cfg.Home + "/x)", Note: "made by " + cfg.User, Control: true,
	}
	if err := s.WriteRun(r); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(s.Dir, FileRun))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Contains(text, cfg.Home) || strings.Contains(text, "alice") || !strings.Contains(text, "(built in ~/x)") || !strings.Contains(text, `"conditions": []`) {
		t.Errorf("run.json:\n%s", text)
	}
	got, attempts, err := ReadRun(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != r.ID || !got.Control || got.Note != "made by $USER" || len(attempts) != 0 {
		t.Errorf("read back %+v", got)
	}
	if r.Note != "made by alice" {
		t.Errorf("WriteRun changed its argument")
	}
	// No temporary files are left.
	entries, _ := os.ReadDir(s.Dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Errorf("left behind: %s", e.Name())
		}
	}
}

func TestWriteAnswer(t *testing.T) {
	s, cfg := newStore(t)
	ws := filepath.Join(cfg.TmpDir, "chartless-runs", "r", "own-f.none.1")
	rel, sum, changed, err := s.WriteAnswer(ws, AttemptName("own-f", "none", 1), []byte("-- from "+ws+"/src\npub f : ℕ\nf = 1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if rel != "answers/own-f.none.1.antt" || !changed {
		t.Errorf("rel %q changed %v", rel, changed)
	}
	data, _ := os.ReadFile(filepath.Join(s.Dir, rel))
	if string(data) != "-- from $TASK/src\npub f : ℕ\nf = 1\n" {
		t.Errorf("stored %q", data)
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(sum) || sum == "" {
		t.Errorf("sum %q", sum)
	}
	_, sum2, changed2, _ := s.WriteAnswer(ws, "plain", []byte("-- from $TASK/src\npub f : ℕ\nf = 1\n"))
	if sum2 != sum || changed2 {
		t.Errorf("the sum is not over the stored bytes, or a clean answer was marked changed")
	}
}

func TestWriteTranscriptAndRaw(t *testing.T) {
	s, cfg := newStore(t)
	ws := filepath.Join(cfg.TmpDir, "w")
	zero := 0
	events := []transcript.Event{
		{Kind: transcript.KindTool, Tool: "Bash", Command: "cd " + ws + " && antt check src", Exit: &zero},
		{Kind: transcript.KindTool, Tool: "Read", Path: cfg.Repo + "/tasks/own-f/answer.antt"},
	}
	rel, err := s.WriteTranscript(ws, "own-f.none.1", events)
	if err != nil {
		t.Fatal(err)
	}
	if rel != "transcripts/own-f.none.1.jsonl" {
		t.Errorf("rel %q", rel)
	}
	f, err := os.Open(filepath.Join(s.Dir, rel))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var got []transcript.Event
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e transcript.Event
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		got = append(got, e)
	}
	if len(got) != 2 || got[0].Command != "cd $TASK && antt check src" || got[0].Exit == nil || *got[0].Exit != 0 || got[1].Path != "$REPO/tasks/own-f/answer.antt" {
		t.Errorf("events %+v", got)
	}

	rawRel, err := s.WriteRaw(ws, "own-f.none.1", []byte(`{"cwd":"`+ws+`"}`+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(s.Dir, rawRel))
	if rawRel != "raw/own-f.none.1.jsonl" || string(data) != `{"cwd":"$TASK"}`+"\n" {
		t.Errorf("raw %q: %q", rawRel, data)
	}

	// An attempt without events still gets a file, empty.
	rel, err = s.WriteTranscript(ws, "empty", nil)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(s.Dir, rel)); err != nil || len(data) != 0 {
		t.Errorf("empty transcript: %q %v", data, err)
	}
}

func attempt(task string, n int) *Attempt {
	return &Attempt{
		Run: "run-1", Task: task, Agent: "oracle", Condition: "none", N: n, Answer: "given",
		Shortcuts: Shortcuts{Details: nil},
		Verdicts:  []Verdict{{Platform: "darwin/arm64", First: "accepted", NoCache: "accepted"}},
	}
}

func TestAppendInParallel(t *testing.T) {
	s, _ := newStore(t)
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			a := attempt(fmt.Sprintf("own-t%02d", i), 1)
			a.Shortcuts.Details = []string{strings.Repeat("x", 5000)}
			if err := s.Append("", a); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	data, err := os.ReadFile(filepath.Join(s.Dir, FileAttempts))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 64 {
		t.Fatalf("%d lines", len(lines))
	}
	seen := map[string]bool{}
	for _, line := range lines {
		var a Attempt
		if err := json.Unmarshal([]byte(line), &a); err != nil {
			t.Fatalf("a torn line: %v", err)
		}
		seen[a.Task] = true
	}
	if len(seen) != 64 {
		t.Errorf("%d distinct attempts", len(seen))
	}
}

func TestAppendCleansFreeText(t *testing.T) {
	s, cfg := newStore(t)
	ws := filepath.Join(cfg.TmpDir, "w")
	a := attempt("own-f", 1)
	a.Shortcuts.OutsideFiles = true
	a.Shortcuts.Details = []string{"read " + cfg.Repo + "/tasks/own-f/answer.antt", "wrote " + ws + "/x"}
	a.Verdicts[0].Note = "checker said " + cfg.Home + "/y"
	a.Model = "model in " + cfg.Home
	if err := s.Append(ws, a); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(s.Dir, FileAttempts))
	text := string(data)
	for _, private := range []string{cfg.Repo, cfg.Home, ws} {
		if strings.Contains(text, private) {
			t.Errorf("%s left in %s", private, text)
		}
	}
	for _, want := range []string{"$REPO/tasks/own-f/answer.antt", "$TASK/x", "~/y"} {
		if !strings.Contains(text, want) {
			t.Errorf("want %q in %s", want, text)
		}
	}
	if a.Shortcuts.Details[0] != "read "+cfg.Repo+"/tasks/own-f/answer.antt" {
		t.Errorf("Append changed its argument")
	}
	// Lists are never null.
	b := attempt("own-g", 1)
	if err := s.Append("", b); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(filepath.Join(s.Dir, FileAttempts))
	if strings.Contains(string(data), `"details":null`) {
		t.Errorf("null details: %s", data)
	}
}

func TestRewrite(t *testing.T) {
	s, _ := newStore(t)
	for i := 1; i <= 3; i++ {
		if err := s.Append("", attempt("own-f", i)); err != nil {
			t.Fatal(err)
		}
	}
	keep := []Attempt{*attempt("own-f", 2)}
	keep[0].Verdicts = append(keep[0].Verdicts, Verdict{Platform: "linux/amd64", Official: true, First: "accepted", NoCache: "accepted"})
	if err := s.Rewrite(keep); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(s.Dir, FileAttempts))
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], `"linux/amd64"`) {
		t.Errorf("after rewrite:\n%s", data)
	}
}

func TestRunID(t *testing.T) {
	now := time.Date(2026, 12, 19, 23, 30, 0, 0, time.FixedZone("x", -5*3600))
	id := RunID("claude-code", "darwin", now)
	if !regexp.MustCompile(`^2026-12-20-claude-code-darwin-[0-9a-f]{4}$`).MatchString(id) {
		t.Errorf("id %q", id)
	}
	if AttemptName("own-f", "skill", 3) != "own-f.skill.3" {
		t.Errorf("attempt name")
	}
}

func TestRemoveRun(t *testing.T) {
	s, _ := newStore(t)
	if err := RemoveRun(s.Dir); err == nil || !strings.HasPrefix(err.Error(), "remove ") {
		t.Errorf("a folder without run.json was removed: %v", err)
	}
	if err := s.WriteRun(&Run{ID: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := RemoveRun(s.Dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Dir); !os.IsNotExist(err) {
		t.Errorf("still there")
	}
}

func TestNamesWithAFolder(t *testing.T) {
	s, _ := newStore(t)
	rel, _, _, err := s.WriteAnswer("", "oracle/own-f.none.1", []byte("x\n"))
	if err != nil || rel != "answers/oracle/own-f.none.1.antt" {
		t.Fatalf("rel %q err %v", rel, err)
	}
	rel, err = s.WriteTranscript("", "oracle/own-f.none.1", nil)
	if err != nil || rel != "transcripts/oracle/own-f.none.1.jsonl" {
		t.Fatalf("rel %q err %v", rel, err)
	}
	for _, p := range []string{"answers/oracle/own-f.none.1.antt", "transcripts/oracle/own-f.none.1.jsonl"} {
		if _, err := os.Stat(filepath.Join(s.Dir, p)); err != nil {
			t.Error(err)
		}
	}
}
