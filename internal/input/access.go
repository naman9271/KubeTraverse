package input

import "strconv"

func itoa(n int) string { return strconv.Itoa(n) }

func Lookup(root any, path ...string) (any, bool) {
	cur := root
	for _, p := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[p]
		if !ok || cur == nil {
			return nil, false
		}
	}
	return cur, true
}

func String(root any, path ...string) string {
	v, _ := Lookup(root, path...)
	s, _ := v.(string)
	return s
}

func StringOK(root any, path ...string) (string, bool) {
	v, ok := Lookup(root, path...)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func Bool(root any, path ...string) (value, present bool) {
	v, ok := Lookup(root, path...)
	if !ok {
		return false, false
	}
	b, ok := v.(bool)
	return b, ok
}

func Int(root any, path ...string) (int64, bool) {
	v, ok := Lookup(root, path...)
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case int64:
		return n, true
	case float64:
		if n == float64(int64(n)) {
			return int64(n), true
		}
	}
	return 0, false
}

func Map(root any, path ...string) map[string]any {
	v, _ := Lookup(root, path...)
	m, _ := v.(map[string]any)
	return m
}

func List(root any, path ...string) []any {
	v, _ := Lookup(root, path...)
	l, _ := v.([]any)
	return l
}

func Strings(root any, path ...string) []string {
	list := List(root, path...)
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func SameString(v any, want string) bool {
	s, ok := v.(string)
	return ok && s == want
}
