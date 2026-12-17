//go:build linux

package sysmem

// TrimProcessTree é no-op no Linux (debug.FreeOSMemory() no Go já libera páginas
// ociosas com MADV_DONTNEED e WebView2 não existe nesta plataforma).
func TrimProcessTree() (int, error) {
	return 0, nil
}
