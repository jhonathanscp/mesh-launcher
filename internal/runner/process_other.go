//go:build !windows && !linux

package runner

import (
	"fmt"
	"os/exec"
	"syscall"
)

// platformStartProcess mínimo para SOs não suportados oficialmente.
func platformStartProcess(exe string, args []string, dir string) (int, error) {
	cmd := exec.Command(exe, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("iniciar processo: %w", err)
	}
	return cmd.Process.Pid, nil
}

func platformTreeAlive(rootPID int) bool {
	if rootPID <= 0 {
		return false
	}
	return syscall.Kill(rootPID, syscall.Signal(0)) == nil
}
