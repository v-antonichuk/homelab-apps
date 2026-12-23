// Package config reads the store's settings from STORE_* environment variables.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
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
	TrustedProxies    []netip.Prefix // STORE_TRUSTED_PROXIES: CIDRs whose X-Forwarded-For is believed
	IconHosts         []string       // STORE_ICON_HOSTS, default media.sys.truenas.net
	PublicURL         string         // STORE_PUBLIC_URL: shown in logs only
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
