package portainer

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const jwt = "test-session-token"

type call struct {
	Method, Path, Query, Auth string
	Body                      map[string]any
}

// fake replays responses recorded from Portainer 2.45.6 and records the requests it gets.
func fake(t *testing.T) (*Client, *[]call) {
	t.Helper()
	var calls []call
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := call{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Auth: r.Header.Get("Authorization")}
		if data, _ := io.ReadAll(r.Body); len(data) > 0 {
			_ = json.Unmarshal(data, &c.Body)
		}
		calls = append(calls, c)
		reply := func(status int, file string) {
			w.WriteHeader(status)
			if file != "" {
				data, _ := os.ReadFile(filepath.Join("testdata", file))
				_, _ = w.Write(data)
			}
		}
		switch {
		case r.URL.Path == "/api/auth" && c.Body["password"] == "right":
			_, _ = w.Write([]byte(`{"jwt":"` + jwt + `"}`))
		case r.URL.Path == "/api/auth":
			reply(http.StatusUnprocessableEntity, "auth-invalid.json")
		case c.Auth != "Bearer "+jwt:
			reply(http.StatusUnauthorized, "")
		case r.Method == http.MethodGet && r.URL.Path == "/api/endpoints/1/kubernetes/helm":
			reply(http.StatusOK, "releases.json")
		case r.URL.Path == "/api/endpoints/1/kubernetes/helm/it-tools" && r.Method == http.MethodGet:
			reply(http.StatusOK, "release-it-tools.json")
		case r.URL.Path == "/api/endpoints/1/kubernetes/helm/does-not-exist":
			reply(http.StatusNotFound, "release-missing.json")
		case r.URL.Path == "/api/kubernetes/1/namespaces" && r.Method == http.MethodPost && c.Body["Name"] == "ai":
			reply(http.StatusOK, "")
		case r.URL.Path == "/api/kubernetes/1/namespaces" && r.Method == http.MethodPost:
			reply(http.StatusBadRequest, "namespace-invalid.json")
		case r.URL.Path == "/api/kubernetes/1/namespaces":
			reply(http.StatusOK, "namespaces.json")
		case r.Method == http.MethodPost && r.URL.Path == "/api/endpoints/1/kubernetes/helm":
			reply(http.StatusCreated, "")
		case r.Method == http.MethodDelete:
			reply(http.StatusNoContent, "")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL, srv.Client(), 1)
	if err != nil {
		t.Fatal(err)
	}
	return c, &calls
}

func TestLogin(t *testing.T) {
	c, calls := fake(t)
	ctx := context.Background()
	if _, err := c.Login(ctx, "admin", "wrong"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("wrong password: %v", err)
	}
	token, err := c.Login(ctx, "admin", "right")
	if err != nil || token != jwt {
		t.Fatalf("login: %q %v", token, err)
	}
	if (*calls)[1].Body["username"] != "admin" || (*calls)[1].Auth != "" {
		t.Fatalf("login request = %+v", (*calls)[1])
	}
}

func TestReadCalls(t *testing.T) {
	c, _ := fake(t)
	ctx := context.Background()
	rels, err := c.Releases(ctx, jwt)
	if err != nil || len(rels) != 15 {
		t.Fatalf("releases: %d %v", len(rels), err)
	}
	found := false
	for _, r := range rels {
		found = found || (r.Name == "it-tools" && r.Namespace == "tools" && r.Chart == "it-tools-1.1.16")
	}
	if !found {
		t.Fatal("it-tools not listed")
	}
	d, err := c.Release(ctx, jwt, "tools", "it-tools")
	if err != nil {
		t.Fatal(err)
	}
	if d.ChartReference.RepoURL != "https://v-antonichuk.github.io/homelab-apps" || d.ChartReference.ChartPath != "it-tools" ||
		d.Chart.Metadata.Version != "1.1.16" || d.Info.Status != "deployed" || d.Values.UserSupplied == "" {
		t.Fatalf("detail = %+v", d)
	}
	ns, err := c.Namespaces(ctx, jwt)
	if err != nil {
		t.Fatal(err)
	}
	system := map[string]bool{}
	for _, n := range ns {
		system[n.Name] = n.System
	}
	if len(ns) != 14 || !system["kube-system"] || !system["portainer"] || system["media"] || system["monitoring"] {
		t.Fatalf("namespaces = %v", ns)
	}
}

func TestErrors(t *testing.T) {
	c, _ := fake(t)
	ctx := context.Background()
	_, err := c.Release(ctx, jwt, "tools", "does-not-exist")
	var pe *Error
	if !errors.As(err, &pe) || pe.Status != http.StatusNotFound || pe.Details != "Release: not found" {
		t.Fatalf("missing release: %v", err)
	}
	if _, err := c.Releases(ctx, "expired"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expired token: %v", err)
	}
}

func TestWriteCalls(t *testing.T) {
	c, calls := fake(t)
	ctx := context.Background()
	in := Install{Name: "agent-hub", Namespace: "tools", Chart: "agent-hub", Version: "1.1.0",
		Repo: "https://v-antonichuk.github.io/homelab-apps", Values: "ingress:\n  enabled: false\n"}
	if err := c.Install(ctx, jwt, in); err != nil {
		t.Fatal(err)
	}
	got := (*calls)[0]
	if got.Body["name"] != "agent-hub" || got.Body["repo"] != in.Repo || got.Body["values"] != in.Values ||
		got.Auth != "Bearer "+jwt {
		t.Fatalf("install request = %+v", got)
	}
	if err := c.Uninstall(ctx, jwt, "tools", "agent-hub"); err != nil {
		t.Fatal(err)
	}
	if d := (*calls)[1]; d.Method != http.MethodDelete || d.Path != "/api/endpoints/1/kubernetes/helm/agent-hub" ||
		d.Query != "namespace=tools" {
		t.Fatalf("uninstall request = %+v", d)
	}
	if err := c.CreateNamespace(ctx, jwt, "ai"); err != nil {
		t.Fatal(err)
	}
	if n := (*calls)[2]; n.Method != http.MethodPost || n.Path != "/api/kubernetes/1/namespaces" || n.Body["Name"] != "ai" ||
		n.Auth != "Bearer "+jwt {
		t.Fatalf("create namespace request = %+v", n)
	}
	var pe *Error
	if err := c.CreateNamespace(ctx, jwt, "Bad_Name"); !errors.As(err, &pe) || pe.Status != http.StatusBadRequest ||
		!strings.Contains(pe.Details, "RFC 1123") {
		t.Fatalf("invalid namespace: %v", err)
	}
}

func TestNewValidates(t *testing.T) {
	if _, err := New("http://portainer.example.com", http.DefaultClient, 1); err == nil {
		t.Fatal("accepted http")
	}
	if _, err := New("https://portainer.example.com", http.DefaultClient, 0); err == nil {
		t.Fatal("accepted environment 0")
	}
}
