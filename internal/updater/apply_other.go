//go:build !windows && !linux

package updater

import "errors"

func applyPreparedUpdate(string) error {
	return errors.New("updater: auto-update não suportado nesta plataforma")
}
