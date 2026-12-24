package contract

const (
	SchemaVersion = "0.1.0"

	KindProfile      = "CapabilityProfile"
	KindReport       = "AssessmentReport"
	KindValidation   = "ValidationReport"
	KindComparison   = "ComparisonReport"
	KindDeclarations = "CapabilityDeclarations"
	KindConfig       = "KubeTraverseConfig"
)

type Coverage string

const (
	CoverageComplete     Coverage = "complete"
	CoveragePartial      Coverage = "partial"
	CoverageForbidden    Coverage = "forbidden"
	CoverageUnavailable  Coverage = "unavailable"
	CoverageNotServed    Coverage = "not_served"
	CoverageNotCollected Coverage = "not_collected"
)

func (c Coverage) Conclusive() bool {
	return c == CoverageComplete || c == CoverageNotServed
}

type Section string

const (
	SectionServerVersion         Section = "serverVersion"
	SectionAPIDiscovery          Section = "apiDiscovery"
	SectionStorageClasses        Section = "storageClasses"
	SectionCSIDrivers            Section = "csiDrivers"
	SectionVolumeSnapshotClasses Section = "volumeSnapshotClasses"
	SectionIngressClasses        Section = "ingressClasses"
	SectionGatewayClasses        Section = "gatewayClasses"
	SectionRuntimeClasses        Section = "runtimeClasses"
	SectionNamespacePolicies     Section = "namespacePolicies"
	SectionNodePlatforms         Section = "nodePlatforms"
	SectionResourceQuotas        Section = "resourceQuotas"
	SectionAdmissionPolicies     Section = "admissionPolicies"
	SectionPriorityClasses       Section = "priorityClasses"
	SectionControllers           Section = "controllers"
)

func Sections() []Section {
	return []Section{
		SectionServerVersion,
		SectionAPIDiscovery,
		SectionStorageClasses,
		SectionCSIDrivers,
		SectionVolumeSnapshotClasses,
		SectionIngressClasses,
		SectionGatewayClasses,
		SectionRuntimeClasses,
		SectionNamespacePolicies,
		SectionNodePlatforms,
		SectionResourceQuotas,
		SectionAdmissionPolicies,
		SectionPriorityClasses,
		SectionControllers,
	}
}

type FactStatus string

const (
	StatusObserved FactStatus = "observed"
	StatusDeclared FactStatus = "declared"
	StatusInferred FactStatus = "inferred"
	StatusUnknown  FactStatus = "unknown"
)

type ProfileOrigin string

const (
	OriginObserved ProfileOrigin = "observed"
	OriginExample  ProfileOrigin = "example"
	OriginDeclared ProfileOrigin = "declared"
)

type Capability[T any] struct {
	Status      FactStatus `json:"status"`
	EvidenceID  string     `json:"evidenceId,omitempty"`
	Value       T          `json:"value,omitzero"`
	Reason      string     `json:"reason,omitempty"`
	Limitations []string   `json:"limitations,omitempty"`
}

type ServerVersion struct {
	Major      string `json:"major"`
	Minor      string `json:"minor"`
	GitVersion string `json:"gitVersion"`
}

type APIResources struct {
	GroupListComplete   bool              `json:"groupListComplete"`
	GroupVersions       []APIGroupVersion `json:"groupVersions"`
	FailedGroupVersions []string          `json:"failedGroupVersions,omitempty"`
}

type APIGroupVersion struct {
	Group     string        `json:"group"`
	Version   string        `json:"version"`
	Resources []APIResource `json:"resources"`
}

type APIResource struct {
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Namespaced bool     `json:"namespaced"`
	Verbs      []string `json:"verbs,omitempty"`
}

type StorageClass struct {
	Name                 string   `json:"name"`
	Provisioner          string   `json:"provisioner"`
	Default              bool     `json:"default"`
	VolumeBindingMode    string   `json:"volumeBindingMode,omitempty"`
	ReclaimPolicy        string   `json:"reclaimPolicy,omitempty"`
	AllowVolumeExpansion bool     `json:"allowVolumeExpansion"`
	Zones                []string `json:"zones,omitempty"`
}

type CSIDriver struct {
	Name                 string   `json:"name"`
	AttachRequired       bool     `json:"attachRequired"`
	StorageCapacity      bool     `json:"storageCapacity"`
	VolumeLifecycleModes []string `json:"volumeLifecycleModes,omitempty"`
}

type VolumeSnapshotClass struct {
	Name           string `json:"name"`
	Driver         string `json:"driver"`
	Default        bool   `json:"default"`
	DeletionPolicy string `json:"deletionPolicy,omitempty"`
}

