//go:build !unix

package run

import "os/exec"

func isolate(*exec.Cmd) {}
