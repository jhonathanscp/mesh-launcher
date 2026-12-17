package sysmem

import "testing"

func TestTrimProcessTreeSafe(t *testing.T) {
	trimmed, err := TrimProcessTree()
	if err != nil {
		t.Fatalf("TrimProcessTree: %v", err)
	}
	if trimmed < 0 {
		t.Fatalf("trimmed negativo: %d", trimmed)
	}
}
