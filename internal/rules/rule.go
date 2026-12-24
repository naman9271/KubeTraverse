package rules

import (
	"fmt"

	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type Doc struct {
	Problem     string
	AppliesTo   string
	Fields      []string
	Evidence    string
	Semantics   string
	Limitations []string
	Remediation string
	References  []string
}

type Rule struct {
	ID          string
	Version     string
	Title       string
	Category    string
	Priority    string
	NeedsSource bool
	NeedsDryRun bool
	NeedsTests  bool
	Doc         Doc
	Evaluate    func(*Context) []Result
}

type Context struct {
	Graph      *graph.Graph
	Target     *facts.Target
	Source     *facts.Target
	Validation *contract.ValidationReport
	External   []*contract.ExternalEvidence
	Mappings   map[string]Mapping
	Stopped    func() bool
}

type Mapping struct {
	To     string
	Reason string
}

type Result struct {
	Outcome     contract.Outcome
	Severity    contract.Severity
	Confidence  contract.Confidence
	Object      *input.Object
	Resource    contract.ResourceKey
	Field       string
	Evidence    []string
	Missing     []string
	Paths       [][]string
	Conditions  []string
	Requirement string
	Message     string
	Remediation string
	Limitations []string
}

func (r Result) With(a facts.Answer) Result {
	r.Evidence = append(r.Evidence, a.Evidence...)
	r.Missing = append(r.Missing, a.Missing...)
	r.Limitations = append(r.Limitations, a.Limitations...)
	return r
}

func (r Result) Limit(items ...string) Result {
	r.Limitations = append(r.Limitations, items...)
	return r
}

func Missing(a facts.Answer) string {
	if a.Status == contract.StatusDeclared {
		return "is declared unavailable on the target"
	}
	return "is not present in the complete target inventory"
}

func Pass(o *input.Object, field, format string, args ...any) Result {
	return Result{Outcome: contract.OutcomePass, Severity: contract.SeverityInformation, Object: o, Field: field, Message: fmt.Sprintf(format, args...)}
}

func Fail(severity contract.Severity, o *input.Object, field, format string, args ...any) Result {
	return Result{Outcome: contract.OutcomeFail, Severity: severity, Object: o, Field: field, Message: fmt.Sprintf(format, args...)}
}

func Unknown(severity contract.Severity, o *input.Object, field, format string, args ...any) Result {
	return Result{Outcome: contract.OutcomeUnknown, Severity: severity, Object: o, Field: field, Message: fmt.Sprintf(format, args...)}
}

const (
	SourceEvidencePrefix   = "source:"
	ExternalEvidencePrefix = "external:"
)

const PlannedEvidence = "observation on the target: planned in the supplied manifests only"

func Planned(o *input.Object, field, format string, args ...any) Result {
	r := Unknown(contract.SeverityInformation, o, field, format, args...)
	r.Missing = []string{PlannedEvidence}
	return r
}

const (
	Blocker     = contract.SeverityBlocker
	Warning     = contract.SeverityWarning
	Information = contract.SeverityInformation
)

func SentenceCase(s string) string {
	if s == "" {
		return s
	}
	if s[0] >= 'a' && s[0] <= 'z' {
		return string(s[0]-32) + s[1:]
	}
	return s
}

func Requirement(kind, name string) string { return kind + "/" + name }
