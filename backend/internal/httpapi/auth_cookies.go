package httpapi

import (
	"net/http"
	"time"

	"edu.local/backend/internal/auth"
)

func authCookie(name string, value string, path string, expires time.Time, clear bool) *http.Cookie {
	remaining := time.Until(expires)
	age := -1
	if clear {
		value = ""
		expires = time.Unix(1, 0).UTC()
	} else if remaining > 0 {
		age = int((remaining + time.Second - 1) / time.Second)
	}

	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   false,
		Expires:  expires,
		MaxAge:   age,
	}
}

func refreshCookie(value string, expires time.Time, clear bool) *http.Cookie {
	return authCookie("edu_refresh", value, "/api/v1/auth", expires, clear)
}

func setPairCookies(w http.ResponseWriter, pair auth.TokenPair) {
	http.SetCookie(w, authCookie("edu_session", pair.AccessToken, "/", pair.AccessExpires, false))
	http.SetCookie(w, refreshCookie(pair.RefreshToken, pair.RefreshExpires, false))
}

func clearPairCookies(w http.ResponseWriter) {
	http.SetCookie(w, sessionCookie("", true))
	http.SetCookie(w, refreshCookie("", time.Time{}, true))
}
