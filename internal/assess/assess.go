package assess

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/naman9271/kubetraverse/internal/config"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/internal/rules/admission"
	"github.com/naman9271/kubetraverse/internal/rules/catalog"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const TimeLayout = "2006-01-02T15:04:05Z"

const (
	FailOnBlocker = "blocker"
	FailOnWarning = "warning"
	FailOnNever   = "never"

	UnknownReport = "report"
	UnknownFail   = "fail"

	ModeStandard = "standard"
	ModeStrict   = "strict"
)

type Options struct {
	Bundle        *input.Bundle
	Targets       []*profile.Loaded
	Source        *profile.Loaded
	Validation    *contract.ValidationReport
	External      []*contract.ExternalEvidence
	Baseline      *contract.Report
	Namespace     string
	Mappings      []config.Mapping
	Exclusions    []config.Exclusion
	Suppressions  []config.Suppression
	Mode          string
	FailOn        string
	UnknownPolicy string
	MaxAge        time.Duration
	Now           time.Time
	IncludeGraph  bool
	Rules         []rules.Rule
	Packs         []contract.PassportPack
}

type InternalError struct{ Reason string }

func (e *InternalError) Error() string { return "internal invariant failed: " + e.Reason }

type InputError struct{ Reason string }

func (e *InputError) Error() string { return e.Reason }

type engine struct {
	opts     Options
	graph    *graph.Graph
	excluded map[*input.Object]bool
	report   *contract.Report
	ids      map[string]bool
	causes   map[string]*contract.RootCause
	paths    map[string]map[string]bool
	sources  map[string]contract.EvidenceSource
	matched  []int
}

func Run(ctx context.Context, opts Options) (*contract.Report, error) {
	if err := check(&opts); err != nil {
		return nil, err
	}
	resolvers := make([]input.ScopeResolver, 0, len(opts.Targets)+1)
	targets := make([]*facts.Target, 0, len(opts.Targets))
	for _, l := range opts.Targets {
		t := facts.New(l.Profile, opts.Now, opts.MaxAge)
		targets = append(targets, t)
		resolvers = append(resolvers, t.Resolver())
	}
	var source *facts.Target
	if opts.Source != nil {
		source = facts.New(opts.Source.Profile, opts.Now, opts.MaxAge)
		resolvers = append(resolvers, source.Resolver())
	}
	if err := opts.Bundle.Normalize(opts.Namespace, resolvers...); err != nil {
		return nil, err
	}
	digest, err := opts.Bundle.Digest()
	if err != nil {
		return nil, &InternalError{Reason: "input digest could not be computed"}
	}
	e := &engine{
		opts:     opts,
		graph:    graph.Build(opts.Bundle),
		excluded: map[*input.Object]bool{},
		ids:      map[string]bool{},
		causes:   map[string]*contract.RootCause{},
		paths:    map[string]map[string]bool{},
		matched:  make([]int, len(opts.Suppressions)),
		report: &contract.Report{
			SchemaVersion: contract.SchemaVersion,
			Kind:          contract.KindReport,
			Tool:          version.Tool(),
			AssessedAt:    opts.Now.UTC().Format(TimeLayout),
			Findings:      []contract.Finding{},
			RootCauses:    []contract.RootCause{},
		},
	}
	e.input(digest)
	e.exclude()
	mappings := make(map[string]rules.Mapping, len(opts.Mappings))
	for _, m := range opts.Mappings {
		mappings[m.From] = rules.Mapping{To: m.To, Reason: m.Reason}
	}
	parts := make([]*engine, len(targets))
	failures := make([]error, len(targets))
	slots := make(chan struct{}, min(maxParallel, runtime.GOMAXPROCS(0)))
	var wait sync.WaitGroup
	for i, t := range targets {
		rc := &rules.Context{Graph: e.graph, Target: t, Source: source, Mappings: mappings, External: opts.External, Stopped: func() bool { return ctx.Err() != nil }}
		if opts.Validation != nil && opts.Validation.ProfileID == t.ID() {
			rc.Validation = opts.Validation
		}
		parts[i] = e.part()
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			failures[i] = parts[i].target(ctx, opts.Targets[i], t, rc)
		})
	}
	wait.Wait()
	for _, err := range failures {
		if err != nil {
			return nil, err
		}
	}
	for _, p := range parts {
		e.merge(p)
	}
	return e.finish()
}

