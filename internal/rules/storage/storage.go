package storage

import (
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	classRef    = "https://kubernetes.io/docs/concepts/storage/storage-classes/"
	volumeRef   = "https://kubernetes.io/docs/concepts/storage/persistent-volumes/"
	snapshotRef = "https://kubernetes.io/docs/concepts/storage/volume-snapshots/"

	limitProvisioning = "No volume provisioning, attachment or data restore was attempted."
	defaultClass      = "default StorageClass"
)

func Rules() []rules.Rule {
	return []rules.Rule{
		{
			ID: "KT-STOR-001", Version: "1", Category: "storage", Priority: "P0",
			Title: "Named StorageClass exists on the target",
			Doc: rules.Doc{
				Problem:     "A claim that names a missing StorageClass stays Pending unless a matching volume was created in advance.",
				AppliesTo:   "PersistentVolumeClaims, StatefulSet claim templates and generic ephemeral volumes that name a class.",
				Fields:      []string{"/spec/storageClassName", "/spec/volumeClaimTemplates/*/spec/storageClassName", "volumes/*/ephemeral/volumeClaimTemplate/spec/storageClassName"},
				Evidence:    "Complete StorageClass inventory of the target, StorageClass and PersistentVolume objects in the bundle, and operator mappings.",
				Semantics:   "Passes when the class exists. Fails with a blocker when the inventory is complete, the class is absent and nothing in the bundle provides it. Fails with a warning when an operator mapping names an existing replacement, because the manifest still has to change. Unknown when the inventory is forbidden or partial, when the class is only planned in the bundle, or when the claim binds statically.",
				Limitations: []string{"A matching class name does not prove equivalent performance, access modes, topology or data.", "PersistentVolumes that already exist on the target are not inspected."},
				Remediation: "Choose and validate a target class with equivalent required capabilities; plan data transfer separately.",
				References:  []string{classRef, volumeRef},
			},
			Evaluate: named,
		},
		{
			ID: "KT-STOR-002", Version: "2", Category: "storage", Priority: "P0",
			Title: "Omitted or empty StorageClass has a defined meaning on the target",
			Doc: rules.Doc{
				Problem:     "An omitted class uses the target's default, while an explicitly empty class turns dynamic provisioning off. The two are often confused.",
				AppliesTo:   "Claims and claim templates that omit storageClassName or set it to an empty string.",
				Fields:      []string{"/spec/storageClassName"},
				Evidence:    "StorageClass inventory including default annotations.",
				Semantics:   "Passes when exactly one default class exists. Fails with a warning when a complete inventory has no default. Unknown when several defaults exist, when a declaration contradicts the default, when the default is only planned or the manifests switch it off, when the inventory is incomplete, or when an explicitly empty class depends on a pre-created volume.",
				Limitations: []string{"A default class does not guarantee that provisioning succeeds."},
				Remediation: "Name the intended class explicitly so the result does not depend on cluster defaults.",
				References:  []string{classRef + "#default-storageclass"},
			},
			Evaluate: omitted,
		},
		{
			ID: "KT-STOR-003", Version: "1", Category: "storage", Priority: "P0", NeedsSource: true,
			Title: "Provisioner differs between source and target",
			Doc: rules.Doc{
				Problem:     "Two classes can share a name and still be backed by different drivers with different semantics and no shared data.",
				AppliesTo:   "Claims whose effective class can be resolved in the source profile.",
				Fields:      []string{"/spec/storageClassName"},
				Evidence:    "StorageClass inventories of both the source and target profiles, plus operator mappings.",
				Semantics:   "Passes when both provisioners are equal. Fails with a warning when they differ. Unknown when either side cannot be resolved. A difference is an advisory about data movement and not a claim of incompatibility.",
				Limitations: []string{"Data does not move with a manifest, even when the provisioner is the same."},
				Remediation: "Plan backup and restore or replication, and compare volume features of the two drivers.",
				References:  []string{"https://velero.io/docs/main/migration-case/"},
			},
			Evaluate: provisioner,
		},
		{
			ID: "KT-STOR-004", Version: "2", Category: "storage", Priority: "P1",
			Title: "Requested access and volume modes are supported",
			Doc: rules.Doc{
				Problem:     "Access modes such as ReadWriteMany depend on the driver, and the StorageClass API does not say what a driver supports.",
				AppliesTo:   "Claims and claim templates that request access modes from a class.",
				Fields:      []string{"/spec/accessModes", "/spec/volumeMode"},
				Evidence:    "An operator declaration of supported access and volume modes for the class.",
				Semantics:   "Passes when a declaration includes every requested mode. Fails with a blocker only when the declaration excludes a requested mode. Unknown when no authoritative statement exists, or when the claim names a PersistentVolume, which then decides.",
				Limitations: []string{"Support is taken from operator-supplied evidence and is not tested."},
				Remediation: "Confirm support in the driver documentation and record it as a declaration.",
				References:  []string{volumeRef + "#access-modes"},
			},
			Evaluate: modes,
		},
		{
			ID: "KT-STOR-005", Version: "1", Category: "storage", Priority: "P1",
			Title: "StatefulSet claim templates can be satisfied as written",
			Doc: rules.Doc{
				Problem:     "volumeClaimTemplates cannot be changed on an existing StatefulSet, so a class correction after deployment means recreating it.",
				AppliesTo:   "StatefulSet volumeClaimTemplates that name a class.",
				Fields:      []string{"/spec/volumeClaimTemplates/*"},
				Evidence:    "The dependency graph and the StorageClass inventory.",
				Semantics:   "Passes when the template names a class that exists. Fails with a warning that shares the KT-STOR-001 root cause when the class is confirmed missing. Unknown when the class cannot be resolved, is only planned, or when the claim may bind statically.",
				Limitations: []string{"Claims already created by an existing StatefulSet are not inspected."},
				Remediation: "Correct the class before the first deployment on the target.",
				References:  []string{"https://kubernetes.io/docs/concepts/workloads/controllers/statefulset/#volume-claim-templates"},
			},
			Evaluate: templates,
		},
		{
			ID: "KT-STOR-006", Version: "1", Category: "storage", Priority: "P1",
			Title: "Volume snapshot dependencies are available",
			Doc: rules.Doc{
				Problem:     "Snapshots belong to one driver and one storage backend, so a snapshot API on both sides does not make a snapshot portable.",
				AppliesTo:   "VolumeSnapshot objects and claims that restore from a VolumeSnapshot.",
				Fields:      []string{"/spec/volumeSnapshotClassName", "/spec/dataSource", "/spec/dataSourceRef"},
				Evidence:    "Discovery of snapshot.storage.k8s.io and the VolumeSnapshotClass inventory.",
				Semantics:   "Passes when the named VolumeSnapshotClass exists. Fails with a blocker when the snapshot API or a named class is confirmed absent. Unknown when the snapshot API or class is only planned, or when a restore depends on snapshot data that has to exist on the target.",
				Limitations: []string{"API availability is not proof that a snapshot can be restored across providers."},
				Remediation: "Use a backup tool with a data mover for cross-provider restores.",
				References:  []string{snapshotRef},
			},
			Evaluate: snapshots,
		},
		{
			ID: "KT-STOR-007", Version: "1", Category: "storage", Priority: "P1",
			Title: "Node-local storage dependency",
			Doc: rules.Doc{
				Problem:     "hostPath and local volumes tie a workload to files on particular nodes.",
				AppliesTo:   "Pod templates with hostPath volumes and PersistentVolumes with hostPath or local sources.",
				Fields:      []string{"volumes/*/hostPath", "/spec/hostPath", "/spec/local"},
				Evidence:    "The supplied manifests alone.",
				Semantics:   "Fails with a warning whenever the dependency is present.",
				Limitations: []string{"The rule cannot tell whether the path holds data that must be moved. The path itself is not printed."},
				Remediation: "Confirm that the path exists on every eligible target node, or move to a provisioned volume.",
				References:  []string{"https://kubernetes.io/docs/concepts/storage/volumes/#hostpath"},
			},
			Evaluate: nodeLocal,
		},
		{
			ID: "KT-STOR-008", Version: "1", Category: "storage", Priority: "P0",
			Title: "Storage driver is installed on the target",
			Doc: rules.Doc{
				Problem:     "A volume or class that names the driver of another platform is accepted by the API server, and then the claim stays Pending or the Pod never starts.",
				AppliesTo:   "StorageClasses, VolumeSnapshotClasses, VolumeSnapshotContents, VolumeAttributesClasses, PersistentVolumes and mounted Pod volumes that need a CSI driver or an in-tree volume type, and claims whose class on the target uses a cloud driver.",
				Fields:      []string{"/provisioner", "/driver", "/driverName", "/spec/driver", "/spec/csi/driver", "volumes/*/csi/driver", "in-tree volume sources", "/spec/storageClassName"},
				Evidence:    "Complete CSIDriver inventory and server version of the target, the optional controller states, CSIDriver objects in the bundle, and operator declarations.",
				Semantics:   "Passes when the driver is registered on the target, or declared present where that contradicts nothing. Also passes when the controller of a provisioner that does not register itself had a ready replica or is declared. Fails with a blocker when a driver that is known to register itself is confirmed absent, or when the target version no longer supports the in-tree volume type; the severity is a warning for a supplied class that no claim in the bundle needs for provisioning. Unknown when the inventory is incomplete, when the driver is only planned in the bundle, when an older target can still use a built-in plugin, when a claim may bind to a supplied volume instead, or when the driver is not known to register itself.",
				Limitations: []string{"A registered driver can still be unhealthy or lack cloud permissions.", "The disk or share behind a PersistentVolume is not looked up.", "Volumes that no container mounts are ignored, because the kubelet does not set them up.", "NFS, iSCSI, Fibre Channel and FlexVolume depend on nodes and networks that are not inspected."},
				Remediation: "Use a storage class or volume that a driver on the target can serve, or install the driver where the target platform supports it.",
				References:  []string{driverRef, removedRef},
			},
			Evaluate: drivers,
		},
		{
			ID: "KT-STOR-009", Version: "1", Category: "storage", Priority: "P1",
			Title: "Volume topology matches the target nodes",
			Doc: rules.Doc{
				Problem:     "A volume that belongs to one zone can be attached only in that zone, so its Pods stay Pending on a cluster without nodes there.",
				AppliesTo:   "PersistentVolumes with node affinity or zone labels, and workloads whose volumes or StorageClasses are limited to zones.",
				Fields:      []string{"/spec/nodeAffinity", "/metadata/labels/topology.kubernetes.io~1zone", "spec/volumes"},
				Evidence:    "The optional node groups with their zones, and the zones that a StorageClass allows.",
				Semantics:   "Passes when an observed node group satisfies the volume, and for a workload also its node constraints. Fails with a blocker when no observed node can attach a supplied volume, and with a warning when zones of the workload and its storage do not overlap. Unknown when node groups were not collected completely or the constraint uses other labels.",
				Limitations: []string{"PersistentVolumes that already exist on the target are not collected.", "Nodes that an autoscaler could add are not considered."},
				Remediation: "Restore the data into volumes that the target provisions, and align the zones.",
				References:  []string{"https://kubernetes.io/docs/concepts/storage/persistent-volumes/#node-affinity", "https://kubernetes.io/docs/concepts/storage/storage-classes/#allowed-topologies"},
			},
			Evaluate: volumeTopology,
		},
	}
}

