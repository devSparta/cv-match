package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"uuid"

	"edu.local/backend/internal/requestid"
)

type ctxKey string

func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if _, err := uuid.Parse(id); err != nil {
			b := make([]byte, 16)
			if _, err := rand.Read(b); err != nil {
				writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка создания id запроса", "")
				return
			}

			id = hex.EncodeToString(b)
		}

		ctx := requestid.WithContext(r.Context(), id)
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func requestIDFromContext(ctx context.Context) string {
	return requestid.FromContext(ctx)
}
