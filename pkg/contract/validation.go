package contract

type DryRunOutcome string

const (
	DryRunAccepted     DryRunOutcome = "accepted"
	DryRunDenied       DryRunOutcome = "denied"
	DryRunConflict     DryRunOutcome = "conflict"
	DryRunUnauthorized DryRunOutcome = "unauthorized"
	DryRunUnsupported  DryRunOutcome = "unsupported"
	DryRunError        DryRunOutcome = "error"
	DryRunSkipped      DryRunOutcome = "skipped"
)

type MutationPath struct {
	Path        string `json:"path"`
	Change      string `json:"change"`
	Attribution string `json:"attribution"`
}

type ValidationResult struct {
	Resource         ResourceKey    `json:"resource"`
	Origin           ResourceOrigin `json:"origin"`
	ObjectDigest     string         `json:"objectDigest"`
	Outcome          DryRunOutcome  `json:"outcome"`
	Category         string         `json:"category,omitempty"`
	HTTPStatus       int            `json:"httpStatus,omitempty"`
	StatusReason     string         `json:"statusReason,omitempty"`
	FieldPaths       []string       `json:"fieldPaths,omitempty"`
	Mutations        []MutationPath `json:"mutations,omitempty"`
	MutationsUnknown bool           `json:"mutationsUnknown,omitempty"`
	Reason           string         `json:"reason,omitempty"`
	Limitations      []string       `json:"limitations,omitempty"`
}

type ValidationReport struct {
	SchemaVersion string             `json:"schemaVersion"`
	Kind          string             `json:"kind"`
	Tool          ToolInfo           `json:"tool"`
	ProfileID     string             `json:"profileId"`
	ValidatedAt   string             `json:"validatedAt"`
	ServerVersion string             `json:"serverVersion,omitempty"`
	Namespaces    []string           `json:"namespaces"`
	Mode          string             `json:"mode"`
	InputDigest   string             `json:"inputDigest"`
	Results       []ValidationResult `json:"results"`
	Limitations   []string           `json:"limitations"`
}
