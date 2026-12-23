package form

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/v-antonichuk/homelab-apps/store/internal/catalog"
)

// Real cluster base values (clusters/homelab/global.yaml) and it-tools' user values as Portainer
// returned them for the restored release.
const (
	globalYAML  = "global:\n  domain: avpit.net\n  timezone: America/New_York\n  puid: 1000\n  pgid: 1000\n  storageClass: fast\n"
	itToolsYAML = "global:\n    domain: avpit.net\n    pgid: 1000\n    puid: 1000\n    storageClass: fast\n    timezone: America/New_York\n" +
		"ingress:\n    className: traefik\n    enabled: true\n"
)

func chart(t *testing.T, name string) *catalog.Chart {
	t.Helper()
	matches, _ := filepath.Glob(filepath.Join("..", "catalog", "testdata", name+"-*.tgz"))
	if len(matches) != 1 {
		t.Fatalf("no package for %s", name)
	}
	pkg, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	c, err := catalog.ParseChart(name, pkg)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func questions(t *testing.T, app string) []catalog.Question {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "catalog", "testdata", "questions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct{ Apps map[string][]catalog.Question }
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Apps[app]
}

func values(t *testing.T, raw string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := yaml.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func field(t *testing.T, f *Form, name string) *Field {
	t.Helper()
	for _, s := range f.Sections {
		for _, fd := range s.Fields {
			if fd.Name == name {
				return fd
			}
		}
	}
	t.Fatalf("no field %s", name)
	return nil
}

func post(kv ...string) url.Values {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v
}

func TestInstallFormForAgentHub(t *testing.T) {
	f := Build(chart(t, "agent-hub"), questions(t, "agent-hub"), values(t, globalYAML), false)
	var titles []string
	for _, s := range f.Sections {
		titles = append(titles, s.Title)
	}
	want := []string{"Agent Hub Configuration", "Web access", "Storage", "Resources", "Advanced"}
	if len(titles) != len(want) {
		t.Fatalf("sections = %v", titles)
	}
	for i := range want {
		if titles[i] != want[i] {
			t.Fatalf("sections = %v", titles)
		}
	}
	pw := field(t, f, "q.AGENT_HUB_VIEWER_PASSWORD")
	if pw.Kind != Password || !pw.Required || pw.Label != "Viewer Password" {
		t.Fatalf("password field = %+v", pw)
	}
	if v := field(t, f, "vol.data.size"); v.Value != "5Gi" {
		t.Fatalf("volume size = %q", v.Value)
	}
	if v := field(t, f, "ingress.enabled"); v.Value != "false" {
		t.Fatalf("ingress default = %q", v.Value)
	}
	if v := field(t, f, "image.tag"); v.Value == "" {
		t.Fatal("image tag not prefilled")
	}
}

func TestApplyValidatesQuestions(t *testing.T) {
	f := Build(chart(t, "agent-hub"), questions(t, "agent-hub"), values(t, globalYAML), false)
	base := post("vol.data.size", "5Gi", "image.tag", field(t, f, "image.tag").Value)
	if _, ok := f.Apply(base); ok || field(t, f, "q.AGENT_HUB_VIEWER_PASSWORD").Error != "Required." {
		t.Fatal("missing password accepted")
	}
	base.Set("q.AGENT_HUB_VIEWER_PASSWORD", "short")
	if _, ok := f.Apply(base); ok || field(t, f, "q.AGENT_HUB_VIEWER_PASSWORD").Error != "At least 8 characters." {
		t.Fatal("short password accepted")
	}
	base.Set("q.AGENT_HUB_VIEWER_PASSWORD", "correct-horse-battery")
	base.Set("vol.data.size", "20Gi")
	out, ok := f.Apply(base)
	if !ok {
		t.Fatal("valid form rejected")
	}
	if lookup(out, "env", nil).(map[string]any)["AGENT_HUB_VIEWER_PASSWORD"] != "correct-horse-battery" ||
		lookup(out, "persistence.data.size", nil) != "20Gi" || lookup(out, "global.domain", nil) != "avpit.net" ||
		lookup(out, "ingress.enabled", nil) != false {
		t.Fatalf("values = %v", out)
	}
	if field(t, f, "q.AGENT_HUB_VIEWER_PASSWORD").Value != "" {
		t.Fatal("password echoed back into the form")
	}
}

func TestConfigureKeepsPasswordAndOtherValues(t *testing.T) {
	current := values(t, globalYAML)
	current["env"] = map[string]any{"AGENT_HUB_VIEWER_PASSWORD": "correct-horse-battery", "LOG_LEVEL": "debug"}
	f := Build(chart(t, "agent-hub"), questions(t, "agent-hub"), current, true)
	pw := field(t, f, "q.AGENT_HUB_VIEWER_PASSWORD")
	if pw.Required || pw.Placeholder != "unchanged" {
		t.Fatalf("configure password = %+v", pw)
	}
	if field(t, f, "env.extra").Value != "LOG_LEVEL=debug" {
		t.Fatalf("extra env = %q", field(t, f, "env.extra").Value)
	}
	out, ok := f.Apply(post("vol.data.size", "5Gi", "image.tag", "0.8.0", "env.extra", "LOG_LEVEL=info\nTZ_EXTRA=1"))
	if !ok {
		t.Fatal("rejected")
	}
	e := out["env"].(map[string]any)
	if e["AGENT_HUB_VIEWER_PASSWORD"] != "correct-horse-battery" || e["LOG_LEVEL"] != "info" || e["TZ_EXTRA"] != "1" {
		t.Fatalf("env = %v", e)
	}
	if current["env"].(map[string]any)["LOG_LEVEL"] != "debug" {
		t.Fatal("Build changed the caller's values")
	}
}

func TestConfigureItToolsPreservesUnmanagedValues(t *testing.T) {
	f := Build(chart(t, "it-tools"), nil, values(t, itToolsYAML), true)
	if field(t, f, "ingress.enabled").Value != "true" {
		t.Fatal("ingress not prefilled from the release")
	}
	out, ok := f.Apply(post("ingress.enabled", "on", "ingress.host", "tools.avpit.net", "res.memory", "256Mi",
		"res.cpu", "500m", "image.tag", field(t, f, "image.tag").Value))
	if !ok {
		t.Fatalf("rejected: %+v", f.Sections)
	}
	for path, want := range map[string]any{"ingress.className": "traefik", "ingress.enabled": true,
		"ingress.host": "tools.avpit.net", "resources.limits.memory": "256Mi", "resources.limits.cpu": "500m",
		"global.timezone": "America/New_York"} {
		if got := lookup(out, path, nil); got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
	if _, ok := out["env"]; ok {
		t.Error("empty env written")
	}
	out, _ = f.Apply(post("image.tag", "x"))
	if lookup(out, "ingress.enabled", nil) != false || lookup(out, "ingress.host", nil) != nil {
		t.Fatalf("unchecked ingress = %v", out["ingress"])
	}
}

func TestApplyRejectsBadInput(t *testing.T) {
	f := Build(chart(t, "agent-hub"), questions(t, "agent-hub"), values(t, globalYAML), false)
	cases := map[string]string{"vol.data.size": "5GB", "ingress.host": "Not A Host", "res.memory": "1G",
		"res.cpu": "fast", "image.tag": "a b", "env.extra": "1BAD=x"}
	for name, bad := range cases {
		p := post("q.AGENT_HUB_VIEWER_PASSWORD", "correct-horse-battery", "vol.data.size", "5Gi", "image.tag", "1")
		p.Set(name, bad)
		if _, ok := f.Apply(p); ok || field(t, f, name).Error == "" {
			t.Errorf("%s=%q accepted", name, bad)
		}
	}
	p := post("q.AGENT_HUB_VIEWER_PASSWORD", "correct-horse-battery", "vol.data.size", "5Gi", "image.tag", "1",
		"env.extra", "AGENT_HUB_VIEWER_PASSWORD=override")
	if _, ok := f.Apply(p); ok {
		t.Error("extra env overriding a question accepted")
	}
}
