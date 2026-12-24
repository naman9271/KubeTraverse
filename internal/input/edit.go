package input

import (
	"errors"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func deepCopy(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, item := range t {
			out[k] = deepCopy(item)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = deepCopy(item)
		}
		return out
	}
	return v
}

func CopyBody(body map[string]any) map[string]any {
	out, _ := deepCopy(body).(map[string]any)
	return out
}

func (b *Bundle) Clone() *Bundle {
	out := &Bundle{EmptyDocuments: b.EmptyDocuments}
	out.Files = append(out.Files, b.Files...)
	out.Skipped = append(out.Skipped, b.Skipped...)
	out.Objects = make([]*Object, len(b.Objects))
	for i, o := range b.Objects {
		c := *o
		out.Objects[i] = &c
	}
	return out
}

func (o *Object) Replace(body map[string]any) error {
	apiVersion, kind := String(body, "apiVersion"), String(body, "kind")
	if !apiVersionPattern.MatchString(apiVersion) || !kindPattern.MatchString(kind) {
		return errors.New("the changed object has no valid apiVersion and kind")
	}
	group, version := splitAPIVersion(apiVersion)
	if kind != o.Key.Kind {
		return errors.New("a change must not alter the kind of an object")
	}
	if name := String(body, "metadata", "name"); name != String(o.Body, "metadata", "name") || String(body, "metadata", "namespace") != String(o.Body, "metadata", "namespace") {
		return errors.New("a change must not alter the name or namespace of an object")
	}
	o.Key.Group, o.Key.Version = group, version
	o.Scope = contract.ScopeUnknown
	o.Body = evidence.Sanitize(group, kind, body)
	o.Raw = nil
	return nil
}
