package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// instanceLock é o arquivo de marca de instância única
// (<UserConfigDir>/mesh/instance.lock, contendo o PID dono). O app é
// tray-first: fechar a janela NÃO encerra o processo. Sem instância única,
// abrir o atalho/exe de novo cria um segundo processo disputando o mesmo
// SQLite e o mesmo servidor (sincronizações duplicadas e lentas).
type instanceLock struct {
	path string
}

// acquireInstanceLock tenta assumir a marca de instância única no diretório
// de configuração padrão. acquired=false significa "outra instância viva já
// está rodando — esta deve encerrar".
func acquireInstanceLock() (*instanceLock, bool) {
	base, err := os.UserConfigDir()
	if err != nil {
		// Sem diretório resolvível: não bloquear a abertura por isso.
		return &instanceLock{}, true
	}
	return acquireInstanceLockAt(filepath.Join(base, "mesh"))
}

func acquireInstanceLockAt(dir string) (*instanceLock, bool) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return &instanceLock{}, true
	}
	path := filepath.Join(dir, "instance.lock")
	for attempt := 0; attempt < 3; attempt++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			_, _ = fmt.Fprintln(f, os.Getpid())
			_ = f.Sync()
			_ = f.Close()
			return &instanceLock{path: path}, true
		}
		if !os.IsExist(err) {
			// Erro inesperado de FS: não impedir a abertura.
			return &instanceLock{}, true
		}
		// Marca existe: dono vivo?
		data, rerr := os.ReadFile(path)
		pid, perr := strconv.Atoi(strings.TrimSpace(string(data)))
		if rerr == nil && perr == nil && pid > 0 && processAlive(pid) {
			return nil, false
		}
		// Dono morto (ou marca ilegível): assume removendo a marca velha.
		_ = os.Remove(path)
	}
	return nil, false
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
