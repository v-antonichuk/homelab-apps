package catalog

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"

	"go.yaml.in/yaml/v3"
)

const (
	maxPackage   = 2 << 20   // compressed chart package
	maxChartFile = 512 << 10 // values.yaml or values.schema.json
	maxUnpacked  = 32 << 20  // whole decompressed package, against gzip bombs
)

// Chart is what the install form needs from a chart package.
type Chart struct {
	Values map[string]any // parsed values.yaml
	Schema map[string]any // parsed values.schema.json; nil when the chart has none
}

// ParseChart extracts <name>/values.yaml and <name>/values.schema.json from a chart package.
func ParseChart(name string, pkg []byte) (*Chart, error) {
	gz, err := gzip.NewReader(bytes.NewReader(pkg))
	if err != nil {
		return nil, fmt.Errorf("chart %s: %w", name, err)
	}
	defer gz.Close()
	files := map[string][]byte{}
	tr := tar.NewReader(io.LimitReader(gz, maxUnpacked))
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("chart %s: %w", name, err)
		}
		p := path.Clean(h.Name)
		if h.Typeflag != tar.TypeReg || (p != name+"/values.yaml" && p != name+"/values.schema.json") {
			continue
		}
		if h.Size > maxChartFile {
			return nil, fmt.Errorf("chart %s: %s is too large", name, path.Base(p))
		}
		data, err := io.ReadAll(io.LimitReader(tr, maxChartFile+1))
		if err != nil {
			return nil, fmt.Errorf("chart %s: %w", name, err)
		}
		files[path.Base(p)] = data
	}
	raw, ok := files["values.yaml"]
	if !ok {
		return nil, fmt.Errorf("chart %s has no values.yaml", name)
	}
	c := &Chart{Values: map[string]any{}}
	if err := yaml.Unmarshal(raw, &c.Values); err != nil {
		return nil, fmt.Errorf("chart %s values.yaml: %w", name, err)
	}
	if c.Values == nil {
		c.Values = map[string]any{}
	}
	if raw, ok := files["values.schema.json"]; ok {
		if err := json.Unmarshal(raw, &c.Schema); err != nil {
			return nil, fmt.Errorf("chart %s values.schema.json: %w", name, err)
		}
	}
	return c, nil
}
