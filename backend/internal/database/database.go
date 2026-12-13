package database

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"
)

func Open() (*sql.DB, error) {
	config, err := pgx.ParseConfig("")
	if err != nil {
		return nil, fmt.Errorf("database configuration invalid")
	}

	n, err := strconv.ParseUint(os.Getenv("POSTGRES_INTERNAL_PORT"), 10, 16)
	if err != nil || n <= 0 {
		return nil, fmt.Errorf("env variable error: POSTGRES_INTERNAL_PORT")
	}

	port := uint16(n)

	config.Host = os.Getenv("POSTGRES_HOST")
	config.Port = port
	config.User = os.Getenv("POSTGRES_USER")
	config.Password = os.Getenv("POSTGRES_PASSWORD")
	config.Database = os.Getenv("POSTGRES_DB")
	config.TLSConfig = nil
	config.Fallbacks = nil
	if config.User == "" || config.Password == "" || config.Database == "" {
		return nil, fmt.Errorf("required database configuration is missing")
	}

	db := stdlib.OpenDB(*config)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("database unavailable")
	}

	return db, nil
}

func Seed(db *sql.DB) error {
	for _, email := range []string{
		"learner-a@example.invalid",
		"learner-b@example.invalid",
	} {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return fmt.Errorf("interactive terminal required")
		}

		fmt.Printf("Set local training password for %s (12-72 bytes, hidden): ", email)
		value, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()

		if err != nil {
			return fmt.Errorf("input unavailable")
		}

		if len(value) < 12 || len(value) > 72 {
			return fmt.Errorf("training password length invalid")
		}

		hash, err := bcrypt.GenerateFromPassword(value, bcrypt.DefaultCost)
		clear(value)
		if err != nil {
			return fmt.Errorf("hashing failed")
		}

		_, err = db.Exec(`INSERT INTO users(email, password_hash) VALUES($1,$2)
			ON CONFLICT(email) DO UPDATE SET password_hash=EXCLUDED.password_hash`,
			email, string(hash))
		if err != nil {
			return fmt.Errorf("seed failed")
		}
	}

	return nil
}
