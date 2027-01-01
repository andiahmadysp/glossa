//go:build windows

package engine

import "os/exec"

func isolate(*exec.Cmd) {}
