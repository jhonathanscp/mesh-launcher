//go:build linux

package runner

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// platformStartProcess inicia o executável (nativo ou via Wine/Proton
// configurado como comando) em seu próprio grupo de processos.
func platformStartProcess(exe string, args []string, dir string) (int, error) {
	cmd := exec.Command(exe, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("iniciar processo: %w", err)
	}
	pid := cmd.Process.Pid
	go func() {
		_ = cmd.Wait()
	}()
	return pid, nil
}

// parseProcStat extrai (pid, ppid) de uma linha de /proc/{pid}/stat.
// O campo comm entre parênteses pode conter espaços/parênteses, por
// isso o parse começa depois do último ')': resto = state ppid ...
func parseProcStat(data string) (pid int, ppid int, err error) {
	open := strings.Index(data, "(")
	closeIdx := strings.LastIndex(data, ")")
	if open < 0 || closeIdx < 0 || closeIdx+2 >= len(data) {
		return 0, 0, fmt.Errorf("stat inválido: %q", data)
	}
	pid, err = strconv.Atoi(strings.TrimSpace(data[:open]))
	if err != nil {
		return 0, 0, err
	}
	fields := strings.Fields(data[closeIdx+2:])
	if len(fields) < 2 {
		return 0, 0, fmt.Errorf("stat curto: %q", data)
	}
	ppid, err = strconv.Atoi(fields[1])
	if err != nil {
		return 0, 0, err
	}
	return pid, ppid, nil
}

// platformTreeAlive verifica raiz ou descendente em /proc (e, como
// reforço, o grupo de processos criado no start).
func platformTreeAlive(rootPID int) bool {
	if rootPID <= 0 {
		return false
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	parentOf := map[int]int{}
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue
		}
		pid, ppid, err := parseProcStat(string(data))
		if err != nil {
			continue
		}
		parentOf[pid] = ppid
	}
	if _, ok := parentOf[rootPID]; !ok {
		// Raiz morta: o grupo pode ter sobrevivido (ex.: launcher filho).
		return syscall.Kill(-rootPID, 0) == nil
	}
	children := map[int][]int{}
	for pid, ppid := range parentOf {
		children[ppid] = append(children[ppid], pid)
	}
	queue := []int{rootPID}
	seen := map[int]bool{rootPID: true}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if _, ok := parentOf[cur]; ok {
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
