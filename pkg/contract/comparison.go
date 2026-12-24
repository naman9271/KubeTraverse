package contract

type CapabilityChange struct {
	Section        string   `json:"section"`
	Subject        string   `json:"subject"`
	Change         string   `json:"change"`
	Fields         []string `json:"fields,omitempty"`
	Before         string   `json:"before,omitempty"`
	After          string   `json:"after,omitempty"`
	BeforeEvidence string   `json:"beforeEvidence,omitempty"`
	AfterEvidence  string   `json:"afterEvidence,omitempty"`
	Reason         string   `json:"reason,omitempty"`
}

type CoverageChange struct {
	Section string   `json:"section"`
	Before  Coverage `json:"before"`
	After   Coverage `json:"after"`
}

type FindingChange struct {
	RuleID           string      `json:"ruleId"`
	Resource         ResourceKey `json:"resource"`
	Field            string      `json:"field"`
	TargetProfile    string      `json:"targetProfile"`
	Transition       string      `json:"transition"`
	BeforeID         string      `json:"beforeId,omitempty"`
	AfterID          string      `json:"afterId,omitempty"`
	BeforeOutcome    Outcome     `json:"beforeOutcome,omitempty"`
	AfterOutcome     Outcome     `json:"afterOutcome,omitempty"`
	BeforeSeverity   Severity    `json:"beforeSeverity,omitempty"`
	Severity         Severity    `json:"severity"`
	BeforeConfidence Confidence  `json:"beforeConfidence,omitempty"`
	AfterConfidence  Confidence  `json:"afterConfidence,omitempty"`
	BeforeSuppressed bool        `json:"beforeSuppressed,omitempty"`
	AfterSuppressed  bool        `json:"afterSuppressed,omitempty"`
	Equivalent       bool        `json:"equivalent"`
	Reason           string      `json:"reason"`
}

type ComparisonSide struct {
	Kind           string   `json:"kind"`
	Digest         string   `json:"digest"`
	Timestamp      string   `json:"timestamp"`
	ProfileIDs     []string `json:"profileIds"`
	ToolVersion    string   `json:"toolVersion"`
	RulesetVersion string   `json:"rulesetVersion,omitempty"`
	InputDigest    string   `json:"inputDigest,omitempty"`
}

type ComparisonReport struct {
	SchemaVersion      string             `json:"schemaVersion"`
	Kind               string             `json:"kind"`
	Tool               ToolInfo           `json:"tool"`
	Mode               string             `json:"mode"`
	Before             ComparisonSide     `json:"before"`
	After              ComparisonSide     `json:"after"`
	InputChanged       bool               `json:"inputChanged"`
	ProfileChanged     bool               `json:"profileChanged"`
	RuleVersionChanges []string           `json:"ruleVersionChanges,omitempty"`
	CoverageChanges    []CoverageChange   `json:"coverageChanges"`
	CapabilityChanges  []CapabilityChange `json:"capabilityChanges"`
	FindingChanges     []FindingChange    `json:"findingChanges"`
	Summary            map[string]int     `json:"summary"`
	Limitations        []string           `json:"limitations"`
}
