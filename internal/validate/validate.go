package validate

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/naman9271/kubetraverse/internal/cluster"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/safety"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	Mode       = "server-dry-run-create"
	timeLayout = "2006-01-02T15:04:05Z"
)

type Options struct {
	Bundle     *input.Bundle
	ProfileID  string
	Namespaces []string
	Now        func() time.Time
}

type PrerequisiteError struct{ Reason string }

func (e *PrerequisiteError) Error() string { return e.Reason }

func Kinds() []string {
	out := make([]string, 0, len(safety.DryRunResources))
	for kind := range safety.DryRunResources {
		out = append(out, kind)
	}
	sort.Strings(out)
	return out
}

func Policy(namespaces []string) safety.Policy {
	return safety.DryRun{Namespaces: namespaces, Kinds: Kinds()}
}

func collectionPath(o *input.Object) (string, bool) {
	template, ok := safety.DryRunResources[o.Key.Kind]
	if !ok {
		return "", false
	}
	expected := strings.TrimPrefix(strings.TrimPrefix(template, "/apis/"), "/api/")
	actual := o.Key.Version
	if o.Key.Group != "" {
		actual = o.Key.Group + "/" + o.Key.Version
	}
	if !strings.HasPrefix(expected, actual+"/namespaces/") {
		return "", false
	}
	return fmt.Sprintf(template, o.Key.Namespace), true
}

func Run(ctx context.Context, client *cluster.Client, opts Options) (*contract.ValidationReport, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	namespaces := append([]string{}, opts.Namespaces...)
	sort.Strings(namespaces)
	approved := map[string]bool{}
	for _, ns := range namespaces {
		approved[ns] = true
	}
	defaultNamespace := ""
	if len(namespaces) == 1 {
		defaultNamespace = namespaces[0]
	}
	if err := opts.Bundle.Normalize(defaultNamespace); err != nil {
		return nil, err
	}
	digest, err := opts.Bundle.Digest()
	if err != nil {
		return nil, fmt.Errorf("compute the input digest: %w", err)
	}
	report := &contract.ValidationReport{
		SchemaVersion: contract.SchemaVersion,
		Kind:          contract.KindValidation,
		Tool:          version.Tool(),
		ProfileID:     opts.ProfileID,
		ValidatedAt:   opts.Now().UTC().Format(timeLayout),
		Namespaces:    namespaces,
		Mode:          Mode,
		InputDigest:   digest,
		Results:       []contract.ValidationResult{},
		Limitations: []string{
			"Each object was sent on its own. A dry-run object is not stored, so it cannot satisfy a reference from a later object.",
			"The result describes the admission configuration and the credential at one point in time.",
			"Admission webhooks run during a dry run. Their side effects depend on their implementation.",
		},
	}
	info, err := client.Discovery.ServerVersionWithContext(ctx)
	if err != nil {
		return nil, &PrerequisiteError{"the API server version could not be read: " + cluster.Describe(err)}
	}
	report.ServerVersion = evidence.SafeText(info.GitVersion)
	for _, ns := range namespaces {
		if err := requireNamespace(ctx, client, ns); err != nil {
			return nil, err
		}
	}
	g := graph.Build(opts.Bundle)
	for _, o := range g.Objects {
		result, err := newResult(o)
		if err != nil {
			return nil, err
		}
		path, reason := plan(o, approved)
		switch {
		case reason != "":
			result.Outcome, result.Category, result.Reason = contract.DryRunSkipped, "not-approved", reason
		case ctx.Err() != nil:
			result.Outcome, result.Category, result.Reason = contract.DryRunError, "not-sent", "the operation ended before this object was sent"
		default:
			submit(ctx, client, o, path, &result)
			result.Limitations = append(result.Limitations, prerequisites(g, o)...)
		}
		report.Results = append(report.Results, result)
	}
	return report, ctx.Err()
}

func requireNamespace(ctx context.Context, client *cluster.Client, ns string) error {
	raw, err := client.Discovery.RESTClient().Get().AbsPath("/api/v1/namespaces/" + ns).Do(ctx).Raw()
	if apierrors.IsNotFound(err) {
		return &PrerequisiteError{fmt.Sprintf("namespace %q does not exist; KubeTraverse never creates it", ns)}
	}
	if err != nil {
		return &PrerequisiteError{fmt.Sprintf("namespace %q could not be confirmed: %s", ns, cluster.Describe(err))}
	}
	var v struct {
		Kind   string `json:"kind"`
		Status struct {
			Phase string `json:"phase"`
		} `json:"status"`
	}
	if err := json.Unmarshal(raw, &v); err != nil || v.Kind != "Namespace" {
		return &PrerequisiteError{fmt.Sprintf("namespace %q returned an unreadable response", ns)}
	}
	if v.Status.Phase == "Terminating" {
		return &PrerequisiteError{fmt.Sprintf("namespace %q is being deleted", ns)}
	}
	return nil
}

