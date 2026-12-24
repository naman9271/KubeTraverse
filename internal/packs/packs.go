package packs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/internal/rules/catalog"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	MaxFiles   = 50
	MaxPattern = 256

	reservedPrefix = "KT-"
)

const (
	ScopeObject    = "object"
	ScopeTemplate  = "podTemplate"
	ScopeContainer = "container"
)

type Set struct {
	Packs []contract.PassportPack
	Rules []rules.Rule
}

func Load(ctx context.Context, path string) (*Set, error) {
	files, err := list(path)
	if err != nil {
		return nil, err
	}
	out := &Set{}
	names, ids := map[string]bool{}, map[string]string{}
	for _, file := range files {
		body, err := input.ReadDocument(ctx, file)
		if err != nil {
			return nil, err
		}
		show := evidence.SafeText(filepath.Base(file))
		p, digest, err := Decode(body)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", show, err)
		}
		if names[p.Name] {
			return nil, fmt.Errorf("%s: two rule packs use the name %q", show, p.Name)
		}
		names[p.Name] = true
		for _, r := range p.Rules {
			if other, ok := ids[r.ID]; ok {
				return nil, fmt.Errorf("%s: rule %s is already defined by the pack %q", show, r.ID, other)
			}
			ids[r.ID] = p.Name
		}
		compiled, err := Compile(p)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", show, err)
		}
		out.Packs = append(out.Packs, contract.PassportPack{Name: p.Name, Version: p.Version, Digest: digest})
		out.Rules = append(out.Rules, compiled...)
	}
	sort.Slice(out.Packs, func(i, j int) bool { return out.Packs[i].Name < out.Packs[j].Name })
	return out, nil
}

func (s *Set) All() []rules.Rule {
	out := catalog.All()
	if s != nil {
		out = append(out, s.Rules...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Set) Origin() []contract.PassportPack {
	if s == nil {
		return nil
	}
	return s.Packs
}

func list(path string) ([]string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, errors.New("the rule path cannot be read")
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return nil, errors.New("the rule path is a symbolic link; pass the resolved path instead")
	}
	if !info.IsDir() {
		return []string{path}, nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, errors.New("the rule directory cannot be read")
	}
	var out []string
	for _, e := range entries {
		if !input.ManifestName(e.Name()) || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if !e.Type().IsRegular() {
			return nil, fmt.Errorf("%s is not a regular file", evidence.SafeText(e.Name()))
		}
		out = append(out, filepath.Join(path, e.Name()))
	}
	if len(out) == 0 {
		return nil, errors.New("the rule directory has no YAML or JSON file")
	}
	if len(out) > MaxFiles {
		return nil, fmt.Errorf("the rule directory has more than %d files", MaxFiles)
	}
	return out, nil
}

func Decode(body map[string]any) (*contract.RulePack, string, error) {
	var p contract.RulePack
	if err := profile.DecodeInto(body, contract.KindRulePack, &p); err != nil {
		return nil, "", err
	}
	digest, err := evidence.Digest(&p)
	return &p, digest, err
}

func newer(want, have string) bool {
	a, b := strings.Split(want, "."), strings.Split(have, ".")
	for i := range 3 {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}

func Compile(p *contract.RulePack) ([]rules.Rule, error) {
	if p.MinRuleset != "" && newer(p.MinRuleset, version.Ruleset) {
		return nil, fmt.Errorf("the pack needs ruleset %s or later, and this build has %s", p.MinRuleset, version.Ruleset)
	}
	seen := map[string]bool{}
	out := make([]rules.Rule, 0, len(p.Rules))
	for i := range p.Rules {
		r := p.Rules[i]
		if strings.HasPrefix(r.ID, reservedPrefix) {
			return nil, fmt.Errorf("rule %s uses the prefix %s, which is reserved for built-in rules", r.ID, reservedPrefix)
		}
		if seen[r.ID] {
			return nil, fmt.Errorf("rule %s is defined twice", r.ID)
		}
		seen[r.ID] = true
		c, err := compile(p, r)
		if err != nil {
			return nil, fmt.Errorf("rule %s: %w", r.ID, err)
		}
		out = append(out, c)
	}
	return out, nil
}

type test struct {
	contract.PackedTest
	path     []string
	patterns []*regexp.Regexp
}

type packed struct {
	contract.PackedRule
	when   []test
	assert []test
	path   []string
	origin string
}

func split(path string) []string {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i := range parts {
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(parts[i], "~1", "/"), "~0", "~")
	}
	return parts
}

func compileTests(in []contract.PackedTest) ([]test, error) {
	out := make([]test, 0, len(in))
	for _, t := range in {
		c := test{PackedTest: t, path: split(t.Path)}
		switch t.Operator {
		case "Exists", "NotExists":
			if len(t.Values) > 0 {
				return nil, fmt.Errorf("the operator %s takes no values", t.Operator)
			}
		default:
			if len(t.Values) == 0 {
				return nil, fmt.Errorf("the operator %s needs values", t.Operator)
			}
		}
		if t.Operator == "Matches" || t.Operator == "NotMatches" {
			for _, v := range t.Values {
				if len(v) > MaxPattern {
					return nil, fmt.Errorf("a pattern is longer than %d bytes", MaxPattern)
				}
				re, err := regexp.Compile("^(?:" + v + ")$")
				if err != nil {
					return nil, errors.New("a pattern is not a valid regular expression")
				}
				c.patterns = append(c.patterns, re)
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func compile(p *contract.RulePack, r contract.PackedRule) (rules.Rule, error) {
	if (len(r.Assert) > 0) == (r.Requires != nil) {
		return rules.Rule{}, errors.New("a rule needs exactly one of assert and requires")
	}
	c := &packed{PackedRule: r, origin: "rule pack " + p.Name + " " + p.Version}
	var err error
	if c.when, err = compileTests(r.When); err != nil {
		return rules.Rule{}, err
	}
	if c.assert, err = compileTests(r.Assert); err != nil {
		return rules.Rule{}, err
	}
	what := "Every condition under assert must hold."
	if q := r.Requires; q != nil {
		if (q.Name == "") == (q.Path == "") {
			return rules.Rule{}, errors.New("requires needs exactly one of name and path")
		}
		if q.Path != "" {
			c.path = split(q.Path)
		}
		what = "The target must have the " + q.Capability + " that the rule names."
	}
	fields := []string{}
	for _, t := range append(append([]test{}, c.when...), c.assert...) {
		fields = append(fields, t.Path)
	}
	if len(c.path) > 0 {
		fields = append(fields, r.Requires.Path)
	}
	sort.Strings(fields)
	out := rules.Rule{
		ID: r.ID, Version: r.Version, Title: r.Title, Category: r.Category, Priority: "custom",
		Doc: rules.Doc{
			Problem:     r.Problem,
			AppliesTo:   strings.Join(r.Match.Kinds, ", ") + ", from the " + c.origin,
			Fields:      fields,
			Evidence:    "The supplied manifests and the target profile.",
			Semantics:   what + " Passes when it does, and fails with severity " + string(r.Severity) + " when it does not. Unknown when a value was discarded at read time or the target evidence is missing.",
			Limitations: append([]string{"This rule comes from the " + c.origin + " and is not maintained by the KubeTraverse project."}, r.Limitations...),
			Remediation: r.Remediation,
			References:  r.References,
		},
	}
	out.Evaluate = c.evaluate
	return out, nil
}

func None() []rules.Rule { return []rules.Rule{} }
