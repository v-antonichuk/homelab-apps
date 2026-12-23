// Package portainer calls the Portainer API on behalf of the signed-in user: every call carries that
// user's JWT, so Portainer's own permissions decide what the store may do.
package portainer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const maxResponse = 8 << 20

// ErrUnauthorized means the credentials or the session token were rejected; the user must sign in again.
var ErrUnauthorized = errors.New("portainer: not signed in or session expired")

// Client talks to one Portainer environment (endpoint).
type Client struct {
	base     *url.URL
	http     *http.Client
	endpoint int
}

// New creates a client for baseURL (https) and environment id.
func New(baseURL string, client *http.Client, endpoint int) (*Client, error) {
	u, err := url.Parse(strings.TrimSuffix(baseURL, "/"))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("portainer URL %q must be https", baseURL)
	}
	if endpoint <= 0 {
		return nil, errors.New("portainer environment id must be positive")
	}
	return &Client{base: u, http: client, endpoint: endpoint}, nil
}

// Release is one Helm release as Portainer lists it.
type Release struct {
	Name       string `json:"name"`
	Namespace  string `json:"namespace"`
	Revision   string `json:"revision"`
	Updated    string `json:"updated"`
	Status     string `json:"status"`
	Chart      string `json:"chart"` // name-version
	AppVersion string `json:"appVersion"`
}

// Detail is one release with the values the user supplied and where its chart came from.
type Detail struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Version   int    `json:"version"`
	Info      struct {
		Status string `json:"status"`
	} `json:"info"`
	Values struct {
		UserSupplied string `json:"userSuppliedValues"` // YAML
	} `json:"values"`
	ChartReference struct {
		ChartPath string `json:"chartPath"`
		RepoURL   string `json:"repoURL"`
	} `json:"chartReference"`
	Chart struct {
		Metadata struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"metadata"`
	} `json:"chart"`
}

// Install is an install or upgrade request; Portainer upgrades when the release exists.
type Install struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Chart     string `json:"chart"`
	Version   string `json:"version"`
	Repo      string `json:"repo"`
	Values    string `json:"values"` // YAML; replaces the release's user values on upgrade
}

// Login exchanges a username and password for a Portainer JWT.
func (c *Client) Login(ctx context.Context, username, password string) (string, error) {
	var out struct {
		JWT string `json:"jwt"`
	}
	body := map[string]string{"username": username, "password": password}
	if err := c.do(ctx, "", http.MethodPost, "/api/auth", nil, body, &out); err != nil {
		return "", err
	}
	if out.JWT == "" {
		return "", errors.New("portainer: login returned no token")
	}
	return out.JWT, nil
}

// Releases lists the Helm releases in the environment.
func (c *Client) Releases(ctx context.Context, jwt string) ([]Release, error) {
	var out []Release
	err := c.do(ctx, jwt, http.MethodGet, c.helmPath(""), nil, nil, &out)
	return out, err
}

// Release returns one release with its user values.
func (c *Client) Release(ctx context.Context, jwt, namespace, name string) (*Detail, error) {
	var out Detail
	q := url.Values{"namespace": {namespace}}
	if err := c.do(ctx, jwt, http.MethodGet, c.helmPath(name), q, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Install installs or upgrades a release.
func (c *Client) Install(ctx context.Context, jwt string, in Install) error {
	return c.do(ctx, jwt, http.MethodPost, c.helmPath(""), nil, in, nil)
}

// Uninstall removes a release.
func (c *Client) Uninstall(ctx context.Context, jwt, namespace, name string) error {
	return c.do(ctx, jwt, http.MethodDelete, c.helmPath(name), url.Values{"namespace": {namespace}}, nil, nil)
}

// Namespace is one namespace the user can see; System ones (kube-system, Portainer's own) are never offered.
type Namespace struct {
	Name   string `json:"Name"`
	System bool   `json:"IsSystem"`
}

// Namespaces lists the namespaces the user can see.
func (c *Client) Namespaces(ctx context.Context, jwt string) ([]Namespace, error) {
	var out []Namespace
	err := c.do(ctx, jwt, http.MethodGet, c.namespacesPath(), nil, nil, &out)
	return out, err
}

// CreateNamespace creates a namespace; Portainer decides whether the user may.
func (c *Client) CreateNamespace(ctx context.Context, jwt, name string) error {
	return c.do(ctx, jwt, http.MethodPost, c.namespacesPath(), nil, map[string]string{"Name": name}, nil)
}

func (c *Client) namespacesPath() string {
	return "/api/kubernetes/" + strconv.Itoa(c.endpoint) + "/namespaces"
}

func (c *Client) helmPath(name string) string {
	p := "/api/endpoints/" + strconv.Itoa(c.endpoint) + "/kubernetes/helm"
	if name != "" {
		p += "/" + url.PathEscape(name)
	}
	return p
}

// Error is a Portainer API error.
type Error struct {
	Status  int
	Message string
	Details string
}

func (e *Error) Error() string {
	if e.Details != "" && e.Details != e.Message {
		return fmt.Sprintf("portainer: %s (%s)", e.Message, e.Details)
	}
	return "portainer: " + e.Message
}

func (c *Client) do(ctx context.Context, jwt, method, path string, q url.Values, in, out any) error {
	u := *c.base
	u.Path += path
	u.RawQuery = q.Encode()
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if jwt != "" {
		req.Header.Set("Authorization", "Bearer "+jwt)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("portainer: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return fmt.Errorf("portainer: %s %s: %w", method, path, err)
	}
	if resp.StatusCode == http.StatusUnauthorized || (path == "/api/auth" && resp.StatusCode == http.StatusUnprocessableEntity) {
		return ErrUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		e := &Error{Status: resp.StatusCode, Message: resp.Status}
		var body struct{ Message, Details string }
		if json.Unmarshal(data, &body) == nil && body.Message != "" {
			e.Message, e.Details = body.Message, body.Details
		}
		return e
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("portainer: %s %s: %w", method, path, err)
	}
	return nil
}
