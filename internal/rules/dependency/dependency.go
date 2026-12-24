package dependency

import (
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/rules"
)

var considered = map[graph.Relation]string{
	graph.RelClaim:          "PersistentVolumeClaim",
	graph.RelConfigMap:      "ConfigMap",
	graph.RelSecret:         "Secret",
	graph.RelPullSecret:     "image pull Secret",
	graph.RelGoverning:      "governing Service",
	graph.RelScales:         "scale target",
	graph.RelSnapshotSource: "snapshot source claim",
}

func Rules() []rules.Rule {
	return []rules.Rule{
		{
			ID: "KT-GRAPH-001", Version: "1", Category: "dependency", Priority: "P0",
			Title: "Referenced objects are accounted for",
			Doc: rules.Doc{
				Problem:     "Workloads wait or fail when a claim, ConfigMap or Secret that they reference is not deployed with them.",
				AppliesTo:   "References to PersistentVolumeClaims, ConfigMaps, Secrets, governing Services, scale targets, and the source claims of clones and snapshots.",
				Fields:      []string{"the referencing field"},
				Evidence:    "The supplied manifests and operator declarations of existing objects.",
				Semantics:   "Passes when the object is in the bundle or declared present, and for the kube-root-ca.crt ConfigMap that Kubernetes 1.20 and later publishes in every namespace. Fails with a blocker when it is declared missing. Unknown when it is only absent from the bundle; optional references are reported with information severity.",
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
		} else {
			a := ctx.Target.Object(e.To)
			switch {
			case a.State == facts.Present:
				r = rules.Pass(e.From, e.Field, "The %s %s is declared present on the target.", role, label)
			case a.State == facts.Absent && !e.Optional:
				r = rules.Fail(rules.Blocker, e.From, e.Field, "The %s %s is not in the supplied manifests and is declared missing on the target.", role, label)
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
	return out
}
