package main

import (
	"testing"
	"time"
)

func TestDoubleClickDetector(t *testing.T) {
	now := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	d := &doubleClickDetector{
		window: 500 * time.Millisecond,
		now:    func() time.Time { return now },
	}

	if d.Tap() {
		t.Fatal("primeiro clique não deve disparar duplo clique")
	}

	now = now.Add(250 * time.Millisecond)
	if !d.Tap() {
		t.Fatal("segundo clique dentro da janela de 500 ms deve disparar duplo clique")
	}

	// Deve resetar o estado para um terceiro clique rápido não disparar novamente.
	now = now.Add(100 * time.Millisecond)
	if d.Tap() {
		t.Fatal("terceiro clique imediato deve iniciar nova contagem e retornar false")
	}

	// Estourando a janela de 500 ms também não deve disparar.
	now = now.Add(501 * time.Millisecond)
	if d.Tap() {
		t.Fatal("clique após expirar janela de 500 ms não deve disparar duplo clique")
	}
}

func TestFormatTrayStatus(t *testing.T) {
	tests := []struct {
		name     string
		status   trayStatus
		wantText string
		wantKind trayStatusKind
	}{
		{
			name:     "jogando",
			status:   trayStatus{RunningGameTitle: "Hollow Knight", ActiveDownloads: 2, TotalSpeedBPS: 5 * 1024 * 1024},
			wantText: "Jogando: Hollow Knight",
			wantKind: trayStatusPlaying,
		},
		{
			name:     "baixando com velocidade",
			status:   trayStatus{ActiveDownloads: 2, TotalSpeedBPS: 15 * 1024 * 1024},
			wantText: "Baixando (2) • 15.0 MB/s",
			wantKind: trayStatusDownloading,
		},
		{
			name:     "baixando preparando",
			status:   trayStatus{ActiveDownloads: 1, TotalSpeedBPS: 0},
			wantText: "Baixando (1) • preparando...",
			wantKind: trayStatusDownloading,
		},
		{
			name:     "pausado singular",
			status:   trayStatus{PausedDownloads: 1},
			wantText: "1 download pausado",
			wantKind: trayStatusPaused,
		},
		{
			name:     "pausado plural",
			status:   trayStatus{PausedDownloads: 3},
			wantText: "3 downloads pausados",
			wantKind: trayStatusPaused,
		},
		{
			name:     "ocioso",
			status:   trayStatus{},
			wantText: "Em segundo plano",
			wantKind: trayStatusIdle,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotText, gotKind := formatTrayStatus(tc.status)
			if gotText != tc.wantText || gotKind != tc.wantKind {
				t.Fatalf("formatTrayStatus(%+v) = (%q, %d), want (%q, %d)", tc.status, gotText, gotKind, tc.wantText, tc.wantKind)
			}
		})
	}
}

func TestComputePopupRect(t *testing.T) {
	// Caso padrão: taskbar embaixo em tela 1920x1080 (workBottom=1040).
	x, y := computePopupRect(1820, 1060, 272, 240, 0, 0, 1920, 1040)
	if x < 8 || x+272 > 1920-8 {
		t.Fatalf("x fora da área útil: %d", x)
	}
	if y < 8 || y+240 > 1040-8 {
		t.Fatalf("y fora da área útil: %d", y)
	}

	// Taskbar no topo (cursor próximo de y=20): deve abrir abaixo e manter margem >= 8.
	xTop, yTop := computePopupRect(10, 20, 272, 240, 0, 40, 1920, 1080)
	if xTop != 8 {
		t.Fatalf("xTop = %d, want 8", xTop)
	}
	if yTop != 48 {
		t.Fatalf("yTop = %d, want 48", yTop)
	}

	// Monitor secundário à esquerda com coordenadas negativas.
	xNeg, yNeg := computePopupRect(-100, 1060, 272, 240, -1920, 0, 0, 1040)
	if xNeg < -1920+8 || xNeg+272 > -8 {
		t.Fatalf("xNeg fora do monitor negativo: %d", xNeg)
	}
	if yNeg < 8 || yNeg+240 > 1040-8 {
		t.Fatalf("yNeg fora do monitor negativo: %d", yNeg)
	}
}
