package ai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/shapedtime/momoshtrem/internal/identify"
)

// Live takes its key as each Resolve starts: without one it answers
// nothing and calls nobody.
func TestLive(t *testing.T) {
	var sent atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Store(r.Header.Get("X-Api-Key"))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"authentication_error","message":"no"}}`))
	}))
	defer srv.Close()
	t.Setenv("ANTHROPIC_BASE_URL", srv.URL)

	key := ""
	live, err := NewLive(func() string { return key }, Config{})
	if err != nil {
		t.Fatal(err)
	}
	in := identify.ResolveInput{TorrentName: "Show S01", Files: []identify.TorrentFile{{Path: "a.mkv", Size: 1 << 30}}, Scope: []string{"a.mkv"}}
	if out, err := live.Resolve(context.Background(), in); live.Available() || err != nil || len(out.Files) != 0 || sent.Load() != nil {
		t.Errorf("without a key = %+v, %v, sent %v", out, err, sent.Load())
	}
	key = "sk-test"
	if _, err := live.Resolve(context.Background(), in); !live.Available() || !errors.Is(err, ErrRejected) || sent.Load() != "sk-test" {
		t.Errorf("with a key = %v, sent %v; want it sent", err, sent.Load())
	}
	if _, err := NewLive(func() string { return key }, Config{Model: "unpriced"}); !errors.Is(err, ErrUnknownModel) {
		t.Errorf("an unpriced model = %v", err)
	}
}
