package contract

const KindExternal = "ExternalEvidence"

type ExternalType string

const (
	ExternalWorkload ExternalType = "workload"
	ExternalImage    ExternalType = "image"
)

type ExternalOutcome string

const (
	ExternalPassed       ExternalOutcome = "passed"
	ExternalFailed       ExternalOutcome = "failed"
	ExternalInconclusive ExternalOutcome = "inconclusive"
)

type ExternalProducer struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type ExternalScope struct {
	Description       string `json:"description"`
	ProfileID         string `json:"profileId,omitempty"`
	ProfileDigest     string `json:"profileDigest,omitempty"`
	KubernetesVersion string `json:"kubernetesVersion,omitempty"`
	InputDigest       string `json:"inputDigest,omitempty"`
}

type ExternalResult struct {
	Type         ExternalType    `json:"type"`
	Resource     *ResourceKey    `json:"resource,omitempty"`
	ObjectDigest string          `json:"objectDigest,omitempty"`
	Image        string          `json:"image,omitempty"`
	Platforms    []Platform      `json:"platforms,omitempty"`
	Outcome      ExternalOutcome `json:"outcome"`
	Reason       string          `json:"reason,omitempty"`
}

type ExternalEvidence struct {
	SchemaVersion string           `json:"schemaVersion"`
	Kind          string           `json:"kind"`
	ID            string           `json:"id"`
	Producer      ExternalProducer `json:"producer"`
	RecordedAt    string           `json:"recordedAt"`
	Scope         ExternalScope    `json:"scope"`
	Results       []ExternalResult `json:"results"`
	Limitations   []string         `json:"limitations,omitempty"`
}
