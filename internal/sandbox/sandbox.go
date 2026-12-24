package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	MaxObjects = 200

	Ready     = "ready"
	Rejected  = "rejected"
	NotReady  = "not_ready"
	Created   = "created"
	NotTested = "not_tested"

	Agrees       = "agrees"
	Disagrees    = "disagrees"
	Undetermined = "undetermined"
)

var TrustedImages = []string{
	"registry.k8s.io/pause:3.10",
	"registry.k8s.io/pause:3.10.1",
	"registry.k8s.io/e2e-test-images/agnhost:2.53",
}

type Cluster interface {
	Kubectl(ctx context.Context, stdin []byte, limit int, args ...string) ([]byte, error)
}

type Options struct {
	Bundle   *input.Bundle
	Fixtures *input.Bundle
	Allowed  []string
	Wait     time.Duration
	Interval time.Duration
}

var kinds = map[string]bool{
	"/ConfigMap": true, "/Service": true, "/ServiceAccount": true, "/PersistentVolumeClaim": true, "/Pod": true, "/Namespace": true, "/ReplicationController": true,
	"apps/Deployment": true, "apps/StatefulSet": true, "apps/DaemonSet": true, "apps/ReplicaSet": true, "batch/Job": true, "batch/CronJob": true,
	"networking.k8s.io/Ingress": true, "networking.k8s.io/NetworkPolicy": true, "networking.k8s.io/IngressClass": true, "policy/PodDisruptionBudget": true, "autoscaling/HorizontalPodAutoscaler": true,
	"scheduling.k8s.io/PriorityClass": true, "storage.k8s.io/StorageClass": true,
}

var volumes = map[string]bool{"emptyDir": true, "configMap": true, "secret": true, "persistentVolumeClaim": true, "downwardAPI": true, "projected": true, "ephemeral": true}

func refusal(err error) string {
	text := err.Error()
	for _, known := range []struct{ part, reason string }{
		{"violates PodSecurity", "refused by Pod Security admission"},
		{"denied the request", "refused by an admission webhook or policy"},
		{"denied request", "refused by an admission webhook or policy"},
		{"exceeded quota", "refused by a resource quota"},
		{"no matches for kind", "the API server does not serve this kind"},
		{"is forbidden", "forbidden by the API server"},
		{"is invalid", "invalid for the API server"},
		{"already exists", "an object with this name already exists"},
		{"not found", "a referenced object does not exist"},
	} {
		if strings.Contains(text, known.part) {
			return known.reason
		}
	}
	return "not accepted by the API server"
}

func dangerous(w *graph.Workload) string {
	for _, field := range []string{"hostNetwork", "hostPID", "hostIPC"} {
		if on, _ := input.Bool(w.Spec, field); on {
			return "it uses " + field
		}
	}
	for _, v := range w.Volumes() {
		if _, ok := v.Body["hostPath"]; ok {
			return "it mounts a host path"
		}
		for source := range v.Body {
			if source != "name" && !volumes[source] {
				return "it uses a kind of volume that is not allowed in the sandbox"
			}
		}
	}
	for _, c := range w.Containers {
		if on, _ := input.Bool(c.Body, "securityContext", "privileged"); on {
			return "it has a privileged container"
		}
		if len(input.List(c.Body, "securityContext", "capabilities", "add")) > 0 {
			return "it adds Linux capabilities"
		}
		for _, p := range input.List(c.Body, "ports") {
			if port, ok := input.Int(p, "hostPort"); ok && port > 0 {
				return "it uses a host port"
			}
		}
	}
	return ""
}

func skip(o *input.Object, allowed map[string]bool) string {
	k := o.Canonical()
	if !kinds[k.Group+"/"+k.Kind] {
		return "this kind is not sent to the sandbox"
	}
	if o.Key.Kind == "Namespace" && (strings.HasPrefix(o.Key.Name, "kube-") || o.Key.Name == "default" || o.Key.Name == "local-path-storage") || strings.HasPrefix(o.Key.Namespace, "kube-") {
		return "it belongs to a system namespace"
	}
	if o.Raw == nil || o.Generated() {
		return "it has no fixed name"
	}
	w, ok := graph.WorkloadOf(o)
	if !ok {
		return ""
	}
	if why := dangerous(w); why != "" {
		return why
	}
	for _, c := range w.Containers {
		if image := input.String(c.Body, "image"); !allowed[image] {
			return "the image " + evidence.SafeText(image) + " is not in the list of allowed images"
		}
	}
	return ""
}

