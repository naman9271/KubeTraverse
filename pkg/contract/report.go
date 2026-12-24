package contract

type Outcome string

const (
	OutcomePass          Outcome = "pass"
	OutcomeFail          Outcome = "fail"
	OutcomeUnknown       Outcome = "unknown"
	OutcomeNotApplicable Outcome = "not_applicable"
	OutcomeSkipped       Outcome = "skipped"
)

type Severity string

const (
	SeverityBlocker     Severity = "blocker"
	SeverityWarning     Severity = "warning"
	SeverityInformation Severity = "information"
)

func (s Severity) Rank() int {
	switch s {
	case SeverityBlocker:
		return 3
	case SeverityWarning:
		return 2
	case SeverityInformation:
		return 1
	}
	return 0
}

type Confidence string

const (
	ConfidenceHigh   Confidence = "high"
	ConfidenceMedium Confidence = "medium"
	ConfidenceLow    Confidence = "low"
)

type Finding struct {
	ID              string           `json:"id"`
	RuleID          string           `json:"ruleId"`
	RuleVersion     string           `json:"ruleVersion"`
	Category        string           `json:"category"`
	Outcome         Outcome          `json:"outcome"`
	Severity        Severity         `json:"severity"`
	Confidence      Confidence       `json:"confidence,omitempty"`
	Resource        ResourceKey      `json:"resource"`
	Origin          *ResourceOrigin  `json:"origin,omitempty"`
	Field           string           `json:"field"`
	TargetProfile   string           `json:"targetProfile"`
	EvidenceIDs     []string         `json:"evidenceIds"`
	MissingEvidence []string         `json:"missingEvidence,omitempty"`
	DependencyPath  []string         `json:"dependencyPath,omitempty"`
	RootCauseID     string           `json:"rootCauseId,omitempty"`
	Conditions      []string         `json:"conditions,omitempty"`
	Message         string           `json:"message"`
	Remediation     string           `json:"remediation,omitempty"`
	Limitations     []string         `json:"limitations,omitempty"`
	Suppression     *SuppressionNote `json:"suppression,omitempty"`
}

type SuppressionNote struct {
	Reason  string `json:"reason"`
	Author  string `json:"author,omitempty"`
	Expires string `json:"expires,omitempty"`
}

type RootCause struct {
	ID            string   `json:"id"`
	Requirement   string   `json:"requirement"`
	TargetProfile string   `json:"targetProfile"`
	Outcome       Outcome  `json:"outcome"`
	Severity      Severity `json:"severity"`
	FindingIDs    []string `json:"findingIds"`
	ImpactPaths   []string `json:"impactPaths"`
}

type RuleResult struct {
	RuleID        string  `json:"ruleId"`
	RuleVersion   string  `json:"ruleVersion"`
	TargetProfile string  `json:"targetProfile"`
	Status        Outcome `json:"status"`
	Reason        string  `json:"reason,omitempty"`
	Pass          int     `json:"pass"`
	Fail          int     `json:"fail"`
	Unknown       int     `json:"unknown"`
}

type ToolInfo struct {
	Name           string `json:"name"`
	Version        string `json:"version"`
	RulesetVersion string `json:"rulesetVersion"`
}

type InputFile struct {
	Path           string `json:"path"`
	Objects        int    `json:"objects"`
	EmptyDocuments int    `json:"emptyDocuments"`
}

type InventoryItem struct {
	Resource ResourceKey    `json:"resource"`
	Scope    Scope          `json:"scope"`
	Origin   ResourceOrigin `json:"origin"`
}

type SkippedItem struct {
	Resource *ResourceKey    `json:"resource,omitempty"`
	Path     string          `json:"path,omitempty"`
	Origin   *ResourceOrigin `json:"origin,omitempty"`
	Source   string          `json:"source"`
	Reason   string          `json:"reason"`
}

type InputSummary struct {
	Digest           string          `json:"digest"`
	DefaultNamespace string          `json:"defaultNamespace,omitempty"`
	Objects          int             `json:"objects"`
	EmptyDocuments   int             `json:"emptyDocuments"`
	Files            []InputFile     `json:"files"`
	Inventory        []InventoryItem `json:"inventory"`
}

