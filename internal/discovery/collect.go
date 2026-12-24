package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clientdiscovery "k8s.io/client-go/discovery"

	"github.com/naman9271/kubetraverse/internal/cluster"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/safety"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	timeLayout  = "2006-01-02T15:04:05Z"
	concurrency = 4
)

type Options struct {
	ProfileID     string
	Namespaces    []string
	IncludeNodes  bool
	IncludeQuotas bool

	IncludeControllers bool

	Require  []contract.Section
	PageSize int
	MaxPages int
	MaxItems int
	Now      func() time.Time
}

func (o Options) Policy() safety.Policy {
	return safety.ReadOnly{Namespaces: o.Namespaces, Nodes: o.IncludeNodes, Quotas: o.IncludeQuotas, Controllers: o.IncludeControllers}
}

type Result struct {
	Profile  *contract.Profile
	Failures []Failure
	Stats    safety.Stats
}

type Failure struct {
	Section  contract.Section
	Coverage contract.Coverage
	Reason   string
	Required bool
}

type RequiredError struct{ Failures []Failure }

func (e *RequiredError) Error() string {
	parts := make([]string, 0, len(e.Failures))
	for _, f := range e.Failures {
		if f.Required {
			parts = append(parts, fmt.Sprintf("%s is %s: %s", f.Section, f.Coverage, f.Reason))
		}
	}
	return "required evidence could not be collected: " + strings.Join(parts, "; ")
}

type collector struct {
	client  *cluster.Client
	opts    Options
	profile *contract.Profile

	mu       sync.Mutex
	records  map[contract.Section]contract.EvidenceRecord
	failures map[contract.Section]Failure
}

func itoa(n int) string { return strconv.Itoa(n) }

func defaults(o Options) Options {
	if o.PageSize <= 0 {
		o.PageSize = 250
	}
	if o.MaxPages <= 0 {
		o.MaxPages = 40
	}
	if o.MaxItems <= 0 {
		o.MaxItems = 10_000
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}

func Collect(ctx context.Context, client *cluster.Client, opts Options) (*Result, error) {
	opts = defaults(opts)
	started := opts.Now()
	clock := time.Now()
	namespaces := append([]string{}, opts.Namespaces...)
	sort.Strings(namespaces)
	opts.Namespaces = namespaces
	unknown := contract.StatusUnknown
	const optional = "collection of this section was not requested"
	c := &collector{
		client: client,
		opts:   opts,
		profile: &contract.Profile{
			SchemaVersion:    contract.SchemaVersion,
			Kind:             contract.KindProfile,
			ProfileID:        opts.ProfileID,
			Origin:           contract.OriginObserved,
			CollectedAt:      started.UTC().Format(timeLayout),
			CollectorVersion: version.Version,
			Scope:            contract.ProfileScope{Namespaces: namespaces},
			Coverage:         map[contract.Section]contract.Coverage{},
			Redaction: map[string]string{
				"annotations":     "excluded",
				"clusterEndpoint": "excluded",
				"credentials":     "excluded",
				"nodeNames":       "excluded",
				"secretValues":    "never requested",
			},
		},
		records:  map[contract.Section]contract.EvidenceRecord{},
		failures: map[contract.Section]Failure{},
	}
	p := &c.profile.Capabilities
	p.NamespacePolicies = contract.Capability[[]contract.NamespacePolicy]{Status: unknown, Reason: "no namespace was in the collection scope"}
	p.NodePlatforms = contract.Capability[contract.NodePlatforms]{Status: unknown, Reason: optional}
	p.ResourceQuotas = contract.Capability[[]contract.ResourceQuota]{Status: unknown, Reason: optional}
	p.Controllers = contract.Capability[[]contract.Controller]{Status: unknown, Reason: optional}
	p.LoadBalancer = contract.Capability[contract.LoadBalancer]{Status: unknown, Reason: "implementation not independently verified"}
	for _, s := range contract.Sections() {
		c.profile.Coverage[s] = contract.CoverageNotCollected
	}

	c.server(ctx)
	c.resources(ctx)
	c.run(ctx, c.plan())
	stats := client.Guard.Stats()
	c.profile.Collection = &contract.CollectionStats{Requests: stats.Requests, Retries: stats.Retries, DurationMillis: time.Since(clock).Milliseconds()}
	for _, s := range contract.Sections() {
		if r, ok := c.records[s]; ok {
			c.profile.Evidence = append(c.profile.Evidence, r)
		}
	}
	if err := evidence.SealProfile(c.profile); err != nil {
		return nil, err
	}
	result := &Result{Profile: c.profile, Stats: stats}
	required := map[contract.Section]bool{contract.SectionServerVersion: true, contract.SectionAPIDiscovery: true}
	for _, s := range opts.Require {
		required[s] = true
	}
	blocked := false
	for _, s := range contract.Sections() {
		f, failed := c.failures[s]
		if !failed && required[s] && c.profile.Coverage[s] == contract.CoverageNotCollected {
			f, failed = Failure{Section: s, Coverage: contract.CoverageNotCollected, Reason: "the section was not requested"}, true
		}
		if !failed {
			continue
		}
		f.Required = required[s]
		if s == contract.SectionAPIDiscovery && f.Coverage == contract.CoveragePartial && c.profile.Capabilities.APIResources.Value.GroupListComplete && !requires(opts.Require, s) {
			f.Required = false
		}
		blocked = blocked || f.Required
		result.Failures = append(result.Failures, f)
	}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if blocked {
		return result, &RequiredError{Failures: result.Failures}
	}
	return result, nil
}

func requires(list []contract.Section, s contract.Section) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

func (c *collector) record(s contract.Section, id, locator, scope string, out outcome) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.profile.Coverage[s] = out.coverage
	c.records[s] = contract.EvidenceRecord{
		ID:               id,
		Source:           contract.SourceKubernetesAPI,
		Locator:          locator,
		ObservedAt:       c.opts.Now().UTC().Format(timeLayout),
		ToolVersion:      version.Version,
		CollectionStatus: out.coverage,
		Scope:            scope,
		Redaction:        "allowlisted fields only",
	}
	if !out.coverage.Conclusive() {
		c.failures[s] = Failure{Section: s, Coverage: out.coverage, Reason: out.reason}
	}
}