func Plan(b *input.Bundle, allowed []string) (send []*input.Object, skipped map[*input.Object]string, err error) {
	set := map[string]bool{}
	for _, image := range append(append([]string{}, TrustedImages...), allowed...) {
		set[image] = true
	}
	skipped = map[*input.Object]string{}
	for _, o := range b.Objects {
		if why := skip(o, set); why != "" {
			skipped[o] = why
			continue
		}
		send = append(send, o)
	}
	if len(send) == 0 {
		return nil, skipped, errors.New("no object can be sent to the sandbox")
	}
	if len(send) > MaxObjects {
		return nil, skipped, fmt.Errorf("the sandbox takes at most %d objects", MaxObjects)
	}
	order := map[string]int{"Namespace": 0, "StorageClass": 1, "PriorityClass": 1, "IngressClass": 1, "ServiceAccount": 2, "ConfigMap": 2, "PersistentVolumeClaim": 3}
	rank := func(o *input.Object) int {
		if n, ok := order[o.Key.Kind]; ok {
			return n
		}
		return 4
	}
	sort.SliceStable(send, func(i, j int) bool { return rank(send[i]) < rank(send[j]) })
	return send, skipped, nil
}

func stopped(ctx context.Context, what string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errors.New(what + ": " + refusal(err))
}

func EnsureNamespaces(ctx context.Context, c Cluster, objects []*input.Object) error {
	seen := map[string]bool{"default": true}
	for _, o := range objects {
		if o.Key.Kind == "Namespace" {
			seen[o.Key.Name] = true
		}
	}
	for _, o := range objects {
		ns := o.Key.Namespace
		if o.Key.Kind == "Namespace" || ns == "" || seen[ns] {
			continue
		}
		seen[ns] = true
		body, err := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": ns}})
		if err != nil {
			return err
		}
		if _, err := c.Kubectl(ctx, body, 1<<20, "apply", "-f", "-"); err != nil {
			return stopped(ctx, "a namespace could not be made in the sandbox", err)
		}
	}
	return nil
}

func send(ctx context.Context, c Cluster, o *input.Object) error {
	body, err := json.Marshal(o.Raw)
	if err != nil {
		return errors.New("the object cannot be encoded")
	}
	args := []string{"create", "-f", "-"}
	if o.Key.Namespace != "" {
		args = append(args, "--namespace", o.Key.Namespace)
	}
	_, err = c.Kubectl(ctx, body, 1<<20, args...)
	return err
}

func Fixtures(ctx context.Context, c Cluster, b *input.Bundle) error {
	if b == nil {
		return nil
	}
	if len(b.Objects) > MaxObjects {
		return fmt.Errorf("the sandbox takes at most %d fixtures", MaxObjects)
	}
	for _, o := range b.Objects {
		if graph.IsWorkload(o) {
			return fmt.Errorf("the fixture %s starts containers; fixtures may only describe capabilities", evidence.SafeText(o.Key.String()))
		}
		if o.Key.Group == "" && o.Key.Kind == "Secret" {
			return fmt.Errorf("the fixture %s is a Secret, and Secrets are never sent", evidence.SafeText(o.Key.String()))
		}
	}
	if err := EnsureNamespaces(ctx, c, b.Objects); err != nil {
		return err
	}
	for _, o := range b.Objects {
		body, err := json.Marshal(o.Raw)
		if err != nil {
			return errors.New("a fixture cannot be encoded")
		}
		if _, err := c.Kubectl(ctx, body, 1<<20, "apply", "-f", "-"); err != nil {
			return stopped(ctx, "the fixture "+evidence.SafeText(o.Key.String())+" was not accepted", err)
		}
	}
	return nil
}

type Observation struct {
	State   string
	Reasons []string
}

func number(body map[string]any, path ...string) int64 {
	n, _ := input.Int(body, path...)
	return n
}

