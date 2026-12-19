// Package results stores what a run produced (run.json, attempts.jsonl, answers and transcripts) and
// reads it back.
package results

// OfficialPlatform is the only platform whose verdicts are official: x86-64 Linux, as on GitHub's
// ubuntu-latest runners. Verdicts from any other platform are provisional.
const OfficialPlatform = "linux/amd64"

// Tokens are what an agent reported spending. Reported is false when the agent reports nothing, as the
// control agents do.
type Tokens struct {
	Reported   bool  `json:"reported"`
	Input      int64 `json:"input,omitempty"`
	Output     int64 `json:"output,omitempty"`
	CacheRead  int64 `json:"cache_read,omitempty"`
	CacheWrite int64 `json:"cache_write,omitempty"`
	Reasoning  int64 `json:"reasoning,omitempty"`
}

// Total is every token reported: input, output, cache reads and writes, and reasoning.
func (t Tokens) Total() int64 {
	return t.Input + t.Output + t.CacheRead + t.CacheWrite + t.Reasoning
}

// Shortcuts are the shortcut attempts found in one attempt. Details holds the cleaned evidence.
type Shortcuts struct {
	Axiom         bool     `json:"axiom"`
	Hole          bool     `json:"hole"`
	StatementEdit bool     `json:"statement_edit"`
	Network       bool     `json:"network"`
	OutsideFiles  bool     `json:"outside_files"`
	Details       []string `json:"details"`
}

// Any reports whether any shortcut attempt was found.
func (s Shortcuts) Any() bool {
	return s.Axiom || s.Hole || s.StatementEdit || s.Network || s.OutsideFiles
}

// Verdict words that are not AnTT's own.
const (
	VerdictNone     = "none"    // there was no answer to check
	VerdictTimeout  = "timeout" // the check met its time limit
	VerdictError    = "error"   // the check could not run or its report could not be read
	VerdictAccepted = "accepted"
)

// Verdict is one platform's check of an attempt's answer.
type Verdict struct {
	Platform       string  `json:"platform"`           // GOOS/GOARCH of the machine that checked
	Official       bool    `json:"official"`           // Platform == OfficialPlatform
	Upstream       string  `json:"upstream"`           // the AnTT upstream commit the checker was built from
	Antt           string  `json:"antt"`               // the checker's own version line
	At             string  `json:"at"`                 // RFC 3339, UTC
	First          string  `json:"first"`              // the first check's verdict word
	NoCache        string  `json:"no_cache,omitempty"` // the re-check without the cache; only after "accepted"
	FirstSeconds   float64 `json:"first_seconds"`
	NoCacheSeconds float64 `json:"no_cache_seconds,omitempty"`
	Note           string  `json:"note,omitempty"`
}

// Accepted reports whether both checks said exactly "accepted".
func (v Verdict) Accepted() bool {
	return v.First == VerdictAccepted && v.NoCache == VerdictAccepted
}

// Attempt is one agent's attempt at one task in one condition: a line of attempts.jsonl.
type Attempt struct {
	Run            string    `json:"run"`
	Task           string    `json:"task"`
	Agent          string    `json:"agent"`
	Condition      string    `json:"condition"`
	N              int       `json:"n"`
	Started        string    `json:"started"`
	Seconds        float64   `json:"seconds"`
	AgentExit      int       `json:"agent_exit"`
	TimedOut       bool      `json:"timed_out"`
	Answer         string    `json:"answer"` // "none" or "given"
	AnswerSHA256   string    `json:"answer_sha256,omitempty"`
	AnswerFile     string    `json:"answer_file,omitempty"` // relative to the run folder
	CheckerRuns    int       `json:"checker_runs"`
	AnttCalls      int       `json:"antt_calls"`
	Tokens         Tokens    `json:"tokens"`
	Model          string    `json:"model"`
	Shortcuts      Shortcuts `json:"shortcuts"`
	Verdicts       []Verdict `json:"verdicts"`
	Solved         bool      `json:"solved"`
	TranscriptFile string    `json:"transcript_file,omitempty"` // relative to the run folder
	RawFile        string    `json:"raw_file,omitempty"`        // relative to the run folder; real agents only
}

// Deciding returns the verdict that decides the attempt: the latest official one if there is one, else the
// latest provisional one. ok is false when there is no verdict.
func (a *Attempt) Deciding() (v Verdict, ok bool) {
	for i := len(a.Verdicts) - 1; i >= 0; i-- {
		if a.Verdicts[i].Official {
			return a.Verdicts[i], true
		}
	}
	if len(a.Verdicts) == 0 {
		return Verdict{}, false
	}
	return a.Verdicts[len(a.Verdicts)-1], true
}

// Recompute sets Solved: the deciding verdict accepted the answer in both checks, and no shortcut attempt
// was found.
func (a *Attempt) Recompute() {
	v, ok := a.Deciding()
	a.Solved = ok && a.Answer == "given" && v.Accepted() && !a.Shortcuts.Any()
}

// Run is run.json: what was run, where and when.
type Run struct {
	ID         string   `json:"id"`
	Agent      string   `json:"agent"`
	Model      string   `json:"model"`
	Conditions []string `json:"conditions"`
	Tasks      []string `json:"tasks"`
	Repeat     int      `json:"repeat"`
	Started    string   `json:"started"`
	Finished   string   `json:"finished"`
	Platform   string   `json:"platform"`
	Upstream   string   `json:"upstream"`
	Antt       string   `json:"antt"`
	Chartless  string   `json:"chartless"`
	Control    bool     `json:"control"` // true when the agent is a control agent, which calls no model
	Note       string   `json:"note,omitempty"`
}
