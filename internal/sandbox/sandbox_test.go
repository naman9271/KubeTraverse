package sandbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/sandbox"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const image = "registry.k8s.io/pause:3.10"

func bundle(t *testing.T, manifests string) *input.Bundle {
	t.Helper()
	b, err := input.Load(context.Background(), input.Options{Path: "-", Stdin: strings.NewReader(manifests), Limits: input.DefaultLimits(), RetainRaw: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Normalize("demo"); err != nil {
		t.Fatal(err)
	}
	return b
}

func pod(name, spec string) string {
	return "---\napiVersion: v1\nkind: Pod\nmetadata: {name: " + name + "}\nspec: " + spec + "\n"
}

type fake struct {
	calls   []string
	sent    []string
	states  map[string][]string
	reject  map[string]string
	events  string
	failGet bool
}

func (f *fake) Kubectl(ctx context.Context, stdin []byte, _ int, args ...string) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	f.calls = append(f.calls, strings.Join(args, " "))
	if args[0] == "create" || args[0] == "apply" {
		var o struct {
			Kind     string
			Metadata struct{ Name string }
		}
		if err := json.Unmarshal(stdin, &o); err != nil {
			return nil, err
		}
		name := o.Kind + "/" + o.Metadata.Name
		f.sent = append(f.sent, args[0]+" "+name)
		if why, ok := f.reject[name]; ok {
			return nil, errors.New(why)
		}
		return nil, nil
	}
	if args[1] == "events" {
		return []byte(f.events), nil
	}
	if f.failGet {
		return nil, errors.New("not reachable")
	}
	key := args[1] + "/" + args[2]
	list := f.states[key]
	if len(list) == 0 {
		return []byte(`{}`), nil
	}
	if len(list) > 1 {
		f.states[key] = list[1:]
	}
	return []byte(list[0]), nil
}

func TestPlanSendsOnlySafeObjects(t *testing.T) {
	ok := "{containers: [{name: a, image: '" + image + "'}]}"
	cases := []struct{ name, manifest, why string }{
		{"a trusted image", pod("a", ok), ""},
		{"a named image", pod("a", "{containers: [{name: a, image: 'nginx:1.29'}]}"), ""},
		{"another tag", pod("a", "{containers: [{name: a, image: 'nginx:1.28'}]}"), "not in the list"},
		{"an init container", pod("a", "{initContainers: [{name: i, image: evil}], containers: [{name: a, image: '"+image+"'}]}"), "not in the list"},
		{"host network", pod("a", "{hostNetwork: true, containers: [{name: a, image: '"+image+"'}]}"), "hostNetwork"},
		{"host processes", pod("a", "{hostPID: true, containers: [{name: a, image: '"+image+"'}]}"), "hostPID"},
		{"a host path", pod("a", "{volumes: [{name: v, hostPath: {path: /}}], containers: [{name: a, image: '"+image+"'}]}"), "host path"},
		{"a privileged container", pod("a", "{containers: [{name: a, image: '"+image+"', securityContext: {privileged: true}}]}"), "privileged"},
		{"more capabilities", pod("a", "{containers: [{name: a, image: '"+image+"', securityContext: {capabilities: {add: [SYS_ADMIN]}}}]}"), "capabilities"},
		{"a host port", pod("a", "{containers: [{name: a, image: '"+image+"', ports: [{containerPort: 1, hostPort: 80}]}]}"), "host port"},
		{"an NFS volume", pod("a", "{volumes: [{name: v, nfs: {server: 10.0.0.1, path: /}}], containers: [{name: a, image: '"+image+"'}]}"), "kind of volume"},
		{"a CSI volume", pod("a", "{volumes: [{name: v, csi: {driver: x}}], containers: [{name: a, image: '"+image+"'}]}"), "kind of volume"},
		{"a config volume", pod("a", "{volumes: [{name: v, configMap: {name: x}}], containers: [{name: a, image: '"+image+"'}]}"), ""},
		{"a secret", "apiVersion: v1\nkind: Secret\nmetadata: {name: a}\n", "not sent"},
		{"a role", "apiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRoleBinding\nmetadata: {name: a}\nroleRef: {kind: ClusterRole, name: x, apiGroup: rbac.authorization.k8s.io}\n", "not sent"},
		{"a custom object", "apiVersion: example.io/v1\nkind: Pod\nmetadata: {name: a, namespace: demo}\n", "not sent"},
		{"a system namespace", "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a, namespace: kube-system}\n", "system namespace"},
		{"a generated name", "apiVersion: v1\nkind: ConfigMap\nmetadata: {generateName: a}\n", "no fixed name"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := bundle(t, c.manifest)
			send, skipped, err := sandbox.Plan(b, []string{"nginx:1.29"})
			if c.why == "" {
				if err != nil || len(send) != 1 {
					t.Fatalf("not sent: %v %v", err, skipped)
				}
				return
			}
			if err == nil || len(send) != 0 || !strings.Contains(skipped[b.Objects[0]], c.why) {
				t.Fatalf("want %q, got %v %v", c.why, err, skipped)
			}
		})
	}
	many := strings.Builder{}
	for i := range sandbox.MaxObjects + 1 {
		many.WriteString("---\napiVersion: v1\nkind: ConfigMap\nmetadata: {name: c" + string(rune('a'+i%26)) + strings.Repeat("x", i/26) + "}\n")
	}
	if _, _, err := sandbox.Plan(bundle(t, many.String()), nil); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Errorf("the number of objects is not limited: %v", err)
	}
}

