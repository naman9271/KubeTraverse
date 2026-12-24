package plan

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/lockin"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	Evidence   = "evidence"
	Platform   = "platform"
	Identity   = "identity"
	Data       = "data"
	Manifests  = "manifests"
	Networking = "networking"
	Validation = "validation"
	Cutover    = "cutover"

	maxResources = 20
)

var phases = []string{Evidence, Platform, Identity, Data, Manifests, Networking, Validation, Cutover}

type kind struct {
	phase  string
	typ    string
	manual bool
	tools  []string
}

var byRule = map[string]kind{
	"KT-ADM-001": {Manifests, "change", true, nil}, "KT-ADM-002": {Manifests, "change", true, nil}, "KT-ADM-003": {Manifests, "investigate", true, nil}, "KT-ADM-004": {Manifests, "change", false, nil},
	"KT-ADM-005": {Manifests, "change", true, nil}, "KT-ADM-006": {Platform, "investigate", true, nil},
	"KT-API-001": {Manifests, "change", false, []string{"kubetraverse remediate"}}, "KT-API-002": {Platform, "install", false, nil}, "KT-API-003": {Manifests, "change", false, []string{"kubetraverse remediate"}},
	"KT-COMP-001": {Platform, "install", false, nil}, "KT-COMP-002": {Platform, "decide", true, nil}, "KT-COMP-003": {Platform, "install", false, nil}, "KT-COMP-004": {Manifests, "change", true, nil},
	"KT-COMP-005": {Manifests, "change", true, nil}, "KT-COMP-006": {Manifests, "change", true, nil}, "KT-COMP-007": {Platform, "decide", true, nil}, "KT-COMP-008": {Platform, "install", false, nil},
	"KT-GRAPH-001": {Manifests, "change", true, nil}, "KT-ID-001": {Identity, "decide", true, nil}, "KT-ID-002": {Identity, "change", true, nil}, "KT-ID-003": {Identity, "decide", true, nil},
	"KT-IMG-001": {Platform, "data", false, []string{"kubetraverse images"}},
	"KT-NET-001": {Platform, "install", false, nil}, "KT-NET-002": {Networking, "change", true, nil}, "KT-NET-003": {Networking, "install", false, nil}, "KT-NET-004": {Networking, "change", false, nil},
	"KT-NET-005": {Platform, "install", false, nil}, "KT-NET-006": {Networking, "change", true, nil}, "KT-OPS-001": {Platform, "install", false, nil}, "KT-OPS-002": {Platform, "decide", true, nil},
	"KT-STOR-001": {Platform, "decide", false, []string{"kubetraverse remediate"}}, "KT-STOR-002": {Platform, "decide", true, nil}, "KT-STOR-003": {Data, "data", true, []string{"Velero"}}, "KT-STOR-004": {Platform, "decide", true, nil},
	"KT-STOR-005": {Platform, "decide", true, nil}, "KT-STOR-006": {Platform, "install", false, nil}, "KT-STOR-007": {Data, "data", true, nil}, "KT-STOR-008": {Platform, "install", false, nil}, "KT-STOR-009": {Data, "data", true, nil},
	"KT-EVID-001": {Evidence, "investigate", false, []string{"kubetraverse snapshot"}}, "KT-EVID-002": {Evidence, "investigate", true, nil}, "KT-EVID-003": {Validation, "verify", false, []string{"kubetraverse sandbox test"}},
}

func short(k contract.ResourceKey) string { return evidence.SafeText(k.Unversioned().String()) }

type builder struct {
	report *contract.Report
	graph  *graph.Graph
	tasks  []contract.PlanTask
}

func Build(r *contract.Report, g *graph.Graph, source string, now time.Time) *contract.MigrationPlan {
	t := r.Targets[0]
	b := &builder{report: r, graph: g}
	b.findings()
	data := b.data()
	b.finish(data)
	b.order()
	p := &contract.MigrationPlan{
		SchemaVersion: contract.SchemaVersion, Kind: contract.KindPlan, Tool: version.Tool(), PlannedAt: now.UTC().Format(assess.TimeLayout),
		Source: evidence.SafeText(source), Target: t.ProfileID, InputDigest: r.Input.Digest, Status: assess.Verdict(t.Counts), Counts: t.Counts,
		ProviderDependencies: lockin.Of(g), Tasks: b.tasks, Waves: b.waves(),
		Limitations: append([]string{
			"This is a plan for people. Nothing in it was carried out, and no tool was started.",
			"Tasks of one wave have no known dependency on each other. The plan cannot see dependencies outside the supplied manifests.",
			"The size of the data, the time for the copy and the permitted downtime are not known to this tool.",
		}, r.Limitations...),
	}
	if text := assess.SetAside(t.Counts.Suppressed, assess.Excluded(r)); text != "" {
		p.Limitations = append([]string{"The plan has no tasks for what the configuration set aside: " + text + "."}, p.Limitations...)
	}
	if p.ProviderDependencies == nil {
		p.ProviderDependencies = []contract.ProviderDependency{}
	}
	return p
}

