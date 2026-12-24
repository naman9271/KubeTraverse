package admission_test

import (
	"encoding/json"
	"math/rand/v2"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	psa "k8s.io/pod-security-admission/api"
	"k8s.io/pod-security-admission/policy"

	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/rules/admission"
	"github.com/naman9271/kubetraverse/internal/testkit"
)

type object = map[string]any

type generator struct{ *rand.Rand }

func (g generator) maybe(m object, key string, odds float64, values ...any) {
	if g.Float64() < odds {
		m[key] = values[g.IntN(len(values))]
	}
}

func list(items ...any) []any { return items }

func (g generator) security(pod bool) object {
	m := object{}
	g.maybe(m, "runAsNonRoot", 0.7, true, true, true, false)
	g.maybe(m, "runAsUser", 0.3, 0, 1000, 1000)
	g.maybe(m, "seccompProfile", 0.6, object{"type": "RuntimeDefault"}, object{"type": "RuntimeDefault"}, object{"type": "Localhost", "localhostProfile": "x"}, object{"type": "Unconfined"})
	g.maybe(m, "seLinuxOptions", 0.1, object{"type": "container_t"}, object{"type": "container_engine_t"}, object{"type": "spc_t"}, object{"user": "u"}, object{"level": "s0"}, object{"role": "r"})
	g.maybe(m, "appArmorProfile", 0.1, object{"type": "RuntimeDefault"}, object{"type": "Unconfined"}, object{"type": "Localhost", "localhostProfile": "x"})
	g.maybe(m, "windowsOptions", 0.05, object{"hostProcess": true}, object{"hostProcess": false}, object{})
	if pod {
		if g.Float64() < 0.15 {
			names := []string{"kernel.shm_rmid_forced", "net.ipv4.ip_local_reserved_ports", "net.ipv4.tcp_keepalive_time", "net.ipv4.tcp_fin_timeout", "net.ipv4.tcp_rmem", "net.ipv4.tcp_wmem", "net.ipv4.tcp_slow_start_after_idle", "net.ipv4.tcp_notsent_lowat", "kernel.msgmax"}
			m["sysctls"] = list(object{"name": names[g.IntN(len(names))], "value": "1"})
		}
		return m
	}
	g.maybe(m, "allowPrivilegeEscalation", 0.9, false, false, false, false, true)
	g.maybe(m, "capabilities", 0.9, object{"drop": list("ALL")}, object{"drop": list("ALL")}, object{"drop": list("ALL")}, object{"drop": list("ALL"), "add": list("NET_BIND_SERVICE")}, object{"add": list("CHOWN")}, object{"add": list("NET_ADMIN")}, object{"drop": list("KILL")})
	g.maybe(m, "privileged", 0.05, true, false)
	g.maybe(m, "procMount", 0.1, "Default", "Unmasked")
	g.maybe(m, "cgroupOptions", 0.05, object{"mountMode": "ReadOnly"}, object{"mountMode": "Writable"}, object{})
	return m
}

func (g generator) container(name string) object {
	c := object{"name": name, "image": "x"}
	if g.Float64() < 0.95 {
		c["securityContext"] = g.security(false)
	}
	g.maybe(c, "ports", 0.1, list(object{"containerPort": 80}), list(object{"containerPort": 80, "hostPort": 80}), list(object{"containerPort": 80, "hostPort": 0}))
	probe := []any{object{"httpGet": object{"port": 80}}, object{"httpGet": object{"port": 80, "host": "h"}}, object{"tcpSocket": object{"port": 80, "host": "h"}}, object{"tcpSocket": object{"port": 80}}}
	g.maybe(c, "livenessProbe", 0.05, probe...)
	g.maybe(c, "readinessProbe", 0.05, probe...)
	g.maybe(c, "startupProbe", 0.05, probe...)
	g.maybe(c, "lifecycle", 0.05, object{"postStart": probe[1]}, object{"preStop": probe[2]}, object{"preStop": probe[0]})
	return c
}

