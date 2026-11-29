package server

import (
	"strings"
	"sync"
	"time"
)

const (
	loginRateWindow       = 5 * time.Minute
	loginMaxUserFailures  = 10
	loginMaxIPFailures    = 30
)

// loginRateLimiter tracks failed login attempts in a sliding window per IP and per (IP, username).
type loginRateLimiter struct {
	mu           sync.Mutex
	window       time.Duration
	maxPerUser   int
	maxPerIP     int
	userFailures map[string][]time.Time
	ipFailures   map[string][]time.Time
}

func newLoginRateLimiter() *loginRateLimiter {
	return &loginRateLimiter{
		window:       loginRateWindow,
		maxPerUser:   loginMaxUserFailures,
		maxPerIP:     loginMaxIPFailures,
		userFailures: make(map[string][]time.Time),
		ipFailures:   make(map[string][]time.Time),
	}
}

func loginUserKey(ip, username string) string {
	return strings.TrimSpace(ip) + "|" + strings.ToLower(strings.TrimSpace(username))
}

// Allow reports whether a login attempt from ip for username is permitted, and the retry duration if blocked.
func (l *loginRateLimiter) Allow(ip, username string) (bool, time.Duration) {
	if l == nil {
		return true, 0
	}
	now := time.Now()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	ipKey := strings.TrimSpace(ip)
	ipList := pruneBefore(l.ipFailures[ipKey], cutoff)
	if len(ipList) == 0 {
		delete(l.ipFailures, ipKey)
	} else {
		l.ipFailures[ipKey] = ipList
	}
	if len(ipList) >= l.maxPerIP {
		retryAfter := ipList[0].Add(l.window).Sub(now)
		if retryAfter < time.Second {
			retryAfter = time.Second
		}
		return false, retryAfter
	}

	uKey := loginUserKey(ip, username)
	uList := pruneBefore(l.userFailures[uKey], cutoff)
	if len(uList) == 0 {
		delete(l.userFailures, uKey)
	} else {
		l.userFailures[uKey] = uList
	}
	if len(uList) >= l.maxPerUser {
		retryAfter := uList[0].Add(l.window).Sub(now)
		if retryAfter < time.Second {
			retryAfter = time.Second
		}
		return false, retryAfter
	}

	return true, 0
}

// RecordFailure records a failed login attempt and prunes expired records.
func (l *loginRateLimiter) RecordFailure(ip, username string) {
	if l == nil {
		return
	}
	now := time.Now()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	l.pruneAllLocked(cutoff)

	ipKey := strings.TrimSpace(ip)
	l.ipFailures[ipKey] = append(l.ipFailures[ipKey], now)

	uKey := loginUserKey(ip, username)
	l.userFailures[uKey] = append(l.userFailures[uKey], now)
}

// Reset clears per-(IP, username) failure history after a successful login.
func (l *loginRateLimiter) Reset(ip, username string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.userFailures, loginUserKey(ip, username))
}

func (l *loginRateLimiter) pruneAllLocked(cutoff time.Time) {
	for k, list := range l.ipFailures {
		kept := pruneBefore(list, cutoff)
		if len(kept) == 0 {
			delete(l.ipFailures, k)
		} else {
			l.ipFailures[k] = kept
		}
	}
	for k, list := range l.userFailures {
		kept := pruneBefore(list, cutoff)
		if len(kept) == 0 {
			delete(l.userFailures, k)
		} else {
			l.userFailures[k] = kept
		}
	}
}

func pruneBefore(ts []time.Time, cutoff time.Time) []time.Time {
	if len(ts) == 0 {
		return nil
	}
	idx := 0
	for idx < len(ts) && ts[idx].Before(cutoff) {
		idx++
	}
	if idx == len(ts) {
		return nil
	}
	if idx == 0 {
		return ts
	}
	return append([]time.Time(nil), ts[idx:]...)
}
