package web

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestSignInRequiredAndHeaders(t *testing.T) {
	e := newEnv(t)
	code, _, h := e.get("/installed")
	if code != http.StatusSeeOther || h.Get("Location") != "/login" {
		t.Fatalf("unauthenticated: %d %s", code, h.Get("Location"))
	}
	_, _, h = e.get("/login")
	for _, k := range []string{"Content-Security-Policy", "Strict-Transport-Security", "X-Content-Type-Options"} {
		if h.Get(k) == "" {
			t.Errorf("missing %s", k)
		}
	}
	if !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Error("CSP allows framing")
	}
}

func TestWrongPasswordAndLockout(t *testing.T) {
	e := newEnv(t)
	for i := range 5 {
		code, body, _ := e.post("/login", url.Values{"username": {"admin"}, "password": {"wrong"}})
		if code != http.StatusUnauthorized || !strings.Contains(body, "Wrong username or password") {
			t.Fatalf("attempt %d: %d", i, code)
		}
	}
	code, body, _ := e.post("/login", url.Values{"username": {"admin"}, "password": {"right"}})
	if code != http.StatusTooManyRequests || !strings.Contains(body, "15 minutes") {
		t.Fatalf("after 5 failures: %d", code)
	}
}

func TestBrowseAndSearch(t *testing.T) {
	e := newEnv(t)
	e.login()
	_, body, _ := e.get("/")
	for _, want := range []string{"IT Tools", "Agent Hub", "Radarr", "Media Management", "Productivity", "/icon?name=it-tools"} {
		if !strings.Contains(body, want) {
			t.Errorf("catalog page lacks %q", want)
		}
	}
	_, body, _ = e.get("/?q=budget")
	if !strings.Contains(body, "Actual Budget") || strings.Contains(body, "Radarr") {
		t.Error("search for budget")
	}
	code, _, h := e.get("/icon?name=it-tools")
	if code != http.StatusOK || h.Get("Content-Type") != "image/png" || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("icon: %d %s", code, h.Get("Content-Type"))
	}
	if code, _, _ := e.get("/icon?name=radarr"); code != http.StatusNotFound {
		t.Fatalf("icon from a host outside the allowlist: %d", code)
	}
	if code, _, _ := e.get("/app?name=nope"); code != http.StatusNotFound {
		t.Fatalf("unknown app: %d", code)
	}
}

func TestInstall(t *testing.T) {
	e := newEnv(t)
	csrf := e.login()
	_, body, _ := e.get("/install?name=agent-hub")
	for _, want := range []string{`name="q.AGENT_HUB_VIEWER_PASSWORD"`, `type="password"`, ">media<", ">tools<", "Viewer Password"} {
		if !strings.Contains(body, want) {
			t.Errorf("install form lacks %s", want)
		}
	}
	if strings.Contains(body, ">traefik<") {
		t.Error("namespace outside STORE_NAMESPACES offered")
	}
	form := url.Values{"app": {"agent-hub"}, "release": {"agent-hub"}, "namespace": {"tools"},
		"q.AGENT_HUB_VIEWER_PASSWORD": {"correct-horse-battery"}, "vol.data.size": {"10Gi"},
		"image.tag": {"0.8.0"}, "ingress.enabled": {"on"}}
	if code, _, _ := e.post("/install", form); code != http.StatusForbidden {
		t.Fatalf("missing CSRF: %d", code)
	}
	form.Set("csrf", csrf)
	form.Set("release", "it-tools")
	if code, body, _ := e.post("/install", form); code != http.StatusUnprocessableEntity || !strings.Contains(body, "already exists") {
		t.Fatalf("existing release: %d", code)
	}
	form.Set("release", "agent-hub")
	code, _, h := e.post("/install", form)
	if code != http.StatusSeeOther || h.Get("Location") != "/installed?done=agent-hub" {
		t.Fatalf("install: %d %s", code, h.Get("Location"))
	}
	call := e.lastCall()
	if call["name"] != "agent-hub" || call["namespace"] != "tools" || call["chart"] != "agent-hub" ||
		call["version"] != "1.1.0" || call["repo"] != e.repo {
		t.Fatalf("install request = %v", call)
	}
	var v map[string]any
	if err := yaml.Unmarshal([]byte(call["values"].(string)), &v); err != nil {
		t.Fatal(err)
	}
	if v["env"].(map[string]any)["AGENT_HUB_VIEWER_PASSWORD"] != "correct-horse-battery" ||
		v["global"].(map[string]any)["domain"] != "avpit.net" || v["ingress"].(map[string]any)["className"] != "traefik" ||
		v["ingress"].(map[string]any)["enabled"] != true || v["persistence"].(map[string]any)["data"].(map[string]any)["size"] != "10Gi" {
		t.Fatalf("values = %v", v)
	}
}

