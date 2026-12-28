package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shapedtime/momoshtrem/internal/aicore"
	"github.com/shapedtime/momoshtrem/internal/api"
	"github.com/shapedtime/momoshtrem/internal/config"
	"github.com/shapedtime/momoshtrem/internal/library"
	"github.com/shapedtime/momoshtrem/internal/member"
	"github.com/shapedtime/momoshtrem/internal/recommend"
)

// /settings/ai and its key are served with or without a key; the loop's
// client only with one.
func TestWireAI(t *testing.T) {
	wire := func(env string) (*aiCore, api.Options) {
		t.Helper()
		keys, err := aicore.NewKeys(context.Background(), aicore.KeysConfig{Env: env})
		if err != nil {
			t.Fatal(err)
		}
		var opts api.Options
		return wireAI(aiDeps{cfg: config.DefaultConfig(), keys: keys}, &opts), opts
	}
	core, opts := wire("")
	if opts.AISettings == nil || opts.AIKey == nil || core.settings == nil || core.ledger == nil || core.client() != nil {
		t.Errorf("without a key: settings %v, key %v, client %v", opts.AISettings, opts.AIKey, core.client())
	}
	core, opts = wire("sk-test")
	if opts.AISettings == nil || core.client() == nil {
		t.Errorf("with a key: settings %v, client %v", opts.AISettings, core.client())
	}
	core.Close()
}

// A key saved in Settings turns the picks, Ask and the usage page on in the
// running service, survives a restart, and turns them off again when it's
// removed (#287).
func TestWireKey_Live(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[],"has_more":false}`))
	}))
	defer srv.Close()
	t.Setenv("ANTHROPIC_BASE_URL", srv.URL)

	db := openWireDB(t)
	ctx := context.Background()
	cfg := config.DefaultConfig()
	cfg.Security.SecretKey = strings.Repeat("k", 32)
	keys, err := newKeys(ctx, cfg, db)
	if err != nil {
		t.Fatal(err)
	}
	d := aiDeps{cfg: cfg, keys: keys, db: db, settings: library.NewSettingsRepository(db), aiStore: library.NewAIStore(db),
		members: member.NewService(library.NewMemberRepository(db))}
	var opts api.Options
	core := wireAI(d, &opts)
	recs := wireRecs(d, core, &opts)
	defer recs.Close()
	ask := wireAsk(d, core, recs, &opts)
	defer ask.Close()

	me := member.WithID(ctx, 1)
	check := func(when string, on bool) {
		t.Helper()
		home, err := opts.Recommendations.Home(me)
		if err != nil || home.Configured != on || home.Enabled != on {
			t.Errorf("%s: home = %+v, %v", when, home, err)
		}
		if usage, err := opts.AISettings.AIUsage(me); err != nil || usage.Configured != on {
			t.Errorf("%s: usage = %+v, %v", when, usage, err)
		}
		if _, err := opts.Recommendations.Refresh(me); errors.Is(err, recommend.ErrUnavailable) == on || err == nil {
			t.Errorf("%s: refresh = %v", when, err) // with a key: no history yet
		}
		// The key is checked first, then the thread.
		want, unknown := recommend.ErrUnavailable, int64(999)
		if on {
			want = recommend.ErrNotFound
		}
		if _, err := opts.Ask.Ask(me, recommend.AskRequest{ThreadID: &unknown, Message: "anime"}); !errors.Is(err, want) {
			t.Errorf("%s: ask = %v, want %v", when, err, want)
		}
	}
	check("without a key", false)
	if _, err := opts.AIKey.Save(ctx, "sk-ant-test"); err != nil {
		t.Fatal(err)
	}
	check("with a saved key", true)
	if again, err := newKeys(ctx, cfg, db); err != nil || again.Current().Reveal() != "sk-ant-test" {
		t.Errorf("after a restart = %+v, %v", again.Status(), err)
	}
	if _, err := opts.AIKey.Remove(ctx); err != nil {
		t.Fatal(err)
	}
	check("once it's removed", false)
}
