package patch

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

const (
	MaxOperations = 1000
	maxWeight     = 64 << 20
	nodeWeight    = 64
)

var errTooLarge = errors.New("the patch makes the document too large")

func weight(v any, left int) int {
	left -= nodeWeight
	switch t := v.(type) {
	case string:
		left -= len(t)
	case map[string]any:
		for k, item := range t {
			if left < 0 {
				return left
			}
			left = weight(item, left-len(k))
		}
	case []any:
		for _, item := range t {
			if left < 0 {
				return left
			}
			left = weight(item, left)
		}
	}
	return left
}

type Operation struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	From  string `json:"from,omitempty"`
	Value any    `json:"value,omitempty"`
}

func Pointer(p string) ([]string, error) {
	if p == "" {
		return nil, nil
	}
	if !strings.HasPrefix(p, "/") {
		return nil, errors.New("a JSON pointer must start with /")
	}
	parts := strings.Split(p[1:], "/")
	for i, s := range parts {
		for j := 0; j < len(s); j++ {
			if s[j] == '~' && (j+1 == len(s) || s[j+1] != '0' && s[j+1] != '1') {
				return nil, errors.New("a JSON pointer contains an invalid escape")
			}
		}
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
	}
	return parts, nil
}

func position(s string, length int, appending bool) (int, error) {
	if appending && s == "-" {
		return length, nil
	}
	if s == "" || len(s) > 1 && s[0] == '0' {
		return 0, errors.New("invalid list index")
	}
	n, err := strconv.ParseUint(s, 10, 31)
	limit := length
	if !appending {
		limit--
	}
	if err != nil || int(n) > limit {
		return 0, errors.New("the list has no such index")
	}
	return int(n), nil
}

func get(root any, path []string) (any, error) {
	for _, p := range path {
		switch t := root.(type) {
		case map[string]any:
			v, ok := t[p]
			if !ok {
				return nil, errors.New("the path does not exist")
			}
			root = v
		case []any:
			i, err := position(p, len(t), false)
			if err != nil {
				return nil, err
			}
			root = t[i]
		default:
			return nil, errors.New("the path does not exist")
		}
	}
	return root, nil
}

func edit(root any, path []string, change func(parent any, key string) (any, error)) (any, error) {
	if len(path) == 1 {
		return change(root, path[0])
	}
	child, err := get(root, path[:1])
	if err != nil {
		return nil, err
	}
	if child, err = edit(child, path[1:], change); err != nil {
		return nil, err
	}
	switch t := root.(type) {
	case map[string]any:
		t[path[0]] = child
	case []any:
		i, err := position(path[0], len(t), false)
		if err != nil {
			return nil, err
		}
		t[i] = child
	}
	return root, nil
}

func add(root any, path []string, value any) (any, error) {
	if len(path) == 0 {
		return value, nil
	}
	return edit(root, path, func(parent any, key string) (any, error) {
		switch t := parent.(type) {
		case map[string]any:
			t[key] = value
			return t, nil
		case []any:
			i, err := position(key, len(t), true)
			if err != nil {
				return nil, err
			}
			out := make([]any, 0, len(t)+1)
			return append(append(append(out, t[:i]...), value), t[i:]...), nil
		}
		return nil, errors.New("the parent is not a mapping or list")
	})
}

func remove(root any, path []string) (any, error) {
	if len(path) == 0 {
		return nil, errors.New("the whole document cannot be removed")
	}
	return edit(root, path, func(parent any, key string) (any, error) {
		switch t := parent.(type) {
		case map[string]any:
			if _, ok := t[key]; !ok {
				return nil, errors.New("the path does not exist")
			}
			delete(t, key)
			return t, nil
		case []any:
			i, err := position(key, len(t), false)
			if err != nil {
				return nil, err
			}
			return append(append(make([]any, 0, len(t)), t[:i]...), t[i+1:]...), nil
		}
		return nil, errors.New("the path does not exist")
	})
}

