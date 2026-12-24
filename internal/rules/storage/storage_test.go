package storage_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/config"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func claim(spec string) string {
	return fmt.Sprintf(`
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: data}
spec: {accessModes: [ReadWriteOnce], resources: {requests: {storage: 1Gi}}%s}
`, spec)
}

const statefulSet = `
apiVersion: apps/v1
kind: StatefulSet
metadata: {name: db}
spec:
  serviceName: db
  selector: {matchLabels: {app: db}}
  template:
    metadata: {labels: {app: db}}
    spec: {containers: [{name: db, image: db}]}
  volumeClaimTemplates:
    - metadata: {name: data}
      spec: {accessModes: [ReadWriteOnce], storageClassName: gp3, resources: {requests: {storage: 1Gi}}}
`

const plannedClass = `
---
apiVersion: storage.k8s.io/v1
kind: StorageClass
metadata: {name: gp3}
provisioner: ebs.csi.aws.com
`

var (
	gp3       = contract.StorageClass{Name: "gp3", Provisioner: "ebs.csi.aws.com"}
	forbidden = testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden)
	partial   = testkit.Cover(contract.SectionStorageClasses, contract.CoveragePartial)
	named     = claim(", storageClassName: gp3")
)

func defaultClass(name string) string {
	return "---\napiVersion: storage.k8s.io/v1\nkind: StorageClass\nmetadata: {name: " + name + ", annotations: {storageclass.kubernetes.io/is-default-class: 'true'}}\nprovisioner: rancher.io/local-path\n"
}

func mapping(to string) assess.Options {
	return assess.Options{Mappings: []config.Mapping{{From: "gp3", To: to, Reason: "agreed with the platform team"}}}
}

func TestNamedClass(t *testing.T) {
	const field = "/spec/storageClassName"
	testkit.Run(t, "KT-STOR-001", []testkit.Case{
		{Name: "present", Manifests: claim(", storageClassName: local-path"), Want: "pass", Field: field},
		{Name: "absent", Manifests: named, Want: "fail/blocker", Contains: "The target offers: local-path.", Field: field},
		{Name: "absent from empty inventory", Manifests: named, Profile: []testkit.Mod{testkit.StorageClasses()}, Want: "fail/blocker", Contains: "has no StorageClasses"},
		{Name: "forbidden", Manifests: named, Profile: []testkit.Mod{forbidden}, Want: "unknown/warning", Contains: "not permitted"},
		{Name: "partial without the class", Manifests: named, Profile: []testkit.Mod{partial}, Want: "unknown/warning", Contains: "incomplete"},
		{Name: "partial with the class", Manifests: claim(", storageClassName: local-path"), Profile: []testkit.Mod{partial}, Want: "pass"},
		{Name: "planned in bundle", Manifests: named + plannedClass, Want: "unknown/information", Contains: "planned prerequisite"},
		{Name: "mapped to an existing class", Manifests: named, Options: mapping("local-path"), Want: "fail/warning", Contains: "resolves to an existing class"},
		{Name: "mapped to a missing class", Manifests: named, Options: mapping("fast"), Want: "fail/blocker", Contains: "could not be confirmed"},
		{Name: "static binding by volume name", Manifests: claim(", storageClassName: gp3, volumeName: pv-1"), Want: "unknown/warning", Contains: "static binding"},
		{Name: "declared present while forbidden", Manifests: named, Profile: []testkit.Mod{forbidden, testkit.Declare(contract.Declaration{Capability: contract.DeclareStorageClass, Subject: "gp3", Available: true})}, Want: "pass"},
		{Name: "declared present but observed absent", Manifests: named, Profile: []testkit.Mod{testkit.Declare(contract.Declaration{Capability: contract.DeclareStorageClass, Subject: "gp3", Available: true})}, Want: "unknown/warning", Contains: "disagree"},
		{Name: "omitted is a different rule", Manifests: claim(""), Want: "none"},
		{Name: "claim template", Manifests: statefulSet, Want: "fail/blocker", Field: "/spec/volumeClaimTemplates/0/spec/storageClassName"},
		{Name: "legacy annotation", Manifests: "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: data, annotations: {volume.beta.kubernetes.io/storage-class: gp3}}\nspec: {accessModes: [ReadWriteOnce]}\n", Want: "fail/blocker", Field: "/metadata/annotations/volume.beta.kubernetes.io~1storage-class"},
	})
}