func settled(kind string, o map[string]any) (state string, final bool) {
	wanted := int64(1)
	if n, ok := input.Int(o, "spec", "replicas"); ok {
		wanted = n
	}
	current := number(o, "status", "observedGeneration") >= number(o, "metadata", "generation")
	yes := false
	switch kind {
	case "Deployment":
		yes = current && number(o, "status", "availableReplicas") >= wanted && number(o, "status", "updatedReplicas") >= wanted
	case "StatefulSet", "ReplicaSet", "ReplicationController":
		yes = current && number(o, "status", "readyReplicas") >= wanted
	case "DaemonSet":
		_, seen := input.Int(o, "status", "desiredNumberScheduled")
		yes = current && seen && number(o, "status", "desiredNumberScheduled") > 0 && number(o, "status", "numberReady") >= number(o, "status", "desiredNumberScheduled")
	case "Pod":
		phase := input.String(o, "status", "phase")
		if phase == "Failed" {
			return NotReady, true
		}
		yes = phase == "Succeeded"
		for _, c := range input.List(o, "status", "conditions") {
			yes = yes || input.String(c, "type") == "Ready" && input.String(c, "status") == "True"
		}
	case "Job":
		for _, c := range input.List(o, "status", "conditions") {
			if input.String(c, "status") != "True" {
				continue
			}
			switch input.String(c, "type") {
			case "Complete", "SuccessCriteriaMet":
				yes = true
			case "Failed":
				return NotReady, true
			}
		}
	case "PersistentVolumeClaim":
		yes = input.String(o, "status", "phase") == "Bound"
	default:
		return Created, true
	}
	if yes {
		return Ready, true
	}
	return NotReady, false
}

func observe(ctx context.Context, c Cluster, o *input.Object) (string, bool, error) {
	args := []string{"get", strings.ToLower(o.Key.Kind), o.Key.Name, "-o", "json"}
	if o.Key.Namespace != "" {
		args = append(args, "--namespace", o.Key.Namespace)
	}
	raw, err := c.Kubectl(ctx, nil, 8<<20, args...)
	if err != nil {
		return NotReady, false, err
	}
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil {
		return NotReady, false, errors.New("the sandbox sent an unreadable object")
	}
	state, final := settled(o.Key.Kind, body)
	return state, final, nil
}

func reasons(ctx context.Context, c Cluster, o *input.Object) []string {
	if o.Key.Namespace == "" {
		return nil
	}
	raw, err := c.Kubectl(ctx, nil, 16<<20, "get", "events", "--namespace", o.Key.Namespace, "-o", "json")
	if err != nil {
		return nil
	}
	var list struct {
		Items []struct {
			Type     string `json:"type"`
			Reason   string `json:"reason"`
			Involved struct {
				Kind string `json:"kind"`
				Name string `json:"name"`
			} `json:"involvedObject"`
		} `json:"items"`
	}
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, e := range list.Items {
		if e.Type != "Warning" && e.Reason != "WaitForFirstConsumer" && e.Reason != "ExternalProvisioning" {
			continue
		}
		if e.Involved.Name != o.Key.Name && !strings.HasPrefix(e.Involved.Name, o.Key.Name+"-") {
			continue
		}
		text := evidence.SafeText(e.Involved.Kind + " " + e.Reason)
		if !seen[text] {
			seen[text] = true
			out = append(out, text)
		}
	}
	sort.Strings(out)
	if len(out) > 20 {
		out = out[:20]
	}
	return out
}

func Try(ctx context.Context, c Cluster, objects []*input.Object, opts Options) (map[*input.Object]Observation, error) {
	if opts.Interval <= 0 {
		opts.Interval = 3 * time.Second
	}
	if err := EnsureNamespaces(ctx, c, objects); err != nil {
		return nil, err
	}
	out := map[*input.Object]Observation{}
	var pending []*input.Object
	for _, o := range objects {
		err := send(ctx, c, o)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			out[o] = Observation{State: Rejected, Reasons: []string{refusal(err)}}
			continue
		}
		pending = append(pending, o)
	}
	limit := time.NewTimer(opts.Wait)
	defer limit.Stop()
	for done := false; len(pending) > 0; {
		var open []*input.Object
		for _, o := range pending {
			state, final, err := observe(ctx, c, o)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if final && err == nil {
				out[o] = Observation{State: state}
				continue
			}
			open = append(open, o)
		}
		pending = open
		if done || len(pending) == 0 {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-limit.C:
			done = true
		case <-time.After(opts.Interval):
		}
	}
	for _, o := range pending {
		out[o] = Observation{State: NotReady}
	}
	for o, seen := range out {
		if seen.State == NotReady {
			seen.Reasons = reasons(ctx, c, o)
			out[o] = seen
		}
	}
	return out, ctx.Err()
}

