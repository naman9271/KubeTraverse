package compute_test

import (
	"testing"

	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func pod(spec, container string) string {
	return "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {" + spec + "containers: [{name: main, image: x" + container + "}]}\n"
}

var (
	noNodes      = testkit.Cover(contract.SectionNodePlatforms, contract.CoverageNotCollected)
	partialNodes = testkit.Cover(contract.SectionNodePlatforms, contract.CoveragePartial)
)

func TestRuntimeClass(t *testing.T) {
	kata := pod("runtimeClassName: kata, ", "")
	testkit.Run(t, "KT-COMP-001", []testkit.Case{
		{Name: "present", Manifests: pod("runtimeClassName: gvisor, ", ""), Want: "pass"},
		{Name: "absent", Manifests: kata, Want: "fail/blocker"},
		{Name: "forbidden", Manifests: kata, Profile: []testkit.Mod{testkit.Cover(contract.SectionRuntimeClasses, contract.CoverageForbidden)}, Want: "unknown/warning"},
		{Name: "planned", Manifests: kata + "---\napiVersion: node.k8s.io/v1\nkind: RuntimeClass\nmetadata: {name: kata}\nhandler: kata\n", Want: "unknown/information"},
		{Name: "not requested", Manifests: pod("", ""), Want: "none"},
	})
}

func TestPlatform(t *testing.T) {
	arm := pod("nodeSelector: {kubernetes.io/arch: arm64}, ", "")
	affinity := pod("affinity: {nodeAffinity: {requiredDuringSchedulingIgnoredDuringExecution: {nodeSelectorTerms: [{matchExpressions: [{key: kubernetes.io/arch, operator: In, values: [arm64, amd64]}]}]}}}, ", "")
	terms := func(list string) string {
		return pod("affinity: {nodeAffinity: {requiredDuringSchedulingIgnoredDuringExecution: {nodeSelectorTerms: "+list+"}}}, ", "")
	}
	mixed := func(p *contract.Profile) {
		p.Capabilities.NodePlatforms.Value.Platforms = []contract.Platform{{OS: "linux", Architecture: "arm64"}, {OS: "windows", Architecture: "amd64"}}
	}
	testkit.Run(t, "KT-COMP-002", []testkit.Case{
		{Name: "match", Manifests: pod("nodeSelector: {kubernetes.io/arch: amd64}, ", ""), Want: "pass"},
		{Name: "mismatch", Manifests: arm, Want: "fail/warning"},
		{Name: "not collected", Manifests: arm, Profile: []testkit.Mod{noNodes}, Want: "unknown/warning"},
		{Name: "partial mismatch", Manifests: arm, Profile: []testkit.Mod{partialNodes}, Want: "unknown/warning", Contains: "incomplete"},
		{Name: "affinity with alternatives", Manifests: affinity, Want: "pass"},
		{Name: "pod os", Manifests: pod("os: {name: windows}, ", ""), Want: "fail/warning"},
		{Name: "both on one node", Manifests: pod("nodeSelector: {kubernetes.io/arch: amd64, kubernetes.io/os: linux}, ", ""), Want: "pass", Field: "/spec/nodeSelector"},
		{Name: "both on different nodes", Manifests: pod("nodeSelector: {kubernetes.io/arch: arm64, kubernetes.io/os: windows}, ", ""), Profile: []testkit.Mod{mixed}, Want: "fail/warning", Contains: "arm64 and windows"},
		{Name: "selector and affinity on different nodes", Manifests: pod("nodeSelector: {kubernetes.io/os: windows}, affinity: {nodeAffinity: {requiredDuringSchedulingIgnoredDuringExecution: {nodeSelectorTerms: [{matchExpressions: [{key: kubernetes.io/arch, operator: In, values: [arm64]}]}]}}}, ", ""), Profile: []testkit.Mod{mixed}, Want: "fail/warning"},
		{Name: "several terms with a match", Manifests: terms("[{matchExpressions: [{key: kubernetes.io/arch, operator: In, values: [arm64]}]}, {matchExpressions: [{key: kubernetes.io/arch, operator: In, values: [amd64]}]}]"), Want: "pass"},
		{Name: "several terms without a match", Manifests: terms("[{matchExpressions: [{key: kubernetes.io/arch, operator: In, values: [arm64]}]}, {matchExpressions: [{key: kubernetes.io/arch, operator: In, values: [s390x]}]}]"), Want: "fail/warning", Contains: "arm64, or s390x"},
		{Name: "excluded architecture", Manifests: terms("[{matchExpressions: [{key: kubernetes.io/arch, operator: NotIn, values: [amd64]}]}]"), Want: "fail/warning", Contains: "not amd64"},
		{Name: "label must not exist", Manifests: terms("[{matchExpressions: [{key: kubernetes.io/os, operator: DoesNotExist}]}]"), Want: "fail/warning"},
		{Name: "one term without a platform", Manifests: terms("[{matchExpressions: [{key: kubernetes.io/arch, operator: In, values: [arm64]}]}, {matchExpressions: [{key: team, operator: Exists}]}]"), Want: "none"},
		{Name: "unconstrained", Manifests: pod("", ""), Want: "none"},
	})
}

func TestDevices(t *testing.T) {
	gpu := pod("", `, resources: {limits: {nvidia.com/gpu: 1}}`)
	advertise := func(p *contract.Profile) {
		p.Capabilities.NodePlatforms.Value.ExtendedResources = []string{"nvidia.com/gpu"}
	}
	testkit.Run(t, "KT-COMP-003", []testkit.Case{
		{Name: "available", Manifests: gpu, Profile: []testkit.Mod{advertise}, Want: "pass"},
		{Name: "absent", Manifests: gpu, Want: "fail/warning"},
		{Name: "not collected", Manifests: gpu, Profile: []testkit.Mod{noNodes}, Want: "unknown/warning"},
		{Name: "declared", Manifests: gpu, Profile: []testkit.Mod{noNodes, testkit.Declare(contract.Declaration{Capability: contract.DeclareDeviceResource, Subject: "nvidia.com/gpu", Available: true})}, Want: "pass"},
		{Name: "absent where device classes can provide it", Manifests: gpu, Profile: []testkit.Mod{testkit.Serve("resource.k8s.io", "v1", false, "DeviceClass")}, Want: "unknown/warning", Contains: "DeviceClass"},
		{Name: "supplied device class", Manifests: gpu + "---\napiVersion: resource.k8s.io/v1\nkind: DeviceClass\nmetadata: {name: gpu}\nspec: {extendedResourceName: nvidia.com/gpu}\n", Want: "unknown/information", Contains: "planned"},
		{Name: "zero", Manifests: pod("", `, resources: {limits: {nvidia.com/gpu: 0}, requests: {nvidia.com/gpu: "0"}}`), Want: "none"},
		{Name: "ordinary resources", Manifests: pod("", `, resources: {limits: {cpu: 1, hugepages-2Mi: 2Mi}}`), Want: "none"},
	})
}

func TestTopology(t *testing.T) {
	spread := func(key string) string {
		return pod("topologySpreadConstraints: [{topologyKey: "+key+", maxSkew: 1, whenUnsatisfiable: DoNotSchedule}], ", "")
	}
	soft := pod("topologySpreadConstraints: [{topologyKey: topology.kubernetes.io/zone, maxSkew: 1, whenUnsatisfiable: ScheduleAnyway}], ", "")
	testkit.Run(t, "KT-COMP-004", []testkit.Case{
		{Name: "present", Manifests: spread("kubernetes.io/hostname"), Want: "pass"},
		{Name: "absent", Manifests: spread("topology.kubernetes.io/zone"), Want: "fail/warning"},
		{Name: "absent for a soft constraint", Manifests: soft, Want: "fail/information"},
		{Name: "outside the collected set", Manifests: spread("example.test/rack"), Want: "unknown/information", Contains: "outside the collected set"},
		{Name: "not collected", Manifests: spread("topology.kubernetes.io/zone"), Profile: []testkit.Mod{noNodes}, Want: "unknown/information"},
		{Name: "no constraint", Manifests: pod("", ""), Want: "none"},
	})
}
