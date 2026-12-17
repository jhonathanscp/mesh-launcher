//go:build windows

package main

import "golang.org/x/sys/windows"

const statusStillActive uint32 = 259 // STILL_ACTIVE

// processAlive verifica se um PID existe e ainda está em execução
// (OpenProcess + GetExitCodeProcess == STILL_ACTIVE).
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)

	var exitCode uint32
	if err := windows.GetExitCodeProcess(h, &exitCode); err != nil {
		return false
	}
	return exitCode == statusStillActive
}
