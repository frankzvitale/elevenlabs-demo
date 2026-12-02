package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/frankzvitale/elevenlabs-demo/internal/config"
	"github.com/frankzvitale/elevenlabs-demo/internal/store"
)

func TestHealthzEndpoint(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg, err := config.LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv: %v", err)
	}
	mux := NewMux(st, cfg, nil)

	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}