func (g generator) pod() (metadata, spec object) {
	spec = object{"containers": list(g.container("a"))}
	if g.Float64() < 0.3 {
		spec["containers"] = append(spec["containers"].([]any), g.container("b"))
	}
	if g.Float64() < 0.2 {
		spec["initContainers"] = list(g.container("i"))
	}
	if g.Float64() < 0.05 {
		spec["ephemeralContainers"] = list(g.container("e"))
	}
	if g.Float64() < 0.8 {
		spec["securityContext"] = g.security(true)
	}
	g.maybe(spec, "hostNetwork", 0.05, true, false)
	g.maybe(spec, "hostPID", 0.05, true, false)
	g.maybe(spec, "hostIPC", 0.05, true, false)
	g.maybe(spec, "hostUsers", 0.2, true, false)
	g.maybe(spec, "os", 0.1, object{"name": "windows"}, object{"name": "linux"})
	if g.Float64() < 0.2 {
		sources := []object{
			{"configMap": object{"name": "x"}}, {"csi": object{"driver": "x"}}, {"downwardAPI": object{}}, {"emptyDir": object{}}, {"ephemeral": object{}},
			{"persistentVolumeClaim": object{"claimName": "x"}}, {"projected": object{}}, {"secret": object{"secretName": "x"}}, {"hostPath": object{"path": "/"}},
			{"nfs": object{"server": "x", "path": "/"}}, {"image": object{"reference": "x"}}, {"iscsi": object{"targetPortal": "x", "iqn": "x", "lun": 0}},
		}
		v := object{"name": "v"}
		for k, s := range sources[g.IntN(len(sources))] {
			v[k] = s
		}
		spec["volumes"] = list(v)
	}
	metadata = object{"name": "p"}
	if g.Float64() < 0.08 {
		values := []string{"runtime/default", "localhost/x", "unconfined", ""}
		metadata["annotations"] = object{"container.apparmor.security.beta.kubernetes.io/a": values[g.IntN(len(values))]}
	}
	return metadata, spec
}

func TestPodSecurityMatchesTheOfficialLibrary(t *testing.T) {
	evaluator, err := policy.NewEvaluator(policy.DefaultChecks(), nil)
	if err != nil {
		t.Fatal(err)
	}
	g := generator{rand.New(rand.NewPCG(1, 2))}
	rounds := 20000
	if testing.Short() {
		rounds = 2000
	}
	allowed, denied := 0, 0
	for i := range rounds {
		metadata, spec := g.pod()
		raw, err := json.Marshal(object{"apiVersion": "v1", "kind": "Pod", "metadata": metadata, "spec": spec})
		if err != nil {
			t.Fatal(err)
		}
		var official struct {
			Metadata metav1.ObjectMeta `json:"metadata"`
			Spec     corev1.PodSpec    `json:"spec"`
		}
		if err := json.Unmarshal(raw, &official); err != nil {
			t.Fatal(err)
		}
		b := testkit.Bundle(t, string(raw))
		if err := b.Normalize("demo"); err != nil {
			t.Fatal(err)
		}
		w := graph.Build(b).Workloads[0]
		minor := 19 + i%20
		for _, level := range []admission.Level{admission.Baseline, admission.Restricted} {
			lv := psa.LevelVersion{Level: psa.Level(level), Version: psa.MajorMinorVersion(1, minor)}
			want := policy.AggregateCheckResults(evaluator.EvaluatePod(lv, &official.Metadata, &official.Spec))
			got := admission.Violations(w, level, minor)
			if want.Allowed != (len(got) == 0) {
				t.Fatalf("round %d, %s v1.%d: official allowed=%v (%s), ours %v\n%s", i, level, minor, want.Allowed, want.ForbiddenDetail(), got, raw)
			}
			if want.Allowed {
				allowed++
			} else {
				denied++
			}
		}
	}
	if allowed < rounds/20 || denied < rounds/20 {
		t.Fatalf("generator is unbalanced: %d allowed, %d denied", allowed, denied)
	}
	t.Logf("compared %d verdicts: %d allowed, %d denied", allowed+denied, allowed, denied)
}

func TestLatestMinorFollowsTheLibrary(t *testing.T) {
	if admission.LatestMinor < 37 {
		t.Fatalf("latest minor %d is behind the tested Kubernetes release", admission.LatestMinor)
	}
}
