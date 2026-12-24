package contract

const (
	KindDrift   = "DriftReport"
	KindMonitor = "MonitorState"
)

type DriftSide struct {
	Label         string `json:"label"`
	Revision      string `json:"revision,omitempty"`
	InputDigest   string `json:"inputDigest"`
	ProfileID     string `json:"profileId"`
	ProfileDigest string `json:"profileDigest"`
	Ruleset       string `json:"rulesetVersion"`
	Blockers      int    `json:"blockers"`
}

type DriftReport struct {
	SchemaVersion       string               `json:"schemaVersion"`
	Kind                string               `json:"kind"`
	Tool                ToolInfo             `json:"tool"`
	ComparedAt          string               `json:"comparedAt"`
	Base                DriftSide            `json:"base"`
	Head                DriftSide            `json:"head"`
	NewBlockers         int                  `json:"newBlockers"`
	NewWarnings         int                  `json:"newWarnings"`
	Resolved            int                  `json:"resolved"`
	EvidenceLost        int                  `json:"evidenceLost"`
	Unchanged           int                  `json:"unchanged"`
	Changes             []FindingChange      `json:"changes"`
	ProvidersAdded      []ProviderDependency `json:"providersAdded"`
	ProvidersRemoved    []ProviderDependency `json:"providersRemoved"`
	CapabilitiesLost    []CapabilityChange   `json:"capabilitiesLost"`
	CapabilitiesChanged []CapabilityChange   `json:"capabilitiesChanged"`
	CoverageChanges     []CoverageChange     `json:"coverageChanges"`
	RuleVersionChanges  []string             `json:"ruleVersionChanges,omitempty"`
	FailOn              string               `json:"failOn"`
	Passed              bool                 `json:"passed"`
	Reasons             []string             `json:"reasons,omitempty"`
	Limitations         []string             `json:"limitations"`
}

type MonitorState struct {
	SchemaVersion    string   `json:"schemaVersion"`
	Kind             string   `json:"kind"`
	Tool             ToolInfo `json:"tool"`
	RecordedAt       string   `json:"recordedAt"`
	InputDigest      string   `json:"inputDigest"`
	CapabilityDigest string   `json:"capabilityDigest"`
	RulesDigest      string   `json:"rulesDigest"`
	SettingsDigest   string   `json:"settingsDigest"`
	Report           Report   `json:"report"`
	Profile          Profile  `json:"profile"`
}
