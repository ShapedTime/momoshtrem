package ai

import (
	"context"

	"github.com/shapedtime/momoshtrem/internal/identify"
)

// Live is the resolver on the Anthropic key of the moment (aicore.Keys):
// the key can be set, replaced or removed in Settings while the service
// runs. Each Resolve takes the key as it starts and keeps it to its end.
// Without one it answers nothing, so the rules' proposals stand.
type Live struct {
	key func() string
	cfg Config
}

var _ identify.LiveResolver = (*Live)(nil)

// NewLive returns a resolver that asks key for the API key; cfg's APIKey
// is ignored. A model without a price is an error, as in New.
func NewLive(key func() string, cfg Config) (*Live, error) {
	if _, err := newResolver(nil, cfg); err != nil {
		return nil, err
	}
	return &Live{key: key, cfg: cfg}, nil
}

// Available reports whether there is a key now.
func (l *Live) Available() bool { return l.key() != "" }

// Resolve is Resolver.Resolve on the current key.
func (l *Live) Resolve(ctx context.Context, in identify.ResolveInput) (identify.ResolveOutput, error) {
	cfg := l.cfg
	if cfg.APIKey = l.key(); cfg.APIKey == "" {
		return identify.NoopResolver{}.Resolve(ctx, in)
	}
	r, err := New(cfg)
	if err != nil {
		return identify.ResolveOutput{}, err
	}
	return r.Resolve(ctx, in)
}
