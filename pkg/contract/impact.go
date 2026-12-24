package contract

const (
	KindGraph  = "DependencyGraph"
	KindImpact = "ImpactReport"
)

type ProviderDependency struct {
	Provider string      `json:"provider"`
	Category string      `json:"category"`
	Value    string      `json:"value"`
	Resource ResourceKey `json:"resource"`
	Field    string      `json:"field"`
}

type GraphNode struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Supplied bool   `json:"supplied"`
	Workload bool   `json:"workload,omitempty"`
}

type GraphLink struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Relation  string `json:"relation"`
	Field     string `json:"field,omitempty"`
	Certainty string `json:"certainty"`
}

type DependencyGraph struct {
	SchemaVersion string      `json:"schemaVersion"`
	Kind          string      `json:"kind"`
	Tool          ToolInfo    `json:"tool"`
	InputDigest   string      `json:"inputDigest"`
	TargetProfile string      `json:"targetProfile,omitempty"`
	Nodes         []GraphNode `json:"nodes"`
	Edges         []GraphLink `json:"edges"`
	Cycles        [][]string  `json:"cycles"`
	Limitations   []string    `json:"limitations"`
}

type AffectedResource struct {
	Resource  string   `json:"resource"`
	Workload  bool     `json:"workload"`
	Direct    bool     `json:"direct"`
	Certainty string   `json:"certainty"`
	Path      []string `json:"path"`
}

type DependencyImpact struct {
	Dependency  string             `json:"dependency"`
	Kind        string             `json:"kind"`
	Supplied    bool               `json:"supplied"`
	Confirmed   int                `json:"confirmed"`
	Potential   int                `json:"potential"`
	Workloads   int                `json:"workloads"`
	Affected    []AffectedResource `json:"affected,omitempty"`
	Omitted     int                `json:"omitted,omitempty"`
	DependsOn   []string           `json:"dependsOn,omitempty"`
	Description string             `json:"description,omitempty"`
}

type ImpactReport struct {
	SchemaVersion  string             `json:"schemaVersion"`
	Kind           string             `json:"kind"`
	Tool           ToolInfo           `json:"tool"`
	InputDigest    string             `json:"inputDigest"`
	TargetProfile  string             `json:"targetProfile,omitempty"`
	TotalWorkloads int                `json:"totalWorkloads"`
	Dependencies   []DependencyImpact `json:"dependencies"`
	Limitations    []string           `json:"limitations"`
}
