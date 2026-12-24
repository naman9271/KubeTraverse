package dependency

import (
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

var considered = map[graph.Relation]string{
	graph.RelClaim:          "PersistentVolumeClaim",
	graph.RelConfigMap:      "ConfigMap",
	graph.RelSecret:         "Secret",
	graph.RelPullSecret:     "image pull Secret",
	graph.RelPriorityClass:  "PriorityClass",
	graph.RelAttributes:     "VolumeAttributesClass",
	graph.RelDeviceClass:    "DeviceClass",
	graph.RelResourceClaim:  "resource claim",
	graph.RelGoverning:      "governing Service",
	graph.RelScales:         "scale target",
	graph.RelSnapshotSource: "snapshot source claim",
	graph.RelSecretStore:    "secret store",
}

func Rules() []rules.Rule {
	return []rules.Rule{
		{
			ID: "KT-GRAPH-001", Version: "2", Category: "dependency", Priority: "P0",
			Title: "Referenced objects are accounted for",
			Doc: rules.Doc{
				Problem:     "Workloads wait or fail when a claim, ConfigMap, Secret or PriorityClass that they reference is not deployed with them.",
				AppliesTo:   "References to PersistentVolumeClaims, ConfigMaps, Secrets, PriorityClasses, VolumeAttributesClasses, DeviceClasses, resource claims, governing Services, scale targets, external secret stores, and the source claims of clones and snapshots. Also the namespace of every object, when the snapshot shows that it does not exist.",
				Fields:      []string{"the referencing field"},
				Evidence:    "The supplied manifests, the PriorityClass inventory and namespace policies of the target, and operator declarations of existing objects.",
				Semantics:   "Passes when the object is in the bundle or declared present, and for the kube-root-ca.crt ConfigMap that Kubernetes 1.20 and later publishes in every namespace and the two system PriorityClasses. Also passes when an observed PriorityClass exists. Fails with a blocker when the object is declared missing, and when a PriorityClass is not in the complete inventory of the target. The severity is a warning for a missing governing Service or image pull Secret, because the Pods can still start, and for a namespace that does not exist yet, because deployment tools can create it. Unknown when it is only absent from the bundle; optional references, and Secrets that a supplied ExternalSecret, SealedSecret or Certificate creates, are reported with information severity.",
				Limitations: []string{"Secrets are identified by name only and are never requested from the target.", "Keys inside a ConfigMap or Secret are not compared."},
				Remediation: "Include the object in the assessed input, or declare that it exists on the target.",
				References:  []string{"https://kubernetes.io/docs/concepts/configuration/secret/"},
			},
			Evaluate: evaluate,
		},
	}
}

func rootCertificate(ctx *rules.Context, e graph.Edge) (bool, facts.Answer) {
	if e.Relation != graph.RelConfigMap || e.To.Name != "kube-root-ca.crt" {
		return false, facts.Answer{}
	}
	major, minor, a := ctx.Target.ServerVersion()
	return a.State == facts.Present && (major > 1 || minor >= 20), a
}

func systemPriority(e graph.Edge) bool {
	return e.Relation == graph.RelPriorityClass && (e.To.Name == "system-cluster-critical" || e.To.Name == "system-node-critical")
}

func evaluate(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, e := range ctx.Graph.Edges {
		role, ok := considered[e.Relation]
		if e.Relation == graph.RelDataSource && e.To.Group == "" && e.To.Kind == "PersistentVolumeClaim" {
			role, ok = "source claim", true
		}
		if !ok {
			continue
		}
		label := e.To.String()
		var r rules.Result
		if e.Target != nil {
			r = rules.Pass(e.From, e.Field, "The %s %s is in the supplied manifests.", role, label)
		} else if published, a := rootCertificate(ctx, e); published {
			r = rules.Pass(e.From, e.Field, "The %s %s is published in every namespace by the Kubernetes control plane.", role, label).With(a)
		} else if systemPriority(e) {
			r = rules.Pass(e.From, e.Field, "The %s %s is built into Kubernetes.", role, label)
		} else if producer := ctx.Graph.Producer(e.To); producer != nil {
			r = rules.Planned(e.From, e.Field, "The %s %s is created by %s in the supplied manifests, once its controller runs on the target.", role, label, producer.Key.String())
			r.Remediation = "Confirm that the controller runs on the target and can reach its source."
		} else {
			a := ctx.Target.Object(e.To)
			known := "is declared"
			if e.Relation == graph.RelPriorityClass {
				if a = ctx.Target.PriorityClass(e.To); a.Status == contract.StatusObserved {
					known = "is"
				}
			}
			switch {
			case a.State == facts.Present:
				r = rules.Pass(e.From, e.Field, "The %s %s %s present on the target.", role, label, known)
			case a.State == facts.Absent && !e.Optional:
				r = rules.Fail(severityOf(e.Relation), e.From, e.Field, "The %s %s is not in the supplied manifests and %s missing on the target.", role, label, known)
				r.Remediation = "Create the object on the target before the workload."
			case e.Optional:
				r = rules.Unknown(rules.Information, e.From, e.Field, "The optional %s %s is not in the supplied manifests; the workload starts without it.", role, label)
				r.Remediation = "Include the object if the workload is expected to use it."
			default:
				r = rules.Unknown(rules.Warning, e.From, e.Field, "The %s %s is not in the supplied manifests, and its presence on the target is unknown.", role, label)
				r.Remediation = "Include the object in the assessed input, or declare that it exists on the target."
			}
			r = r.With(a)
		}
		r.Requirement = label
		r.Paths = ctx.Graph.Paths(e.From, label)
		out = append(out, r)
	}
	return append(out, namespaces(ctx)...)
}

func severityOf(r graph.Relation) contract.Severity {
	if r == graph.RelGoverning || r == graph.RelPullSecret {
		return rules.Warning
	}
	return rules.Blocker
}

func namespaces(ctx *rules.Context) []rules.Result {
	const field = "/metadata/namespace"
	answers := map[string]facts.Answer{}
	var out []rules.Result
	for _, o := range ctx.Graph.Objects {
		name := o.Key.Namespace
		if name == "" {
			continue
		}
		a, ok := answers[name]
		if !ok {
			_, a = ctx.Target.Namespace(name)
			answers[name] = a
		}
		if a.State != facts.Absent {
			continue
		}
		key := contract.ResourceKey{Version: "v1", Kind: "Namespace", Name: name}
		var r rules.Result
		if ns := ctx.Graph.Find(key); ns != nil {
			r = rules.Planned(o, field, "Namespace %q does not exist on the target, and the supplied manifests create it.", name)
			r.Remediation = "Apply the Namespace before the objects in it."
		} else {
			r = rules.Fail(rules.Warning, o, field, "Namespace %q did not exist on the target when the snapshot was taken, and the supplied manifests do not create it.", name)
			r.Remediation = "Create the namespace first, or include it in the assessed input."
		}
		r.Requirement = rules.Requirement("Namespace", name)
		r.Paths = ctx.Graph.Paths(o, r.Requirement)
		out = append(out, r.With(a))
	}
	return out
}
