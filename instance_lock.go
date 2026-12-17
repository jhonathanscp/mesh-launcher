package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// instanceLock é o arquivo de marca de instância única
// (<UserConfigDir>/mesh/instance.lock, contendo o PID dono).
type instanceLock struct {
	path string
}

// acquireInstanceLock tenta assumir a marca de instância única no diretório
// de configuração padrão, tolerando até 5s de backoff para relançamentos
// imediatos pós-atualização.
func acquireInstanceLock() (*instanceLock, bool) {
	base, err := os.UserConfigDir()
	if err != nil {
		return &instanceLock{}, true
	}
	return acquireInstanceLockAtWithRetry(filepath.Join(base, "mesh"), 5*time.Second, 250*time.Millisecond)
}

func acquireInstanceLockAt(dir string) (*instanceLock, bool) {
	return acquireInstanceLockAtWithRetry(dir, 0, 0)
}

func acquireInstanceLockAtWithRetry(dir string, maxWait, step time.Duration) (*instanceLock, bool) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return &instanceLock{}, true
	}
	path := filepath.Join(dir, "instance.lock")
	deadline := time.Now().Add(maxWait)

	for {
		for attempt := 0; attempt < 3; attempt++ {
			f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
			if err == nil {
				_, _ = fmt.Fprintln(f, os.Getpid())
				_ = f.Sync()
				_ = f.Close()
				return &instanceLock{path: path}, true
			}
			if !os.IsExist(err) {
				return &instanceLock{}, true
			}
			data, rerr := os.ReadFile(path)
			pid, perr := strconv.Atoi(strings.TrimSpace(string(data)))
			if rerr == nil && perr == nil && pid > 0 && processAlive(pid) {
				break
			}
			_ = os.Remove(path)
		}

		if maxWait <= 0 || !time.Now().Before(deadline) {
			return nil, false
		}
		wait := step
		if wait <= 0 {
			wait = 100 * time.Millisecond
		}
		if rem := time.Until(deadline); rem < wait {
			wait = rem
		}
		time.Sleep(wait)
	}
}

// Release remove a marca somente se ela ainda for nossa.
func (l *instanceLock) Release() {
	if l == nil || l.path == "" {
		return
	}
	data, err := os.ReadFile(l.path)
	if err != nil {
		return
	}
	if pid, perr := strconv.Atoi(strings.TrimSpace(string(data))); perr == nil && pid == os.Getpid() {
		_ = os.Remove(l.path)
	}
}
