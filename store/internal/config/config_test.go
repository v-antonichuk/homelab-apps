package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoad(t *testing.T) {
	base := filepath.Join(t.TempDir(), "base.yaml")
	// The homelab cluster's global.yaml plus the ingress class it needs.
	if err := os.WriteFile(base, []byte("global:\n  domain: avpit.net\n  timezone: America/New_York\n"+
		"ingress:\n  className: traefik\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(env(map[string]string{
		"STORE_REPO_URL":              "https://v-antonichuk.github.io/homelab-apps",
		"STORE_PORTAINER_URL":         "https://portainer.portainer.svc:9443",
		"STORE_PORTAINER_SERVER_NAME": "portainer.avpit.net",
		"STORE_BASE_VALUES_FILE":      base,
		"STORE_NAMESPACES":            "media, tools,",
		"STORE_TRUSTED_PROXIES":       "10.244.0.0/16",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":8080" || c.PortainerEndpoint != 1 || strings.Join(c.Namespaces, ",") != "media,tools" ||
		c.IconHosts[0] != "media.sys.truenas.net" || c.TrustedProxies[0].String() != "10.244.0.0/16" {
		t.Fatalf("config = %+v", c)
	}
	if g, _ := c.BaseValues["global"].(map[string]any); g["domain"] != "avpit.net" {
		t.Fatalf("base values = %v", c.BaseValues)
	}
}

func TestInlineBaseValuesWin(t *testing.T) {
	c, err := Load(env(map[string]string{"STORE_REPO_URL": "https://v-antonichuk.github.io/homelab-apps",
		"STORE_PORTAINER_URL": "https://portainer.portainer.svc:9443", "STORE_BASE_VALUES_FILE": "/does/not/exist",
		"STORE_BASE_VALUES": "ingress:\n  className: traefik\n", "STORE_PORTAINER_CA_PEM": "-----BEGIN CERTIFICATE-----"}))
	if err != nil {
		t.Fatal(err)
	}
	if i, _ := c.BaseValues["ingress"].(map[string]any); i["className"] != "traefik" || c.PortainerCAPEM == "" {
		t.Fatalf("config = %+v", c)
	}
}

func TestLoadRejects(t *testing.T) {
	_, err := Load(env(map[string]string{"STORE_REPO_URL": "http://example.com", "STORE_PORTAINER_ENDPOINT": "x",
		"STORE_TRUSTED_PROXIES": "nonsense", "STORE_BASE_VALUES_FILE": "/does/not/exist"}))
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"STORE_REPO_URL", "STORE_PORTAINER_URL", "STORE_PORTAINER_ENDPOINT",
		"STORE_TRUSTED_PROXIES", "STORE_BASE_VALUES_FILE"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %s: %v", want, err)
		}
	}
}

func TestCategoryNamespaces(t *testing.T) {
	need := map[string]string{"STORE_REPO_URL": "https://v-antonichuk.github.io/homelab-apps",
		"STORE_PORTAINER_URL": "https://portainer.portainer.svc:9443"}
	c, err := Load(env(need))
	if err != nil || c.CategoryNamespaces["media management"] != "media" || c.CategoryNamespaces["monitoring"] != "observability" {
		t.Fatalf("default: %v %v", c.CategoryNamespaces, err)
	}
	c.CategoryNamespaces["media"] = "changed"
	if DefaultCategoryNamespaces["media"] != "media" {
		t.Fatal("Load handed out the shared default map")
	}
	need["STORE_CATEGORY_NAMESPACES"] = "Media Management=arr, Games=games"
	if c, err = Load(env(need)); err != nil || len(c.CategoryNamespaces) != 2 || c.CategoryNamespaces["media management"] != "arr" {
		t.Fatalf("override: %v %v", c.CategoryNamespaces, err)
	}
	need["STORE_CATEGORY_NAMESPACES"] = "off"
	if c, err = Load(env(need)); err != nil || len(c.CategoryNamespaces) != 0 {
		t.Fatalf("off: %v %v", c.CategoryNamespaces, err)
	}
	for _, bad := range []string{"Media=kube-system", "Media=default", "Media=Media_Apps", "Media", "=media"} {
		need["STORE_CATEGORY_NAMESPACES"] = bad
		if _, err := Load(env(need)); err == nil || !strings.Contains(err.Error(), "STORE_CATEGORY_NAMESPACES") {
			t.Errorf("%q accepted", bad)
		}
	}
}
