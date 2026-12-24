package storage

import (
	"strings"

	"github.com/naman9271/kubetraverse/internal/controllers"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	driverRef  = "https://kubernetes.io/docs/concepts/storage/volumes/#csi"
	removedRef = "https://kubernetes.io/docs/reference/storage/volume-types/#removed-volume-types"

	noProvisioner = "kubernetes.io/no-provisioner"
	legacyPrefix  = "kubernetes.io/"
)

var registered = map[string]bool{
	"ebs.csi.aws.com":              true,
	"efs.csi.aws.com":              true,
	"fsx.csi.aws.com":              true,
	"s3.csi.aws.com":               true,
	"disk.csi.azure.com":           true,
	"file.csi.azure.com":           true,
	"blob.csi.azure.com":           true,
	"pd.csi.storage.gke.io":        true,
	"filestore.csi.storage.gke.io": true,
	"gcsfuse.csi.storage.gke.io":   true,
	"cinder.csi.openstack.org":     true,
	"csi.vsphere.vmware.com":       true,
	"secrets-store.csi.k8s.io":     true,
}

type plugin struct {
	source      string
	provisioner string
	driver      string
	since       int
}

var plugins = []plugin{
	{"awsElasticBlockStore", "aws-ebs", "ebs.csi.aws.com", 25},
	{"azureDisk", "azure-disk", "disk.csi.azure.com", 24},
	{"azureFile", "azure-file", "file.csi.azure.com", 26},
	{"gcePersistentDisk", "gce-pd", "pd.csi.storage.gke.io", 25},
	{"cinder", "cinder", "cinder.csi.openstack.org", 24},
	{"vsphereVolume", "vsphere-volume", "csi.vsphere.vmware.com", 26},
	{"portworxVolume", "portworx-volume", "pxd.portworx.com", 33},
	{"cephfs", "", "", 31},
	{"flocker", "", "", 25},
	{"gitRepo", "", "", 36},
	{"glusterfs", "glusterfs", "", 26},
	{"photonPersistentDisk", "", "", 16},
	{"quobyte", "quobyte", "", 25},
	{"rbd", "rbd", "", 31},
	{"scaleIO", "scaleio", "", 22},
	{"storageos", "storageos", "", 25},
}

type driverUse struct {
	object   *input.Object
	field    string
	driver   string
	plugin   *plugin
	subject  string
	severity contract.Severity
	class    bool
	static   bool
	tail     []string
}

func legacy(match func(plugin) bool) *plugin {
	for i := range plugins {
		if match(plugins[i]) {
			return &plugins[i]
		}
	}
	return nil
}

func (u driverUse) provisionedBy(name string) (driverUse, bool) {
	if name == "" || name == noProvisioner {
		return u, false
	}
	u.driver, u.class = name, true
	if short, ok := strings.CutPrefix(name, legacyPrefix); ok {
		if u.plugin = legacy(func(p plugin) bool { return p.provisioner == short }); u.plugin != nil {
			u.driver = u.plugin.driver
		}
	}
	return u, true
}

func (u driverUse) mounting(source map[string]any) (driverUse, bool) {
	if driver := input.String(source, "csi", "driver"); driver != "" {
		u.field += "/csi/driver"
		u.driver = driver
		return u, true
	}
	if u.plugin = legacy(func(p plugin) bool { return input.Map(source, p.source) != nil }); u.plugin != nil {
		u.field += "/" + u.plugin.source
		u.driver = u.plugin.driver
		return u, true
	}
	return u, false
}

func mounted(w *graph.Workload) map[string]bool {
	out := map[string]bool{}
	for _, c := range w.Containers {
		for _, list := range []string{"volumeMounts", "volumeDevices"} {
			for _, m := range input.List(c.Body, list) {
				out[input.String(m, "name")] = true
			}
		}
	}
	return out
}

func requestedClasses(ctx *rules.Context, volumes map[string]bool) map[*input.Object]bool {
	out := map[*input.Object]bool{}
	for _, e := range ctx.Graph.Edges {
		if e.Relation == graph.RelSnapshotClass || e.Relation == graph.RelAttributes {
			out[e.Target] = true
		}
	}
	defaults, _ := suppliedDefaults(ctx)
	for _, c := range ctx.Graph.Claims {
		if c.VolumeName != "" {
			continue
		}
		switch c.Mode {
		case graph.ClassNamed:
			if !volumes[c.Class] && effectiveClass(ctx, c.Class) == c.Class {
				out[planned(ctx, c.Class)] = true
			}
		case graph.ClassOmitted:
			for _, name := range defaults {
				out[planned(ctx, name)] = true
			}
			defaults = nil
		}
	}
	return out
}

