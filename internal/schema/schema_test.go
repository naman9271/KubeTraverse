package schema_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func large(t *testing.T) *contract.Report {
	t.Helper()
	var b strings.Builder
	for i := range 900 {
		b.WriteString("---\napiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: c" + strconv.Itoa(i) + ", namespace: demo}\nspec: {storageClassName: gp2, accessModes: [ReadWriteOnce], resources: {requests: {storage: 1Gi}}}\n")
	}
	return testkit.Assess(t, b.String(), assess.Options{Namespace: "demo"}, testkit.Profile(t))
}

func TestLargeReportsAreCheckedCompletely(t *testing.T) {
	r := large(t)
	if len(r.Findings) < 1500 {
		t.Fatalf("only %d findings", len(r.Findings))
	}
	if err := schema.Validate(contract.KindReport, r); err != nil {
		t.Fatal(err)
	}
	last := len(r.Findings) - 1
	saved := r.Findings[last]
	r.Findings[last].Outcome = "maybe"
	err := schema.Validate(contract.KindReport, r)
	var bad *schema.Error
	if !errors.As(err, &bad) || !strings.Contains(bad.Error(), "/findings/"+strconv.Itoa(last)+"/outcome fails enum") {
		t.Errorf("the last finding: %v", err)
	}
	r.Findings[last] = saved
	for i := range r.Findings {
		r.Findings[i].Severity = "huge"
	}
	if err := schema.Validate(contract.KindReport, r); !errors.As(err, &bad) || len(bad.Problems) != 21 || !strings.Contains(bad.Problems[20], "more") {
		t.Errorf("many problems: %v", err)
	}
	r = large(t)
	r.Kind = "Other"
	if err := schema.Validate(contract.KindReport, r); err == nil || !strings.Contains(err.Error(), "/kind") {
		t.Errorf("the outer part: %v", err)
	}
}

func TestUnknownKind(t *testing.T) {
	if err := schema.Validate("Other", struct{}{}); err == nil {
		t.Error("an unknown kind was accepted")
	}
	if err := schema.Validate(contract.KindReport, func() {}); err == nil {
		t.Error("a value that cannot be encoded was accepted")
	}
}
