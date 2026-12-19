// Package report turns stored results into the results page: docs/results.md and docs/results.json.
//
// This file is the contract between the report package and its callers. Its exported names and their
// meaning are fixed; their bodies are the report package's own.
//
// The JSON schema is documented on the page type, in page.go.
package report

// Generate reads every run folder under each root (a folder holding run.json, or a folder of such
// folders) and returns the Markdown page and its JSON twin (SPEC 8.4). The output is deterministic: the
// same results give the same bytes. A root that does not exist holds no runs.
func Generate(roots []string) (markdown, json []byte, err error) {
	runs, err := load(roots)
	if err != nil {
		return nil, nil, err
	}
	p := build(runs)
	js, err := encodeJSON(p)
	if err != nil {
		return nil, nil, err
	}
	return renderMarkdown(p), js, nil
}
