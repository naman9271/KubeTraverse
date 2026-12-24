package external

import (
	"sort"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/internal/rules/compute"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func Rules() []rules.Rule {
	return []rules.Rule{
		{
			ID: "KT-EVID-003", Version: "1", Category: "evidence", Priority: "P2", NeedsTests: true,
			Title: "Imported runtime test",
			Doc: rules.Doc{
				Problem:     "A test that ran in another environment says more than a static check, but only for the content and the place that it covered.",
				AppliesTo:   "Workload results in the files given with --evidence.",
				Fields:      []string{"/"},
				Evidence:    "The imported result with its producer, scope, time and digests.",
				Semantics:   "Passes when the test passed for exactly this object content. Fails with a warning when it failed. Unknown with information severity when the test was inconclusive, covered other content, is older than the maximum evidence age, or named a different version of the target profile.",
				Limitations: []string{"The result is reported as its producer recorded it. KubeTraverse did not run or repeat the test.", "A test in another environment does not prove that the workload runs on the target."},
				Remediation: "Read the output of the external test, correct the workload or the environment, and run it again.",
			},
			Evaluate: tests,
		},
		{
			ID: "KT-IMG-001", Version: "1", Category: "images", Priority: "P2",
			Title: "Images can be pulled for the platform of the target",
			Doc: rules.Doc{
				Problem:     "Images in the private registry of a cloud account, or in a registry inside the old cluster, are often out of reach after a move.",
				AppliesTo:   "Containers with an image from a private cloud registry or a cluster-local registry, and every image with an imported registry check.",
				Fields:      []string{"spec.containers[*].image", "spec.initContainers[*].image", "spec.ephemeralContainers[*].image"},
				Evidence:    "The image reference, imported registry checks, observed node platforms and declarations about registries.",
				Semantics:   "Passes when an imported check found the image for a platform of the target, or the registry is declared reachable. Fails with a blocker when the registry is declared unreachable, and with a warning when a check found no image or no matching platform. Unknown with a warning for private and cluster-local registries without evidence, and when a check was refused.",
				Limitations: []string{"No registry is contacted during an assessment.", "An imported check describes the machine that ran it. The nodes of the target can have other network rules and credentials."},
				Remediation: "Copy the image to a registry that the target can reach, or provide pull credentials and declare the registry.",
				References:  []string{"https://kubernetes.io/docs/concepts/containers/images/"},
			},
			Evaluate: images,
		},
	}
}

func stale(ctx *rules.Context, x *contract.ExternalEvidence) bool {
	return ctx.Target.Expired(x.RecordedAt)
}

func applies(ctx *rules.Context, x *contract.ExternalEvidence) bool {
	return x.Scope.ProfileID == "" || x.Scope.ProfileID == ctx.Target.ID()
}

func tests(ctx *rules.Context) []rules.Result {
	type entry struct {
		from   *contract.ExternalEvidence
		result contract.ExternalResult
	}
	latest := map[string]entry{}
	for _, x := range ctx.External {
		if !applies(ctx, x) {
			continue
		}
		for _, r := range x.Results {
			if r.Type != contract.ExternalWorkload || r.Resource == nil {
				continue
			}
			id := r.Resource.Identity()
			if old, ok := latest[id]; !ok || x.RecordedAt > old.from.RecordedAt || x.RecordedAt == old.from.RecordedAt && old.result.Outcome == contract.ExternalPassed {
				latest[id] = entry{x, r}
			}
		}
	}
	var out []rules.Result
	for _, o := range ctx.Graph.Objects {
		e, ok := latest[o.Identity()]
		if !ok {
			continue
		}
		name := evidence.SafeText(e.from.Producer.Name) + " in " + evidence.SafeText(e.from.Scope.Description)
		digest, err := o.Digest()
		unclear := ""
		switch {
		case err != nil || digest != e.result.ObjectDigest:
			unclear = "it covered different object content"
		case stale(ctx, e.from):
			unclear = "it is older than the maximum evidence age"
		case e.from.Scope.ProfileDigest != "" && e.from.Scope.ProfileDigest != ctx.Target.Digest():
			unclear = "it used a different version of the target profile"
		case e.result.Outcome == contract.ExternalInconclusive:
			unclear = "it was inconclusive"
			if e.result.Reason != "" {
				unclear += " (" + evidence.SafeText(e.result.Reason) + ")"
			}
		}
		var r rules.Result
		switch {
		case unclear != "":
			r = rules.Unknown(rules.Information, o, "/", "A runtime test by %s does not settle this result, because %s.", name, unclear)
			r.Missing = append(r.Missing, "external test "+e.from.ID+": not applicable")
			r.Remediation = "Run the external test again with the current manifests and profile."
		case e.result.Outcome == contract.ExternalPassed:
			r = rules.Pass(o, "/", "A runtime test by %s passed for this object.", name)
		default:
			r = rules.Fail(rules.Warning, o, "/", "A runtime test by %s failed for this object: %s.", name, reason(e.result))
			r.Remediation = "Read the output of the external test and correct the workload or the environment."
		}
		r.Evidence = append(r.Evidence, rules.ExternalEvidencePrefix+e.from.ID)
		r.Requirement = "runtime test of " + o.Key.String()
		r.Paths = ctx.Graph.Paths(o, r.Requirement)
		out = append(out, r.Limit("The result was imported. KubeTraverse did not run the test."))
	}
	return out
}

