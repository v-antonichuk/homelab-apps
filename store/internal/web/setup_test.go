package web

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/v-antonichuk/homelab-apps/store/internal/catalog"
	"github.com/v-antonichuk/homelab-apps/store/internal/config"
	"github.com/v-antonichuk/homelab-apps/store/internal/portainer"
)

const (
	published = "https://v-antonichuk.github.io/homelab-apps"
	truenas   = "https://media.sys.truenas.net"
	token     = "test-session-token"
)

// env is a store wired to a fake repository (real published files) and a fake Portainer (real
// recorded responses), served over HTTPS with the full middleware chain.
type env struct {
	t       *testing.T
	store   *httptest.Server
	repo    string
	client  *http.Client
	mu      sync.Mutex
	calls   []map[string]any // install bodies and uninstall requests Portainer received
	expired bool
	refuse  bool // Portainer rejects namespace creation (recorded 400)
	cfg     *config.Config
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t}
	icons := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nicon"))
	}))
	var repo *httptest.Server
	repo = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := os.ReadFile(filepath.Join("..", "catalog", "testdata", filepath.Base(r.URL.Path)))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, "index.yaml") {
			data = bytes.ReplaceAll(data, []byte(published), []byte(repo.URL+"/homelab-apps"))
			data = bytes.ReplaceAll(data, []byte(truenas), []byte(icons.URL))
		}
		_, _ = w.Write(data)
	}))
	e.repo = repo.URL + "/homelab-apps"
	pt := httptest.NewTLSServer(http.HandlerFunc(e.portainer))
	for _, s := range []*httptest.Server{icons, repo, pt} {
		t.Cleanup(s.Close)
	}
	cat, err := catalog.New(e.repo, repo.Client(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	pc, _ := portainer.New(pt.URL, pt.Client(), 1)
	cfg := &config.Config{RepoURL: e.repo, Namespaces: []string{"media", "tools"}, IconHosts: []string{"127.0.0.1"},
		CategoryNamespaces: maps.Clone(config.DefaultCategoryNamespaces),
		TrustedProxies:     []netip.Prefix{netip.MustParsePrefix("10.244.0.0/16")},
		BaseValues: map[string]any{"global": map[string]any{"domain": "avpit.net", "timezone": "America/New_York"},
			"ingress": map[string]any{"className": "traefik"}}}
	e.cfg = cfg
	srv := &Server{Cfg: cfg, Catalog: cat, Portainer: pc, IconHTTP: icons.Client(), Version: "test",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	h, err := srv.Handler()
	if err != nil {
		t.Fatal(err)
	}
	e.store = httptest.NewTLSServer(h)
	t.Cleanup(e.store.Close)
	jar, _ := cookiejar.New(nil)
	e.client = e.store.Client()
	e.client.Jar = jar
	e.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return e
}

func (e *env) portainer(w http.ResponseWriter, r *http.Request) {
	reply := func(status int, file string, repoURL bool) {
		data, _ := os.ReadFile(filepath.Join("..", "portainer", "testdata", file))
		if repoURL {
			data = bytes.ReplaceAll(data, []byte(published), []byte(e.repo))
		}
		w.WriteHeader(status)
		_, _ = w.Write(data)
	}
	var body map[string]any
	if raw, _ := io.ReadAll(r.Body); len(raw) > 0 {
		_ = json.Unmarshal(raw, &body)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	switch p := r.URL.Path; {
	case p == "/api/auth" && body["password"] == "right":
		_, _ = w.Write([]byte(`{"jwt":"` + token + `"}`))
	case p == "/api/auth":
		reply(http.StatusUnprocessableEntity, "auth-invalid.json", false)
	case e.expired || r.Header.Get("Authorization") != "Bearer "+token:
		w.WriteHeader(http.StatusUnauthorized)
	case p == "/api/kubernetes/1/namespaces" && r.Method == http.MethodPost && e.refuse:
		reply(http.StatusBadRequest, "namespace-invalid.json", false)
	case p == "/api/kubernetes/1/namespaces" && r.Method == http.MethodPost:
		e.calls = append(e.calls, map[string]any{"createNamespace": body["Name"]})
	case p == "/api/kubernetes/1/namespaces":
		reply(http.StatusOK, "namespaces.json", false)
	case p == "/api/endpoints/1/kubernetes/helm" && r.Method == http.MethodGet:
		reply(http.StatusOK, "releases.json", false)
	case p == "/api/endpoints/1/kubernetes/helm" && r.Method == http.MethodPost:
		e.calls = append(e.calls, body)
		w.WriteHeader(http.StatusCreated)
	case p == "/api/endpoints/1/kubernetes/helm/it-tools" && r.Method == http.MethodDelete:
		e.calls = append(e.calls, map[string]any{"delete": "it-tools", "namespace": r.URL.Query().Get("namespace")})
		w.WriteHeader(http.StatusNoContent)
	case p == "/api/endpoints/1/kubernetes/helm/it-tools":
		reply(http.StatusOK, "release-it-tools.json", true)
	case p == "/api/endpoints/1/kubernetes/helm/cert-manager":
		reply(http.StatusOK, "release-cert-manager.json", false)
	default:
		reply(http.StatusNotFound, "release-missing.json", false)
	}
}

func (e *env) get(path string) (int, string, http.Header) {
	e.t.Helper()
	resp, err := e.client.Get(e.store.URL + path)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func (e *env) post(path string, form url.Values) (int, string, http.Header) {
	e.t.Helper()
	resp, err := e.client.PostForm(e.store.URL+path, form)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

var csrfRE = regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`)

// login signs in and returns the CSRF token from the first page.
func (e *env) login() string {
	e.t.Helper()
	if code, _, h := e.post("/login", url.Values{"username": {"admin"}, "password": {"right"}}); code != http.StatusSeeOther || h.Get("Location") != "/" {
		e.t.Fatalf("login: %d", code)
	}
	_, body, _ := e.get("/")
	m := csrfRE.FindStringSubmatch(body)
	if m == nil {
		e.t.Fatal("no CSRF token on the page")
	}
	return m[1]
}

func (e *env) lastCall() map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.calls) == 0 {
		e.t.Fatal("Portainer received no change")
	}
	return e.calls[len(e.calls)-1]
}
