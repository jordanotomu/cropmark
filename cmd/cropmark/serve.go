package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/jordanotomu/cropmark/internal/web"
)

const serveUsage = `cropmark serve: run the cropmark page on this machine.

Usage:
  cropmark serve [flags]

Flags:
`

// serve runs the web page until ctx is cancelled.
func serve(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("cropmark serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, serveUsage)
		fs.PrintDefaults()
	}
	addr := fs.String("addr", "127.0.0.1:8097", "`address` to listen on")
	private := fs.Bool("allow-private", false, "also check sites on this machine and private networks, on any port")
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "cropmark:", err)
		return exitUsage
	}
	if fs.NArg() > 0 {
		return fail(fmt.Errorf("serve takes no arguments, got %q", fs.Arg(0)))
	}
	local := loopbackAddr(*addr)
	if *private && !local {
		// Together they would let anyone who can reach this port open
		// addresses inside this network.
		return fail(errors.New("--allow-private only works on a loopback address such as 127.0.0.1:8097"))
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return fail(err)
	}
	srv := &http.Server{
		Handler:           web.New(web.Config{Version: getVersion(), AllowPrivate: *private, LoopbackHost: local}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      45 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	fmt.Fprintf(stdout, "cropmark is at http://%s/  (Ctrl-C to stop)\n", ln.Addr())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return fail(err)
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(stop)
		return exitOK
	}
}

func loopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}