func (c *collector) server(ctx context.Context) {
	const id = "ev-server"
	info, err := c.client.Discovery.ServerVersionWithContext(ctx)
	out := classify(err)
	if out.coverage == contract.CoverageNotServed {
		out.coverage = contract.CoverageUnavailable
	}
	if err != nil {
		c.profile.Capabilities.ServerVersion = contract.Capability[contract.ServerVersion]{Status: contract.StatusUnknown, EvidenceID: id, Reason: out.reason}
	} else {
		c.profile.Capabilities.ServerVersion = contract.Capability[contract.ServerVersion]{
			Status: contract.StatusObserved, EvidenceID: id,
			Value: contract.ServerVersion{Major: clean(info.Major), Minor: clean(info.Minor), GitVersion: clean(info.GitVersion)},
		}
	}
	c.record(contract.SectionServerVersion, id, "/version", "cluster", out)
}

func resourcePath(gv string) string {
	if strings.Contains(gv, "/") {
		return "/apis/" + gv
	}
	return "/api/" + gv
}

func (c *collector) resources(ctx context.Context) {
	const id = "ev-api"
	groups, lists, err := clientdiscovery.ServerGroupsAndResourcesWithContext(ctx, c.client.Discovery)
	failed := map[string]bool{}
	var partial *clientdiscovery.ErrGroupDiscoveryFailed
	if errors.As(err, &partial) {
		for gv := range partial.Groups {
			failed[gv.String()] = true
		}
		err = nil
	}
	if err == nil && groups == nil {
		err = errors.New("empty discovery response")
	}
	if err != nil {
		out := classify(err)
		if out.coverage == contract.CoverageNotServed {
			out.coverage = contract.CoverageUnavailable
		}
		c.profile.Capabilities.APIResources = contract.Capability[contract.APIResources]{Status: contract.StatusUnknown, EvidenceID: id, Reason: out.reason}
		c.record(contract.SectionAPIDiscovery, id, "/api, /apis", "cluster", out)
		return
	}
	value := contract.APIResources{GroupListComplete: true, GroupVersions: []contract.APIGroupVersion{}}
	for _, root := range []string{"/api", "/apis"} {
		if code, seen := c.client.Guard.Status(root); !seen || code != 200 {
			value.GroupListComplete = false
		}
	}
	served := map[string]*metav1.APIResourceList{}
	for _, l := range lists {
		if l != nil {
			served[l.GroupVersion] = l
		}
	}
	for _, g := range groups {
		for _, v := range g.Versions {
			gv := v.GroupVersion
			if code, seen := c.client.Guard.Status(resourcePath(gv)); seen && code != 200 {
				failed[gv] = true
			}
			if served[gv] == nil {
				failed[gv] = true
			}
			if failed[gv] {
				continue
			}
			value.GroupVersions = append(value.GroupVersions, groupVersion(g.Name, v.Version, served[gv]))
		}
	}
	sort.Slice(value.GroupVersions, func(i, j int) bool {
		a, b := value.GroupVersions[i], value.GroupVersions[j]
		if a.Group != b.Group {
			return a.Group < b.Group
		}
		return a.Version < b.Version
	})
	for gv := range failed {
		value.FailedGroupVersions = append(value.FailedGroupVersions, clean(gv))
	}
	sort.Strings(value.FailedGroupVersions)
	out := outcome{coverage: contract.CoverageComplete}
	if !value.GroupListComplete || len(failed) > 0 {
		out = outcome{coverage: contract.CoveragePartial, reason: "discovery failed for some API groups"}
	}
	c.profile.Capabilities.APIResources = contract.Capability[contract.APIResources]{Status: contract.StatusObserved, EvidenceID: id, Value: value, Reason: out.reason}
	c.record(contract.SectionAPIDiscovery, id, "/api, /apis", "cluster", out)
}