func title(rule kind, c contract.RootCause, unknown bool) string {
	if unknown {
		return "Find out: " + c.Requirement
	}
	switch rule.typ {
	case "install":
		return "Provide " + c.Requirement
	case "decide":
		return "Decide on " + c.Requirement
	case "data":
		return "Move " + c.Requirement
	case "investigate":
		return "Examine " + c.Requirement
	}
	return "Correct " + c.Requirement
}

func (b *builder) findings() {
	index := make(map[string]contract.Finding, len(b.report.Findings))
	for _, f := range b.report.Findings {
		index[f.ID] = f
	}
	for i, c := range b.report.RootCauses {
		if c.Outcome == contract.OutcomeFail && c.Severity == contract.SeverityInformation {
			continue
		}
		var lead contract.Finding
		seen := map[string]bool{}
		resources := []string{}
		for _, id := range c.FindingIDs {
			f := index[id]
			if lead.ID == "" || f.Outcome == c.Outcome && f.Severity == c.Severity && (lead.Outcome != c.Outcome || lead.Severity != c.Severity) {
				lead = f
			}
			for _, step := range append([]string{short(f.Resource)}, f.DependencyPath...) {
				if strings.HasPrefix(step, contract.KindProfile) || seen[step] || step == c.Requirement {
					continue
				}
				if step == short(f.Resource) || b.known(step) {
					seen[step] = true
					resources = append(resources, step)
				}
			}
		}
		sort.Strings(resources)
		k, ok := byRule[lead.RuleID]
		if !ok {
			k = kind{Manifests, "change", true, nil}
		}
		unknown := c.Outcome == contract.OutcomeUnknown
		task := contract.PlanTask{
			ID: fmt.Sprintf("task-%03d", i+1), Phase: k.phase, Title: evidence.SafeText(title(k, c, unknown)), Why: lead.Message, Type: k.typ, Manual: k.manual, Certainty: "confirmed",
			Blocking: c.Severity == contract.SeverityBlocker, DependsOn: []string{}, Resources: resources, FindingIDs: c.FindingIDs, Tools: k.tools,
		}
		if lead.Remediation != "" {
			task.Why += " " + lead.Remediation
		}
		if unknown {
			task.Type, task.Manual, task.Certainty = "investigate", true, "unknown"
			task.Phase, task.Tools = Evidence, nil
		}
		b.tasks = append(b.tasks, task)
	}
}

func (b *builder) known(step string) bool {
	for _, k := range []string{"PersistentVolumeClaim/", "StatefulSet/", "Deployment/", "DaemonSet/", "Job/", "CronJob/", "Pod/", "ReplicaSet/", "Service/", "Ingress/", "Gateway/", "HTTPRoute/", "ServiceAccount/"} {
		if strings.HasPrefix(step, k) {
			return true
		}
	}
	return false
}

func (b *builder) add(t contract.PlanTask) string {
	t.ID = fmt.Sprintf("task-%03d", len(b.report.RootCauses)+len(b.tasks)+1)
	if t.DependsOn == nil {
		t.DependsOn = []string{}
	}
	if t.Resources == nil {
		t.Resources = []string{}
	}
	b.tasks = append(b.tasks, t)
	return t.ID
}

func (b *builder) data() []string {
	owners := map[string]bool{}
	for _, c := range b.graph.Claims {
		if c.Kind == graph.ClaimEphemeral {
			continue
		}
		owners[short(c.Object.Canonical())] = true
	}
	var names []string
	for n := range owners {
		names = append(names, n)
	}
	sort.Strings(names)
	rule := make(map[string]string, len(b.report.Findings))
	for _, f := range b.report.Findings {
		rule[f.ID] = f.RuleID
	}
	users := map[string][]string{}
	for _, t := range b.tasks {
		if t.Phase != Platform && t.Phase != Evidence || len(t.FindingIDs) == 0 || !strings.HasPrefix(rule[t.FindingIDs[0]], "KT-STOR-") {
			continue
		}
		for _, r := range t.Resources {
			users[r] = append(users[r], t.ID)
		}
	}
	var ids []string
	for _, n := range names {
		needs := append([]string{}, users[n]...)
		ids = append(ids, b.add(contract.PlanTask{
			Phase: Data, Title: "Copy the data of " + n, Type: "data", Manual: true, Certainty: "advice", DependsOn: needs, Resources: []string{n},
			Why:   "A new claim starts empty, and disks of one platform cannot be attached on another. Copy the files, or restore a backup of the application, and check the result.",
			Tools: []string{"Velero with file system backup", "the backup tool of the application"},
		}))
	}
	return ids
}

