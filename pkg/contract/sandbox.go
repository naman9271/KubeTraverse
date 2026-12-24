package contract

const KindSandbox = "SandboxReport"

type SandboxCluster struct {
	Provider          string `json:"provider"`
	Name              string `json:"name"`
	NodeImage         string `json:"nodeImage,omitempty"`
	KubernetesVersion string `json:"kubernetesVersion,omitempty"`
	ProfileDigest     string `json:"profileDigest,omitempty"`
}

type SandboxResult struct {
	Resource  ResourceKey `json:"resource"`
	Workload  bool        `json:"workload"`
	Predicted string      `json:"predicted"`
	Actual    string      `json:"actual"`
	Agreement string      `json:"agreement"`
	Reasons   []string    `json:"reasons,omitempty"`
}

type SandboxReport struct {
	SchemaVersion string          `json:"schemaVersion"`
	Kind          string          `json:"kind"`
	Tool          ToolInfo        `json:"tool"`
	StartedAt     string          `json:"startedAt"`
	Cluster       SandboxCluster  `json:"cluster"`
	InputDigest   string          `json:"inputDigest"`
	WaitedSeconds int64           `json:"waitedSeconds"`
	Results       []SandboxResult `json:"results"`
	Agreements    int             `json:"agreements"`
	Disagreements int             `json:"disagreements"`
	Undetermined  int             `json:"undetermined"`
	Failed        int             `json:"failed"`
	Removed       bool            `json:"removed"`
	Limitations   []string        `json:"limitations"`
}
