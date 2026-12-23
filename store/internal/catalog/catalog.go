package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	maxIndex     = 16 << 20
	maxQuestions = 4 << 20
	maxCharts    = 256 // cached parsed charts; versions are immutable, so entries never go stale
)

// Question is one install-form field the generator took from a TrueNAS questions.yaml (questions.json).
type Question struct {
	Env         string `json:"env"`
	Label       string `json:"label"`
	Type        string `json:"type"` // string, integer or boolean
	Group       string `json:"group"`
	Description string `json:"description"`
	Default     any    `json:"default"`
	Required    bool   `json:"required"`
	Private     bool   `json:"private"`
	Format      string `json:"format"` // uri
	Enum        []any  `json:"enum"`
	Minimum     *int   `json:"minimum"`
	Maximum     *int   `json:"maximum"`
	MinLength   *int   `json:"minLength"`
	MaxLength   *int   `json:"maxLength"`
}

// Catalog caches the repository index and questions for ttl and parsed charts for good.
type Catalog struct {
	repo   *url.URL
	client *http.Client
	ttl    time.Duration
	now    func() time.Time

	mu        sync.Mutex
	apps      []App
	byName    map[string]App
	questions map[string][]Question
	loaded    time.Time
	lastErr   error
	charts    map[string]*Chart
}

// New reads the repository at repoURL (https, the directory holding index.yaml).
func New(repoURL string, client *http.Client, ttl time.Duration) (*Catalog, error) {
	u, err := url.Parse(strings.TrimSuffix(repoURL, "/") + "/")
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("repository URL %q must be https", repoURL)
	}
	// Follow redirects only within the repository host.
	cl := *client
	cl.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != u.Scheme || req.URL.Host != u.Host || len(via) >= 5 {
			return fmt.Errorf("redirect to %s refused", req.URL.Redacted())
		}
		return nil
	}
	return &Catalog{repo: u, client: &cl, ttl: ttl, now: time.Now, charts: map[string]*Chart{}}, nil
}

// RepoURL is the repository URL without a trailing slash, as Portainer stores it on releases.
func (c *Catalog) RepoURL() string { return strings.TrimSuffix(c.repo.String(), "/") }

// Apps returns every app, refreshing the index when it is older than ttl. A failed refresh keeps the
// previous apps and returns them together with the error.
func (c *Catalog) Apps(ctx context.Context) ([]App, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.apps != nil && c.now().Sub(c.loaded) < c.ttl {
		return c.apps, c.lastErr
	}
	apps, questions, err := c.fetch(ctx)
	c.loaded, c.lastErr = c.now(), err
	if apps != nil { // a missing questions.json still refreshes the apps
		c.apps, c.questions = apps, questions
		c.byName = make(map[string]App, len(apps))
		for _, a := range apps {
			c.byName[a.Name] = a
		}
	}
	return c.apps, err
}

// App returns one app by chart name.
func (c *Catalog) App(ctx context.Context, name string) (App, bool, error) {
	_, err := c.Apps(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	a, ok := c.byName[name]
	return a, ok, err
}

// Questions returns the install-form questions for a chart, if any.
func (c *Catalog) Questions(name string) []Question {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.questions[name]
}

// Chart downloads and parses an app's chart package (cached by name and version).
func (c *Catalog) Chart(ctx context.Context, a App) (*Chart, error) {
	key := a.Name + "@" + a.Version
	c.mu.Lock()
	cached := c.charts[key]
	c.mu.Unlock()
	if cached != nil {
		return cached, nil
	}
	pkg, err := c.get(ctx, a.URL, maxPackage)
	if err != nil {
		return nil, err
	}
	chart, err := ParseChart(a.Name, pkg)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if len(c.charts) >= maxCharts {
		clear(c.charts)
	}
	c.charts[key] = chart
	c.mu.Unlock()
	return chart, nil
}

func (c *Catalog) fetch(ctx context.Context) ([]App, map[string][]Question, error) {
	raw, err := c.get(ctx, c.repo.JoinPath("index.yaml").String(), maxIndex)
	if err != nil {
		return nil, nil, err
	}
	apps, err := parseIndex(raw, c.repo)
	if err != nil {
		return nil, nil, err
	}
	questions := map[string][]Question{}
	raw, err = c.get(ctx, c.repo.JoinPath("questions.json").String(), maxQuestions)
	if err != nil {
		return apps, questions, fmt.Errorf("install-form questions unavailable: %w", err)
	}
	var doc struct {
		Apps map[string][]Question `json:"apps"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return apps, questions, fmt.Errorf("questions.json: %w", err)
	}
	return apps, doc.Apps, nil
}

var errTooLarge = errors.New("response is too large")

func (c *Catalog) get(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", rawURL, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", rawURL, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("GET %s: %w", rawURL, errTooLarge)
	}
	return data, nil
}
