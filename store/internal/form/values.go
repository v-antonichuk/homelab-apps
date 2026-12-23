package form

import "strings"

// lookup reads a dotted path (a.b.c) from nested maps, or returns def.
func lookup(m map[string]any, path string, def any) any {
	cur := any(m)
	for _, part := range strings.Split(path, ".") {
		mm, ok := cur.(map[string]any)
		if !ok {
			return def
		}
		if cur, ok = mm[part]; !ok {
			return def
		}
	}
	if cur == nil {
		return def
	}
	return cur
}

// envValue reads env.<key> (keys are not split on dots).
func envValue(m map[string]any, key string, def any) any {
	env, _ := m["env"].(map[string]any)
	if v, ok := env[key]; ok && v != nil {
		return v
	}
	return def
}

// set writes a dotted path, creating maps on the way (a non-map in the way is replaced).
func set(m map[string]any, path string, v any) {
	parts := strings.Split(path, ".")
	for _, part := range parts[:len(parts)-1] {
		next, ok := m[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[part] = next
		}
		m = next
	}
	m[parts[len(parts)-1]] = v
}

// unset removes a dotted path and any maps it leaves empty.
func unset(m map[string]any, path string) {
	parts := strings.SplitN(path, ".", 2)
	if len(parts) == 1 {
		delete(m, parts[0])
		return
	}
	next, ok := m[parts[0]].(map[string]any)
	if !ok {
		return
	}
	unset(next, parts[1])
	if len(next) == 0 {
		delete(m, parts[0])
	}
}

func env(m map[string]any) map[string]any {
	e, ok := m["env"].(map[string]any)
	if !ok {
		e = map[string]any{}
		m["env"] = e
	}
	return e
}

func deepCopy(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = copyValue(v)
	}
	return out
}

func copyValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return deepCopy(t)
	case []any:
		s := make([]any, len(t))
		for i, x := range t {
			s[i] = copyValue(x)
		}
		return s
	default:
		return v
	}
}
