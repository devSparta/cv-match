package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

type User struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func CheckPassword(hash string, value string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(value)) == nil
}

func GetUserByEmail(ctx context.Context, db *sql.DB, user User) (string, string, error) {
	var userId string
	var hash string

	err := db.QueryRowContext(ctx,
		"SELECT user_id, password_hash FROM users WHERE email = $1",
		user.Email).Scan(&userId, &hash)

	if errors.Is(err, sql.ErrNoRows) {
		return "", "", fmt.Errorf("empty response: %w", err)
	}
	if err != nil {
		return "", "", fmt.Errorf("query error: %w", err)
	}

	return userId, hash, nil
}