func classRequirement(name string) string { return rules.Requirement("StorageClass", name) }

func tail(c graph.Claim, last string) []string {
	var out []string
	if c.Label != "" {
		out = append(out, c.Label)
	}
	return append(out, last)
}

func paths(ctx *rules.Context, c graph.Claim, last string) [][]string {
	return ctx.Graph.Paths(c.Object, tail(c, last)...)
}

func planned(ctx *rules.Context, name string) *input.Object {
	return ctx.Graph.Find(contract.ResourceKey{Group: "storage.k8s.io", Kind: "StorageClass", Name: name})
}

func suppliedVolumeClasses(ctx *rules.Context) map[string]bool {
	out := map[string]bool{}
	for _, o := range ctx.Graph.OfKind("", "PersistentVolume") {
		out[input.String(o.Body, "spec", "storageClassName")] = true
	}
	return out
}

func staticVolume(volumeClasses map[string]bool, c graph.Claim) (string, bool) {
	if c.VolumeName != "" {
		return "the claim names a specific PersistentVolume", true
	}
	if volumeClasses[c.Class] {
		return "the supplied manifests include a PersistentVolume with the same class", true
	}
	return "", false
}

func named(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	volumes := suppliedVolumeClasses(ctx)
	for _, c := range ctx.Graph.Claims {
		if c.Mode != graph.ClassNamed {
			continue
		}
		_, a := ctx.Target.StorageClass(c.Class)
		mapping, mapped := ctx.Mappings[c.Class]
		static, isStatic := staticVolume(volumes, c)
		var r rules.Result
		switch {
		case a.State == facts.Present:
			r = rules.Pass(c.Object, c.ClassField, "StorageClass %q is present on the target.", c.Class)
		case planned(ctx, c.Class) != nil:
			r = rules.Planned(c.Object, c.ClassField, "StorageClass %q is a planned prerequisite: the supplied manifests define it, and it has not been observed on the target.", c.Class).
				Limit("The provisioner behind the planned class was not verified.")
			r.Remediation = "Apply the StorageClass first and confirm that its provisioner is installed."
		case a.State == facts.Absent && mapped:
			r = mappedResult(ctx, c, mapping)
		case a.State == facts.Absent && isStatic:
			r = rules.Unknown(rules.Warning, c.Object, c.ClassField, "StorageClass %q is not present on the target, but %s, so static binding may still work.", c.Class, static)
			r.Missing = append(r.Missing, "persistentVolumes: not collected")
			r.Remediation = "Confirm that a matching PersistentVolume exists on the target before deploying."
		case a.State == facts.Absent:
			r = rules.Fail(rules.Blocker, c.Object, c.ClassField, "StorageClass %q %s.%s", c.Class, rules.Missing(a), alternatives(ctx)).
				Limit("Pre-created PersistentVolumes on the target that use this class name were not inspected.")
			r.Remediation = "Choose and validate a target class with equivalent required capabilities; plan data transfer separately."
		default:
			r = rules.Unknown(rules.Warning, c.Object, c.ClassField, "Whether StorageClass %q exists on the target is unknown: %s.", c.Class, a.Reason)
			r.Remediation = "Collect the StorageClass inventory with a role that may list storageclasses."
		}
		r.Requirement = classRequirement(c.Class)
		r.Paths = paths(ctx, c, r.Requirement)
		out = append(out, r.With(a).Limit(limitProvisioning))
	}
	return out
}

