package aicore_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shapedtime/momoshtrem/internal/aicore"
	"github.com/shapedtime/momoshtrem/internal/aicore/fake"
	"github.com/shapedtime/momoshtrem/internal/library"
	"github.com/shapedtime/momoshtrem/internal/secret"
)

const (
	savedKey = "sk-ant-marker-saved"
	envKey   = "sk-ant-marker-env"
)

// keyStore is app_secrets in memory.
type keyStore struct {
	mu   sync.Mutex
	rows map[string]library.AppSecret
	err  error
}

func (s *keyStore) AppSecret(_ context.Context, name string) (*library.AppSecret, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if row, ok := s.rows[name]; ok {
		return &row, s.err
	}
	return nil, s.err
}

func (s *keyStore) PutAppSecret(ctx context.Context, name string, sealed []byte) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := errors.Join(s.err, ctx.Err()); err != nil {
		return time.Time{}, err
	}
	if s.rows == nil {
		s.rows = map[string]library.AppSecret{}
	}
	at := time.Date(2026, 12, 28, 20, 0, 0, 0, time.UTC)
	s.rows[name] = library.AppSecret{Sealed: sealed, UpdatedAt: at}
	return at, nil
}

func (s *keyStore) DeleteAppSecret(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		delete(s.rows, name)
	}
	return s.err
}

func box(t *testing.T, key string) *secret.Box {
	t.Helper()
	b, err := secret.New(strings.Repeat(key, 32))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// keyAPI is a fake Anthropic that answers a key's test with status, and
// body when it's an error.
func keyAPI(t *testing.T, status int, body string) *fake.Server {
	t.Helper()
	srv := fake.New(t)
	srv.HandleModels(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if body == "" {
			body = `{"data": [], "has_more": false, "first_id": null, "last_id": null}`
		}
		_, _ = w.Write([]byte(body))
	})
	return srv
}

