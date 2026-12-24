package schemas

import "embed"

//go:embed v0.1/*.schema.json
var Files embed.FS

const Directory = "v0.1"
