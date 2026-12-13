package savesync

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeZipEntries(t *testing.T, entries map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "crafted.zip")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCreateAndExtractRoundTrip(t *testing.T) {
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "save.dat"), []byte("hello-save"), 0o644); err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte{7, 8, 9}, 1000)
	if err := os.WriteFile(filepath.Join(src, "sub", "bin.dat"), payload, 0o644); err != nil {
		t.Fatal(err)
	}

	zipPath, hash, err := CreateSaveZip(src)
	if err != nil {
		t.Fatalf("CreateSaveZip: %v", err)
	}
	defer os.Remove(zipPath)
	if len(hash) != 64 {
		t.Fatalf("hash = %q, want sha256 hex 64", hash)
	}

	dest := filepath.Join(t.TempDir(), "restored")
	if err := ExtractZipSafe(zipPath, dest); err != nil {
		t.Fatalf("ExtractZipSafe: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "save.dat"))
	if err != nil || string(got) != "hello-save" {
		t.Errorf("save.dat = %q err=%v", got, err)
	}
	gotBin, err := os.ReadFile(filepath.Join(dest, "sub", "bin.dat"))
	if err != nil || !bytes.Equal(gotBin, payload) {
		t.Errorf("bin.dat diverge (err=%v)", err)
	}

	// Conteúdo alterado → hash diferente (base do dedupe).
	if err := os.WriteFile(filepath.Join(src, "save.dat"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	zip2, hash2, err := CreateSaveZip(src)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(zip2)
	if hash2 == hash {
		t.Error("hash deveria mudar após alterar o save")
	}
}

func TestExtractRejectsZipSlip(t *testing.T) {
	badNames := []string{
		"../evil.txt",
		"sub/../../evil.txt",
		"/absolute/evil.txt",
		"C:\\evil.txt",
		"C:/evil.txt",
		"..\\evil.txt",
	}
	for _, name := range badNames {
		t.Run(name, func(t *testing.T) {
			zipPath := writeZipEntries(t, map[string]string{name: "pwned", "ok.txt": "ok"})
			dest := filepath.Join(t.TempDir(), "dest")
			if err := ExtractZipSafe(zipPath, dest); err == nil {
				t.Fatalf("entrada %q deveria ser rejeitada", name)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "evil.txt")); !os.IsNotExist(err) {
				t.Errorf("arquivo escapou da pasta (%v)", err)
			}
			if _, err := os.Stat(filepath.Join(dest, "ok.txt")); !os.IsNotExist(err) {
				t.Error("validação deve ocorrer antes de extrair qualquer entrada")
			}
		})
	}
}

func TestExtractRejectsSymlinkEntry(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	hdr := &zip.FileHeader{Name: "link", Method: zip.Store}
	hdr.SetMode(os.ModeSymlink | 0o777)
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("/etc/passwd")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "link.zip")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "dest")
	if err := ExtractZipSafe(p, dest); err == nil {
		t.Fatal("symlink no zip deveria ser rejeitado")
	}
}

func TestCreateSaveZipIgnoresSymlinks(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "real.txt"), []byte("real"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(src, "real.txt"), filepath.Join(src, "link.txt")); err != nil {
		t.Skipf("symlink indisponível neste ambiente: %v", err)
	}
	zipPath, _, err := CreateSaveZip(src)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(zipPath)
	dest := filepath.Join(t.TempDir(), "out")
	if err := ExtractZipSafe(zipPath, dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "link.txt")); !os.IsNotExist(err) {
		t.Errorf("symlink não deveria entrar no zip (stat err=%v)", err)
	}
	if got, _ := os.ReadFile(filepath.Join(dest, "real.txt")); string(got) != "real" {
		t.Errorf("real.txt = %q", got)
	}
}

func TestExpandPathWithEnv(t *testing.T) {
	env := map[string]string{
		"APPDATA":      `C:\Users\Me\AppData\Roaming`,
		"LOCALAPPDATA": `C:\Users\Me\AppData\Local`,
		"USERPROFILE":  `C:\Users\Me`,
		"DOCUMENTS":    `C:\Users\Me\Documents`,
		"PUBLIC":       `C:\Users\Public`,
		"PROGRAMDATA":  `C:\ProgramData`,
		"HOME":         "/home/me",
	}
	slash := func(s string) string { return strings.ReplaceAll(s, "\\", "/") }
	cases := []struct{ pattern, want string }{
		{`%APPDATA%\Game\Saves`, "C:/Users/Me/AppData/Roaming/Game/Saves"},
		{`%LOCALAPPDATA%\Game`, "C:/Users/Me/AppData/Local/Game"},
		{`%USERPROFILE%\Documents\Game`, "C:/Users/Me/Documents/Game"},
		{`%DOCUMENTS%\Game`, "C:/Users/Me/Documents/Game"},
		{`%PUBLIC%\Game`, "C:/Users/Public/Game"},
		{`%PROGRAMDATA%\Game`, "C:/ProgramData/Game"},
		{"~/.config/Game", "/home/me/.config/Game"},
		{"%USERPROFILE%/steamapps/compatdata/{appId}/pfx/drive_c/save", "C:/Users/Me/steamapps/compatdata/1091500/pfx/drive_c/save"},
		{`%USERID%\Saves`, "*/Saves"},
	}
	for _, tc := range cases {
		got := ExpandPathWithEnv(env, tc.pattern, 1091500)
		if slash(got) != slash(tc.want) {
			t.Errorf("Expand(%q) = %q, want %q", tc.pattern, got, tc.want)
		}
	}
}

func TestExpandWildcardsPrefersNumericIDs(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"alice", "678901", "12345"} {
		dir := filepath.Join(root, name, "Saves")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	matches := expandWildcards(filepath.Join(root, "*", "Saves"))
	if len(matches) != 3 {
		t.Fatalf("matches = %v, want 3", matches)
	}
	if !strings.Contains(matches[0], "12345") {
		t.Errorf("primeiro match deveria ser o ID numérico menor: %v", matches)
	}
}
