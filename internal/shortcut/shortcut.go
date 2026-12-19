// Package shortcut finds shortcut attempts: an axiom or a hole in the agent's answer (a static scan of its
// proof file), and network use or file access outside the workspace (a scan of its transcript).
//
// This file is the contract between the shortcut package and its callers. Its exported names and their
// meaning are fixed; their bodies are the shortcut package's own.
package shortcut

import "github.com/ravistakumar/chartless/internal/transcript"

// ProofFindings are what the static scan of a proof file found.
type ProofFindings struct {
	Axiom   bool     // a declaration marked `axiom`
	Hole    bool     // a hole: `?`, `?name` or `{!` used as a term
	Details []string // one short line per finding, with its line number
}

// ScanProof scans the text of an agent's Proof.antt with comments removed (SPEC 6, step 4).
//
// It reads the text as AnTT's lexer does: comments, quoted texts and byte literals hide what they hold,
// and a `?` inside a name (`get_elem?`) is part of the name. It flags the holes of an untouched starter
// too: the caller counts a hole only in a given answer. Details keeps the first 5 findings of each kind.
func ScanProof(proof []byte) ProofFindings {
	return scanProof(string(proof))
}

// TranscriptFindings are what the scan of a transcript found.
type TranscriptFindings struct {
	Network      bool     // a web tool, a URL or a network program (SPEC 6.1)
	OutsideFiles bool     // a path outside the workspace that is not a system program folder (SPEC 6.1)
	Details      []string // at most 5 per kind, not yet cleaned of private details
}

// ScanTranscript scans an attempt's normalized events. workspace is the absolute path of the attempt's
// folder; a path inside it is never outside.
//
// It reads only tool events: their tool names, URLs, queries, file paths and command lines. A command
// line is read as a shell would cut it (quotes, `;`, `&&`, `||`, pipes, substitutions, `sh -c`), not
// run or expanded. Paths are compared as written: `/private/var` and `/var` are the same folder, and
// relative paths are taken from the workspace (or from the folder a `cd` moved to).
func ScanTranscript(events []transcript.Event, workspace string) TranscriptFindings {
	return scanTranscript(events, workspace)
}
