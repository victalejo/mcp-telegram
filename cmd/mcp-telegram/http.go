package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	apiKeyEnv       = "MCP_API_KEY"
	minAPIKeyLength = 32
	shutdownTimeout = 10 * time.Second
)

// newHTTPHandler serves MCP on /mcp to callers that send the API key in the
// X-Api-Key header, and an open health check on /healthz.
//
// Requests are stateless, so clients keep working after the server restarts.
func newHTTPHandler(server *mcp.Server, apiKey string) (http.Handler, error) {
	if len(apiKey) < minAPIKeyLength {
		return nil, fmt.Errorf("%s must have at least %d characters", apiKeyEnv, minAPIKeyLength)
	}
	mcpHandler := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true},
	)

	mux := http.NewServeMux()
	mux.Handle("/mcp", requireAPIKey(apiKey, mcpHandler))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	return mux, nil
}

func requireAPIKey(apiKey string, next http.Handler) http.Handler {
	want := sha256.Sum256([]byte(apiKey))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := sha256.Sum256([]byte(r.Header.Get("X-Api-Key")))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// serveHTTP runs until ctx is cancelled or the Telegram client stops. The
// latter is an error, so that a supervisor restarts the process instead of
// leaving a server up that cannot answer.
func serveHTTP(ctx context.Context, logger *slog.Logger, addr string, handler http.Handler, telegramDone <-chan struct{}) error {
	server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}

	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	logger.Info("MCP server listening", "addr", addr)

	var reason error
	select {
	case err := <-failed:
		return err
	case <-telegramDone:
		if ctx.Err() == nil {
			reason = errors.New("connection to Telegram ended")
		}
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil && reason == nil {
		return fmt.Errorf("shut down: %w", err)
	}
	return reason
}
