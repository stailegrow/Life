package controller

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLoginLimiterReservesConcurrentAttemptsAcrossUsernames(t *testing.T) {
	l := newLoginLimiter(5, 5*time.Minute, 15*time.Minute)
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, ok := l.begin("192.0.2.1", fmt.Sprint(i)); ok {
				allowed.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if allowed.Load() != 5 {
		t.Fatalf("admitted %d concurrent attempts, want 5", allowed.Load())
	}
	if _, ok := l.begin("192.0.2.2", "admin"); !ok {
		t.Fatal("independent address incorrectly blocked")
	}
}

func TestLoginLimiterCooldownAcrossUsernames(t *testing.T) {
	now := time.Now()
	l := newLoginLimiter(5, 5*time.Minute, 15*time.Minute)
	l.now = func() time.Time { return now }
	for i := range 5 {
		u := fmt.Sprint(i)
		if _, ok := l.begin("192.0.2.1", u); !ok {
			t.Fatalf("attempt %d blocked", i)
		}
		l.finish("192.0.2.1", u, false)
	}
	until, ok := l.begin("192.0.2.1", "different")
	if ok || !until.Equal(now.Add(15*time.Minute)) {
		t.Fatalf("unexpected cooldown %v %v", until, ok)
	}
	now = until
	if _, ok := l.begin("192.0.2.1", "different"); !ok {
		t.Fatal("expired cooldown not released")
	}
}

func TestLoginLimiterSuccessDoesNotResetOtherUserFailures(t *testing.T) {
	l := newLoginLimiter(5, 5*time.Minute, 15*time.Minute)
	for range 4 {
		l.begin("192.0.2.1", "bad")
		l.finish("192.0.2.1", "bad", false)
	}
	l.begin("192.0.2.1", "valid")
	l.finish("192.0.2.1", "valid", true)
	l.begin("192.0.2.1", "bad")
	l.finish("192.0.2.1", "bad", false)
	if _, ok := l.begin("192.0.2.1", "valid"); ok {
		t.Fatal("successful account bypassed address failure limit")
	}
}

func TestLoginLimiterBoundsRecordsWithoutEvictingActive(t *testing.T) {
	l := newLoginLimiter(5, 5*time.Minute, 15*time.Minute)
	for i := range loginLimitMaxRecords {
		if _, ok := l.begin(fmt.Sprint(i), "user"); !ok {
			t.Fatal("capacity exhausted early")
		}
	}
	if _, ok := l.begin("new address", "user"); ok {
		t.Fatal("active record was evicted to make room")
	}
	l.finish("0", "user", true)
	if _, ok := l.begin("new address", "user"); !ok {
		t.Fatal("released record did not free capacity")
	}
}

func TestLoginLimiterPrunesFailuresAndResetsSameUserAfterSuccess(t *testing.T) {
	now := time.Now()
	l := newLoginLimiter(5, 5*time.Minute, 15*time.Minute)
	l.now = func() time.Time { return now }
	for range 4 {
		l.begin("192.0.2.1", "admin")
		l.finish("192.0.2.1", "admin", false)
	}
	now = now.Add(6 * time.Minute)
	for range 4 {
		if _, ok := l.begin("192.0.2.1", "admin"); !ok {
			t.Fatal("expired failure still consumed capacity")
		}
		l.finish("192.0.2.1", "admin", false)
	}
	if _, ok := l.begin("192.0.2.1", "admin"); !ok {
		t.Fatal("last slot unavailable")
	}
	l.finish("192.0.2.1", "admin", true)
	for range 4 {
		if _, ok := l.begin("192.0.2.1", "admin"); !ok {
			t.Fatal("success did not release this user's previous failures")
		}
		l.finish("192.0.2.1", "admin", false)
	}
}
