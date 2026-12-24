package report

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"html/template"
	"sort"
	"strings"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	maxHTMLCauses = 500
	maxHTMLRows   = 500
	maxHTMLPaths  = 20
	maxPicture    = 80
	boxWidth      = 230
	columnWidth   = 290
	rowHeight     = 34
)

var (
	//go:embed page.html
	pageSource string
	//go:embed page.css
	pageStyle string

	page = template.Must(template.New("page").Parse(pageSource))
)

type Extras struct {
	Names       map[string]string
	Matrix      *contract.MatrixReport
	Impact      *contract.ImpactReport
	Graph       *contract.DependencyGraph
	Remediation *contract.RemediationReport
	Plan        *contract.MigrationPlan
	Drift       *contract.DriftReport
}

type htmlTarget struct {
	Name, Class, Verdict, Evidence      string
	Blockers, Warnings, Unknown, Passed int
}

type htmlCell struct{ Class, Text string }

type htmlRow struct {
	Requirement string
	Cells       []htmlCell
}

type htmlCause struct {
	Class, Label, Rule, Requirement, Message, At, Field, Confidence, Evidence, Missing, Remediation string
	Paths                                                                                           []string
	Open                                                                                            bool
}

type htmlGroup struct {
	Target string
	Causes []htmlCause
	More   int
}

type htmlLine struct {
	Class          string
	X1, Y1, X2, Y2 int
}

type htmlBox struct {
	Class, Text, Full string
	X, Y, W, TX, TY   int
}

type picture struct {
	Width, Height int
	Lines         []htmlLine
	Boxes         []htmlBox
}

type htmlPage struct {
	Extras
	Report    *contract.Report
	Style     template.CSS
	StyleHash string
	Targets   []htmlTarget
	Heads     []string
	Rows      []htmlRow
	MoreRows  int
	Groups    []htmlGroup
	Coverage  []htmlRow
	Picture   *picture
	GraphNote string

	Skipped     []string
	MoreSkipped int
}

func class(o contract.Outcome, s contract.Severity) string {
	switch {
	case o == contract.OutcomePass:
		return "ok"
	case o == contract.OutcomeUnknown:
		return "unknown"
	case o == contract.OutcomeFail && s == contract.SeverityBlocker:
		return "blocker"
	case o == contract.OutcomeFail && s == contract.SeverityWarning:
		return "warning"
	}
	return "dim"
}

func verdictClass(v string) string {
	switch v {
	case assess.VerdictBlocked:
		return "blocker"
	case assess.VerdictAtRisk:
		return "warning"
	case assess.VerdictUndetermined, assess.VerdictNotAssessed:
		return "unknown"
	}
	return "ok"
}

