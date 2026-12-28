package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func env(kv map[string]string) func(string) string {
	return func(k string) string { return kv[k] }
}

const handshake = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
`

// slowReader returns the handshake and only reports EOF after the server had
// time to answer, like a client that closes stdin when it is done.
type slowReader struct {
	r    io.Reader
	done bool
}

func (s *slowReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if err == io.EOF && !s.done {
		s.done = true
		time.Sleep(300 * time.Millisecond)
	}
	return n, err
}

func TestRunServesToolsOverStdio(t *testing.T) {
	var out, errOut bytes.Buffer
	code := run(context.Background(), env(nil), &slowReader{r: strings.NewReader(handshake)}, &out, &errOut)
	if code != 0 {
		t.Fatalf("exit code %d, stderr %q", code, errOut.String())
	}
	for _, tool := range []string{"search_cars", "get_car"} {
		if !strings.Contains(out.String(), `"name":"`+tool+`"`) {
			t.Errorf("tools/list output lacks %s: %s", tool, out.String())
		}
	}
}

func TestRunRejectsInvalidSettings(t *testing.T) {
	for name, kv := range map[string]map[string]string{
		"interval below 1s":  {"VROOM_MIN_INTERVAL": "500ms"},
		"interval not parse": {"VROOM_MIN_INTERVAL": "soon"},
		"ttl not parse":      {"VROOM_CACHE_TTL": "forever"},
		"ttl negative":       {"VROOM_CACHE_TTL": "-1m"},
		"pages not a number": {"VROOM_MAX_PAGES": "many"},
		"pages zero":         {"VROOM_MAX_PAGES": "0"},
		"pages too many":     {"VROOM_MAX_PAGES": "101"},
	} {
		var out, errOut bytes.Buffer
		if code := run(context.Background(), env(kv), strings.NewReader(""), &out, &errOut); code != 2 || errOut.Len() == 0 {
			t.Errorf("%s: exit %d, stderr %q", name, code, errOut.String())
		}
	}
}

func TestNewServiceAppliesSettings(t *testing.T) {
	s, err := newService(env(map[string]string{"VROOM_MIN_INTERVAL": "2s", "VROOM_CACHE_TTL": "1m", "VROOM_MAX_PAGES": "5"}))
	if err != nil {
		t.Fatal(err)
	}
	if s.C.MinInterval != 2*time.Second || s.C.CacheTTL != time.Minute || s.MaxPages != 5 {
		t.Errorf("service = %+v client = %+v", s, s.C)
	}
	s, err = newService(env(nil))
	if err != nil || s.C.MinInterval < time.Second || s.C.CacheTTL != 15*time.Minute || s.MaxPages != 0 {
		t.Errorf("defaults = %+v, %v", s, err)
	}
}

func TestRunStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	defer pw.Close()
	done := make(chan int)
	go func() { done <- run(ctx, env(nil), pr, io.Discard, io.Discard) }()
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit code %d after cancel", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not stop after cancel")
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestRunReportsTransportErrors(t *testing.T) {
	var errOut bytes.Buffer
	code := run(context.Background(), env(nil), &slowReader{r: strings.NewReader(handshake)}, failWriter{}, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "broken pipe") {
		t.Errorf("exit %d, stderr %q", code, errOut.String())
	}
}

func TestMainExitsWithRunCode(t *testing.T) {
	got := -1
	exit = func(c int) { got = c }
	stdin = strings.NewReader("")
	stdout, stderr = io.Discard, io.Discard
	getenv = env(map[string]string{"VROOM_MAX_PAGES": "x"})
	main()
	if got != 2 {
		t.Errorf("main exit code %d", got)
	}
}
