package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/shapedtime/momoshtrem/internal/aicore"
)

// maxKeyBody bounds PUT /settings/ai/key's body.
const maxKeyBody = 4 << 10

// AIKey serves the Anthropic key's settings (#287; aicore.Keys). The key
// goes in and never comes out: every answer is its status.
type AIKey interface {
	Status() aicore.KeyStatus
	// Save tests the key and uses it from now on. aicore.ErrKeyStorage,
	// *aicore.KeyError or aicore.ErrKeyUnchecked save nothing.
	Save(ctx context.Context, key string) (aicore.KeyStatus, error)
	// Remove goes back to the env's key, if there is one.
	Remove(ctx context.Context) (aicore.KeyStatus, error)
}

// registerAIKeyRoutes adds GET/PUT/DELETE /settings/ai/key. Without
// Options.AIKey they answer 503.
func (s *Server) registerAIKeyRoutes(api *gin.RouterGroup) {
	key := api.Group("/settings/ai/key", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if s.opts.AIKey == nil {
			errorResponse(c, http.StatusServiceUnavailable, "The Anthropic key can't be set here")
			c.Abort()
		}
	})
	key.GET("", s.getAIKey)
	key.PUT("", s.putAIKey)
	key.DELETE("", s.deleteAIKey)
}

// GET /settings/ai/key → KeyStatus
func (s *Server) getAIKey(c *gin.Context) { c.JSON(http.StatusOK, s.opts.AIKey.Status()) }

// PUT /settings/ai/key {api_key} → 200 KeyStatus. 422 names api_key when
// it isn't a key or Anthropic refuses it, 502 when it couldn't be tested,
// 503 without SECRET_KEY; none of them saves anything, and no error quotes
// what was sent.
func (s *Server) putAIKey(c *gin.Context) {
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, maxKeyBody))
	if err != nil {
		errorResponse(c, http.StatusBadRequest, "Couldn't read the body.")
		return
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(raw, &body); err != nil || body == nil {
		errorResponse(c, http.StatusBadRequest, "Send the key as a JSON object: {\"api_key\": \"…\"}.")
		return
	}
	var key *string
	if json.Unmarshal(body["api_key"], &key) != nil || key == nil {
		aiKeyErrorResponse(c, &aicore.KeyError{Message: "api_key must be a string"})
		return
	}
	status, err := s.opts.AIKey.Save(c.Request.Context(), *key)
	if err != nil {
		aiKeyErrorResponse(c, err)
		return
	}
	c.JSON(http.StatusOK, status)
}

// DELETE /settings/ai/key → 200 KeyStatus, with or without a saved key.
func (s *Server) deleteAIKey(c *gin.Context) {
	status, err := s.opts.AIKey.Remove(c.Request.Context())
	if err != nil {
		aiKeyErrorResponse(c, err)
		return
	}
	c.JSON(http.StatusOK, status)
}

func aiKeyErrorResponse(c *gin.Context, err error) {
	var refused *aicore.KeyError
	switch {
	case errors.As(err, &refused):
		c.JSON(http.StatusUnprocessableEntity, ErrorBody{Error: ErrorDetail{Code: CodeValidationError, Message: refused.Message, Field: "api_key"}})
	case errors.Is(err, aicore.ErrKeyStorage):
		errorResponse(c, http.StatusServiceUnavailable, "Saving a key needs SECRET_KEY in the server's .env: it encrypts the key.")
	case errors.Is(err, aicore.ErrKeyUnchecked):
		errorCodeResponse(c, http.StatusBadGateway, CodeAnthropicUnavailable, "Couldn't reach Anthropic to test the key, so it wasn't saved. Try again in a minute.")
	case errors.Is(err, context.Canceled):
		errorCodeResponse(c, StatusClientClosedRequest, CodeClientClosed, "The request was canceled")
	default:
		slog.Error("Anthropic key request failed", "method", c.Request.Method, "error", err)
		errorResponse(c, http.StatusInternalServerError, "Couldn't save the change to the Anthropic key.")
	}
}
