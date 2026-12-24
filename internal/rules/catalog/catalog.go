package catalog

import (
	"sort"

	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/internal/rules/admission"
	"github.com/naman9271/kubetraverse/internal/rules/api"
	"github.com/naman9271/kubetraverse/internal/rules/compute"
	"github.com/naman9271/kubetraverse/internal/rules/coverage"
	"github.com/naman9271/kubetraverse/internal/rules/dependency"
	"github.com/naman9271/kubetraverse/internal/rules/external"
	"github.com/naman9271/kubetraverse/internal/rules/identity"
	"github.com/naman9271/kubetraverse/internal/rules/networking"
	"github.com/naman9271/kubetraverse/internal/rules/operations"
	"github.com/naman9271/kubetraverse/internal/rules/storage"
)

func All() []rules.Rule {
	var out []rules.Rule
	for _, group := range [][]rules.Rule{
		admission.Rules(),
		api.Rules(),
		compute.Rules(),
		coverage.Rules(),
		dependency.Rules(),
		identity.Rules(),
		networking.Rules(),
		external.Rules(),
		operations.Rules(),
		storage.Rules(),
	} {
		out = append(out, group...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func Find(id string) (rules.Rule, bool) {
	for _, r := range All() {
		if r.ID == id {
			return r, true
		}
	}
	return rules.Rule{}, false
}
