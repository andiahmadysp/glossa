//go:build windows

package book

import "os"

func processAlive(pid int) bool {
	p, err := os.FindProcess(pid) // on Windows this fails when no such process exists
	if err != nil {
		return false
	}
	_ = p.Release()
	return true
}