func mappedResult(ctx *rules.Context, c graph.Claim, m rules.Mapping) rules.Result {
	_, to := ctx.Target.StorageClass(m.To)
	if to.State == facts.Present {
		r := rules.Fail(rules.Warning, c.Object, c.ClassField, "StorageClass %q is not present on the target. The declared mapping to %q resolves to an existing class, but this manifest still names %q.", c.Class, m.To, c.Class).
			Limit("The mapping states intent. Volume behaviour and data portability between the two classes were not verified.")
		r.Remediation = "Render the manifest with the mapped class, then test provisioning and restore on the target."
		return r
	}
	r := rules.Fail(rules.Blocker, c.Object, c.ClassField, "StorageClass %q is not present on the target, and the declared mapping to %q could not be confirmed either.", c.Class, m.To)
	r.Remediation = "Correct the mapping so that it names a class in the target inventory."
	return r
}

func alternatives(ctx *rules.Context) string {
	classes := ctx.Target.Profile.Capabilities.StorageClasses.Value
	if len(classes) == 0 {
		return " The target has no StorageClasses."
	}
	names := make([]string, 0, 5)
	for i, s := range classes {
		if i == 5 {
			names = append(names, "and others")
			break
		}
		names = append(names, s.Name)
	}
	return " The target offers: " + strings.Join(names, ", ") + "."
}