func (b *builder) finish(data []string) {
	var open []string
	copies := map[string]bool{}
	for _, id := range data {
		copies[id] = true
	}
	platform := map[string][]string{}
	for _, t := range b.tasks {
		if t.Phase == Platform {
			for _, r := range t.Resources {
				platform[r] = append(platform[r], t.ID)
			}
		}
	}
	for i := range b.tasks {
		t := &b.tasks[i]
		if copies[t.ID] {
			continue
		}
		open = append(open, t.ID)
		if t.Phase != Identity && t.Phase != Networking && t.Phase != Manifests {
			continue
		}
		needs := map[string]bool{}
		for _, r := range t.Resources {
			for _, id := range platform[r] {
				if !needs[id] {
					needs[id] = true
					t.DependsOn = append(t.DependsOn, id)
				}
			}
		}
	}
	again := b.add(contract.PlanTask{
		Phase: Validation, Title: "Collect a new snapshot of the target and assess again", Type: "verify", Certainty: "advice", Blocking: true, DependsOn: open,
		Why: "The plan is built on recorded evidence. A new assessment shows whether the changes had the intended effect.", Tools: []string{"kubetraverse snapshot", "kubetraverse assess --mode strict"},
	})
	dry := b.add(contract.PlanTask{
		Phase: Validation, Title: "Ask the API server with a dry run", Type: "verify", Certainty: "advice", DependsOn: []string{again},
		Why: "Admission rules that a snapshot cannot show appear only here. A dry run stores nothing, but admission webhooks on the target receive the objects.", Tools: []string{"kubetraverse validate"},
	})
	test := b.add(contract.PlanTask{
		Phase: Validation, Title: "Start the application in a test environment", Type: "verify", Manual: true, Certainty: "advice", Blocking: true, DependsOn: append([]string{dry}, data...),
		Why: "Only a running application shows that images, permissions, data and network paths work.", Tools: []string{"kubetraverse sandbox test", "the test suite of the application"},
	})
	back := b.add(contract.PlanTask{
		Phase: Cutover, Title: "Write down and try the way back", Type: "decide", Manual: true, Certainty: "advice", DependsOn: []string{test},
		Why: "New data on the target is missing on the source after a return. Decide in advance how long a return stays possible.",
	})
	var public []string
	for _, o := range b.graph.Objects {
		if o.Key.Kind == "Ingress" || o.Key.Kind == "Gateway" || o.Key.Kind == "HTTPRoute" || o.Key.Kind == "Service" && serves(o.Body) {
			public = append(public, short(o.Canonical()))
		}
	}
	sort.Strings(public)
	b.add(contract.PlanTask{
		Phase: Cutover, Title: "Switch the traffic and watch it", Type: "change", Manual: true, Certainty: "advice", Blocking: true, DependsOn: []string{back}, Resources: public,
		Why: "The target has new addresses. Lower the lifetime of the DNS records early, copy the last changes of the data, and then switch.",
	})
}

func serves(body map[string]any) bool {
	spec, _ := body["spec"].(map[string]any)
	return spec["type"] == "LoadBalancer" || spec["type"] == "NodePort"
}

func (b *builder) order() {
	index := map[string]int{}
	for i, t := range b.tasks {
		index[t.ID] = i
	}
	depth := make([]int, len(b.tasks))
	var visit func(i int) int
	visit = func(i int) int {
		if depth[i] > 0 {
			return depth[i]
		}
		depth[i] = 1
		for _, id := range b.tasks[i].DependsOn {
			depth[i] = max(depth[i], visit(index[id])+1)
		}
		return depth[i]
	}
	for i := range b.tasks {
		b.tasks[i].Wave = visit(i)
	}
	rank := map[string]int{}
	for i, p := range phases {
		rank[p] = i
	}
	sort.SliceStable(b.tasks, func(i, j int) bool {
		x, y := b.tasks[i], b.tasks[j]
		if x.Wave != y.Wave {
			return x.Wave < y.Wave
		}
		if rank[x.Phase] != rank[y.Phase] {
			return rank[x.Phase] < rank[y.Phase]
		}
		if x.Blocking != y.Blocking {
			return x.Blocking
		}
		return x.Title < y.Title
	})
	renamed := map[string]string{}
	for i := range b.tasks {
		renamed[b.tasks[i].ID] = fmt.Sprintf("T%0*d", max(2, len(strconv.Itoa(len(b.tasks)))), i+1)
	}
	for i := range b.tasks {
		t := &b.tasks[i]
		t.ID = renamed[t.ID]
		for j, d := range t.DependsOn {
			t.DependsOn[j] = renamed[d]
		}
		sort.Strings(t.DependsOn)
		if n := len(t.Resources); n > maxResources {
			t.Resources, t.Omitted = t.Resources[:maxResources], n-maxResources
		}
	}
}

func (b *builder) waves() [][]string {
	out := [][]string{}
	for _, t := range b.tasks {
		for len(out) < t.Wave {
			out = append(out, []string{})
		}
		out[t.Wave-1] = append(out[t.Wave-1], t.ID)
	}
	return out
}

func Knows(rule string) bool {
	_, ok := byRule[rule]
	return ok
}