func newResult(o *input.Object) (contract.ValidationResult, error) {
	digest, err := o.Digest()
	if err != nil {
		return contract.ValidationResult{}, fmt.Errorf("compute an object digest: %w", err)
	}
	key := o.Key
	key.Group, key.Version, key.Kind = evidence.SafeText(key.Group), evidence.SafeText(key.Version), evidence.SafeText(key.Kind)
	key.Namespace, key.Name = evidence.SafeText(key.Namespace), evidence.SafeText(key.Name)
	return contract.ValidationResult{Resource: key, Origin: o.Origin, ObjectDigest: digest}, nil
}

func plan(o *input.Object, approved map[string]bool) (path, reason string) {
	path, ok := collectionPath(o)
	switch {
	case !ok:
		return "", "This kind or API version is not approved for dry run."
	case o.Key.Namespace == "":
		return "", "The object states no namespace and more than one namespace was approved."
	case !approved[o.Key.Namespace]:
		return "", "The namespace of this object was not approved."
	case o.Generated():
		return "", "Objects with a generated name are not submitted."
	}
	return path, ""
}

func payload(o *input.Object) (map[string]any, []string, error) {
	raw, err := json.Marshal(o.Raw)
	if err != nil {
		return nil, nil, err
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, nil, err
	}
	delete(body, "status")
	meta, _ := body["metadata"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
		body["metadata"] = meta
	}
	for _, key := range []string{"uid", "resourceVersion", "generation", "creationTimestamp", "managedFields", "selfLink"} {
		delete(meta, key)
	}
	if annotations, ok := meta["annotations"].(map[string]any); ok {
		delete(annotations, evidence.AnnotationLastApplied)
	}
	meta["namespace"] = o.Key.Namespace
	var notes []string
	if o.Key.Kind == "ConfigMap" {
		_, data := body["data"]
		_, binary := body["binaryData"]
		delete(body, "data")
		delete(body, "binaryData")
		if data || binary {
			notes = append(notes, "ConfigMap content was removed before the request, so its values were not validated.")
		}
	}
	return body, notes, nil
}

func submit(ctx context.Context, client *cluster.Client, o *input.Object, path string, result *contract.ValidationResult) {
	if o.Raw == nil {
		result.Outcome, result.Category, result.Reason = contract.DryRunError, "not-sent", "the object content was not available"
		return
	}
	body, notes, err := payload(o)
	if err == nil {
		result.Limitations = notes
		var encoded []byte
		if encoded, err = json.Marshal(body); err == nil {
			send(ctx, client, path, body, encoded, result)
			return
		}
	}
	result.Outcome, result.Category, result.Reason = contract.DryRunError, "not-sent", "the object could not be encoded"
}

func send(ctx context.Context, client *cluster.Client, path string, body map[string]any, encoded []byte, result *contract.ValidationResult) {
	response := client.Discovery.RESTClient().Post().AbsPath(path).
		Param("dryRun", metav1.DryRunAll).
		Param("fieldValidation", metav1.FieldValidationStrict).
		Param("fieldManager", version.Name).
		SetHeader("Content-Type", "application/json").
		SetHeader("Accept", "application/json").
		MaxRetries(0).
		Body(encoded).
		Do(ctx)
	code := 0
	response.StatusCode(&code)
	if err := response.Error(); err != nil {
		classify(err, result)
		return
	}
	raw, err := response.Raw()
	if err != nil {
		classify(err, result)
		return
	}
	result.Outcome, result.Category, result.HTTPStatus = contract.DryRunAccepted, "admission", code
	var returned map[string]any
	if json.Unmarshal(raw, &returned) != nil || returned == nil {
		result.MutationsUnknown = true
		result.Limitations = append(result.Limitations, "The response could not be read, so field changes were not determined.")
		return
	}
	mutations, truncated := differences(body, returned, result.Resource.Kind)
	result.Mutations = mutations
	if truncated {
		result.Limitations = append(result.Limitations, fmt.Sprintf("Only the first %d changed fields are listed.", maxMutations))
	}
}

func prerequisites(g *graph.Graph, o *input.Object) []string {
	var out []string
	if graph.IsWorkload(o) {
		out = append(out, "Only the controller object was evaluated. Its Pods are created later and pass through admission separately.")
	}
	seen := map[string]bool{}
	for _, e := range g.From(o) {
		switch e.Relation {
		case graph.RelServiceAccount, graph.RelClaim, graph.RelConfigMap, graph.RelSecret, graph.RelPullSecret, graph.RelGoverning:
			if !e.Optional {
				seen[evidence.SafeText(e.To.String())] = true
			}
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	if len(names) == 0 {
		return out
	}
	sort.Strings(names)
	return append(out, "The dry run does not confirm that these referenced objects exist, and none were created: "+strings.Join(names, ", ")+".")
}
