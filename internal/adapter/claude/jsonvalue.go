// This file is shared: internal/adapter/claude and internal/adapter/codex hold identical copies, but for
// the package line. TestSharedFiles in the claude package checks it. Change both.

package claude

import (
	"encoding/json"
	"fmt"

	"github.com/ravistakumar/chartless/internal/transcript"
)

// The agents' output formats are not all settled by their documentation, so the parsers read each value
// leniently: a value of an unexpected type reads as empty, never as an error.

// jstr returns raw as a string, or "" when it is not a JSON string.
func jstr(raw json.RawMessage) string {
	var s string
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// jbool reports whether raw is the JSON value true.
func jbool(raw json.RawMessage) bool {
	var b bool
	return len(raw) > 0 && json.Unmarshal(raw, &b) == nil && b
}

// jobject returns raw as an object, also when the object was sent as a JSON string; nil otherwise.
func jobject(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) == nil {
		return m
	}
	if s := jstr(raw); s != "" && json.Unmarshal([]byte(s), &m) == nil {
		return m
	}
	return nil
}

// str returns the first of m's keys that holds a non-empty string.
func str(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// object returns the first of m's keys that holds an object, also one sent as a JSON string.
func object(m map[string]any, keys ...string) map[string]any {
	for _, k := range keys {
		switch v := m[k].(type) {
		case map[string]any:
			return v
		case string:
			var o map[string]any
			if json.Unmarshal([]byte(v), &o) == nil {
				return o
			}
		}
	}
	return nil
}

// num returns the first of m's keys that holds a number, or 0.
func num(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		if f, ok := m[k].(float64); ok {
			return int64(f)
		}
	}
	return 0
}

// intPtr returns the first of m's keys that holds a number, or nil.
func intPtr(m map[string]any, keys ...string) *int {
	for _, k := range keys {
		if f, ok := m[k].(float64); ok {
			v := int(f)
			return &v
		}
	}
	return nil
}

// malformedEvent says that a line of the agent's output could not be read.
func malformedEvent(t float64, line int) transcript.Event {
	return transcript.Event{
		T:    t,
		Kind: transcript.KindError,
		Text: fmt.Sprintf("line %d of the agent's output is not a JSON object: it is kept in the raw output and skipped here", line),
	}
}