func clone(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, item := range t {
			out[k] = clone(item)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = clone(item)
		}
		return out
	}
	return v
}

func equal(a, b any) bool {
	x, okX := number(a)
	y, okY := number(b)
	if okX && okY {
		return x == y
	}
	if m, ok := a.(map[string]any); ok {
		n, ok := b.(map[string]any)
		if !ok || len(m) != len(n) {
			return false
		}
		for k, v := range m {
			w, ok := n[k]
			if !ok || !equal(v, w) {
				return false
			}
		}
		return true
	}
	if l, ok := a.([]any); ok {
		m, ok := b.([]any)
		if !ok || len(l) != len(m) {
			return false
		}
		for i := range l {
			if !equal(l[i], m[i]) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a, b)
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case int64:
		return float64(n), true
	case int:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

func Apply(doc map[string]any, operations []Operation) (map[string]any, error) {
	if len(operations) > MaxOperations {
		return nil, fmt.Errorf("a patch may contain at most %d operations", MaxOperations)
	}
	root := clone(doc)
	left := maxWeight
	for i, op := range operations {
		if op.Op == "copy" {
			if from, err := Pointer(op.From); err == nil {
				if v, err := get(root, from); err == nil {
					left = weight(v, left)
				}
			}
		} else {
			left = weight(op.Value, left)
		}
		if left < 0 {
			return nil, fmt.Errorf("operation %d: %w", i, errTooLarge)
		}
		out, err := one(root, op)
		if err != nil {
			return nil, fmt.Errorf("operation %d: %w", i, err)
		}
		root = out
	}
	result, ok := root.(map[string]any)
	if !ok {
		return nil, errors.New("the patched document is not a mapping")
	}
	return result, nil
}

func one(root any, op Operation) (any, error) {
	path, err := Pointer(op.Path)
	if err != nil {
		return nil, err
	}
	switch op.Op {
	case "add":
		return add(root, path, clone(op.Value))
	case "remove":
		return remove(root, path)
	case "replace":
		if _, err := get(root, path); err != nil {
			return nil, err
		}
		if len(path) == 0 {
			return clone(op.Value), nil
		}
		if root, err = remove(root, path); err != nil {
			return nil, err
		}
		return add(root, path, clone(op.Value))
	case "test":
		v, err := get(root, path)
		if err != nil {
			return nil, err
		}
		if !equal(v, op.Value) {
			return nil, errors.New("the tested value is different")
		}
		return root, nil
	case "move", "copy":
		from, err := Pointer(op.From)
		if err != nil {
			return nil, err
		}
		v, err := get(root, from)
		if err != nil {
			return nil, err
		}
		v = clone(v)
		if op.Op == "move" {
			if len(path) > len(from) && reflect.DeepEqual(path[:len(from)], from) {
				return nil, errors.New("a value cannot be moved into itself")
			}
			if root, err = remove(root, from); err != nil {
				return nil, err
			}
		}
		return add(root, path, v)
	}
	return nil, errors.New("the operation must be add, remove, replace, move, copy or test")
}

const maxMergeDepth = 64

func Merge(doc, change map[string]any) (map[string]any, error) {
	out, _ := clone(doc).(map[string]any)
	return merge(out, change, 0)
}

func merge(doc, change map[string]any, depth int) (map[string]any, error) {
	if depth > maxMergeDepth {
		return nil, errors.New("the merge patch is nested too deeply")
	}
	if doc == nil {
		doc = map[string]any{}
	}
	for k, v := range change {
		if v == nil {
			delete(doc, k)
			continue
		}
		if m, ok := v.(map[string]any); ok {
			child, _ := doc[k].(map[string]any)
			next, err := merge(child, m, depth+1)
			if err != nil {
				return nil, err
			}
			doc[k] = next
			continue
		}
		doc[k] = clone(v)
	}
	return doc, nil
}
