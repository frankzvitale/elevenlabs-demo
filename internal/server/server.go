package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/frankzvitale/elevenlabs-demo/internal/config"
	"github.com/frankzvitale/elevenlabs-demo/internal/store"
	"github.com/frankzvitale/elevenlabs-demo/internal/tools"
	"github.com/frankzvitale/elevenlabs-demo/internal/webhook"
)

// NewMux constructs the HTTP router combining health, mid-call tools, and post-call webhooks.
func NewMux(st *store.Store, cfg config.Config, logger *slog.Logger) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":     "ok",
			"tool_count": len(tools.RegisteredToolPaths()),
		})
	})

	tools.NewHandler(st, cfg.ToolAuthToken).Register(mux)
	webhook.NewHandler(st, cfg.WebhookSecret, logger).Register(mux)
	return mux
}

// NewHTTPServer builds an *http.Server with hardened read/write/idle timeouts.
func NewHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}
