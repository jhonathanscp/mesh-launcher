//go:build windows

package runner

import (
	"fmt"
	"os/exec"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

type jobObjectBasicAccountingInformation struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64
	TotalPageFaultCount       uint32
	TotalProcesses            uint32
	ActiveProcesses           uint32
	TotalTerminatedProcesses  uint32
}

type trackedSession struct {
	job  windows.Handle
	pids map[uint32]bool
}

var (
	winSessionsMu sync.Mutex
	winSessions   = map[int]*trackedSession{}
)

// platformStartProcess inicia o executável com Dir = pasta do .exe, anexa
// a um Job Object (sobrevive à saída de bootstrappers quando filhos herdarem
// o job) e garante cmd.Wait() para não vazar handles de processo.
func platformStartProcess(exe string, args []string, dir string) (int, error) {
	cmd := exec.Command(exe, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("iniciar processo: %w", err)
	}
	pid := cmd.Process.Pid
	go func() {
		_ = cmd.Wait()
	}()

	var job windows.Handle
	if hJob, err := windows.CreateJobObject(nil, nil); err == nil {
		procHandle, perr := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
		if perr == nil {
			if aerr := windows.AssignProcessToJobObject(hJob, procHandle); aerr == nil {
				job = hJob
			} else {
				_ = windows.CloseHandle(hJob)
			}
			_ = windows.CloseHandle(procHandle)
		} else {
			_ = windows.CloseHandle(hJob)
		}
	}

	winSessionsMu.Lock()
	winSessions[pid] = &trackedSession{
		job:  job,
		pids: map[uint32]bool{uint32(pid): true},
	}
	winSessionsMu.Unlock()

	return pid, nil
}

// platformTreeAlive verifica se o processo raiz, algum descendente acumulado
// previamente ou algum processo vivo no Job Object continua em execução.
func platformTreeAlive(rootPID int) bool {
	if rootPID <= 0 {
		return false
	}

	winSessionsMu.Lock()
	sess := winSessions[rootPID]
	var job windows.Handle
	var known map[uint32]bool
	if sess != nil {
		job = sess.job
		known = make(map[uint32]bool, len(sess.pids))
		for pid := range sess.pids {
			known[pid] = true
		}
	} else {
		known = map[uint32]bool{uint32(rootPID): true}
	}
	winSessionsMu.Unlock()

	entries, err := snapshotProcessParents()
	if err == nil {
		children := map[uint32][]uint32{}
		for pid, ppid := range entries {
			children[ppid] = append(children[ppid], pid)
		}
		queue := make([]uint32, 0, len(known))
		for pid := range known {
			if _, ok := entries[pid]; ok {
				queue = append(queue, pid)
			}
		}
		// Expande descendentes atualmente visíveis a partir dos PIDs conhecidos
		// e preserva-os caso um launcher intermediário feche depois.
		aliveInSnapshot := false
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			aliveInSnapshot = true
			for _, child := range children[cur] {
				if !known[child] {
					known[child] = true
					queue = append(queue, child)
				}
			}
		}
		if len(known) > 0 {
			winSessionsMu.Lock()
			if curSess := winSessions[rootPID]; curSess != nil {
				for pid := range known {
					if _, exists := entries[pid]; exists {
						curSess.pids[pid] = true
					}
				}
			}
			winSessionsMu.Unlock()
		}
		if aliveInSnapshot {
			return true
		}
	}

	if job != 0 {
		var info jobObjectBasicAccountingInformation
		if qerr := windows.QueryInformationJobObject(
			job,
			windows.JobObjectBasicAccountingInformation,
			uintptr(unsafe.Pointer(&info)),
			uint32(unsafe.Sizeof(info)),
			nil,
		); qerr == nil && info.ActiveProcesses > 0 {
			return true
		}
	}

	// Nenhum processo restante: libera handle do Job Object desta sessão.
	winSessionsMu.Lock()
	if curSess := winSessions[rootPID]; curSess != nil {
		if curSess.job != 0 {
			_ = windows.CloseHandle(curSess.job)
		}
		delete(winSessions, rootPID)
	}
	winSessionsMu.Unlock()
	return false
}

func snapshotProcessParents() (map[uint32]uint32, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)

	entries := map[uint32]uint32{}
	var proc windows.ProcessEntry32
	proc.Size = uint32(unsafe.Sizeof(proc))
	if err := windows.Process32First(snapshot, &proc); err != nil {
		return nil, err
	}
	for {
		entries[proc.ProcessID] = proc.ParentProcessID
		if err := windows.Process32Next(snapshot, &proc); err != nil {
			break
		}
	}
	return entries, nil
}
