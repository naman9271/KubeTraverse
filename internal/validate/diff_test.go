package validate

import (
	"context"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/input"
)

func parse(t *testing.T, text string) map[string]any {
	t.Helper()
	v, err := input.ParseDocument(context.Background(), "x.yaml", []byte(text), "yaml", input.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	body := floats(v).(map[string]any)
	return body
}

func floats(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, item := range x {
			x[k] = floats(item)
		}
	case []any:
		for i, item := range x {
			x[i] = floats(item)
		}
	case int64:
		return float64(x)
	}
	return v
}

func TestDifferences(t *testing.T) {
	const at = "spec: {template: {spec: "
	cases := []struct{ name, kind, sent, returned, want string }{
		{"added false", "Deployment", at + "{containers: [{name: a}]}}}", at + "{automountServiceAccountToken: false, containers: [{name: a}]}}}", "added /spec/template/spec/automountServiceAccountToken unattributed"},
		{"added zero", "Deployment", at + "{containers: [{name: a}]}}}", at + "{securityContext: {runAsUser: 0}, containers: [{name: a}]}}}", "added /spec/template/spec/securityContext/runAsUser unattributed"},
		{"added empty string", "PersistentVolumeClaim", "spec: {}", "spec: {storageClassName: ''}", "added /spec/storageClassName unattributed"},
		{"removed false", "Deployment", at + "{automountServiceAccountToken: false, containers: [{name: a}]}}}", at + "{containers: [{name: a}]}}}", "removed /spec/template/spec/automountServiceAccountToken unattributed"},
		{"omitted false", "Deployment", at + "{hostNetwork: false, containers: [{name: a, tty: false, ports: [{containerPort: 1, hostPort: 0}], env: [{name: A, value: ''}]}]}}}", at + "{containers: [{name: a, ports: [{containerPort: 1}], env: [{name: A}]}]}}}", ""},
		{"omitted empty containers", "Deployment", at + "{nodeSelector: {}, tolerations: [], securityContext: }}}", at + "{securityContext: {}}}}", ""},
		{"zero replicas changed", "Deployment", "spec: {replicas: 0}", "spec: {replicas: 3}", "changed /spec/replicas unattributed"},
		{"namespace selector removed", "Deployment", at + "{x: {namespaceSelector: {}}}}}", at + "{x: {topologyKey: a}}}}", "removed /spec/template/spec/x/namespaceSelector unattributed; added /spec/template/spec/x/topologyKey unattributed"},
		{"empty volume", "Deployment", at + "{volumes: [{name: v}]}}}", at + "{volumes: [{name: v, emptyDir: {}}]}}}", "added /spec/template/spec/volumes/0/emptyDir api-default"},
		{"requests from limits", "Deployment", at + "{containers: [{name: a, resources: {limits: {cpu: 1}}}]}}}", at + "{containers: [{name: a, resources: {limits: {cpu: '1'}, requests: {cpu: '1'}}}]}}}", "added /spec/template/spec/containers/0/resources/requests/cpu api-default"},
		{"requests from a webhook", "Deployment", at + "{containers: [{name: a}]}}}", at + "{containers: [{name: a, resources: {requests: {cpu: '1'}}}]}}}", "added /spec/template/spec/containers/0/resources/requests/cpu unattributed"},
		{"reordered init containers", "Deployment", at + "{initContainers: [{name: a}, {name: b}]}}}", at + "{initContainers: [{name: b}, {name: a}]}}}", "changed /spec/template/spec/initContainers unattributed"},
		{"inserted container", "Deployment", at + "{containers: [{name: a}, {name: b}]}}}", at + "{containers: [{name: x}, {name: a}, {name: b}]}}}", "added /spec/template/spec/containers/0 unattributed"},
		{"selector for everything added", "Deployment", at + "{x: {a: b}}}}", at + "{x: {a: b, namespaceSelector: {matchLabels: {}}}}}}", "added /spec/template/spec/x/namespaceSelector unattributed"},
		{"selector for everything simplified", "Deployment", at + "{x: {namespaceSelector: {matchLabels: {}}}}}}", at + "{x: {namespaceSelector: {}}}}}", ""},
		{"empty policy replaced by the default", "Deployment", at + "{containers: [{name: a, imagePullPolicy: ''}]}}}", at + "{containers: [{name: a, imagePullPolicy: Always}]}}}", "added /spec/template/spec/containers/0/imagePullPolicy api-default"},
		{"requests that differ from limits", "Deployment", at + "{containers: [{name: a, resources: {limits: {cpu: 1}}}]}}}", at + "{containers: [{name: a, resources: {limits: {cpu: '1'}, requests: {cpu: 10m}}}]}}}", "added /spec/template/spec/containers/0/resources/requests/cpu unattributed"},
		{"divisor", "Deployment", at + "{containers: [{name: a, env: [{name: A, valueFrom: {resourceFieldRef: {resource: limits.cpu}}}]}]}}}", at + "{containers: [{name: a, env: [{name: A, valueFrom: {resourceFieldRef: {resource: limits.cpu, divisor: '0'}}}]}]}}}", "added /spec/template/spec/containers/0/env/0/valueFrom/resourceFieldRef/divisor api-default"},
		{"assigned address", "Service", "spec: {clusterIP: '', ports: [{port: 80, nodePort: 0}]}", "spec: {clusterIP: 10.0.0.1, ports: [{port: 80, nodePort: 30000}]}", "added /spec/clusterIP api-default; added /spec/ports/0/nodePort api-default"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			list, truncated := differences(parse(t, c.sent), parse(t, c.returned), c.kind)
			got := make([]string, len(list))
			for i, m := range list {
				got[i] = m.Change + " " + m.Path + " " + m.Attribution
			}
			if joined := strings.Join(got, "; "); joined != c.want || truncated {
				t.Errorf("want %q, got %q", c.want, joined)
			}
		})
	}
}
