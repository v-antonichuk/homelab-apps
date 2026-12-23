package catalog

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const published = "https://v-antonichuk.github.io/homelab-apps"

// repoServer serves testdata (real files from the published repository) under /homelab-apps/,
// with the published base URL in index.yaml pointed at itself.
func repoServer(t *testing.T, skip ...string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		name := strings.TrimPrefix(r.URL.Path, "/homelab-apps/")
		for _, s := range skip {
			if name == s {
				http.NotFound(w, r)
				return
			}
		}
		data, err := os.ReadFile(filepath.Join("testdata", filepath.Base(name)))
		if err != nil || name == r.URL.Path {
			http.NotFound(w, r)
			return
		}
		if name == "index.yaml" {
			data = bytes.ReplaceAll(data, []byte(published), []byte(srv.URL+"/homelab-apps"))
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func newCatalog(t *testing.T, srv *httptest.Server) *Catalog {
	t.Helper()
	c, err := New(srv.URL+"/homelab-apps", srv.Client(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAppsFromPublishedIndex(t *testing.T) {
	srv, _ := repoServer(t)
	c := newCatalog(t, srv)
	apps, err := c.Apps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, a := range apps {
		titles = append(titles, a.Title)
	}
	want := "Actual Budget,Agent Hub,Anki Sync Server,Bazarr,IT Tools,Radarr"
	if strings.Join(titles, ",") != want {
		t.Fatalf("titles = %v, want %s", titles, want)
	}
	it, ok, _ := c.App(context.Background(), "it-tools")
	if !ok || it.Version != "1.1.16" || it.Category != "Productivity" || it.Tier != "generated" ||
		it.Source != "truenas/community" || it.URL != srv.URL+"/homelab-apps/it-tools-1.1.16.tgz" {
		t.Fatalf("it-tools = %+v", it)
	}
	if r, _, _ := c.App(context.Background(), "radarr"); r.Tier != "curated" || r.Source != "" {
		t.Fatalf("radarr = %+v", r)
	}
	if c.RepoURL() != srv.URL+"/homelab-apps" {
		t.Fatalf("RepoURL = %s", c.RepoURL())
	}
}

func TestQuestions(t *testing.T) {
	srv, _ := repoServer(t)
	c := newCatalog(t, srv)
	if _, err := c.Apps(context.Background()); err != nil {
		t.Fatal(err)
	}
	q := c.Questions("agent-hub")
	if len(q) != 1 || q[0].Env != "AGENT_HUB_VIEWER_PASSWORD" || !q[0].Private || !q[0].Required ||
		q[0].MinLength == nil || *q[0].MinLength != 8 || q[0].Group != "Agent Hub Configuration" {
		t.Fatalf("agent-hub questions = %+v", q)
	}
	if len(c.Questions("it-tools")) != 0 {
		t.Fatal("it-tools has no questions")
	}
}

func TestMissingQuestionsKeepsApps(t *testing.T) {
	srv, _ := repoServer(t, "questions.json")
	apps, err := newCatalog(t, srv).Apps(context.Background())
	if len(apps) != 6 || err == nil || !strings.Contains(err.Error(), "questions unavailable") {
		t.Fatalf("apps=%d err=%v", len(apps), err)
	}
}

func TestCacheAndFailedRefresh(t *testing.T) {
	srv, hits := repoServer(t)
	c := newCatalog(t, srv)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	if _, err := c.Apps(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := hits.Load()
	_, _ = c.Apps(context.Background())
	if hits.Load() != first {
		t.Fatal("refetched within ttl")
	}
	now = now.Add(2 * time.Minute)
	srv.Close()
	apps, err := c.Apps(context.Background())
	if len(apps) != 6 || err == nil {
		t.Fatalf("failed refresh: apps=%d err=%v", len(apps), err)
	}
}

func TestChartPackages(t *testing.T) {
	srv, _ := repoServer(t)
	c := newCatalog(t, srv)
	for name, image := range map[string]string{"it-tools": "ghcr.io/corentinth/it-tools",
		"agent-hub": "ghcr.io/uurdemir/agent-hub-ui", "radarr": "ghcr.io/linuxserver/radarr"} {
		a, ok, err := c.App(context.Background(), name)
		if !ok || err != nil {
			t.Fatalf("%s: ok=%v err=%v", name, ok, err)
		}
		ch, err := c.Chart(context.Background(), a)
		if err != nil {
			t.Fatal(err)
		}
		img, _ := ch.Values["image"].(map[string]any)
		if img["repository"] != image {
			t.Errorf("%s image = %v", name, img["repository"])
		}
		if _, ok := ch.Schema["x-ui"]; !ok {
			t.Errorf("%s schema has no x-ui", name)
		}
	}
}

func TestPackageURLStaysInRepository(t *testing.T) {
	repo, _ := url.Parse(published + "/")
	if u, err := packageURL(repo, "radarr-0.1.0.tgz"); err != nil || u != published+"/radarr-0.1.0.tgz" {
		t.Fatalf("relative: %s %v", u, err)
	}
	for _, bad := range []string{"https://example.com/homelab-apps/x-1.0.0.tgz", "http://v-antonichuk.github.io/homelab-apps/x.tgz",
		"https://v-antonichuk.github.io/other/x-1.0.0.tgz", "../other/x.tgz", "x-1.0.0.tgz?y=1", "index.yaml"} {
		if _, err := packageURL(repo, bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestRedirectToOtherHostRefused(t *testing.T) {
	other := httptest.NewTLSServer(http.NotFoundHandler())
	defer other.Close()
	srv := httptest.NewTLSServer(http.RedirectHandler(other.URL+"/index.yaml", http.StatusFound))
	defer srv.Close()
	c, _ := New(srv.URL, srv.Client(), time.Minute)
	if _, err := c.Apps(context.Background()); err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("err = %v", err)
	}
}

func TestCompareVersions(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{{"1.10.0", "1.9.9", 1}, {"v1.22.0", "1.22.0", 0}, {"1.0.0-rc.1", "1.0.0", -1}, {"0.2.0", "0.10.0", -1}} {
		if got := compareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("compare(%s,%s) = %d", tc.a, tc.b, got)
		}
	}
}

func TestNewRequiresHTTPS(t *testing.T) {
	if _, err := New("http://example.com/repo", http.DefaultClient, time.Minute); err == nil {
		t.Fatal("accepted http")
	}
	if _, err := ParseChart("x", []byte("not gzip")); err == nil || errors.Is(err, errTooLarge) {
		t.Fatalf("readChart garbage: %v", err)
	}
}
