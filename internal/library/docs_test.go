package library

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// preparedWork writes a work folder with prepared.json and the documents that Docs reads.
func preparedWork(t *testing.T, st *preparedState, files map[string]string) string {
	t.Helper()
	work := fakeTree(t, files)
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(work, preparedFile), data); err != nil {
		t.Fatal(err)
	}
	return work
}

func docsFixture(t *testing.T) (work, repo string) {
	t.Helper()
	shared := []string{"antt/docs/primer.md", "antt/docs/primer/antt-project.json", "antt/docs/primer/src/Lib.antt", "antt/lib/README.md"}
	files := map[string]string{"docs/skills/antt/SKILL.md": "the official skill\n"}
	for _, d := range shared {
		files["docs/"+d] = d + "\n"
	}
	work = preparedWork(t, &preparedState{Format: preparedFormat, Docs: shared}, files)
	repo = fakeTree(t, map[string]string{"conditions/improved/SKILL.md": "the improved skill\n"})
	return work, repo
}

func dests(ds []Doc) []string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Dest)
	}
	return out
}

func TestDocs(t *testing.T) {
	work, repo := docsFixture(t)

	if ds, err := Docs(work, repo, "none"); err != nil || len(ds) != 0 {
		t.Fatalf("none: %v %v", ds, err)
	}

	ds, err := Docs(work, repo, "primer")
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 1 || ds[0].Dest != "antt/docs/primer.md" || ds[0].Src != filepath.Join(work, "docs", "antt", "docs", "primer.md") {
		t.Fatalf("primer: %+v", ds)
	}

	want := []string{
		".agents/skills/antt/SKILL.md", ".claude/skills/antt/SKILL.md", "antt/docs/primer.md",
		"antt/docs/primer/antt-project.json", "antt/docs/primer/src/Lib.antt", "antt/lib/README.md",
	}
	for _, cond := range []string{"skill", "improved"} {
		ds, err := Docs(work, repo, cond)
		if err != nil {
			t.Fatalf("%s: %v", cond, err)
		}
		if got := dests(ds); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: got %q, want %q", cond, got, want)
		}
		skill := filepath.Join(work, "docs", "skills", "antt", "SKILL.md")
		if cond == "improved" {
			skill = filepath.Join(repo, "conditions", "improved", "SKILL.md")
		}
		if ds[0].Src != skill || ds[1].Src != skill {
			t.Fatalf("%s: the skill comes from %s and %s, want %s", cond, ds[0].Src, ds[1].Src, skill)
		}
	}

	if _, err := Docs(work, repo, "everything"); err == nil || !strings.HasPrefix(err.Error(), "use one of none, primer, skill or improved") {
		t.Fatalf("an unknown condition: %v", err)
	}
	if _, err := Docs(work, t.TempDir(), "improved"); err == nil || !strings.HasPrefix(err.Error(), "restore conditions/improved/SKILL.md") {
		t.Fatalf("no improved skill: %v", err)
	}
	if _, err := Docs(t.TempDir(), repo, "skill"); !errors.Is(err, ErrNotPrepared) {
		t.Fatalf("not prepared: %v", err)
	}
}
