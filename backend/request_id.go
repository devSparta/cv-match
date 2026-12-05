package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
)

type ctxKey string

const requestIDKey ctxKey = "request_id"

func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		b := make([]byte, 16)
		_, err := rand.Read(b)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка создания id запроса", "")
			return
		}

		id := hex.EncodeToString(b)

		ctx := context.WithValue(r.Context(), requestIDKey, id)

		w.Header().Set("X-Request-ID", id)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func requestIDFromContext(ctx context.Context) string {
	ctxVal := ctx.Value(requestIDKey)

	v, ok := ctxVal.(string)
	if !ok {
		return ""
	}

	return v
}
