package input

import (
	"context"
	"strings"
	"testing"
)

func TestLongFieldPathsAreLimited(t *testing.T) {
	items := strings.TrimSuffix(strings.Repeat("0,", 50000), ",")
	object := func(key string) string {
		return `{"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "a"}, "` + key + `": [` + items + `]}`
	}
	load := func(files ...File) error {
		_, err := Load(context.Background(), Options{Files: files, Limits: DefaultLimits()})
		return err
	}
	for name, c := range map[string]struct {
		files []File
		want  string
	}{
		"an ordinary list":      {[]File{{Path: "a.json", Content: []byte(object("spec"))}}, ""},
		"a long key":            {[]File{{Path: "a.json", Content: []byte(object(strings.Repeat("k", 60000)))}}, "mapping key exceeds"},
		"a long key in YAML":    {[]File{{Path: "a.yaml", Content: []byte("apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a}\n? " + strings.Repeat("k", 60000) + "\n: [1]\n")}}, "mapping key exceeds"},
		"many children":         {[]File{{Path: "a.json", Content: []byte(object(strings.Repeat("k", 4000)))}}, "too long in total"},
		"the sum of many files": {[]File{{Path: "a.json", Content: []byte(object(strings.Repeat("k", 250)))}, {Path: "b.json", Content: []byte(object(strings.Repeat("l", 250)))}, {Path: "c.json", Content: []byte(object(strings.Repeat("m", 250)))}}, "too long in total"},
	} {
		err := load(c.files...)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ParseDocument(context.Background(), "a", []byte(object(strings.Repeat("k", 60000))), "json", DefaultLimits()); err == nil {
		t.Error("a single document has no limit")
	}
}
