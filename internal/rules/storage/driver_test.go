package storage_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func class(provisioner string) string {
	return "apiVersion: storage.k8s.io/v1\nkind: StorageClass\nmetadata: {name: gp3}\nprovisioner: " + provisioner + "\n"
}

func persistentVolume(source string) string {
	return "apiVersion: v1\nkind: PersistentVolume\nmetadata: {name: data}\nspec: {capacity: {storage: 1Gi}, accessModes: [ReadWriteOnce], " + source + "}\n"
}

func mountingPod(source string) string {
	return "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: a, image: b, volumeMounts: [{name: v, mountPath: /v}]}], volumes: [{name: v, " + source + "}]}\n"
}

func csiDrivers(names ...string) testkit.Mod {
	return func(p *contract.Profile) {
		p.Capabilities.CSIDrivers.Value = []contract.CSIDriver{}
		for _, name := range names {
			p.Capabilities.CSIDrivers.Value = append(p.Capabilities.CSIDrivers.Value, contract.CSIDriver{Name: name})
		}
	}
}

func declared(driver string, available bool) testkit.Mod {
	return testkit.Declare(contract.Declaration{Capability: contract.DeclareObject, Subject: "CSIDriver/" + driver, Available: available})
}

func minor(v string) testkit.Mod {
	return func(p *contract.Profile) {
		p.Capabilities.ServerVersion.Value = contract.ServerVersion{Major: "1", Minor: v, GitVersion: "v1." + v + ".0"}
	}
}

