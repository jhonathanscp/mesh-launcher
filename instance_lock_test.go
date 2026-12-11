package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstanceLockSingleInstance(t *testing.T) {
	dir := t.TempDir()

	lock, ok := acquireInstanceLockAt(dir)
	if !ok || lock == nil {
		t.Fatal("primeira aquisição deveria ser aceita")
	}
	// Segundo processo (mesmo PID simulando dono vivo): recusado.
	if other, ok := acquireInstanceLockAt(dir); ok || other != nil {
		t.Fatalf("segunda instância deveria ser recusada: lock=%v ok=%v", other, ok)
	}

	lock.Release()
	if _, err := os.Stat(filepath.Join(dir, "instance.lock")); !os.IsNotExist(err) {
		t.Fatalf("lock deveria ser removido no Release (err=%v)", err)
	}
	again, ok := acquireInstanceLockAt(dir)
	if !ok {
		t.Fatal("aquisição após Release deveria ser aceita")
	}
	again.Release()
}

func TestInstanceLockStalePID(t *testing.T) {
	dir := t.TempDir()
	// PID praticamente certamente inexistente.
	stale := filepath.Join(dir, "instance.lock")
	if err := os.WriteFile(stale, []byte("999999"), 0o644); err != nil {
		t.Fatal(err)
	}
	lock, ok := acquireInstanceLockAt(dir)
	if !ok {
		t.Fatal("marca de PID morto deveria ser assumida")
	}
	lock.Release()
}

func TestProcessAliveSelf(t *testing.T) {
	if !processAlive(os.Getpid()) {
		t.Error("o próprio PID deveria estar vivo")
	}
	if processAlive(999999) {
		t.Error("PID inexistente não deveria estar vivo")
	}
	if processAlive(0) || processAlive(-1) {
		t.Error("PID inválido não deveria estar vivo")
	}
}
