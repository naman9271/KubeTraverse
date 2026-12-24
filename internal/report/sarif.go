package report

import (
	"net/url"
	"strings"

	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const sarifSchema = "https://json.schemastore.org/sarif-2.1.0.json"

type sarifLog struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool              sarifTool      `json:"tool"`
	AutomationDetails sarifID        `json:"automationDetails"`
	ColumnKind        string         `json:"columnKind"`
	Results           []sarifResult  `json:"results"`
	Properties        map[string]any `json:"properties"`
}

type sarifID struct {
	ID string `json:"id"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name            string      `json:"name"`
	Version         string      `json:"version"`
	SemanticVersion string      `json:"semanticVersion,omitempty"`
	Rules           []sarifRule `json:"rules"`
}

type sarifText struct {
	Text string `json:"text"`
}

type sarifRule struct {
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	ShortDescription sarifText      `json:"shortDescription"`
	FullDescription  sarifText      `json:"fullDescription"`
	Help             sarifText      `json:"help"`
	HelpURI          string         `json:"helpUri,omitempty"`
	Properties       map[string]any `json:"properties"`
}

type sarifResult struct {
	RuleID              string             `json:"ruleId"`
	RuleIndex           int                `json:"ruleIndex"`
	Kind                string             `json:"kind"`
	Level               string             `json:"level"`
	Message             sarifText          `json:"message"`
	Locations           []sarifLocation    `json:"locations"`
	PartialFingerprints map[string]string  `json:"partialFingerprints"`
	Suppressions        []sarifSuppression `json:"suppressions,omitempty"`
	Properties          map[string]any     `json:"properties"`
}

type sarifSuppression struct {
	Kind          string `json:"kind"`
	Justification string `json:"justification"`
}

type sarifLocation struct {
	PhysicalLocation *sarifPhysical `json:"physicalLocation,omitempty"`
	LogicalLocations []sarifLogical `json:"logicalLocations"`
}

type sarifPhysical struct {
	ArtifactLocation sarifArtifact `json:"artifactLocation"`
	Region           *sarifRegion  `json:"region,omitempty"`
}

type sarifArtifact struct {
	URI string `json:"uri"`
}

type sarifRegion struct {
	StartLine int `json:"startLine"`
}

type sarifLogical struct {
	FullyQualifiedName string `json:"fullyQualifiedName"`
	Kind               string `json:"kind"`
}

func relativeURI(path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	out := strings.Join(parts, "/")
	if strings.Contains(parts[0], ":") {
		out = "./" + out
	}
	return out
}

func SARIF(r *contract.Report, catalog []rules.Rule) any {
	index := map[string]int{}
	driver := sarifDriver{Name: "KubeTraverse", Version: r.Tool.Version, Rules: []sarifRule{}}
	for _, rule := range catalog {
		index[rule.ID] = len(driver.Rules)
		entry := sarifRule{
			ID:               rule.ID,
			Name:             strings.ReplaceAll(rule.ID, "-", ""),
			ShortDescription: sarifText{rule.Title},
			FullDescription:  sarifText{rule.Doc.Problem},
			Help:             sarifText{rule.Doc.Semantics + " " + rule.Doc.Remediation},
			Properties:       map[string]any{"category": rule.Category, "ruleVersion": rule.Version, "tags": []string{"kubernetes", "portability", rule.Category}},
		}
		if len(rule.Doc.References) > 0 && strings.HasPrefix(rule.Doc.References[0], "https://") {
			entry.HelpURI = rule.Doc.References[0]
		}
		driver.Rules = append(driver.Rules, entry)
	}
	results := []sarifResult{}
	for _, f := range r.Findings {
		if f.Outcome == contract.OutcomePass {
			continue
		}
		i, known := index[f.RuleID]
		if !known {
			continue
		}
		kind, level := "fail", "warning"
		switch {
		case f.Outcome == contract.OutcomeUnknown:
			kind, level = "open", "none"
		case f.Severity == contract.SeverityBlocker:
			level = "error"
		case f.Severity == contract.SeverityInformation:
			level = "note"
		}
		text := f.Message
		if f.Outcome == contract.OutcomeUnknown {
			text = "Unknown: " + text
		}
		if f.Remediation != "" {
			text += " " + f.Remediation
		}
		at := sarifLocation{LogicalLocations: []sarifLogical{{FullyQualifiedName: f.Resource.String() + f.Field, Kind: "resource"}}}
		if f.Origin != nil && f.Origin.Path != "stdin" {
			at.PhysicalLocation = &sarifPhysical{ArtifactLocation: sarifArtifact{URI: relativeURI(f.Origin.Path)}}
			if f.Origin.Line > 0 {
				at.PhysicalLocation.Region = &sarifRegion{StartLine: f.Origin.Line}
			}
		}
		result := sarifResult{
			RuleID: f.RuleID, RuleIndex: i, Kind: kind, Level: level, Message: sarifText{text}, Locations: []sarifLocation{at},
			PartialFingerprints: map[string]string{"kubetraverseFindingId/v1": f.ID},
			Properties: map[string]any{
				"outcome": string(f.Outcome), "severity": string(f.Severity), "confidence": string(f.Confidence), "targetProfile": f.TargetProfile, "evidenceIds": f.EvidenceIDs, "rootCauseId": f.RootCauseID,
			},
		}
		if len(f.DependencyPath) > 0 {
			result.Properties["dependencyPath"] = f.DependencyPath
		}
		if len(f.MissingEvidence) > 0 {
			result.Properties["missingEvidence"] = f.MissingEvidence
		}
		if f.Suppression != nil {
			result.Suppressions = []sarifSuppression{{Kind: "external", Justification: f.Suppression.Reason}}
		}
		results = append(results, result)
	}
	properties := map[string]any{"inputDigest": r.Input.Digest, "findingsDigest": r.FindingsDigest, "limitations": r.Limitations, "policy": r.Policy}
	if len(r.Skipped) > 0 {
		properties["notAssessed"] = r.Skipped
	}
	if len(r.Suppressions) > 0 {
		properties["suppressions"] = r.Suppressions
	}
	return sarifLog{Schema: sarifSchema, Version: "2.1.0", Runs: []sarifRun{{
		Tool:              sarifTool{Driver: driver},
		AutomationDetails: sarifID{ID: "kubetraverse/assess"},
		ColumnKind:        "unicodeCodePoints",
		Results:           results,
		Properties:        properties,
	}}}
}
