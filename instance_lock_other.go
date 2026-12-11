//go:build !windows

package main

import (
	"errors"
	"os"
	"syscall"
)

// processAlive verifica se um PID existe via signal 0 (unix).
// EPERM significa "existe, mas pertence a outro usuário" — conta como vivo.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = proc.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EPERM)
}
