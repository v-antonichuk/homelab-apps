// Package config reads the store's settings from STORE_* environment variables.
package config

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Config is the store's configuration.
type Config struct {
	Listen            string         // STORE_LISTEN, default :8080
	RepoURL           string         // STORE_REPO_URL: the Helm repository (https, holds index.yaml)
	PortainerURL      string         // STORE_PORTAINER_URL (https)
	PortainerCAFile   string         // STORE_PORTAINER_CA_FILE: trust only this CA for Portainer
	PortainerCAPEM    string         // STORE_PORTAINER_CA_PEM: the same CA inline (wins over the file)
	PortainerServer   string         // STORE_PORTAINER_SERVER_NAME: name in Portainer's certificate
	PortainerEndpoint int            // STORE_PORTAINER_ENDPOINT, default 1
	BaseValues        map[string]any // STORE_BASE_VALUES (YAML) or STORE_BASE_VALUES_FILE: values every install starts from
	Namespaces        []string       // STORE_NAMESPACES: comma list; empty allows every non-system namespace
	// CategoryNamespaces maps a lowercase catalog category to the namespace its apps go to, created on
	// first install. STORE_CATEGORY_NAMESPACES ("Category=namespace,…") replaces the default; "off" empties it.
	CategoryNamespaces map[string]string
	TrustedProxies     []netip.Prefix // STORE_TRUSTED_PROXIES: CIDRs whose X-Forwarded-For is believed
	IconHosts          []string       // STORE_ICON_HOSTS, default media.sys.truenas.net
	PublicURL          string         // STORE_PUBLIC_URL: shown in logs only
}

// Load reads the environment through getenv (os.Getenv in production).
func Load(getenv func(string) string) (*Config, error) {
	c := &Config{Listen: def(getenv("STORE_LISTEN"), ":8080"), RepoURL: getenv("STORE_REPO_URL"),
		PortainerURL: getenv("STORE_PORTAINER_URL"), PortainerCAFile: getenv("STORE_PORTAINER_CA_FILE"),
		PortainerCAPEM:  getenv("STORE_PORTAINER_CA_PEM"),
		PortainerServer: getenv("STORE_PORTAINER_SERVER_NAME"), PublicURL: getenv("STORE_PUBLIC_URL"),
		Namespaces: list(getenv("STORE_NAMESPACES")),
		IconHosts:  list(def(getenv("STORE_ICON_HOSTS"), "media.sys.truenas.net"))}
	var errs []error
	if !strings.HasPrefix(c.RepoURL, "https://") {
		errs = append(errs, errors.New("STORE_REPO_URL must be an https URL"))
	}
	if !strings.HasPrefix(c.PortainerURL, "https://") {
		errs = append(errs, errors.New("STORE_PORTAINER_URL must be an https URL"))
	}
	endpoint, err := strconv.Atoi(def(getenv("STORE_PORTAINER_ENDPOINT"), "1"))
	if err != nil || endpoint <= 0 {
		errs = append(errs, errors.New("STORE_PORTAINER_ENDPOINT must be a positive number"))
	}
	c.PortainerEndpoint = endpoint
	c.CategoryNamespaces, err = categoryNamespaces(getenv("STORE_CATEGORY_NAMESPACES"))
	if err != nil {
		errs = append(errs, err)
	}
	for _, raw := range list(getenv("STORE_TRUSTED_PROXIES")) {
		p, err := netip.ParsePrefix(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("STORE_TRUSTED_PROXIES: %w", err))
			continue
		}
		c.TrustedProxies = append(c.TrustedProxies, p.Masked())
	}
	c.BaseValues = map[string]any{}
	raw, source := []byte(getenv("STORE_BASE_VALUES")), "STORE_BASE_VALUES"
	if path := getenv("STORE_BASE_VALUES_FILE"); len(raw) == 0 && path != "" {
		raw, err = os.ReadFile(path)
		source = "STORE_BASE_VALUES_FILE"
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", source, err))
		}
	}
	if len(raw) > 0 {
		if err := yaml.Unmarshal(raw, &c.BaseValues); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", source, err))
		}
		if c.BaseValues == nil {
			c.BaseValues = map[string]any{}
		}
	}
	return c, errors.Join(errs...)
}

// DefaultCategoryNamespaces groups the catalog's categories into a few namespaces. Monitoring apps get
// "observability" so they stay out of the cluster's own "monitoring" (Prometheus, Grafana).
var DefaultCategoryNamespaces = map[string]string{
	"media": "media", "media management": "media", "media servers": "media", "downloaders": "media",
	"productivity": "productivity", "financial": "productivity", "health": "productivity", "utilities": "productivity",
	"networking": "network", "storage": "storage", "backup": "storage", "security": "security",
	"authentication": "security", "games": "games", "monitoring": "observability", "ai": "ai",
	"home automation": "home", "management": "tools", "database": "tools", "development": "tools",
}

// A namespace name: a DNS label (RFC 1123), at most 63 characters.
var namespaceRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// ValidCategoryNamespace reports whether the store may create name: a DNS label that is not "default"
// and not reserved for Kubernetes ("kube-…").
func ValidCategoryNamespace(name string) bool {
	return namespaceRE.MatchString(name) && name != "default" && !strings.HasPrefix(name, "kube-")
}

func categoryNamespaces(raw string) (map[string]string, error) {
	switch strings.TrimSpace(raw) {
	case "":
		return maps.Clone(DefaultCategoryNamespaces), nil
	case "off":
		return map[string]string{}, nil
	}
	out := map[string]string{}
	for _, pair := range list(raw) {
		category, ns, ok := strings.Cut(pair, "=")
		category, ns = strings.ToLower(strings.TrimSpace(category)), strings.TrimSpace(ns)
		if !ok || category == "" || !ValidCategoryNamespace(ns) {
			return nil, fmt.Errorf("STORE_CATEGORY_NAMESPACES: %q must be Category=namespace with a DNS-label "+
				"namespace other than default or kube-*", pair)
		}
		out[category] = ns
	}
	return out, nil
}

func def(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func list(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
