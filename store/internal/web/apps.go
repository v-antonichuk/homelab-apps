package web

import (
	"context"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/v-antonichuk/homelab-apps/store/internal/catalog"
	"github.com/v-antonichuk/homelab-apps/store/internal/config"
	"github.com/v-antonichuk/homelab-apps/store/internal/form"
	"github.com/v-antonichuk/homelab-apps/store/internal/portainer"
)

// Helm release names: DNS labels of at most 53 characters.
var releaseRE = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,51}[a-z0-9])?$`)

type formPage struct {
	App        catalog.App
	Form       *form.Form
	Name       string
	Namespace  string
	Namespaces []string
	Create     string // the app's category namespace when it doesn't exist yet: created on install
	Configure  bool
	Version    string   // chart version to install
	Versions   []string // configure: the current version and the latest
	Error      string
}

func (s *Server) installPage(w http.ResponseWriter, r *http.Request) {
	a, ok := s.findApp(w, r, r.URL.Query().Get("name"))
	if !ok {
		return
	}
	p, err := s.newFormPage(r, a, s.Cfg.BaseValues, false)
	if err != nil {
		s.portainerFailed(w, r, err)
		return
	}
	p.Name = a.Name
	if ns := s.Cfg.CategoryNamespaces[strings.ToLower(a.Category)]; slices.Contains(p.Namespaces, ns) {
		p.Namespace = ns
	} else if len(p.Namespaces) > 0 {
		p.Namespace = p.Namespaces[0]
	}
	s.render(w, r, "form", http.StatusOK, map[string]any{"P": p})
}

func (s *Server) install(w http.ResponseWriter, r *http.Request) {
	a, ok := s.findApp(w, r, r.PostFormValue("app"))
	if !ok {
		return
	}
	p, err := s.newFormPage(r, a, s.Cfg.BaseValues, false)
	if err != nil {
		s.portainerFailed(w, r, err)
		return
	}
	jwt := session(r).JWT
	p.Name, p.Namespace = strings.TrimSpace(r.PostFormValue("release")), r.PostFormValue("namespace")
	values, valid := p.Form.Apply(r.PostForm)
	switch {
	case !releaseRE.MatchString(p.Name):
		p.Error = "Name: lowercase letters, digits and -, starting with a letter, at most 53 characters."
	case !slices.Contains(p.Namespaces, p.Namespace):
		p.Error = "Choose one of the namespaces."
	case !valid:
		p.Error = "Some fields need attention."
	}
	if p.Error == "" {
		rels, err := s.Portainer.Releases(r.Context(), jwt)
		if err != nil {
			s.portainerFailed(w, r, err)
			return
		}
		if slices.ContainsFunc(rels, func(x portainer.Release) bool { return x.Name == p.Name && x.Namespace == p.Namespace }) {
			p.Error = p.Name + " already exists in " + p.Namespace + ": choose another name or configure it."
		}
	}
	if p.Error == "" && p.Namespace == p.Create {
		p.Error = s.createNamespace(r, p.Namespace)
	}
	if p.Error == "" {
		p.Error = s.deploy(r, a.Name, p.Name, p.Namespace, a.Version, values)
	}
	if p.Error != "" {
		s.render(w, r, "form", http.StatusUnprocessableEntity, map[string]any{"P": p})
		return
	}
	http.Redirect(w, r, "/installed?done="+p.Name, http.StatusSeeOther)
}

// deploy sends an install or upgrade to Portainer and returns a message for the form on failure.
func (s *Server) deploy(r *http.Request, chart, name, namespace, version string, values map[string]any) string {
	raw, err := yaml.Marshal(values)
	if err != nil {
		return "Values could not be written: " + err.Error()
	}
	in := portainer.Install{Name: name, Namespace: namespace, Chart: chart, Version: version,
		Repo: s.Catalog.RepoURL(), Values: string(raw)}
	if err := s.Portainer.Install(r.Context(), session(r).JWT, in); err != nil {
		s.Log.Error("deploy", "release", name, "namespace", namespace, "err", err)
		return "Portainer refused the change: " + err.Error()
	}
	s.Log.Info("deploy", "user", session(r).User, "release", name, "namespace", namespace, "chart", chart, "version", version)
	return ""
}

// createNamespace creates the app's category namespace as the signed-in user and returns a message for
// the form on failure. One created meanwhile (another install, another user) is used, unless it's a system one.
func (s *Server) createNamespace(r *http.Request, name string) string {
	err := s.Portainer.CreateNamespace(r.Context(), session(r).JWT, name)
	if err != nil {
		all, lerr := s.Portainer.Namespaces(r.Context(), session(r).JWT)
		if lerr != nil || !slices.Contains(all, portainer.Namespace{Name: name}) {
			s.Log.Error("create namespace", "namespace", name, "err", err)
			return "Portainer refused to create namespace " + name + ": " + err.Error()
		}
		return ""
	}
	s.Log.Info("create namespace", "user", session(r).User, "namespace", name)
	return ""
}

func (s *Server) newFormPage(r *http.Request, a catalog.App, current map[string]any, configuring bool) (*formPage, error) {
	chart, err := s.Catalog.Chart(r.Context(), a)
	if err != nil {
		return nil, err
	}
	ns, create, err := s.namespaces(r.Context(), session(r).JWT, a)
	if err != nil {
		return nil, err
	}
	return &formPage{App: a, Namespaces: ns, Create: create, Configure: configuring, Version: a.Version,
		Form: form.Build(chart, s.Catalog.Questions(a.Name), current, configuring)}, nil
}

// namespaces offers the existing non-system namespaces that STORE_NAMESPACES (all, when empty) or a
// category allows, plus the app's own category namespace; create names that one when it doesn't exist yet.
func (s *Server) namespaces(ctx context.Context, jwt string, a catalog.App) (offer []string, create string, err error) {
	all, err := s.Portainer.Namespaces(ctx, jwt)
	if err != nil {
		return nil, "", err
	}
	allowed := func(n string) bool {
		return len(s.Cfg.Namespaces) == 0 || slices.Contains(s.Cfg.Namespaces, n) ||
			slices.Contains(slices.Collect(maps.Values(s.Cfg.CategoryNamespaces)), n)
	}
	exists := false
	own := s.Cfg.CategoryNamespaces[strings.ToLower(a.Category)]
	for _, n := range all {
		exists = exists || n.Name == own
		if !n.System && allowed(n.Name) {
			offer = append(offer, n.Name)
		}
	}
	if own != "" && !exists && config.ValidCategoryNamespace(own) {
		offer, create = append(offer, own), own
	}
	slices.Sort(offer)
	return offer, create, nil
}
