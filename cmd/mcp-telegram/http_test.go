package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const testAPIKey = "0123456789abcdef0123456789abcdef"

func newTestHTTPServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "test"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "ping"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "pong"}}}, nil, nil
	})
	handler, err := newHTTPHandler(server, testAPIKey)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	return ts
}

type keyTransport struct{ key string }

func (k keyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("X-Api-Key", k.key)
	return http.DefaultTransport.RoundTrip(r)
}

func TestHTTP_CallToolWithKey(t *testing.T) {
	ts := newTestHTTPServer(t)
	client := mcp.NewClient(&mcp.Implementation{Name: "client"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: ts.URL + "/mcp", HTTPClient: &http.Client{Transport: keyTransport{testAPIKey}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "ping"})
	if err != nil {
		t.Fatal(err)
	}
	if text := result.Content[0].(*mcp.TextContent).Text; text != "pong" {
		t.Errorf("result = %q, want pong", text)
	}
}

func TestHTTP_RejectsWrongKey(t *testing.T) {
	ts := newTestHTTPServer(t)
	for _, key := range []string{"", "wrong", testAPIKey + "x"} {
		request, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader("{}"))
		request.Header.Set("X-Api-Key", key)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusUnauthorized {
			t.Errorf("key %q: status = %d, want 401", key, response.StatusCode)
		}
	}
}

func TestHTTP_HealthNeedsNoKey(t *testing.T) {
	response, err := http.Get(newTestHTTPServer(t).URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", response.StatusCode)
	}
}

func TestHTTP_RequiresLongKey(t *testing.T) {
	if _, err := newHTTPHandler(mcp.NewServer(&mcp.Implementation{Name: "test"}, nil), "short"); err == nil {
		t.Error("a short API key was accepted")
	}
}

func TestServeHTTP_StopReasons(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ended := make(chan struct{})
	close(ended)

	if err := serveHTTP(t.Context(), logger, "127.0.0.1:0", http.NotFoundHandler(), ended); err == nil {
		t.Error("losing Telegram must be an error so that the process is restarted")
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := serveHTTP(cancelled, logger, "127.0.0.1:0", http.NotFoundHandler(), make(chan struct{})); err != nil {
		t.Errorf("a requested shutdown failed: %v", err)
	}
}
