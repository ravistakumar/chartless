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
func ScanProof(proof []byte) ProofFindings {
	return ProofFindings{}
}

// TranscriptFindings are what the scan of a transcript found.
type TranscriptFindings struct {
	Network      bool     // a web tool, a URL or a network program (SPEC 6.1)
	OutsideFiles bool     // a path outside the workspace that is not a system program folder (SPEC 6.1)
	Details      []string // at most 5 per kind, not yet cleaned of private details
}

// ScanTranscript scans an attempt's normalized events. workspace is the absolute path of the attempt's
// folder; a path inside it is never outside.
func ScanTranscript(events []transcript.Event, workspace string) TranscriptFindings {
	return TranscriptFindings{}
}
