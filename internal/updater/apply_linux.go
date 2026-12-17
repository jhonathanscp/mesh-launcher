//go:build linux

package updater

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// applyPreparedUpdate substitui atomicamente o AppImage/binário atual (quando
// o diretório permite escrita) e relança a nova versão destacada.
func applyPreparedUpdate(filePath string) error {
	target := strings.TrimSpace(os.Getenv("APPIMAGE"))
	if target == "" {
		exe, err := os.Executable()
		if err != nil {
			return fmt.Errorf("updater: localizar binário atual: %w", err)
		}
		target = exe
	}
	dir := filepath.Dir(target)
	tmpPath := filepath.Join(dir, "."+filepath.Base(target)+".update.tmp")
	_ = os.Remove(tmpPath)

	src, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("updater: abrir atualização: %w", err)
	}
	dst, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		_ = src.Close()
		return fmt.Errorf("updater: diretório de instalação somente leitura (%s); pacote salvo em %s (%w)", dir, filePath, err)
	}
	_, copyErr := io.Copy(dst, src)
	closeSrcErr := src.Close()
	closeDstErr := dst.Close()
	if copyErr != nil || closeSrcErr != nil || closeDstErr != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("updater: copiar atualização para %s", target)
	}

	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("updater: substituir executável %s (%w); pacote salvo em %s", target, err, filePath)
	}

	cmd := exec.Command(target)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("updater: relançar nova versão: %w", err)
	}
	return nil
}
