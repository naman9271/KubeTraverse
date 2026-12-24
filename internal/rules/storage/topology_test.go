package storage_test

import (
	"testing"

	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func zones(names ...string) testkit.Mod {
	return func(p *contract.Profile) {
		for _, name := range names {
			region := ""
			if name != "" {
				region = name[:len(name)-1]
			}
			p.Capabilities.NodePlatforms.Value.Groups = append(p.Capabilities.NodePlatforms.Value.Groups, contract.NodeGroup{OS: "linux", Architecture: "amd64", Zone: name, Region: region, CPUMillis: 4000, MemoryMiB: 8192})
		}
	}
}

func pinned(expression string) string {
	return "apiVersion: v1\nkind: PersistentVolume\nmetadata: {name: data}\nspec: {csi: {driver: ebs.csi.aws.com, volumeHandle: vol-1}, nodeAffinity: {required: {nodeSelectorTerms: [{matchExpressions: [" + expression + "]}]}}}\n"
}

func labelled(labels string) string {
	return "apiVersion: v1\nkind: PersistentVolume\nmetadata: {name: data, labels: {" + labels + "}}\nspec: {csi: {driver: ebs.csi.aws.com, volumeHandle: vol-1}}\n"
}

func user(selector string) string {
	return "---\napiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {" + selector + "volumes: [{name: d, persistentVolumeClaim: {claimName: c}}], containers: [{name: main, image: x}]}\n"
}

func TestVolumeTopology(t *testing.T) {
	inA := "{key: topology.kubernetes.io/zone, operator: In, values: [eu-1a]}"
	driverKey := "{key: topology.ebs.csi.aws.com/zone, operator: In, values: [eu-1a]}"
	claim := "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: c}\nspec: {storageClassName: zonal}\n"
	class := testkit.StorageClasses(contract.StorageClass{Name: "zonal", Provisioner: "x", Zones: []string{"eu-1a"}})
	inB := "nodeSelector: {topology.kubernetes.io/zone: eu-1b}, "
	testkit.Run(t, "KT-STOR-009", []testkit.Case{
		{Name: "volume without a constraint", Manifests: labelled(""), Profile: []testkit.Mod{zones("eu-1a")}, Want: "none"},
		{Name: "zone exists", Manifests: pinned(inA), Profile: []testkit.Mod{zones("eu-1a", "eu-1b")}, Want: "pass"},
		{Name: "zone is missing", Manifests: pinned(inA), Profile: []testkit.Mod{zones("eu-1b")}, Want: "fail/blocker", Contains: "eu-1a", Field: "/spec/nodeAffinity"},
		{Name: "nodes without zones", Manifests: pinned(inA), Profile: []testkit.Mod{zones("")}, Want: "fail/blocker"},
		{Name: "driver key and matching zone", Manifests: pinned(driverKey), Profile: []testkit.Mod{zones("eu-1a")}, Want: "pass"},
		{Name: "driver key and another zone", Manifests: pinned(driverKey), Profile: []testkit.Mod{zones("eu-1b")}, Want: "fail/blocker"},
		{Name: "driver key and nodes without zones", Manifests: pinned(driverKey), Profile: []testkit.Mod{zones("")}, Want: "unknown/warning"},
		{Name: "local volume", Manifests: pinned("{key: kubernetes.io/hostname, operator: In, values: [node-1]}"), Profile: []testkit.Mod{zones("eu-1a")}, Want: "unknown/warning"},
		{Name: "zone label", Manifests: labelled("topology.kubernetes.io/zone: eu-1a"), Profile: []testkit.Mod{zones("eu-1b")}, Want: "fail/blocker", Field: "/metadata/labels/topology.kubernetes.io~1zone"},
		{Name: "label with two zones", Manifests: labelled("topology.kubernetes.io/zone: eu-1c__eu-1b"), Profile: []testkit.Mod{zones("eu-1b")}, Want: "pass"},
		{Name: "label on a cluster without zones", Manifests: labelled("topology.kubernetes.io/zone: eu-1a"), Profile: []testkit.Mod{zones("")}, Want: "pass"},
		{Name: "groups not collected", Manifests: pinned(inA), Want: "unknown/warning"},
		{Name: "nodes forbidden", Manifests: pinned(inA), Profile: []testkit.Mod{testkit.Cover(contract.SectionNodePlatforms, contract.CoverageForbidden)}, Want: "unknown/warning"},
		{Name: "class and workload in different zones", Manifests: claim + user(inB), Profile: []testkit.Mod{class, zones("eu-1a", "eu-1b")}, Want: "fail/warning", Contains: "StorageClass zonal"},
		{Name: "class and workload can meet", Manifests: claim + user(""), Profile: []testkit.Mod{class, zones("eu-1a", "eu-1b")}, Want: "pass"},
		{Name: "class in the bundle", Manifests: "apiVersion: storage.k8s.io/v1\nkind: StorageClass\nmetadata: {name: zonal}\nprovisioner: x\nallowedTopologies: [{matchLabelExpressions: [{key: topology.kubernetes.io/zone, values: [eu-1a]}]}]\n---\n" + claim + user(inB), Profile: []testkit.Mod{zones("eu-1a", "eu-1b")}, Want: "fail/warning"},
	})
}

func TestOlderZoneLabelsLimitAVolume(t *testing.T) {
	testkit.Run(t, "KT-STOR-009", []testkit.Case{
		{Name: "another zone", Manifests: labelled("failure-domain.beta.kubernetes.io/zone: eu-1a"), Profile: []testkit.Mod{zones("us-1a")}, Want: "fail/blocker"},
		{Name: "another region", Manifests: labelled("failure-domain.beta.kubernetes.io/region: eu-1"), Profile: []testkit.Mod{zones("us-1a")}, Want: "fail/blocker"},
		{Name: "the same zone", Manifests: labelled("failure-domain.beta.kubernetes.io/zone: us-1a"), Profile: []testkit.Mod{zones("us-1a")}, Want: "pass"},
	})
}
