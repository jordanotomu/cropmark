// Package report renders inspection results as a terminal report, JSON, or
// a self-contained HTML page with mock preview cards.
package report

import (
	"github.com/jordanotomu/cropmark/internal/inspect"
	"github.com/jordanotomu/cropmark/internal/rules"
)

// Total sums the summaries of several results.
func Total(results []*inspect.Result) rules.Summary {
	var t rules.Summary
	for _, r := range results {
		t.Pass += r.Summary.Pass
		t.Info += r.Summary.Info
		t.Warn += r.Summary.Warn
		t.Fail += r.Summary.Fail
	}
	return t
}

// OK reports whether the results pass the gate: no failures, and with
// strict set, no warnings either.
func OK(results []*inspect.Result, strict bool) bool {
	t := Total(results)
	return t.Fail == 0 && (!strict || t.Warn == 0)
}
