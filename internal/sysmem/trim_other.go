//go:build !windows && !linux

package sysmem

// TrimProcessTree é no-op em plataformas sem suporte específico.
func TrimProcessTree() (int, error) {
	return 0, nil
}