func suppliedDefaults(ctx *rules.Context) (on []string, off map[string]bool) {
	off = map[string]bool{}
	for _, o := range ctx.Graph.OfKind("storage.k8s.io", "StorageClass") {
		marked, stated := false, false
		for _, annotation := range []string{evidence.AnnotationDefaultStorageClass, evidence.AnnotationDefaultStorageBeta} {
			v, ok := input.StringOK(o.Body, "metadata", "annotations", annotation)
			marked, stated = marked || v == "true", stated || ok
		}
		if marked {
			on = append(on, o.Key.Name)
		} else if stated {
			off[o.Key.Name] = true
		}
	}
	return on, off
}

func omitted(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, c := range ctx.Graph.Claims {
		var r rules.Result
		switch c.Mode {
		case graph.ClassEmpty:
			r = rules.Unknown(rules.Warning, c.Object, c.ClassField, "The claim sets an explicitly empty storage class, which disables dynamic provisioning and requires a pre-created PersistentVolume.").
				Limit("PersistentVolumes on the target were not inspected.")
			r.Missing = append(r.Missing, "persistentVolumes: not collected")
			r.Requirement = "pre-created PersistentVolume"
			r.Remediation = "Create a matching PersistentVolume on the target, or name a class if dynamic provisioning is intended."
		case graph.ClassOmitted:
			r = defaultResult(ctx, c)
			r.Requirement = defaultClass
		default:
			continue
		}
		r.Paths = paths(ctx, c, r.Requirement)
		out = append(out, r.Limit(limitProvisioning))
	}
	return out
}

