package graph

import (
	"strconv"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/input"
)

type ClaimKind string

const (
	ClaimObject    ClaimKind = "claim"
	ClaimTemplate  ClaimKind = "template"
	ClaimEphemeral ClaimKind = "ephemeral"
)

type ClassMode string

const (
	ClassNamed   ClassMode = "named"
	ClassEmpty   ClassMode = "empty"
	ClassOmitted ClassMode = "omitted"
)

type Claim struct {
	Object      *input.Object
	Kind        ClaimKind
	Label       string
	Field       string
	Spec        map[string]any
	Mode        ClassMode
	Class       string
	ClassField  string
	VolumeName  string
	AccessModes []string
	VolumeMode  string
}

func newClaim(o *input.Object, kind ClaimKind, label, field string, body map[string]any, prefix string) Claim {
	spec := input.Map(body, "spec")
	c := Claim{
		Object:      o,
		Kind:        kind,
		Label:       label,
		Field:       field,
		Spec:        spec,
		VolumeName:  input.String(spec, "volumeName"),
		AccessModes: input.Strings(spec, "accessModes"),
		VolumeMode:  input.String(spec, "volumeMode"),
		ClassField:  prefix + "/spec/storageClassName",
		Mode:        ClassOmitted,
	}
	if c.VolumeMode == "" {
		c.VolumeMode = "Filesystem"
	}
	if class, ok := input.StringOK(input.Map(body, "metadata"), "annotations", evidence.AnnotationStorageClass); ok {
		c.ClassField = prefix + "/metadata/annotations/" + input.Escape(evidence.AnnotationStorageClass)
		c.setClass(class)
		return c
	}
	if class, ok := input.StringOK(spec, "storageClassName"); ok {
		c.setClass(class)
	}
	return c
}

func (c *Claim) setClass(class string) {
	c.Class = class
	c.Mode = ClassNamed
	if class == "" {
		c.Mode = ClassEmpty
	}
}

func claimsOf(o *input.Object, w *Workload) []Claim {
	var out []Claim
	if o.Key.Group == "" && o.Key.Kind == "PersistentVolumeClaim" {
		out = append(out, newClaim(o, ClaimObject, "", "/spec", o.Body, ""))
	}
	if o.Key.Kind == "StatefulSet" && input.CanonicalGroup(o.Key.Group, o.Key.Kind) == "apps" {
		for i, raw := range input.List(o.Body, "spec", "volumeClaimTemplates") {
			body, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			field := "/spec/volumeClaimTemplates/" + strconv.Itoa(i)
			out = append(out, newClaim(o, ClaimTemplate, "PVC template/"+input.String(body, "metadata", "name"), field, body, field))
		}
	}
	if w != nil {
		for _, v := range w.Volumes() {
			template := input.Map(v.Body, "ephemeral", "volumeClaimTemplate")
			if template == nil {
				continue
			}
			field := v.Field + "/ephemeral/volumeClaimTemplate"
			out = append(out, newClaim(o, ClaimEphemeral, "ephemeral volume/"+v.Name, field, template, field))
		}
	}
	return out
}