func HTML(r *contract.Report, x Extras) ([]byte, error) {
	sum := sha256.Sum256([]byte(pageStyle))
	p := htmlPage{Extras: x, Report: r, Style: template.CSS(pageStyle), StyleHash: "sha256-" + base64.StdEncoding.EncodeToString(sum[:])}
	for _, t := range r.Targets {
		p.Heads = append(p.Heads, t.ProfileID)
		v := assess.Verdict(t.Counts)
		state := "collected " + t.CollectedAt + ", coverage " + string(t.CoverageState)
		if t.Stale {
			state += ", STALE"
		}
		if t.ProfileOrigin == contract.OriginExample {
			state += ", ILLUSTRATIVE EXAMPLE"
		}
		p.Targets = append(p.Targets, htmlTarget{t.ProfileID, verdictClass(v), assess.VerdictText(v) + aside(&t.Counts, assess.Excluded(r)), state, t.Counts.FailBlocker, t.Counts.FailWarning, t.Counts.UnknownBlocker + t.Counts.UnknownWarning + t.Counts.UnknownInformation, t.Counts.Pass})
	}
	if x.Matrix != nil {
		for _, t := range x.Matrix.Targets {
			if t.Counts == nil {
				p.Targets = append(p.Targets, htmlTarget{Name: t.Name, Class: "unknown", Verdict: "not assessed", Evidence: t.Reason})
			}
		}
		if len(r.Targets) > 1 {
			for i, row := range x.Matrix.Requirements {
				if i == maxHTMLRows {
					p.MoreRows = len(x.Matrix.Requirements) - i
					break
				}
				out := htmlRow{Requirement: row.Requirement}
				for _, c := range row.Cells {
					out.Cells = append(out.Cells, htmlCell{class(c.Outcome, c.Severity), mark(c)})
				}
				p.Rows = append(p.Rows, out)
			}
		}
	}
	findings := byID(r)
	for _, t := range r.Targets {
		g := htmlGroup{Target: t.ProfileID}
		for i, c := range causesFor(r, t.ProfileID) {
			if i == maxHTMLCauses {
				g.More = len(causesFor(r, t.ProfileID)) - i
				break
			}
			f := lead(c, findings)
			paths := c.ImpactPaths
			if len(paths) > maxHTMLPaths {
				paths = paths[:maxHTMLPaths]
			}
			g.Causes = append(g.Causes, htmlCause{
				Class: class(c.Outcome, c.Severity), Label: label(c.Outcome, c.Severity), Rule: f.RuleID, Requirement: c.Requirement, Message: f.Message, At: location(f.Origin), Field: f.Field,
				Confidence: string(f.Confidence), Evidence: strings.Join(f.EvidenceIDs, ", "), Missing: strings.Join(f.MissingEvidence, "; "), Remediation: f.Remediation, Paths: paths,
				Open: c.Outcome == contract.OutcomeFail && c.Severity == contract.SeverityBlocker && i < 20,
			})
		}
		p.Groups = append(p.Groups, g)
	}
	for _, s := range contract.Sections() {
		row := htmlRow{Requirement: string(s)}
		for _, t := range r.Targets {
			c, ok := t.Coverage[s]
			if !ok {
				c = contract.CoverageNotCollected
			}
			kind := "unknown"
			if c.Conclusive() {
				kind = "ok"
			}
			row.Cells = append(row.Cells, htmlCell{kind, strings.ReplaceAll(string(c), "_", " ")})
		}
		p.Coverage = append(p.Coverage, row)
	}
	for i, s := range r.Skipped {
		if i == maxListed {
			p.MoreSkipped = len(r.Skipped) - i
			break
		}
		subject := s.Path
		if s.Resource != nil {
			subject = s.Resource.String()
		}
		p.Skipped = append(p.Skipped, subject+": "+s.Reason)
	}
	if x.Graph != nil && len(x.Graph.Edges) > 0 {
		if len(x.Graph.Nodes) <= maxPicture {
			p.Picture = draw(x.Graph)
		} else {
			p.GraphNote = "The graph has too many parts for a picture. Use kubetraverse graph --format dot to draw it."
		}
	}
	var b bytes.Buffer
	if err := page.Execute(&b, p); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func draw(g *contract.DependencyGraph) *picture {
	linked := map[string]bool{}
	level := map[string]int{}
	for _, e := range g.Edges {
		linked[e.From], linked[e.To] = true, true
	}
	for range len(linked) {
		moved := false
		for _, e := range g.Edges {
			if next := level[e.From] + 1; next > level[e.To] && next < 8 {
				level[e.To], moved = next, true
			}
		}
		if !moved {
			break
		}
	}
	nodes := []contract.GraphNode{}
	for _, n := range g.Nodes {
		if linked[n.ID] {
			nodes = append(nodes, n)
		}
	}
	sort.SliceStable(nodes, func(i, j int) bool { return level[nodes[i].ID] < level[nodes[j].ID] })
	p := &picture{}
	filled := map[int]int{}
	at := map[string]htmlBox{}
	for _, n := range nodes {
		l := level[n.ID]
		b := htmlBox{Text: clip(n.ID, 34), Full: evidence.SafeText(n.ID), X: l*columnWidth + 4, Y: filled[l]*rowHeight + 4, W: boxWidth}
		b.TX, b.TY = b.X+8, b.Y+16
		switch {
		case n.Workload:
			b.Class = "workload"
		case !n.Supplied:
			b.Class = "outside"
		}
		filled[l]++
		at[n.ID] = b
		p.Boxes = append(p.Boxes, b)
		p.Width, p.Height = max(p.Width, b.X+b.W+8), max(p.Height, b.Y+rowHeight)
	}
	for _, e := range g.Edges {
		a, b := at[e.From], at[e.To]
		line := htmlLine{X1: a.X + a.W, Y1: a.Y + 12, X2: b.X, Y2: b.Y + 12}
		if e.Certainty != "confirmed" {
			line.Class = "weak"
		}
		p.Lines = append(p.Lines, line)
	}
	return p
}

func clip(s string, n int) string {
	r := []rune(evidence.SafeText(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}
