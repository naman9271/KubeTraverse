package patch

import (
	"encoding/json"
	"testing"
)

func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestApplyFollowsRFC6902(t *testing.T) {
	for _, c := range []struct{ name, doc, patch, want string }{
		{"A.1 add a member", `{"foo":"bar"}`, `[{"op":"add","path":"/baz","value":"qux"}]`, `{"baz":"qux","foo":"bar"}`},
		{"A.2 add an element", `{"foo":["bar","baz"]}`, `[{"op":"add","path":"/foo/1","value":"qux"}]`, `{"foo":["bar","qux","baz"]}`},
		{"A.3 remove a member", `{"baz":"qux","foo":"bar"}`, `[{"op":"remove","path":"/baz"}]`, `{"foo":"bar"}`},
		{"A.4 remove an element", `{"foo":["bar","qux","baz"]}`, `[{"op":"remove","path":"/foo/1"}]`, `{"foo":["bar","baz"]}`},
		{"A.5 replace", `{"baz":"qux","foo":"bar"}`, `[{"op":"replace","path":"/baz","value":"boo"}]`, `{"baz":"boo","foo":"bar"}`},
		{"A.6 move a value", `{"foo":{"bar":"baz","waldo":"fred"},"qux":{"corge":"grault"}}`, `[{"op":"move","from":"/foo/waldo","path":"/qux/thud"}]`, `{"foo":{"bar":"baz"},"qux":{"corge":"grault","thud":"fred"}}`},
		{"A.7 move an element", `{"foo":["all","grass","cows","eat"]}`, `[{"op":"move","from":"/foo/1","path":"/foo/3"}]`, `{"foo":["all","cows","eat","grass"]}`},
		{"A.8 test", `{"baz":"qux","foo":["a",2,"c"]}`, `[{"op":"test","path":"/baz","value":"qux"},{"op":"test","path":"/foo/1","value":2}]`, `{"baz":"qux","foo":["a",2,"c"]}`},
		{"A.9 failing test", `{"baz":"qux"}`, `[{"op":"test","path":"/baz","value":"bar"}]`, ``},
		{"A.10 nested member", `{"foo":"bar"}`, `[{"op":"add","path":"/child","value":{"grandchild":{}}}]`, `{"child":{"grandchild":{}},"foo":"bar"}`},
		{"A.12 missing parent", `{"foo":"bar"}`, `[{"op":"add","path":"/baz/bat","value":"qux"}]`, ``},
		{"A.14 escapes", `{"/":9,"~1":10}`, `[{"op":"test","path":"/~01","value":10}]`, `{"/":9,"~1":10}`},
		{"A.15 text and number", `{"/":9,"~1":10}`, `[{"op":"test","path":"/~01","value":"10"}]`, ``},
		{"A.16 append", `{"foo":["bar"]}`, `[{"op":"add","path":"/foo/-","value":["abc","def"]}]`, `{"foo":["bar",["abc","def"]]}`},
		{"copy", `{"a":{"b":1}}`, `[{"op":"copy","from":"/a","path":"/c"},{"op":"replace","path":"/c/b","value":2}]`, `{"a":{"b":1},"c":{"b":2}}`},
		{"replace in a list", `{"a":[{"b":1},{"b":2}]}`, `[{"op":"replace","path":"/a/1/b","value":3}]`, `{"a":[{"b":1},{"b":3}]}`},
		{"replace a missing member", `{}`, `[{"op":"replace","path":"/a","value":3}]`, ``},
		{"remove a missing member", `{}`, `[{"op":"remove","path":"/a"}]`, ``},
		{"index out of range", `{"a":[1]}`, `[{"op":"add","path":"/a/2","value":3}]`, ``},
		{"leading zero", `{"a":[1,2]}`, `[{"op":"remove","path":"/a/01"}]`, ``},
		{"move into itself", `{"a":{"b":{}}}`, `[{"op":"move","from":"/a","path":"/a/b/c"}]`, ``},
		{"unknown operation", `{"a":1}`, `[{"op":"merge","path":"/a"}]`, ``},
		{"pointer without a slash", `{"a":1}`, `[{"op":"remove","path":"a"}]`, ``},
		{"invalid escape", `{"a":1}`, `[{"op":"remove","path":"/a~2"}]`, ``},
		{"replace the document by text", `{"a":1}`, `[{"op":"replace","path":"","value":"x"}]`, ``},
	} {
		t.Run(c.name, func(t *testing.T) {
			var ops []Operation
			if err := json.Unmarshal([]byte(c.patch), &ops); err != nil {
				t.Fatal(err)
			}
			doc := decode(t, c.doc)
			got, err := Apply(doc, ops)
			switch {
			case c.want == "" && err == nil:
				t.Fatalf("accepted: %v", got)
			case c.want != "" && err != nil:
				t.Fatal(err)
			case c.want != "" && !equal(got, decode(t, c.want)):
				t.Errorf("want %s, got %v", c.want, got)
			}
			if !equal(doc, decode(t, c.doc)) {
				t.Error("the original document was changed")
			}
		})
	}
}

func TestMergeFollowsRFC7396(t *testing.T) {
	for _, c := range []struct{ doc, change, want string }{
		{`{"a":"b"}`, `{"a":"c"}`, `{"a":"c"}`},
		{`{"a":"b"}`, `{"b":"c"}`, `{"a":"b","b":"c"}`},
		{`{"a":"b","b":"c"}`, `{"a":null}`, `{"b":"c"}`},
		{`{"a":["b"]}`, `{"a":"c"}`, `{"a":"c"}`},
		{`{"a":{"b":"c"}}`, `{"a":{"b":"d","c":null}}`, `{"a":{"b":"d"}}`},
		{`{"e":null}`, `{"a":1}`, `{"e":null,"a":1}`},
		{`{}`, `{"a":{"bb":{"ccc":null}}}`, `{"a":{"bb":{}}}`},
	} {
		doc := decode(t, c.doc)
		got, err := Merge(doc, decode(t, c.change))
		if err != nil || !equal(got, decode(t, c.want)) {
			t.Errorf("%s with %s: want %s, got %v, %v", c.doc, c.change, c.want, got, err)
		}
		if !equal(doc, decode(t, c.doc)) {
			t.Errorf("%s was changed", c.doc)
		}
	}
	deep := map[string]any{}
	at := deep
	for range maxMergeDepth + 2 {
		next := map[string]any{}
		at["x"] = next
		at = next
	}
	if _, err := Merge(map[string]any{}, deep); err == nil {
		t.Error("a very deep merge patch was accepted")
	}
	if _, err := Apply(map[string]any{}, make([]Operation, MaxOperations+1)); err == nil {
		t.Error("a very long patch was accepted")
	}
}

func TestCopiesAreLimited(t *testing.T) {
	doc := map[string]any{"a": map[string]any{"x": string(make([]byte, 1<<20))}}
	operations := []Operation{}
	for range 40 {
		operations = append(operations, Operation{Op: "copy", From: "/a", Path: "/a/b"}, Operation{Op: "move", From: "/a/b", Path: "/c"}, Operation{Op: "copy", From: "/c", Path: "/a/c"})
	}
	if _, err := Apply(doc, operations); err == nil {
		t.Error("a patch that doubles the document again and again was accepted")
	}
}
