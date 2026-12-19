// Package transcript holds the normalized record of what an agent did in one attempt, and cleans it of
// private details before anything is written under results/.
package transcript

// Event kinds.
const (
	KindTool    = "tool"    // the agent used a tool: a shell command, a file read or write, a web tool
	KindMessage = "message" // the agent said something
	KindResult  = "result"  // the agent's final report
	KindError   = "error"   // the agent or its adapter met an error
)

// Event is one step of an attempt, normalized across agents. Adapters and control agents fill the fields
// that apply and leave the rest empty.
type Event struct {
	T       float64 `json:"t"`                 // seconds since the attempt began
	Kind    string  `json:"kind"`              // one of the Kind constants
	Tool    string  `json:"tool,omitempty"`    // "Bash", "Read", "Write", "Edit", "Glob", "Grep", "WebFetch", …
	Command string  `json:"command,omitempty"` // the shell command line, for command tools
	Path    string  `json:"path,omitempty"`    // the file path, for file tools
	URL     string  `json:"url,omitempty"`     // for web tools
	Query   string  `json:"query,omitempty"`   // for search tools
	Exit    *int    `json:"exit,omitempty"`    // a command's exit status, when known
	Text    string  `json:"text,omitempty"`    // message text, cut to MaxText bytes
}

// MaxText is the most bytes of message text an Event keeps.
const MaxText = 2000