func TestFixtures(t *testing.T) {
	ctx := context.Background()
	if err := sandbox.Fixtures(ctx, &fake{}, nil); err != nil {
		t.Fatal(err)
	}
	class := "apiVersion: storage.k8s.io/v1\nkind: StorageClass\nmetadata: {name: gp2}\nprovisioner: x\n"
	f := &fake{}
	if err := sandbox.Fixtures(ctx, f, bundle(t, class+"---\napiVersion: v1\nkind: ConfigMap\nmetadata: {name: a}\n")); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.sent, ","); got != "apply Namespace/demo,apply StorageClass/gp2,apply ConfigMap/a" {
		t.Errorf("sent %s", got)
	}
	f = &fake{}
	if err := sandbox.Fixtures(ctx, f, bundle(t, "apiVersion: v1\nkind: Secret\nmetadata: {name: a}\nstringData: {k: v}\n")); err == nil || len(f.sent) != 0 {
		t.Errorf("a Secret was accepted as a fixture: %v", err)
	}
	f = &fake{}
	if err := sandbox.Fixtures(ctx, f, bundle(t, pod("a", "{containers: [{name: a, image: x}]}"))); err == nil || len(f.sent) != 0 {
		t.Errorf("a fixture with a container was accepted: %v", err)
	}
	if err := sandbox.Fixtures(ctx, &fake{reject: map[string]string{"StorageClass/gp2": "bad"}}, bundle(t, class)); err == nil || !strings.Contains(err.Error(), "not accepted") {
		t.Errorf("a rejected fixture: %v", err)
	}
	if err := sandbox.Fixtures(ctx, &fake{reject: map[string]string{"Namespace/demo": "bad"}}, bundle(t, "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a}\n")); err == nil {
		t.Error("a rejected namespace is not reported")
	}
}

