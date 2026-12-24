package contract

const KindPlan = "MigrationPlan"

type PlanTask struct {
	ID         string   `json:"id"`
	Phase      string   `json:"phase"`
	Title      string   `json:"title"`
	Why        string   `json:"why"`
	Type       string   `json:"type"`
	Manual     bool     `json:"manual"`
	Blocking   bool     `json:"blocking"`
	Certainty  string   `json:"certainty"`
	Wave       int      `json:"wave"`
	DependsOn  []string `json:"dependsOn"`
	Resources  []string `json:"resources"`
	Omitted    int      `json:"omittedResources,omitempty"`
	FindingIDs []string `json:"findingIds,omitempty"`
	Tools      []string `json:"tools,omitempty"`
}

type MigrationPlan struct {
	SchemaVersion        string               `json:"schemaVersion"`
	Kind                 string               `json:"kind"`
	Tool                 ToolInfo             `json:"tool"`
	PlannedAt            string               `json:"plannedAt"`
	Source               string               `json:"source,omitempty"`
	Target               string               `json:"target"`
	InputDigest          string               `json:"inputDigest"`
	Status               string               `json:"status"`
	Counts               OutcomeCounts        `json:"counts"`
	ProviderDependencies []ProviderDependency `json:"providerDependencies"`
	Tasks                []PlanTask           `json:"tasks"`
	Waves                [][]string           `json:"waves"`
	Limitations          []string             `json:"limitations"`
}