type OutcomeCounts struct {
	Pass               int `json:"pass"`
	FailBlocker        int `json:"failBlocker"`
	FailWarning        int `json:"failWarning"`
	FailInformation    int `json:"failInformation"`
	UnknownBlocker     int `json:"unknownBlocker"`
	UnknownWarning     int `json:"unknownWarning"`
	UnknownInformation int `json:"unknownInformation"`
	Suppressed         int `json:"suppressed"`
}

type TargetSummary struct {
	ProfileID         string                   `json:"profileId"`
	ProfileOrigin     ProfileOrigin            `json:"profileOrigin"`
	ProfileDigest     string                   `json:"profileDigest"`
	IntegrityVerified bool                     `json:"integrityVerified"`
	CollectedAt       string                   `json:"collectedAt"`
	Stale             bool                     `json:"stale"`
	Coverage          map[Section]Coverage     `json:"coverage"`
	CoverageState     Coverage                 `json:"coverageState"`
	Counts            OutcomeCounts            `json:"counts"`
	BlockerRootCauses int                      `json:"blockerRootCauses"`
	Categories        map[string]OutcomeCounts `json:"categories"`
}

type SourceSummary struct {
	ProfileID     string `json:"profileId"`
	ProfileDigest string `json:"profileDigest"`
	CollectedAt   string `json:"collectedAt"`
}

type PolicyResult struct {
	Mode           string   `json:"mode,omitempty"`
	FailOn         string   `json:"failOn"`
	UnknownPolicy  string   `json:"unknownPolicy"`
	MaxEvidenceAge string   `json:"maxEvidenceAge,omitempty"`
	Passed         bool     `json:"passed"`
	Reasons        []string `json:"reasons,omitempty"`
	Notes          []string `json:"notes,omitempty"`
}

type SuppressionStatus struct {
	RuleID   string      `json:"ruleId"`
	Resource ResourceKey `json:"resource"`
	Reason   string      `json:"reason"`
	Author   string      `json:"author,omitempty"`
	Expires  string      `json:"expires,omitempty"`
	State    string      `json:"state"`
	Matched  int         `json:"matched"`
}

type BaselineResult struct {
	Digest             string   `json:"digest"`
	InputChanged       bool     `json:"inputChanged"`
	ProfileChanged     bool     `json:"profileChanged"`
	RuleVersionChanges []string `json:"ruleVersionChanges,omitempty"`
	NewFailures        []string `json:"newFailures,omitempty"`
	KnownFailures      []string `json:"knownFailures,omitempty"`
}

type DependencyEdge struct {
	From       string `json:"from"`
	To         string `json:"to"`
	Relation   string `json:"relation"`
	Field      string `json:"field"`
	Confidence string `json:"confidence"`
	Optional   bool   `json:"optional"`
	Resolution string `json:"resolution"`
	EvidenceID string `json:"evidenceId"`
}

type Report struct {
	SchemaVersion  string              `json:"schemaVersion"`
	Kind           string              `json:"kind"`
	Tool           ToolInfo            `json:"tool"`
	AssessedAt     string              `json:"assessedAt"`
	Input          InputSummary        `json:"input"`
	Source         *SourceSummary      `json:"source,omitempty"`
	Targets        []TargetSummary     `json:"targets"`
	Policy         PolicyResult        `json:"policy"`
	FindingsDigest string              `json:"findingsDigest"`
	Findings       []Finding           `json:"findings"`
	RootCauses     []RootCause         `json:"rootCauses"`
	Rules          []RuleResult        `json:"rules"`
	Evidence       []EvidenceRecord    `json:"evidence"`
	Skipped        []SkippedItem       `json:"skipped,omitempty"`
	Suppressions   []SuppressionStatus `json:"suppressions,omitempty"`
	Baseline       *BaselineResult     `json:"baseline,omitempty"`
	Dependencies   []DependencyEdge    `json:"dependencies,omitempty"`
	Limitations    []string            `json:"limitations"`
	Extensions     map[string]any      `json:"extensions,omitempty"`
}
