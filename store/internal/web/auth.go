package web

import (
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Session is one signed-in browser. JWT is the user's Portainer token; it never leaves the server.
type Session struct {
	User    string
	JWT     string
	CSRF    string
	Expires time.Time
}

// Sessions is an in-memory store (adapted from bedrock-console); a restart signs everyone out.
type Sessions struct {
	mu   sync.Mutex
	ttl  time.Duration
	now  func() time.Time
	byID map[string]Session
}

func newSessions(ttl time.Duration) *Sessions {
	return &Sessions{ttl: ttl, now: time.Now, byID: map[string]Session{}}
}

func randomID() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}

func (s *Sessions) create(user, jwt string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for id, sess := range s.byID {
		if now.After(sess.Expires) {
			delete(s.byID, id)
		}
	}
	id := randomID()
	s.byID[id] = Session{User: user, JWT: jwt, CSRF: randomID(), Expires: now.Add(s.ttl)}
	return id
}

func (s *Sessions) get(id string) (Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.byID[id]
	if !ok || s.now().After(sess.Expires) {
		delete(s.byID, id)
		return Session{}, false
	}
	return sess, true
}

func (s *Sessions) delete(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byID, id)
}

// Limiter locks a key (client address, username) out after repeated failed sign-ins.
// An attempt is counted when it starts, under the lock, so parallel guesses can't exceed the limit;
// it is refunded only when Portainer did not reject the password.
type Limiter struct {
	mu       sync.Mutex
	max      int
	lockout  time.Duration
	now      func() time.Time
	failures map[string]*failure
}

type failure struct {
	count int
	until time.Time // locked until; zero while count < max
	last  time.Time
}

// maxTracked bounds memory when an attacker cycles through usernames or forged addresses. When it is
// full, the oldest record that isn't locked out goes; only a table of lockouts refuses sign-ins.
const maxTracked = 65536

func newLimiter(maxFailures int, lockout time.Duration) *Limiter {
	return &Limiter{max: maxFailures, lockout: lockout, now: time.Now, failures: map[string]*failure{}}
}

// reserve counts an attempt for every key, or for none if any key is locked out.
func (l *Limiter) reserve(keys ...string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for _, k := range keys {
		if f := l.current(k, now); f != nil && f.count >= l.max {
			return false
		}
	}
	if len(l.failures) >= maxTracked {
		l.prune(now)
	}
	if len(l.failures) >= maxTracked && !l.evictUnlocked() {
		return false
	}
	for _, k := range keys {
		f := l.current(k, now)
		if f == nil {
			f = &failure{}
			l.failures[k] = f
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
		if f, ok := l.failures[k]; ok {
			if f.count--; f.count <= 0 {
				delete(l.failures, k)
			} else if f.count < l.max {
				f.until = time.Time{}
			}
		}
	}
}

// current is the key's live record; records whose lockout or idle window passed are dropped.
func (l *Limiter) current(k string, now time.Time) *failure {
	f, ok := l.failures[k]
	if ok && l.stale(f, now) {
		delete(l.failures, k)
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

func (l *Limiter) prune(now time.Time) {
	for k, f := range l.failures {
		if l.stale(f, now) {
			delete(l.failures, k)
		}
	}
}

// clientIP is the peer address, or, when the peer is a trusted proxy (Traefik), the right-most
// X-Forwarded-For address that is not itself a trusted proxy.
func clientIP(r *http.Request, trusted []netip.Prefix) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil || !isTrusted(peer, trusted) {
		return host
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		addr, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		if !isTrusted(addr, trusted) {
			return addr.String()
		}
	}
	return host
}

func isTrusted(a netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(a.Unmap()) {
			return true
		}
	}
	return false
}

func (l *Limiter) evictUnlocked() bool {
	var oldest string
	for k, f := range l.failures {
		if f.until.IsZero() && (oldest == "" || f.last.Before(l.failures[oldest].last)) {
			oldest = k
		}
	}
	if oldest == "" {
		return false
	}
	delete(l.failures, oldest)
	return true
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
