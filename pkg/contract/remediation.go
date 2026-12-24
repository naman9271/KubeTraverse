package contract

const KindRemediation = "RemediationReport"

type Suggestion struct {
	ID                string      `json:"id"`
	RuleID            string      `json:"ruleId"`
	FindingIDs        []string    `json:"findingIds"`
	Resource          ResourceKey `json:"resource"`
	Field             string      `json:"field"`
	Problem           string      `json:"problem"`
	Rationale         string      `json:"rationale"`
	Preconditions     []string    `json:"preconditions"`
	SideEffects       []string    `json:"sideEffects"`
	Unsupported       []string    `json:"unsupportedAssumptions"`
	Expected          string      `json:"expectedImprovement"`
	Replaces          string      `json:"replaces,omitempty"`
	ReplacedBy        string      `json:"replacedBy,omitempty"`
	Changes           []Change    `json:"changes"`
	NamespaceSelector string      `json:"namespaceSelector,omitempty"`
	Simulation        string      `json:"simulation"`
	Resolved          []string    `json:"resolvedFindingIds,omitempty"`
	Introduced        []string    `json:"introducedFindingIds,omitempty"`
}

type ManualStep struct {
	RuleID      string      `json:"ruleId"`
	FindingIDs  []string    `json:"findingIds"`
	Resource    ResourceKey `json:"resource"`
	Field       string      `json:"field"`
	Problem     string      `json:"problem"`
	Reason      string      `json:"reason"`
	Remediation string      `json:"remediation,omitempty"`
}

type RemediationReport struct {
	SchemaVersion string         `json:"schemaVersion"`
	Kind          string         `json:"kind"`
	Tool          ToolInfo       `json:"tool"`
	ReportDigest  string         `json:"reportDigest"`
	TargetProfile string         `json:"targetProfile"`
	Simulated     bool           `json:"simulated"`
	Before        *OutcomeCounts `json:"before,omitempty"`
	After         *OutcomeCounts `json:"after,omitempty"`
	Suggestions   []Suggestion   `json:"suggestions"`
	Manual        []ManualStep   `json:"manual"`
	Limitations   []string       `json:"limitations"`
}
