package compute_test

import (
	"testing"

	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func groups(items ...contract.NodeGroup) testkit.Mod {
	return func(p *contract.Profile) {
		for i := range items {
			if items[i].OS == "" {
				items[i].OS, items[i].Architecture = "linux", "amd64"
			}
			if items[i].CPUMillis == 0 {
				items[i].CPUMillis, items[i].MemoryMiB = 4000, 8192
			}
		}
		p.Capabilities.NodePlatforms.Value.Groups = items
	}
}

func truncated(p *contract.Profile) { p.Capabilities.NodePlatforms.Value.GroupsTruncated = true }

func TestTaints(t *testing.T) {
	gpu := contract.NodeGroup{Taints: []contract.Taint{{Key: "gpu", Value: "yes", Effect: "NoSchedule"}}}
	numbered := contract.NodeGroup{Taints: []contract.Taint{{Key: "level", Value: "3", Effect: "NoSchedule"}}}
	tolerate := func(text string) string { return pod("tolerations: ["+text+"], ", "") }
	testkit.Run(t, "KT-COMP-006", []testkit.Case{
		{Name: "groups not collected", Manifests: pod("", ""), Want: "none"},
		{Name: "bound Pod", Manifests: pod("nodeName: a, ", ""), Profile: []testkit.Mod{groups(gpu)}, Want: "none"},
		{Name: "open node", Manifests: pod("", ""), Profile: []testkit.Mod{groups(gpu, contract.NodeGroup{})}, Want: "pass"},
		{Name: "only tainted nodes", Manifests: pod("", ""), Profile: []testkit.Mod{groups(gpu)}, Want: "fail/warning", Contains: "gpu=yes:NoSchedule"},
		{Name: "equal toleration", Manifests: tolerate("{key: gpu, value: \"yes\"}"), Profile: []testkit.Mod{groups(gpu)}, Want: "pass"},
		{Name: "toleration for another value", Manifests: tolerate("{key: gpu, value: \"no\"}"), Profile: []testkit.Mod{groups(gpu)}, Want: "fail/warning"},
		{Name: "toleration for another effect", Manifests: tolerate("{key: gpu, operator: Exists, effect: NoExecute}"), Profile: []testkit.Mod{groups(gpu)}, Want: "fail/warning"},
		{Name: "toleration for the key", Manifests: tolerate("{key: gpu, operator: Exists}"), Profile: []testkit.Mod{groups(gpu)}, Want: "pass"},
		{Name: "toleration for everything", Manifests: tolerate("{operator: Exists}"), Profile: []testkit.Mod{groups(gpu)}, Want: "pass"},
		{Name: "numeric toleration", Manifests: tolerate("{key: level, operator: Gt, value: \"2\"}"), Profile: []testkit.Mod{groups(numbered)}, Want: "unknown/information"},
		{Name: "selected node is tainted", Manifests: pod("nodeSelector: {kubernetes.io/arch: arm64}, ", ""), Profile: []testkit.Mod{groups(contract.NodeGroup{}, contract.NodeGroup{OS: "linux", Architecture: "arm64", Taints: gpu.Taints})}, Want: "fail/warning", Contains: "gpu"},
		{Name: "no group meets all constraints", Manifests: pod("nodeSelector: {kubernetes.io/arch: arm64, topology.kubernetes.io/zone: a}, ", ""), Profile: []testkit.Mod{groups(contract.NodeGroup{Zone: "a"}, contract.NodeGroup{OS: "linux", Architecture: "arm64", Zone: "b"})}, Want: "fail/warning", Contains: "together"},
		{Name: "label not collected", Manifests: pod("nodeSelector: {pool: blue}, ", ""), Profile: []testkit.Mod{groups(contract.NodeGroup{})}, Want: "unknown/information"},
		{Name: "truncated inventory", Manifests: pod("", ""), Profile: []testkit.Mod{groups(gpu), truncated}, Want: "unknown/warning"},
		{Name: "nodes forbidden", Manifests: pod("", ""), Profile: []testkit.Mod{testkit.Cover(contract.SectionNodePlatforms, contract.CoverageForbidden)}, Want: "unknown/warning"},
	})
}

func TestSizes(t *testing.T) {
	small := groups(contract.NodeGroup{CPUMillis: 2000, MemoryMiB: 4096})
	need := func(cpu, memory string) string {
		return pod("", ", resources: {requests: {cpu: "+cpu+", memory: "+memory+"}}")
	}
	sidecar := "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {initContainers: [{name: side, image: x, restartPolicy: Always, resources: {requests: {cpu: 1500m}}}, {name: once, image: x, resources: {requests: {cpu: 1}}}], containers: [{name: main, image: x, resources: {requests: {cpu: 100m}}}]}\n"
	setup := "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {initContainers: [{name: once, image: x, resources: {requests: {cpu: 1500m}}}], containers: [{name: main, image: x, resources: {requests: {cpu: 1500m}}}]}\n"
	testkit.Run(t, "KT-COMP-007", []testkit.Case{
		{Name: "no requests", Manifests: pod("", ""), Profile: []testkit.Mod{small}, Want: "none"},
		{Name: "groups not collected", Manifests: need("1", "1Gi"), Want: "none"},
		{Name: "fits", Manifests: need("2", "4Gi"), Profile: []testkit.Mod{small}, Want: "pass", Contains: "2000m CPU and 4096 MiB"},
		{Name: "too much CPU", Manifests: need("2500m", "1Gi"), Profile: []testkit.Mod{small}, Want: "fail/warning"},
		{Name: "too much memory", Manifests: need("1", "5Gi"), Profile: []testkit.Mod{small}, Want: "fail/warning"},
		{Name: "no single group is large enough", Manifests: need("4", "16Gi"), Profile: []testkit.Mod{groups(contract.NodeGroup{CPUMillis: 8000, MemoryMiB: 8192}, contract.NodeGroup{CPUMillis: 2000, MemoryMiB: 32768})}, Want: "fail/warning"},
		{Name: "limits count as requests", Manifests: pod("", ", resources: {limits: {cpu: 3}}"), Profile: []testkit.Mod{small}, Want: "fail/warning"},
		{Name: "sidecar and init container together", Manifests: sidecar, Profile: []testkit.Mod{small}, Want: "fail/warning", Contains: "2500m"},
		{Name: "init container alone", Manifests: setup, Profile: []testkit.Mod{small}, Want: "pass", Contains: "1500m"},
		{Name: "runtime overhead", Manifests: pod("overhead: {cpu: 1500m}, ", ", resources: {requests: {cpu: 1}}"), Profile: []testkit.Mod{small}, Want: "fail/warning", Contains: "2500m"},
		{Name: "Pod-level request", Manifests: pod("resources: {requests: {cpu: 3}}, ", ""), Profile: []testkit.Mod{small}, Want: "fail/warning"},
		{Name: "sum beyond every node", Manifests: "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: a, image: x, resources: {requests: {memory: 8Ei}}}, {name: b, image: x, resources: {requests: {memory: 8Ei}}}]}\n", Profile: []testkit.Mod{small}, Want: "fail/warning"},
		{Name: "unreadable quantity", Manifests: need("lots", "1Gi"), Profile: []testkit.Mod{small}, Want: "unknown/warning"},
		{Name: "negative quantity", Manifests: need("-1", "1Gi"), Profile: []testkit.Mod{small}, Want: "unknown/warning"},
		{Name: "label not collected", Manifests: pod("nodeSelector: {pool: blue}, ", ", resources: {requests: {cpu: 1}}"), Profile: []testkit.Mod{small}, Want: "unknown/information"},
		{Name: "bound to a node that is large enough somewhere", Manifests: pod("nodeName: a, ", ", resources: {requests: {cpu: 1}}"), Profile: []testkit.Mod{small}, Want: "unknown/information"},
		{Name: "bound and too large for every node", Manifests: pod("nodeName: a, ", ", resources: {requests: {cpu: 9}}"), Profile: []testkit.Mod{small}, Want: "fail/warning"},
		{Name: "truncated inventory", Manifests: need("9", "1Gi"), Profile: []testkit.Mod{small, truncated}, Want: "unknown/warning"},
	})
}

func TestMetrics(t *testing.T) {
	hpa := func(spec string) string {
		return "apiVersion: autoscaling/v2\nkind: HorizontalPodAutoscaler\nmetadata: {name: h}\nspec: {maxReplicas: 3" + spec + "}\n"
	}
	server := testkit.Serve("metrics.k8s.io", "v1beta1", true, "PodMetrics")
	service := "---\napiVersion: apiregistration.k8s.io/v1\nkind: APIService\nmetadata: {name: v1beta1.metrics.k8s.io}\nspec: {group: metrics.k8s.io}\n"
	testkit.Run(t, "KT-COMP-008", []testkit.Case{
		{Name: "no autoscaler", Manifests: pod("", ""), Want: "none"},
		{Name: "default metric served", Manifests: hpa(""), Profile: []testkit.Mod{server}, Want: "pass", Field: "/spec"},
		{Name: "no metrics server", Manifests: hpa(", metrics: [{type: Resource}]"), Want: "fail/warning", Contains: "nothing is scaled", Field: "/spec/metrics/0"},
		{Name: "metrics server in the bundle", Manifests: hpa("") + service, Want: "unknown/information"},
		{Name: "external metric", Manifests: hpa(", metrics: [{type: External}]"), Profile: []testkit.Mod{server}, Want: "fail/warning", Contains: "external.metrics.k8s.io"},
		{Name: "custom metric", Manifests: hpa(", metrics: [{type: Pods}]"), Profile: []testkit.Mod{testkit.Serve("custom.metrics.k8s.io", "v1beta1", true, "MetricValueList")}, Want: "pass"},
		{Name: "old field", Manifests: "apiVersion: autoscaling/v1\nkind: HorizontalPodAutoscaler\nmetadata: {name: h}\nspec: {maxReplicas: 3, targetCPUUtilizationPercentage: 50}\n", Want: "fail/warning", Field: "/spec/targetCPUUtilizationPercentage"},
		{Name: "broken metrics server", Manifests: hpa(""), Profile: []testkit.Mod{testkit.FailGroup("metrics.k8s.io/v1beta1")}, Want: "unknown/warning", Contains: "did not answer"},
		{Name: "discovery forbidden", Manifests: hpa(""), Profile: []testkit.Mod{testkit.Cover(contract.SectionAPIDiscovery, contract.CoverageForbidden)}, Want: "unknown/warning"},
	})
}

func TestSuppliedRuntimeClassTakesPart(t *testing.T) {
	kata := pod("runtimeClassName: kata, ", ", resources: {requests: {cpu: 2}}") + limited("kubernetes.io/arch: amd64")
	tainted := contract.NodeGroup{Taints: []contract.Taint{{Key: "gpu", Effect: "NoSchedule"}}}
	testkit.Run(t, "KT-COMP-006", []testkit.Case{{Name: "its toleration counts", Manifests: kata, Profile: []testkit.Mod{groups(tainted)}, Want: "pass"}})
	testkit.Run(t, "KT-COMP-007", []testkit.Case{{Name: "its overhead counts", Manifests: kata, Profile: []testkit.Mod{groups(contract.NodeGroup{})}, Want: "fail/warning", Contains: "5000m"}})
}

func TestPodLevelLimitsDoNotReplaceContainerRequests(t *testing.T) {
	small := groups(contract.NodeGroup{CPUMillis: 2000, MemoryMiB: 4096})
	testkit.Run(t, "KT-COMP-007", []testkit.Case{
		{Name: "limits above the container requests", Manifests: pod("resources: {limits: {cpu: 8, memory: 64Gi}}, ", ", resources: {requests: {cpu: 1, memory: 1Gi}}"), Profile: []testkit.Mod{small}, Want: "pass"},
		{Name: "limits alone", Manifests: pod("resources: {limits: {cpu: 8}}, ", ""), Profile: []testkit.Mod{small}, Want: "fail/warning"},
		{Name: "requests of the Pod", Manifests: pod("resources: {requests: {cpu: 8}}, ", ", resources: {requests: {cpu: 1}}"), Profile: []testkit.Mod{small}, Want: "fail/warning"},
	})
}
