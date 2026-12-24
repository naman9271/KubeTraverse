package contract

const KindRulePack = "RulePack"

type RulePack struct {
	SchemaVersion string       `json:"schemaVersion"`
	Kind          string       `json:"kind"`
	Name          string       `json:"name"`
	Version       string       `json:"version"`
	Description   string       `json:"description,omitempty"`
	MinRuleset    string       `json:"minRuleset,omitempty"`
	Rules         []PackedRule `json:"rules"`
}

type PackedRule struct {
	ID          string          `json:"id"`
	Version     string          `json:"version"`
	Title       string          `json:"title"`
	Category    string          `json:"category"`
	Problem     string          `json:"problem"`
	Severity    Severity        `json:"severity"`
	Confidence  Confidence      `json:"confidence,omitempty"`
	Match       PackedMatch     `json:"match"`
	When        []PackedTest    `json:"when,omitempty"`
	Assert      []PackedTest    `json:"assert,omitempty"`
	Requires    *PackedRequired `json:"requires,omitempty"`
	Message     string          `json:"message"`
	Remediation string          `json:"remediation,omitempty"`
	Limitations []string        `json:"limitations,omitempty"`
	References  []string        `json:"references,omitempty"`
}

type PackedMatch struct {
	Group string   `json:"group,omitempty"`
	Kinds []string `json:"kinds"`
	Scope string   `json:"scope,omitempty"`
}

type PackedTest struct {
	Path     string   `json:"path"`
	Operator string   `json:"operator"`
	Values   []string `json:"values,omitempty"`
}

type PackedRequired struct {
	Capability string `json:"capability"`
	Name       string `json:"name,omitempty"`
	Path       string `json:"path,omitempty"`
}

const KindScan = "ScanReport"

type ScanReport struct {
	SchemaVersion        string               `json:"schemaVersion"`
	Kind                 string               `json:"kind"`
	Tool                 ToolInfo             `json:"tool"`
	InputDigest          string               `json:"inputDigest"`
	Objects              int                  `json:"objects"`
	ProviderDependencies []ProviderDependency `json:"providerDependencies"`
	RulePacks            []PassportPack       `json:"rulePacks"`
	Findings             []Finding            `json:"findings"`
	Policy               PolicyResult         `json:"policy"`
	Limitations          []string             `json:"limitations"`
}
