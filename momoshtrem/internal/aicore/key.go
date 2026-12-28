package aicore

import (
	"fmt"
	"log/slog"
	"strings"
)

// redacted is what a Key prints as, everywhere.
const redacted = "[redacted]"

// maxKeyLength is far above any key Anthropic issues.
const maxKeyLength = 512

// Key is an Anthropic API key that doesn't print: fmt, slog and
// encoding/json all write "[redacted]". It holds a pointer, so even fmt's
// reflection over a struct with an unexported Key writes an address, not
// the key. Only Reveal gives it, for the SDK client and the sealed box.
type Key struct {
	value *string
}

// NewKey wraps a key as given; "" is no key.
func NewKey(value string) Key {
	if value == "" {
		return Key{}
	}
	return Key{value: &value}
}

// Set reports whether there is a key.
func (k Key) Set() bool { return k.value != nil }

// Reveal is the key itself; "" when there's none.
func (k Key) Reveal() string {
	if k.value == nil {
		return ""
	}
	return *k.value
}

// String is "[redacted]", or "" without a key.
func (k Key) String() string {
	if k.value == nil {
		return ""
	}
	return redacted
}

// Format writes String for every verb, %#v and %x included.
func (k Key) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(k.String())) }

// LogValue is String.
func (k Key) LogValue() slog.Value { return slog.StringValue(k.String()) }

// MarshalJSON is String, quoted.
func (k Key) MarshalJSON() ([]byte, error) { return []byte(`"` + k.String() + `"`), nil }

// KeyError is a key that can't be used. Its message is for the user, and
// never holds the key or any part of it.
type KeyError struct {
	Message string
}

func (e *KeyError) Error() string { return e.Message }

// parseKey reads a key as someone pasted it: the spaces and line breaks
// around it go. Whether it works is Anthropic's to say (Keys.Save), so
// only what no key can be is refused here.
func parseKey(text string) (Key, error) {
	text = strings.TrimSpace(text)
	switch {
	case text == "":
		return Key{}, &KeyError{Message: "Paste an API key."}
	case len(text) > maxKeyLength:
		return Key{}, &KeyError{Message: "That's too long to be an API key."}
	}
	for _, r := range text {
		if r <= ' ' || r > '~' {
			return Key{}, &KeyError{Message: "An API key has no spaces or special characters. Copy it again."}
		}
	}
	return NewKey(text), nil
}
