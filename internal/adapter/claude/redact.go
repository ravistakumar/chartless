// This file is shared: internal/adapter/claude and internal/adapter/codex hold identical copies, but for
// the package line. TestSharedFiles in the claude package checks it. Change both.

package claude

import (
	"bytes"
	"regexp"
)

// redacted replaces every secret the adapter finds in the agent's output.
const redacted = "[redacted]"

// secretPatterns match credentials by their shape: JSON Web Tokens (sign-in services issue them), keys
// of the form sk-… (API keys and some sign-in tokens) and refresh tokens of the form rt_… with 32 or more
// characters after the prefix (the shape is to check in the smoke run). Each starts at a word boundary, so
// that a word such as task-… or sort_… is left alone. A bare account id is a UUID, like the canary GUID
// in every task file, so only its JSON member (secretMember) is replaced.
var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{4,}\.eyJ[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]{4,}`),
	regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`),
	regexp.MustCompile(`\brt_[A-Za-z0-9_-]{32,}`),
}

// secretMember matches the value of a JSON member whose name says it holds a credential, as in a sign-in
// file that an agent prints. The quotes may be escaped, as they are when that JSON sits inside a JSON
// string of the agent's own output. Group 1 is everything before the value.
var secretMember = regexp.MustCompile(`(\\*"(?:access_token|refresh_token|id_token|account_id|api_key|apiKey|OPENAI_API_KEY|token)\\*"\s*:\s*\\*")[^"\\]{8,}`)

// redactor removes secrets from the agent's output: the values it is given (the sign-in token the adapter
// passes on) and anything that looks like a credential.
type redactor struct {
	known [][]byte
}

// newRedactor returns a redactor for the given secret values. Values shorter than 8 bytes are ignored:
// replacing them would damage ordinary text.
func newRedactor(values ...string) *redactor {
	r := &redactor{}
	for _, v := range values {
		if len(v) >= 8 {
			r.known = append(r.known, []byte(v))
		}
	}
	return r
}

// bytes returns a copy of b with every secret replaced.
func (r *redactor) bytes(b []byte) []byte {
	if b == nil {
		return nil
	}
	out := bytes.Clone(b)
	for _, v := range r.known {
		out = bytes.ReplaceAll(out, v, []byte(redacted))
	}
	for _, re := range secretPatterns {
		out = re.ReplaceAll(out, []byte(redacted))
	}
	return secretMember.ReplaceAll(out, []byte("${1}"+redacted))
}

// string returns s with every secret replaced.
func (r *redactor) string(s string) string {
	if s == "" {
		return s
	}
	return string(r.bytes([]byte(s)))
}
