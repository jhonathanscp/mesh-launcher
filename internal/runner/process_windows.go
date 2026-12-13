//go:build windows

package runner

import (
	"fmt"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// platformStartProcess inicia o executável com Dir = pasta do .exe.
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

// platformTreeAlive verifica se o PID raiz ou qualquer descendente
// (árvore completa via snapshot de processos) ainda existe.
func platformTreeAlive(rootPID int) bool {
	if rootPID <= 0 {
		return false
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snapshot)

	type entry struct{ pid, ppid uint32 }
	entries := map[uint32]entry{}
	var proc windows.ProcessEntry32
	proc.Size = uint32(unsafe.Sizeof(proc))
	if err := windows.Process32First(snapshot, &proc); err != nil {
		return false
	}
	for {
		entries[proc.ProcessID] = entry{proc.ProcessID, proc.ParentProcessID}
		if err := windows.Process32Next(snapshot, &proc); err != nil {
			break
		}
	}
	root := uint32(rootPID)
	if _, ok := entries[root]; !ok {
		return false
	}
	children := map[uint32][]uint32{}
	for _, e := range entries {
		children[e.ppid] = append(children[e.ppid], e.pid)
	}
	queue := []uint32{root}
	seen := map[uint32]bool{root: true}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if _, ok := entries[cur]; ok {
			return true
		}
		for _, child := range children[cur] {
			if !seen[child] {
				seen[child] = true
				queue = append(queue, child)
			}
		}
	}
	return false
}