func TestConfigureAndUninstall(t *testing.T) {
	e := newEnv(t)
	csrf := e.login()
	_, body, _ := e.get("/installed")
	if !strings.Contains(body, "/configure?namespace=tools&amp;name=it-tools") || !strings.Contains(body, "managed in Portainer") {
		t.Fatal("installed page")
	}
	_, body, _ = e.get("/configure?namespace=tools&name=it-tools")
	if !strings.Contains(body, `name="ingress.enabled" checked`) {
		t.Fatal("ingress not prefilled")
	}
	code, _, _ := e.post("/configure", url.Values{"csrf": {csrf}, "release": {"it-tools"}, "namespace": {"tools"},
		"version": {"1.1.16"}, "ingress.enabled": {"on"}, "res.memory": {"256Mi"}, "image.tag": {"2024.10.22-7ca5933"}})
	if code != http.StatusSeeOther {
		t.Fatalf("configure: %d", code)
	}
	var v map[string]any
	_ = yaml.Unmarshal([]byte(e.lastCall()["values"].(string)), &v)
	if v["ingress"].(map[string]any)["className"] != "traefik" || v["global"].(map[string]any)["puid"] != 1000 ||
		v["resources"].(map[string]any)["limits"].(map[string]any)["memory"] != "256Mi" {
		t.Fatalf("upgrade values = %v", v)
	}
	if code, body, _ := e.get("/configure?namespace=cert-manager&name=cert-manager"); code != http.StatusForbidden ||
		!strings.Contains(body, "manage it in Portainer") {
		t.Fatalf("foreign release: %d", code)
	}
	del := url.Values{"csrf": {csrf}, "release": {"it-tools"}, "namespace": {"tools"}, "confirm": {"it"}}
	if code, _, _ := e.post("/uninstall", del); code != http.StatusUnprocessableEntity {
		t.Fatalf("wrong confirmation: %d", code)
	}
	del.Set("confirm", "it-tools")
	if code, _, h := e.post("/uninstall", del); code != http.StatusSeeOther || e.lastCall()["delete"] != "it-tools" ||
		h.Get("Location") != "/installed?removed=it-tools" {
		t.Fatalf("uninstall: %d %v %s", code, e.lastCall(), h.Get("Location"))
	}
}

func TestExpiredPortainerTokenSignsOut(t *testing.T) {
	e := newEnv(t)
	e.login()
	e.mu.Lock()
	e.expired = true
	e.mu.Unlock()
	if code, _, h := e.get("/installed"); code != http.StatusSeeOther || h.Get("Location") != "/login" {
		t.Fatalf("expired token: %d", code)
	}
	e.mu.Lock()
	e.expired = false
	e.mu.Unlock()
	if code, _, _ := e.get("/installed"); code != http.StatusSeeOther {
		t.Fatal("session survived an expired token")
	}
}

func TestClientIPBehindTrustedProxy(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.244.0.0/16")}
	r := httptest.NewRequest(http.MethodPost, "/login", nil)
	r.RemoteAddr = "10.244.0.12:41000"
	r.Header.Set("X-Forwarded-For", "203.0.113.9, 192.168.0.50")
	if got := clientIP(r, trusted); got != "192.168.0.50" {
		t.Fatalf("behind Traefik: %s", got)
	}
	r.RemoteAddr = "192.168.0.77:5000"
	if got := clientIP(r, trusted); got != "192.168.0.77" {
		t.Fatalf("untrusted peer must not be able to spoof: %s", got)
	}
}

func TestInstalledBannerSaysRemoved(t *testing.T) {
	e := newEnv(t)
	e.login()
	_, body, _ := e.get("/installed?removed=it-tools")
	if !strings.Contains(body, "Removed it-tools") || strings.Contains(body, "until it runs") {
		t.Fatal("uninstall banner shows the install message")
	}
}

func TestCategoryNamespace(t *testing.T) {
	e := newEnv(t)
	csrf := e.login()
	// Agent Hub is Monitoring: observability, which doesn't exist yet.
	_, body, _ := e.get("/install?name=agent-hub")
	if !strings.Contains(body, `<option value="observability" selected>observability (new)</option>`) ||
		!strings.Contains(body, "created on install") {
		t.Fatal("install form doesn't offer the new category namespace")
	}
	for _, not := range []string{">monitoring<", ">kube-system<", ">portainer<", ">games"} {
		if strings.Contains(body, not) {
			t.Errorf("namespace %s offered", not)
		}
	}
	// Radarr is Media Management: media exists, nothing to create.
	_, body, _ = e.get("/install?name=radarr")
	if !strings.Contains(body, `<option value="media" selected>media</option>`) || strings.Contains(body, "(new)") {
		t.Fatal("radarr form")
	}

	form := url.Values{"csrf": {csrf}, "app": {"agent-hub"}, "release": {"agent-hub"},
		"q.AGENT_HUB_VIEWER_PASSWORD": {"correct-horse-battery"}, "vol.data.size": {"10Gi"}, "image.tag": {"0.8.0"}}
	for _, ns := range []string{"games", "kube-system", "monitoring"} {
		form.Set("namespace", ns)
		if code, body, _ := e.post("/install", form); code != http.StatusUnprocessableEntity || !strings.Contains(body, "Choose one of the namespaces") {
			t.Fatalf("namespace %s: %d", ns, code)
		}
	}
	if len(e.calls) != 0 {
		t.Fatalf("Portainer changed on a rejected form: %v", e.calls)
	}

	e.mu.Lock()
	e.refuse = true
	e.mu.Unlock()
	form.Set("namespace", "observability")
	if code, body, _ := e.post("/install", form); code != http.StatusUnprocessableEntity ||
		!strings.Contains(body, "Portainer refused to create namespace observability") {
		t.Fatalf("refused namespace: %d %s", code, body)
	}
	if len(e.calls) != 0 {
		t.Fatalf("installed without its namespace: %v", e.calls)
	}

	e.mu.Lock()
	e.refuse = false
	e.mu.Unlock()
	if code, _, _ := e.post("/install", form); code != http.StatusSeeOther {
		t.Fatalf("install: %d", code)
	}
	if len(e.calls) != 2 || e.calls[0]["createNamespace"] != "observability" || e.calls[1]["namespace"] != "observability" {
		t.Fatalf("calls = %v", e.calls)
	}
}

func TestCategoryNamespaceNeverSystem(t *testing.T) {
	e := newEnv(t)
	e.login()
	e.cfg.CategoryNamespaces["monitoring"] = "portainer" // a system namespace in the recorded list
	_, body, _ := e.get("/install?name=agent-hub")
	if strings.Contains(body, ">portainer") || strings.Contains(body, "(new)") {
		t.Fatal("system namespace offered")
	}
}