func driverUses(ctx *rules.Context) []driverUse {
	var out []driverUse
	volumes := suppliedVolumeClasses(ctx)
	requested := requestedClasses(ctx, volumes)
	keep := func(u driverUse, ok bool) {
		if ok {
			out = append(out, u)
		}
	}
	for _, o := range ctx.Graph.Objects {
		severity := rules.Blocker
		switch o.Key.Group + "|" + o.Key.Kind {
		case "storage.k8s.io|StorageClass":
			if !requested[o] {
				severity = rules.Warning
			}
			u := driverUse{object: o, field: "/provisioner", subject: "The StorageClass", severity: severity}
			keep(u.provisionedBy(input.String(o.Body, "provisioner")))
		case "storage.k8s.io|VolumeAttributesClass":
			if !requested[o] {
				severity = rules.Warning
			}
			if driver := input.String(o.Body, "driverName"); driver != "" {
				keep(driverUse{object: o, field: "/driverName", driver: driver, subject: "The VolumeAttributesClass", severity: severity}, true)
			}
		case snapshotGroup + "|VolumeSnapshotContent":
			if driver := input.String(o.Body, "spec", "driver"); driver != "" {
				keep(driverUse{object: o, field: "/spec/driver", driver: driver, subject: "The VolumeSnapshotContent", severity: severity}, true)
			}
		case snapshotGroup + "|VolumeSnapshotClass":
			if !requested[o] {
				severity = rules.Warning
			}
			if driver := input.String(o.Body, "driver"); driver != "" {
				keep(driverUse{object: o, field: "/driver", driver: driver, subject: "The VolumeSnapshotClass", severity: severity}, true)
			}
		case "|PersistentVolume":
			u := driverUse{object: o, field: "/spec", subject: "The PersistentVolume", severity: severity}
			keep(u.mounting(input.Map(o.Body, "spec")))
		}
	}
	for _, w := range ctx.Graph.Workloads {
		mounts := mounted(w)
		for _, v := range w.Volumes() {
			if !mounts[v.Name] {
				continue
			}
			u := driverUse{object: w.Object, field: v.Field, subject: "Volume \"" + v.Name + "\"", severity: rules.Blocker, tail: []string{"volume/" + v.Name}}
			keep(u.mounting(v.Body))
		}
	}
	supplied, off := suppliedDefaults(ctx)
	for _, c := range ctx.Graph.Claims {
		if c.Mode == graph.ClassEmpty || c.VolumeName != "" {
			continue
		}
		target := c
		if c.Mode == graph.ClassNamed {
			target.Class = effectiveClass(ctx, c.Class)
		}
		class, _ := resolveClass(ctx.Target, target)
		if class == nil || c.Mode == graph.ClassOmitted && (len(supplied) > 0 || off[class.Name]) {
			continue
		}
		u := driverUse{object: c.Object, field: c.ClassField, subject: "StorageClass \"" + class.Name + "\", which the claim uses on the target,", severity: rules.Blocker, static: c.Mode == graph.ClassNamed && volumes[class.Name], tail: tail(c, classRequirement(class.Name))}
		if u, ok := u.provisionedBy(class.Provisioner); ok && (registered[u.driver] || u.plugin != nil) {
			out = append(out, u)
		}
	}
	return out
}

func UsesDrivers(ctx *rules.Context) bool { return len(driverUses(ctx)) > 0 }

func drivers(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, u := range driverUses(ctx) {
		r := driverResult(ctx, u)
		r.Requirement = rules.Requirement("CSIDriver", u.driver)
		if u.driver == "" {
			r.Requirement = "volume type " + u.plugin.source
		}
		r.Paths = ctx.Graph.Paths(u.object, append(append([]string{}, u.tail...), r.Requirement)...)
		out = append(out, r.Limit("Driver health, cloud permissions and the existence of the backing volume were not checked."))
	}
	return out
}

