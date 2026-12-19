package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Guard refuses a workspace folder inside a git repository or under the home folder: Claude Code and
// Codex read instruction files from the folders above the one they work in. dir need not exist yet.
// home may be "" to skip that check.
func Guard(dir, home string) error {
	real := resolve(dir)
	if home != "" {
		if h := resolve(home); within(real, h) {
			return fmt.Errorf("set TMPDIR to a folder outside your home folder: the attempt folder %s is inside %s, and agents read instruction files from the folders above theirs", dir, home)
		}
	}
	for d := real; ; {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return fmt.Errorf("set TMPDIR to a folder outside any git repository: the attempt folder %s is inside the repository at %s, and agents read instruction files from the folders above theirs", dir, d)
		}
		parent := filepath.Dir(d)
		if parent == d {
			return nil
		}
		d = parent
	}
}

// resolve returns p with the symbolic links of its nearest existing folder resolved, so that /tmp and
// /private/tmp compare equal. The part of p that does not exist yet is kept as it is.
func resolve(p string) string {
	p = filepath.Clean(p)
	var tail []string
	for {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(append([]string{r}, tail...)...)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return filepath.Join(append([]string{p}, tail...)...)
		}
		tail = append([]string{filepath.Base(p)}, tail...)
		p = parent
	}
}

// within reports whether p is root or lies below it.
func within(p, root string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
