// Package web serves the App Store: sign-in through Portainer, the catalog, install and configure
// forms, and the list of installed apps.
package web

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/v-antonichuk/homelab-apps/store/internal/catalog"
	"github.com/v-antonichuk/homelab-apps/store/internal/config"
	"github.com/v-antonichuk/homelab-apps/store/internal/portainer"
)

//go:embed assets
var assets embed.FS

const (
	cookieName = "store_session"
	sessionTTL = 8 * time.Hour // Portainer's default token lifetime
)

// Server holds the dependencies and the HTTP handlers.
type Server struct {
	Cfg       *config.Config
	Catalog   *catalog.Catalog
	Portainer *portainer.Client
	IconHTTP  *http.Client // fetches app icons from the allowed hosts
	Log       *slog.Logger
	Version   string
	sessions  *Sessions
	limiter   *Limiter
	pages     map[string]*template.Template
	icons     *iconCache
}

type ctxKey struct{}

// Handler builds the routed, middleware-wrapped handler.
func (s *Server) Handler() (http.Handler, error) {
	s.sessions = newSessions(sessionTTL)
	s.limiter = newLimiter(5, 15*time.Minute)
	s.icons = newIconCache()
	pages, err := parsePages()
	if err != nil {
		return nil, err
	}
	s.pages = pages
	static, err := fs.Sub(assets, "assets/static")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.login)
	for path, h := range map[string]http.HandlerFunc{
		"POST /logout": s.logout, "GET /{$}": s.browse, "GET /app": s.appPage, "GET /icon": s.icon,
		"GET /install": s.installPage, "POST /install": s.install,
		"GET /installed": s.installed, "GET /configure": s.configurePage, "POST /configure": s.configure,
		"GET /uninstall": s.uninstallPage, "POST /uninstall": s.uninstall,
	} {
		mux.Handle(path, s.requireAuth(h))
	}
	return securityHeaders(http.NewCrossOriginProtection().Handler(mux)), nil
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; "+
			"form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("Strict-Transport-Security", "max-age=31536000")
		h.Set("X-Content-Type-Options", "nosniff")
		// same-origin, not no-referrer: under no-referrer browsers send "Origin: null" on same-origin posts.
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if !strings.HasPrefix(r.URL.Path, "/static/") && r.URL.Path != "/icon" {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		var sess Session
		ok := err == nil
		if ok {
			sess, ok = s.sessions.get(c.Value)
		}
		if !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		if r.Method == http.MethodPost && r.PostFormValue("csrf") != sess.CSRF {
			http.Error(w, "invalid CSRF token", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, sess)))
	})
}

func session(r *http.Request) Session {
	sess, _ := r.Context().Value(ctxKey{}).(Session)
	return sess
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "login", http.StatusOK, map[string]any{})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	client := clientIP(r, s.Cfg.TrustedProxies)
	user, pass := r.PostFormValue("username"), r.PostFormValue("password")
	if user == "" || len(user) > 128 || pass == "" || len(pass) > 256 {
		s.render(w, r, "login", http.StatusUnauthorized, map[string]any{"Error": "Wrong username or password."})
		return
	}
	// The username key holds even when the address is forged; Portainer usernames are case-insensitive.
	keys := []string{"ip:" + client, "user:" + strings.ToLower(user)}
	if !s.limiter.reserve(keys...) {
		s.Log.Warn("sign-in refused: locked out", "client", client, "user", user)
		s.render(w, r, "login", http.StatusTooManyRequests, map[string]any{"Error": "Too many failed attempts. Try again in 15 minutes."})
		return
	}
	jwt, err := s.Portainer.Login(r.Context(), user, pass)
	if errors.Is(err, portainer.ErrUnauthorized) {
		s.Log.Warn("sign-in failed", "client", client, "user", user)
		s.render(w, r, "login", http.StatusUnauthorized, map[string]any{"Error": "Wrong username or password."})
		return
	}
	s.limiter.refund(keys...)
	if err != nil {
		s.Log.Error("sign-in: portainer unreachable", "err", err)
		s.render(w, r, "login", http.StatusBadGateway, map[string]any{"Error": "Portainer cannot be reached; see the store log."})
		return
	}
	id := s.sessions.create(user, jwt)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: id, Path: "/", HttpOnly: true, Secure: true,
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())})
	s.Log.Info("sign-in", "client", client, "user", user)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		s.sessions.delete(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true,
		SameSite: http.SameSiteStrictMode})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// portainerFailed handles an error from a Portainer call; an expired token ends the session.
func (s *Server) portainerFailed(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, portainer.ErrUnauthorized) {
		if c, cerr := r.Cookie(cookieName); cerr == nil {
			s.sessions.delete(c.Value)
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	s.Log.Error("portainer", "path", r.URL.Path, "err", err)
	s.render(w, r, "error", http.StatusBadGateway, map[string]any{"Message": err.Error()})
}

var pageNames = []string{"login", "browse", "app", "form", "installed", "uninstall", "error"}

func parsePages() (map[string]*template.Template, error) {
	pages := map[string]*template.Template{}
	for _, name := range pageNames {
		t, err := template.New("layout.html").ParseFS(assets, "assets/templates/layout.html", "assets/templates/"+name+".html")
		if err != nil {
			return nil, err
		}
		pages[name] = t
	}
	return pages, nil
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, page string, status int, data map[string]any) {
	data["Page"], data["Version"], data["Session"] = page, s.Version, session(r)
	var buf bytes.Buffer
	if err := s.pages[page].Execute(&buf, data); err != nil {
		s.Log.Error("render", "page", page, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}
