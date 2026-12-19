package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/ravistakumar/chartless/internal/library"
	"github.com/ravistakumar/chartless/internal/report"
)

func cmdPrepare(ctx context.Context, a *app, args []string) error {
	c := findCommand("prepare")
	fs := newFlagSet(c.name, a.stderr)
	writeManifest := fs.Bool("write-manifest", false, "write upstream.sha256 from the files used, instead of checking them against it")
	rest, err := a.parse(c, fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError("run chartless prepare -h to see its flags: it takes no arguments, and got %q", rest[0])
	}
	if err := a.resolve(); err != nil {
		return err
	}
	if err := a.needChecker(); err != nil {
		return err
	}
	err = a.lib.Prepare(library.Options{Repo: a.repo, Work: a.work, Antt: a.antt, Log: a.stderr, WriteManifest: *writeManifest})
	if err != nil {
		return notPrepared(err)
	}
	a.out("prepare: done; the libraries and documents are in %s", a.work)
	return nil
}

// The files that chartless report writes, in docs/.
const (
	reportMarkdown = "results.md"
	reportJSON     = "results.json"
)

func cmdReport(ctx context.Context, a *app, args []string) error {
	c := findCommand("report")
	fs := newFlagSet(c.name, a.stderr)
	outDir := fs.String("out", "", "the folder to write results.md and results.json to (default <repo>/docs)")
	check := fs.Bool("check", false, "change nothing; exit 1 if the files are out of date")
	rest, err := a.parse(c, fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError("run chartless report -h to see its flags: it takes no arguments, and got %q", rest[0])
	}
	if err := a.resolve(); err != nil {
		return err
	}
	md, js, err := report.Generate([]string{filepath.Join(a.repo, "results")})
	if err != nil {
		return cannotTell("%v", err)
	}
	dir := *outDir
	if dir == "" {
		dir = filepath.Join(a.repo, "docs")
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return err
	}
	files := []struct {
		name string
		data []byte
	}{{reportMarkdown, md}, {reportJSON, js}}
	if *check {
		for _, f := range files {
			p := filepath.Join(dir, f.name)
			old, err := os.ReadFile(p)
			if err != nil || !bytes.Equal(old, f.data) {
				return failed("run make gen: %s is out of date", a.shortPath(p))
			}
		}
		a.out("report: %s and %s are up to date", a.shortPath(filepath.Join(dir, reportMarkdown)), a.shortPath(filepath.Join(dir, reportJSON)))
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range files {
		if err := writeFileAtomic(filepath.Join(dir, f.name), f.data); err != nil {
			return err
		}
	}
	a.out("report: wrote %s and %s", a.shortPath(filepath.Join(dir, reportMarkdown)), a.shortPath(filepath.Join(dir, reportJSON)))
	return nil
}

// shortPath names p relative to the repository when it lies inside it.
func (a *app) shortPath(p string) string {
	if rel, err := filepath.Rel(a.repo, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(rel)
	}
	return p
}

// writeFileAtomic writes data to p through a temporary file in the same folder.
func writeFileAtomic(p string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(p), ".tmp-"+filepath.Base(p)+"-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp, 0o644)
	}
	if werr == nil {
		werr = os.Rename(tmp, p)
	}
	if werr != nil {
		os.Remove(tmp)
	}
	return werr
}
