//go:build windows

package updater

import (
	"fmt"
	"os/exec"
	"syscall"
)

const createNewProcessGroup = 0x00000200

// applyPreparedUpdate executa o instalador NSIS silenciosamente (/S) em
// processo destacado para aguardar a saída do launcher, atualizar os arquivos
// por usuário sem UAC e relançar automaticamente.
func applyPreparedUpdate(filePath string) error {
	cmd := exec.Command(filePath, "/S")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | createNewProcessGroup,
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("updater: iniciar instalador silencioso: %w", err)
	}
	return nil
}
