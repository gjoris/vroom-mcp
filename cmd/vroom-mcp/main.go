// Command vroom-mcp serves read-only vroom.be car listings over MCP (stdio).
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gjoris/vroom-mcp/internal/mcpserver"
	"github.com/gjoris/vroom-mcp/internal/vroom"
)

// Process hooks, replaced in tests.
var (
	exit             = os.Exit
	getenv           = os.Getenv
	stdin  io.Reader = os.Stdin
	stdout io.Writer = os.Stdout
	stderr io.Writer = os.Stderr
)

func main() {
	exit(run(context.Background(), getenv, stdin, stdout, stderr))
}

// run serves MCP over in/out until the client disconnects or ctx ends.
// Exit codes: 0 normal end, 1 transport error, 2 invalid settings.
func run(ctx context.Context, getenv func(string) string, in io.Reader, out, errOut io.Writer) int {
	svc, err := newService(getenv)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 2
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	t := &mcp.IOTransport{Reader: io.NopCloser(in), Writer: nopWriteCloser{out}}
	err = mcpserver.New(svc).Run(ctx, t)
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, io.EOF) {
		return 0
	}
	fmt.Fprintln(errOut, err)
	return 1
}

// newService builds the service from VROOM_* environment settings.
func newService(getenv func(string) string) (*vroom.Service, error) {
	c := vroom.NewClient()
	if v := getenv("VROOM_MIN_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Second {
			return nil, fmt.Errorf("VROOM_MIN_INTERVAL must be a duration of at least 1s, got %q", v)
		}
		c.MinInterval = d
	}
	if v := getenv("VROOM_CACHE_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			return nil, fmt.Errorf("VROOM_CACHE_TTL must be a duration such as 15m, got %q", v)
		}
		c.CacheTTL = d
	}
	svc := &vroom.Service{C: c}
	if v := getenv("VROOM_MAX_PAGES"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			return nil, fmt.Errorf("VROOM_MAX_PAGES must be a number from 1 to 100, got %q", v)
		}
		svc.MaxPages = n
	}
	return svc, nil
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }
