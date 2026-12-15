package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jordanotomu/cropmark/internal/testsite"
)

// lockedBuffer lets the test read what serve has printed so far.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// startServe runs `cropmark serve` on a free port and returns its address.
func startServe(t *testing.T, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var out lockedBuffer
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, append([]string{"serve", "--addr", "127.0.0.1:0"}, args...), &out, io.Discard, false)
	}()
	t.Cleanup(func() {
		cancel()
		if code := <-done; code != exitOK {
			t.Errorf("serve exited with %d", code)
		}
	})
	for range 100 {
		if m := regexp.MustCompile(`http://\S+`).FindString(out.String()); m != "" {
			return m
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("serve did not start")
	return ""
}

func body(t *testing.T, u string) string {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func TestServe(t *testing.T) {
	site := testsite.Serve(t)
	link := "?url=" + url.QueryEscape(site.URL+"/")

	if b := body(t, startServe(t)+link); !strings.Contains(b, "That link uses an unusual port.") {
		t.Error("serve opened a local address without --allow-private")
	}
	if b := body(t, startServe(t, "--allow-private")+link); !strings.Contains(b, "See how your link will look before you share it") {
		t.Error("serve --allow-private did not open a local address")
	}
}

func TestServeArguments(t *testing.T) {
	for name, tt := range map[string]struct {
		args   []string
		code   int
		stderr string
	}{
		"help":                    {[]string{"serve", "-h"}, 0, "--allow-private"},
		"stray argument":          {[]string{"serve", "example.com"}, 2, "takes no arguments"},
		"private and reachable":   {[]string{"serve", "--allow-private", "--addr", "0.0.0.0:0"}, 2, "only works on a loopback address"},
		"private, every address":  {[]string{"serve", "--allow-private", "--addr", ":0"}, 2, "only works on a loopback address"},
		"unusable address":        {[]string{"serve", "--addr", "127.0.0.1:99999"}, 2, "cropmark:"},
		"private and a host name": {[]string{"serve", "--allow-private", "--addr", "example.com:80"}, 2, "only works on a loopback address"},
	} {
		code, _, errOut := runCLI(t, tt.args...)
		if code != tt.code || !strings.Contains(strings.ReplaceAll(errOut, "  -", "  --"), tt.stderr) {
			t.Errorf("%s: exit %d, stderr %q", name, code, errOut)
		}
	}
}