func groupVersion(group, v string, list *metav1.APIResourceList) contract.APIGroupVersion {
	out := contract.APIGroupVersion{Group: clean(group), Version: clean(v), Resources: []contract.APIResource{}}
	for _, r := range list.APIResources {
		if strings.Contains(r.Name, "/") {
			continue
		}
		out.Resources = append(out.Resources, contract.APIResource{Name: clean(r.Name), Kind: clean(r.Kind), Namespaced: r.Namespaced, Verbs: cleanAll(r.Verbs)})
	}
	sort.Slice(out.Resources, func(i, j int) bool { return out.Resources[i].Name < out.Resources[j].Name })
	return out
}

type task struct {
	section contract.Section
	work    func(context.Context)
}

func (c *collector) run(ctx context.Context, tasks []task) {
	slots := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for _, t := range tasks {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			t.work(ctx)
		}()
	}
	wg.Wait()
}

func (c *collector) locate(group, plural string, versions ...string) (path, locator string, out outcome) {
	api := c.profile.Capabilities.APIResources
	fallback := group + "/" + versions[0] + "/" + plural
	if api.Status != contract.StatusObserved {
		return "/apis/" + fallback, fallback, outcome{}
	}
	for _, v := range versions {
		for _, gv := range api.Value.GroupVersions {
			if gv.Group != group || gv.Version != v {
				continue
			}
			for _, r := range gv.Resources {
				if r.Name == plural {
					locator = group + "/" + v + "/" + plural
					return "/apis/" + locator, locator, outcome{}
				}
			}
		}
	}
	for _, failed := range api.Value.FailedGroupVersions {
		if strings.HasPrefix(failed, group+"/") {
			return "", fallback, outcome{coverage: contract.CoverageUnavailable, reason: "discovery of this API group failed"}
		}
	}
	if !api.Value.GroupListComplete {
		return "/apis/" + fallback, fallback, outcome{}
	}
	for _, gv := range api.Value.GroupVersions {
		if gv.Group != group {
			continue
		}
		for _, r := range gv.Resources {
			if r.Name == plural {
				return "", fallback, outcome{coverage: contract.CoverageUnavailable, reason: "the API is served only in version " + gv.Version + ", which the collector does not read"}
			}
		}
	}
	return "", fallback, outcome{coverage: contract.CoverageNotServed, reason: "the API is not served"}
}

