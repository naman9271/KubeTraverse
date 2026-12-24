package schema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/naman9271/kubetraverse/internal/batch"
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
	contract.KindExternal:     "external-evidence",
	contract.KindChangeSet:    "change-set",
	contract.KindSimulation:   "simulation-report",
	contract.KindGraph:        "dependency-graph",
	contract.KindImpact:       "impact-report",
	contract.KindRulePack:     "rule-pack",
	contract.KindMatrix:       "matrix-report",
	contract.KindRemediation:  "remediation-report",
	contract.KindPassport:     "portability-passport",
	contract.KindVerification: "passport-verification",
	contract.KindPlan:         "migration-plan",
	contract.KindDrift:        "drift-report",
	contract.KindMonitor:      "monitor-state",
	contract.KindSandbox:      "sandbox-report",
	contract.KindScan:         "scan-report",
}

type cached struct {
	once   sync.Once
	schema *jsonschema.Schema
	err    error
}

var (
	mu    sync.Mutex
	cache = map[string]*cached{}
)

func compiled(kind, pointer string) (*jsonschema.Schema, error) {
	name, ok := fileFor[kind]
	if !ok {
		return nil, fmt.Errorf("no schema is registered for kind %q", evidence.SafeText(kind))
	}
	mu.Lock()
	entry := cache[kind+pointer]
	if entry == nil {
		entry = &cached{}
		cache[kind+pointer] = entry
	}
	mu.Unlock()
	entry.once.Do(func() { entry.schema, entry.err = compile(name, pointer) })
	return entry.schema, entry.err
}

func compile(name, pointer string) (*jsonschema.Schema, error) {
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
	s, err := c.Compile(id + pointer)
	if err != nil {
		return nil, fmt.Errorf("compile embedded schema %s: %w", name, err)
	}
	return s, nil
}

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
	found := map[string]bool{}
	r, ok := v.(*contract.Report)
	if !ok || kind != contract.KindReport || len(r.Findings) <= batch.Size {
		if err := check(kind, "", v, 0, found); err != nil {
			return err
		}
		return problems(kind, found)
	}
	outer := *r
	outer.Findings = []contract.Finding{}
	if err := check(kind, "", &outer, 0, found); err != nil {
		return err
	}
	type part struct {
		found map[string]bool
		err   error
	}
	var failed error
	batch.Ordered(len(r.Findings), func(from, to int) part {
		p := part{found: map[string]bool{}}
		p.err = check(kind, "#/properties/findings", r.Findings[from:to], from, p.found)
		return p
	}, func(p part) {
		if failed == nil {
			failed = p.err
		}
		for problem := range p.found {
			found[problem] = true
		}
	})
	if failed != nil {
		return failed
	}
	return problems(kind, found)
}

const maxProblems = 20

func problems(kind string, found map[string]bool) error {
	if len(found) == 0 {
		return nil
	}
	list := make([]string, 0, len(found))
	for p := range found {
		list = append(list, p)
	}
	sort.Strings(list)
	if len(list) > maxProblems {
		list = append(list[:maxProblems], fmt.Sprintf("and %d more", len(list)-maxProblems))
	}
	return &Error{Kind: kind, Problems: list}
}

func check(kind, pointer string, v any, offset int, found map[string]bool) error {
	s, err := compiled(kind, pointer)
	if err != nil {
		return err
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
	collect(invalid, func(at []string) string {
		if pointer == "" {
			return "/" + strings.Join(at, "/")
		}
		if n, err := strconv.Atoi(first(at)); err == nil {
			at = append([]string{"findings", strconv.Itoa(n + offset)}, at[1:]...)
		}
		return "/" + strings.Join(at, "/")
	}, found)
	return nil
}

func first(list []string) string {
	if len(list) == 0 {
		return ""
	}
	return list[0]
}

func collect(e *jsonschema.ValidationError, where func([]string) string, found map[string]bool) {
	if len(e.Causes) == 0 {
		keyword := strings.Join(e.ErrorKind.KeywordPath(), "/")
		if keyword == "" {
			keyword = "schema"
		}
		found[evidence.SafeText(where(e.InstanceLocation))+" fails "+keyword] = true
		return
	}
	for _, c := range e.Causes {
		collect(c, where, found)
	}
}
