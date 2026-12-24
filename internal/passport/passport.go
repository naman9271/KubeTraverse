package passport

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	Passed  = "passed"
	Failed  = "failed"
	Unknown = "unknown"
	Skipped = "skipped"

	Statement = "This document records one assessment of the listed manifests against the listed target evidence. It does not certify that the application runs on these targets, on other targets, or later."
)

func digest(p *contract.Passport) (string, error) {
	c := *p
	c.Integrity = contract.Integrity{}
	return evidence.Digest(&c)
}

func Packs(r *contract.Report) []contract.PassportPack {
	raw, err := json.Marshal(r.Extensions["rulePacks"])
	if err != nil {
		return nil
	}
	var out []contract.PassportPack
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

func Create(r *contract.Report, subject string, now time.Time) (*contract.Passport, error) {
	p := &contract.Passport{
		SchemaVersion: contract.SchemaVersion, Kind: contract.KindPassport, Tool: r.Tool, Subject: evidence.SafeText(subject), CreatedAt: now.UTC().Format(assess.TimeLayout),
		InputDigest: r.Input.Digest, Objects: r.Input.Objects, Targets: []contract.PassportTarget{}, Rules: []contract.PassportRule{}, RulePacks: Packs(r),
		Policy: r.Policy, FindingsDigest: r.FindingsDigest, Report: *r, Statement: Statement, Limitations: r.Limitations,
		Reproduce: []string{
			"Use kubetraverse " + evidence.SafeText(r.Tool.Version) + " with ruleset " + evidence.SafeText(r.Tool.RulesetVersion) + ".",
			"Take the manifests with the input digest " + r.Input.Digest + " and the profiles with the digests listed under targets.",
			"Run kubetraverse passport verify with --input, --target and the options of the policy. The findings digest must be the same.",
		},
	}
	p.Targets = targets(r)
	p.Rules = versions(r)
	var err error
	if p.ReportDigest, err = evidence.ReportDigest(r); err != nil {
		return nil, err
	}
	sum, err := digest(p)
	if err != nil {
		return nil, err
	}
	p.Integrity = contract.Integrity{Algorithm: evidence.Algorithm, Canonicalization: evidence.Canonicalization, Digest: sum}
	return p, nil
}

func targets(r *contract.Report) []contract.PassportTarget {
	out := []contract.PassportTarget{}
	for _, t := range r.Targets {
		out = append(out, contract.PassportTarget{ProfileID: t.ProfileID, ProfileOrigin: t.ProfileOrigin, ProfileDigest: t.ProfileDigest, CollectedAt: t.CollectedAt, CoverageState: t.CoverageState})
	}
	return out
}

func versions(r *contract.Report) []contract.PassportRule {
	seen := map[string]bool{}
	out := []contract.PassportRule{}
	for _, rule := range r.Rules {
		if !seen[rule.RuleID] {
			seen[rule.RuleID] = true
			out = append(out, contract.PassportRule{ID: rule.RuleID, Version: rule.RuleVersion})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func Load(ctx context.Context, path string) (*contract.Passport, error) {
	body, err := input.ReadDocument(ctx, path)
	if err != nil {
		return nil, err
	}
	return decode(body)
}

func Parse(ctx context.Context, name string, raw []byte) (*contract.Passport, error) {
	body, err := input.ParseDocument(ctx, name, raw, "auto", input.DefaultLimits())
	if err != nil {
		return nil, err
	}
	return decode(body)
}

func decode(body map[string]any) (*contract.Passport, error) {
	var p contract.Passport
	if err := profile.DecodeInto(body, contract.KindPassport, &p); err != nil {
		return nil, err
	}
	if err := schema.Validate(contract.KindReport, &p.Report); err != nil {
		return nil, fmt.Errorf("the report in the passport is not valid: %w", err)
	}
	return &p, nil
}

type Options struct {
	Now       time.Time
	MaxAge    time.Duration
	Signature []byte
	PublicKey []byte
	Content   []byte
	Repeat    func() (*contract.Report, error)
}

func Verify(p *contract.Passport, opts Options) (*contract.PassportVerification, error) {
	v := &contract.PassportVerification{
		SchemaVersion: contract.SchemaVersion, Kind: contract.KindVerification, Tool: version.Tool(), VerifiedAt: opts.Now.UTC().Format(assess.TimeLayout), PassportDigest: p.Integrity.Digest, Valid: true,
		Limitations: []string{
			"The integrity digest shows accidental or careless changes only. Anyone can recalculate it, so use a signature to prove who made the passport.",
			Statement,
		},
	}
	record := func(name, status, format string, args ...any) {
		v.Checks = append(v.Checks, contract.VerificationCheck{Name: name, Status: status, Detail: fmt.Sprintf(format, args...)})
		if status == Failed {
			v.Valid = false
		}
	}
	sum, err := digest(p)
	if err != nil {
		return nil, err
	}
	if p.Integrity.Algorithm != evidence.Algorithm || p.Integrity.Canonicalization != evidence.Canonicalization || p.Integrity.Digest != sum {
		record("integrity", Failed, "The content does not match the integrity digest.")
	} else {
		record("integrity", Passed, "The content matches the integrity digest.")
	}
	reported, err := evidence.ReportDigest(&p.Report)
	if err != nil {
		return nil, err
	}
	found, err := assess.FindingsDigest(p.Report.Findings)
	if err != nil {
		return nil, err
	}
	if reported != p.ReportDigest || found != p.FindingsDigest || p.Report.FindingsDigest != p.FindingsDigest || p.Report.Input.Digest != p.InputDigest {
		record("report", Failed, "The report does not match the digests in the passport.")
	} else {
		record("report", Passed, "The report matches its digests.")
	}
	if problem := consistent(p); problem != "" {
		record("consistency", Failed, "%s", problem)
	} else {
		record("consistency", Passed, "The summary, the targets, the rules and the policy result agree with the report.")
	}
	evidenceChecks(p, opts, record)
	if p.Tool.RulesetVersion != version.Ruleset {
		record("ruleset", Unknown, "The passport uses ruleset %s, and this build has %s. Results can differ.", evidence.SafeText(p.Tool.RulesetVersion), version.Ruleset)
	} else {
		record("ruleset", Passed, "This build has the same ruleset version.")
	}
	signature(opts, record)
	if opts.Repeat == nil {
		record("reproduction", Skipped, "The assessment was not repeated, because the manifests and the profile were not supplied.")
		return v, nil
	}
	again, err := opts.Repeat()
	if err != nil {
		return nil, err
	}
	switch {
	case again.Input.Digest != p.InputDigest:
		record("reproduction", Failed, "The supplied manifests are not the ones in the passport.")
	case !sameProfiles(again, &p.Report):
		record("reproduction", Failed, "The supplied profiles are not the ones in the passport.")
	case again.FindingsDigest != p.FindingsDigest && p.Tool.RulesetVersion != version.Ruleset:
		record("reproduction", Failed, "The repeated assessment has other findings. The passport names ruleset %s, so repeat the check with a release that has it.", evidence.SafeText(p.Tool.RulesetVersion))
	case again.FindingsDigest != p.FindingsDigest:
		record("reproduction", Failed, "The repeated assessment has other findings.")
	case again.Policy.Passed != p.Policy.Passed:
		record("reproduction", Failed, "The repeated assessment has the same findings and another policy result.")
	case !same(targets(again), targets(&p.Report)) || !same(coverage(again), coverage(&p.Report)):
		record("reproduction", Failed, "The supplied profiles have another collection time, origin or coverage than the passport states.")
	default:
		record("reproduction", Passed, "The repeated assessment has the same findings and the same policy result.")
	}
	return v, nil
}

func sameProfiles(a, b *contract.Report) bool {
	if len(a.Targets) != len(b.Targets) {
		return false
	}
	known := map[string]string{}
	for _, t := range a.Targets {
		known[t.ProfileID] = t.ProfileDigest
	}
	for _, t := range b.Targets {
		if known[t.ProfileID] != t.ProfileDigest {
			return false
		}
	}
	return true
}

func same(a, b any) bool {
	x, errX := evidence.Canonical(a)
	y, errY := evidence.Canonical(b)
	return errX == nil && errY == nil && bytes.Equal(x, y)
}

func consistent(p *contract.Passport) string {
	r := &p.Report
	if p.Tool != r.Tool {
		return "The passport and its report name different tool versions."
	}
	if p.Statement != Statement || !same(p.Limitations, r.Limitations) {
		return "The statement or the limitations were changed."
	}
	if !same(p.RulePacks, Packs(r)) {
		return "The rule packs differ from the report."
	}
	if !same(p.Policy, r.Policy) {
		return "The policy result differs from the report."
	}
	if !same(p.Rules, versions(r)) {
		return "The rule versions differ from the report."
	}
	if !same(p.Targets, targets(r)) || p.Objects != r.Input.Objects {
		return "The targets or the number of objects differ from the report."
	}
	for _, t := range r.Targets {
		if counts(r, t.ProfileID) != t.Counts {
			return "The counts of a target do not match its findings."
		}
	}
	if len(r.Rules) == 0 {
		return "The report has no evaluated rules."
	}
	if problem := causes(r); problem != "" {
		return problem
	}
	if r.Baseline != nil {
		return "The report was judged against a baseline, which a passport cannot contain."
	}
	again, err := assess.Judge(r)
	if err != nil || again.Passed != p.Policy.Passed || !same(again.Reasons, p.Policy.Reasons) {
		return "The policy result does not follow from the findings."
	}
	return ""
}

func coverage(r *contract.Report) map[string]any {
	out := map[string]any{}
	for _, t := range r.Targets {
		out[t.ProfileID] = []any{t.Coverage, t.IntegrityVerified}
	}
	return out
}

func causes(r *contract.Report) string {
	want := map[string]bool{}
	for _, f := range r.Findings {
		if f.RootCauseID != "" {
			want[f.RootCauseID+" "+f.ID] = true
		}
	}
	listed := 0
	blockers := map[string]int{}
	for _, c := range r.RootCauses {
		for _, id := range c.FindingIDs {
			if !want[c.ID+" "+id] {
				return "A root cause refers to a finding that does not exist."
			}
			listed++
		}
		if c.Outcome == contract.OutcomeFail && c.Severity == contract.SeverityBlocker {
			blockers[c.TargetProfile]++
		}
	}
	if listed != len(want) {
		return "The root causes do not cover every finding."
	}
	for _, t := range r.Targets {
		if t.BlockerRootCauses != blockers[t.ProfileID] {
			return "The number of root causes of a target is wrong."
		}
	}
	return ""
}

func counts(r *contract.Report, target string) contract.OutcomeCounts {
	var c contract.OutcomeCounts
	for _, f := range r.Findings {
		if f.TargetProfile == target {
			assess.Count(&c, f)
		}
	}
	return c
}

func evidenceChecks(p *contract.Passport, opts Options, record func(string, string, string, ...any)) {
	recorded := map[string]bool{}
	for _, e := range p.Report.Evidence {
		recorded[e.ID] = true
	}
	missing := 0
	for _, f := range p.Report.Findings {
		for _, id := range f.EvidenceIDs {
			if !recorded[id] {
				missing++
				break
			}
		}
	}
	if missing > 0 {
		record("evidence", Failed, "%d findings refer to evidence that is not in the passport.", missing)
	} else {
		record("evidence", Passed, "Every finding refers to evidence that is in the passport.")
	}
	var partial []string
	for _, t := range p.Targets {
		if t.CoverageState != contract.CoverageComplete {
			partial = append(partial, t.ProfileID)
		}
	}
	if len(partial) > 0 {
		record("coverage", Unknown, "The evidence of these targets is incomplete: %s.", evidence.SafeText(strings.Join(partial, ", ")))
	} else {
		record("coverage", Passed, "The evidence of every target is complete.")
	}
	if opts.MaxAge <= 0 {
		record("freshness", Skipped, "No maximum evidence age was given.")
		return
	}
	for _, t := range p.Targets {
		at, err := time.Parse(time.RFC3339, t.CollectedAt)
		if err != nil || opts.Now.Sub(at) > opts.MaxAge {
			record("freshness", Failed, "The evidence of target %s is older than %s.", t.ProfileID, opts.MaxAge)
			return
		}
		if at.After(opts.Now.Add(5 * time.Minute)) {
			record("freshness", Failed, "The evidence of target %s has a time in the future.", t.ProfileID)
			return
		}
	}
	record("freshness", Passed, "The evidence of every target is newer than %s.", opts.MaxAge)
}

func signature(opts Options, record func(string, string, string, ...any)) {
	if len(opts.Signature) == 0 && len(opts.PublicKey) == 0 {
		record("signature", Skipped, "No signature was supplied, so the author of the passport is not proven.")
		return
	}
	if err := checkSignature(opts.Content, opts.Signature, opts.PublicKey); err != nil {
		record("signature", Failed, "%s", err.Error())
		return
	}
	record("signature", Passed, "The signature matches the supplied public key.")
}

func checkSignature(content, signature, key []byte) error {
	block, rest := pem.Decode(key)
	if block == nil || block.Type != "PUBLIC KEY" || len(bytes.TrimSpace(rest)) > 0 {
		return errors.New("the public key is not a single PEM public key")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return errors.New("the public key cannot be read")
	}
	public, ok := parsed.(*ecdsa.PublicKey)
	if !ok || public.Curve != elliptic.P256() {
		return errors.New("the public key must be an ECDSA key on the curve P-256")
	}
	der := signature
	if decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signature))); err == nil {
		der = decoded
	}
	sum := sha256.Sum256(content)
	if !ecdsa.VerifyASN1(public, sum[:], der) {
		return errors.New("the signature does not match the passport and the public key")
	}
	return nil
}