func inventory[T any](c *collector, s contract.Section, id, group, plural string, versions []string, into *contract.Capability[[]T], convert func(json.RawMessage) (T, error), less func(a, b T) bool) task {
	return task{section: s, work: func(ctx context.Context) {
		path, locator, out := c.locate(group, plural, versions...)
		if out.coverage != "" {
			*into = capability([]T{}, id, out)
		} else {
			*into, out = fill(ctx, c, path, id, convert, less)
		}
		c.record(s, id, locator, "cluster", out)
	}}
}

func (c *collector) plan() []task {
	p := &c.profile.Capabilities
	v1 := []string{"v1"}
	both := []string{"v1", "v1beta1"}
	tasks := []task{
		inventory(c, contract.SectionStorageClasses, "ev-storage", "storage.k8s.io", "storageclasses", v1, &p.StorageClasses, storageClass, func(a, b contract.StorageClass) bool { return a.Name < b.Name }),
		inventory(c, contract.SectionCSIDrivers, "ev-csi", "storage.k8s.io", "csidrivers", v1, &p.CSIDrivers, csiDriver, func(a, b contract.CSIDriver) bool { return a.Name < b.Name }),
		inventory(c, contract.SectionVolumeSnapshotClasses, "ev-snapshot", "snapshot.storage.k8s.io", "volumesnapshotclasses", both, &p.VolumeSnapshotClasses, snapshotClass, func(a, b contract.VolumeSnapshotClass) bool { return a.Name < b.Name }),
		inventory(c, contract.SectionIngressClasses, "ev-ingress", "networking.k8s.io", "ingressclasses", v1, &p.IngressClasses, ingressClass, func(a, b contract.IngressClass) bool { return a.Name < b.Name }),
		inventory(c, contract.SectionGatewayClasses, "ev-gateway", "gateway.networking.k8s.io", "gatewayclasses", both, &p.GatewayClasses, gatewayClass, func(a, b contract.GatewayClass) bool { return a.Name < b.Name }),
		inventory(c, contract.SectionRuntimeClasses, "ev-runtime", "node.k8s.io", "runtimeclasses", v1, &p.RuntimeClasses, runtimeClass, func(a, b contract.RuntimeClass) bool { return a.Name < b.Name }),
	}
	tasks = append(tasks,
		inventory(c, contract.SectionPriorityClasses, "ev-priority", "scheduling.k8s.io", "priorityclasses", v1, &p.PriorityClasses, priorityClass, func(a, b contract.PriorityClass) bool { return a.Name < b.Name }),
		task{contract.SectionAdmissionPolicies, c.admission},
	)
	if c.opts.IncludeControllers {
		tasks = append(tasks, task{contract.SectionControllers, c.controllers})
	}
	if len(c.opts.Namespaces) > 0 {
		tasks = append(tasks, task{contract.SectionNamespacePolicies, c.namespaces})
		if c.opts.IncludeQuotas {
			tasks = append(tasks, task{contract.SectionResourceQuotas, c.quotas})
		}
	}
	if c.opts.IncludeNodes {
		tasks = append(tasks, task{contract.SectionNodePlatforms, c.nodes})
	}
	return tasks
}

func combine(outcomes []outcome) outcome {
	done, worst := 0, outcome{coverage: contract.CoverageComplete}
	for _, o := range outcomes {
		if o.coverage == contract.CoverageComplete {
			done++
			continue
		}
		if worst.coverage == contract.CoverageComplete || o.coverage == contract.CoverageUnavailable {
			worst = o
		}
	}
	if done > 0 && done < len(outcomes) {
		return outcome{coverage: contract.CoveragePartial, reason: "some namespaces could not be read: " + worst.reason, err: worst.err}
	}
	return worst
}

