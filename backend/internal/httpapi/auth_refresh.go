package httpapi

import (
	"errors"
	"net/http"

	"edu.local/backend/internal/auth"
)

func (app *App) refresh(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("edu_refresh")
	if err != nil || cookie.Value == "" {
		writeError(w, r, http.StatusUnauthorized, "refresh_invalid", "Войдите заново: токен обновления отсутствует или недействителен", "")
		return
	}

	pair, err := app.Sessions.RotatePair(cookie.Value)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrRefreshExpired):
			writeError(w, r, http.StatusUnauthorized, "refresh_expired", "Срок обновления сеанса истёк. Войдите заново", "")
		case errors.Is(err, auth.ErrRefreshInvalid):
			writeError(w, r, http.StatusUnauthorized, "refresh_invalid", "Токен обновления недействителен. Войдите заново", "")
		default:
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось обновить сеанс", "")
		}
		return
	}

	setPairCookies(w, pair)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}
