package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/jordanotomu/cropmark/internal/inspect"
	"github.com/jordanotomu/cropmark/internal/rules"
)

// TextOptions controls the terminal report.
type TextOptions struct {
	Color bool // ANSI colours
	Quiet bool // only warnings and failures
}

const (
	reset  = "\x1b[0m"
	bold   = "\x1b[1m"
	dim    = "\x1b[2m"
	red    = "\x1b[31m"
	green  = "\x1b[32m"
	yellow = "\x1b[33m"
	cyan   = "\x1b[36m"
)

type painter bool

func (p painter) paint(code, s string) string {
	if !p || s == "" {
		return s
	}
	return code + s + reset
}

var badge = map[rules.Level]struct{ text, color string }{
	rules.Pass: {"PASS", green},
	rules.Info: {"INFO", cyan},
	rules.Warn: {"WARN", yellow},
	rules.Fail: {"FAIL", red},
}

// Text writes a human-readable report.
func Text(w io.Writer, results []*inspect.Result, o TextOptions) error {
	p := painter(o.Color)
	var b strings.Builder
	for i, r := range results {
		if i > 0 {
			b.WriteString("\n")
		}
		writeResult(&b, p, r, o)
	}
	if len(results) > 1 {
		b.WriteString("\n" + p.paint(bold, fmt.Sprintf("%d targets", len(results))) + "  " + summaryLine(p, Total(results)) + "\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func writeResult(b *strings.Builder, p painter, r *inspect.Result, o TextOptions) {
	fmt.Fprintf(b, "%s  %s\n", p.paint(bold, "cropmark"), p.paint(bold, r.Target))
	if r.Page != nil && r.Page.Status != 0 {
		hops := ""
		if n := len(r.Page.Redirects); n > 0 {
			hops = fmt.Sprintf(" · %d redirect", n)
			if n > 1 {
				hops += "s"
			}
		}
		fmt.Fprintf(b, "        %s\n", p.paint(dim, fmt.Sprintf("→ %s  %d %s%s", r.Page.FinalURL, r.Page.Status, r.Page.MediaType(), hops)))
	} else if r.Offline {
		fmt.Fprintf(b, "        %s\n", p.paint(dim, "offline as "+r.URL))
	}

	if r.Meta != nil && !o.Quiet {
		b.WriteString("\n  " + p.paint(bold, "Preview") + "\n")
		for _, kv := range previewRows(r) {
			fmt.Fprintf(b, "    %-12s %s\n", kv[0], kv[1])
		}
	}

	shown := r.Findings
	if o.Quiet {
		shown = nil
		for _, f := range r.Findings {
			if f.Level >= rules.Warn {
				shown = append(shown, f)
			}
		}
	}
	if len(shown) > 0 {
		width := 0
		for _, f := range shown {
			if n := len([]rune(f.Label)); n > width {
				width = n
			}
		}
		b.WriteString("\n  " + p.paint(bold, "Checks") + "\n")
		for _, f := range shown {
			bd := badge[f.Level]
			pad := strings.Repeat(" ", width-len([]rune(f.Label)))
			fmt.Fprintf(b, "    %s  %s%s  %s\n", p.paint(bd.color, bd.text), f.Label, pad, f.Message)
		}
	}
	b.WriteString("\n  " + summaryLine(p, r.Summary) + "\n")
}

func previewRows(r *inspect.Result) [][2]string {
	m := r.Meta
	var rows [][2]string
	add := func(k, v string) {
		if v == "" {
			v = "—"
		}
		rows = append(rows, [2]string{k, v})
	}
	title, from := m.Lookup("og:title", "<title>")
	if from == "<title>" {
		title += "  (from <title>)"
	}
	add("title", title)
	desc, from := m.Lookup("og:description", "<description>")
	if from == "<description>" {
		desc += "  (from meta description)"
	}
	add("description", oneLine(desc, 100))
	img := ""
	for _, pr := range r.Images {
		if pr.Source != "og:image" && img != "" {
			continue
		}
		img = pr.URL
		if pr.OK() {
			i := pr.Resp.Image
			if i.Measured() {
				img += fmt.Sprintf("  %d×%d", i.Width, i.Height)
			}
			img += fmt.Sprintf(" %s %s", i.Format, rules.HumanBytes(pr.Resp.Size))
		}
		break
	}
	if img == "" && len(m.OGImages) > 0 {
		img = m.OGImages[0].URL
	}
	add("image", img)
	site := m.Get("og:site_name")
	if len(r.Cards) > 0 && r.Cards[0].Domain != "" {
		if site != "" {
			site += " · "
		}
		site += r.Cards[0].Domain
	}
	add("site", site)
	add("card", rules.TwitterCard(m))
	return rows
}

func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func summaryLine(p painter, s rules.Summary) string {
	parts := []string{
		p.paint(green, fmt.Sprintf("%d passed", s.Pass)),
		p.paint(yellow, plural(s.Warn, "warning", "warnings")),
		p.paint(red, fmt.Sprintf("%d failed", s.Fail)),
		p.paint(cyan, plural(s.Info, "note", "notes")),
	}
	return strings.Join(parts, " · ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
