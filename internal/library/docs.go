package library

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// Workspace paths of the skill, for Claude Code and for Codex.
var skillDests = []string{".claude/skills/antt/SKILL.md", ".agents/skills/antt/SKILL.md"}

// ImprovedSkill is the improved skill's path in the repository.
const ImprovedSkill = "conditions/improved/SKILL.md"

// Where prepare puts the official skill, under Work/docs.
const preparedSkill = "skills/antt/SKILL.md"

// docSources maps each document's workspace path to its upstream path, for the documents that come from
// upstream: the primer pages, the primer's example project, and std's README. The skill is apart.
func docSources(up string) (map[string]string, error) {
	m := map[string]string{"antt/lib/README.md": upStd + "/README.md"}
	for _, p := range primerPages {
		m["antt/docs/"+p] = upDocs + "/" + p
	}
	m["antt/docs/primer/"+projectFile] = upDocs + "/primer/" + projectFile
	fs, err := listAntt(filepath.Join(up, filepath.FromSlash(upDocs+"/primer/src")))
	if err != nil {
		return nil, fmt.Errorf("run make setup again: cannot read the primer's example project: %w", err)
	}
	for _, f := range fs {
		m["antt/docs/primer/src/"+f] = upDocs + "/primer/src/" + f
	}
	return m, nil
}

// buildDocs copies the documents from upstream into dir (Work/docs), each at its workspace path, and the
// official skill at skills/antt/SKILL.md.
func buildDocs(up, dir string) error {
	m, err := docSources(up)
	if err != nil {
		return err
	}
	for dest, src := range m {
		if err := copyFile(filepath.Join(up, filepath.FromSlash(src)), filepath.Join(dir, filepath.FromSlash(dest))); err != nil {
			return err
		}
	}
	return copyFile(filepath.Join(up, filepath.FromSlash(upSkill)), filepath.Join(dir, filepath.FromSlash(preparedSkill)))
}

// docsOf lists a condition's documents, given the prepared documents in docsDir (whose files are the
// workspace paths that docSources gives) and the repository.
func docsOf(docsDir, repo, condition string, sharedDests []string) ([]Doc, error) {
	var out []Doc
	switch condition {
	case "none":
		return nil, nil
	case "primer":
		out = append(out, Doc{Src: filepath.Join(docsDir, "antt", "docs", "primer.md"), Dest: "antt/docs/primer.md"})
	case "skill", "improved":
		for _, d := range sharedDests {
			out = append(out, Doc{Src: filepath.Join(docsDir, filepath.FromSlash(d)), Dest: d})
		}
		skill := filepath.Join(docsDir, filepath.FromSlash(preparedSkill))
		if condition == "improved" {
			skill = filepath.Join(repo, filepath.FromSlash(ImprovedSkill))
			if _, err := os.Stat(skill); err != nil {
				return nil, fmt.Errorf("restore %s (the improved skill): the improved condition needs it: %w", ImprovedSkill, err)
			}
		}
		for _, d := range skillDests {
			out = append(out, Doc{Src: skill, Dest: d})
		}
	default:
		return nil, fmt.Errorf("use one of none, primer, skill or improved: %q is no condition", condition)
	}
	for _, d := range out {
		if _, err := os.Stat(d.Src); err != nil {
			return nil, fmt.Errorf("%w: the document %s is missing", ErrNotPrepared, d.Dest)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dest < out[j].Dest })
	return out, nil
}
