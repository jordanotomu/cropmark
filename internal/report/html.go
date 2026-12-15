package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/jordanotomu/cropmark/internal/inspect"
	"github.com/jordanotomu/cropmark/internal/page"
)

// HTML writes a self-contained report: the same page the web version draws,
// with its stylesheet, font and pictures inside the file and no script.
func HTML(w io.Writer, results []*inspect.Result, version string, strict bool) error {
	gate := "gate passed"
	if !OK(results, strict) {
		gate = "gate failed"
	}
	if strict {
		gate += " (strict)"
	}
	footer := fmt.Sprintf("%s checked, %s. cropmark %s.", plural(len(results), "page", "pages"), gate, strings.TrimSpace(version))
	return page.Report(w, results, version, footer)
}