func TestStorageDriver(t *testing.T) {
	const registration = "---\napiVersion: storage.k8s.io/v1\nkind: CSIDriver\nmetadata: {name: ebs.csi.aws.com}\n"
	const snapshotClass = "apiVersion: snapshot.storage.k8s.io/v1\nkind: VolumeSnapshotClass\nmetadata: {name: csi}\ndriver: ebs.csi.aws.com\ndeletionPolicy: Delete\n"
	ebs := csiDrivers("ebs.csi.aws.com")
	hidden := testkit.Cover(contract.SectionCSIDrivers, contract.CoverageForbidden)
	partialDrivers := testkit.Cover(contract.SectionCSIDrivers, contract.CoveragePartial)
	legacyDefault := testkit.StorageClasses(contract.StorageClass{Name: "gp2", Provisioner: "kubernetes.io/aws-ebs", Default: true})
	inline := mountingPod("csi: {driver: secrets-store.csi.k8s.io}")
	disk := persistentVolume("csi: {driver: ebs.csi.aws.com, volumeHandle: vol-1}")
	testkit.Run(t, "KT-STOR-008", []testkit.Case{
		{Name: "class for a missing driver", Manifests: named + "---\n" + class("ebs.csi.aws.com"), Want: "fail/blocker", Field: "/provisioner"},
		{Name: "class for a missing driver that nothing requests", Manifests: class("ebs.csi.aws.com"), Want: "fail/warning"},
		{Name: "default class for a missing driver", Manifests: claim("") + "---\napiVersion: storage.k8s.io/v1\nkind: StorageClass\nmetadata: {name: gp3, annotations: {storageclass.kubernetes.io/is-default-class: 'true'}}\nprovisioner: ebs.csi.aws.com\n", Profile: []testkit.Mod{testkit.StorageClasses()}, Want: "fail/blocker"},
		{Name: "class with a legacy provisioner", Manifests: named + "---\n" + class("kubernetes.io/aws-ebs"), Want: "fail/blocker", Contains: "ebs.csi.aws.com"},
		{Name: "class with a removed provisioner", Manifests: named + "---\n" + class("kubernetes.io/rbd"), Want: "fail/blocker", Contains: "does not work from Kubernetes 1.31"},
		{Name: "class with a registered driver", Manifests: named + "---\n" + class("ebs.csi.aws.com"), Profile: []testkit.Mod{ebs}, Want: "pass"},
		{Name: "class with a planned driver", Manifests: class("ebs.csi.aws.com") + registration, Want: "unknown/information"},
		{Name: "class with an unknown driver", Manifests: class("csi.example.com"), Want: "unknown/warning", Contains: "registration is optional"},
		{Name: "class with an observed provisioner", Manifests: class("rancher.io/local-path"), Profile: []testkit.Mod{testkit.Cover(contract.SectionControllers, contract.CoverageNotCollected)}, Want: "unknown/information", Contains: "suggests"},
		{Name: "class with a running provisioner", Manifests: class("rancher.io/local-path"), Want: "pass"},
		{Name: "class without a provisioner", Manifests: class("kubernetes.io/no-provisioner"), Want: "none"},
		{Name: "inventory forbidden", Manifests: class("ebs.csi.aws.com"), Profile: []testkit.Mod{hidden}, Want: "unknown/warning"},
		{Name: "inventory partial", Manifests: class("ebs.csi.aws.com"), Profile: []testkit.Mod{partialDrivers}, Want: "unknown/warning"},
		{Name: "stale inventory", Manifests: class("ebs.csi.aws.com"), Options: assess.Options{MaxAge: 1}, Want: "unknown/warning"},

		{Name: "target class without its driver", Manifests: claim(", storageClassName: gp2"), Profile: []testkit.Mod{legacyDefault}, Want: "fail/blocker", Field: "/spec/storageClassName"},
		{Name: "target default class without its driver", Manifests: claim(""), Profile: []testkit.Mod{legacyDefault}, Want: "fail/blocker"},
		{Name: "target class with its driver", Manifests: claim(""), Profile: []testkit.Mod{legacyDefault, ebs}, Want: "pass"},
		{Name: "target class with a local provisioner", Manifests: claim(""), Want: "none"},
		{Name: "claim bound to a named volume", Manifests: claim(", storageClassName: gp2, volumeName: data"), Profile: []testkit.Mod{legacyDefault}, Want: "none"},
		{Name: "default claim next to an unrelated volume", Manifests: claim("") + "---\n" + persistentVolume("nfs: {server: s, path: /x}"), Profile: []testkit.Mod{legacyDefault}, Want: "fail/blocker"},
		{Name: "claim that may bind to a supplied volume", Manifests: claim(", storageClassName: gp2") + "---\n" + persistentVolume("storageClassName: gp2, nfs: {server: s, path: /x}"), Profile: []testkit.Mod{legacyDefault}, Want: "unknown/warning", Contains: "may still bind"},
		{Name: "default replaced by the bundle", Manifests: claim("") + defaultClass("fast"), Profile: []testkit.Mod{testkit.Cover(contract.SectionControllers, contract.CoverageNotCollected), legacyDefault}, Want: "unknown/warning", Field: "/provisioner"},
		{Name: "class for static binding only", Manifests: claim(", storageClassName: gp3, volumeName: data") + "---\n" + class("ebs.csi.aws.com") + "---\n" + persistentVolume("storageClassName: gp3, nfs: {server: s, path: /x}"), Want: "fail/warning", Field: "/provisioner"},
		{Name: "class that a mapping replaces", Manifests: named + "---\n" + class("ebs.csi.aws.com"), Options: mapping("local-path"), Want: "fail/warning"},
		{Name: "claim without a class", Manifests: claim(", storageClassName: ''"), Profile: []testkit.Mod{legacyDefault}, Want: "none"},
		{Name: "template of a missing driver", Manifests: statefulSet, Profile: []testkit.Mod{testkit.StorageClasses(gp3)}, Want: "fail/blocker"},

		{Name: "volume for a missing driver", Manifests: disk, Want: "fail/blocker", Field: "/spec/csi/driver"},
		{Name: "volume with its driver", Manifests: disk, Profile: []testkit.Mod{ebs}, Want: "pass"},
		{Name: "volume on another cloud", Manifests: persistentVolume("azureDisk: {diskName: d, diskURI: u}"), Profile: []testkit.Mod{ebs}, Want: "fail/blocker", Field: "/spec/azureDisk", Contains: "disk.csi.azure.com"},
		{Name: "NFS volume", Manifests: persistentVolume("nfs: {server: nfs.example.com, path: /x}"), Want: "none"},

		{Name: "snapshot class for a missing driver", Manifests: snapshotClass, Want: "fail/warning", Field: "/driver"},
		{Name: "requested snapshot class for a missing driver", Manifests: snapshotClass + "---\napiVersion: snapshot.storage.k8s.io/v1\nkind: VolumeSnapshot\nmetadata: {name: s}\nspec: {volumeSnapshotClassName: csi, source: {persistentVolumeClaimName: data}}\n", Want: "fail/blocker"},

		{Name: "snapshot content for a missing driver", Manifests: "apiVersion: snapshot.storage.k8s.io/v1\nkind: VolumeSnapshotContent\nmetadata: {name: s}\nspec: {driver: ebs.csi.aws.com}\n", Want: "fail/blocker", Field: "/spec/driver"},
		{Name: "attributes class for a missing driver", Manifests: "apiVersion: storage.k8s.io/v1\nkind: VolumeAttributesClass\nmetadata: {name: gold}\ndriverName: ebs.csi.aws.com\n", Want: "fail/warning", Field: "/driverName"},
		{Name: "volume that a claim template replaces", Manifests: strings.Replace(statefulSet, "containers: [{name: db, image: db}]", "containers: [{name: db, image: db, volumeMounts: [{name: data, mountPath: /d}]}], volumes: [{name: data, awsElasticBlockStore: {volumeID: x}}]", 1), Want: "none"},

		{Name: "unlisted driver declared present", Manifests: class("csi.example.com"), Profile: []testkit.Mod{declared("csi.example.com", true)}, Want: "pass", Contains: "declared present"},
		{Name: "unreadable driver declared present", Manifests: class("ebs.csi.aws.com"), Profile: []testkit.Mod{hidden, declared("ebs.csi.aws.com", true)}, Want: "pass"},
		{Name: "declaration against a complete inventory", Manifests: class("ebs.csi.aws.com"), Profile: []testkit.Mod{declared("ebs.csi.aws.com", true)}, Want: "unknown/warning", Contains: "does not list it"},
		{Name: "driver declared missing", Manifests: disk, Profile: []testkit.Mod{hidden, declared("ebs.csi.aws.com", false)}, Want: "fail/blocker"},

		{Name: "inline volume for a missing driver", Manifests: inline, Want: "fail/blocker", Field: "/spec/volumes/0/csi/driver"},
		{Name: "inline volume with its driver", Manifests: inline, Profile: []testkit.Mod{csiDrivers("secrets-store.csi.k8s.io")}, Want: "pass"},
		{Name: "in-tree EBS", Manifests: mountingPod("awsElasticBlockStore: {volumeID: vol-1}"), Want: "fail/blocker", Field: "/spec/volumes/0/awsElasticBlockStore"},
		{Name: "in-tree persistent disk", Manifests: mountingPod("gcePersistentDisk: {pdName: d}"), Want: "fail/blocker", Contains: "pd.csi.storage.gke.io"},
		{Name: "in-tree type on an old target", Manifests: mountingPod("awsElasticBlockStore: {volumeID: vol-1}"), Profile: []testkit.Mod{minor("24")}, Want: "unknown/warning", Contains: "built-in plugin"},
		{Name: "in-tree type on an unknown version", Manifests: mountingPod("awsElasticBlockStore: {volumeID: vol-1}"), Profile: []testkit.Mod{testkit.Cover(contract.SectionServerVersion, contract.CoverageForbidden)}, Want: "unknown/warning"},
		{Name: "in-tree Portworx", Manifests: mountingPod("portworxVolume: {volumeID: v}"), Want: "unknown/warning"},
		{Name: "removed type", Manifests: mountingPod("rbd: {monitors: [m], image: i}"), Want: "fail/blocker", Contains: "1.31"},
		{Name: "removed type on an old target", Manifests: mountingPod("rbd: {monitors: [m], image: i}"), Profile: []testkit.Mod{minor("30")}, Want: "unknown/warning"},
		{Name: "block device", Manifests: "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: a, image: b, volumeDevices: [{name: v, devicePath: /dev/x}]}], volumes: [{name: v, awsElasticBlockStore: {volumeID: x}}]}\n", Want: "fail/blocker"},
		{Name: "volume that nothing mounts", Manifests: "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: a, image: b}], volumes: [{name: v, awsElasticBlockStore: {volumeID: x}}]}\n", Want: "none"},
		{Name: "portable volumes", Manifests: mountingPod("emptyDir: {}"), Want: "none"},
	})
}

