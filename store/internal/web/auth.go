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

// Limiter locks a client out after repeated failed sign-ins.
type Limiter struct {
	mu       sync.Mutex
	max      int
	lockout  time.Duration
	now      func() time.Time
	failures map[string]*failure
}

type failure struct {
	count int
	until time.Time
}

func newLimiter(maxFailures int, lockout time.Duration) *Limiter {
	return &Limiter{max: maxFailures, lockout: lockout, now: time.Now, failures: map[string]*failure{}}
}

func (l *Limiter) allowed(client string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, ok := l.failures[client]
	return !ok || f.count < l.max || l.now().After(f.until)
}

func (l *Limiter) fail(client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, ok := l.failures[client]
	if !ok || (f.count >= l.max && l.now().After(f.until)) {
		f = &failure{}
		l.failures[client] = f
	}
	f.count++
	if f.count >= l.max {
		f.until = l.now().Add(l.lockout)
	}
}

func (l *Limiter) succeed(client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.failures, client)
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
