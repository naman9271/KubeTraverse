package validate

import (
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/naman9271/kubetraverse/internal/cluster"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const maxFieldPaths = 50

var (
	strictField   = regexp.MustCompile(`(?:unknown|duplicate) field "([^"\s]{1,256})"`)
	typedField    = regexp.MustCompile(`cannot unmarshal \w+ into Go struct field \w+\.([A-Za-z0-9.]{1,256}) of type`)
	unauthorized  = regexp.MustCompile(`is forbidden: User ".*" cannot create resource "`)
	webhookDenied = regexp.MustCompile(`admission webhook "[^"]*" denied the request`)
)

func classify(err error, result *contract.ValidationResult) {
	set := func(outcome contract.DryRunOutcome, category, reason string) {
		result.Outcome, result.Category, result.Reason = outcome, category, reason
	}
	var api apierrors.APIStatus
	if !errors.As(err, &api) {
		set(contract.DryRunError, "transport", rephrase(cluster.Describe(err)))
		return
	}
	status := api.Status()
	message := status.Message
	result.HTTPStatus = int(status.Code)
	result.StatusReason = evidence.SafeText(string(status.Reason))
	switch {
	case strings.Contains(message, "does not support dry run"):
		set(contract.DryRunUnsupported, "webhook-without-dry-run", "An admission webhook does not support dry run. Nothing was written.")
	case webhookDenied.MatchString(message):
		set(contract.DryRunDenied, "webhook", "An admission webhook denied the request.")
	case strings.Contains(message, "failed calling webhook"):
		set(contract.DryRunError, "webhook-unavailable", "An admission webhook could not be called.")
	case status.Code == http.StatusUnauthorized:
		set(contract.DryRunUnauthorized, "authentication", "The credentials were rejected.")
	case status.Code == http.StatusForbidden && unauthorized.MatchString(message):
		set(contract.DryRunUnauthorized, "authorization", "The credentials do not permit creating this kind. A dry run needs the create permission.")
	case status.Code == http.StatusForbidden && strings.Contains(message, "violates PodSecurity"):
		set(contract.DryRunDenied, "pod-security", "Pod Security admission denied the request.")
	case status.Code == http.StatusForbidden && (strings.Contains(message, "exceeded quota") || strings.Contains(message, "failed quota")):
		set(contract.DryRunDenied, "quota", "A ResourceQuota denied the request.")
	case strings.Contains(message, "ValidatingAdmissionPolicy"):
		set(contract.DryRunDenied, "admission-policy", "A ValidatingAdmissionPolicy denied the request.")
	case status.Code == http.StatusForbidden && strings.Contains(message, "being terminated"):
		set(contract.DryRunError, "namespace-terminating", "The namespace is being deleted.")
	case status.Code == http.StatusForbidden:
		set(contract.DryRunDenied, "admission", "An admission controller denied the request.")
	case status.Code == http.StatusConflict:
		set(contract.DryRunConflict, "already-exists", "An object with this name already exists. A create dry run cannot evaluate it, and no patch was attempted.")
	case status.Code == http.StatusUnprocessableEntity:
		set(contract.DryRunDenied, "validation", "The API server found the object invalid.")
	case status.Code == http.StatusBadRequest && strings.Contains(message, "strict decoding error"):
		set(contract.DryRunDenied, "field-validation", "The API server found unknown or duplicate fields.")
	case status.Code == http.StatusBadRequest:
		set(contract.DryRunDenied, "malformed", "The API server could not accept the object as written.")
	case status.Code == http.StatusNotFound:
		set(contract.DryRunError, "not-served", "The API or the namespace is not available on this server.")
	default:
		set(contract.DryRunError, "server", rephrase(cluster.Describe(err)))
	}
	result.FieldPaths = fields(status, message)
}

func rephrase(s string) string {
	if s == "" {
		return "The request failed."
	}
	return strings.ToUpper(s[:1]) + s[1:] + ". It was not repeated."
}

func fields(status metav1.Status, message string) []string {
	seen := map[string]bool{}
	if status.Details != nil {
		for _, c := range status.Details.Causes {
			if c.Field != "" && c.Field != "<nil>" {
				seen[evidence.SafeText(c.Field)] = true
			}
		}
	}
	if m := typedField.FindStringSubmatch(message); m != nil {
		seen[evidence.SafeText(m[1])] = true
	}
	if strings.Contains(message, "strict decoding error") {
		for _, m := range strictField.FindAllStringSubmatch(message, -1) {
			seen[evidence.SafeText(m[1])] = true
		}
	}
	out := make([]string, 0, len(seen))
	for f := range seen {
		out = append(out, f)
	}
	sort.Strings(out)
	if len(out) > maxFieldPaths {
		out = out[:maxFieldPaths]
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
