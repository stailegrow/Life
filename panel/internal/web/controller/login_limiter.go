package controller

import (
	"strings"
	"sync"
	"time"
)

const (
	loginLimitMaxFailures = 5
	loginLimitWindow      = 5 * time.Minute
	loginLimitCooldown    = 15 * time.Minute
	loginLimitMaxRecords  = 10000
	loginMaxUsernameBytes = 256
)

var defaultLoginLimiter = newLoginLimiter(loginLimitMaxFailures, loginLimitWindow, loginLimitCooldown)

type loginLimiter struct {
	mu               sync.Mutex
	now              func() time.Time
	maxFailures      int
	window, cooldown time.Duration
	attempts         map[string]*loginLimitRecord
}
type loginFailure struct {
	at       time.Time
	username string
}
type loginLimitRecord struct {
	failures     []loginFailure
	pending      int
	blockedUntil time.Time
}

func newLoginLimiter(maxFailures int, window, cooldown time.Duration) *loginLimiter {
	return &loginLimiter{now: time.Now, maxFailures: maxFailures, window: window, cooldown: cooldown, attempts: make(map[string]*loginLimitRecord)}
}

// begin reserves capacity before password verification, including parallel attempts.
func (l *loginLimiter) begin(ip, username string) (time.Time, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ip = strings.TrimSpace(ip)
	now := l.now()
	if len(username) > loginMaxUsernameBytes {
		return now.Add(l.window), false
	}
	r := l.attempts[ip]
	if r == nil {
		if len(l.attempts) >= loginLimitMaxRecords {
			for key, rec := range l.attempts {
				l.prune(rec, now)
				if rec.pending == 0 && len(rec.failures) == 0 && !now.Before(rec.blockedUntil) {
					delete(l.attempts, key)
				}
			}
		}
		if len(l.attempts) >= loginLimitMaxRecords {
			return now.Add(l.window), false
		}
		r = &loginLimitRecord{}
		l.attempts[ip] = r
	}
	l.prune(r, now)
	if now.Before(r.blockedUntil) {
		return r.blockedUntil, false
	}
	if r.pending+len(r.failures) >= l.maxFailures {
		return now.Add(l.window), false
	}
	r.pending++
	return time.Time{}, true
}

func (l *loginLimiter) finish(ip, username string, success bool) (time.Time, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ip = strings.TrimSpace(ip)
	r := l.attempts[ip]
	if r == nil || r.pending == 0 {
		return time.Time{}, false
	}
	now := l.now()
	l.prune(r, now)
	r.pending--
	if success {
		kept := r.failures[:0]
		for _, failure := range r.failures {
			if failure.username != username {
				kept = append(kept, failure)
			}
		}
		r.failures = kept
	} else {
		r.failures = append(r.failures, loginFailure{now, username})
		if len(r.failures) >= l.maxFailures {
			r.failures = nil
			r.blockedUntil = now.Add(l.cooldown)
		}
	}
	if now.Before(r.blockedUntil) {
		return r.blockedUntil, true
	}
	if r.pending == 0 && len(r.failures) == 0 {
		delete(l.attempts, ip)
	}
	return time.Time{}, false
}
func (l *loginLimiter) prune(r *loginLimitRecord, now time.Time) {
	if !now.Before(r.blockedUntil) {
		r.blockedUntil = time.Time{}
	}
	cutoff := now.Add(-l.window)
	i := 0
	for i < len(r.failures) && r.failures[i].at.Before(cutoff) {
		i++
	}
	r.failures = r.failures[i:]
}
