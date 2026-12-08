package auth

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"time"
)

var ErrRefreshInvalid = errors.New("invalid refresh token")
var ErrRefreshExpired = errors.New("refresh token expired")

type refreshSession struct {
	UserID      string
	AccessToken string
	Expires     time.Time
}

func (s *Sessions) RotatePair(refreshToken string) (TokenPair, error) {
	rawAccess := make([]byte, 32)
	if _, err := rand.Read(rawAccess); err != nil {
		return TokenPair{}, err
	}

	rawRefresh := make([]byte, 32)
	if _, err := rand.Read(rawRefresh); err != nil {
		return TokenPair{}, err
	}

	newAccessToken := base64.RawURLEncoding.EncodeToString(rawAccess)
	newRefreshToken := base64.RawURLEncoding.EncodeToString(rawRefresh)

	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.refreshValues[refreshToken]
	if !ok {
		return TokenPair{}, ErrRefreshInvalid
	}

	now := s.now()
	if !entry.Expires.After(now) {
		delete(s.values, entry.AccessToken)
		delete(s.refreshValues, refreshToken)
		return TokenPair{}, ErrRefreshExpired
	}

	accessExpires := now.Add(AccessTTL)

	delete(s.values, entry.AccessToken)
	delete(s.refreshValues, refreshToken)

	s.values[newAccessToken] = session{
		UserID:       entry.UserID,
		RefreshToken: newRefreshToken,
		Expires:      accessExpires,
	}
	s.refreshValues[newRefreshToken] = refreshSession{
		UserID:      entry.UserID,
		AccessToken: newAccessToken,
		Expires:     entry.Expires,
	}

	return TokenPair{
		AccessToken:    newAccessToken,
		RefreshToken:   newRefreshToken,
		AccessExpires:  accessExpires,
		RefreshExpires: entry.Expires,
	}, nil
}

func (s *Sessions) DeletePair(accessToken string, refreshToken string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if entry, ok := s.refreshValues[refreshToken]; ok {
		delete(s.values, entry.AccessToken)
		delete(s.refreshValues, refreshToken)
		return
	}

	if entry, ok := s.values[accessToken]; ok {
		delete(s.values, accessToken)
		delete(s.refreshValues, entry.RefreshToken)
	}
}
