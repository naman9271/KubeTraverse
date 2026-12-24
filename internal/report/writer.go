package report

import (
	"fmt"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type writer struct{ b strings.Builder }

func (w *writer) line(format string, args ...any) {
	fmt.Fprintf(&w.b, format, args...)
	w.b.WriteByte('\n')
}

func (w *writer) blank() { w.b.WriteByte('\n') }

func (w *writer) bytes() []byte { return []byte(w.b.String()) }

func (w *writer) wrap(indent, text string) {
	const width = 100
	line := indent
	rest := strings.Repeat(" ", len(indent))
	for _, word := range strings.Fields(evidence.SafeText(text)) {
		if len(line) > len(indent) && len(line)+1+len(word) > width {
			w.line("%s", line)
			line = rest
		}
		if len(line) > len(indent) {
			line += " "
		}
		line += word
	}
	if len(line) > len(indent) {
		w.line("%s", line)
	}
}

func label(o contract.Outcome, s contract.Severity) string {
	switch o {
	case contract.OutcomeFail:
		switch s {
		case contract.SeverityBlocker:
			return "BLOCKER"
		case contract.SeverityWarning:
			return "WARNING"
		}
		return "NOTICE"
	case contract.OutcomeUnknown:
		return "UNKNOWN"
	case contract.OutcomePass:
		return "PASS"
	}
	return strings.ToUpper(string(o))
}

func short(digest string) string {
	if i := strings.IndexByte(digest, ':'); i >= 0 && len(digest) > i+13 {
		return digest[:i+13]
	}
	return digest
}

func location(o *contract.ResourceOrigin) string {
	if o == nil {
		return ""
	}
	out := o.Path
	if o.Line > 0 {
		out += fmt.Sprintf(":%d", o.Line)
	}
	if o.Template != "" {
		out += " (from " + o.Template + ")"
	}
	return evidence.SafeText(out)
}

func byID(r *contract.Report) map[string]contract.Finding {
	out := make(map[string]contract.Finding, len(r.Findings))
	for _, f := range r.Findings {
		out[f.ID] = f
	}
	return out
}

func lead(c contract.RootCause, findings map[string]contract.Finding) contract.Finding {
	var best contract.Finding
	score := -1
	for _, id := range c.FindingIDs {
		f := findings[id]
		n := f.Severity.Rank()
		if f.Outcome == contract.OutcomeFail {
			n += 10
		}
		if n > score || n == score && f.RuleID < best.RuleID {
			best, score = f, n
		}
	}
	return best
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func causesFor(r *contract.Report, target string) []contract.RootCause {
	var out []contract.RootCause
	for _, c := range r.RootCauses {
		if c.TargetProfile == target {
			out = append(out, c)
		}
	}
	return out
}
