package library

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Upstream paths that chartless uses, from the upstream root.
const (
	upStd       = "antt/lib"
	upNative    = "antt/lib/native"
	upDocs      = "antt/docs"
	upSkill     = "skills/antt/SKILL.md"
	projectFile = "antt-project.json"
)

// primerPages are the documents of the skill and improved conditions (SPEC §5.1), in antt/docs.
var primerPages = []string{
	"primer.md", "primer-language.md", "primer-goals.md", "primer-tactics.md", "primer-cubes.md",
	"primer-pitfalls.md", "slow-checks.md", "what-accepted-says.md",
}

// listAntt lists the .antt files under dir, following symbolic links, as '/'-separated paths relative to
// dir, sorted. Files and folders whose names begin with '.' are left out.
func listAntt(dir string) ([]string, error) {
	var out []string
	var walk func(rel string) error
	walk = func(rel string) error {
		entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			r := path.Join(rel, name)
			info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(r)))
			if err != nil {
				return err
			}
			if info.IsDir() {
				if err := walk(r); err != nil {
					return err
				}
				continue
			}
			if info.Mode().IsRegular() && strings.HasSuffix(name, ".antt") {
				out = append(out, r)
			}
		}
		return nil
	}
	if err := walk(""); err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}

// upstreamFiles lists every upstream file that prepare uses, from the upstream root.
func upstreamFiles(up string) ([]string, error) {
	var out []string
	add := func(p string) error {
		if _, err := os.Stat(filepath.Join(up, filepath.FromSlash(p))); err != nil {
			return fmt.Errorf("run make setup again: the upstream file %s is missing: %w", p, err)
		}
		out = append(out, p)
		return nil
	}
	for _, p := range []string{upStd + "/" + projectFile, upStd + "/README.md", upNative + "/" + projectFile, upSkill, upDocs + "/primer/" + projectFile} {
		if err := add(p); err != nil {
			return nil, err
		}
	}
	for _, pg := range primerPages {
		if err := add(upDocs + "/" + pg); err != nil {
			return nil, err
		}
	}
	for _, d := range []string{upStd + "/src", upNative + "/src", upDocs + "/primer/src"} {
		fs, err := listAntt(filepath.Join(up, filepath.FromSlash(d)))
		if err != nil {
			return nil, fmt.Errorf("run make setup again: cannot read upstream %s: %w", d, err)
		}
		if len(fs) == 0 {
			return nil, fmt.Errorf("run make setup again: upstream %s holds no .antt file", d)
		}
		for _, f := range fs {
			out = append(out, d+"/"+f)
		}
	}
	sort.Strings(out)
	return out, nil
}

// copyFile copies src (following links) to dst, creating dst's folder.
func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// linkFile makes dst a hard link to src, or a copy where a link cannot be made.
func linkFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	return copyFile(src, dst)
}

func writeFile(dst string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

// moduleOf names the module of a library file: lib "native" and file "Int/Defs.antt" give native.Int.Defs;
// "Lib.antt" gives the library's root, "Int/Lib.antt" gives native.Int.
func moduleOf(lib, rel string) string {
	rel = strings.TrimSuffix(rel, ".antt")
	parts := strings.Split(rel, "/")
	if parts[len(parts)-1] == "Lib" {
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 0 {
		return lib
	}
	return lib + "." + strings.Join(parts, ".")
}

// moduleFile is the file of a module under a library's src, by the module's name: native.Int.Defs gives
// Int/Defs.antt, or Int/Defs/Lib.antt where that is the file that exists.
func moduleFile(src, lib, module string) (string, bool) {
	if module == lib {
		return "Lib.antt", true
	}
	if !strings.HasPrefix(module, lib+".") {
		return "", false
	}
	rel := strings.ReplaceAll(strings.TrimPrefix(module, lib+"."), ".", "/")
	for _, f := range []string{rel + ".antt", rel + "/Lib.antt"} {
		if info, err := os.Stat(filepath.Join(src, filepath.FromSlash(f))); err == nil && info.Mode().IsRegular() {
			return f, true
		}
	}
	return "", false
}

// isExamples reports whether a module is one whose name ends in Examples; those stay whole in the agent's
// copy (the official skill points to OmegaExamples as worked examples).
func isExamples(module string) bool {
	i := strings.LastIndexByte(module, '.')
	return strings.HasSuffix(module[i+1:], "Examples")
}
