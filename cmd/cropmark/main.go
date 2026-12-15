// Command cropmark checks a page's link-preview metadata and shows how it will
// render when pasted into common apps.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/jordanotomu/cropmark/internal/fetch"
	"github.com/jordanotomu/cropmark/internal/inspect"
	"github.com/jordanotomu/cropmark/internal/report"
)

// version is set at build time by goreleaser (-X main.version=...).
var version = ""

func getVersion() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return strings.TrimPrefix(bi.Main.Version, "v")
	}
	return "dev"
}

// Exit codes.
const (
	exitOK    = 0
	exitCheck = 1 // a check failed (or warned, with --strict)
	exitUsage = 2 // bad arguments or an I/O error
)

const usage = `cropmark: see how your link will look before you share it.

Usage:
  cropmark [flags] <url>...
  cropmark [flags] --dir <folder>
  cropmark serve [flags]          run the web page on this machine

Examples:
  cropmark example.com
  cropmark --html report.html https://example.com/blog/post
  cropmark --fix example.com
  cropmark --dir ./dist --base https://example.com --strict

Flags:
`

type config struct {
	dir, base, htmlOut     string
	asJSON, strict, quiet  bool
	noImages, noColor, ver bool
	fix                    bool
	timeout                time.Duration
	maxRedirects           int
	targets                []string
}

func parseArgs(args []string, stderr io.Writer) (*config, error) {
	c := &config{}
	fs := flag.NewFlagSet("cropmark", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, usage)
		fs.PrintDefaults()
		fmt.Fprint(stderr, "\nExit status is 0 when every check passes, 1 when a check fails\n(or warns, with --strict), and 2 for usage or I/O errors.\n")
	}
	fs.StringVar(&c.dir, "dir", "", "check built `folder` of HTML files offline")
	fs.StringVar(&c.base, "base", "", "site origin for --dir, e.g. https://example.com (default: taken from og:url/canonical)")
	fs.BoolVar(&c.asJSON, "json", false, "write JSON to stdout")
	fs.StringVar(&c.htmlOut, "html", "", "write a self-contained HTML report with mock previews to `file`")
	fs.BoolVar(&c.fix, "fix", false, "print one sentence on what is wrong and the tags to change, instead of every check")
	fs.BoolVar(&c.strict, "strict", false, "exit non-zero on warnings as well as failures")
	fs.BoolVar(&c.quiet, "quiet", false, "only show warnings and failures")
	fs.BoolVar(&c.quiet, "q", false, "shorthand for --quiet")
	fs.BoolVar(&c.noImages, "no-images", false, "do not fetch or read preview images")
	fs.BoolVar(&c.noColor, "no-color", false, "disable colour (also honours NO_COLOR)")
	fs.DurationVar(&c.timeout, "timeout", fetch.DefaultTimeout, "per-request timeout")
	fs.IntVar(&c.maxRedirects, "max-redirects", fetch.DefaultMaxRedirects, "redirects to follow before giving up")
	fs.BoolVar(&c.ver, "version", false, "print version and exit")

	// Allow flags after positional arguments: cropmark example.com --json
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		c.targets = append(c.targets, args[0])
		args = args[1:]
	}
	if c.ver {
		return c, nil
	}
	switch {
	case c.dir != "" && len(c.targets) > 0:
		return nil, errors.New("give either URLs or --dir, not both")
	case c.dir == "" && len(c.targets) == 0:
		fs.Usage()
		return nil, errors.New("no URL given")
	case c.base != "" && c.dir == "":
		return nil, errors.New("--base only applies to --dir")
	case c.fix && c.asJSON:
		return nil, errors.New("--fix prints text; use it without --json")
	case c.maxRedirects < 1:
		return nil, errors.New("--max-redirects must be at least 1")
	}
	return c, nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr, isTerminal(os.Stdout))
	stop()
	os.Exit(code)
}

func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, tty bool) int {
	if len(args) > 0 && args[0] == "serve" {
		return serve(ctx, args[1:], stdout, stderr)
	}
	c, err := parseArgs(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	if err != nil {
		fmt.Fprintln(stderr, "cropmark:", err)
		return exitUsage
	}
	v := getVersion()
	if c.ver {
		fmt.Fprintln(stdout, "cropmark", v)
		return exitOK
	}

	client := fetch.New(fetch.Options{Version: v, Timeout: c.timeout, MaxRedirects: c.maxRedirects})
	opts := inspect.Options{Client: client, KeepImages: c.htmlOut != "", NoImages: c.noImages}

	var results []*inspect.Result
	if c.dir != "" {
		results, err = inspect.Dir(c.dir, c.base, opts)
		if err != nil {
			fmt.Fprintln(stderr, "cropmark:", err)
			return exitUsage
		}
		if len(results) == 0 {
			fmt.Fprintf(stderr, "cropmark: no .html files under %s\n", c.dir)
			return exitUsage
		}
	} else {
		results = inspectURLs(ctx, c.targets, opts)
	}

	if c.htmlOut != "" {
		if err := writeHTML(c.htmlOut, results, v, c.strict); err != nil {
			fmt.Fprintln(stderr, "cropmark:", err)
			return exitUsage
		}
	}
	if c.asJSON {
		err = report.JSON(stdout, results, v, c.strict)
	} else {
		color := tty && !c.noColor && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
		write := report.Text
		if c.fix {
			write = report.Fix
		}
		err = write(stdout, results, report.TextOptions{Color: color, Quiet: c.quiet})
		if err == nil && c.htmlOut != "" {
			fmt.Fprintf(stdout, "\nHTML report written to %s\n", c.htmlOut)
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, "cropmark:", err)
		return exitUsage
	}
	if !report.OK(results, c.strict) {
		return exitCheck
	}
	return exitOK
}

// inspectURLs checks targets concurrently (a few at a time, to stay polite)
// and returns results in argument order.
func inspectURLs(ctx context.Context, targets []string, opts inspect.Options) []*inspect.Result {
	results := make([]*inspect.Result, len(targets))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = inspect.URL(ctx, t, opts)
		})
	}
	wg.Wait()
	return results
}

func writeHTML(path string, results []*inspect.Result, version string, strict bool) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := report.HTML(f, results, version, strict); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
