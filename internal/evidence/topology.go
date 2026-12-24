package evidence

func TopologyKeys() []string {
	return []string{"kubernetes.io/hostname", "topology.kubernetes.io/region", "topology.kubernetes.io/zone"}
}

func CollectedTopologyKey(key string) bool {
	for _, k := range TopologyKeys() {
		if k == key {
			return true
		}
	}
	return false
}
