package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"sync"
)

const (
	maxIcon      = 512 << 10
	maxIconCache = 512
)

var iconTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/webp": true, "image/svg+xml": true, "image/gif": true}

type iconImage struct {
	contentType string
	data        []byte
}

type iconCache struct {
	mu    sync.Mutex
	byURL map[string]iconImage
}

func newIconCache() *iconCache { return &iconCache{byURL: map[string]iconImage{}} }

// get returns a cached icon or downloads it (images only, at most maxIcon bytes).
func (c *iconCache) get(ctx context.Context, client *http.Client, rawURL string) (iconImage, error) {
	c.mu.Lock()
	img, ok := c.byURL[rawURL]
	c.mu.Unlock()
	if ok {
		return img, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return iconImage{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return iconImage{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return iconImage{}, fmt.Errorf("GET %s: %s", rawURL, resp.Status)
	}
	ct, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || !iconTypes[ct] {
		return iconImage{}, fmt.Errorf("GET %s: not an image (%q)", rawURL, resp.Header.Get("Content-Type"))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxIcon+1))
	if err != nil {
		return iconImage{}, err
	}
	if len(data) > maxIcon {
		return iconImage{}, errors.New("icon is too large")
	}
	img = iconImage{contentType: ct, data: data}
	c.mu.Lock()
	if len(c.byURL) >= maxIconCache {
		clear(c.byURL)
	}
	c.byURL[rawURL] = img
	c.mu.Unlock()
	return img, nil
}
