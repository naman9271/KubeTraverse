package traverse_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/naman9271/kubetraverse/pkg/contract"
	"github.com/naman9271/kubetraverse/pkg/traverse"
)

const claim = `apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: data}
spec: {accessModes: [ReadWriteOnce], storageClassName: gp3, resources: {requests: {storage: 1Gi}}}
`

var now = time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

func ExampleAssess() {
	target, err := os.ReadFile("../../profiles/examples/edge.json")
	if err != nil {
		panic(err)
	}
	report, err := traverse.Assess(context.Background(), strings.NewReader(claim), traverse.Options{Targets: [][]byte{target}, Namespace: "demo", Now: now})
	if err != nil {
		panic(err)
	}
	for _, f := range report.Findings {
		if f.Outcome == contract.OutcomeFail {
			fmt.Println(f.RuleID, f.Severity, f.Resource)
		}
	}
	fmt.Println("policy passed:", report.Policy.Passed)
	// Output:
	// KT-STOR-001 blocker PersistentVolumeClaim/demo/data
	// policy passed: false
}

func target(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../profiles/examples/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestAssessAndDiff(t *testing.T) {
	ctx := t.Context()
	run := func(name string) *contract.Report {
		r, err := traverse.Assess(ctx, strings.NewReader(claim), traverse.Options{Targets: [][]byte{target(t, name)}, Namespace: "demo", Now: now})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	edge, cloud := run("edge"), run("cloud")
	if edge.Policy.Passed || !cloud.Policy.Passed {
		t.Errorf("edge passed %v, cloud passed %v", edge.Policy.Passed, cloud.Policy.Passed)
	}
	if _, err := traverse.Diff(edge, edge); err != nil {
		t.Error(err)
	}
	if _, err := traverse.Diff(edge, nil); err == nil {
		t.Error("a missing report was accepted")
	}
	sarif, err := traverse.SARIF(edge)
	if err != nil || !json.Valid(sarif) {
		t.Errorf("SARIF: %v", err)
	}
	for _, content := range [][]byte{traverse.Text(edge), traverse.Markdown(edge), sarif} {
		if !bytes.Contains(content, []byte("KT-STOR-001")) {
			t.Error("a report misses the finding")
		}
	}
}

func TestInvalidArguments(t *testing.T) {
	ctx := t.Context()
	edge := target(t, "edge")
	changed := bytes.Replace(edge, []byte("rancher.io/local-path"), []byte("other.example/csi"), 1)
	if _, err := traverse.Profile(ctx, edge); err != nil {
		t.Error(err)
	}
	if _, err := traverse.Profile(ctx, changed); err == nil {
		t.Error("a changed profile was accepted")
	}
	for name, opts := range map[string]traverse.Options{
		"no target":       {},
		"changed target":  {Targets: [][]byte{changed}},
		"changed source":  {Targets: [][]byte{edge}, Source: changed},
		"unknown setting": {Targets: [][]byte{edge}, FailOn: "sometimes"},
	} {
		if _, err := traverse.Assess(ctx, strings.NewReader(claim), opts); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := traverse.Assess(ctx, nil, traverse.Options{Targets: [][]byte{edge}}); err == nil {
		t.Error("missing manifests were accepted")
	}
}