type IngressClass struct {
	Name       string `json:"name"`
	Controller string `json:"controller"`
	Default    bool   `json:"default"`
}

type GatewayClass struct {
	Name              string   `json:"name"`
	Controller        string   `json:"controller"`
	Accepted          string   `json:"accepted"`
	SupportedFeatures []string `json:"supportedFeatures,omitempty"`
}

type RuntimeClass struct {
	Name    string `json:"name"`
	Handler string `json:"handler"`
}

type NamespacePolicy struct {
	Name        string            `json:"name"`
	Present     bool              `json:"present"`
	PodSecurity map[string]string `json:"podSecurity,omitempty"`
}

type NodePlatforms struct {
	Platforms         []Platform     `json:"platforms"`
	ExtendedResources []string       `json:"extendedResources,omitempty"`
	TopologyKeys      []TopologyFact `json:"topologyKeys,omitempty"`
	Groups            []NodeGroup    `json:"groups,omitempty"`
	GroupsTruncated   bool           `json:"groupsTruncated,omitempty"`
}

type NodeGroup struct {
	OS           string  `json:"os"`
	Architecture string  `json:"architecture"`
	Zone         string  `json:"zone,omitempty"`
	Region       string  `json:"region,omitempty"`
	Taints       []Taint `json:"taints,omitempty"`
	CPUMillis    int64   `json:"cpuMillis"`
	MemoryMiB    int64   `json:"memoryMiB"`
}

type Taint struct {
	Key    string `json:"key"`
	Value  string `json:"value,omitempty"`
	Effect string `json:"effect"`
}

type AdmissionType string

const (
	AdmissionValidating AdmissionType = "validating"
	AdmissionMutating   AdmissionType = "mutating"
	AdmissionPolicy     AdmissionType = "policy"
)

type BackendState string

const (
	BackendReady       BackendState = "ready"
	BackendUnavailable BackendState = "unavailable"
	BackendUnknown     BackendState = "unknown"
	BackendExternal    BackendState = "external"
	BackendBuiltin     BackendState = "builtin"
)

type AdmissionControl struct {
	Name              string          `json:"name"`
	Configuration     string          `json:"configuration"`
	Type              AdmissionType   `json:"type"`
	FailurePolicy     string          `json:"failurePolicy"`
	Rules             []AdmissionRule `json:"rules"`
	NamespaceSelector []LabelMatch    `json:"namespaceSelector,omitempty"`
	ObjectSelector    []LabelMatch    `json:"objectSelector,omitempty"`
	Conditional       bool            `json:"conditional,omitempty"`
	Actions           []string        `json:"actions,omitempty"`
	Service           string          `json:"service,omitempty"`
	Backend           BackendState    `json:"backend"`
}

type AdmissionRule struct {
	Groups     []string `json:"groups"`
	Versions   []string `json:"versions"`
	Resources  []string `json:"resources"`
	Operations []string `json:"operations"`
	Scope      string   `json:"scope,omitempty"`
}

type LabelMatch struct {
	Key      string   `json:"key"`
	Operator string   `json:"operator"`
	Values   []string `json:"values,omitempty"`
}

type PriorityClass struct {
	Name    string `json:"name"`
	Default bool   `json:"default"`
}

type Controller struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Desired int    `json:"desired"`
	Ready   int    `json:"ready"`
}

type Platform struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
}

type TopologyFact struct {
	Key            string `json:"key"`
	DistinctValues int    `json:"distinctValues"`
}

type ResourceQuota struct {
	Namespace string            `json:"namespace"`
	Hard      map[string]string `json:"hard"`
	Scoped    bool              `json:"scoped"`
}

type LoadBalancer struct {
	Available bool `json:"available"`
}

type Capabilities struct {
	ServerVersion         Capability[ServerVersion]         `json:"serverVersion"`
	APIResources          Capability[APIResources]          `json:"apiResources"`
	StorageClasses        Capability[[]StorageClass]        `json:"storageClasses"`
	CSIDrivers            Capability[[]CSIDriver]           `json:"csiDrivers"`
	VolumeSnapshotClasses Capability[[]VolumeSnapshotClass] `json:"volumeSnapshotClasses"`
	IngressClasses        Capability[[]IngressClass]        `json:"ingressClasses"`
	GatewayClasses        Capability[[]GatewayClass]        `json:"gatewayClasses"`
	RuntimeClasses        Capability[[]RuntimeClass]        `json:"runtimeClasses"`
	NamespacePolicies     Capability[[]NamespacePolicy]     `json:"namespacePolicies"`
	NodePlatforms         Capability[NodePlatforms]         `json:"nodePlatforms"`
	ResourceQuotas        Capability[[]ResourceQuota]       `json:"resourceQuotas"`
	LoadBalancer          Capability[LoadBalancer]          `json:"loadBalancer"`
	AdmissionPolicies     Capability[[]AdmissionControl]    `json:"admissionPolicies,omitzero"`
	PriorityClasses       Capability[[]PriorityClass]       `json:"priorityClasses,omitzero"`
	Controllers           Capability[[]Controller]          `json:"controllers,omitzero"`
}

