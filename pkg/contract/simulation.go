package contract

const (
	KindChangeSet  = "ChangeSet"
	KindSimulation = "SimulationReport"
)

type PatchOperation struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	From  string `json:"from,omitempty"`
	Value any    `json:"value,omitempty"`
}

type ChangeSelector struct {
	Group     string `json:"group,omitempty"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
}

type TargetChange struct {
	Section Section        `json:"section"`
	Add     map[string]any `json:"add,omitempty"`
	Set     map[string]any `json:"set,omitempty"`
	Remove  string         `json:"remove,omitempty"`
}

type Change struct {
	ID          string           `json:"id"`
	Reason      string           `json:"reason,omitempty"`
	Assumptions []string         `json:"assumptions,omitempty"`
	Resource    *ChangeSelector  `json:"resource,omitempty"`
	Patch       []PatchOperation `json:"patch,omitempty"`
	Merge       map[string]any   `json:"merge,omitempty"`
	Delete      bool             `json:"delete,omitempty"`
	Create      map[string]any   `json:"create,omitempty"`
	Target      *TargetChange    `json:"target,omitempty"`
}

type ChangeSet struct {
	SchemaVersion string   `json:"schemaVersion"`
	Kind          string   `json:"kind"`
	Description   string   `json:"description,omitempty"`
	Assumptions   []string `json:"assumptions,omitempty"`
	Changes       []Change `json:"changes"`
}

type SimulatedFinding struct {
	ID         string      `json:"id"`
	RuleID     string      `json:"ruleId"`
	Resource   ResourceKey `json:"resource"`
	Field      string      `json:"field"`
	Outcome    Outcome     `json:"outcome"`
	Severity   Severity    `json:"severity"`
	Message    string      `json:"message"`
	Transition string      `json:"transition"`
}

type ChangeEffect struct {
	ID          string   `json:"id"`
	Reason      string   `json:"reason,omitempty"`
	Description string   `json:"description"`
	Assumptions []string `json:"assumptions,omitempty"`
	Affected    []string `json:"affected"`
	Resolved    []string `json:"resolved"`
	Introduced  []string `json:"introduced"`
}

type SimulationReport struct {
	SchemaVersion string             `json:"schemaVersion"`
	Kind          string             `json:"kind"`
	Tool          ToolInfo           `json:"tool"`
	Simulated     bool               `json:"simulated"`
	Description   string             `json:"description,omitempty"`
	TargetProfile string             `json:"targetProfile"`
	ProfileDigest string             `json:"profileDigest"`
	InputDigest   string             `json:"inputDigest"`
	ChangesDigest string             `json:"changesDigest"`
	Before        OutcomeCounts      `json:"before"`
	After         OutcomeCounts      `json:"after"`
	Changes       []ChangeEffect     `json:"changes"`
	Resolved      []SimulatedFinding `json:"resolved"`
	Remaining     []SimulatedFinding `json:"remaining"`
	Introduced    []SimulatedFinding `json:"introduced"`
	Unsettled     []SimulatedFinding `json:"unsettled"`
	Policy        PolicyResult       `json:"policy"`
	Assumptions   []string           `json:"assumptions"`
	Limitations   []string           `json:"limitations"`
}