func TestStorageDriverNamesTheAffectedWorkload(t *testing.T) {
	r := testkit.Assess(t, named+"---\n"+class("ebs.csi.aws.com")+"---\napiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: a, image: b}], volumes: [{name: v, persistentVolumeClaim: {claimName: data}}]}\n", assess.Options{}, testkit.Profile(t))
	want := "Pod/demo/p -> PersistentVolumeClaim/demo/data -> StorageClass/gp3 -> CSIDriver/ebs.csi.aws.com"
	for _, cause := range r.RootCauses {
		if cause.ID == testkit.One(t, r, "KT-STOR-008").RootCauseID {
			if !slices.Equal(cause.ImpactPaths, []string{want}) {
				t.Fatalf("unexpected paths %q", cause.ImpactPaths)
			}
			return
		}
	}
	t.Fatal("the finding has no root cause")
}

func TestMissingDriverInventoryIsReported(t *testing.T) {
	r := testkit.Assess(t, class("ebs.csi.aws.com"), assess.Options{}, testkit.Profile(t, testkit.Cover(contract.SectionCSIDrivers, contract.CoverageForbidden)))
	for _, f := range testkit.Findings(r, "KT-EVID-001") {
		if f.Field == "/coverage/csiDrivers" && testkit.Verdict(f) == "unknown/warning" {
			return
		}
	}
	t.Fatal("the unreadable driver inventory is not reported")
}
