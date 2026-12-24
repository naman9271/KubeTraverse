package contract

const KindMatrix = "MatrixReport"

type MatrixTarget struct {
	Name                string         `json:"name"`
	Status              string         `json:"status"`
	Reason              string         `json:"reason,omitempty"`
	ProfileID           string         `json:"profileId,omitempty"`
	ProfileOrigin       ProfileOrigin  `json:"profileOrigin,omitempty"`
	ProfileDigest       string         `json:"profileDigest,omitempty"`
	CollectedAt         string         `json:"collectedAt,omitempty"`
	Stale               bool           `json:"stale,omitempty"`
	CoverageState       Coverage       `json:"coverageState,omitempty"`
	MissingSections     []Section      `json:"missingSections,omitempty"`
	Verdict             string         `json:"verdict"`
	Counts              *OutcomeCounts `json:"counts,omitempty"`
	WithoutFindings     int            `json:"withoutFindings"`
	BlockedResources    int            `json:"blockedResources"`
	AtRiskResources     int            `json:"atRiskResources"`
	UndeterminedObjects int            `json:"undeterminedResources"`
	PolicyPassed        bool           `json:"policyPassed"`
}

type MatrixCell struct {
	ProfileID   string   `json:"profileId"`
	Outcome     Outcome  `json:"outcome"`
	Severity    Severity `json:"severity,omitempty"`
	Findings    int      `json:"findings,omitempty"`
	Message     string   `json:"message,omitempty"`
	Remediation string   `json:"remediation,omitempty"`
}

type MatrixRow struct {
	Requirement string       `json:"requirement"`
	Cells       []MatrixCell `json:"cells"`
}

type MatrixReport struct {
	SchemaVersion string         `json:"schemaVersion"`
	Kind          string         `json:"kind"`
	Tool          ToolInfo       `json:"tool"`
	AssessedAt    string         `json:"assessedAt"`
	InputDigest   string         `json:"inputDigest"`
	Objects       int            `json:"objects"`
	Excluded      int            `json:"excludedObjects"`
	Targets       []MatrixTarget `json:"targets"`
	Requirements  []MatrixRow    `json:"requirements"`
	Policy        PolicyResult   `json:"policy"`
	Limitations   []string       `json:"limitations"`
}
