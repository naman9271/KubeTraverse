package passport_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/passport"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const claim = `
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: data, namespace: demo}
spec: {storageClassName: gp2, accessModes: [ReadWriteOnce], resources: {requests: {storage: 1Gi}}}
`

func made(t *testing.T, opts assess.Options) *contract.Passport {
	t.Helper()
	p, err := passport.Create(testkit.Assess(t, claim, opts, testkit.Profile(t)), "shop", testkit.Now)
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(contract.KindPassport, p); err != nil {
		t.Fatal(err)
	}
	return p
}

func status(t *testing.T, p *contract.Passport, opts passport.Options, name string) string {
	t.Helper()
	if opts.Now.IsZero() {
		opts.Now = testkit.Now
	}
	v, err := passport.Verify(p, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(contract.KindVerification, v); err != nil {
		t.Fatal(err)
	}
	failed := false
	found := ""
	for _, c := range v.Checks {
		failed = failed || c.Status == passport.Failed
		if c.Name == name {
			found = c.Status
		}
	}
	if v.Valid == failed {
		t.Errorf("valid is %t although a check failed: %t", v.Valid, failed)
	}
	return found
}

func reseal(t *testing.T, p *contract.Passport) {
	t.Helper()
	var err error
	if p.ReportDigest, err = evidence.Digest(&p.Report); err != nil {
		t.Fatal(err)
	}
	if p.Report.FindingsDigest, err = assess.FindingsDigest(p.Report.Findings); err != nil {
		t.Fatal(err)
	}
	p.FindingsDigest = p.Report.FindingsDigest
	if p.ReportDigest, err = evidence.Digest(&p.Report); err != nil {
		t.Fatal(err)
	}
	c := *p
	c.Integrity = contract.Integrity{}
	if p.Integrity.Digest, err = evidence.Digest(&c); err != nil {
		t.Fatal(err)
	}
}

func TestPassportSurvivesARoundTrip(t *testing.T) {
	p := made(t, assess.Options{})
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "passport.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := passport.Load(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"integrity", "report", "consistency", "evidence", "ruleset"} {
		if got := status(t, loaded, passport.Options{}, name); got != passport.Passed {
			t.Errorf("%s: %s", name, got)
		}
	}
	for _, name := range []string{"freshness", "signature", "reproduction"} {
		if got := status(t, loaded, passport.Options{}, name); got != passport.Skipped {
			t.Errorf("%s: %s", name, got)
		}
	}
	if _, err := passport.Load(context.Background(), path+"x"); err == nil {
		t.Error("a missing file was loaded")
	}
}

func TestVerifyFindsChanges(t *testing.T) {
	cases := map[string]struct {
		change func(*contract.Passport)
		reseal bool
		check  string
	}{
		"an edited subject":          {func(p *contract.Passport) { p.Subject = "other" }, false, "integrity"},
		"an edited finding":          {func(p *contract.Passport) { p.Report.Findings[0].Message = "fine" }, false, "report"},
		"another input digest":       {func(p *contract.Passport) { p.InputDigest = p.Targets[0].ProfileDigest }, true, "report"},
		"a policy that did not pass": {func(p *contract.Passport) { p.Policy.Passed = true }, true, "consistency"},
		"a policy changed on both sides": {func(p *contract.Passport) {
			p.Policy.Passed, p.Policy.Reasons = true, nil
			p.Report.Policy = p.Policy
		}, true, "consistency"},
		"a removed failure": {func(p *contract.Passport) {
			var kept []contract.Finding
			for _, f := range p.Report.Findings {
				if f.Outcome != contract.OutcomeFail {
					kept = append(kept, f)
				}
			}
			p.Report.Findings = kept
		}, true, "consistency"},
		"other rule versions":  {func(p *contract.Passport) { p.Rules[0].Version = "99" }, true, "consistency"},
		"no rules":             {func(p *contract.Passport) { p.Rules, p.Report.Rules = []contract.PassportRule{}, nil }, true, "consistency"},
		"another target":       {func(p *contract.Passport) { p.Targets[0].ProfileID = "other" }, true, "consistency"},
		"a missing target":     {func(p *contract.Passport) { p.Targets = nil }, true, "consistency"},
		"another tool version": {func(p *contract.Passport) { p.Tool.RulesetVersion = "9.9.9" }, true, "consistency"},
		"a stronger statement": {func(p *contract.Passport) { p.Statement = "Certified for every cluster." }, true, "consistency"},
		"no limitations":       {func(p *contract.Passport) { p.Limitations = nil }, true, "consistency"},
		"better coverage":      {func(p *contract.Passport) { p.Targets[0].CoverageState = contract.CoveragePartial }, true, "consistency"},
		"no root causes":       {func(p *contract.Passport) { p.Report.RootCauses = nil }, true, "consistency"},
		"a baseline": {func(p *contract.Passport) {
			p.Report.Baseline = &contract.BaselineResult{}
			p.Policy.Passed, p.Policy.Reasons = true, nil
			p.Report.Policy = p.Policy
		}, true, "consistency"},
		"missing evidence": {func(p *contract.Passport) { p.Report.Evidence = nil }, true, "evidence"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p := made(t, assess.Options{})
			c.change(p)
			if c.reseal {
				reseal(t, p)
				if got := status(t, p, passport.Options{}, "integrity"); got != passport.Passed {
					t.Fatalf("integrity: %s", got)
				}
			}
			if got := status(t, p, passport.Options{}, c.check); got != passport.Failed {
				t.Errorf("%s: want failed, got %s", c.check, got)
			}
		})
	}
}

func TestStrictPolicyIsRecalculated(t *testing.T) {
	p := made(t, assess.Options{Mode: assess.ModeStrict})
	if got := status(t, p, passport.Options{}, "consistency"); got != passport.Passed {
		t.Fatalf("consistency: %s", got)
	}
	var unknown []contract.Finding
	for _, f := range p.Report.Findings {
		if f.Outcome != contract.OutcomeFail {
			unknown = append(unknown, f)
		}
	}
	p.Report.Findings = unknown
	c := contract.OutcomeCounts{}
	for _, f := range unknown {
		assess.Count(&c, f)
	}
	if c.UnknownBlocker+c.UnknownWarning+c.UnknownInformation == 0 {
		t.Fatal("the fixture has no unknown result")
	}
	p.Report.Targets[0].Counts = c
	p.Policy.Passed, p.Policy.Reasons = true, nil
	p.Report.Policy = p.Policy
	reseal(t, p)
	if got := status(t, p, passport.Options{}, "consistency"); got != passport.Failed {
		t.Errorf("strict mode passed with unknown results: %s", got)
	}
}

func TestVerifyReportsCoverageAndRuleset(t *testing.T) {
	r := testkit.Assess(t, claim, assess.Options{}, testkit.Profile(t, testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden)))
	p, err := passport.Create(r, "shop", testkit.Now)
	if err != nil {
		t.Fatal(err)
	}
	if got := status(t, p, passport.Options{}, "coverage"); got != passport.Unknown {
		t.Errorf("coverage: %s", got)
	}
	p.Tool.RulesetVersion, p.Report.Tool.RulesetVersion = "9.9.9", "9.9.9"
	reseal(t, p)
	if got := status(t, p, passport.Options{}, "ruleset"); got != passport.Unknown {
		t.Errorf("ruleset: %s", got)
	}
}

func TestFreshness(t *testing.T) {
	p := made(t, assess.Options{})
	for want, now := range map[string]time.Time{passport.Passed: testkit.Now, passport.Failed: testkit.Now.Add(48 * time.Hour)} {
		if got := status(t, p, passport.Options{Now: now, MaxAge: 24 * time.Hour}, "freshness"); got != want {
			t.Errorf("at %s: want %s, got %s", now, want, got)
		}
	}
	if got := status(t, p, passport.Options{Now: testkit.Now.Add(-48 * time.Hour), MaxAge: 24 * time.Hour}, "freshness"); got != passport.Failed {
		t.Errorf("evidence from the future: %s", got)
	}
}

func TestReproduction(t *testing.T) {
	p := made(t, assess.Options{})
	repeat := func(manifests string, opts assess.Options, mods ...testkit.Mod) passport.Options {
		return passport.Options{Repeat: func() (*contract.Report, error) {
			return testkit.Assess(t, manifests, opts, testkit.Profile(t, mods...)), nil
		}}
	}
	cases := []struct {
		name string
		opts passport.Options
		want string
	}{
		{"the same", repeat(claim, assess.Options{}), passport.Passed},
		{"other manifests", repeat(claim+"---\napiVersion: v1\nkind: ConfigMap\nmetadata: {name: a, namespace: demo}\n", assess.Options{}), passport.Failed},
		{"another profile", repeat(claim, assess.Options{}, testkit.StorageClasses()), passport.Failed},
		{"another profile ID", repeat(claim, assess.Options{}, testkit.ID("other")), passport.Failed},
		{"another policy", repeat(claim, assess.Options{FailOn: assess.FailOnNever}), passport.Failed},
	}
	for _, c := range cases {
		if got := status(t, p, c.opts, "reproduction"); got != c.want {
			t.Errorf("%s: want %s, got %s", c.name, c.want, got)
		}
	}
	newer := made(t, assess.Options{})
	newer.Report.Targets[0].CollectedAt = "2026-12-24T10:00:01Z"
	newer.Targets[0].CollectedAt = newer.Report.Targets[0].CollectedAt
	reseal(t, newer)
	if got := status(t, newer, repeat(claim, assess.Options{}), "reproduction"); got != passport.Failed {
		t.Errorf("a changed collection time: %s", got)
	}
	other := made(t, assess.Options{})
	other.Tool.RulesetVersion, other.Report.Tool.RulesetVersion = "9.9.9", "9.9.9"
	other.Report.Findings[0].Message = "changed"
	reseal(t, other)
	if got := status(t, other, repeat(claim, assess.Options{}), "reproduction"); got != passport.Failed {
		t.Errorf("other findings with another ruleset: %s", got)
	}
	if _, err := passport.Verify(p, passport.Options{Now: testkit.Now, Repeat: func() (*contract.Report, error) { return nil, errors.New("no") }}); err == nil {
		t.Error("a failed repetition was ignored")
	}
}

func key(t *testing.T, curve elliptic.Curve) (*ecdsa.PrivateKey, []byte) {
	t.Helper()
	k, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return k, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
}

func TestSignature(t *testing.T) {
	p := made(t, assess.Options{})
	content := []byte("the exact file")
	private, public := key(t, elliptic.P256())
	_, stranger := key(t, elliptic.P256())
	_, large := key(t, elliptic.P384())
	sum := sha256.Sum256(content)
	der, err := ecdsa.SignASN1(rand.Reader, private, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	text := []byte(base64.StdEncoding.EncodeToString(der) + "\n")
	cases := []struct {
		name                    string
		content, signature, key []byte
		want                    string
	}{
		{"base64", content, text, public, passport.Passed},
		{"DER", content, der, public, passport.Passed},
		{"changed content", []byte("the exact file "), text, public, passport.Failed},
		{"another key", content, text, stranger, passport.Failed},
		{"another curve", content, text, large, passport.Failed},
		{"no key", content, text, []byte("key"), passport.Failed},
		{"two keys", content, text, append(append([]byte{}, public...), stranger...), passport.Failed},
		{"an empty key", content, text, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: []byte{1}}), passport.Failed},
		{"nonsense", content, []byte("!!"), public, passport.Failed},
	}
	for _, c := range cases {
		if got := status(t, p, passport.Options{Content: c.content, Signature: c.signature, PublicKey: c.key}, "signature"); got != c.want {
			t.Errorf("%s: want %s, got %s", c.name, c.want, got)
		}
	}
}
