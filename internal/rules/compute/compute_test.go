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
		{Name: "planned with a node selector that no node meets", Manifests: kata + limited("kubernetes.io/arch: arm64"), Profile: []testkit.Mod{groups(contract.NodeGroup{})}, Want: "fail/warning", Contains: "no observed node"},
		{Name: "planned with a label that is not collected", Manifests: kata + limited("sandbox: kata"), Profile: []testkit.Mod{groups(contract.NodeGroup{})}, Want: "unknown/warning", Contains: "whether a target node has them"},
		{Name: "planned with a node selector that fits", Manifests: kata + limited("kubernetes.io/arch: amd64"), Profile: []testkit.Mod{groups(contract.NodeGroup{})}, Want: "unknown/information"},
		{Name: "not requested", Manifests: pod("", ""), Want: "none"},
	})
}

func limited(selector string) string {
	return "---\napiVersion: node.k8s.io/v1\nkind: RuntimeClass\nmetadata: {name: kata}\nhandler: kata\nscheduling: {nodeSelector: {" + selector + "}, tolerations: [{key: gpu, operator: Exists}]}\noverhead: {podFixed: {cpu: 3}}\n"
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
		{Name: "ordinary resources", Manifests: pod("", `, resources: {limits: {cpu: 1, memory: 1Gi}}`), Want: "none"},
		{Name: "huge pages", Manifests: pod("", `, resources: {limits: {cpu: 1, hugepages-2Mi: 2Mi}}`), Want: "unknown/warning", Contains: "huge pages"},
		{Name: "huge pages declared", Manifests: pod("", `, resources: {limits: {hugepages-2Mi: 2Mi}}`), Profile: []testkit.Mod{testkit.Declare(contract.Declaration{Capability: contract.DeclareDeviceResource, Subject: "hugepages-2Mi", Available: true})}, Want: "pass"},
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

func TestNodeLabels(t *testing.T) {
	selector := func(labels string) string { return pod("nodeSelector: {"+labels+"}, ", "") }
	terms := func(list string) string {
		return pod("affinity: {nodeAffinity: {requiredDuringSchedulingIgnoredDuringExecution: {nodeSelectorTerms: "+list+"}}}, ", "")
	}
	zone := selector("topology.kubernetes.io/zone: us-east-1a")
	zoned := func(p *contract.Profile) {
		p.Capabilities.NodePlatforms.Value.TopologyKeys = []contract.TopologyFact{{Key: "topology.kubernetes.io/zone", DistinctValues: 3}, {Key: "topology.kubernetes.io/region", DistinctValues: 1}}
	}
	twoPlatforms := func(p *contract.Profile) {
		p.Capabilities.NodePlatforms.Value.Platforms = []contract.Platform{{OS: "linux", Architecture: "amd64"}, {OS: "linux", Architecture: "arm64"}}
	}
	const inZone = "{key: topology.kubernetes.io/zone, operator: In, values: [us-east-1a]}"
	testkit.Run(t, "KT-COMP-005", []testkit.Case{
		{Name: "zone without zones", Manifests: zone, Want: "fail/warning", Field: "/spec/nodeSelector/topology.kubernetes.io~1zone"},
		{Name: "zone value is not collected", Manifests: zone, Profile: []testkit.Mod{zoned}, Want: "unknown/warning"},
		{Name: "node pool", Manifests: selector("eks.amazonaws.com/nodegroup: blue"), Want: "unknown/warning", Contains: "eks.amazonaws.com/nodegroup=blue"},
		{Name: "nodes not collected", Manifests: zone, Profile: []testkit.Mod{noNodes}, Want: "unknown/warning"},
		{Name: "partial inventory proves nothing", Manifests: zone, Profile: []testkit.Mod{partialNodes}, Want: "unknown/warning"},
		{Name: "platform labels only", Manifests: selector("kubernetes.io/os: linux"), Want: "none"},
		{Name: "no constraint", Manifests: pod("", ""), Want: "none"},
		{Name: "required zone affinity", Manifests: terms("[{matchExpressions: [" + inZone + "]}]"), Want: "fail/warning", Field: "/spec/affinity/nodeAffinity/requiredDuringSchedulingIgnoredDuringExecution/nodeSelectorTerms/0/matchExpressions/0"},
		{Name: "one impossible expression", Manifests: terms("[{matchExpressions: [{key: example.com/pool, operator: Exists}, " + inZone + "]}]"), Want: "fail/warning"},
		{Name: "alternative that could match", Manifests: terms("[{matchExpressions: [" + inZone + "]}, {matchExpressions: [{key: example.com/pool, operator: Exists}]}]"), Want: "unknown/warning"},
		{Name: "alternative on the platform", Manifests: terms("[{matchExpressions: [" + inZone + "]}, {matchExpressions: [{key: kubernetes.io/arch, operator: In, values: [amd64]}]}]"), Want: "pass"},
		{Name: "alternative on a missing platform", Manifests: terms("[{matchExpressions: [" + inZone + "]}, {matchExpressions: [{key: kubernetes.io/arch, operator: In, values: [arm64]}]}]"), Want: "fail/warning"},
		{Name: "missing zone with a platform or a missing platform", Manifests: terms("[{matchExpressions: [" + inZone + ", {key: kubernetes.io/arch, operator: In, values: [amd64]}]}, {matchExpressions: [{key: kubernetes.io/arch, operator: In, values: [arm64]}]}]"), Want: "fail/warning"},
		{Name: "label and platform are not known to share a node", Manifests: terms("[{matchExpressions: [{key: topology.kubernetes.io/zone, operator: Exists}, {key: kubernetes.io/arch, operator: In, values: [arm64]}]}]"), Profile: []testkit.Mod{zoned, twoPlatforms}, Want: "unknown/warning"},
		{Name: "label and selected platform are not known to share a node", Manifests: pod("nodeSelector: {kubernetes.io/arch: arm64}, affinity: {nodeAffinity: {requiredDuringSchedulingIgnoredDuringExecution: {nodeSelectorTerms: [{matchExpressions: [{key: topology.kubernetes.io/zone, operator: Exists}]}]}}}, ", ""), Profile: []testkit.Mod{zoned, twoPlatforms}, Want: "unknown/warning"},
		{Name: "label and the only platform", Manifests: terms("[{matchExpressions: [{key: topology.kubernetes.io/zone, operator: Exists}, {key: kubernetes.io/arch, operator: In, values: [amd64]}]}]"), Profile: []testkit.Mod{zoned}, Want: "pass"},
		{Name: "named node in a field", Manifests: terms("[{matchFields: [{key: metadata.name, operator: In, values: [a]}]}]"), Want: "unknown/warning"},
		{Name: "named node next to a label", Manifests: terms("[{matchExpressions: [{key: topology.kubernetes.io/zone, operator: Exists}], matchFields: [{key: metadata.name, operator: In, values: [a]}]}]"), Profile: []testkit.Mod{zoned}, Want: "unknown/warning"},
		{Name: "existing label", Manifests: terms("[{matchExpressions: [{key: topology.kubernetes.io/zone, operator: Exists}]}]"), Profile: []testkit.Mod{zoned}, Want: "pass"},
		{Name: "two labels are not known to share a node", Manifests: terms("[{matchExpressions: [{key: topology.kubernetes.io/zone, operator: Exists}, {key: topology.kubernetes.io/region, operator: Exists}]}]"), Profile: []testkit.Mod{zoned}, Want: "unknown/warning"},
		{Name: "absent label satisfies an exclusion", Manifests: terms("[{matchExpressions: [{key: topology.kubernetes.io/zone, operator: NotIn, values: [a]}]}]"), Want: "pass"},
		{Name: "exclusion of an uncollected label", Manifests: terms("[{matchExpressions: [{key: eks.amazonaws.com/compute-type, operator: NotIn, values: [fargate]}]}]"), Want: "unknown/warning"},
		{Name: "named node", Manifests: pod("nodeName: ip-10-0-0-1.ec2.internal, ", ""), Want: "unknown/warning", Field: "/spec/nodeName"},
		{Name: "preferred affinity", Manifests: pod("affinity: {nodeAffinity: {preferredDuringSchedulingIgnoredDuringExecution: [{weight: 1, preference: {matchExpressions: ["+inZone+"]}}]}}, ", ""), Want: "none"},
	})
}
