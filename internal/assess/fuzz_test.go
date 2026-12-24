package assess_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const everyRule = `
apiVersion: apps/v1
kind: StatefulSet
metadata: {name: db, namespace: demo}
spec:
  serviceName: db
  template:
    metadata: {labels: {app: db}}
    spec:
      nodeName: n
      priorityClassName: high
      runtimeClassName: kata
      serviceAccountName: app
      nodeSelector: {topology.kubernetes.io/zone: a, kubernetes.io/arch: arm64, pool: b}
      resourceClaims: [{name: g, resourceClaimName: a, resourceClaimTemplateName: b}]
      topologySpreadConstraints: [{topologyKey: topology.kubernetes.io/zone, whenUnsatisfiable: DoNotSchedule}]
      affinity: {nodeAffinity: {requiredDuringSchedulingIgnoredDuringExecution: {nodeSelectorTerms: [{matchExpressions: [{key: pool, operator: In, values: [a]}, {key: kubernetes.io/os, operator: In, values: [linux]}]}, {matchFields: [{key: metadata.name, operator: In, values: [n]}]}]}}}
      containers: [{name: a, image: b, resources: {limits: {nvidia.com/gpu: 1}}, env: [{name: X, valueFrom: {secretKeyRef: {name: s, key: k}}}], volumeMounts: [{name: v}, {name: w}, {name: x}], securityContext: {privileged: true}}]
      volumes: [{name: v, awsElasticBlockStore: {volumeID: x}}, {name: w, csi: {driver: d}}, {name: x, ephemeral: {volumeClaimTemplate: {spec: {storageClassName: gp3, accessModes: [ReadWriteMany]}}}}, {name: y, hostPath: {path: /x}}]
  volumeClaimTemplates: [{metadata: {name: data}, spec: {storageClassName: gp3, volumeAttributesClassName: gold, dataSource: {apiGroup: snapshot.storage.k8s.io, kind: VolumeSnapshot, name: s}}}]
---
apiVersion: v1
kind: PersistentVolume
metadata: {name: pv}
spec: {storageClassName: gp3, csi: {driver: ebs.csi.aws.com}, hostPath: {path: /x}}
---
apiVersion: storage.k8s.io/v1
kind: StorageClass
metadata: {name: gp3, annotations: {storageclass.kubernetes.io/is-default-class: "true"}}
provisioner: kubernetes.io/aws-ebs
---
apiVersion: resource.k8s.io/v1
kind: ResourceClaim
metadata: {name: a, namespace: demo}
spec: {devices: {requests: [{name: r, deviceClassName: x, exactly: {deviceClassName: y}, firstAvailable: [{deviceClassName: z}]}]}}
`

func seeds(t testing.TB) []any {
	t.Helper()
	texts := [][]byte{[]byte(everyRule)}
	err := filepath.WalkDir(testkit.Path("testdata", "fixtures"), func(path string, d fs.DirEntry, err error) error {
		if d != nil && d.Name() == "hostile" {
			return fs.SkipDir
		}
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".yaml") {
			return err
		}
		raw, err := os.ReadFile(path)
		texts = append(texts, raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var out []any
	for _, raw := range texts {
		for dec := yaml.NewDecoder(bytes.NewReader(raw)); ; {
			var doc map[string]any
			if err := dec.Decode(&doc); err != nil {
				break
			}
			if doc != nil {
				out = append(out, doc)
			}
		}
	}
	return out
}

func mutate(r *rand.Rand, v any, depth int) any {
	odd := []any{nil, "", "x", "true", 0, -1, 1.5, true, []any{}, []any{nil}, map[string]any{}, map[string]any{"name": 1}, strings.Repeat("a/", 40), "kubernetes.io/os"}
	if depth > 1 && r.Intn(40) == 0 {
		return odd[r.Intn(len(odd))]
	}
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for _, k := range sortedKeys(t) {
			if depth > 1 && r.Intn(60) == 0 {
				continue
			}
			out[k] = mutate(r, t[k], depth+1)
		}
		return out
	case []any:
		out := make([]any, 0, len(t)+1)
		for _, item := range t {
			out = append(out, mutate(r, item, depth+1))
			if r.Intn(20) == 0 {
				out = append(out, item)
			}
		}
		return out
	}
	return v
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func checkSeed(t *testing.T, docs []any, seed int64) bool {
	t.Helper()
	r := rand.New(rand.NewSource(seed))
	var text bytes.Buffer
	for i := range 8 {
		source := docs[r.Intn(len(docs))].(map[string]any)
		if i == 0 {
			source = docs[r.Intn(4)].(map[string]any)
		}
		doc := mutate(r, source, 0).(map[string]any)
		for _, k := range []string{"apiVersion", "kind"} {
			doc[k] = source[k]
		}
		if meta, ok := source["metadata"].(map[string]any); ok {
			kept := maps.Clone(meta)
			if i%2 == 1 {
				kept["name"] = fmt.Sprintf("%v-%d", meta["name"], i)
			}
			doc["metadata"] = kept
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		text.WriteString("---\n")
		text.Write(raw)
		text.WriteString("\n")
	}
	run := func() ([]byte, bool) {
		b, err := input.Load(context.Background(), input.Options{Path: "-", Stdin: bytes.NewReader(text.Bytes())})
		if err != nil {
			return nil, false
		}
		mods := []testkit.Mod{}
		if seed%2 == 0 {
			mods = append(mods, testkit.Cover(contract.SectionCSIDrivers, contract.CoverageForbidden), testkit.Cover(contract.SectionNodePlatforms, contract.CoveragePartial))
		}
		report, err := assess.Run(context.Background(), assess.Options{Bundle: b, Targets: []*profile.Loaded{testkit.Profile(t, mods...)}, Now: testkit.Now, Namespace: "demo"})
		if err != nil {
			var internal *assess.InternalError
			if errors.As(err, &internal) {
				t.Fatalf("seed %d: %v\n%s", seed, err, text.String())
			}
			return nil, false
		}
		if err := schema.Validate(contract.KindReport, report); err != nil {
			t.Fatalf("seed %d: the report does not match its schema: %v\n%s", seed, err, text.String())
		}
		raw, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		return raw, true
	}
	first, ok := run()
	second, _ := run()
	if !bytes.Equal(first, second) {
		t.Fatalf("seed %d: two runs gave different reports\n%s", seed, text.String())
	}
	return ok
}

func TestMalformedObjectsNeverBreakAnAssessment(t *testing.T) {
	docs := seeds(t)
	assessed := 0
	for seed := range int64(300) {
		if checkSeed(t, docs, seed) {
			assessed++
		}
	}
	if assessed < 100 {
		t.Fatalf("only %d of 300 inputs reached the rules", assessed)
	}
}

func FuzzAssess(f *testing.F) {
	docs := seeds(f)
	for seed := range int64(20) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed int64) { checkSeed(t, docs, seed) })
}
