package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"sort"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/naman9271/kubetraverse/internal/controllers"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const admissionGroup = "admissionregistration.k8s.io"

type rawSelector struct {
	MatchLabels      map[string]string `json:"matchLabels"`
	MatchExpressions []struct {
		Key      string   `json:"key"`
		Operator string   `json:"operator"`
		Values   []string `json:"values"`
	} `json:"matchExpressions"`
}

func (s rawSelector) terms() []contract.LabelMatch {
	var out []contract.LabelMatch
	for k, v := range s.MatchLabels {
		out = append(out, contract.LabelMatch{Key: clean(k), Operator: "In", Values: []string{clean(v)}})
	}
	for _, e := range s.MatchExpressions {
		out = append(out, contract.LabelMatch{Key: clean(e.Key), Operator: clean(e.Operator), Values: cleanAll(e.Values)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

type rawRule struct {
	APIGroups     []string `json:"apiGroups"`
	APIVersions   []string `json:"apiVersions"`
	Resources     []string `json:"resources"`
	Operations    []string `json:"operations"`
	Scope         string   `json:"scope"`
	ResourceNames []string `json:"resourceNames"`
}

func rulesOf(in []rawRule) (out []contract.AdmissionRule, named bool) {
	out = []contract.AdmissionRule{}
	for _, r := range in {
		named = named || len(r.ResourceNames) > 0
		out = append(out, contract.AdmissionRule{Groups: cleanAll(r.APIGroups), Versions: cleanAll(r.APIVersions), Resources: cleanAll(r.Resources), Operations: cleanAll(r.Operations), Scope: clean(r.Scope)})
	}
	return out, named
}

func failurePolicy(s string) string {
	if s == "Ignore" {
		return s
	}
	return "Fail"
}

type rawWebhook struct {
	Name         string `json:"name"`
	ClientConfig struct {
		URL     string `json:"url"`
		Service *struct {
			Namespace string `json:"namespace"`
			Name      string `json:"name"`
		} `json:"service"`
	} `json:"clientConfig"`
	Rules             []rawRule         `json:"rules"`
	FailurePolicy     string            `json:"failurePolicy"`
	NamespaceSelector rawSelector       `json:"namespaceSelector"`
	ObjectSelector    rawSelector       `json:"objectSelector"`
	MatchConditions   []json.RawMessage `json:"matchConditions"`
}

func (w rawWebhook) control(kind contract.AdmissionType, configuration string) contract.AdmissionControl {
	rules, _ := rulesOf(w.Rules)
	out := contract.AdmissionControl{
		Name: clean(w.Name), Configuration: clean(configuration), Type: kind, FailurePolicy: failurePolicy(w.FailurePolicy), Rules: rules,
		NamespaceSelector: w.NamespaceSelector.terms(), ObjectSelector: w.ObjectSelector.terms(),
		Conditional: len(w.MatchConditions) > 0, Backend: contract.BackendExternal,
	}
	if s := w.ClientConfig.Service; s != nil {
		out.Service, out.Backend = clean(s.Namespace+"/"+s.Name), contract.BackendUnknown
	}
	return out
}

type rawPolicy struct {
	Metadata meta `json:"metadata"`
	Spec     struct {
		FailurePolicy    string `json:"failurePolicy"`
		MatchConstraints struct {
			ResourceRules        []rawRule         `json:"resourceRules"`
			ExcludeResourceRules []json.RawMessage `json:"excludeResourceRules"`
			NamespaceSelector    rawSelector       `json:"namespaceSelector"`
			ObjectSelector       rawSelector       `json:"objectSelector"`
		} `json:"matchConstraints"`
		MatchConditions []json.RawMessage `json:"matchConditions"`
	} `json:"spec"`
}

type rawBinding struct {
	Spec struct {
		PolicyName        string         `json:"policyName"`
		ValidationActions []string       `json:"validationActions"`
		MatchResources    map[string]any `json:"matchResources"`
	} `json:"spec"`
}

type bound struct {
	actions map[string]bool
	open    bool
}

func (c *collector) admission(ctx context.Context) {
	const id = "ev-admission"
	items := []contract.AdmissionControl{}
	var outcomes []outcome
	read := func(plural string, visit func(json.RawMessage) error) {
		path, _, out := c.locate(admissionGroup, plural, "v1")
		if out.coverage == contract.CoverageNotServed {
			return
		}
		if out.coverage == "" {
			out = c.list(ctx, path, visit)
		}
		if out.coverage == contract.CoverageNotServed {
			out.coverage = contract.CoverageUnavailable
		}
		outcomes = append(outcomes, out)
	}
	webhooks := func(kind contract.AdmissionType) func(json.RawMessage) error {
		return func(raw json.RawMessage) error {
			var v struct {
				Metadata meta         `json:"metadata"`
				Webhooks []rawWebhook `json:"webhooks"`
			}
			if json.Unmarshal(raw, &v) != nil {
				return errors.New("malformed item")
			}
			for _, w := range v.Webhooks {
				items = append(items, w.control(kind, v.Metadata.Name))
			}
			return nil
		}
	}
	read("validatingwebhookconfigurations", webhooks(contract.AdmissionValidating))
	read("mutatingwebhookconfigurations", webhooks(contract.AdmissionMutating))
	bindings := map[string]*bound{}
	read("validatingadmissionpolicybindings", func(raw json.RawMessage) error {
		var v rawBinding
		if json.Unmarshal(raw, &v) != nil {
			return errors.New("malformed item")
		}
		b := bindings[v.Spec.PolicyName]
		if b == nil {
			b = &bound{actions: map[string]bool{}}
			bindings[v.Spec.PolicyName] = b
		}
		for _, action := range v.Spec.ValidationActions {
			b.actions[action] = true
		}
		b.open = b.open || len(v.Spec.MatchResources) == 0
		return nil
	})
	read("validatingadmissionpolicies", func(raw json.RawMessage) error {
		var v rawPolicy
		if json.Unmarshal(raw, &v) != nil {
			return errors.New("malformed item")
		}
		b := bindings[v.Metadata.Name]
		if b == nil {
			return nil
		}
		rules, named := rulesOf(v.Spec.MatchConstraints.ResourceRules)
		items = append(items, contract.AdmissionControl{
			Name: clean(v.Metadata.Name), Configuration: clean(v.Metadata.Name), Type: contract.AdmissionPolicy, FailurePolicy: failurePolicy(v.Spec.FailurePolicy), Rules: rules,
			NamespaceSelector: v.Spec.MatchConstraints.NamespaceSelector.terms(), ObjectSelector: v.Spec.MatchConstraints.ObjectSelector.terms(),
			Conditional: named || !b.open || len(v.Spec.MatchConditions) > 0 || len(v.Spec.MatchConstraints.ExcludeResourceRules) > 0,
			Actions:     cleanSet(b.actions), Backend: contract.BackendBuiltin,
		})
		return nil
	})
	out := outcome{coverage: contract.CoverageNotServed, reason: "the API is not served"}
	if len(outcomes) > 0 {
		out = combine(outcomes)
	}
	if out.coverage == contract.CoveragePartial {
		out.reason = "some admission configurations could not be read"
	}
	if c.opts.IncludeControllers {
		c.backends(ctx, items)
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		return string(a.Type)+"\x00"+a.Configuration+"\x00"+a.Name < string(b.Type)+"\x00"+b.Configuration+"\x00"+b.Name
	})
	c.profile.Capabilities.AdmissionPolicies = capability(items, id, out)
	c.record(contract.SectionAdmissionPolicies, id, admissionGroup, "cluster", out)
}

const maxBackends = 100

var servicePattern = regexp.MustCompile(`^[a-z0-9-]{1,63}/[a-z0-9.-]{1,253}$`)

func (c *collector) backends(ctx context.Context, items []contract.AdmissionControl) {
	seen := map[string]contract.BackendState{}
	for i := range items {
		service := items[i].Service
		if service == "" || !servicePattern.MatchString(service) {
			continue
		}
		state, ok := seen[service]
		if !ok && len(seen) < maxBackends {
			state = c.backend(ctx, service)
			seen[service] = state
		}
		if state != "" {
			items[i].Backend = state
		}
	}
}

func (c *collector) backend(ctx context.Context, service string) contract.BackendState {
	namespace, name := service, ""
	for i := range service {
		if service[i] == '/' {
			namespace, name = service[:i], service[i+1:]
			break
		}
	}
	raw, err := c.client.Discovery.RESTClient().Get().AbsPath("/api/v1/namespaces/" + namespace + "/endpoints/" + name).Do(ctx).Raw()
	if apierrors.IsNotFound(err) {
		return contract.BackendUnavailable
	}
	var v struct {
		Kind    string `json:"kind"`
		Subsets []struct {
			Addresses []json.RawMessage `json:"addresses"`
		} `json:"subsets"`
	}
	if err != nil || json.Unmarshal(raw, &v) != nil || v.Kind != "Endpoints" {
		return contract.BackendUnknown
	}
	for _, s := range v.Subsets {
		if len(s.Addresses) > 0 {
			return contract.BackendReady
		}
	}
	return contract.BackendUnavailable
}

func (c *collector) controllers(ctx context.Context) {
	const id = "ev-controllers"
	found := map[string]contract.Controller{}
	var outcomes []outcome
	for _, plural := range []string{"deployments", "daemonsets", "statefulsets"} {
		outcomes = append(outcomes, c.list(ctx, "/apis/apps/v1/"+plural, func(raw json.RawMessage) error {
			var v struct {
				Spec struct {
					Replicas *int `json:"replicas"`
					Template struct {
						Spec struct {
							Containers []struct {
								Image string `json:"image"`
							} `json:"containers"`
						} `json:"spec"`
					} `json:"template"`
				} `json:"spec"`
				Status struct {
					ReadyReplicas          int `json:"readyReplicas"`
					NumberReady            int `json:"numberReady"`
					DesiredNumberScheduled int `json:"desiredNumberScheduled"`
				} `json:"status"`
			}
			if json.Unmarshal(raw, &v) != nil {
				return errors.New("malformed item")
			}
			desired, ready, kind := 1, v.Status.ReadyReplicas, "Deployment"
			if v.Spec.Replicas != nil {
				desired = *v.Spec.Replicas
			}
			switch plural {
			case "daemonsets":
				desired, ready, kind = v.Status.DesiredNumberScheduled, v.Status.NumberReady, "DaemonSet"
			case "statefulsets":
				kind = "StatefulSet"
			}
			counted := map[string]bool{}
			for _, container := range v.Spec.Template.Spec.Containers {
				known, ok := controllers.ByImage(container.Image)
				if !ok || counted[known.Name] {
					continue
				}
				counted[known.Name] = true
				entry := found[known.Name]
				if entry.Name == "" || ready > 0 && entry.Ready == 0 {
					entry.Kind = kind
				}
				entry.Name = known.Name
				entry.Desired += max(desired, 0)
				entry.Ready += max(ready, 0)
				found[known.Name] = entry
			}
			return nil
		}))
	}
	items := make([]contract.Controller, 0, len(found))
	for _, item := range found {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	out := combine(outcomes)
	if out.coverage == contract.CoverageNotServed {
		out.coverage = contract.CoverageUnavailable
	}
	if out.coverage == contract.CoveragePartial {
		out.reason = "some workload kinds could not be read"
	}
	c.profile.Capabilities.Controllers = capability(items, id, out)
	c.record(contract.SectionControllers, id, "apps/v1 workloads, recognised images only", "cluster, aggregated", out)
}
