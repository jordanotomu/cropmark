package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/jordanotomu/cropmark/internal/inspect"
	"github.com/jordanotomu/cropmark/internal/proof"
)

// Fix writes the short answer for each result: the sentence that says what is
// wrong, and the tags to change as a diff.
func Fix(w io.Writer, results []*inspect.Result, o TextOptions) error {
	p := painter(o.Color)
	var b strings.Builder
	for i, r := range results {
		if i > 0 {
			b.WriteString("\n")
		}
		pr := proof.Build(r)
		detail := pr.Detail
		if pr.Plain != "" {
			detail = pr.Plain
		}
		fmt.Fprintf(&b, "%s\n\n  %s\n  %s\n", p.paint(bold, r.Target), p.paint(bold, pr.Headline), detail)
		if pr.State == proof.Unread {
			continue
		}
		if len(pr.Changes) == 0 {
			b.WriteString("\n  No tags to change.\n")
			continue
		}
		heading := "Tags to change"
		if pr.Optional {
			heading = "Tags you could tidy"
		}
		b.WriteString("\n  " + p.paint(bold, heading) + "\n")
		for _, c := range pr.Changes {
			for _, m := range c.Del {
				b.WriteString("    " + p.paint(red, "- "+m.String()) + "\n")
			}
			for _, m := range c.Add {
				b.WriteString("    " + p.paint(green, "+ "+m.Before) + p.paint(yellow, m.Hole) + p.paint(green, m.After) + "\n")
			}
			if c.Note != "" {
				b.WriteString("      " + p.paint(dim, c.Note) + "\n")
			}
		}
		if holes := pr.Holes(); len(holes) > 0 {
			b.WriteString("\n  Replace: " + strings.Join(holes, "; ") + "\n  " + pr.Hint + "\n")
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