func newKeys(t *testing.T, cfg aicore.KeysConfig) *aicore.Keys {
	t.Helper()
	keys, err := aicore.NewKeys(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

// The saved key wins over the env's, survives a restart sealed, and gives
// way to the env's again once removed; each change is told.
func TestKeys_SaveAndRemove(t *testing.T) {
	ctx := context.Background()
	srv, store := keyAPI(t, 200, ""), &keyStore{}
	cfg := aicore.KeysConfig{Env: envKey, Box: box(t, "k"), Store: store, Options: srv.Options()}
	keys := newKeys(t, cfg)
	changes := 0
	keys.OnChange(func() { changes++ })
	if s := keys.Status(); s.Source != aicore.KeySourceEnv || !s.CanStore || s.UpdatedAt != nil || s.Unreadable || keys.Current().Reveal() != envKey {
		t.Errorf("before = %+v", s)
	}

	status, err := keys.Save(ctx, " "+savedKey+"\n")
	if err != nil || status.Source != aicore.KeySourceSaved || status.UpdatedAt == nil || changes != 1 {
		t.Fatalf("Save = %+v, %v; %d changes", status, err, changes)
	}
	if keys.Current().Reveal() != savedKey || !keys.Configured() {
		t.Error("the saved key isn't in use")
	}
	reqs := srv.Requests()
	if len(reqs) != 1 || reqs[0].Method != http.MethodGet || reqs[0].Header.Get("X-Api-Key") != savedKey || len(reqs[0].Body) != 0 {
		t.Errorf("the test sent %d requests; want one GET with the new key and no body", len(reqs))
	}
	for name, row := range store.rows {
		if bytes.Contains(row.Sealed, []byte("marker")) {
			t.Errorf("%s holds the key in plain text", name)
		}
	}

	if again := newKeys(t, cfg); again.Current().Reveal() != savedKey || again.Status().Source != aicore.KeySourceSaved {
		t.Errorf("after a restart = %+v", again.Status())
	}
	status, err = keys.Remove(ctx)
	if err != nil || status.Source != aicore.KeySourceEnv || status.UpdatedAt != nil || changes != 2 || keys.Current().Reveal() != envKey {
		t.Errorf("Remove = %+v, %v; %d changes", status, err, changes)
	}
	if len(store.rows) != 0 {
		t.Error("the removed key is still stored")
	}
	if status, err := keys.Remove(ctx); err != nil || status.Source != aicore.KeySourceEnv {
		t.Errorf("removing none = %+v, %v", status, err)
	}

	cfg.Env = ""
	if none := newKeys(t, cfg); none.Configured() || none.Status().Source != aicore.KeySourceNone {
		t.Errorf("no key at all = %+v", none.Status())
	}
}

// A key Anthropic doesn't take, one that can't be tested, and one that
// can't be sealed or stored change nothing; no error holds the key.
func TestKeys_SaveRefused(t *testing.T) {
	apiError := func(typ, message string) string {
		return `{"type": "error", "error": {"type": "` + typ + `", "message": "` + message + `"}, "request_id": "req_1"}`
	}
	for _, tt := range []struct {
		name   string
		status int
		body   string
		noBox  bool
		dbErr  error
		// refused is part of a *KeyError's message; is, a sentinel.
		refused string
		is      error
	}{
		{name: "rejected", status: 401, body: apiError("authentication_error", "invalid x-api-key"), refused: "doesn't accept that key"},
		{name: "no permission", status: 403, body: apiError("permission_error", "no"), refused: "isn't allowed"},
		{name: "a whole organization's", status: 400, refused: "single workspace", body: apiError("invalid_request_error",
			"This API key is not scoped to a workspace, so this request must include the anthropic-workspace-id header with the ID of the workspace to use.")},
		{name: "another 400", status: 400, body: apiError("invalid_request_error", "on hold"), refused: "refused that key (400)"},
		{name: "rate limited", status: 429, body: apiError("rate_limit_error", "slow down"), is: aicore.ErrKeyUnchecked},
		{name: "overloaded", status: 529, body: apiError("overloaded_error", "busy"), is: aicore.ErrKeyUnchecked},
		{name: "no SECRET_KEY", status: 200, noBox: true, is: aicore.ErrKeyStorage},
		{name: "the database is down", status: 200, dbErr: errors.New("db down")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := &keyStore{}
			cfg := aicore.KeysConfig{Env: envKey, Box: box(t, "k"), Store: store, Options: keyAPI(t, tt.status, tt.body).Options()}
			if tt.noBox {
				cfg.Box = nil
			}
			keys := newKeys(t, cfg)
			keys.OnChange(func() { t.Error("a refused key was told as a change") })
			store.err = tt.dbErr

			_, err := keys.Save(context.Background(), savedKey)
			var refused *aicore.KeyError
			switch {
			case err == nil:
				t.Fatal("saved")
			case tt.refused != "" && (!errors.As(err, &refused) || !strings.Contains(refused.Message, tt.refused)):
				t.Errorf("err = %v, want a KeyError with %q", err, tt.refused)
			case tt.is != nil && !errors.Is(err, tt.is):
				t.Errorf("err = %v, want %v", err, tt.is)
			case tt.dbErr != nil && !errors.Is(err, tt.dbErr):
				t.Errorf("err = %v, want %v", err, tt.dbErr)
			}
			if strings.Contains(err.Error(), "marker") {
				t.Errorf("the error holds the key: %v", err)
			}
			if len(store.rows) != 0 || keys.Current().Reveal() != envKey || keys.Status().Source != aicore.KeySourceEnv {
				t.Errorf("a refused key changed something: %+v, %d rows", keys.Status(), len(store.rows))
			}
		})
	}
}

// With another SECRET_KEY, or none, the saved key can't be opened: its
// status says so, the env's key is used, and it can be saved again or
// removed.
func TestKeys_Unreadable(t *testing.T) {
	ctx := context.Background()
	srv, store := keyAPI(t, 200, ""), &keyStore{}
	if _, err := newKeys(t, aicore.KeysConfig{Box: box(t, "k"), Store: store, Options: srv.Options()}).Save(ctx, savedKey); err != nil {
		t.Fatal(err)
	}
	keys := newKeys(t, aicore.KeysConfig{Env: envKey, Store: store})
	if s := keys.Status(); !s.Unreadable || s.CanStore || s.Source != aicore.KeySourceEnv || s.UpdatedAt == nil {
		t.Errorf("without SECRET_KEY = %+v", s)
	}
	keys = newKeys(t, aicore.KeysConfig{Box: box(t, "x"), Store: store, Options: srv.Options()})
	if s := keys.Status(); !s.Unreadable || !s.CanStore || s.Source != aicore.KeySourceNone || keys.Configured() {
		t.Errorf("another SECRET_KEY = %+v", s)
	}
	if s, err := keys.Save(ctx, savedKey); err != nil || s.Unreadable || s.Source != aicore.KeySourceSaved {
		t.Errorf("saved again = %+v, %v", s, err)
	}
	keys = newKeys(t, aicore.KeysConfig{Env: envKey, Store: store})
	if s, err := keys.Remove(ctx); err != nil || s.Unreadable || len(store.rows) != 0 {
		t.Errorf("removed unread = %+v, %v", s, err)
	}

	store.err = errors.New("db down")
	if _, err := aicore.NewKeys(ctx, aicore.KeysConfig{Store: store}); !errors.Is(err, store.err) {
		t.Errorf("a failed read = %v", err)
	}
}

// A request that goes away while the key is tested saves nothing.
func TestKeys_SaveCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	srv, store := fake.New(t), &keyStore{}
	srv.HandleModels(func(_ http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
	})
	keys := newKeys(t, aicore.KeysConfig{Box: box(t, "k"), Store: store, Options: srv.Options()})
	if _, err := keys.Save(ctx, savedKey); !errors.Is(err, context.Canceled) || len(store.rows) != 0 || keys.Configured() {
		t.Errorf("Save = %v, %d rows", err, len(store.rows))
	}
}
