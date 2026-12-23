// Package catalog reads the published Helm repository (index.yaml, chart packages) and the install-form
// questions (questions.json) that the release publishes next to it.
package catalog

import (
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// App is the latest version of one chart in the repository.
type App struct {
	Name        string
	Title       string
	Description string
	Icon        string
	Version     string
	AppVersion  string
	Category    string
	Tier        string // curated or generated
	Source      string // e.g. truenas/community; empty for curated charts
	Keywords    []string
	URL         string // chart package, always under the repository URL
}

type indexFile struct {
	Entries map[string][]struct {
		Name        string            `yaml:"name"`
		Version     string            `yaml:"version"`
		AppVersion  string            `yaml:"appVersion"`
		Description string            `yaml:"description"`
		Icon        string            `yaml:"icon"`
		Keywords    []string          `yaml:"keywords"`
		Annotations map[string]string `yaml:"annotations"`
		URLs        []string          `yaml:"urls"`
	} `yaml:"entries"`
}

// parseIndex returns the newest version of every chart, sorted by title. Entries whose package URL is
// outside the repository are skipped, so a tampered index cannot make the store fetch other hosts.
func parseIndex(data []byte, repo *url.URL) ([]App, error) {
	var idx indexFile
	if err := yaml.Unmarshal(data, &idx); err != nil {
		return nil, fmt.Errorf("index.yaml: %w", err)
	}
	if len(idx.Entries) == 0 {
		return nil, errors.New("index.yaml lists no charts")
	}
	apps := make([]App, 0, len(idx.Entries))
	for name, versions := range idx.Entries {
		best := -1
		for i, v := range versions {
			if v.Name == name && len(v.URLs) > 0 && (best < 0 || compareVersions(v.Version, versions[best].Version) > 0) {
				best = i
			}
		}
		if best < 0 {
			continue
		}
		v := versions[best]
		pkg, err := packageURL(repo, v.URLs[0])
		if err != nil {
			continue
		}
		title := v.Annotations["homelab-apps/display-name"]
		if title == "" {
			title = name
		}
		apps = append(apps, App{Name: name, Title: title, Description: v.Description, Icon: v.Icon,
			Version: v.Version, AppVersion: v.AppVersion, Category: v.Annotations["homelab-apps/category"],
			Tier: v.Annotations["homelab-apps/tier"], Source: v.Annotations["homelab-apps/source"],
			Keywords: v.Keywords, URL: pkg})
	}
	sort.Slice(apps, func(i, j int) bool {
		a, b := strings.ToLower(apps[i].Title), strings.ToLower(apps[j].Title)
		return a < b || (a == b && apps[i].Name < apps[j].Name)
	})
	return apps, nil
}

// packageURL resolves a chart URL from the index and requires it to stay under the repository.
func packageURL(repo *url.URL, raw string) (string, error) {
	ref, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	u := repo.ResolveReference(ref)
	base := strings.TrimSuffix(repo.Path, "/") + "/"
	if u.Scheme != repo.Scheme || u.Host != repo.Host || !strings.HasPrefix(u.Path, base) ||
		strings.Contains(u.Path, "..") || !strings.HasSuffix(u.Path, ".tgz") || u.RawQuery != "" {
		return "", fmt.Errorf("chart URL %q is outside the repository", raw)
	}
	return u.String(), nil
}

// compareVersions orders semantic versions (an optional leading v, numeric parts, a pre-release sorts
// before its release). Unparseable versions compare as text.
func compareVersions(a, b string) int {
	pa, preA, okA := splitVersion(a)
	pb, preB, okB := splitVersion(b)
	if !okA || !okB {
		return strings.Compare(a, b)
	}
	for i := range 3 {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case preA == preB:
		return 0
	case preA == "":
		return 1
	case preB == "":
		return -1
	}
	return strings.Compare(preA, preB)
}

func splitVersion(v string) ([3]int, string, bool) {
	var out [3]int
	v = strings.TrimPrefix(v, "v")
	v, _, _ = strings.Cut(v, "+")
	core, pre, _ := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return out, "", false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, "", false
		}
		out[i] = n
	}
	return out, pre, true
}