const maxParallel = 8

func (e *engine) part() *engine {
	return &engine{
		opts: e.opts, graph: e.graph, excluded: e.excluded, report: &contract.Report{},
		ids: map[string]bool{}, causes: map[string]*contract.RootCause{}, paths: map[string]map[string]bool{}, matched: make([]int, len(e.opts.Suppressions)),
	}
}

func (e *engine) merge(p *engine) {
	r := e.report
	if len(r.Findings) == 0 {
		r.Findings = p.report.Findings
	} else {
		r.Findings = append(r.Findings, p.report.Findings...)
	}
	r.Rules = append(r.Rules, p.report.Rules...)
	r.Targets = append(r.Targets, p.report.Targets...)
	for _, record := range p.report.Evidence {
		if !strings.HasPrefix(record.ID, rules.SourceEvidencePrefix) || !e.recorded(record.ID) {
			r.Evidence = append(r.Evidence, record)
		}
	}
	for id, c := range p.causes {
		e.causes[id], e.paths[id] = c, p.paths[id]
	}
	for i, n := range p.matched {
		e.matched[i] += n
	}
}

func check(opts *Options) error {
	if opts.Bundle == nil || len(opts.Targets) == 0 {
		return &InputError{Reason: "an input bundle and at least one target profile are required"}
	}
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	if opts.Mode == "" {
		opts.Mode = ModeStandard
	}
	if opts.Mode != ModeStandard && opts.Mode != ModeStrict {
		return &InputError{Reason: "the mode must be standard or strict"}
	}
	if opts.Mode == ModeStrict {
		if opts.FailOn == "" {
			opts.FailOn = FailOnWarning
		}
		if opts.UnknownPolicy == "" {
			opts.UnknownPolicy = UnknownFail
		}
		if opts.FailOn == FailOnNever || opts.UnknownPolicy != UnknownFail {
			return &InputError{Reason: "strict mode fails on confirmed blockers and on unknown results; it cannot be combined with a policy that ignores them"}
		}
	}
	if opts.FailOn == "" {
		opts.FailOn = FailOnBlocker
	}
	if opts.UnknownPolicy == "" {
		opts.UnknownPolicy = UnknownReport
	}
	if opts.FailOn != FailOnBlocker && opts.FailOn != FailOnWarning && opts.FailOn != FailOnNever {
		return &InputError{Reason: "the failure threshold must be blocker, warning or never"}
	}
	if opts.UnknownPolicy != UnknownReport && opts.UnknownPolicy != UnknownFail {
		return &InputError{Reason: "the unknown policy must be report or fail"}
	}
	if opts.Rules == nil {
		opts.Rules = catalog.All()
	}
	seen := map[string]bool{}
	for _, t := range opts.Targets {
		if seen[t.Profile.ProfileID] {
			return &InputError{Reason: fmt.Sprintf("two target profiles use the ID %q; give each target its own profile ID", t.Profile.ProfileID)}
		}
		seen[t.Profile.ProfileID] = true
	}
	external := map[string]bool{}
	for _, x := range opts.External {
		if external[x.ID] {
			return &InputError{Reason: fmt.Sprintf("two external evidence files use the ID %q", x.ID)}
		}
		external[x.ID] = true
		if x.Scope.ProfileID != "" && !seen[x.Scope.ProfileID] {
			return &InputError{Reason: fmt.Sprintf("the external evidence %q belongs to profile %q, which is not one of the targets", x.ID, x.Scope.ProfileID)}
		}
	}
	if opts.Validation != nil && !seen[opts.Validation.ProfileID] {
		return &InputError{Reason: fmt.Sprintf("the validation report belongs to profile %q, which is not one of the targets", opts.Validation.ProfileID)}
	}
	return nil
}

