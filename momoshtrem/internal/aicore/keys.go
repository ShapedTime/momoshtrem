package aicore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	"github.com/shapedtime/momoshtrem/internal/library"
	"github.com/shapedtime/momoshtrem/internal/secret"
)

// Where the key in use comes from (KeyStatus.Source).
const (
	KeySourceSaved = "saved" // set in Settings
	KeySourceEnv   = "env"   // ANTHROPIC_API_KEY or config.yaml
	KeySourceNone  = "none"
)

const (
	// keySecretName is the saved key's name in app_secrets, and what its
	// ciphertext is bound to.
	keySecretName = "anthropic:api_key"
	// keyCheckTimeout bounds testing a key, its retry included: well within
	// the web proxy's 30 s.
	keyCheckTimeout = 20 * time.Second
	// keyWriteTimeout bounds storing or deleting it.
	keyWriteTimeout = 5 * time.Second
	// workspaceHeader is what Anthropic's error names when a key covers a
	// whole organization, and so works only with a workspace beside it.
	workspaceHeader = "anthropic-workspace-id"
)

var (
	// ErrKeyStorage: there's no valid SECRET_KEY to seal a key with, so
	// none can be saved.
	ErrKeyStorage = errors.New("saving a key needs SECRET_KEY")
	// ErrKeyUnchecked: Anthropic didn't answer, so the key couldn't be
	// tested. Nothing was saved.
	ErrKeyUnchecked = errors.New("couldn't reach Anthropic to test the key")
)

// KeyStore keeps the saved key, sealed (library.AppSecretRepository).
type KeyStore interface {
	AppSecret(ctx context.Context, name string) (*library.AppSecret, error)
	PutAppSecret(ctx context.Context, name string, sealed []byte) (time.Time, error)
	DeleteAppSecret(ctx context.Context, name string) error
}

// KeysConfig configures Keys.
type KeysConfig struct {
	// Env is ANTHROPIC_API_KEY (or config.yaml's), used while no key is
	// saved; "" when unset.
	Env string
	// Box seals the saved key; nil without a valid SECRET_KEY.
	Box *secret.Box
	// Store keeps it; nil saves nothing (tests).
	Store KeyStore
	// Options are added to the client that tests a key: the fake server's
	// in tests.
	Options []option.RequestOption
}

// KeyStatus is what the API says about the key: never the key, nor any
// part of it.
type KeyStatus struct {
	// Source is where the key in use comes from: saved, env or none.
	Source string `json:"source"`
	// UpdatedAt is when the saved key was saved; null without one.
	UpdatedAt *time.Time `json:"updated_at"`
	// CanStore: SECRET_KEY is valid, so a key can be saved.
	CanStore bool `json:"can_store"`
	// Unreadable: a key is saved, but SECRET_KEY changed (or is gone), so
	// it can't be opened. The env key is used if there is one.
	Unreadable bool `json:"unreadable"`
}

// Keys holds the Anthropic key every AI feature uses: the one saved in
// Settings, else the env's. It changes while the service runs, so ask for
// Current as a piece of work starts, and use that key to its end: a run in
// flight isn't cut off by a change. Safe for concurrent use.
type Keys struct {
	env   Key
	box   *secret.Box
	store KeyStore
	opts  []option.RequestOption
	log   *slog.Logger

	// write serializes a store write with the switch that follows it, so
	// the key in use is always the one stored last.
	write sync.Mutex

	mu         sync.RWMutex
	saved      Key
	savedAt    *time.Time
	unreadable bool
	onChange   func()
}

// NewKeys reads the saved key. One that can't be opened isn't an error:
// its status says so, and the env key is used.
func NewKeys(ctx context.Context, cfg KeysConfig) (*Keys, error) {
	k := &Keys{env: NewKey(cfg.Env), box: cfg.Box, store: cfg.Store, opts: cfg.Options,
		log: slog.With("component", "aicore")}
	if k.store == nil {
		return k, nil
	}
	stored, err := k.store.AppSecret(ctx, keySecretName)
	if err != nil {
		return nil, err
	}
	if stored == nil {
		return k, nil
	}
	k.savedAt = &stored.UpdatedAt
	if k.box == nil {
		k.unreadable = true
	} else if plain, err := k.box.Open(stored.Sealed, keySecretName); err != nil {
		k.unreadable = true
	} else {
		k.saved = NewKey(string(plain))
	}
	if k.unreadable {
		k.log.Warn("The saved Anthropic key can't be opened: SECRET_KEY changed or is missing. Save it again in Settings › AI & picks",
			"using", k.Status().Source)
	}
	return k, nil
}

// Current is the key to use now; not Set without one.
func (k *Keys) Current() Key {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.current()
}

func (k *Keys) current() Key {
	if k.saved.Set() {
		return k.saved
	}
	return k.env
}

// Configured reports whether there is a key: the AI features are on.
func (k *Keys) Configured() bool { return k.Current().Set() }

