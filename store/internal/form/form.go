// Package form builds the install and configure form for a chart and turns a submitted form into
// Helm values. Values start from the release's current user values (or the cluster base values on
// install) and only the fields shown here change, so settings made elsewhere survive an upgrade.
package form

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/v-antonichuk/homelab-apps/store/internal/catalog"
)

// Field kinds, matching the HTML input used.
const (
	Text     = "text"
	Password = "password"
	Number   = "number"
	Checkbox = "checkbox"
	Select   = "select"
	TextArea = "textarea"
)

// Field is one form input. Name is the form key: q.<ENV>, ingress.enabled, ingress.host,
// vol.<name>.size, res.memory, res.cpu, image.tag or env.extra.
type Field struct {
	Name, Label, Help, Kind, Value, Placeholder string
	Options                                     []string
	Required                                    bool
	Error                                       string

	question *catalog.Question
	keep     bool // a password left empty keeps its current value
}

// Section groups fields under a heading; Advanced sections start collapsed.
type Section struct {
	Title    string
	Advanced bool
	Fields   []*Field
}

// Form is the whole form for one chart.
type Form struct {
	Sections []*Section
	current  map[string]any
	owned    map[string]bool // env keys a question owns
}

// Build prepares the form. current holds the values to start from: the release's user values when
// configuring, the cluster base values when installing. configuring lets empty passwords keep their value.
func Build(chart *catalog.Chart, questions []catalog.Question, current map[string]any, configuring bool) *Form {
	f := &Form{current: deepCopy(current), owned: map[string]bool{}}
	byGroup, order := map[string]*Section{}, []string{}
	for i := range questions {
		q := &questions[i]
		f.owned[q.Env] = true
		group := q.Group
		if group == "" {
			group = "App settings"
		}
		if byGroup[group] == nil {
			byGroup[group] = &Section{Title: group}
			order = append(order, group)
		}
		byGroup[group].Fields = append(byGroup[group].Fields, questionField(q, chart.Values, f.current, configuring))
	}
	for _, g := range order {
		f.Sections = append(f.Sections, byGroup[g])
	}

	web := &Section{Title: "Web access"}
	enabled := lookup(f.current, "ingress.enabled", lookup(chart.Values, "ingress.enabled", false))
	web.Fields = append(web.Fields,
		&Field{Name: "ingress.enabled", Label: "Publish at https://<name>.<domain>", Kind: Checkbox,
			Value: boolText(enabled), Help: "Only for apps with their own login."},
		&Field{Name: "ingress.host", Label: "Host name", Kind: Text, Placeholder: "<name>.<domain>",
			Value: text(lookup(f.current, "ingress.host", "")), Help: "Leave empty for the default."})
	f.Sections = append(f.Sections, web)

	if vols := volumeFields(chart.Values, f.current); len(vols) > 0 {
		f.Sections = append(f.Sections, &Section{Title: "Storage", Fields: vols})
	}
	f.Sections = append(f.Sections, &Section{Title: "Resources", Fields: []*Field{
		{Name: "res.memory", Label: "Memory limit", Kind: Text, Placeholder: "e.g. 512Mi",
			Value: text(lookup(f.current, "resources.limits.memory", "")), Help: "Empty: no limit."},
		{Name: "res.cpu", Label: "CPU limit", Kind: Text, Placeholder: "e.g. 500m or 2",
			Value: text(lookup(f.current, "resources.limits.cpu", "")), Help: "Empty: no limit."},
	}})
	f.Sections = append(f.Sections, &Section{Title: "Advanced", Advanced: true, Fields: []*Field{
		{Name: "image.tag", Label: "Image tag", Kind: Text,
			Value: text(lookup(f.current, "image.tag", lookup(chart.Values, "image.tag", ""))),
			Help:  "Image " + text(lookup(chart.Values, "image.repository", "")) + "; pinned by the chart."},
		{Name: "env.extra", Label: "Extra environment", Kind: TextArea, Placeholder: "KEY=value, one per line",
			Value: f.extraEnv(), Help: "Added to the chart's environment; a key here overrides the chart's value."},
	}})
	return f
}

func questionField(q *catalog.Question, chartValues, current map[string]any, configuring bool) *Field {
	fd := &Field{Name: "q." + q.Env, Label: q.Label, Help: q.Description, Required: q.Required, question: q}
	value := envValue(current, q.Env, envValue(chartValues, q.Env, q.Default))
	switch {
	case q.Private:
		fd.Kind, fd.keep = Password, configuring && text(value) != ""
		if fd.keep {
			fd.Required, fd.Placeholder = false, "unchanged"
		}
	case q.Type == "boolean":
		fd.Kind, fd.Value = Checkbox, boolText(value)
	case len(q.Enum) > 0:
		fd.Kind, fd.Value = Select, text(value)
		for _, e := range q.Enum {
			fd.Options = append(fd.Options, text(e))
		}
	case q.Type == "integer":
		fd.Kind, fd.Value = Number, text(value)
	default:
		fd.Kind, fd.Value = Text, text(value)
	}
	return fd
}

// volumeFields offers a size for every PVC volume the chart declares.
func volumeFields(chartValues, current map[string]any) []*Field {
	pers, _ := chartValues["persistence"].(map[string]any)
	names := make([]string, 0, len(pers))
	for name, raw := range pers {
		v, _ := raw.(map[string]any)
		if kind := text(v["type"]); (kind == "" || kind == "pvc") && v["size"] != nil {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var out []*Field
	for _, name := range names {
		path := "persistence." + name
		out = append(out, &Field{Name: "vol." + name + ".size", Label: "Size of " + name, Kind: Text,
			Value: text(lookup(current, path+".size", lookup(chartValues, path+".size", ""))),
			Help:  "Mounted at " + text(lookup(chartValues, path+".mountPath", "")) + ". Volumes can grow, not shrink.",
		})
	}
	return out
}

// extraEnv lists the current user env keys that no question owns, as KEY=value lines.
func (f *Form) extraEnv() string {
	env, _ := f.current["env"].(map[string]any)
	var lines []string
	for k, v := range env {
		if !f.owned[k] {
			lines = append(lines, k+"="+text(v))
		}
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

func text(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprint(t)
	}
}

func boolText(v any) string {
	if b, ok := v.(bool); ok {
		return strconv.FormatBool(b)
	}
	if text(v) == "true" {
		return "true"
	}
	return "false"
}