func driverResult(ctx *rules.Context, u driverUse) rules.Result {
	var version facts.Answer
	if u.plugin != nil {
		major, minor, v := ctx.Target.ServerVersion()
		version = v
		switch {
		case v.State != facts.Present:
			r := rules.Unknown(rules.Warning, u.object, u.field, "%s uses the in-tree volume type %s. How the target handles it depends on its version, which is unknown: %s.", u.subject, u.plugin.source, v.Reason).With(v)
			r.Remediation = "Collect a new snapshot of the target."
			return r
		case major == 1 && minor < u.plugin.since:
			r := rules.Unknown(rules.Warning, u.object, u.field, "%s uses the in-tree volume type %s. Kubernetes %d.%d can still serve it with a built-in plugin, and whether the target is configured for it was not observed.", u.subject, u.plugin.source, major, minor).With(v)
			r.Missing = append(r.Missing, "in-tree volume plugin: not collected")
			r.Remediation = "Confirm the storage backend with the target operator, or move to a CSI driver."
			return r
		case u.driver == "":
			r := rules.Fail(u.severity, u.object, u.field, "%s uses the in-tree volume type %s, which does not work from Kubernetes 1.%d on.", u.subject, u.plugin.source, u.plugin.since).With(v)
			r.Remediation = "Move the data to a volume that a CSI driver on the target can serve."
			return r
		}
	}
	name := "storage driver \"" + u.driver + "\""
	if u.plugin != nil {
		name += " (which Kubernetes uses for the in-tree type " + u.plugin.source + ")"
	}
	object := contract.ResourceKey{Group: "storage.k8s.io", Kind: "CSIDriver", Name: u.driver}
	a, declared := ctx.Target.CSIDriver(u.driver), ctx.Target.Object(object)
	running, how := provisionerState(ctx, u.driver)
	var r rules.Result
	switch {
	case a.State == facts.Present:
		r = rules.Pass(u.object, u.field, "%s needs %s, which is registered on the target.", u.subject, name)
	case declared.State == facts.Present && (a.State == facts.Unknown || !registered[u.driver]):
		r = rules.Pass(u.object, u.field, "%s needs %s, which is declared present on the target.", u.subject, name)
		a = declared
	case declared.State == facts.Absent:
		r = rules.Fail(u.severity, u.object, u.field, "%s needs %s, which is declared missing on the target.", u.subject, name).With(declared)
		r.Remediation = "Install the driver, or use a storage class or volume that a driver on the target can serve."
	case declared.State != facts.Unknown:
		r = rules.Unknown(rules.Warning, u.object, u.field, "%s needs %s. It is declared present, but the target does not list it.", u.subject, name).With(declared)
		r.Missing = append(r.Missing, "storage driver "+u.driver+": conflicting evidence")
		r.Remediation = "Collect the evidence again and correct or remove the declaration."
	case ctx.Graph.Find(object) != nil:
		r = rules.Planned(u.object, u.field, "%s needs %s. The supplied manifests register it, and it has not been observed on the target.", u.subject, name)
		r.Remediation = "Install the driver first and confirm that its pods run."
	case a.State == facts.Absent && registered[u.driver] && u.static:
		r = rules.Unknown(rules.Warning, u.object, u.field, "%s needs %s, which is not registered on the target. The supplied manifests include a PersistentVolume with the same class, so the claim may still bind to it.", u.subject, name)
		r.Missing = append(r.Missing, "binding between the claim and a supplied PersistentVolume: not evaluated")
		r.Remediation = "Set volumeName on the claim if it should use that volume, or use a class that the target can provision."
	case a.State == facts.Absent && registered[u.driver]:
		r = rules.Fail(u.severity, u.object, u.field, "%s needs %s, which is not registered on the target.", u.subject, name)
		r.Remediation = "Use a storage class or volume that a driver on the target can serve, or install this driver where the target platform supports it."
	case !registered[u.driver] && running.State == facts.Present:
		r = rules.Pass(u.object, u.field, "%s needs %s. Its controller %s.", u.subject, name, how)
		a = running
	case a.State == facts.Absent && u.class && servedByObservedClass(ctx, u.driver):
		r = rules.Unknown(rules.Information, u.object, u.field, "%s needs %s. An observed StorageClass uses the same provisioner, which suggests that it is installed but does not prove it.", u.subject, name)
		r.Missing = append(r.Missing, "provisioner "+u.driver+": not observed")
		r.Remediation = "Confirm that the provisioner runs on the target."
	case a.State == facts.Absent:
		r = rules.Unknown(rules.Warning, u.object, u.field, "%s needs %s. The target does not list it, but registration is optional for a driver, so its absence is not proven.", u.subject, name)
		r.Missing = append(r.Missing, "storage driver "+u.driver+": not observed")
		r.Remediation = "Confirm with the target operator that this driver is installed, and declare the object CSIDriver/" + u.driver + "."
	default:
		r = rules.Unknown(rules.Warning, u.object, u.field, "%s needs %s, and whether the target has it is unknown: %s.", u.subject, name, a.Reason)
		r.Remediation = "Collect the CSIDriver inventory with a role that may list csidrivers."
	}
	return r.With(a).With(facts.Answer{Evidence: version.Evidence})
}

func provisionerState(ctx *rules.Context, driver string) (facts.Answer, string) {
	name := driver
	if k, ok := controllers.ByImplementation(driver); ok {
		name = k.Name
		if c, a := ctx.Target.Controller(k.Name); c != nil && c.Ready > 0 && a.State == facts.Present {
			return a, "had a ready replica when the snapshot was taken"
		}
	}
	if a := ctx.Target.DeclaredController(name); a.State != facts.Unknown || name == driver {
		return a, "is declared available on the target"
	}
	return ctx.Target.DeclaredController(driver), "is declared available on the target"
}

func servedByObservedClass(ctx *rules.Context, provisioner string) bool {
	for _, class := range ctx.Target.Profile.Capabilities.StorageClasses.Value {
		if class.Provisioner == provisioner {
			return true
		}
	}
	return false
}