func defaultResult(ctx *rules.Context, c graph.Claim) rules.Result {
	defaults, a := ctx.Target.DefaultStorageClasses()
	supplied, off := suppliedDefaults(ctx)
	if a.Known() && len(defaults) == 1 && len(supplied) == 0 && off[defaults[0].Name] {
		r := rules.Unknown(rules.Warning, c.Object, c.ClassField, "The claim relies on a default StorageClass. The target default is %q, and the supplied manifests switch that setting off.", defaults[0].Name)
		r.Missing = append(r.Missing, "storageClasses: default after the manifests are applied")
		r.Remediation = "Name a class explicitly."
		return r.With(a)
	}
	var pending []string
	for _, name := range supplied {
		observed := false
		for _, s := range defaults {
			observed = observed || s.Name == name
		}
		if !observed {
			pending = append(pending, name)
		}
	}
	var r rules.Result
	switch {
	case !a.Known():
		r = rules.Unknown(rules.Warning, c.Object, c.ClassField, "The claim relies on a default StorageClass, and the target default is unknown: %s.", a.Reason)
		r.Remediation = "Collect the StorageClass inventory, or name the class explicitly."
	case len(defaults)+len(pending) == 0:
		r = rules.Fail(rules.Warning, c.Object, c.ClassField, "The claim relies on a default StorageClass, and the complete target inventory has none.").
			Limit("The claim can still bind to a pre-created volume, or later if a default class is added.")
		r.Remediation = "Name a class explicitly or configure a default class on the target."
	case len(defaults) == 1 && len(pending) == 0:
		return rules.Pass(c.Object, c.ClassField, "The claim uses the target default StorageClass %q.", defaults[0].Name).With(a)
	case len(defaults) == 0 && len(pending) == 1:
		r = rules.Planned(c.Object, c.ClassField, "The default StorageClass %q is planned in the supplied manifests and has not been observed on the target.", pending[0])
		r.Remediation = "Apply the default StorageClass before the claim."
	default:
		names := append([]string{}, pending...)
		for _, s := range defaults {
			names = append(names, s.Name)
		}
		r = rules.Unknown(rules.Warning, c.Object, c.ClassField, "The claim relies on a default StorageClass, but several are marked as default: %s.", strings.Join(names, ", ")).
			Limit("Recent Kubernetes releases use the most recently created default class; creation times are not collected.")
		r.Missing = append(r.Missing, "storageClasses: ambiguous default")
		r.Remediation = "Name the intended class explicitly."
	}
	return r.With(a)
}

func resolveClass(t *facts.Target, c graph.Claim) (*contract.StorageClass, facts.Answer) {
	if c.Mode == graph.ClassNamed {
		class, a := t.StorageClass(c.Class)
		if a.State != facts.Present {
			return nil, a
		}
		return class, a
	}
	defaults, a := t.DefaultStorageClasses()
	if a.State == facts.Present && len(defaults) == 1 {
		return &defaults[0], a
	}
	if a.State == facts.Present {
		a.State = facts.Unknown
		a.Missing = append(a.Missing, "storageClasses: ambiguous default")
	}
	return nil, a
}

func effectiveClass(ctx *rules.Context, class string) string {
	m, ok := ctx.Mappings[class]
	if !ok {
		return class
	}
	if _, a := ctx.Target.StorageClass(class); a.State == facts.Present {
		return class
	}
	return m.To
}

