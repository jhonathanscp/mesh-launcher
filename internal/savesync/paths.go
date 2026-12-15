package savesync

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Expansão de caminhos de save (Etapa 5): variáveis estilo Windows
// (%APPDATA% etc.), "~", {appId} e curingas de segmento (ex.: IDs
// numéricos de usuário do Steam/Ubisoft). A parte dependente de SO
// (platformEnv) vive em paths_windows.go / paths_linux.go.

// ExpandPath expande um padrão de caminho usando as variáveis do SO.
func ExpandPath(pattern string, appID int64) string {
	return ExpandPathWithEnv(platformEnv(), pattern, appID)
}

// ExpandPathWithEnv é a expansão pura (testável sem depender do SO):
// substitui {appId}, ~/ e %VAR% pelas entradas de env (chaves em
// maiúsculas). Variáveis de usuário desconhecidas (%USERID% e similares)
// viram o segmento curinga "*".
func ExpandPathWithEnv(env map[string]string, pattern string, appID int64) string {
	if env == nil {
		env = map[string]string{}
	}
	out := strings.TrimSpace(pattern)
	appIDRe := regexp.MustCompile(`(?i)\{appid\}`)
	out = appIDRe.ReplaceAllString(out, strconv.FormatInt(appID, 10))
	upper := make(map[string]string, len(env))
	for k, v := range env {
		upper[strings.ToUpper(k)] = v
	}
	if home := firstEnv(upper, "HOME", "USERPROFILE"); home != "" {
		if out == "~" {
			out = home
		} else if strings.HasPrefix(out, "~/") || strings.HasPrefix(out, `~\`) {
			out = home + out[1:]
		}
	}
	varNames := regexp.MustCompile(`%([^%]+)%`)
	out = varNames.ReplaceAllStringFunc(out, func(match string) string {
		name := strings.ToUpper(match[1 : len(match)-1])
		if v, ok := upper[name]; ok && v != "" {
			return v
		}
		if strings.Contains(name, "USER") && (strings.Contains(name, "ID") || strings.Contains(name, "STEAM")) {
			return "*"
		}
		return match
	})
	return normalizeSeparatorsForOS(out, pattern)
}

func firstEnv(env map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := env[strings.ToUpper(k)]; v != "" {
			return v
		}
	}
	return ""
}

// normalizeSeparatorsForOS converte separadores para o SO atual quando o
// padrão usa "\" (caminhos Windows) ou "/" — no Linux, padrões Wine já
// vêm com "/" e são preservados.
func normalizeSeparatorsForOS(expanded, original string) string {
	if filepath.Separator == '\\' {
		return filepath.FromSlash(strings.ReplaceAll(expanded, "\\", "/"))
	}
	if strings.Contains(original, "\\") && !strings.Contains(original, "/") {
		// Padrão estilo Windows sendo expandido em SO Unix: trata "\"
		// como separador (ex.: caminhos de save cruzados em testes).
		return strings.ReplaceAll(expanded, "\\", "/")
	}
	return expanded
}

// expandWildcards expande segmentos com "*" de um padrão já expandido,
// listando diretórios reais. Segmento "*" puro prefere nomes numéricos
// (IDs de usuário Steam/Ubisoft) antes dos demais.
func expandWildcards(pattern string) []string {
	if !strings.ContainsAny(pattern, "*?") {
		return []string{pattern}
	}
	sep := string(filepath.Separator)
	// Preserva a raiz do volume: filepath.Join("C:", "Users") devolveria
	// "C:Users" (caminho relativo ao diretório corrente da unidade), o que
	// quebraria padrões absolutos do Ludusavi como
	// %LOCALAPPDATA%\...\Slots\Slot_1\*.sav.
	volume := filepath.VolumeName(pattern)
	rest := strings.TrimPrefix(pattern, volume)
	rooted := strings.HasPrefix(rest, sep) || strings.HasPrefix(rest, "/")
	rest = strings.TrimLeft(rest, `/\`)
	root := ""
	switch {
	case volume != "":
		root = volume + sep
	case rooted:
		root = sep
	}
	segments := strings.Split(filepath.Clean(rest), sep)
	results := []string{root}
	for _, seg := range segments {
		if seg == "" || seg == "." {
			continue
		}
		var next []string
		if strings.ContainsAny(seg, "*?") {
			for _, base := range results {
				dir := base
				if dir == "" {
					dir = "."
				}
				entries, err := os.ReadDir(dir)
				if err != nil {
					continue
				}
				var names []string
				for _, e := range entries {
					if ok, _ := path.Match(seg, e.Name()); ok {
						names = append(names, e.Name())
					}
				}
				sort.Slice(names, func(i, j int) bool {
					ni, nj := isNumericName(names[i]), isNumericName(names[j])
					if ni != nj {
						return ni // numéricos primeiro
					}
					return names[i] < names[j]
				})
				for _, n := range names {
					next = append(next, filepath.Join(append([]string{base}, n)...))
				}
			}
		} else {
			for _, base := range results {
				next = append(next, filepath.Join(base, seg))
			}
		}
		results = next
		if len(results) == 0 {
			return nil
		}
	}
	return results
}

func isNumericName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isExistingDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// resolveSaveTargets normaliza caminhos resolvidos de save em pastas
// compactáveis, preservando a ordem e removendo duplicatas:
//  1. pasta existente → mantida;
//  2. arquivo existente (ex.: ...\Slot_1\Data.sav) → pasta pai;
//  3. padrão de arquivo (ex.: ...\*.sav) sem match → pasta pai, quando
//     ela existe e contém arquivos correspondentes;
//  4. caminho irresolvido → mantido (a validação de existência fica
//     para CreateSaveZip, que devolve um erro descritivo).
func resolveSaveTargets(resolved []string) []string {
	out := make([]string, 0, len(resolved))
	seen := map[string]bool{}
	add := func(p string) {
		if strings.TrimSpace(p) == "" {
			return
		}
		p = filepath.Clean(p)
		if seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	for _, candidate := range resolved {
		if info, err := os.Stat(candidate); err == nil {
			if info.IsDir() {
				add(candidate)
			} else {
				// Arquivo regular: compactamos a pasta que o contém.
				add(filepath.Dir(candidate))
			}
			continue
		}
		if parent, ok := wildcardFileParent(candidate); ok {
			add(parent)
			continue
		}
		if looksLikeSaveFile(candidate) {
			// Máquina limpa / jogo nunca aberto: o arquivo ainda não
			// existe, mas o manifesto aponta para ele (Data.sav) — a
			// pasta pai é o alvo da restauração.
			add(filepath.Dir(candidate))
			continue
		}
		add(candidate)
	}
	return out
}

// saveFileExt casa extensões de arquivo de save no último segmento
// (Data.sav, save.dat, settings.json...). Exige ao menos uma letra, para
// não confundir pastas versionadas ("Game v1.2") com arquivos.
var saveFileExt = regexp.MustCompile(`\.[A-Za-z][A-Za-z0-9]{0,4}$`)

// looksLikeSaveFile reports whether p ends in a file-like segment.
func looksLikeSaveFile(p string) bool {
	base := filepath.Base(p)
	if base == "" || base == "." || base == ".." {
		return false
	}
	return saveFileExt.MatchString(base)
}

// staticFallbackTarget deriva um alvo concreto de um padrão com curingas
// quando NENHUM diretório do caminho existe ainda (máquina limpa / jogo
// nunca aberto): remove os segmentos com *? e, se o último segmento
// original (literal) parece arquivo, sobe para a pasta pai. Retorna "" se
// não sobra nada utilizável. É o último recurso antes do erro
// "nenhum caminho conhecido" — o catálogo TEM um caminho mapeado, só o
// disco ainda não.
func staticFallbackTarget(pattern string) string {
	if !strings.ContainsAny(pattern, "*?") {
		return ""
	}
	sep := string(filepath.Separator)
	volume := filepath.VolumeName(pattern)
	rest := strings.TrimPrefix(pattern, volume)
	rooted := strings.HasPrefix(rest, sep) || strings.HasPrefix(rest, "/")
	rest = strings.TrimLeft(rest, `/\`)
	segments := strings.Split(filepath.Clean(rest), sep)
	kept := make([]string, 0, len(segments))
	for _, seg := range segments {
		if seg == "" || seg == "." || strings.ContainsAny(seg, "*?") {
			continue
		}
		kept = append(kept, seg)
	}
	if len(kept) == 0 {
		return ""
	}
	root := ""
	switch {
	case volume != "":
		root = volume + sep
	case rooted:
		root = sep
	}
	joined := filepath.Join(append([]string{root}, kept...)...)
	last := segments[len(segments)-1]
	if !strings.ContainsAny(last, "*?") && looksLikeSaveFile(last) {
		joined = filepath.Dir(joined)
	}
	if joined == "" || joined == "." || joined == root {
		return ""
	}
	return joined
}

// wildcardFileParent resolve a pasta pai de um padrão de arquivo
// (ex.: ...\Slot_1\*.sav) quando ela existe e há arquivos que casam.
func wildcardFileParent(pattern string) (string, bool) {
	if !strings.ContainsAny(filepath.Base(pattern), "*?") {
		return "", false
	}
	parent := filepath.Dir(pattern)
	if !isExistingDir(parent) {
		return "", false
	}
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return "", false
	}
	return parent, true
}
