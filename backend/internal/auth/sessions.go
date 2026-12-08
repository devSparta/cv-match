package auth

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"sync"
	"time"
)

const AccessTTL = time.Hour
const RefreshTTL = 7 * 24 * time.Hour

var ErrSessionInvalid = errors.New("invalid session")
var ErrSessionExpired = errors.New("session expired")

type session struct {
	UserID       string
	RefreshToken string
	Expires      time.Time
}

type Sessions struct {
	now           func() time.Time
	mu            sync.Mutex
	values        map[string]session
	refreshValues map[string]refreshSession
}

type TokenPair struct {
	AccessToken    string
	RefreshToken   string
	AccessExpires  time.Time
	RefreshExpires time.Time
}

func NewSessions(now func() time.Time) *Sessions {
	if now == nil {
		now = time.Now
	}

	return &Sessions{
		now:           now,
		values:        make(map[string]session),
		refreshValues: make(map[string]refreshSession),
	}
}

func (s *Sessions) Create(userID string, ttl time.Duration) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}

	token := base64.RawURLEncoding.EncodeToString(raw)
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()

	for key, entry := range s.values {
		if !entry.Expires.After(now) {
			delete(s.values, key)
		}
	}

	s.values[token] = session{
		UserID:  userID,
		Expires: now.Add(ttl),
	}

	return token, nil
}

func (s *Sessions) CreatePair(userID string) (TokenPair, error) {
	rawAccess := make([]byte, 32)
	if _, err := rand.Read(rawAccess); err != nil {
		return TokenPair{}, err
	}

	rawRefresh := make([]byte, 32)
	if _, err := rand.Read(rawRefresh); err != nil {
		return TokenPair{}, err
	}

	accessToken := base64.RawURLEncoding.EncodeToString(rawAccess)
	refreshToken := base64.RawURLEncoding.EncodeToString(rawRefresh)

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	accessExpires := now.Add(AccessTTL)
	refreshExpires := now.Add(RefreshTTL)

	for key, entry := range s.values {
		if !entry.Expires.After(now) {
			delete(s.values, key)
		}
	}

	s.values[accessToken] = session{
		UserID:       userID,
		RefreshToken: refreshToken,
		Expires:      accessExpires,
	}

	for key, entry := range s.refreshValues {
		if !entry.Expires.After(now) {
			delete(s.refreshValues, key)
		}
	}

	s.refreshValues[refreshToken] = refreshSession{
		UserID:      userID,
		AccessToken: accessToken,
		Expires:     refreshExpires,
	}

	return TokenPair{
		AccessToken:    accessToken,
		RefreshToken:   refreshToken,
		AccessExpires:  accessExpires,
		RefreshExpires: refreshExpires,
	}, nil
}

func (s *Sessions) Lookup(token string) (string, bool) {
	userID, err := s.LookupWithError(token)

	return userID, err == nil
}

func (s *Sessions) LookupWithError(token string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	value, ok := s.values[token]
	if !ok {
		return "", ErrSessionInvalid
	}

	if !value.Expires.After(s.now()) {
		delete(s.values, token)
		return "", ErrSessionExpired
	}

	return value.UserID, nil
}

func (s *Sessions) Delete(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, token)
}
