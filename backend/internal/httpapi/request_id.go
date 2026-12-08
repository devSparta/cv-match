package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"

	"edu.local/backend/internal/requestid"
)

type ctxKey string

func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		b := make([]byte, 16)
		_, err := rand.Read(b)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка создания id запроса", "")
			return
		}

		id := hex.EncodeToString(b)

		ctx := requestid.WithContext(r.Context(), id)

		w.Header().Set("X-Request-ID", id)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func requestIDFromContext(ctx context.Context) string {
	return requestid.FromContext(ctx)
}
