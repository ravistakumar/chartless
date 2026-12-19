// Package upstream reads upstream.lock, which pins the AnTT sources that chartless builds on, and
// upstream.sha256, the hashes of the upstream files that chartless uses.
package upstream

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// LockFile and ManifestFile are the names of the two files at the repository's root.
const (
	LockFile     = "upstream.lock"
	ManifestFile = "upstream.sha256"
)

// Lock is what upstream.lock pins.
type Lock struct {
	URL       string // the upstream repository
	Commit    string // the full commit id, 40 hex digits
	Toolchain string // the Rust toolchain that builds AnTT at that commit
}

var commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// ReadLock reads and checks the lock file at path.
func ReadLock(path string) (Lock, error) {
	f, err := os.Open(path)
	if err != nil {
		return Lock{}, fmt.Errorf("restore %s from the repository: %w", path, err)
	}
	defer f.Close()
	l, err := ParseLock(f)
	if err != nil {
		return Lock{}, fmt.Errorf("fix %s: %w", path, err)
	}
	return l, nil
}

// ParseLock reads lock lines: "key value", with blank lines and lines that begin with '#' left out.
// The keys url, commit and toolchain are required, each once; no other key is allowed.
func ParseLock(r io.Reader) (Lock, error) {
	var l Lock
	seen := map[string]bool{}
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		s := strings.TrimSpace(sc.Text())
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		fields := strings.Fields(s)
		if len(fields) != 2 {
			return Lock{}, fmt.Errorf("line %d: want \"key value\", got %q", n, s)
		}
		key, val := fields[0], fields[1]
		if seen[key] {
			return Lock{}, fmt.Errorf("line %d: %s is given twice", n, key)
		}
		seen[key] = true
		switch key {
		case "url":
			l.URL = val
		case "commit":
			l.Commit = val
		case "toolchain":
			l.Toolchain = val
		default:
			return Lock{}, fmt.Errorf("line %d: unknown key %q (want url, commit or toolchain)", n, key)
		}
	}
	if err := sc.Err(); err != nil {
		return Lock{}, err
	}
	for _, k := range []string{"url", "commit", "toolchain"} {
		if !seen[k] {
			return Lock{}, fmt.Errorf("the key %s is missing", k)
		}
	}
	if !commitPattern.MatchString(l.Commit) {
		return Lock{}, fmt.Errorf("commit %q is not 40 lowercase hex digits", l.Commit)
	}
	return l, nil
}

// Short is the commit's first seven digits.
func (l Lock) Short() string {
	if len(l.Commit) < 7 {
		return l.Commit
	}
	return l.Commit[:7]
}
