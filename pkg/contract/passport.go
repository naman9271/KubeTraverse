package contract

const (
	KindPassport     = "PortabilityPassport"
	KindVerification = "PassportVerification"
)

type PassportTarget struct {
	ProfileID     string        `json:"profileId"`
	ProfileOrigin ProfileOrigin `json:"profileOrigin"`
	ProfileDigest string        `json:"profileDigest"`
	CollectedAt   string        `json:"collectedAt"`
	CoverageState Coverage      `json:"coverageState"`
}

type PassportRule struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

type PassportPack struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Digest  string `json:"digest"`
}

type Passport struct {
	SchemaVersion  string           `json:"schemaVersion"`
	Kind           string           `json:"kind"`
	Tool           ToolInfo         `json:"tool"`
	Subject        string           `json:"subject"`
	CreatedAt      string           `json:"createdAt"`
	InputDigest    string           `json:"inputDigest"`
	Objects        int              `json:"objects"`
	Targets        []PassportTarget `json:"targets"`
	Rules          []PassportRule   `json:"rules"`
	RulePacks      []PassportPack   `json:"rulePacks,omitempty"`
	Policy         PolicyResult     `json:"policy"`
	FindingsDigest string           `json:"findingsDigest"`
	ReportDigest   string           `json:"reportDigest"`
	Report         Report           `json:"report"`
	Statement      string           `json:"statement"`
	Reproduce      []string         `json:"reproduce"`
	Limitations    []string         `json:"limitations"`
	Integrity      Integrity        `json:"integrity"`
}

type VerificationCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

type PassportVerification struct {
	SchemaVersion  string              `json:"schemaVersion"`
	Kind           string              `json:"kind"`
	Tool           ToolInfo            `json:"tool"`
	VerifiedAt     string              `json:"verifiedAt"`
	PassportDigest string              `json:"passportDigest"`
	Valid          bool                `json:"valid"`
	Checks         []VerificationCheck `json:"checks"`
	Limitations    []string            `json:"limitations"`
}
