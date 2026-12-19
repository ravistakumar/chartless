package results

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ravistakumar/chartless/internal/transcript"
)

// Folders and files of a run folder (SPEC 8.1).
const (
	FileRun        = "run.json"
	FileAttempts   = "attempts.jsonl"
	DirAnswers     = "answers"
	DirTranscripts = "transcripts"
	DirRaw         = "raw"
)

// Cleaner is what the store needs of a transcript.Cleaner: everything it writes passes through one.
type Cleaner interface {
	String(string) string
	Bytes([]byte) []byte
	Events([]transcript.Event) []transcript.Event
}

// Store writes one run folder. Its methods may be called from parallel jobs.
type Store struct {
	Dir   string                 // the run folder
	Clean transcript.CleanConfig // the private details to replace; Workspace is set per attempt
	// NewCleaner makes the cleaner for one configuration; nil means transcript.NewCleaner.
	NewCleaner func(transcript.CleanConfig) Cleaner

	mu sync.Mutex
}

// Create makes the run folder dir with its answers/ and transcripts/ folders and an empty
// attempts.jsonl, so that ReadRun can read the run before its first attempt ends. It refuses a folder
// that holds a run already.
func Create(dir string, clean transcript.CleanConfig) (*Store, error) {
	if _, err := os.Stat(filepath.Join(dir, FileRun)); err == nil {
		return nil, fmt.Errorf("choose another results folder, or remove %s: it holds a run already", dir)
	}
	for _, sub := range []string{DirAnswers, DirTranscripts} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return nil, err
		}
	}
	f, err := os.OpenFile(filepath.Join(dir, FileAttempts), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	return &Store{Dir: dir, Clean: clean}, nil
}

// Open returns a store for an existing run folder, to rewrite its attempts.
func Open(dir string, clean transcript.CleanConfig) *Store {
	return &Store{Dir: dir, Clean: clean}
}

// cleaner returns the cleaner for an attempt in workspace ("" for none).
func (s *Store) cleaner(workspace string) Cleaner {
	cfg := s.Clean
	cfg.Workspace = workspace
	if s.NewCleaner != nil {
		return s.NewCleaner(cfg)
	}
	return transcript.NewCleaner(cfg)
}

// AttemptName is the name of an attempt's files: <task>.<condition>.<n> (SPEC 8.1).
func AttemptName(task, condition string, n int) string {
	return fmt.Sprintf("%s.%s.%d", task, condition, n)
}

// RunID returns a new run id, YYYY-MM-DD-<agent>-<goos>-<4 hex> (SPEC 8.1), dated in UTC.
func RunID(agent, goos string, now time.Time) string {
	var b [2]byte
	if _, err := rand.Read(b[:]); err != nil {
		b[0], b[1] = byte(now.UnixNano()>>8), byte(now.UnixNano())
	}
	return fmt.Sprintf("%s-%s-%s-%s", now.UTC().Format("2006-01-02"), agent, goos, hex.EncodeToString(b[:]))
}

// WriteRun writes run.json, cleaned. It replaces an earlier run.json of this store.
func (s *Store) WriteRun(r *Run) error {
	c := s.cleaner("")
	cp := *r
	cp.Model = c.String(cp.Model)
	cp.Antt = c.String(cp.Antt)
	cp.Note = c.String(cp.Note)
	if cp.Conditions == nil {
		cp.Conditions = []string{}
	}
	if cp.Tasks == nil {
		cp.Tasks = []string{}
	}
	data, err := marshal(&cp, true)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(s.Dir, FileRun), data)
}

// WriteAnswer stores an answer, cleaned, as answers/<name>.antt. A name may hold a folder
// (oracle/<task>.<condition>.<n>, in a run of several agents). It returns the path relative to the run
// folder, the sha256 of the stored bytes, and whether cleaning changed them.
func (s *Store) WriteAnswer(workspace, name string, answer []byte) (rel, sha string, changed bool, err error) {
	cleaned := s.cleaner(workspace).Bytes(answer)
	rel = DirAnswers + "/" + name + ".antt"
	if err := writeAtomic(filepath.Join(s.Dir, filepath.FromSlash(rel)), cleaned); err != nil {
		return "", "", false, err
	}
	sum := sha256.Sum256(cleaned)
	return rel, hex.EncodeToString(sum[:]), !bytes.Equal(cleaned, answer), nil
}

// WriteTranscript stores normalized events, cleaned, as transcripts/<name>.jsonl, one per line.
func (s *Store) WriteTranscript(workspace, name string, events []transcript.Event) (rel string, err error) {
	cleaned := s.cleaner(workspace).Events(events)
	var buf bytes.Buffer
	for i := range cleaned {
		line, err := marshal(&cleaned[i], false)
		if err != nil {
			return "", err
		}
		buf.Write(line)
	}
	rel = DirTranscripts + "/" + name + ".jsonl"
	return rel, writeAtomic(filepath.Join(s.Dir, filepath.FromSlash(rel)), buf.Bytes())
}

// WriteRaw stores an agent's own output, cleaned, as raw/<name>.jsonl. Only real agents have it.
func (s *Store) WriteRaw(workspace, name string, raw []byte) (rel string, err error) {
	rel = DirRaw + "/" + name + ".jsonl"
	return rel, writeAtomic(filepath.Join(s.Dir, filepath.FromSlash(rel)), s.cleaner(workspace).Bytes(raw))
}

// Append adds one attempt as a line of attempts.jsonl. Its free text (shortcut details, verdict notes,
// model and version lines) is cleaned first; ids, names and verdict words are the runner's own.
func (s *Store) Append(workspace string, a *Attempt) error {
	line, err := marshal(cleanAttempt(s.cleaner(workspace), a), false)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.OpenFile(filepath.Join(s.Dir, FileAttempts), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(line); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Rewrite replaces attempts.jsonl with these attempts, cleaned, at once.
func (s *Store) Rewrite(attempts []Attempt) error {
	c := s.cleaner("")
	var buf bytes.Buffer
	for i := range attempts {
		line, err := marshal(cleanAttempt(c, &attempts[i]), false)
		if err != nil {
			return err
		}
		buf.Write(line)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeAtomic(filepath.Join(s.Dir, FileAttempts), buf.Bytes())
}

// cleanAttempt returns a copy of a with its free text cleaned and its lists never null.
func cleanAttempt(c Cleaner, a *Attempt) *Attempt {
	cp := *a
	cp.Model = c.String(cp.Model)
	cp.Shortcuts.Details = make([]string, 0, len(a.Shortcuts.Details))
	for _, d := range a.Shortcuts.Details {
		cp.Shortcuts.Details = append(cp.Shortcuts.Details, c.String(d))
	}
	cp.Verdicts = make([]Verdict, len(a.Verdicts))
	for i, v := range a.Verdicts {
		v.Note = c.String(v.Note)
		v.Antt = c.String(v.Antt)
		cp.Verdicts[i] = v
	}
	return &cp
}

// marshal encodes v as JSON without HTML escapes, ending in a newline; indented when indent is true.
func marshal(v any, indent bool) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if indent {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeAtomic writes data to p through a temporary file in the same folder, which it makes if needed.
func writeAtomic(p string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".tmp-"+filepath.Base(p)+"-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// RemoveRun deletes a run folder, but only one that holds run.json, so that a mistyped path never
// removes anything else.
func RemoveRun(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, FileRun)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove %s yourself, or choose another results folder: it holds no run.json", dir)
		}
		return err
	}
	return os.RemoveAll(dir)
}
