package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"sort"
	"strings"
	"time"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/report"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/internal/rules/catalog"
)

const unit = `apiVersion: apps/v1
kind: Deployment
metadata: {name: app-%[1]d}
spec:
  selector: {matchLabels: {app: app-%[1]d}}
  template:
    metadata: {labels: {app: app-%[1]d}}
    spec:
      containers: [{name: app, image: "registry.example.test/app:1", envFrom: [{configMapRef: {name: settings-%[1]d}}]}]
      volumes: [{name: data, persistentVolumeClaim: {claimName: data-%[1]d}}]
---
apiVersion: v1
kind: Service
metadata: {name: app-%[1]d}
spec: {selector: {app: app-%[1]d}, ports: [{port: 80}]}
---
apiVersion: v1
kind: ConfigMap
metadata: {name: settings-%[1]d}
data: {key: value}
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: data-%[1]d}
spec: {accessModes: [ReadWriteOnce], storageClassName: %[2]s, resources: {requests: {storage: 1Gi}}}
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata: {name: app-%[1]d}
spec: {ingressClassName: traefik, rules: [{http: {paths: [{path: /, pathType: Prefix, backend: {service: {name: app-%[1]d, port: {number: 80}}}}]}}]}
`

func bundle(objects int) []byte {
	var b bytes.Buffer
	for i := range objects / 5 {
		if i > 0 {
			b.WriteString("---\n")
		}
		class := "local-path"
		if i%10 == 0 {
			class = "absent"
		}
		_, _ = fmt.Fprintf(&b, unit, i, class)
	}
	return b.Bytes()
}

type sample struct {
	parse, graph, rules, assess, json, sarif, total time.Duration
	allocated                                       uint64
}

func must(err error) {
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func load(raw []byte) *input.Bundle {
	b, err := input.Load(context.Background(), input.Options{Path: "-", Stdin: bytes.NewReader(raw), Limits: input.DefaultLimits()})
	must(err)
	return b
}

func measure(raw []byte, target *profile.Loaded, now time.Time) (sample, int, int) {
	var s sample
	var before, after runtime.MemStats
	runtime.GC()

	single := load(raw)
	t := facts.New(target.Profile, now, 0)
	must(single.Normalize("demo", t.Resolver()))
	clock := time.Now()
	g := graph.Build(single)
	s.graph = time.Since(clock)
	rc := &rules.Context{Graph: g, Target: t}
	clock = time.Now()
	for _, r := range catalog.All() {
		if !r.NeedsSource && !r.NeedsDryRun {
			r.Evaluate(rc)
		}
	}
	s.rules = time.Since(clock)

	runtime.GC()
	runtime.ReadMemStats(&before)
	begin := time.Now()
	b := load(raw)
	s.parse = time.Since(begin)
	clock = time.Now()
	r, err := assess.Run(context.Background(), assess.Options{Bundle: b, Targets: []*profile.Loaded{target}, Namespace: "demo", Now: now})
	must(err)
	s.assess = time.Since(clock)
	clock = time.Now()
	encoded, err := output.JSON(r)
	must(err)
	s.json = time.Since(clock)
	s.total = time.Since(begin)
	runtime.ReadMemStats(&after)
	s.allocated = after.TotalAlloc - before.TotalAlloc
	clock = time.Now()
	_, err = output.JSON(report.SARIF(r, catalog.All()))
	must(err)
	s.sarif = time.Since(clock)
	return s, len(r.Findings), len(encoded)
}

type spread struct {
	Median string `json:"median"`
	Min    string `json:"min"`
	Max    string `json:"max"`
}

func summarise(list []sample, pick func(sample) time.Duration) spread {
	values := make([]time.Duration, len(list))
	for i, s := range list {
		values[i] = pick(s)
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	round := func(d time.Duration) string { return d.Round(10 * time.Microsecond).String() }
	return spread{round(values[len(values)/2]), round(values[0]), round(values[len(values)-1])}
}

type row struct {
	Objects        int               `json:"objects"`
	InputBytes     int               `json:"inputBytes"`
	Findings       int               `json:"findings"`
	ReportBytes    int               `json:"reportBytes"`
	Runs           int               `json:"runs"`
	Phases         map[string]spread `json:"phases"`
	AllocatedBytes uint64            `json:"allocatedBytesMedian"`
}

func main() {
	target := flag.String("target", "testdata/profiles/k3s-1.37.json", "profile to assess against")
	runs := flag.Int("runs", 7, "measured runs per size")
	generate := flag.Int("generate", 0, "print a bundle with this many objects and exit")
	cpu := flag.String("cpuprofile", "", "write a CPU profile of the largest size")
	heap := flag.String("memprofile", "", "write an allocation profile")
	flag.Parse()
	if *generate > 0 {
		_, err := os.Stdout.Write(bundle(*generate))
		must(err)
		return
	}
	l, err := profile.Load(context.Background(), *target)
	must(err)
	collected, err := time.Parse(time.RFC3339, l.Profile.CollectedAt)
	must(err)
	now := collected.Add(time.Hour)
	out := struct {
		GoVersion string `json:"goVersion"`
		OS        string `json:"os"`
		Arch      string `json:"arch"`
		CPU       string `json:"cpu"`
		CPUs      int    `json:"cpus"`
		Results   []row  `json:"results"`
	}{GoVersion: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH, CPU: processor(), CPUs: runtime.NumCPU()}
	for _, size := range []int{100, 1000, 10000} {
		raw := bundle(size)
		measure(raw, l, now)
		if size == 10000 && *cpu != "" {
			f, err := os.Create(*cpu)
			must(err)
			must(pprof.StartCPUProfile(f))
			defer pprof.StopCPUProfile()
		}
		r := row{Objects: size, InputBytes: len(raw), Runs: *runs}
		list := make([]sample, *runs)
		for i := range list {
			list[i], r.Findings, r.ReportBytes = measure(raw, l, now)
		}
		r.Phases = map[string]spread{
			"parse":    summarise(list, func(s sample) time.Duration { return s.parse }),
			"graph":    summarise(list, func(s sample) time.Duration { return s.graph }),
			"rules":    summarise(list, func(s sample) time.Duration { return s.rules }),
			"assess":   summarise(list, func(s sample) time.Duration { return s.assess }),
			"json":     summarise(list, func(s sample) time.Duration { return s.json }),
			"sarif":    summarise(list, func(s sample) time.Duration { return s.sarif }),
			"endToEnd": summarise(list, func(s sample) time.Duration { return s.total }),
		}
		sort.Slice(list, func(i, j int) bool { return list[i].allocated < list[j].allocated })
		r.AllocatedBytes = list[len(list)/2].allocated
		out.Results = append(out.Results, r)
	}
	if *heap != "" {
		f, err := os.Create(*heap)
		must(err)
		must(pprof.Lookup("allocs").WriteTo(f, 0))
		must(f.Close())
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	must(enc.Encode(out))
}

func processor() string {
	raw, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return "unknown"
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if name, value, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(name) == "model name" {
			return strings.TrimSpace(value)
		}
	}
	return "unknown"
}
