package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"edu.local/backend/internal/auth"
)

const maxBody = 1 << 20
const ttlAccess = auth.AccessTTL
const ttlRefresh = auth.RefreshTTL

func (app *App) login(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	if !app.LoginLimiter.Allow(ip, time.Now()) {
		writeError(w, r, http.StatusTooManyRequests, "rate_limited", "Слишком много попыток входа", "")
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_body", "Некорректный body", "")
		return
	}
	if len(body) > maxBody {
		writeError(w, r, http.StatusRequestEntityTooLarge, "body_too_large", "Body слишком длинное", "")
		return
	}

	var req User
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "Некорректный JSON", "")
		return
	}

	req.Email = strings.TrimSpace(req.Email)
	if req.Email == "" || req.Password == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_credentials", "Email и пароль обязательны", "")
		return
	}

	userId, userHash, err := GetUserByEmail(r.Context(), app.DB, req)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, r, http.StatusUnauthorized, "invalid_credentials", "Пароль или email неверны", "")
			return
		}

		writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка сервера", "")
		return
	}

	if !CheckPassword(userHash, req.Password) {
		writeError(w, r, http.StatusUnauthorized, "invalid_credentials", "Пароль или email неверны", "")
		return
	}

	previous, err := r.Cookie("edu_session")
	if err != nil && !errors.Is(err, http.ErrNoCookie) {
		writeError(w, r, http.StatusBadRequest, "invalid_cookie", "Ошибка получения cookie", "")
		return
	}
	previousRefresh, err := r.Cookie("edu_refresh")
	if err != nil && !errors.Is(err, http.ErrNoCookie) {
		writeError(w, r, http.StatusBadRequest, "invalid_cookie", "Ошибка получения cookie", "")
		return
	}

	pair, err := app.Sessions.CreatePair(userId)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка создания сессии", "")
		return
	}

	var previousAccessToken, previousRefreshToken string
	if previous != nil {
		previousAccessToken = previous.Value
	}
	if previousRefresh != nil {
		previousRefreshToken = previousRefresh.Value
	}
	app.Sessions.DeletePair(previousAccessToken, previousRefreshToken)

	setPairCookies(w, pair)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}

func (app *App) requireUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	cookie, err := r.Cookie("edu_session")
	if err != nil || cookie.Value == "" {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход", "")
		return "", false
	}

	userID, err := app.Sessions.LookupWithError(cookie.Value)
	if err != nil {
		if errors.Is(err, auth.ErrSessionExpired) {
			writeError(w, r, http.StatusUnauthorized, "session_expired", "Срок действия сеанса истёк", "")
		} else {
			writeError(w, r, http.StatusUnauthorized, "unauthorized", "Сеанс недействителен", "")
		}

		return "", false
	}

	return userID, true
}

func (app *App) requireOwner(w http.ResponseWriter, r *http.Request, ownerID string) bool {
	userID := userIDFromContext(r.Context())
	if userID == "" {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход", "")
		return false
	}
	if userID != ownerID {
		writeError(w, r, http.StatusForbidden, "forbidden", "Нет доступа к чужому ресурсу", "")
		return false
	}

	return true
}

func (app *App) me(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	if userID == "" {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход", "")
		return
	}

	var email string
	err := app.DB.QueryRowContext(r.Context(), "SELECT email FROM users WHERE user_id = $1", userID).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход", "")
		return
	}
	if err != nil {
		log.Printf("get current user request_id=%s: %v", requestIDFromContext(r.Context()), err)
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось получить данные аккаунта", "")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"user_id": userID,
		"email":   email,
	})
}

func (app *App) logout(w http.ResponseWriter, r *http.Request) {
	var accessToken, refreshToken string
	if cookie, err := r.Cookie("edu_session"); err == nil {
		accessToken = cookie.Value
	}
	if cookie, err := r.Cookie("edu_refresh"); err == nil {
		refreshToken = cookie.Value
	}

	app.Sessions.DeletePair(accessToken, refreshToken)
	clearPairCookies(w)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
