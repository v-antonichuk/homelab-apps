package web

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLimiterParallelAttemptsStopAtLimit(t *testing.T) {
	l := newLimiter(5, 15*time.Minute)
	var granted atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if l.reserve("ip:192.168.0.20", "user:admin") {
				granted.Add(1)
			}
		})
	}
	wg.Wait()
	if n := granted.Load(); n != 5 {
		t.Fatalf("%d parallel attempts got through, want 5", n)
	}
}

// A forged X-Forwarded-For gives a new address per request; the username key still locks.
func TestLimiterUsernameLockedWhateverTheAddress(t *testing.T) {
	l := newLimiter(5, 15*time.Minute)
	for i := range 5 {
		if !l.reserve(fmt.Sprintf("ip:10.244.0.%d", i), "user:admin") {
			t.Fatalf("attempt %d refused early", i)
		}
	}
	if l.reserve("ip:10.244.0.99", "user:admin") {
		t.Fatal("6th guess for admin from a new address allowed")
	}
	if !l.reserve("ip:10.244.0.99", "user:avp") {
		t.Fatal("another user from that address refused")
	}
}

func TestLimiterRefundAndExpiry(t *testing.T) {
	now := time.Date(2026, 12, 22, 23, 0, 0, 0, time.UTC)
	l := newLimiter(5, 15*time.Minute)
	l.now = func() time.Time { return now }
	keys := []string{"ip:192.168.0.20", "user:admin"}
	for range 4 {
		l.reserve(keys...)
	}
	l.reserve(keys...)
	l.refund(keys...) // the 5th was a correct password
	if !l.reserve(keys...) {
		t.Fatal("refunded attempt still counted")
	}
	if l.reserve(keys...) {
		t.Fatal("not locked after 5 wrong passwords")
	}
	now = now.Add(16 * time.Minute)
	if !l.reserve(keys...) {
		t.Fatal("still locked after the lockout")
	}
}

func TestLimiterBoundedMemory(t *testing.T) {
	l := newLimiter(5, 15*time.Minute)
	for range 5 {
		l.reserve("user:locked")
	}
	for i := range maxTracked + 10 {
		if !l.reserve(fmt.Sprintf("user:u%d", i)) {
			t.Fatalf("attempt %d refused: a full table of unlocked records must evict", i)
		}
	}
	if len(l.failures) > maxTracked {
		t.Fatalf("%d keys tracked", len(l.failures))
	}
	if l.reserve("user:locked") {
		t.Fatal("eviction dropped a lockout")
	}
}

func TestFoldKeyMatchesEqualFold(t *testing.T) {
	for _, v := range []string{"Admin", "ADMIN", "admin"} {
		if foldKey(v) != foldKey("admin") {
			t.Errorf("%q has its own key", v)
		}
	}
	if foldKey("\u017fam") != foldKey("sam") || foldKey("\u212aate") != foldKey("kate") {
		t.Error("long s / Kelvin sign variants have their own key")
	}
	if foldKey("alice") == foldKey("bob") {
		t.Error("different names share a key")
	}
}
