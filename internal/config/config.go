package config

import (
	"context"
	"fmt"
	"time"

	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type Selector struct {
	Group     string `json:"group"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

func (s Selector) Key() contract.ResourceKey {
	return contract.ResourceKey{Group: input.CanonicalGroup(s.Group, s.Kind), Kind: s.Kind, Namespace: s.Namespace, Name: s.Name}
}

func (s Selector) Matches(o *input.Object) bool {
	return o.Identity() == s.Key().Identity()
}

type Mapping struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

type Exclusion struct {
	Resource Selector `json:"resource"`
	Reason   string   `json:"reason"`
}

type Suppression struct {
	RuleID        string   `json:"ruleId"`
	Resource      Selector `json:"resource"`
	Field         string   `json:"field"`
	TargetProfile string   `json:"targetProfile"`
	Reason        string   `json:"reason"`
	Author        string   `json:"author"`
	Expires       string   `json:"expires"`
}

type Limits struct {
	MaxFileBytes  int64 `json:"maxFileBytes"`
	MaxTotalBytes int64 `json:"maxTotalBytes"`
	MaxFiles      int   `json:"maxFiles"`
	MaxObjects    int   `json:"maxObjects"`
	MaxDepth      int   `json:"maxDepth"`
	MaxAliases    int   `json:"maxAliases"`
	MaxNodes      int   `json:"maxNodes"`
}

type Config struct {
	SchemaVersion        string        `json:"schemaVersion"`
	Kind                 string        `json:"kind"`
	Mode                 string        `json:"mode"`
	FailOn               string        `json:"failOn"`
	UnknownPolicy        string        `json:"unknownPolicy"`
	MaxEvidenceAge       string        `json:"maxEvidenceAge"`
	Namespace            string        `json:"namespace"`
	StorageClassMappings []Mapping     `json:"storageClassMappings"`
	Exclusions           []Exclusion   `json:"exclusions"`
	Suppressions         []Suppression `json:"suppressions"`
	Limits               Limits        `json:"limits"`
}

func Load(ctx context.Context, path string) (*Config, error) {
	body, err := input.ReadDocument(ctx, path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := profile.DecodeInto(body, contract.KindConfig, &c); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, m := range c.StorageClassMappings {
		if seen[m.From] {
			return nil, fmt.Errorf("storage class %q is mapped more than once", m.From)
		}
		seen[m.From] = true
	}
	for _, s := range c.Suppressions {
		if s.Expires != "" {
			if _, err := time.Parse(time.RFC3339, s.Expires); err != nil {
				return nil, fmt.Errorf("suppression of %s has an invalid expiry", s.RuleID)
			}
		}
	}
	return &c, nil
}

func (c *Config) InputLimits() input.Limits {
	out := input.DefaultLimits()
	if c == nil {
		return out
	}
	if c.Limits.MaxFileBytes > 0 {
		out.MaxFileBytes = c.Limits.MaxFileBytes
	}
	if c.Limits.MaxTotalBytes > 0 {
		out.MaxTotalBytes = c.Limits.MaxTotalBytes
	}
	if c.Limits.MaxFiles > 0 {
		out.MaxFiles = c.Limits.MaxFiles
	}
	if c.Limits.MaxObjects > 0 {
		out.MaxObjects = c.Limits.MaxObjects
	}
	if c.Limits.MaxDepth > 0 {
		out.MaxDepth = c.Limits.MaxDepth
	}
	if c.Limits.MaxAliases > 0 {
		out.MaxAliases = c.Limits.MaxAliases
	}
	if c.Limits.MaxNodes > 0 {
		out.MaxNodes = c.Limits.MaxNodes
	}
	return out
}
