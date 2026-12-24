package report

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

var badge = template.Must(template.New("badge").Parse(`<svg xmlns="http://www.w3.org/2000/svg" width="{{.Width}}" height="20" role="img" aria-label="{{.Left}}: {{.Right}}">
<title>{{.Title}}</title>
<rect width="{{.Split}}" height="20" fill="#3a3f45"/>
<rect x="{{.Split}}" width="{{.Rest}}" height="20" fill="{{.Color}}"/>
<g fill="#fff" font-family="Verdana,DejaVu Sans,sans-serif" font-size="11">
<text x="6" y="14">{{.Left}}</text>
<text x="{{.At}}" y="14">{{.Right}}</text>
</g>
</svg>
`))

func Badge(r *contract.Report, target string) ([]byte, error) {
	var t *contract.TargetSummary
	for i := range r.Targets {
		if target == "" && len(r.Targets) == 1 || r.Targets[i].ProfileID == target {
			t = &r.Targets[i]
		}
	}
	if t == nil {
		return nil, fmt.Errorf("name one of the targets of the report")
	}
	verdict := assess.Verdict(t.Counts)
	right := assess.VerdictText(verdict)
	color := "#1b6b3a"
	switch verdict {
	case assess.VerdictBlocked:
		color = "#a4161a"
	case assess.VerdictAtRisk:
		color = "#7a4b00"
	case assess.VerdictUndetermined:
		color = "#4a3f8f"
	}
	unknown := t.Counts.UnknownBlocker + t.Counts.UnknownWarning + t.Counts.UnknownInformation
	if unknown > 0 && verdict != assess.VerdictUndetermined {
		right += fmt.Sprintf(", %d unknown", unknown)
	}
	if text := assess.SetAside(t.Counts.Suppressed, assess.Excluded(r)); text != "" {
		right += ", " + text
		if verdict == assess.VerdictNone {
			color = "#4a3f8f"
		}
	}
	if t.Stale {
		right, color = "evidence is stale", "#4a3f8f"
	} else if t.ProfileOrigin == contract.OriginExample {
		right, color = "example evidence only", "#4a3f8f"
	}
	date, _, _ := strings.Cut(t.CollectedAt, "T")
	left := "checked for " + t.ProfileID + ", " + date
	title := fmt.Sprintf("Static assessment of %d objects against the profile %s of %s, coverage %s, %s mode. It does not show that the application runs.",
		r.Input.Objects, t.ProfileID, date, t.CoverageState, r.Policy.Mode)
	split, rest := 12+7*len(left), 12+7*len(right)
	var b bytes.Buffer
	err := badge.Execute(&b, struct {
		Left, Right, Title, Color string
		Width, Split, Rest, At    int
	}{evidence.SafeText(left), evidence.SafeText(right), evidence.SafeText(title), color, split + rest, split, rest, split + 6})
	return b.Bytes(), err
}