func (c *collector) scope() string { return "namespaces: " + strings.Join(c.opts.Namespaces, ", ") }

func (c *collector) namespaces(ctx context.Context) {
	const id = "ev-namespaces"
	items := []contract.NamespacePolicy{}
	outcomes := make([]outcome, 0, len(c.opts.Namespaces))
	for _, ns := range c.opts.Namespaces {
		raw, err := c.client.Discovery.RESTClient().Get().AbsPath("/api/v1/namespaces/" + ns).Do(ctx).Raw()
		if apierrors.IsNotFound(err) {
			items = append(items, contract.NamespacePolicy{Name: ns, Present: false})
			outcomes = append(outcomes, outcome{coverage: contract.CoverageComplete})
			continue
		}
		var v struct {
			Kind     string `json:"kind"`
			Metadata meta   `json:"metadata"`
		}
		if err == nil {
			err = json.Unmarshal(raw, &v)
		}
		if err == nil && v.Kind != "Namespace" {
			err = errUnexpected
		}
		if err == nil {
			items = append(items, contract.NamespacePolicy{Name: ns, Present: true, PodSecurity: podSecurity(v.Metadata.Labels)})
		}
		outcomes = append(outcomes, classify(err))
	}
	out := combine(outcomes)
	c.profile.Capabilities.NamespacePolicies = capability(items, id, out)
	c.record(contract.SectionNamespacePolicies, id, "v1/namespaces", c.scope(), out)
}

func (c *collector) quotas(ctx context.Context) {
	const id = "ev-quotas"
	items := []contract.ResourceQuota{}
	outcomes := make([]outcome, 0, len(c.opts.Namespaces))
	for _, ns := range c.opts.Namespaces {
		out := c.list(ctx, "/api/v1/namespaces/"+ns+"/resourcequotas", func(raw json.RawMessage) error {
			var v struct {
				Spec struct {
					Hard          map[string]string `json:"hard"`
					Scopes        []string          `json:"scopes"`
					ScopeSelector map[string]any    `json:"scopeSelector"`
				} `json:"spec"`
			}
			if err := json.Unmarshal(raw, &v); err != nil {
				return errors.New("malformed item")
			}
			hard := make(map[string]string, len(v.Spec.Hard))
			for k, q := range v.Spec.Hard {
				hard[clean(k)] = clean(q)
			}
			items = append(items, contract.ResourceQuota{Namespace: ns, Hard: hard, Scoped: len(v.Spec.Scopes) > 0 || len(v.Spec.ScopeSelector) > 0})
			return nil
		})
		outcomes = append(outcomes, out)
	}
	out := combine(outcomes)
	c.profile.Capabilities.ResourceQuotas = capability(items, id, out)
	c.record(contract.SectionResourceQuotas, id, "v1/resourcequotas", c.scope(), out)
}

func (c *collector) nodes(ctx context.Context) {
	const id = "ev-nodes"
	facts := &nodeFacts{groups: map[string]contract.NodeGroup{}, platforms: map[contract.Platform]bool{}, resources: map[string]bool{}, topology: map[string]map[string]bool{}}
	out := c.list(ctx, "/api/v1/nodes", facts.visit)
	switch out.coverage {
	case contract.CoverageComplete, contract.CoveragePartial:
		c.profile.Capabilities.NodePlatforms = contract.Capability[contract.NodePlatforms]{
			Status: contract.StatusObserved, EvidenceID: id, Value: facts.summary(), Reason: out.reason,
			Limitations: []string{"Aggregated at collection time. It does not describe free capacity."},
		}
	default:
		if out.coverage == contract.CoverageNotServed {
			out.coverage = contract.CoverageUnavailable
		}
		c.profile.Capabilities.NodePlatforms = contract.Capability[contract.NodePlatforms]{Status: contract.StatusUnknown, EvidenceID: id, Reason: out.reason}
	}
	c.record(contract.SectionNodePlatforms, id, "v1/nodes", "cluster, aggregated", out)
}
