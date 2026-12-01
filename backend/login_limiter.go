package main

import (
	"sync"
	"time"
)

type loginAttempts struct {
	count   int
	resetAt time.Time
}

type LoginLimiter struct {
	mu          sync.Mutex
	values      map[string]loginAttempts
	limit       int
	window      time.Duration
	nextCleanup time.Time
}

func NewLoginLimiter(limit int, window time.Duration) *LoginLimiter {
	return &LoginLimiter{
		values: make(map[string]loginAttempts),
		limit:  limit,
		window: window,
	}
}

func (l *LoginLimiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !now.Before(l.nextCleanup) {
		for key, entry := range l.values {
			if !now.Before(entry.resetAt) {
				delete(l.values, key)
			}
		}
		l.nextCleanup = now.Add(l.window)
	}

	entry, exists := l.values[key]
	if !exists || !now.Before(entry.resetAt) {
		entry = loginAttempts{
			resetAt: now.Add(l.window),
		}
	}

	if entry.count >= l.limit {
		return false
	}

	entry.count++
	l.values[key] = entry

	return true
}
