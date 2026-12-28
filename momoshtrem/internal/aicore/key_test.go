package aicore

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// A key never prints: not with any verb, inside a struct (an unexported
// field too, where fmt can't call its methods), in JSON or in a log.
func TestKey_NeverPrints(t *testing.T) {
	const plain = "sk-ant-marker-7f3a"
	key := NewKey(plain)
	type holder struct {
		Name   string
		Key    Key
		hidden Key
	}
	h := holder{Name: "h", Key: key, hidden: key}

	var out bytes.Buffer
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"} {
		for _, v := range []any{key, &key, h, &h, []Key{key}, map[string]Key{"k": key}, fmt.Errorf("bad %v", key)} {
			fmt.Fprintf(&out, verb+"\n", v)
		}
	}
	fmt.Fprintln(&out, key, h)
	for _, v := range []any{key, h, &h} {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(raw)
	}
	for _, handler := range []slog.Handler{slog.NewTextHandler(&out, nil), slog.NewJSONHandler(&out, nil)} {
		slog.New(handler).Info("key", "key", key, "holder", h, "ptr", &h)
	}
	for _, leak := range []string{plain, "marker", fmt.Sprintf("%x", plain), fmt.Sprintf("%X", plain)} {
		if strings.Contains(out.String(), leak) {
			t.Errorf("the key leaked as %q in:\n%s", leak, out.String())
		}
	}
	if key.String() != "[redacted]" || key.Reveal() != plain || !key.Set() {
		t.Errorf("key = %s, set %v", key, key.Set())
	}
	if none := NewKey(""); none.Set() || none.Reveal() != "" || none.String() != "" {
		t.Errorf("no key = %q, set %v", none.String(), none.Set())
	}
}

func TestParseKey(t *testing.T) {
	if key, err := parseKey("  sk-ant-api03-abc_DEF\r\n"); err != nil || key.Reveal() != "sk-ant-api03-abc_DEF" {
		t.Errorf("a pasted key = %q, %v", key.Reveal(), err)
	}
	for _, text := range []string{"", " \n", "sk-ant abc", "sk-ant\nabc", "sk-ant-…", strings.Repeat("k", maxKeyLength+1)} {
		_, err := parseKey(text)
		var refused *KeyError
		if !errors.As(err, &refused) {
			t.Errorf("parseKey(%.20q) = %v, want a KeyError", text, err)
		} else if strings.TrimSpace(text) != "" && strings.Contains(refused.Message, text) {
			t.Errorf("the message quotes the input: %q", refused.Message)
		}
	}
}