type EvidenceSource string

const (
	SourceKubernetesAPI EvidenceSource = "kubernetes-api"
	SourceDeclaration   EvidenceSource = "operator-declaration"
	SourceManifests     EvidenceSource = "manifest-bundle"
	SourceExample       EvidenceSource = "illustrative-example"
	SourceDryRun        EvidenceSource = "server-dry-run"
	SourceExternal      EvidenceSource = "external-test"
	SourceSimulation    EvidenceSource = "simulation"
)

type EvidenceRecord struct {
	ID               string         `json:"id"`
	Source           EvidenceSource `json:"source"`
	Locator          string         `json:"locator"`
	ObservedAt       string         `json:"observedAt,omitempty"`
	ToolVersion      string         `json:"toolVersion,omitempty"`
	CollectionStatus Coverage       `json:"collectionStatus,omitempty"`
	Scope            string         `json:"scope,omitempty"`
	Redaction        string         `json:"redaction,omitempty"`
	TargetProfile    string         `json:"targetProfile,omitempty"`
	Digest           string         `json:"digest,omitempty"`
}

type DeclaredCapability string

const (
	DeclareLoadBalancer   DeclaredCapability = "loadBalancer"
	DeclareIdentity       DeclaredCapability = "identityIntegration"
	DeclareStorageClass   DeclaredCapability = "storageClass"
	DeclareIngressClass   DeclaredCapability = "ingressClass"
	DeclareRuntimeClass   DeclaredCapability = "runtimeClass"
	DeclareGatewayClass   DeclaredCapability = "gatewayClass"
	DeclareDeviceResource DeclaredCapability = "deviceResource"
	DeclareObject         DeclaredCapability = "object"

	DeclarePodSecurityExemption DeclaredCapability = "podSecurityExemption"
	DeclarePodSecurityDefault   DeclaredCapability = "podSecurityDefault"
	DeclareController           DeclaredCapability = "controller"
	DeclareNetworkPolicy        DeclaredCapability = "networkPolicy"
	DeclareImageRegistry        DeclaredCapability = "imageRegistry"
)

type Declaration struct {
	ID          string             `json:"id"`
	Capability  DeclaredCapability `json:"capability"`
	Subject     string             `json:"subject,omitempty"`
	Available   bool               `json:"available"`
	AccessModes []string           `json:"accessModes,omitempty"`
	VolumeModes []string           `json:"volumeModes,omitempty"`
	Provider    string             `json:"provider,omitempty"`
	Reason      string             `json:"reason"`
	Source      string             `json:"source"`
	Confidence  string             `json:"confidence,omitempty"`
	DeclaredAt  string             `json:"declaredAt,omitempty"`
	ExpiresAt   string             `json:"expiresAt,omitempty"`
}

type Declarations struct {
	SchemaVersion string        `json:"schemaVersion"`
	Kind          string        `json:"kind"`
	Declarations  []Declaration `json:"declarations"`
}

type CollectionStats struct {
	Requests       int   `json:"requests"`
	Retries        int   `json:"retries"`
	DurationMillis int64 `json:"durationMillis"`
}

type Integrity struct {
	Algorithm        string `json:"algorithm"`
	Canonicalization string `json:"canonicalization"`
	Digest           string `json:"digest"`
}

type Profile struct {
	SchemaVersion    string               `json:"schemaVersion"`
	Kind             string               `json:"kind"`
	ProfileID        string               `json:"profileId"`
	Origin           ProfileOrigin        `json:"origin"`
	CollectedAt      string               `json:"collectedAt"`
	CollectorVersion string               `json:"collectorVersion"`
	Scope            ProfileScope         `json:"scope"`
	Coverage         map[Section]Coverage `json:"coverage"`
	Capabilities     Capabilities         `json:"capabilities"`
	Declarations     []Declaration        `json:"declarations,omitempty"`
	Evidence         []EvidenceRecord     `json:"evidence"`
	Redaction        map[string]string    `json:"redaction"`
	Collection       *CollectionStats     `json:"collection,omitempty"`
	Extensions       map[string]any       `json:"extensions,omitempty"`
	Integrity        *Integrity           `json:"integrity,omitempty"`
}

type ProfileScope struct {
	Namespaces []string `json:"namespaces"`
}
