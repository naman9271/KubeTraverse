package evidence

const (
	HugePages = "hugepages-"

	LabelHostname = "kubernetes.io/hostname"
	LabelRegion   = "topology.kubernetes.io/region"
	LabelZone     = "topology.kubernetes.io/zone"

	LabelRegionBeta = "failure-domain.beta.kubernetes.io/region"
	LabelZoneBeta   = "failure-domain.beta.kubernetes.io/zone"
)

func TopologyKeys() []string {
	return []string{LabelHostname, LabelRegion, LabelZone}
}

func CollectedTopologyKey(key string) bool {
	for _, k := range TopologyKeys() {
		if k == key {
			return true
		}
	}
	return false
}

func ZoneKey(key string) bool {
	switch key {
	case LabelZone, LabelZoneBeta, "topology.ebs.csi.aws.com/zone", "topology.gke.io/zone", "topology.disk.csi.azure.com/zone":
		return true
	}
	return false
}