func TestOmittedAndEmptyClass(t *testing.T) {
	second := contract.StorageClass{Name: "other", Provisioner: "x.example", Default: true}
	testkit.Run(t, "KT-STOR-002", []testkit.Case{
		{Name: "single default", Manifests: claim(""), Want: "pass", Contains: `"local-path"`},
		{Name: "no default", Manifests: claim(""), Profile: []testkit.Mod{testkit.StorageClasses(gp3)}, Want: "fail/warning", Contains: "has none"},
		{Name: "several defaults", Manifests: claim(""), Profile: []testkit.Mod{testkit.StorageClasses(contract.StorageClass{Name: "a", Provisioner: "a", Default: true}, second)}, Want: "unknown/warning", Contains: "a, other"},
		{Name: "default supplied again", Manifests: claim("") + defaultClass("local-path"), Want: "pass", Contains: `"local-path"`},
		{Name: "second default supplied", Manifests: claim("") + defaultClass("other"), Want: "unknown/warning", Contains: "other, local-path"},
		{Name: "default switched off", Manifests: claim("") + strings.Replace(defaultClass("local-path"), "'true'", "'false'", 1), Want: "unknown/warning", Contains: "switch that setting off"},
		{Name: "default planned", Manifests: claim("") + defaultClass("other"), Profile: []testkit.Mod{testkit.StorageClasses()}, Want: "unknown/information"},
		{Name: "forbidden", Manifests: claim(""), Profile: []testkit.Mod{forbidden}, Want: "unknown/warning", Contains: "not permitted"},
		{Name: "partial", Manifests: claim(""), Profile: []testkit.Mod{partial}, Want: "unknown/warning", Contains: "incomplete"},
		{Name: "explicitly empty", Manifests: claim(`, storageClassName: ""`), Want: "unknown/warning", Contains: "explicitly empty"},
		{Name: "named is a different rule", Manifests: named, Want: "none"},
	})
}

func TestProvisioner(t *testing.T) {
	source := []testkit.Mod{testkit.StorageClasses(gp3)}
	testkit.Run(t, "KT-STOR-003", []testkit.Case{
		{Name: "no source profile", Manifests: named, Want: "none"},
		{Name: "changed", Manifests: named, Source: source, Profile: []testkit.Mod{testkit.StorageClasses(contract.StorageClass{Name: "gp3", Provisioner: "driver.longhorn.io"})}, Want: "fail/warning", Contains: "changes from"},
		{Name: "same", Manifests: named, Source: source, Profile: []testkit.Mod{testkit.StorageClasses(gp3)}, Want: "pass"},
		{Name: "missing on target", Manifests: named, Source: source, Want: "unknown/information", Contains: "no resolvable counterpart"},
		{Name: "missing on source", Manifests: named, Source: []testkit.Mod{testkit.StorageClasses()}, Profile: []testkit.Mod{testkit.StorageClasses(gp3)}, Want: "unknown/information", Contains: "source profile"},
		{Name: "contradictory evidence", Manifests: claim(", storageClassName: local-path"), Source: []testkit.Mod{}, Profile: []testkit.Mod{testkit.Declare(contract.Declaration{Capability: contract.DeclareStorageClass, Subject: "local-path", Available: false})}, Want: "unknown/information"},
		{Name: "stale evidence", Manifests: claim(", storageClassName: local-path"), Source: []testkit.Mod{}, Options: assess.Options{MaxAge: time.Minute}, Want: "unknown/information"},
		{Name: "through mapping", Manifests: named, Source: source, Options: mapping("local-path"), Want: "fail/warning", Contains: "rancher.io/local-path"},
	})
}

