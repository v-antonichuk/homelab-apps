package web

import (
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"

	"github.com/v-antonichuk/homelab-apps/store/internal/catalog"
)

type categoryGroup struct {
	Name string
	Apps []catalog.App
}

// browse lists the catalog grouped by category, filtered by a search term and a category.
func (s *Server) browse(w http.ResponseWriter, r *http.Request) {
	apps, err := s.Catalog.Apps(r.Context())
	data := map[string]any{"Q": r.URL.Query().Get("q"), "Category": r.URL.Query().Get("category")}
	if err != nil {
		data["Warning"] = err.Error()
	}
	q := strings.ToLower(strings.TrimSpace(data["Q"].(string)))
	cat := data["Category"].(string)
	byCat := map[string][]catalog.App{}
	var names []string
	total := 0
	for _, a := range apps {
		c := a.Category
		if c == "" {
			c = "Other"
		}
		if !slices.Contains(names, c) {
			names = append(names, c)
		}
		if (cat != "" && c != cat) || (q != "" && !matches(a, q)) {
			continue
		}
		byCat[c] = append(byCat[c], a)
		total++
	}
	sort.Strings(names)
	var groups []categoryGroup
	for _, n := range names {
		if len(byCat[n]) > 0 {
			groups = append(groups, categoryGroup{Name: n, Apps: byCat[n]})
		}
	}
	data["Categories"], data["Groups"], data["Total"] = names, groups, total
	s.render(w, r, "browse", http.StatusOK, data)
}

func matches(a catalog.App, q string) bool {
	if strings.Contains(strings.ToLower(a.Title+" "+a.Name+" "+a.Description), q) {
		return true
	}
	return slices.ContainsFunc(a.Keywords, func(k string) bool { return strings.Contains(strings.ToLower(k), q) })
}

// appPage shows one app and its install button.
func (s *Server) appPage(w http.ResponseWriter, r *http.Request) {
	a, ok := s.findApp(w, r, r.URL.Query().Get("name"))
	if !ok {
		return
	}
	s.render(w, r, "app", http.StatusOK, map[string]any{"App": a, "Questions": len(s.Catalog.Questions(a.Name))})
}

// findApp looks an app up or renders a not-found page.
func (s *Server) findApp(w http.ResponseWriter, r *http.Request, name string) (catalog.App, bool) {
	a, ok, err := s.Catalog.App(r.Context(), name)
	if !ok {
		msg := "No app named " + name + " in the catalog."
		if err != nil {
			msg += " The catalog could not be read: " + err.Error()
		}
		s.render(w, r, "error", http.StatusNotFound, map[string]any{"Message": msg})
	}
	return a, ok
}

// icon serves an app's icon, fetched from an allowed host and cached in memory, so the page CSP
// keeps img-src 'self'.
func (s *Server) icon(w http.ResponseWriter, r *http.Request) {
	a, ok, _ := s.Catalog.App(r.Context(), r.URL.Query().Get("name"))
	u, err := url.Parse(a.Icon)
	if !ok || err != nil || u.Scheme != "https" || !slices.Contains(s.Cfg.IconHosts, u.Hostname()) {
		http.NotFound(w, r)
		return
	}
	img, err := s.icons.get(r.Context(), s.IconHTTP, u.String())
	if err != nil {
		s.Log.Warn("icon", "app", a.Name, "err", err)
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", img.contentType)
	h.Set("Cache-Control", "private, max-age=86400")
	// An SVG opened directly must not run scripts.
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	_, _ = w.Write(img.data)
}
