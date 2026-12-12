package oauth2

import (
	"context"
	"net/http"
)

type TokenSource interface{}

type contextKey struct{}

var HTTPClient contextKey

func NewClient(ctx context.Context, src TokenSource) *http.Client { return nil }
