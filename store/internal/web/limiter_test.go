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

func (l *Limiter) tracked() int {
	n := 0
	for _, t := range l.tables {
		n = max(n, len(t))
	}
	return n
}

// Two fresh keys per attempt, as every sign-in with a forged address and a new username has.
func TestLimiterBoundedMemory(t *testing.T) {
	l := newLimiter(5, 15*time.Minute)
	for i := range maxTracked + 100 {
		if !l.reserve(fmt.Sprintf("ip:10.%d", i), fmt.Sprintf("user:u%d", i)) {
			t.Fatalf("attempt %d refused while unlocked records could be evicted", i)
		}
		if n := l.tracked(); n > maxTracked {
			t.Fatalf("attempt %d: %d keys in one table", i, n)
		}
	}
}

// Forged addresses must not push a username's failures out and reset its lockout.
func TestLimiterAddressChurnKeepsUsernameCounter(t *testing.T) {
	l := newLimiter(5, 15*time.Minute)
	for i := range 4 {
		l.reserve(fmt.Sprintf("ip:192.168.0.%d", i), "user:admin")
	}
	for i := range maxTracked + 10 {
		l.reserve(fmt.Sprintf("ip:10.%d", i), "user:spray")
	}
	l.reserve("ip:192.168.0.50", "user:admin")
	if l.reserve("ip:192.168.0.51", "user:admin") {
		t.Fatal("admin's 4 failures were evicted: 6th guess allowed")
	}
}

// Username churn evicts the records with the fewest failures first, never the target's.
func TestLimiterUsernameChurnEvictsFewestFailures(t *testing.T) {
	l := newLimiter(5, 15*time.Minute)
	for range 4 {
		l.reserve("user:admin")
	}
	for i := range maxTracked + 10 {
		l.reserve(fmt.Sprintf("user:u%d", i))
	}
	l.reserve("user:admin")
	if l.reserve("user:admin") {
		t.Fatal("admin's failures were evicted")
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

// The reviewer's attack: fill the table with count-2 records, then alternate admin guesses with new
// usernames so admin is always the record with the fewest failures. Admin must still lock after 5.
func TestLimiterEvictedUsernameKeepsItsCount(t *testing.T) {
	l := newLimiter(5, 15*time.Minute)
	for i := range maxTracked {
		k := fmt.Sprintf("user:fill%d", i)
		l.reserve(k)
		l.reserve(k)
	}
	allowed := 0
	for i := range 20 {
		if l.reserve("user:admin") {
			allowed++
		}
		l.reserve(fmt.Sprintf("user:new%d", i))
	}
	if allowed > 5 {
		t.Fatalf("admin got %d guesses through evictions, want at most 5", allowed)
	}
}

// Admin is evicted with 1 failure, then comes back through a slot freed by a filler's expiry, not by
// an eviction: it must still start from the evicted count (0.7.4 restarted it from zero).
func TestLimiterReentryThroughExpiredSlotKeepsCount(t *testing.T) {
	start := time.Date(2026, 12, 23, 7, 0, 0, 0, time.UTC)
	now := start
	l := newLimiter(5, 15*time.Minute)
	l.size = 3
	l.now = func() time.Time { return now }
	at := func(min int) { now = start.Add(time.Duration(min) * time.Minute) }
	l.reserve("user:fill1")
	l.reserve("user:fill1")
	at(10)
	l.reserve("user:admin")
	l.reserve("user:fill2")
	l.reserve("user:fill2")
	at(11)
	l.reserve("user:new1") // table full, nothing stale: admin (fewest failures) is evicted
	if _, ok := l.tables["user"]["user:admin"]; ok {
		t.Fatal("setup: admin was not evicted")
	}
	at(16)
	l.reserve("user:admin") // fill1 is stale now, so its slot frees up without an eviction
	if got := l.tables["user"]["user:admin"].count; got < 2 {
		t.Fatalf("admin count %d after 2 failures", got)
	}
}
