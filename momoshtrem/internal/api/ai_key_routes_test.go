package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shapedtime/momoshtrem/internal/aicore"
	"github.com/shapedtime/momoshtrem/internal/aicore/fake"
	"github.com/shapedtime/momoshtrem/internal/library"
	"github.com/shapedtime/momoshtrem/internal/secret"
)

type fakeAIKey struct {
	status aicore.KeyStatus
	saved  []string
	err    error
}

func (f *fakeAIKey) Status() aicore.KeyStatus { return f.status }

func (f *fakeAIKey) Save(_ context.Context, key string) (aicore.KeyStatus, error) {
	f.saved = append(f.saved, key)
	return f.status, f.err
}

func (f *fakeAIKey) Remove(context.Context) (aicore.KeyStatus, error) { return f.status, f.err }

func TestAIKeyRoutes(t *testing.T) {
	at := time.Date(2026, 12, 28, 20, 0, 0, 0, time.UTC)
	f := &fakeAIKey{status: aicore.KeyStatus{Source: aicore.KeySourceSaved, UpdatedAt: &at, CanStore: true}}
	s := newTestServer(Options{AIKey: f})
	want := `{"source":"saved","updated_at":"2026-12-28T20:00:00Z","can_store":true,"unreadable":false}`
	for _, req := range [][2]string{{"GET", ""}, {"PUT", `{"api_key":"sk-ant-marker"}`}, {"DELETE", ""}} {
		rec := doBody(t, s, req[0], "/api/settings/ai/key", req[1])
		if rec.Code != 200 || rec.Body.String() != want || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s = %d %s (Cache-Control %q)", req[0], rec.Code, rec.Body, rec.Header().Get("Cache-Control"))
		}
	}
	if len(f.saved) != 1 || f.saved[0] != "sk-ant-marker" {
		t.Errorf("saved %d keys", len(f.saved))
	}

	// Bodies that aren't one: nothing reaches Save, and nothing is quoted.
	for _, tt := range []struct {
		body string
		code int
	}{
		{`sk-ant-marker`, 400}, {`"sk-ant-marker"`, 400}, {`null`, 400}, {``, 400},
		{`{}`, 422}, {`{"api_key":null}`, 422}, {`{"api_key":["sk-ant-marker"]}`, 422}, {`{"key":"sk-ant-marker"}`, 422},
		{`{"api_key":"` + strings.Repeat("sk-ant-marker", 1000) + `"}`, 400},
	} {
		rec := doBody(t, s, "PUT", "/api/settings/ai/key", tt.body)
		if rec.Code != tt.code || strings.Contains(rec.Body.String(), "marker") {
			t.Errorf("PUT %.40s = %d %s, want %d", tt.body, rec.Code, rec.Body, tt.code)
		}
	}
	if len(f.saved) != 1 {
		t.Errorf("a bad body reached Save: %d", len(f.saved))
	}

	for _, tt := range []struct {
		err    error
		status int
		code   string
		field  string
	}{
		{&aicore.KeyError{Message: "Anthropic doesn't accept that key."}, 422, CodeValidationError, "api_key"},
		{aicore.ErrKeyStorage, 503, CodeUnavailable, ""},
		{fmt.Errorf("%w (503)", aicore.ErrKeyUnchecked), 502, CodeAnthropicUnavailable, ""},
		{context.Canceled, 499, CodeClientClosed, ""},
		{errors.New("db down"), 500, CodeInternalError, ""},
	} {
		f.err = tt.err
		rec := doBody(t, s, "PUT", "/api/settings/ai/key", `{"api_key":"sk-ant-marker"}`)
		if e := errorOf(t, rec.Body.Bytes()); rec.Code != tt.status || e.Code != tt.code || e.Field != tt.field ||
			rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%v = %d %s", tt.err, rec.Code, rec.Body)
		}
	}

	if rec := doBody(t, newTestServer(Options{}), "GET", "/api/settings/ai/key", ""); rec.Code != 503 {
		t.Errorf("not wired = %d", rec.Code)
	}
}

// The key end to end, over Postgres and a fake Anthropic: whatever happens
// to it, it's in no response, no log line and no table but as ciphertext
// (#287).
func TestAIKey_LeaksNowhere(t *testing.T) {
	const good, bad = "sk-ant-marker-good", "sk-ant-marker-bad"
	db := openRerunDB(t)
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	srv := fake.New(t)
	srv.HandleModels(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if key := r.Header.Get("X-Api-Key"); key != good {
			w.WriteHeader(http.StatusUnauthorized)
			// Even an upstream error that echoes the key mustn't pass it on.
			fmt.Fprintf(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key: %s"}}`, key)
			return
		}
		fmt.Fprint(w, `{"data":[],"has_more":false}`)
	})
	box, err := secret.New(strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	keys, err := aicore.NewKeys(context.Background(), aicore.KeysConfig{Box: box, Store: library.NewAppSecretRepository(db), Options: srv.Options()})
	if err != nil {
		t.Fatal(err)
	}
	s := newTestServer(Options{AIKey: keys})
	var answers bytes.Buffer
	send := func(method, body string, want int) aicore.KeyStatus {
		t.Helper()
		rec := doBody(t, s, method, "/api/settings/ai/key", body)
		answers.WriteString(fmt.Sprint(rec.Header()) + rec.Body.String())
		if rec.Code != want {
			t.Fatalf("%s = %d %s, want %d", method, rec.Code, rec.Body, want)
		}
		var status aicore.KeyStatus
		_ = json.Unmarshal(rec.Body.Bytes(), &status)
		return status
	}

	send("PUT", `{"api_key":"`+bad+`"}`, 422)
	if got := send("GET", "", 200); got.Source != aicore.KeySourceNone || !got.CanStore {
		t.Errorf("after a refused key = %+v", got)
	}
	if got := send("PUT", `{"api_key":"`+good+`"}`, 200); got.Source != aicore.KeySourceSaved || got.UpdatedAt == nil {
		t.Errorf("saved = %+v", got)
	}
	if got := send("GET", "", 200); got.Source != aicore.KeySourceSaved || keys.Current().Reveal() != good {
		t.Errorf("after saving = %+v", got)
	}

	for name, text := range map[string]string{"responses": answers.String(), "logs": logs.String(), "database": dumpTables(t, db)} {
		if text == "" {
			t.Errorf("no %s to check", name)
		}
		for _, leak := range []string{"marker", fmt.Sprintf("%x", "marker")} {
			if strings.Contains(text, leak) {
				t.Errorf("the key leaked into the %s:\n%s", name, text)
			}
		}
	}

	if got := send("DELETE", "", 200); got.Source != aicore.KeySourceNone || keys.Configured() {
		t.Errorf("removed = %+v", got)
	}
	var rows int
	if err := db.QueryRow(`SELECT count(*) FROM app_secrets`).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("%d secrets left, %v", rows, err)
	}
}

// dumpTables is every row of the tables a setting could land in, as text
// (bytea as hex).
func dumpTables(t *testing.T, db *library.DB) string {
	t.Helper()
	var out strings.Builder
	for _, table := range []string{"app_secrets", "app_settings", "ai_cache", "ai_usage"} {
		rows, err := db.Query(`SELECT t::text FROM ` + table + ` t`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var row sql.NullString
			if err := rows.Scan(&row); err != nil {
				t.Fatal(err)
			}
			out.WriteString(table + ": " + row.String + "\n")
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			t.Fatal(err)
		}
	}
	return out.String()
}
