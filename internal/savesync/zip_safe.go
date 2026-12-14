package savesync

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// CreateSaveZip compacta recursivamente a pasta de save em um .zip
// temporário (ignorando symlinks), devolvendo o caminho do arquivo e o
// SHA-256 hex minúsculo do conteúdo. O chamador é responsável por apagar
// o arquivo temporário após o upload.
func CreateSaveZip(dir string) (zipPath string, sha256Hex string, err error) {
	resolvedDir, err := resolveZipSource(dir)
	if err != nil {
		return "", "", err
	}
	dir = resolvedDir

	tmp, err := os.CreateTemp("", "mesh-save-*.zip")
	if err != nil {
		return "", "", fmt.Errorf("savesync: criar zip temporário: %w", err)
	}
	tmpPath := tmp.Name()
	zw := zip.NewWriter(tmp)

	fileCount := 0
	walkErr := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil // nunca segue symlinks (arquivo ou pasta)
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(fi)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		header.Method = zip.Deflate
		w, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(w, f)
		closeErr := f.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		fileCount++
		return nil
	})
	closeErr := zw.Close()
	tmpCloseErr := tmp.Close()
	if walkErr != nil {
		_ = os.Remove(tmpPath)
		return "", "", fmt.Errorf("savesync: compactar pasta de save: %w", walkErr)
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", "", fmt.Errorf("savesync: fechar zip: %w", closeErr)
	}
	if tmpCloseErr != nil {
		_ = os.Remove(tmpPath)
		return "", "", tmpCloseErr
	}
	if fileCount == 0 {
		_ = os.Remove(tmpPath)
		return "", "", fmt.Errorf("savesync: pasta de save vazia (%s) — nada para enviar", dir)
	}

	sum, err := hashFileSHA256(tmpPath)
	if err != nil {
		_ = os.Remove(tmpPath)
		return "", "", err
	}
	return tmpPath, sum, nil
}

// resolveZipSource aceita pasta, arquivo regular ou padrão de arquivo
// (caminhos do Ludusavi como ...\Slot_1\Data.sav ou ...\*.sav): um
// arquivo é compactado junto de sua pasta pai; um padrão expande para
// o primeiro match antes da mesma normalização.
func resolveZipSource(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("savesync: caminho de save vazio")
	}
	if strings.ContainsAny(filepath.Base(path), "*?") {
		matches, err := filepath.Glob(path)
		if err != nil {
			return "", fmt.Errorf("savesync: padrão de save inválido (%s): %w", path, err)
		}
		if len(matches) == 0 {
			return "", fmt.Errorf("savesync: nenhum arquivo corresponde a %s", path)
		}
		path = matches[0]
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("savesync: pasta de save não encontrada (%s): %w", path, err)
	}
	if info.IsDir() {
		return path, nil
	}
	parent := filepath.Dir(path)
	if !isExistingDir(parent) {
		return "", fmt.Errorf("savesync: pasta de save não encontrada (%s)", parent)
	}
	return parent, nil
}

func hashFileSHA256(zipPath string) (string, error) {
	f, err := os.Open(zipPath)
	if err != nil {
		return "", fmt.Errorf("savesync: abrir zip para hash: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("savesync: calcular SHA-256: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ExtractZipSafe extrai zipPath para destDir com proteção rigorosa contra
// Zip Slip: TODAS as entradas são validadas antes de qualquer escrita —
// nomes com "..", caminhos absolutos, letras de drive e symlinks são
// rejeitados, e o caminho final precisa ficar dentro de destDir.
func ExtractZipSafe(zipPath, destDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("savesync: abrir zip %s: %w", zipPath, err)
	}
	defer r.Close()
	return extractZipReader(&r.Reader, destDir)
}

// ExtractZipBytesSafe é ExtractZipSafe para um .zip já em memória.
func ExtractZipBytesSafe(data []byte, destDir string) error {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("savesync: ler zip em memória: %w", err)
	}
	return extractZipReader(r, destDir)
}

func extractZipReader(r *zip.Reader, destDir string) error {
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}

	// Passada 1: validar todas as entradas antes de tocar o disco.
	for _, f := range r.File {
		if err := validateZipEntry(f, absDest); err != nil {
			return err
		}
	}

	// Passada 2: extrair.
	for _, f := range r.File {
		name := zipEntryRelName(f.Name)
		target := filepath.Join(absDest, filepath.FromSlash(name))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("savesync: criar pasta %s: %w", target, err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("savesync: criar pasta do save: %w", err)
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("savesync: ler entrada %q do zip: %w", f.Name, err)
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = rc.Close()
			return fmt.Errorf("savesync: criar arquivo do save %s: %w", target, err)
		}
		_, copyErr := io.Copy(out, rc)
		_ = rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return fmt.Errorf("savesync: extrair %q: %w", f.Name, copyErr)
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

// zipEntryRelName normaliza separadores para "/" e remove "." inicial.
func zipEntryRelName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = strings.TrimPrefix(name, "./")
	return path.Clean("/" + name)[1:]
}

func validateZipEntry(f *zip.File, absDest string) error {
	name := f.Name
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("savesync: entrada vazia no zip")
	}
	normalized := strings.ReplaceAll(name, "\\", "/")
	// Absolutos e drive letters (C:/ ou C:\ já normalizado).
	if strings.HasPrefix(normalized, "/") {
		return fmt.Errorf("savesync: entrada com caminho absoluto rejeitada: %q", name)
	}
	if len(normalized) >= 2 && normalized[1] == ':' && isASCIILetter(normalized[0]) {
		return fmt.Errorf("savesync: entrada com letra de drive rejeitada: %q", name)
	}
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return fmt.Errorf("savesync: entrada com \"..\" (Zip Slip) rejeitada: %q", name)
		}
	}
	// Symlinks: modo do FileInfo e external attributes Unix (S_IFLNK).
	if f.FileInfo().Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("savesync: entrada symlink rejeitada: %q", name)
	}
	if (f.ExternalAttrs>>16)&0o170000 == 0o120000 {
		return fmt.Errorf("savesync: entrada symlink rejeitada: %q", name)
	}
	// Garante que o destino final permanece dentro de destDir.
	target := filepath.Join(absDest, filepath.FromSlash(zipEntryRelName(name)))
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(absDest, absTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("savesync: entrada fora da pasta de save rejeitada: %q", name)
	}
	return nil
}

func isASCIILetter(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}
