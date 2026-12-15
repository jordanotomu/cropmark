// Package rules turns parsed metadata and fetched images into findings, and
// resolves what each platform's preview card would show. All thresholds live
// in limits.go.
package rules

import (
	"fmt"
	"strings"

	"github.com/jordanotomu/cropmark/internal/fetch"
	"github.com/jordanotomu/cropmark/internal/parse"
)

// Level is a finding's severity.
type Level int

// Levels, in increasing severity. Info never affects the exit code.
const (
	Pass Level = iota
	Info
	Warn
	Fail
)

var levelNames = [...]string{"pass", "info", "warn", "fail"}

func (l Level) String() string {
	if l < 0 || int(l) >= len(levelNames) {
		return fmt.Sprintf("level(%d)", int(l))
	}
	return levelNames[l]
}

// MarshalText encodes a Level as its name, for JSON output.
func (l Level) MarshalText() ([]byte, error) { return []byte(l.String()), nil }

// UnmarshalText parses a level name.
func (l *Level) UnmarshalText(b []byte) error {
	for i, n := range levelNames {
		if string(b) == n {
			*l = Level(i)
			return nil
		}
	}
	return fmt.Errorf("unknown level %q", b)
}

// Finding is the result of one check.
type Finding struct {
	ID      string `json:"id"`    // stable identifier, e.g. "image.aspect"
	Label   string `json:"label"` // what was checked, e.g. "og:image aspect"
	Level   Level  `json:"level"`
	Message string `json:"message"`
}

// Probe is the outcome of fetching (or reading from disk) one image.
type Probe struct {
	Source  string          `json:"source"` // tag it came from, e.g. "og:image"
	URL     string          `json:"url"`
	Local   string          `json:"local,omitempty"` // file path in --dir mode
	Resp    *fetch.Response `json:"response,omitempty"`
	Err     string          `json:"error,omitempty"`
	Skipped string          `json:"skipped,omitempty"` // why it was not fetched
	Cause   error           `json:"-"`                 // the error behind Err, for errors.Is
}

// OK reports whether the probe produced a measured image.
func (p *Probe) OK() bool {
	return p != nil && p.Err == "" && p.Skipped == "" && p.Resp != nil &&
		p.Resp.Status >= 200 && p.Resp.Status <= 299 && p.Resp.Image != nil
}

// Input is everything the checks look at.
type Input struct {
	Target  string
	Offline bool
	Page    *fetch.Response // nil in offline mode
	Meta    *parse.Meta
	Probes  map[string]*Probe // keyed by resolved image URL
	Icon    *Probe
}

func (in *Input) probe(url string) *Probe {
	if in.Probes == nil {
		return nil
	}
	return in.Probes[url]
}

// Summary counts findings by level.
type Summary struct {
	Pass int `json:"pass"`
	Info int `json:"info"`
	Warn int `json:"warn"`
	Fail int `json:"fail"`
}

// Summarize counts findings.
func Summarize(fs []Finding) Summary {
	var s Summary
	for _, f := range fs {
		switch f.Level {
		case Pass:
			s.Pass++
		case Info:
			s.Info++
		case Warn:
			s.Warn++
		case Fail:
			s.Fail++
		}
	}
	return s
}

// Worst returns the highest level among findings.
func Worst(fs []Finding) Level {
	w := Pass
	for _, f := range fs {
		if f.Level > w {
			w = f.Level
		}
	}
	return w
}

// Evaluate runs every check in order.
func Evaluate(in *Input) []Finding {
	var out []Finding
	for _, c := range checks {
		out = append(out, c(in)...)
	}
	return out
}

func f(id, label string, l Level, format string, args ...any) Finding {
	return Finding{ID: id, Label: label, Level: l, Message: fmt.Sprintf(format, args...)}
}

func quote(s string) string {
	const max = 60
	r := []rune(s)
	if len(r) > max {
		s = string(r[:max-1]) + "…"
	}
	return fmt.Sprintf("%q", s)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// HumanBytes formats a byte count with binary units.
func HumanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func runeLen(s string) int { return len([]rune(s)) }

func lower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