func reason(r contract.ExternalResult) string {
	if r.Reason == "" {
		return "no reason was recorded"
	}
	return strings.TrimSuffix(evidence.SafeText(r.Reason), ".")
}

func Registry(image string) string {
	first, _, found := strings.Cut(image, "/")
	if !found || !strings.ContainsAny(first, ".:") && first != "localhost" {
		return "docker.io"
	}
	return strings.ToLower(first)
}

func private(registry string) string {
	host, _, _ := strings.Cut(registry, ":")
	switch {
	case host == "localhost" || !strings.Contains(host, ".") || strings.HasSuffix(host, ".svc") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal"):
		return "a registry inside a cluster or private network"
	case strings.Contains(host, ".dkr.ecr."):
		return "a private registry of an AWS account"
	case strings.HasSuffix(host, ".azurecr.io") || strings.HasSuffix(host, ".azurecr.cn"):
		return "a private Azure Container Registry"
	case strings.HasSuffix(host, ".pkg.dev") || host == "gcr.io" || strings.HasSuffix(host, ".gcr.io"):
		return "a registry of a Google Cloud project"
	case strings.HasSuffix(host, ".ocir.io"):
		return "a registry of an Oracle Cloud tenancy"
	}
	return ""
}

func platformsOf(ctx *rules.Context, w *graph.Workload) ([]contract.Platform, bool) {
	nodes, a := ctx.Target.Nodes()
	if a.State != facts.Present || len(nodes.Platforms) == 0 {
		return nil, false
	}
	if len(nodes.Groups) == 0 {
		return nodes.Platforms, ctx.Target.CoverageOf(contract.SectionNodePlatforms).Conclusive()
	}
	seen := map[contract.Platform]bool{}
	var out []contract.Platform
	for _, g := range nodes.Groups {
		p := contract.Platform{OS: g.OS, Architecture: g.Architecture}
		if compute.Selects(w, g) != compute.FitNo && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out, len(out) > 0 && ctx.Target.CoverageOf(contract.SectionNodePlatforms).Conclusive() && !nodes.GroupsTruncated
}

func PrivateRegistry(image string) string { return private(Registry(image)) }

type check struct {
	from   *contract.ExternalEvidence
	result contract.ExternalResult
}

func images(ctx *rules.Context) []rules.Result {
	checks := map[string]check{}
	for _, x := range ctx.External {
		if !applies(ctx, x) || stale(ctx, x) {
			continue
		}
		for _, r := range x.Results {
			if r.Type != contract.ExternalImage {
				continue
			}
			if old, ok := checks[r.Image]; !ok || x.RecordedAt > old.from.RecordedAt {
				checks[r.Image] = check{x, r}
			}
		}
	}
	var out []rules.Result
	for _, w := range ctx.Graph.Workloads {
		for _, c := range w.Containers {
			image := input.String(c.Body, "image")
			if image == "" {
				continue
			}
			if r, ok := imageResult(ctx, w, w.Object, c.Field+"/image", image, checks); ok {
				r.Paths = ctx.Graph.Paths(w.Object, "Container/"+c.Name, r.Requirement)
				out = append(out, r)
			}
		}
	}
	return out
}

func imageResult(ctx *rules.Context, w *graph.Workload, o *input.Object, field, image string, checks map[string]check) (rules.Result, bool) {
	shown, registry := evidence.SafeText(image), evidence.SafeText(Registry(image))
	kind := private(Registry(image))
	declared := ctx.Target.ImageRegistry(Registry(image))
	c, checked := checks[image]
	var r rules.Result
	switch {
	case declared.State == facts.Present:
		r = rules.Pass(o, field, "The registry %s is declared reachable from the target.", registry).With(declared)
	case declared.State == facts.Absent:
		r = rules.Fail(rules.Blocker, o, field, "The image %s comes from the registry %s, which is declared unreachable from the target.", shown, registry).With(declared)
		r.Remediation = "Copy the image to a registry that the target can reach."
	case checked:
		r = judged(ctx, w, o, field, shown, c)
		r.Evidence = append(r.Evidence, rules.ExternalEvidencePrefix+c.from.ID)
		r = r.Limit("The registry check ran on another machine than the target nodes.")
	case kind != "":
		r = rules.Unknown(rules.Warning, o, field, "The image %s comes from %s, and whether the target can pull it is unknown.", shown, kind).With(declared)
		r.Remediation = "Copy the image to a registry that the target can reach, or provide pull credentials and declare the registry."
	default:
		return r, false
	}
	r.Requirement = "image " + shown
	return r, true
}

func judged(ctx *rules.Context, w *graph.Workload, o *input.Object, field, shown string, c check) rules.Result {
	switch c.result.Outcome {
	case contract.ExternalFailed:
		r := rules.Fail(rules.Warning, o, field, "A registry check did not find the image %s: %s.", shown, reason(c.result))
		r.Remediation = "Correct the image reference, or publish the image."
		return r
	case contract.ExternalInconclusive:
		r := rules.Unknown(rules.Warning, o, field, "A registry check could not confirm the image %s: %s.", shown, reason(c.result))
		r.Missing = append(r.Missing, "image "+shown+": registry check inconclusive")
		r.Remediation = "Provide pull credentials on the target and declare the registry, or use a registry that needs none."
		return r
	}
	platforms, known := platformsOf(ctx, w)
	if len(c.result.Platforms) == 0 {
		return rules.Pass(o, field, "A registry check found the image %s.", shown).Limit("The registry check recorded no platforms.")
	}
	offered := map[contract.Platform]bool{}
	var names []string
	for _, p := range c.result.Platforms {
		offered[p] = true
		names = append(names, evidence.SafeText(p.OS+"/"+p.Architecture))
	}
	sort.Strings(names)
	matching, missing := 0, []string{}
	for _, p := range platforms {
		if offered[p] {
			matching++
		} else {
			missing = append(missing, p.OS+"/"+p.Architecture)
		}
	}
	sort.Strings(missing)
	_, nodes := ctx.Target.Nodes()
	switch {
	case len(platforms) == 0:
		r := rules.Unknown(rules.Information, o, field, "A registry check found the image %s for %s, and the node platforms of the target are unknown.", shown, strings.Join(names, ", ")).With(nodes)
		if len(r.Missing) == 0 {
			r.Missing = []string{"nodePlatforms: no suitable platform observed"}
		}
		r.Remediation = "Collect the nodes with --include-nodes, if the operator permits it."
		return r
	case matching == 0 && known:
		r := rules.Fail(rules.Warning, o, field, "The image %s exists for %s only, and the suitable nodes of the target are %s.", shown, strings.Join(names, ", "), strings.Join(missing, ", ")).With(nodes)
		r.Remediation = "Build the image for the platform of the target."
		return r
	case len(missing) > 0:
		r := rules.Unknown(rules.Warning, o, field, "The image %s does not exist for %s, and the workload does not exclude such nodes.", shown, strings.Join(missing, ", ")).With(nodes)
		r.Missing = append(r.Missing, "image "+shown+": not available for every suitable node")
		r.Remediation = "Build the image for every platform, or select the supported architecture with a node selector."
		return r
	}
	return rules.Pass(o, field, "A registry check found the image %s for a platform of the target.", shown).With(nodes)
}
