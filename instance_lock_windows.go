//go:build windows

package main

import "golang.org/x/sys/windows"

// processAlive verifica se um PID existe (OpenProcess com
// PROCESS_QUERY_LIMITED_INFORMATION).
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(0x1000 /*PROCESS_QUERY_LIMITED_INFORMATION*/, false, uint32(pid))
	if err != nil {
		return false
	}
	_ = windows.CloseHandle(h)
	return true
}