func TestStorageModes(t *testing.T) {
	declare := func(access, volume []string) []testkit.Mod {
		return []testkit.Mod{testkit.Declare(contract.Declaration{Capability: contract.DeclareStorageClass, Subject: "local-path", Available: true, AccessModes: access, VolumeModes: volume})}
	}
	shared := `
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: data}
spec: {accessModes: [ReadWriteMany], storageClassName: local-path, resources: {requests: {storage: 1Gi}}}
`
	block := claim(", storageClassName: local-path, volumeMode: Block")
	testkit.Run(t, "KT-STOR-004", []testkit.Case{
		{Name: "not applicable", Manifests: "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\n", Want: "none"},
		{Name: "unsupported access mode", Manifests: shared, Profile: declare([]string{"ReadWriteOnce"}, []string{"Filesystem"}), Want: "fail/blocker", Contains: "ReadWriteMany"},
		{Name: "supported", Manifests: shared, Profile: declare([]string{"ReadWriteMany"}, []string{"Filesystem"}), Want: "pass"},
		{Name: "no statement", Manifests: shared, Want: "unknown/warning", Contains: "does not report"},
		{Name: "no statement for the common mode", Manifests: claim(", storageClassName: local-path"), Want: "unknown/information"},
		{Name: "unsupported volume mode", Manifests: block, Profile: declare([]string{"ReadWriteOnce"}, []string{"Filesystem"}), Want: "fail/blocker", Contains: "volume mode Block"},
		{Name: "named volume decides", Manifests: strings.Replace(shared, "storageClassName: local-path", "storageClassName: local-path, volumeName: nfs", 1), Profile: declare([]string{"ReadWriteOnce"}, []string{"Filesystem"}), Want: "unknown/warning", Contains: "PersistentVolume"},
		{Name: "volume mode not stated", Manifests: block, Profile: declare([]string{"ReadWriteOnce"}, nil), Want: "unknown/warning"},
	})
}

func TestClaimTemplates(t *testing.T) {
	testkit.Run(t, "KT-STOR-005", []testkit.Case{
		{Name: "missing", Manifests: statefulSet, Want: "fail/warning", Contains: "cannot be corrected in place"},
		{Name: "static volume in the bundle", Manifests: statefulSet + "---\napiVersion: v1\nkind: PersistentVolume\nmetadata: {name: pv}\nspec: {storageClassName: gp3, capacity: {storage: 1Gi}, accessModes: [ReadWriteOnce], nfs: {server: x, path: /}}\n", Want: "unknown/warning", Contains: "static binding"},
		{Name: "present", Manifests: statefulSet, Profile: []testkit.Mod{testkit.StorageClasses(gp3)}, Want: "pass"},
		{Name: "forbidden", Manifests: statefulSet, Profile: []testkit.Mod{forbidden}, Want: "unknown/warning"},
		{Name: "planned", Manifests: statefulSet + plannedClass, Want: "unknown/information"},
		{Name: "plain claim", Manifests: named, Want: "none"},
	})
}

func TestTemplateSharesRootCause(t *testing.T) {
	r := testkit.Assess(t, statefulSet, assess.Options{}, testkit.Profile(t))
	class, template := testkit.One(t, r, "KT-STOR-001"), testkit.One(t, r, "KT-STOR-005")
	if class.RootCauseID == "" || class.RootCauseID != template.RootCauseID {
		t.Fatalf("root causes differ: %q and %q", class.RootCauseID, template.RootCauseID)
	}
}