func (e *engine) input(digest string) {
	b := e.opts.Bundle
	inventory := make([]contract.InventoryItem, 0, len(e.graph.Objects))
	unplaced := 0
	for _, o := range e.graph.Objects {
		inventory = append(inventory, contract.InventoryItem{Resource: safeKey(o.Key), Scope: o.Scope, Origin: o.Origin})
		if o.Scope == contract.ScopeNamespaced && o.Key.Namespace == "" {
			unplaced++
		}
	}
	e.report.Input = contract.InputSummary{
		Digest:           digest,
		DefaultNamespace: e.opts.Namespace,
		Objects:          len(b.Objects),
		EmptyDocuments:   b.EmptyDocuments,
		Files:            append([]contract.InputFile{}, b.Files...),
		Inventory:        inventory,
	}
	e.report.Skipped = append(e.report.Skipped, b.Skipped...)
	e.report.Limitations = []string{
		"Results describe the supplied manifests and evidence only. They do not certify that a workload will run.",
		"Unknown results are gaps in evidence and must not be read as success.",
		"Images were not pulled. A registry is mentioned only when it is private, declared or covered by an imported check.",
		"The input digest covers sanitised content. Changes to Secret data, literal environment values, commands and arguments do not alter it.",
	}
	if e.graph.SelectorsTruncated && e.opts.IncludeGraph {
		e.report.Limitations = append(e.report.Limitations, fmt.Sprintf("The dependency list contains the first %d Service selector matches only.", graph.MaxSelectorEdges))
	}
	if unplaced > 0 {
		e.report.Limitations = append(e.report.Limitations, fmt.Sprintf("%d namespaced objects state no namespace and no default was supplied, so namespace facts were not applied to them.", unplaced))
	}
}

func (e *engine) exclude() {
	for _, x := range e.opts.Exclusions {
		found := false
		for _, o := range e.graph.Objects {
			if !x.Resource.Matches(o) {
				continue
			}
			found = true
			e.excluded[o] = true
			k, origin := safeKey(o.Key), o.Origin
			e.report.Skipped = append(e.report.Skipped, contract.SkippedItem{Resource: &k, Origin: &origin, Source: "exclusion", Reason: evidence.SafeText(x.Reason)})
		}
		if !found {
			k := safeKey(x.Resource.Key())
			e.report.Skipped = append(e.report.Skipped, contract.SkippedItem{Resource: &k, Source: "exclusion", Reason: evidence.SafeText(x.Reason) + " (no object matched this exclusion)"})
		}
	}
	for _, o := range e.graph.Objects {
		if e.excluded[o] || evidence.BuiltinGroup(o.Key.Group) || o.Key.Group == "gateway.networking.k8s.io" || o.Key.Group == "snapshot.storage.k8s.io" {
			continue
		}
		k, origin := safeKey(o.Key), o.Origin
		e.report.Skipped = append(e.report.Skipped, contract.SkippedItem{Resource: &k, Origin: &origin, Source: "unsupported", Reason: "Only the availability of this custom kind was checked. Its specification was not interpreted."})
	}
}

func safeKey(k contract.ResourceKey) contract.ResourceKey {
	k.Group = evidence.SafeText(k.Group)
	k.Version = evidence.SafeText(k.Version)
	k.Kind = evidence.SafeText(k.Kind)
	k.Namespace = evidence.SafeText(k.Namespace)
	k.Name = evidence.SafeText(k.Name)
	return k
}

func evaluate(r rules.Rule, rc *rules.Context) (out []rules.Result, err error) {
	defer func() {
		if p := recover(); p != nil {
			out, err = nil, &InternalError{Reason: "rule " + r.ID + " did not complete"}
		}
	}()
	return r.Evaluate(rc), nil
}

