package auth

import (
	"encoding/base64"
	"errors"
	"testing"
	"time"
)

func checkStoredPair(t *testing.T, s *Sessions, pair TokenPair, userID string) {
	t.Helper()
	if pair.AccessToken == pair.RefreshToken {
		t.Fatal("access and refresh tokens must be independent")
	}
	for _, token := range []string{pair.AccessToken, pair.RefreshToken} {
		raw, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil || len(raw) != 32 {
			t.Fatal("each token must encode 32 random bytes")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	access, ok := s.values[pair.AccessToken]
	if !ok || access.UserID != userID || access.RefreshToken != pair.RefreshToken ||
		!access.Expires.Equal(pair.AccessExpires) {
		t.Fatal("access record, owner, link, or expiry is incorrect")
	}
	refresh, ok := s.refreshValues[pair.RefreshToken]
	if !ok || refresh.UserID != userID || refresh.AccessToken != pair.AccessToken ||
		!refresh.Expires.Equal(pair.RefreshExpires) {
		t.Fatal("refresh record, owner, link, or expiry is incorrect")
	}
}

func TestCreatePairLifecycle(t *testing.T) {
	s := NewSessions(time.Now)
	before := time.Now()
	pair, err := s.CreatePair("7")
	if err != nil {
		t.Fatal(err)
	}
	after := time.Now()
	checkStoredPair(t, s, pair, "7")
	if pair.AccessExpires.Before(before.Add(AccessTTL)) || pair.AccessExpires.After(after.Add(AccessTTL)) ||
		pair.RefreshExpires.Before(before.Add(RefreshTTL)) || pair.RefreshExpires.After(after.Add(RefreshTTL)) {
		t.Fatal("pair lifetimes do not match configured durations")
	}
	if id, err := s.LookupWithError(pair.AccessToken); err != nil || id != "7" {
		t.Fatal("access token must authenticate its owner")
	}
	if _, err := s.LookupWithError(pair.RefreshToken); !errors.Is(err, ErrSessionInvalid) {
		t.Fatal("refresh token must not authenticate as an access token")
	}
	other, err := s.CreatePair("7")
	if err != nil {
		t.Fatal(err)
	}
	if other.AccessToken == pair.AccessToken || other.RefreshToken == pair.RefreshToken {
		t.Fatal("another login must create a separate pair")
	}
	checkStoredPair(t, s, pair, "7")
	checkStoredPair(t, s, other, "7")
}

func TestCreatePairCleanupPreservesValidRefresh(t *testing.T) {
	s := NewSessions(time.Now)
	now := time.Now()
	s.values["expired-access"] = session{UserID: "old", RefreshToken: "live-refresh", Expires: now.Add(-time.Hour)}
	s.refreshValues["live-refresh"] = refreshSession{UserID: "old", AccessToken: "expired-access", Expires: now.Add(time.Hour)}
	s.refreshValues["expired-refresh"] = refreshSession{UserID: "old", Expires: now.Add(-time.Hour)}
	pair, err := s.CreatePair("7")
	if err != nil {
		t.Fatal(err)
	}
	checkStoredPair(t, s, pair, "7")
	if _, exists := s.values["expired-access"]; exists {
		t.Fatal("expired access was not cleaned")
	}
	if _, exists := s.refreshValues["expired-refresh"]; exists {
		t.Fatal("expired refresh was not cleaned")
	}
	if _, exists := s.refreshValues["live-refresh"]; !exists {
		t.Fatal("valid refresh must survive access expiration")
	}
}

func TestRotatePairReplacesTokensAndPreservesRefreshDeadline(t *testing.T) {
	s := NewSessions(time.Now)
	old, err := s.CreatePair("7")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Hour)
	s.mu.Lock()
	entry := s.refreshValues[old.RefreshToken]
	entry.Expires = deadline
	s.refreshValues[old.RefreshToken] = entry
	s.mu.Unlock()
	for attempt := 0; attempt < 2; attempt++ {
		before := time.Now()
		pair, err := s.RotatePair(old.RefreshToken)
		if err != nil {
			t.Fatal(err)
		}
		after := time.Now()
		checkStoredPair(t, s, pair, "7")
		if pair.AccessToken == old.AccessToken || pair.RefreshToken == old.RefreshToken ||
			!pair.RefreshExpires.Equal(deadline) || pair.AccessExpires.Before(before.Add(AccessTTL)) ||
			pair.AccessExpires.After(after.Add(AccessTTL)) {
			t.Fatal("rotation must replace tokens, renew access, and preserve the refresh deadline")
		}
		if _, ok := s.Lookup(old.AccessToken); ok {
			t.Fatal("old access token still works")
		}
		if value, err := s.RotatePair(old.RefreshToken); !errors.Is(err, ErrRefreshInvalid) || value != (TokenPair{}) {
			t.Fatal("used refresh token must not be accepted twice")
		}
		checkStoredPair(t, s, pair, "7")
		old = pair
	}
}

func TestRotatePairAfterAccessExpiration(t *testing.T) {
	s := NewSessions(time.Now)
	old, err := s.CreatePair("7")
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	entry := s.values[old.AccessToken]
	entry.Expires = time.Now().Add(-time.Hour)
	s.values[old.AccessToken] = entry
	s.mu.Unlock()
	if _, err := s.LookupWithError(old.AccessToken); !errors.Is(err, ErrSessionExpired) {
		t.Fatal("expected expired access to be removed")
	}
	pair, err := s.RotatePair(old.RefreshToken)
	if err != nil {
		t.Fatal("valid refresh must work without the old access record:", err)
	}
	checkStoredPair(t, s, pair, "7")
}

func TestRotatePairInvalidAndExpired(t *testing.T) {
	s := NewSessions(time.Now)
	other, err := s.CreatePair("7")
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"", "unknown", other.AccessToken} {
		if value, err := s.RotatePair(token); !errors.Is(err, ErrRefreshInvalid) || value != (TokenPair{}) {
			t.Fatal("unknown, empty, or access token must not refresh a session")
		}
	}
	expired, err := s.CreatePair("7")
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	entry := s.refreshValues[expired.RefreshToken]
	entry.Expires = time.Now().Add(-time.Hour)
	s.refreshValues[expired.RefreshToken] = entry
	s.mu.Unlock()
	if value, err := s.RotatePair(expired.RefreshToken); !errors.Is(err, ErrRefreshExpired) || value != (TokenPair{}) {
		t.Fatal("expired refresh must be rejected with its own error")
	}
	if _, ok := s.Lookup(expired.AccessToken); ok {
		t.Fatal("access linked to an expired refresh attempt must be revoked")
	}
	if _, exists := s.refreshValues[expired.RefreshToken]; exists {
		t.Fatal("expired refresh record must be removed")
	}
	checkStoredPair(t, s, other, "7")
}

