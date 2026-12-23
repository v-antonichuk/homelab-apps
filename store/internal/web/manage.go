package web

import (
	"net/http"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/v-antonichuk/homelab-apps/store/internal/catalog"
	"github.com/v-antonichuk/homelab-apps/store/internal/portainer"
)

type installedRow struct {
	portainer.Release
	App     *catalog.App // nil when the chart is not in this store's catalog
	Version string       // the release's chart version
	Update  bool
}

// installed lists the Helm releases Portainer shows; apps from this catalog get Configure and Uninstall.
func (s *Server) installed(w http.ResponseWriter, r *http.Request) {
	rels, err := s.Portainer.Releases(r.Context(), session(r).JWT)
	if err != nil {
		s.portainerFailed(w, r, err)
		return
	}
	apps, catErr := s.Catalog.Apps(r.Context())
	rows := make([]installedRow, 0, len(rels))
	for _, rel := range rels {
		row := installedRow{Release: rel}
		for i := range apps {
			if v, ok := strings.CutPrefix(rel.Chart, apps[i].Name+"-"); ok && v != "" && v[0] >= '0' && v[0] <= '9' {
				row.App, row.Version, row.Update = &apps[i], v, v != apps[i].Version
			}
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b installedRow) int { return strings.Compare(a.Namespace+"/"+a.Name, b.Namespace+"/"+b.Name) })
	data := map[string]any{"Rows": rows, "Done": r.URL.Query().Get("done"), "Removed": r.URL.Query().Get("removed")}
	if catErr != nil {
		data["Warning"] = catErr.Error()
	}
	s.render(w, r, "installed", http.StatusOK, data)
}

// ownRelease loads a release and its catalog app; it renders an error and returns false for releases
// whose chart did not come from this store's repository.
func (s *Server) ownRelease(w http.ResponseWriter, r *http.Request, namespace, name string) (*portainer.Detail, catalog.App, bool) {
	d, err := s.Portainer.Release(r.Context(), session(r).JWT, namespace, name)
	if err != nil {
		s.portainerFailed(w, r, err)
		return nil, catalog.App{}, false
	}
	if strings.TrimSuffix(d.ChartReference.RepoURL, "/") != s.Catalog.RepoURL() {
		s.render(w, r, "error", http.StatusForbidden, map[string]any{"Message": name +
			" was not installed from this store's repository; manage it in Portainer."})
		return nil, catalog.App{}, false
	}
	a, ok := s.findApp(w, r, d.ChartReference.ChartPath)
	return d, a, ok
}

func (s *Server) configurePage(w http.ResponseWriter, r *http.Request) {
	s.configureForm(w, r, r.URL.Query().Get("namespace"), r.URL.Query().Get("name"), false)
}

func (s *Server) configure(w http.ResponseWriter, r *http.Request) {
	s.configureForm(w, r, r.PostFormValue("namespace"), r.PostFormValue("release"), true)
}

func (s *Server) configureForm(w http.ResponseWriter, r *http.Request, namespace, name string, submit bool) {
	d, a, ok := s.ownRelease(w, r, namespace, name)
	if !ok {
		return
	}
	current := map[string]any{}
	if err := yaml.Unmarshal([]byte(d.Values.UserSupplied), &current); err != nil || current == nil {
		current = map[string]any{}
	}
	p, err := s.newFormPage(r, a, current, true)
	if err != nil {
		s.portainerFailed(w, r, err)
		return
	}
	p.Name, p.Namespace = d.Name, d.Namespace
	p.Version, p.Versions = d.Chart.Metadata.Version, []string{d.Chart.Metadata.Version}
	if a.Version != p.Version {
		p.Versions = append(p.Versions, a.Version)
	}
	if !submit {
		s.render(w, r, "form", http.StatusOK, map[string]any{"P": p})
		return
	}
	values, valid := p.Form.Apply(r.PostForm)
	if v := r.PostFormValue("version"); slices.Contains(p.Versions, v) {
		p.Version = v
	} else {
		p.Error = "Choose one of the chart versions."
	}
	if !valid && p.Error == "" {
		p.Error = "Some fields need attention."
	}
	if p.Error == "" {
		p.Error = s.deploy(r, a.Name, d.Name, d.Namespace, p.Version, values)
	}
	if p.Error != "" {
		s.render(w, r, "form", http.StatusUnprocessableEntity, map[string]any{"P": p})
		return
	}
	http.Redirect(w, r, "/installed?done="+d.Name, http.StatusSeeOther)
}

func (s *Server) uninstallPage(w http.ResponseWriter, r *http.Request) {
	d, a, ok := s.ownRelease(w, r, r.URL.Query().Get("namespace"), r.URL.Query().Get("name"))
	if !ok {
		return
	}
	s.render(w, r, "uninstall", http.StatusOK, map[string]any{"D": d, "App": a})
}

func (s *Server) uninstall(w http.ResponseWriter, r *http.Request) {
	d, a, ok := s.ownRelease(w, r, r.PostFormValue("namespace"), r.PostFormValue("release"))
	if !ok {
		return
	}
	if r.PostFormValue("confirm") != d.Name {
		s.render(w, r, "uninstall", http.StatusUnprocessableEntity, map[string]any{"D": d, "App": a,
			"Error": "Type the name exactly to confirm."})
		return
	}
	if err := s.Portainer.Uninstall(r.Context(), session(r).JWT, d.Namespace, d.Name); err != nil {
		s.portainerFailed(w, r, err)
		return
	}
	s.Log.Info("uninstall", "user", session(r).User, "release", d.Name, "namespace", d.Namespace)
	http.Redirect(w, r, "/installed?removed="+d.Name, http.StatusSeeOther)
}