func (e *engine) target(ctx context.Context, loaded *profile.Loaded, t *facts.Target, rc *rules.Context) error {
	stale, _ := t.Stale()
	summary := contract.TargetSummary{
		ProfileID:         t.ID(),
		ProfileOrigin:     loaded.Profile.Origin,
		ProfileDigest:     loaded.Digest,
		IntegrityVerified: loaded.Verified,
		CollectedAt:       loaded.Profile.CollectedAt,
		Stale:             stale,
		Coverage:          loaded.Profile.Coverage,
		CoverageState:     coverageState(loaded.Profile),
		Categories:        map[string]contract.OutcomeCounts{},
	}
	used := map[string]bool{}
	e.sources = make(map[string]contract.EvidenceSource, len(loaded.Profile.Evidence))
	for _, record := range loaded.Profile.Evidence {
		e.sources[record.ID] = record.Source
	}
	for _, r := range e.opts.Rules {
		if err := ctx.Err(); err != nil {
			return err
		}
		status := contract.RuleResult{RuleID: r.ID, RuleVersion: r.Version, TargetProfile: t.ID(), Status: contract.OutcomeNotApplicable, Reason: "No supplied object matches this rule."}
		switch {
		case r.NeedsSource && rc.Source == nil:
			status.Status, status.Reason = contract.OutcomeSkipped, "No source profile was supplied."
		case r.NeedsTests && len(rc.External) == 0:
			status.Status, status.Reason = contract.OutcomeSkipped, "No external test evidence was supplied."
		case r.NeedsDryRun && rc.Validation == nil:
			status.Status, status.Reason = contract.OutcomeSkipped, "No dry-run validation report was supplied for this target."
		default:
			results, err := evaluate(r, rc)
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			for _, res := range results {
				if res.Object != nil && e.excluded[res.Object] {
					continue
				}
				f, err := e.finding(r, t, res)
				if err != nil {
					return err
				}
				for _, id := range f.EvidenceIDs {
					used[id] = true
				}
				e.count(&summary, &status, f)
				e.report.Findings = append(e.report.Findings, f)
			}
		}
		e.report.Rules = append(e.report.Rules, status)
	}
	for _, c := range e.causes {
		if c.TargetProfile == t.ID() && c.Outcome == contract.OutcomeFail && c.Severity == contract.SeverityBlocker {
			summary.BlockerRootCauses++
		}
	}
	e.report.Targets = append(e.report.Targets, summary)
	e.evidence(t, used)
	return nil
}

func coverageState(p *contract.Profile) contract.Coverage {
	for _, s := range contract.Sections() {
		c, ok := p.Coverage[s]
		if !ok {
			c = contract.CoverageNotCollected
		}
		required := s == contract.SectionServerVersion || s == contract.SectionAPIDiscovery
		if c == contract.CoverageNotCollected && !required {
			continue
		}
		if !c.Conclusive() {
			return contract.CoveragePartial
		}
	}
	return contract.CoverageComplete
}

func hash(prefix string, parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return prefix + hex.EncodeToString(sum[:12])
}

func FindingID(ruleID string, resource contract.ResourceKey, field, target string) string {
	resource.Group = input.CanonicalGroup(resource.Group, resource.Kind)
	return hash("kt-", ruleID, resource.Identity(), field, target)
}

