package api

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed lifecycle.json
var lifecycleData []byte

type Lifecycle struct {
	Group        string `json:"group"`
	Version      string `json:"version"`
	Kind         string `json:"kind"`
	Introduced   string `json:"introduced,omitempty"`
	Deprecated   string `json:"deprecated,omitempty"`
	Removed      string `json:"removed,omitempty"`
	Replacement  string `json:"replacement,omitempty"`
	Supplemented bool   `json:"supplemented,omitempty"`
}

type lifecycleTable struct {
	Source  string      `json:"source"`
	Entries []Lifecycle `json:"entries"`
}

var lifecycles = loadLifecycles()

func loadLifecycles() map[string]Lifecycle {
	var table lifecycleTable
	if err := json.Unmarshal(lifecycleData, &table); err != nil {
		panic(fmt.Sprintf("embedded lifecycle table is invalid: %v", err))
	}
	out := make(map[string]Lifecycle, len(table.Entries))
	for _, e := range table.Entries {
		out[e.Group+"/"+e.Version+"/"+e.Kind] = e
	}
	return out
}

func reached(at string, major, minor int) bool {
	var wantMajor, wantMinor int
	if n, err := fmt.Sscanf(at, "%d.%d", &wantMajor, &wantMinor); err != nil || n != 2 {
		return false
	}
	return major > wantMajor || major == wantMajor && minor >= wantMinor
}

func Removed(group, version, kind string, major, minor int) bool {
	at := lifecycles[group+"/"+version+"/"+kind].Removed
	return at != "" && reached(at, major, minor)
}

func Replacement(group, version, kind string) string {
	return lifecycles[group+"/"+version+"/"+kind].Replacement
}