func provisioner(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, c := range ctx.Graph.Claims {
		if c.Mode == graph.ClassEmpty {
			continue
		}
		from, sourceAnswer := resolveClass(ctx.Source, c)
		target := c
		if c.Mode == graph.ClassNamed {
			target.Class = effectiveClass(ctx, c.Class)
		}
		to, a := resolveClass(ctx.Target, target)
		label := defaultClass
		requirement := defaultClass
		if c.Mode == graph.ClassNamed {
			label = "StorageClass \"" + c.Class + "\""
			requirement = classRequirement(c.Class)
		}
		var r rules.Result
		switch {
		case from == nil:
			r = rules.Unknown(rules.Information, c.Object, c.ClassField, "The source profile does not resolve the %s, so provisioners cannot be compared.", label)
			r.Missing = append(r.Missing, "source profile: "+label+" unresolved")
			r.Remediation = "Collect the source profile from the cluster where this workload runs today."
		case to == nil:
			r = rules.Unknown(rules.Information, c.Object, c.ClassField, "The source uses provisioner %q for the %s, and the target has no resolvable counterpart.", from.Provisioner, label)
			r.Missing = append(r.Missing, "target profile: "+label+" unresolved")
			r.Remediation = "Resolve the missing class first, then compare provisioners."
		case from.Provisioner == to.Provisioner:
			r = rules.Pass(c.Object, c.ClassField, "Source and target both use provisioner %q for the %s.", to.Provisioner, label)
		default:
			r = rules.Fail(rules.Warning, c.Object, c.ClassField, "The provisioner changes from %q on the source to %q on the target for the %s.", from.Provisioner, to.Provisioner, label)
			r.Remediation = "Plan data movement, and compare access modes, expansion, topology and snapshot support of the two drivers."
		}
		r.Requirement = requirement
		r.Paths = paths(ctx, c, requirement)
		r.Limitations = append(r.Limitations, sourceAnswer.Limitations...)
		for _, id := range sourceAnswer.Evidence {
			r.Evidence = append(r.Evidence, rules.SourceEvidencePrefix+id)
		}
		out = append(out, r.With(a).Limit("Existing volume data does not move with the manifest."))
	}
	return out
}

func contains(list []string, item string) bool {
	for _, s := range list {
		if s == item {
			return true
		}
	}
	return false
}

func modes(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, c := range ctx.Graph.Claims {
		if c.Mode == graph.ClassEmpty || len(c.AccessModes) == 0 {
			continue
		}
		class := c.Class
		if c.Mode == graph.ClassNamed {
			class = effectiveClass(ctx, class)
		} else {
			resolved, _ := resolveClass(ctx.Target, c)
			if resolved == nil {
				continue
			}
			class = resolved.Name
		}
		access, volume, a := ctx.Target.StorageSupport(class)
		field := strings.TrimSuffix(c.Field, "/spec") + "/spec/accessModes"
		wanted := strings.Join(c.AccessModes, ", ") + " with volume mode " + c.VolumeMode
		var unsupported []string
		var unstated []string
		if a.State == facts.Present {
			for _, m := range c.AccessModes {
				switch {
				case len(access) == 0:
					unstated = append(unstated, m)
				case !contains(access, m):
					unsupported = append(unsupported, m)
				}
			}
			switch {
			case len(volume) == 0:
				unstated = append(unstated, "volume mode "+c.VolumeMode)
			case !contains(volume, c.VolumeMode):
				unsupported = append(unsupported, "volume mode "+c.VolumeMode)
			}
		}
		var r rules.Result
		switch {
		case len(unsupported) > 0 && c.VolumeName != "":
			r = rules.Unknown(rules.Warning, c.Object, field, "The claim names the PersistentVolume %q, so the volume decides whether %s is possible, and not StorageClass %q.", c.VolumeName, strings.Join(unsupported, ", "), class)
			r.Missing = append(r.Missing, "persistentVolumes: not collected")
			r.Remediation = "Check the access and volume modes of the PersistentVolume."
		case len(unsupported) > 0:
			r = rules.Fail(rules.Blocker, c.Object, field, "StorageClass %q is declared not to support %s.", class, strings.Join(unsupported, ", "))
			r.Remediation = "Use a class whose driver supports the requested modes, or change the workload."
		case a.State == facts.Present && len(unstated) == 0:
			r = rules.Pass(c.Object, field, "StorageClass %q is declared to support %s.", class, wanted)
		default:
			severity := rules.Information
			if c.VolumeMode != "Filesystem" || len(c.AccessModes) != 1 || c.AccessModes[0] != "ReadWriteOnce" {
				severity = rules.Warning
			}
			r = rules.Unknown(severity, c.Object, field, "Whether StorageClass %q supports %s is unknown; the StorageClass API does not report it.", class, wanted)
			if len(unstated) > 0 {
				r.Missing = append(r.Missing, "storageClass "+class+": no statement for "+strings.Join(unstated, ", "))
			}
			r.Remediation = "Check the driver documentation and record the supported modes in a declaration."
		}
		r.Requirement = "storage modes of " + classRequirement(class)
		r.Paths = paths(ctx, c, classRequirement(class))
		out = append(out, r.With(a))
	}
	return out
}