func unique(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = evidence.SafeText(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func orNil(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	return in
}

func (e *engine) finding(r rules.Rule, t *facts.Target, res rules.Result) (contract.Finding, error) {
	resource := res.Resource
	var origin *contract.ResourceOrigin
	ids := res.Evidence
	if res.Object != nil {
		resource = res.Object.Key
		at := res.Object.Origin
		at.Line = res.Object.Line(res.Field)
		origin = &at
		ids = append(append([]string{}, ids...), graph.BundleEvidenceID)
	}
	id := FindingID(r.ID, resource, res.Field, t.ID())
	if e.ids[id] {
		return contract.Finding{}, &InternalError{Reason: "rule " + r.ID + " produced two results for one field"}
	}
	e.ids[id] = true
	f := contract.Finding{
		ID:              id,
		RuleID:          r.ID,
		RuleVersion:     r.Version,
		Category:        r.Category,
		Outcome:         res.Outcome,
		Severity:        res.Severity,
		Resource:        safeKey(resource),
		Origin:          origin,
		Field:           evidence.SafeText(res.Field),
		TargetProfile:   t.ID(),
		EvidenceIDs:     unique(ids),
		MissingEvidence: orNil(unique(res.Missing)),
		Message:         evidence.SafeText(res.Message),
		Remediation:     evidence.SafeText(res.Remediation),
		Limitations:     orNil(unique(res.Limitations)),
		Conditions:      orNil(unique(res.Conditions)),
	}
	sort.Strings(f.EvidenceIDs)
	f.Confidence = res.Confidence
	if f.Confidence == "" {
		f.Confidence = e.confidence(f)
	}
	if len(res.Paths) > 0 {
		f.DependencyPath = evidence.SafeAll(res.Paths[0])
	}
	if f.Outcome == contract.OutcomeUnknown && len(f.MissingEvidence) == 0 {
		return contract.Finding{}, &InternalError{Reason: "rule " + r.ID + " returned unknown without naming the missing evidence"}
	}
	if f.Outcome == contract.OutcomePass {
		return f, nil
	}
	e.suppress(&f, resource, res.Field)
	if f.Suppression == nil {
		e.cause(&f, res)
	}
	return f, nil
}

func (e *engine) confidence(f contract.Finding) contract.Confidence {
	if f.Outcome == contract.OutcomeUnknown {
		return contract.ConfidenceLow
	}
	for _, id := range f.EvidenceIDs {
		if s := e.sources[id]; s == contract.SourceDeclaration || s == contract.SourceExample || strings.HasPrefix(id, rules.ExternalEvidencePrefix) {
			return contract.ConfidenceMedium
		}
	}
	return contract.ConfidenceHigh
}

func (e *engine) suppress(f *contract.Finding, resource contract.ResourceKey, field string) {
	resource.Group = input.CanonicalGroup(resource.Group, resource.Kind)
	for i, s := range e.opts.Suppressions {
		if s.RuleID != f.RuleID || s.Resource.Key().Identity() != resource.Identity() {
			continue
		}
		if s.Field != "" && s.Field != field || s.TargetProfile != "" && s.TargetProfile != f.TargetProfile {
			continue
		}
		e.matched[i]++
		if e.expired(s) || f.Suppression != nil {
			continue
		}
		f.Suppression = &contract.SuppressionNote{Reason: evidence.SafeText(s.Reason), Author: evidence.SafeText(s.Author), Expires: s.Expires}
	}
}

func (e *engine) expired(s config.Suppression) bool {
	if s.Expires == "" {
		return false
	}
	at, err := time.Parse(time.RFC3339, s.Expires)
	return err != nil || !at.After(e.opts.Now)
}

func rank(o contract.Outcome, s contract.Severity) int {
	n := s.Rank()
	if o == contract.OutcomeFail {
		n += 10
	}
	return n
}

func (e *engine) cause(f *contract.Finding, res rules.Result) {
	requirement := res.Requirement
	if requirement == "" {
		requirement = f.RuleID + " " + f.Resource.String()
	}
	f.RootCauseID = hash("rc-", f.TargetProfile, requirement)
	c, ok := e.causes[f.RootCauseID]
	if !ok {
		c = &contract.RootCause{ID: f.RootCauseID, Requirement: evidence.SafeText(requirement), TargetProfile: f.TargetProfile, Outcome: f.Outcome, Severity: f.Severity}
		e.causes[f.RootCauseID] = c
		e.paths[f.RootCauseID] = map[string]bool{}
	}
	if rank(f.Outcome, f.Severity) > rank(c.Outcome, c.Severity) {
		c.Outcome, c.Severity = f.Outcome, f.Severity
	}
	c.FindingIDs = append(c.FindingIDs, f.ID)
	if len(res.Paths) == 0 {
		e.paths[f.RootCauseID][f.Resource.String()] = true
	}
	for _, p := range res.Paths {
		e.paths[f.RootCauseID][strings.Join(evidence.SafeAll(p), " -> ")] = true
	}
}

func add(c *contract.OutcomeCounts, f contract.Finding) {
	if f.Suppression != nil {
		c.Suppressed++
		return
	}
	switch f.Outcome {
	case contract.OutcomePass:
		c.Pass++
	case contract.OutcomeFail:
		switch f.Severity {
		case contract.SeverityBlocker:
			c.FailBlocker++
		case contract.SeverityWarning:
			c.FailWarning++
		default:
			c.FailInformation++
		}
	case contract.OutcomeUnknown:
		switch f.Severity {
		case contract.SeverityBlocker:
			c.UnknownBlocker++
		case contract.SeverityWarning:
			c.UnknownWarning++
		default:
			c.UnknownInformation++
		}
	}
}

func (e *engine) count(s *contract.TargetSummary, status *contract.RuleResult, f contract.Finding) {
	add(&s.Counts, f)
	category := s.Categories[f.Category]
	add(&category, f)
	s.Categories[f.Category] = category
	status.Reason = ""
	switch f.Outcome {
	case contract.OutcomePass:
		status.Pass++
	case contract.OutcomeFail:
		status.Fail++
	case contract.OutcomeUnknown:
		status.Unknown++
	}
	switch {
	case status.Fail > 0:
		status.Status = contract.OutcomeFail
	case status.Unknown > 0:
		status.Status = contract.OutcomeUnknown
	default:
		status.Status = contract.OutcomePass
	}
}

func (e *engine) evidence(t *facts.Target, used map[string]bool) {
	for _, record := range t.Profile.Evidence {
		if used[record.ID] {
			record.TargetProfile = t.ID()
			e.report.Evidence = append(e.report.Evidence, record)
		}
	}
	if e.opts.Source != nil {
		for _, record := range e.opts.Source.Profile.Evidence {
			if id := rules.SourceEvidencePrefix + record.ID; used[id] && !e.recorded(id) {
				record.ID = id
				record.TargetProfile = e.opts.Source.Profile.ProfileID
				e.report.Evidence = append(e.report.Evidence, record)
			}
		}
	}
	for _, x := range e.opts.External {
		id := rules.ExternalEvidencePrefix + x.ID
		if !used[id] {
			continue
		}
		digest, err := evidence.Digest(x)
		if err != nil {
			continue
		}
		e.report.Evidence = append(e.report.Evidence, contract.EvidenceRecord{
			ID: id, Source: contract.SourceExternal, Locator: evidence.SafeText(x.Producer.Name + ": " + x.Scope.Description), ObservedAt: x.RecordedAt,
			ToolVersion: evidence.SafeText(x.Producer.Version), Digest: digest, TargetProfile: t.ID(),
		})
	}
	if used[admission.DryRunEvidenceID] {
		e.report.Evidence = append(e.report.Evidence, contract.EvidenceRecord{
			ID:            admission.DryRunEvidenceID,
			Source:        contract.SourceDryRun,
			Locator:       "validation report",
			ObservedAt:    e.opts.Validation.ValidatedAt,
			ToolVersion:   e.opts.Validation.Tool.Version,
			Redaction:     "field paths only",
			TargetProfile: t.ID(),
		})
	}
}

func (e *engine) recorded(id string) bool {
	for _, r := range e.report.Evidence {
		if r.ID == id {
			return true
		}
	}
	return false
}

func (e *engine) finish() (*contract.Report, error) {
	r := e.report
	order(r.Findings)
	for id, c := range e.causes {
		for p := range e.paths[id] {
			c.ImpactPaths = append(c.ImpactPaths, p)
		}
		sort.Strings(c.ImpactPaths)
		sort.Strings(c.FindingIDs)
		r.RootCauses = append(r.RootCauses, *c)
	}
	sort.Slice(r.RootCauses, func(i, j int) bool {
		a, b := r.RootCauses[i], r.RootCauses[j]
		if a.TargetProfile != b.TargetProfile {
			return a.TargetProfile < b.TargetProfile
		}
		if x, y := rank(a.Outcome, a.Severity), rank(b.Outcome, b.Severity); x != y {
			return x > y
		}
		return a.Requirement < b.Requirement
	})
	r.Evidence = append(r.Evidence, contract.EvidenceRecord{
		ID:          graph.BundleEvidenceID,
		Source:      contract.SourceManifests,
		Locator:     "supplied manifests",
		ToolVersion: version.Version,
		Redaction:   "sensitive values discarded at read time",
		Digest:      r.Input.Digest,
	})
	sort.SliceStable(r.Evidence, func(i, j int) bool {
		if r.Evidence[i].TargetProfile != r.Evidence[j].TargetProfile {
			return r.Evidence[i].TargetProfile < r.Evidence[j].TargetProfile
		}
		return r.Evidence[i].ID < r.Evidence[j].ID
	})
	for i, s := range e.opts.Suppressions {
		state := "active"
		switch {
		case e.expired(s):
			state = "expired"
		case e.matched[i] == 0:
			state = "unused"
		}
		r.Suppressions = append(r.Suppressions, contract.SuppressionStatus{
			RuleID: s.RuleID, Resource: safeKey(s.Resource.Key()), Reason: evidence.SafeText(s.Reason), Author: evidence.SafeText(s.Author), Expires: s.Expires, State: state, Matched: e.matched[i],
		})
	}
	if e.opts.Source != nil {
		r.Source = &contract.SourceSummary{ProfileID: e.opts.Source.Profile.ProfileID, ProfileDigest: e.opts.Source.Digest, CollectedAt: e.opts.Source.Profile.CollectedAt}
	}
	if len(e.opts.Packs) > 0 {
		r.Extensions = map[string]any{"rulePacks": e.opts.Packs}
	}
	if r.Findings == nil {
		r.Findings = []contract.Finding{}
	}
	if e.opts.IncludeGraph {
		r.Dependencies = e.graph.Dependencies()
	}
	digest, err := FindingsDigest(r.Findings)
	if err != nil {
		return nil, &InternalError{Reason: "findings digest could not be computed"}
	}
	r.FindingsDigest = digest
	if err := applyPolicy(r, e.opts); err != nil {
		return nil, err
	}
	return r, nil
}

type sortable struct {
	findings   []contract.Finding
	identities []string
}

func (s *sortable) Len() int { return len(s.findings) }

func (s *sortable) Swap(i, j int) {
	s.findings[i], s.findings[j] = s.findings[j], s.findings[i]
	s.identities[i], s.identities[j] = s.identities[j], s.identities[i]
}

func (s *sortable) Less(i, j int) bool {
	a, b := &s.findings[i], &s.findings[j]
	if a.TargetProfile != b.TargetProfile {
		return a.TargetProfile < b.TargetProfile
	}
	if a.RuleID != b.RuleID {
		return a.RuleID < b.RuleID
	}
	if s.identities[i] != s.identities[j] {
		return s.identities[i] < s.identities[j]
	}
	return a.Field < b.Field
}

func order(findings []contract.Finding) {
	s := &sortable{findings, make([]string, len(findings))}
	for i := range findings {
		s.identities[i] = findings[i].Resource.Identity()
	}
	sort.Stable(s)
}

func FindingsDigest(findings []contract.Finding) (string, error) {
	return evidence.DigestList(len(findings), func(i int) *contract.Finding {
		f := findings[i]
		f.Origin = nil
		return &f
	})
}

func IsInternal(err error) bool {
	var internal *InternalError
	return errors.As(err, &internal)
}
