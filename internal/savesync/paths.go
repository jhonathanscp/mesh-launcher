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
	segments := strings.Split(filepath.Clean(pattern), sep)
	results := []string{""}
	for _, seg := range segments {
		if seg == "" {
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