func templates(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	volumes := suppliedVolumeClasses(ctx)
	for _, c := range ctx.Graph.Claims {
		if c.Kind != graph.ClaimTemplate || c.Mode != graph.ClassNamed {
			continue
		}
		_, a := ctx.Target.StorageClass(c.Class)
		static, isStatic := staticVolume(volumes, c)
		var r rules.Result
		switch {
		case a.State == facts.Present:
			r = rules.Pass(c.Object, c.Field, "The claim template names a class that is present on the target.")
		case planned(ctx, c.Class) != nil:
			r = rules.Planned(c.Object, c.Field, "The claim template depends on StorageClass %q, which is planned in the supplied manifests.", c.Class)
			r.Remediation = "Apply the class before the StatefulSet."
		case a.State == facts.Absent && isStatic:
			r = rules.Unknown(rules.Warning, c.Object, c.Field, "The claim template names a class that is missing on the target, but %s, so static binding may still work. The template cannot be changed after creation.", static)
			r.Missing = append(r.Missing, "persistentVolumes: not collected")
			r.Remediation = "Confirm that matching PersistentVolumes exist before the first deployment."
		case a.State == facts.Absent:
			r = rules.Fail(rules.Warning, c.Object, c.Field, "The claim template names a missing class and cannot be corrected in place after the StatefulSet is created.")
			r.Remediation = "Change the template before the first deployment; afterwards the StatefulSet has to be recreated."
		default:
			r = rules.Unknown(rules.Warning, c.Object, c.Field, "The claim template cannot be changed after creation, and whether its class exists on the target is unknown.")
			r.Remediation = "Resolve the class before the first deployment."
		}
		r.Requirement = classRequirement(c.Class)
		r.Paths = paths(ctx, c, r.Requirement)
		out = append(out, r.With(a))
	}
	return out
}

const snapshotGroup = "snapshot.storage.k8s.io"

func snapshotAPI(ctx *rules.Context) facts.Answer {
	versions := ctx.Target.ServedVersions(snapshotGroup, "VolumeSnapshot")
	version := "v1"
	if len(versions) > 0 {
		version = versions[len(versions)-1]
	}
	return ctx.Target.API(snapshotGroup, version, "VolumeSnapshot")
}