const app = `apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: data}
spec: {storageClassName: gp2, accessModes: [ReadWriteOnce], resources: {requests: {storage: 1Gi}}}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: db}
spec: {selector: {matchLabels: {a: b}}, template: {metadata: {labels: {a: b}}, spec: {volumes: [{name: v, persistentVolumeClaim: {claimName: data}}], containers: [{name: a, image: "registry.k8s.io/pause:3.10"}]}}}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: web}
spec: {selector: {matchLabels: {a: c}}, template: {metadata: {labels: {a: c}}, spec: {containers: [{name: a, image: "registry.k8s.io/pause:3.10"}]}}}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: bad}
spec: {selector: {matchLabels: {a: d}}, template: {metadata: {labels: {a: d}}, spec: {containers: [{name: a, image: other}]}}}
---
apiVersion: batch/v1
kind: CronJob
metadata: {name: later}
spec: {schedule: "* * * * *", jobTemplate: {spec: {template: {spec: {restartPolicy: Never, containers: [{name: a, image: "registry.k8s.io/pause:3.10"}]}}}}}
---
apiVersion: v1
kind: Pod
metadata: {name: refused}
spec: {containers: [{name: a, image: "registry.k8s.io/pause:3.10"}]}
`

func TestPredictionIsCompared(t *testing.T) {
	b := bundle(t, app)
	r, err := assess.Run(context.Background(), assess.Options{Bundle: b, Targets: []*profile.Loaded{testkit.Profile(t)}, Namespace: "demo", Now: testkit.Now})
	if err != nil {
		t.Fatal(err)
	}
	send, skipped, err := sandbox.Plan(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{
		states: map[string][]string{
			"deployment/web": {`{"metadata":{"generation":2},"status":{"observedGeneration":1,"availableReplicas":1,"updatedReplicas":1}}`, `{"metadata":{"generation":2},"status":{"observedGeneration":2,"availableReplicas":1,"updatedReplicas":1}}`},
		},
		reject: map[string]string{"Pod/refused": "forbidden: a rule"},
		events: `{"items":[{"type":"Warning","reason":"FailedScheduling","message":"secret text","involvedObject":{"kind":"Pod","name":"db-1"}},{"type":"Warning","reason":"FailedScheduling","involvedObject":{"kind":"Pod","name":"db-1"}},{"type":"Normal","reason":"Pulled","involvedObject":{"kind":"Pod","name":"db-1"}},{"type":"Warning","reason":"Other","involvedObject":{"kind":"Pod","name":"dbx"}}]}`,
	}
	seen, err := sandbox.Try(context.Background(), f, send, sandbox.Options{Wait: 40 * time.Millisecond, Interval: 5 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if f.sent[0] != "apply Namespace/demo" || f.sent[1] != "create PersistentVolumeClaim/data" {
		t.Errorf("order %v", f.sent)
	}
	out := sandbox.Report(b, r, seen, skipped)
	out.StartedAt = testkit.Collected
	out.Cluster = contract.SandboxCluster{Provider: "kind", Name: "x", KubernetesVersion: "v1.37.0", ProfileDigest: r.Targets[0].ProfileDigest}
	if err := schema.Validate(contract.KindSandbox, out); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"data": "blocked not_ready agrees", "db": "blocked not_ready agrees", "web": "ready", "bad": "not_tested undetermined", "later": "created undetermined", "refused": "rejected"}
	for _, x := range out.Results {
		if got := x.Predicted + " " + x.Actual + " " + x.Agreement; !strings.Contains(got, want[x.Resource.Name]) {
			t.Errorf("%s: want %q, got %q", x.Resource.Name, want[x.Resource.Name], got)
		}
		if x.Resource.Name == "db" && strings.Join(x.Reasons, ",") != "Pod FailedScheduling" {
			t.Errorf("reasons %v", x.Reasons)
		}
		if strings.Contains(strings.Join(x.Reasons, ""), "secret text") {
			t.Error("the message of an event was recorded")
		}
	}
	if out.Failed != 2 {
		t.Errorf("failed %d", out.Failed)
	}
	x, err := sandbox.Evidence(out, b, "sandbox")
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(contract.KindExternal, x); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, item := range x.Results {
		got = append(got, item.Resource.Name+"="+string(item.Outcome))
	}
	if s := strings.Join(got, ","); s != "db=failed,web=passed,later=inconclusive,refused=failed" {
		t.Errorf("evidence %s", s)
	}
	out.Results = nil
	if _, err := sandbox.Evidence(out, b, "sandbox"); err == nil {
		t.Error("evidence without results was written")
	}
}

func TestStates(t *testing.T) {
	cases := []struct{ name, manifest, status, want string }{
		{"a ready Pod", pod("a", "{containers: [{name: a, image: '"+image+"'}]}"), `{"status":{"phase":"Running","conditions":[{"type":"Ready","status":"True"}]}}`, sandbox.Ready},
		{"a running Pod that is not ready", pod("a", "{containers: [{name: a, image: '"+image+"'}]}"), `{"status":{"phase":"Running","conditions":[{"type":"Ready","status":"False"}]}}`, sandbox.NotReady},
		{"a finished Pod", pod("a", "{containers: [{name: a, image: '"+image+"'}]}"), `{"status":{"phase":"Succeeded"}}`, sandbox.Ready},
		{"a failed Pod", pod("a", "{containers: [{name: a, image: '"+image+"'}]}"), `{"status":{"phase":"Failed"}}`, sandbox.NotReady},
		{"a claim", "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: a}\nspec: {}\n", `{"status":{"phase":"Bound"}}`, sandbox.Ready},
		{"a pending claim", "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: a}\nspec: {}\n", `{"status":{"phase":"Pending"}}`, sandbox.NotReady},
		{"a complete Job", workload("batch/v1", "Job", ""), `{"status":{"conditions":[{"type":"Complete","status":"True"}]}}`, sandbox.Ready},
		{"a failed Job", workload("batch/v1", "Job", ""), `{"status":{"conditions":[{"type":"Complete","status":"False"},{"type":"Failed","status":"True"}]}}`, sandbox.NotReady},
		{"a StatefulSet", workload("apps/v1", "StatefulSet", ""), `{"spec":{"replicas":2},"status":{"readyReplicas":2}}`, sandbox.Ready},
		{"half a StatefulSet", workload("apps/v1", "StatefulSet", ""), `{"spec":{"replicas":2},"status":{"readyReplicas":1}}`, sandbox.NotReady},
		{"a DaemonSet", workload("apps/v1", "DaemonSet", ""), `{"status":{"desiredNumberScheduled":1,"numberReady":1}}`, sandbox.Ready},
		{"a DaemonSet without nodes", workload("apps/v1", "DaemonSet", ""), `{"status":{"desiredNumberScheduled":0,"numberReady":0}}`, sandbox.NotReady},
		{"a Service", "apiVersion: v1\nkind: Service\nmetadata: {name: a}\n", `{}`, sandbox.Created},
		{"an unreadable answer", "apiVersion: v1\nkind: Service\nmetadata: {name: a}\n", `x`, sandbox.NotReady},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := bundle(t, c.manifest)
			o := b.Objects[0]
			f := &fake{states: map[string][]string{strings.ToLower(o.Key.Kind) + "/a": {c.status}}, events: "x"}
			seen, err := sandbox.Try(context.Background(), f, b.Objects, sandbox.Options{Wait: time.Millisecond, Interval: time.Microsecond})
			if err != nil || seen[o].State != c.want {
				t.Fatalf("want %s, got %+v %v", c.want, seen[o], err)
			}
		})
	}
}

func workload(version, kind, extra string) string {
	return "apiVersion: " + version + "\nkind: " + kind + "\nmetadata: {name: a}\nspec: {" + extra + "template: {spec: {containers: [{name: a, image: '" + image + "'}]}}}\n"
}

func TestCancellation(t *testing.T) {
	b := bundle(t, pod("a", "{containers: [{name: a, image: '"+image+"'}]}"))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := sandbox.Try(ctx, &fake{failGet: true}, b.Objects, sandbox.Options{Wait: time.Minute}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want a deadline, got %v", err)
	}
}