func TestRotatePairConcurrentUse(t *testing.T) {
	s := NewSessions(time.Now)
	old, err := s.CreatePair("7")
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		pair TokenPair
		err  error
	}
	const attempts = 16
	start := make(chan struct{})
	results := make(chan result, attempts)
	for attempt := 0; attempt < attempts; attempt++ {
		go func() {
			<-start
			pair, err := s.RotatePair(old.RefreshToken)
			results <- result{pair: pair, err: err}
		}()
	}
	close(start)
	succeeded := 0
	var current TokenPair
	for attempt := 0; attempt < attempts; attempt++ {
		value := <-results
		if value.err == nil {
			succeeded++
			current = value.pair
		} else if !errors.Is(value.err, ErrRefreshInvalid) {
			t.Error("unexpected rotation error:", value.err)
		}
	}
	if succeeded != 1 || len(s.values) != 1 || len(s.refreshValues) != 1 {
		t.Fatal("concurrent use must create exactly one replacement pair")
	}
	checkStoredPair(t, s, current, "7")
}

func TestDeletePair(t *testing.T) {
	for _, mode := range []string{"both", "access only", "refresh only", "expired access", "unknown refresh"} {
		t.Run(mode, func(t *testing.T) {
			s := NewSessions(time.Now)
			pair, err := s.CreatePair("7")
			if err != nil {
				t.Fatal(err)
			}
			other, err := s.CreatePair("7")
			if err != nil {
				t.Fatal(err)
			}
			access, refresh := pair.AccessToken, pair.RefreshToken
			switch mode {
			case "access only":
				refresh = ""
			case "refresh only":
				access = ""
			case "expired access":
				s.mu.Lock()
				delete(s.values, access)
				s.mu.Unlock()
				access = ""
			case "unknown refresh":
				refresh = "unknown"
			}
			s.DeletePair(access, refresh)
			s.DeletePair(access, refresh)
			s.DeletePair("", "")
			s.DeletePair("unknown", "unknown")
			if _, ok := s.Lookup(pair.AccessToken); ok {
				t.Fatal("deleted access token still works")
			}
			if _, err := s.RotatePair(pair.RefreshToken); !errors.Is(err, ErrRefreshInvalid) {
				t.Fatal("logout must revoke the refresh token too")
			}
			checkStoredPair(t, s, other, "7")
		})
	}
}

func TestDeletePairPrefersRefreshWhenCookiesDiffer(t *testing.T) {
	s := NewSessions(time.Now)
	first, err := s.CreatePair("7")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.CreatePair("7")
	if err != nil {
		t.Fatal(err)
	}
	s.DeletePair(first.AccessToken, second.RefreshToken)
	checkStoredPair(t, s, first, "7")
	if _, ok := s.Lookup(second.AccessToken); ok {
		t.Fatal("the pair selected by refresh must be deleted")
	}
	if _, exists := s.refreshValues[second.RefreshToken]; exists {
		t.Fatal("selected refresh must be deleted")
	}
}
