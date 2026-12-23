package form

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxValueLen = 4096
	maxTextArea = 16 << 10
	maxExtraEnv = 64
)

var (
	hostRE   = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	sizeRE   = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?(Mi|Gi|Ti)$`)
	memoryRE = regexp.MustCompile(`^[0-9]+(Mi|Gi)$`)
	cpuRE    = regexp.MustCompile(`^([0-9]+m|[0-9]+(\.[0-9]+)?)$`)
	envKeyRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
)

// Apply reads a submitted form into the fields (for redisplay) and returns the resulting values.
// ok is false when any field has an Error; the values are then not to be used.
func (f *Form) Apply(post url.Values) (map[string]any, bool) {
	out := deepCopy(f.current)
	ok := true
	for _, s := range f.Sections {
		for _, fd := range s.Fields {
			raw := strings.TrimSpace(post.Get(fd.Name))
			if fd.Kind == Checkbox {
				raw = strconv.FormatBool(raw != "")
			}
			if fd.Kind != Password {
				fd.Value = raw
			}
			fd.Error = ""
			limit := maxValueLen
			if fd.Kind == TextArea {
				limit = maxTextArea
			}
			if utf8.RuneCountInString(raw) > limit {
				fd.Error = "Too long."
			} else {
				f.applyField(fd, raw, out)
			}
			ok = ok && fd.Error == ""
		}
	}
	return out, ok
}

func (f *Form) applyField(fd *Field, raw string, out map[string]any) {
	switch {
	case fd.question != nil:
		f.applyQuestion(fd, raw, out)
	case fd.Name == "ingress.enabled":
		set(out, "ingress.enabled", raw == "true")
	case fd.Name == "ingress.host":
		setOrUnset(fd, out, "ingress.host", raw, hostRE, "Use a lowercase host name such as app.example.com.")
	case strings.HasPrefix(fd.Name, "vol."):
		name := strings.TrimSuffix(strings.TrimPrefix(fd.Name, "vol."), ".size")
		if !sizeRE.MatchString(raw) {
			fd.Error = "Use a size such as 5Gi or 500Mi."
			return
		}
		set(out, "persistence."+name+".size", raw)
	case fd.Name == "res.memory":
		setOrUnset(fd, out, "resources.limits.memory", raw, memoryRE, "Use a size such as 512Mi or 2Gi.")
	case fd.Name == "res.cpu":
		setOrUnset(fd, out, "resources.limits.cpu", raw, cpuRE, "Use cores (2, 0.5) or millicores (500m).")
	case fd.Name == "image.tag":
		if raw == "" || strings.ContainsAny(raw, " \t/") {
			fd.Error = "Enter an image tag."
			return
		}
		set(out, "image.tag", raw)
	case fd.Name == "env.extra":
		f.applyExtraEnv(fd, raw, out)
	}
}

func (f *Form) applyQuestion(fd *Field, raw string, out map[string]any) {
	q := fd.question
	if raw == "" {
		switch {
		case fd.keep:
		case fd.Required:
			fd.Error = "Required."
		default:
			delete(env(out), q.Env)
		}
		return
	}
	switch {
	case q.Type == "integer":
		n, err := strconv.Atoi(raw)
		if err != nil || (q.Minimum != nil && n < *q.Minimum) || (q.Maximum != nil && n > *q.Maximum) {
			fd.Error = "Enter a whole number" + rangeText(q.Minimum, q.Maximum) + "."
			return
		}
	case len(fd.Options) > 0 && !slices.Contains(fd.Options, raw):
		fd.Error = "Choose one of the options."
		return
	case q.MinLength != nil && utf8.RuneCountInString(raw) < *q.MinLength:
		fd.Error = "At least " + strconv.Itoa(*q.MinLength) + " characters."
		return
	case q.MaxLength != nil && utf8.RuneCountInString(raw) > *q.MaxLength:
		fd.Error = "At most " + strconv.Itoa(*q.MaxLength) + " characters."
		return
	case q.Format == "uri":
		if u, err := url.Parse(raw); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			fd.Error = "Enter an http:// or https:// address."
			return
		}
	}
	env(out)[q.Env] = raw // the chart's env is a string map
}

func (f *Form) applyExtraEnv(fd *Field, raw string, out map[string]any) {
	e := env(out)
	extra := map[string]string{}
	for i, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, found := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		switch {
		case !found || !envKeyRE.MatchString(k):
			fd.Error = "Line " + strconv.Itoa(i+1) + ": use KEY=value with a name of letters, digits and _."
			return
		case f.owned[k]:
			fd.Error = k + " is set by a field above."
			return
		}
		extra[k] = strings.TrimSpace(v)
	}
	if len(extra) > maxExtraEnv {
		fd.Error = "At most " + strconv.Itoa(maxExtraEnv) + " variables."
		return
	}
	for k := range e {
		if !f.owned[k] {
			delete(e, k)
		}
	}
	for k, v := range extra {
		e[k] = v
	}
	if len(e) == 0 {
		delete(out, "env")
	}
}

func setOrUnset(fd *Field, out map[string]any, path, raw string, re *regexp.Regexp, msg string) {
	if raw == "" {
		unset(out, path)
		return
	}
	if !re.MatchString(raw) {
		fd.Error = msg
		return
	}
	set(out, path, raw)
}

func rangeText(lo, hi *int) string {
	switch {
	case lo != nil && hi != nil:
		return " from " + strconv.Itoa(*lo) + " to " + strconv.Itoa(*hi)
	case lo != nil:
		return " of at least " + strconv.Itoa(*lo)
	case hi != nil:
		return " of at most " + strconv.Itoa(*hi)
	}
	return ""
}
