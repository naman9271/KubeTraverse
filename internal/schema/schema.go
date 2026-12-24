package schema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
	"github.com/naman9271/kubetraverse/schemas"
)

var fileFor = map[string]string{
	contract.KindProfile:      "capability-profile",
	contract.KindReport:       "assessment-report",
	contract.KindValidation:   "validation-report",
	contract.KindComparison:   "comparison-report",
	contract.KindDeclarations: "declarations",
	contract.KindConfig:       "config",
}

var compiled = sync.OnceValues(func() (map[string]*jsonschema.Schema, error) {
	out := map[string]*jsonschema.Schema{}
	for kind, name := range fileFor {
		raw, err := schemas.Files.ReadFile(schemas.Directory + "/" + name + ".schema.json")
		if err != nil {
			return nil, fmt.Errorf("read embedded schema %s: %w", name, err)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("parse embedded schema %s: %w", name, err)
		}
		c := jsonschema.NewCompiler()
		c.DefaultDraft(jsonschema.Draft2020)
		c.UseLoader(noLoader{})
		id := "urn:kubetraverse:schema:" + name + ":0.1.0"
		if err := c.AddResource(id, doc); err != nil {
			return nil, fmt.Errorf("register embedded schema %s: %w", name, err)
		}
		if out[kind], err = c.Compile(id); err != nil {
			return nil, fmt.Errorf("compile embedded schema %s: %w", name, err)
		}
	}
	return out, nil
})

type noLoader struct{}

func (noLoader) Load(string) (any, error) {
	return nil, errors.New("remote schema references are disabled")
}

type Error struct {
	Kind     string
	Problems []string
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s does not match its schema: %s", e.Kind, strings.Join(e.Problems, "; "))
}

func Validate(kind string, v any) error {
	all, err := compiled()
	if err != nil {
		return err
	}
	s, ok := all[kind]
	if !ok {
		return fmt.Errorf("no schema is registered for kind %q", evidence.SafeText(kind))
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode %s for validation: %w", kind, err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("decode %s for validation: %w", kind, err)
	}
	err = s.Validate(doc)
	if err == nil {
		return nil
	}
	var invalid *jsonschema.ValidationError
	if !errors.As(err, &invalid) {
		return fmt.Errorf("validate %s: %w", kind, err)
	}
	found := map[string]bool{}
	collect(invalid, found)
	problems := make([]string, 0, len(found))
	for p := range found {
		problems = append(problems, p)
	}
	sort.Strings(problems)
	if len(problems) > 20 {
		problems = append(problems[:20], fmt.Sprintf("and %d more", len(problems)-20))
	}
	return &Error{Kind: kind, Problems: problems}
}

func collect(e *jsonschema.ValidationError, found map[string]bool) {
	if len(e.Causes) == 0 {
		keyword := strings.Join(e.ErrorKind.KeywordPath(), "/")
		if keyword == "" {
			keyword = "schema"
		}
		location := "/" + strings.Join(e.InstanceLocation, "/")
		found[evidence.SafeText(location)+" fails "+keyword] = true
		return
	}
	for _, c := range e.Causes {
		collect(c, found)
	}
}
