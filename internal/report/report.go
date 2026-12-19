// Package report turns stored results into the results page: docs/results.md and docs/results.json.
//
// This file is the contract between the report package and its callers. Its exported names and their
// meaning are fixed; their bodies are the report package's own.
package report

import "errors"

// Generate reads every run folder under each root (a folder holding run.json, or a folder of such
// folders) and returns the Markdown page and its JSON twin (SPEC 8.4). The output is deterministic: the
// same results give the same bytes.
func Generate(roots []string) (markdown, json []byte, err error) {
	return nil, nil, errors.New("report.Generate: not implemented yet")
}