func snapshots(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, o := range ctx.Graph.Objects {
		if o.Key.Group != snapshotGroup || o.Key.Kind != "VolumeSnapshot" {
			continue
		}
		class := input.String(o.Body, "spec", "volumeSnapshotClassName")
		if class == "" {
			r := rules.Unknown(rules.Warning, o, "/spec/volumeSnapshotClassName", "The snapshot relies on a default VolumeSnapshotClass for its driver, which was not resolved.")
			r.Missing = append(r.Missing, "volumeSnapshotClasses: default per driver")
			r.Requirement = "default VolumeSnapshotClass"
			r.Remediation = "Name the snapshot class explicitly."
			r.Paths = ctx.Graph.Paths(o, r.Requirement)
			out = append(out, r)
			continue
		}
		_, a := ctx.Target.VolumeSnapshotClass(class)
		inBundle := ctx.Graph.Find(contract.ResourceKey{Group: snapshotGroup, Kind: "VolumeSnapshotClass", Name: class}) != nil
		field := "/spec/volumeSnapshotClassName"
		var r rules.Result
		switch {
		case a.State == facts.Present:
			r = rules.Pass(o, field, "VolumeSnapshotClass %q is present on the target.", class)
		case inBundle:
			r = rules.Planned(o, field, "VolumeSnapshotClass %q is planned in the supplied manifests.", class)
			r.Remediation = "Apply the snapshot class first and confirm that its driver supports snapshots."
		case a.State == facts.Absent:
			r = rules.Fail(rules.Blocker, o, field, "VolumeSnapshotClass %q is not present on the target.", class)
			r.Remediation = "Install the snapshot controller and a class for the target driver."
		default:
			r = rules.Unknown(rules.Warning, o, field, "Whether VolumeSnapshotClass %q exists on the target is unknown: %s.", class, a.Reason)
			r.Remediation = "Collect the VolumeSnapshotClass inventory."
		}
		r.Requirement = rules.Requirement("VolumeSnapshotClass", class)
		r.Paths = ctx.Graph.Paths(o, r.Requirement)
		out = append(out, r.With(a).Limit("Snapshot creation and restore were not attempted."))
	}
	for _, c := range ctx.Graph.Claims {
		for _, e := range ctx.Graph.From(c.Object) {
			own := strings.HasPrefix(e.Field, strings.TrimSuffix(c.Field, "/spec")+"/spec/dataSource")
			if e.Relation != graph.RelDataSource || !own || e.To.Kind != "VolumeSnapshot" || e.To.Group != snapshotGroup {
				continue
			}
			a := snapshotAPI(ctx)
			var r rules.Result
			switch {
			case a.State == facts.Absent && ctx.Graph.Find(contract.ResourceKey{Group: "apiextensions.k8s.io", Kind: "CustomResourceDefinition", Name: "volumesnapshots." + snapshotGroup}) != nil:
				r = rules.Planned(c.Object, e.Field, "The claim restores from a VolumeSnapshot. The supplied manifests define the snapshot API, and it has not been observed on the target.")
				r.Severity = rules.Warning
				r.Missing = append(r.Missing, "snapshot data on the target: not collected")
				r.Remediation = "Install the snapshot API and controller first, then move the data and test the restore."
			case a.State == facts.Absent:
				r = rules.Fail(rules.Blocker, c.Object, e.Field, "The claim restores from a VolumeSnapshot, and the target does not serve the snapshot API.")
				r.Remediation = "Install the snapshot API and controller, or restore the data another way."
			default:
				r = rules.Unknown(rules.Warning, c.Object, e.Field, "The claim restores from VolumeSnapshot %q, whose data has to exist on the target storage backend.", e.To.Name)
				r.Missing = append(r.Missing, "snapshot data on the target: not collected")
				r.Remediation = "Move the data with a backup tool or data mover, and test the restore."
			}
			r.Requirement = rules.Requirement("VolumeSnapshot", e.To.Name)
			r.Paths = paths(ctx, c, r.Requirement)
			out = append(out, r.With(a).Limit("API availability is not proof of a cross-provider restore."))
		}
	}
	return out
}

func nodeLocal(ctx *rules.Context) []rules.Result {
	const limit = "Whether the location holds data that must be moved cannot be inferred."
	var out []rules.Result
	for _, w := range ctx.Graph.Workloads {
		for _, v := range w.Volumes() {
			if input.Map(v.Body, "hostPath") == nil {
				continue
			}
			r := rules.Fail(rules.Warning, w.Object, v.Field+"/hostPath", "Volume %q uses a path on the node, which ties the workload to node contents.", v.Name).Limit(limit)
			r.Requirement = "node-local storage"
			r.Paths = ctx.Graph.Paths(w.Object, "hostPath volume/"+v.Name)
			r.Remediation = "Confirm that the path exists and is permitted on the target nodes, or use a provisioned volume."
			out = append(out, r)
		}
	}
	for _, o := range ctx.Graph.Objects {
		if o.Key.Group != "" || o.Key.Kind != "PersistentVolume" {
			continue
		}
		for _, source := range []string{"hostPath", "local"} {
			if input.Map(o.Body, "spec", source) == nil {
				continue
			}
			r := rules.Fail(rules.Warning, o, "/spec/"+source, "The PersistentVolume is backed by storage on a node of the original cluster.").Limit(limit)
			r.Requirement = "node-local storage"
			r.Paths = ctx.Graph.Paths(o)
			r.Remediation = "Recreate the volume on the target and move its data separately."
			out = append(out, r)
		}
	}
	return out
}
