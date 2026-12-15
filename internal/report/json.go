package report

import (
	"encoding/json"
	"io"

	"github.com/jordanotomu/cropmark/internal/inspect"
	"github.com/jordanotomu/cropmark/internal/rules"
)

// JSONReport is the document written by --json.
type JSONReport struct {
	Tool    string            `json:"tool"`
	Version string            `json:"version"`
	OK      bool              `json:"ok"`
	Strict  bool              `json:"strict"`
	Summary rules.Summary     `json:"summary"`
	Results []*inspect.Result `json:"results"`
}

// JSON writes results as indented JSON.
func JSON(w io.Writer, results []*inspect.Result, version string, strict bool) error {
	if results == nil {
		results = []*inspect.Result{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(JSONReport{
		Tool:    "cropmark",
		Version: version,
		OK:      OK(results, strict),
		Strict:  strict,
		Summary: Total(results),
		Results: results,
	})
}
