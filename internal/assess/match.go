package assess

import (
	"regexp"
	"sort"

	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

var listIndex = regexp.MustCompile(`/\d+(/|$)`)

func shape(field string) string {
	return listIndex.ReplaceAllString(listIndex.ReplaceAllString(field, "/*$1"), "/*$1")
}

func Match(before, after *contract.Report, target func(string) string) map[string]string {
	earlier, current := Requirements(before), Requirements(after)
	place := func(f contract.Finding, target string) string {
		k := f.Resource
		k.Group = input.CanonicalGroup(k.Group, k.Kind)
		if k.Kind == contract.KindProfile {
			k.Name = target
		}
		return f.RuleID + "\x00" + k.Identity() + "\x00" + target
	}
	open := map[string][]contract.Finding{}
	for _, f := range before.Findings {
		at := place(f, target(f.TargetProfile))
		open[at] = append(open[at], f)
	}
	for _, list := range open {
		sort.SliceStable(list, func(i, j int) bool { return list[i].Field < list[j].Field })
	}
	out, used := map[string]string{}, map[string]bool{}
	for _, same := range []func(x, y contract.Finding) bool{
		func(x, y contract.Finding) bool {
			return x.Field == y.Field && earlier[x.ID] == current[y.ID]
		},
		func(x, y contract.Finding) bool {
			return x.Field != y.Field && earlier[x.ID] != "" && earlier[x.ID] == current[y.ID] && shape(x.Field) == shape(y.Field) && SameProblem(x, y, earlier, current)
		},
		func(x, y contract.Finding) bool { return x.Field == y.Field },
	} {
		for _, y := range after.Findings {
			if out[y.ID] != "" {
				continue
			}
			for _, x := range open[place(y, y.TargetProfile)] {
				if !used[x.ID] && same(x, y) {
					out[y.ID], used[x.ID] = x.ID, true
					break
				}
			}
		}
	}
	return out
}