func TestSnapshots(t *testing.T) {
	const snapshot = `
apiVersion: snapshot.storage.k8s.io/v1
kind: VolumeSnapshot
metadata: {name: backup}
spec: {volumeSnapshotClassName: csi, source: {persistentVolumeClaimName: data}}
`
	api := testkit.Serve("snapshot.storage.k8s.io", "v1", true, "VolumeSnapshot")
	class := func(p *contract.Profile) {
		p.Capabilities.VolumeSnapshotClasses.Value = []contract.VolumeSnapshotClass{{Name: "csi", Driver: "x"}}
	}
	restore := claim(", storageClassName: local-path, dataSource: {apiGroup: snapshot.storage.k8s.io, kind: VolumeSnapshot, name: backup}")
	testkit.Run(t, "KT-STOR-006", []testkit.Case{
		{Name: "not applicable", Manifests: "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\n", Want: "none"},
		{Name: "class present", Manifests: snapshot, Profile: []testkit.Mod{api, class}, Want: "pass"},
		{Name: "class absent", Manifests: snapshot, Profile: []testkit.Mod{api}, Want: "fail/blocker"},
		{Name: "class forbidden", Manifests: snapshot, Profile: []testkit.Mod{api, testkit.Cover(contract.SectionVolumeSnapshotClasses, contract.CoverageForbidden)}, Want: "unknown/warning"},
		{Name: "class planned", Manifests: snapshot + "---\napiVersion: snapshot.storage.k8s.io/v1\nkind: VolumeSnapshotClass\nmetadata: {name: csi}\ndriver: x\ndeletionPolicy: Delete\n", Profile: []testkit.Mod{api}, Want: "unknown/information"},
		{Name: "class omitted", Manifests: "apiVersion: snapshot.storage.k8s.io/v1\nkind: VolumeSnapshot\nmetadata: {name: backup}\nspec: {source: {persistentVolumeClaimName: data}}\n", Profile: []testkit.Mod{api, class}, Want: "unknown/warning"},
		{Name: "restore without the API", Manifests: restore, Want: "fail/blocker", Contains: "does not serve the snapshot API"},
		{Name: "restore with a planned API", Manifests: restore + "---\napiVersion: apiextensions.k8s.io/v1\nkind: CustomResourceDefinition\nmetadata: {name: volumesnapshots.snapshot.storage.k8s.io}\nspec: {group: snapshot.storage.k8s.io, scope: Namespaced, names: {kind: VolumeSnapshot, plural: volumesnapshots}, versions: [{name: v1, served: true, storage: true}]}\n", Want: "unknown/warning", Contains: "define the snapshot API"},
		{Name: "restore with the API", Manifests: restore, Profile: []testkit.Mod{api}, Want: "unknown/warning", Contains: "data has to exist"},
	})
}

func TestNodeLocal(t *testing.T) {
	testkit.Run(t, "KT-STOR-007", []testkit.Case{
		{Name: "hostPath", Manifests: "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: a, image: b}], volumes: [{name: logs, hostPath: {path: /var/log}}]}\n", Want: "fail/warning", Field: "/spec/volumes/0/hostPath"},
		{Name: "local volume", Manifests: "apiVersion: v1\nkind: PersistentVolume\nmetadata: {name: p}\nspec: {local: {path: /mnt}, capacity: {storage: 1Gi}, accessModes: [ReadWriteOnce]}\n", Want: "fail/warning"},
		{Name: "emptyDir", Manifests: "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: a, image: b}], volumes: [{name: tmp, emptyDir: {}}]}\n", Want: "none"},
	})
}

func TestDeclarationsDecideTheMissingClass(t *testing.T) {
	gone := testkit.Declare(contract.Declaration{Capability: contract.DeclareStorageClass, Subject: "local-path", Available: false})
	testkit.Run(t, "KT-STOR-002", []testkit.Case{
		{Name: "a default that is declared unavailable", Manifests: claim(""), Profile: []testkit.Mod{gone}, Want: "unknown/warning", Contains: "disagree"},
	})
	testkit.Run(t, "KT-STOR-001", []testkit.Case{
		{Name: "declared", Manifests: claim(", storageClassName: gp2"), Profile: []testkit.Mod{testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden), testkit.Declare(contract.Declaration{Capability: contract.DeclareStorageClass, Subject: "gp2", Available: false})}, Want: "fail/blocker", Contains: "is declared unavailable"},
	})
}