func Predict(r *contract.Report) map[string]contract.OutcomeCounts {
	findings := make(map[string]contract.Finding, len(r.Findings))
	out := map[string]contract.OutcomeCounts{}
	for _, f := range r.Findings {
		findings[f.ID] = f
	}
	for _, c := range r.RootCauses {
		touched := map[string]bool{}
		for _, id := range c.FindingIDs {
			touched[findings[id].Resource.String()] = true
		}
		for _, p := range c.ImpactPaths {
			for _, step := range strings.Split(p, " -> ") {
				touched[step] = true
			}
		}
		for name := range touched {
			n := out[name]
			assess.Count(&n, contract.Finding{Outcome: c.Outcome, Severity: c.Severity})
			out[name] = n
		}
	}
	return out
}

func agreement(predicted, actual string) string {
	good := actual == Ready
	bad := actual == NotReady || actual == Rejected
	switch {
	case predicted == assess.VerdictBlocked && bad, predicted == assess.VerdictNone && good:
		return Agrees
	case predicted == assess.VerdictBlocked && good, predicted == assess.VerdictNone && bad:
		return Disagrees
	}
	return Undetermined
}

func Report(b *input.Bundle, prediction *contract.Report, seen map[*input.Object]Observation, skipped map[*input.Object]string) *contract.SandboxReport {
	r := &contract.SandboxReport{
		SchemaVersion: contract.SchemaVersion, Kind: contract.KindSandbox, Tool: version.Tool(), InputDigest: prediction.Input.Digest, Results: []contract.SandboxResult{},
		Limitations: []string{
			"The sandbox is a small local cluster. It is not the target, and it does not imitate a cloud provider.",
			"Ready means that Kubernetes reported the object as ready within the waiting time. The function of the application was not tested.",
			"Only the reasons of events were recorded, not their messages.",
		},
	}
	predicted := Predict(prediction)
	for _, o := range b.Objects {
		p := assess.Verdict(predicted[evidence.SafeText(o.Key.String())])
		out := contract.SandboxResult{Resource: o.Key, Workload: graph.IsWorkload(o), Predicted: p, Actual: NotTested, Agreement: Undetermined}
		if why, ok := skipped[o]; ok {
			out.Reasons = []string{why}
		} else if s, ok := seen[o]; ok {
			out.Actual, out.Reasons = s.State, s.Reasons
			out.Agreement = agreement(p, s.State)
		}
		switch out.Agreement {
		case Agrees:
			r.Agreements++
		case Disagrees:
			r.Disagreements++
		default:
			r.Undetermined++
		}
		if out.Actual == Rejected || out.Actual == NotReady && out.Workload {
			r.Failed++
		}
		r.Results = append(r.Results, out)
	}
	sort.SliceStable(r.Results, func(i, j int) bool { return r.Results[i].Resource.Identity() < r.Results[j].Resource.Identity() })
	return r
}

func Evidence(r *contract.SandboxReport, b *input.Bundle, id string) (*contract.ExternalEvidence, error) {
	digests := map[string]string{}
	for _, o := range b.Objects {
		d, err := o.Digest()
		if err != nil {
			return nil, err
		}
		digests[o.Key.Identity()] = d
	}
	x := &contract.ExternalEvidence{
		SchemaVersion: contract.SchemaVersion, Kind: contract.KindExternal, ID: id, Producer: contract.ExternalProducer{Name: version.Name + " sandbox", Version: version.Version}, RecordedAt: r.StartedAt,
		Scope:   contract.ExternalScope{Description: "a disposable local kind cluster, which is not the target", KubernetesVersion: r.Cluster.KubernetesVersion, InputDigest: r.InputDigest},
		Results: []contract.ExternalResult{}, Limitations: r.Limitations,
	}
	for _, item := range r.Results {
		if !item.Workload || item.Actual == NotTested {
			continue
		}
		resource := item.Resource
		out := contract.ExternalResult{Type: contract.ExternalWorkload, Resource: &resource, ObjectDigest: digests[item.Resource.Identity()], Outcome: contract.ExternalPassed, Reason: strings.Join(item.Reasons, ", ")}
		switch item.Actual {
		case NotReady, Rejected:
			out.Outcome = contract.ExternalFailed
		case Created:
			out.Outcome, out.Reason = contract.ExternalInconclusive, "the object was created and does not report readiness"
		}
		x.Results = append(x.Results, out)
	}
	if len(x.Results) == 0 {
		return nil, errors.New("no workload was tested, so there is no evidence to write")
	}
	return x, nil
}