// Status is what may be shown about the key.
func (k *Keys) Status() KeyStatus {
	k.mu.RLock()
	defer k.mu.RUnlock()
	s := KeyStatus{Source: KeySourceNone, CanStore: k.canStore(), Unreadable: k.unreadable}
	switch {
	case k.saved.Set():
		s.Source = KeySourceSaved
	case k.env.Set():
		s.Source = KeySourceEnv
	}
	if k.savedAt != nil {
		at := *k.savedAt
		s.UpdatedAt = &at
	}
	return s
}

func (k *Keys) canStore() bool { return k.box != nil && k.store != nil }

// OnChange installs a function called after the key changes (the picks'
// scheduler plans again).
func (k *Keys) OnChange(fn func()) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.onChange = fn
}

// Save tests a pasted key with Anthropic, stores it sealed and uses it
// from now on, over the env's. It saves nothing on an error: ErrKeyStorage,
// *KeyError (it isn't a key, or Anthropic won't take it), ErrKeyUnchecked,
// or the store's.
func (k *Keys) Save(ctx context.Context, text string) (KeyStatus, error) {
	if !k.canStore() {
		return KeyStatus{}, ErrKeyStorage
	}
	key, err := parseKey(text)
	if err != nil {
		return KeyStatus{}, err
	}
	if err := k.check(ctx, key); err != nil {
		return KeyStatus{}, err
	}
	sealed := k.box.Seal([]byte(key.Reveal()), keySecretName)
	err = k.change(ctx, func(wctx context.Context) error {
		at, err := k.store.PutAppSecret(wctx, keySecretName, sealed)
		if err != nil {
			return err
		}
		k.use(key, &at)
		return nil
	})
	if err != nil {
		return KeyStatus{}, err
	}
	k.log.Info("Anthropic key saved in Settings; the AI features use it from now on")
	return k.Status(), nil
}

// Remove forgets the saved key, readable or not: the env's is used, if
// there is one.
func (k *Keys) Remove(ctx context.Context) (KeyStatus, error) {
	if k.store == nil {
		return k.Status(), nil
	}
	err := k.change(ctx, func(wctx context.Context) error {
		if err := k.store.DeleteAppSecret(wctx, keySecretName); err != nil {
			return err
		}
		k.use(Key{}, nil)
		return nil
	})
	if err != nil {
		return KeyStatus{}, err
	}
	status := k.Status()
	k.log.Info("Saved Anthropic key removed", "using", status.Source)
	return status, nil
}

// change runs one write and the switch after it, then tells the listener.
// The write outlives the request: a closed tab mustn't leave the database
// and the key in use apart.
func (k *Keys) change(ctx context.Context, write func(context.Context) error) error {
	k.write.Lock()
	defer k.write.Unlock()
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), keyWriteTimeout)
	defer cancel()
	if err := write(wctx); err != nil {
		return err
	}
	k.mu.RLock()
	onChange := k.onChange
	k.mu.RUnlock()
	if onChange != nil {
		onChange()
	}
	return nil
}

func (k *Keys) use(key Key, at *time.Time) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.saved, k.savedAt, k.unreadable = key, at, false
}

// check asks Anthropic for one model with the key: GET /v1/models is free
// and sends no prompt. Its errors never carry the SDK's, whose request
// holds the key.
func (k *Keys) check(ctx context.Context, key Key) error {
	cctx, cancel := context.WithTimeout(ctx, keyCheckTimeout)
	defer cancel()
	opts := append([]option.RequestOption{option.WithAPIKey(key.Reveal()), option.WithMaxRetries(1)}, k.opts...)
	client := anthropic.NewClient(opts...)
	_, err := client.Models.List(cctx, anthropic.ModelListParams{Limit: anthropic.Int(1)})
	if err == nil {
		return nil
	}
	var api *APIError
	if err := ClassifyError(ctx, err); !errors.As(err, &api) {
		return err // the caller gave up
	}
	k.log.Warn("The Anthropic key wasn't saved: its test failed", "status", api.StatusCode, "type", api.Type)
	if !errors.Is(api, ErrRejected) {
		return fmt.Errorf("%w (%v)", ErrKeyUnchecked, api)
	}
	var sdk *anthropic.Error
	switch {
	case errors.As(err, &sdk) && strings.Contains(sdk.RawJSON(), workspaceHeader):
		return &KeyError{Message: "That key covers a whole organization. Create one for a single workspace in the Claude Console, and use that."}
	case api.StatusCode == http.StatusUnauthorized:
		return &KeyError{Message: "Anthropic doesn't accept that key. Check that you copied all of it, and that it hasn't expired or been deleted."}
	case api.StatusCode == http.StatusForbidden:
		return &KeyError{Message: "That key isn't allowed to use the Claude API. Check its workspace role in the Claude Console."}
	default:
		return &KeyError{Message: fmt.Sprintf("Anthropic refused that key (%d). Check it in the Claude Console.", api.StatusCode)}
	}
}
