package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/mail"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const maxRegisterBody = 32 << 10

func isValidEmail(email string) (bool, error) {
	address, err := mail.ParseAddress(email)
	if err != nil {
		return false, fmt.Errorf("email parsing error: %w", err)
	}
	if address.Address != email {
		return false, fmt.Errorf("email must contain only an address")
	}

	return true, nil
}

func (app *App) register(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRegisterBody)
	defer r.Body.Close()

	body, err := io.ReadAll(r.Body)
	if err != nil {
		var sizeErr *http.MaxBytesError
		if errors.As(err, &sizeErr) {
			writeError(w, r, http.StatusRequestEntityTooLarge, "body_too_large", "Тело регистрации превышает 32 КиБ", "")
		} else {
			writeError(w, r, http.StatusBadRequest, "invalid_body", "Не удалось прочитать тело запроса", "")
		}
		return
	}

	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_json", "Некорректный JSON", "")
		return
	}

	req.Email = strings.TrimSpace(req.Email)
	ok, err := isValidEmail(req.Email)
	if err != nil || !ok {
		writeError(w, r, http.StatusBadRequest, "bad_request", "Укажите корректный email без имени и угловых скобок", "email")
		return
	}

	if utf8.RuneCountInString(req.Password) < 8 || len(req.Password) > 72 {
		writeError(w, r, http.StatusBadRequest, "bad_request", "Пароль должен содержать не меньше 8 символов и занимать не больше 72 байт", "password")
		return
	}

	passwordBytes := []byte(req.Password)

	hash, err := bcrypt.GenerateFromPassword(passwordBytes, bcrypt.DefaultCost)
	clear(passwordBytes)
	if err != nil {
		log.Printf("register request_id=%s hash password: %v", requestIDFromContext(r.Context()), err)
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось подготовить пароль", "")
		return
	}

	query := `INSERT INTO users(email, password_hash)
				VALUES ($1, $2)
				ON CONFLICT (email) DO NOTHING
			`

	res, err := app.DB.ExecContext(r.Context(), query, req.Email, string(hash))
	if err != nil {
		log.Printf("register request_id=%s insert user failed", requestIDFromContext(r.Context()))
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось создать пользователя", "")
		return
	}

	rows, err := res.RowsAffected()
	if err != nil {
		log.Printf("register request_id=%s rows affected failed", requestIDFromContext(r.Context()))
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось подтвердить создание пользователя", "")
		return
	}

	if rows == 0 {
		writeError(w, r, http.StatusConflict, "email_exists", "Пользователь с таким email уже существует", "email")
		return
	}
	if rows != 1 {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось подтвердить создание пользователя", "")
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusCreated)
}
