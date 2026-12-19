package upstream

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Manifest maps an upstream path ("antt/lib/src/List.antt", '/' separators, from the upstream root) to the
// sha256 of the file's content, as hex. For a symbolic link it is the hash of what the link resolves to.
type Manifest map[string]string

// ReadManifest reads a manifest file: one "<sha256>  <path>" line per file.
func ReadManifest(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m, err := ParseManifest(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("fix %s or write it again: %w", path, err)
	}
	return m, nil
}

// ParseManifest reads manifest lines. Blank lines are skipped; a path is given once.
func ParseManifest(r io.Reader) (Manifest, error) {
	m := Manifest{}
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		s := sc.Text()
		if strings.TrimSpace(s) == "" {
			continue
		}
		sum, path, ok := strings.Cut(s, "  ")
		if !ok || len(sum) != 64 || !isHex(sum) || path == "" || strings.ContainsAny(path, "\\") || strings.HasPrefix(path, "/") {
			return nil, fmt.Errorf("line %d: want \"<sha256>  <path>\", got %q", n, s)
		}
		if _, dup := m[path]; dup {
			return nil, fmt.Errorf("line %d: %s is listed twice", n, path)
		}
		m[path] = sum
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return m, nil
}

func isHex(s string) bool {
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Format writes the manifest as sorted lines.
func (m Manifest) Format() []byte {
	var b bytes.Buffer
	for _, p := range m.Paths() {
		fmt.Fprintf(&b, "%s  %s\n", m[p], p)
	}
	return b.Bytes()
}

// Paths are the manifest's paths, sorted.
func (m Manifest) Paths() []string {
	ps := make([]string, 0, len(m))
	for p := range m {
		ps = append(ps, p)
	}
	sort.Strings(ps)
	return ps
}

// WriteManifest writes m to path, replacing the file whole.
func WriteManifest(path string, m Manifest) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, m.Format(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// HashFile is the sha256 of the file at path as hex, following symbolic links.
func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Hash builds the manifest of the given upstream paths under root.
func Hash(root string, paths []string) (Manifest, error) {
	m := Manifest{}
	for _, p := range paths {
		sum, err := HashFile(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			return nil, err
		}
		m[p] = sum
	}
	return m, nil
}

// Verify checks the files at the given upstream paths under root against want. Every path in use must be
// listed with its hash, and every listed file must still be there. The error's first line says what to do and
// names the first files that differ.
func Verify(root string, want Manifest, paths []string) error {
	var problems []string
	inUse := map[string]bool{}
	for _, p := range paths {
		inUse[p] = true
		sum, ok := want[p]
		if !ok {
			problems = append(problems, p+" (not listed)")
			continue
		}
		got, err := HashFile(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			problems = append(problems, p+" (missing)")
			continue
		}
		if got != sum {
			problems = append(problems, p+" (changed)")
		}
	}
	for _, p := range want.Paths() {
		if !inUse[p] {
			problems = append(problems, p+" (listed, not in use)")
		}
	}
	if len(problems) == 0 {
		return nil
	}
	sort.Strings(problems)
	shown := problems
	if len(shown) > 5 {
		shown = shown[:5]
	}
	more := ""
	if len(problems) > len(shown) {
		more = fmt.Sprintf(", and %d more", len(problems)-len(shown))
	}
	return fmt.Errorf("delete work/upstream and run make setup again, or, if upstream.lock was changed on purpose, write %s again with chartless prepare --write-manifest: %d upstream file(s) differ from %s: %s%s",
		ManifestFile, len(problems), ManifestFile, strings.Join(shown, ", "), more)
}
