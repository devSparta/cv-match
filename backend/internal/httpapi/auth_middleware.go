package httpapi

import (
	"context"
	"net/http"
)

const userIDKey ctxKey = "user_id"

func (app *App) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, ok := app.requireUser(w, r)
		if !ok {
			return
		}

		ctx := context.WithValue(r.Context(), userIDKey, userID)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func userIDFromContext(ctx context.Context) string {
	ctxVal := ctx.Value(userIDKey)
	v, ok := ctxVal.(string)
	if !ok {
		return ""
	}

	return v
}
