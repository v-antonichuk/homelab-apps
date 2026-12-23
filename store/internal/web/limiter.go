package web

import (
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Limiter locks a key ("ip:<address>", "user:<name>") out after repeated failed sign-ins.
// An attempt is counted when it starts, under the lock, so parallel guesses can't exceed the limit;
// it is refunded only when Portainer did not reject the password. Each key kind has its own bounded
// table, so churning forged addresses can't push username counters out.
type Limiter struct {
	mu      sync.Mutex
	max     int
	size    int // records per table: maxTracked
	lockout time.Duration
	now     func() time.Time
	tables  map[string]map[string]*failure // kind ("ip", "user") -> key -> record
	floors  map[string]*failure            // kind -> highest count evicted in the last lockout period
}

type failure struct {
	count int
	until time.Time // locked until; zero while count < max
	last  time.Time
}

// maxTracked bounds each table. When one is full, stale records go first, then the unlocked record
// with the fewest failures (oldest on a tie), which raises the table's floor; a table holding only
// lockouts refuses new keys.
const maxTracked = 65536

func newLimiter(maxFailures int, lockout time.Duration) *Limiter {
	return &Limiter{max: maxFailures, size: maxTracked, lockout: lockout, now: time.Now, tables: map[string]map[string]*failure{},
		floors: map[string]*failure{}}
}

func kind(key string) string {
	k, _, _ := strings.Cut(key, ":")
	return k
}

func (l *Limiter) table(key string) map[string]*failure {
	t, ok := l.tables[kind(key)]
	if !ok {
		t = map[string]*failure{}
		l.tables[kind(key)] = t
	}
	return t
}

// reserve counts an attempt for every key, or for none if any key is locked out or can't be tracked.
func (l *Limiter) reserve(keys ...string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for _, k := range keys {
		if f := l.current(k, now); f != nil && f.count >= l.max {
			return false
		}
	}
	for _, k := range keys {
		t := l.table(k)
		if _, ok := t[k]; ok {
			continue
		}
		if len(t) >= l.size {
			l.prune(t, now)
		}
		for len(t) >= l.size {
			n, ok := l.evict(t, keys)
			if !ok {
				return false
			}
			fl := l.floor(k, now)
			fl.count, fl.until = max(fl.count, n), now.Add(l.lockout)
		}
	}
	for _, k := range keys {
		t := l.table(k)
		f, ok := t[k]
		if !ok {
			f = &failure{count: l.floor(k, now).count}
			t[k] = f
		}
		f.count++
		f.last = now
		if f.count >= l.max {
			f.until = now.Add(l.lockout)
		}
	}
	return true
}

// refund takes back an attempt reserve counted that was not a wrong password.
func (l *Limiter) refund(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		t := l.table(k)
		if f, ok := t[k]; ok {
			if f.count--; f.count <= 0 {
				delete(t, k)
			} else if f.count < l.max {
				f.until = time.Time{}
			}
		}
	}
}

// current is the key's live record; records whose lockout or idle window passed are dropped.
func (l *Limiter) current(k string, now time.Time) *failure {
	t := l.table(k)
	f, ok := t[k]
	if ok && l.stale(f, now) {
		delete(t, k)
		return nil
	}
	return f
}

func (l *Limiter) stale(f *failure, now time.Time) bool {
	if !f.until.IsZero() {
		return now.After(f.until)
	}
	return now.Sub(f.last) > l.lockout
}

func (l *Limiter) prune(t map[string]*failure, now time.Time) {
	for k, f := range t {
		if l.stale(f, now) {
			delete(t, k)
		}
	}
}

// floor is the count every new key of k's kind starts from: the highest count evicted from that table
// within the last lockout period (Space-Saving). However its slot was freed later (eviction, expiry,
// refund), a key pushed out and back in is never counted lower than its real failures; under a flood
// of new keys this can lock someone out early, never late.
func (l *Limiter) floor(k string, now time.Time) *failure {
	fl, ok := l.floors[kind(k)]
	if !ok || now.After(fl.until) {
		fl = &failure{}
		l.floors[kind(k)] = fl
	}
	return fl
}

// evict drops the unlocked record with the fewest failures, never one of the current attempt's keys,
// and returns its count.
func (l *Limiter) evict(t map[string]*failure, keep []string) (int, bool) {
	var victim string
	var vf *failure
	for k, f := range t {
		if !f.until.IsZero() || slices.Contains(keep, k) {
			continue
		}
		if vf == nil || f.count < vf.count || (f.count == vf.count && f.last.Before(vf.last)) {
			victim, vf = k, f
		}
	}
	if vf == nil {
		return 0, false
	}
	delete(t, victim)
	return vf.count, true
}

// foldKey maps every rune to the smallest rune of its case-folding orbit, the equivalence
// strings.EqualFold uses, so "Admin", "ADMIN" and "ſam" (long s) / "sam" share one key.
func foldKey(s string) string {
	return strings.Map(func(r rune) rune {
		lo := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			lo = min(lo, f)
		}
		return lo
	}, s)
}
