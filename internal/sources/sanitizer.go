package sources

import (
	"regexp"
	"strings"
	"unicode"
)

// NormalizeTitle extrai o título base normalizado (minúsculas, sem pontuação)
// de um nome sujo de release/repack. É determinístico e preserva números que
// fazem parte do nome do jogo ("cyberpunk 2077", "resident evil 4",
// "the witcher 3") — apenas versões técnicas ligadas a tokens como
// v1.0.4/Build/Update são removidas.
//
// Pipeline:
//  1. remove blocos entre colchetes [...] e parênteses (...);
//  2. corta sufixos de grupos de repack após separadores (" - FitGirl", ...);
//  3. remove tokens técnicos (versões, MULTiNN, x64, GOG, Steam Rip, grupos);
//  4. normaliza caixa, pontuação e espaços.
func NormalizeTitle(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}

	s = removeBracketedBlocks(s)
	s = cutRepackGroupSuffix(s)

	// "Steam Rip" some como frase antes da limpeza por token.
	s = steamRipRe.ReplaceAllString(s, " ")
	s = gotyEditionRe.ReplaceAllString(s, " ")
	s = allDlcsRe.ReplaceAllString(s, " ")

	s = normalizePunctuation(s)

	fields := strings.Fields(s)
	out := make([]string, 0, len(fields))
	for i := 0; i < len(fields); i++ {
		tok := fields[i]
		if isNumericToken(tok) {
			out = append(out, tok)
			continue
		}
		switch {
		case isVersionToken(tok), versionNumberRe.MatchString(tok):
			continue
		case tok == "build" || tok == "update" || tok == "version":
			// Consome o número seguinte, se houver ("Build 12345", "Update 3").
			if i+1 < len(fields) && isVersionishNumber(fields[i+1]) {
				i++
			}
			continue
		case multiTokenRe.MatchString(tok):
			// "MULTi 12" (número separado) também consome o próximo token.
			if i+1 < len(fields) && isNumericToken(fields[i+1]) {
				i++
			}
			continue
		case droppedTokens[tok]:
			continue
		default:
			out = append(out, tok)
		}
	}
	return strings.Join(out, " ")
}

var (
	steamRipRe     = regexp.MustCompile(`(?i)\bsteam\s+rip\b`)
	gotyEditionRe  = regexp.MustCompile(`(?i)\bgoty(\s+edition)?\b`)
	allDlcsRe      = regexp.MustCompile(`(?i)\ball\s+dlcs?\b`)
	multiTokenRe   = regexp.MustCompile(`^multi(\d+)?$`)
	versionTokenRe = regexp.MustCompile(`^v\d+(\.\d+)*$`)
)

// droppedTokens são removidos como palavras isoladas em qualquer posição.
var droppedTokens = map[string]bool{
	"repack":       true,
	"gog":          true,
	"x64":          true,
	"x86":          true,
	"amd64":        true,
	"dlc":          true,
	"dlcs":         true,
	"goty":         true,
	"fitgirl":      true,
	"dodi":         true,
	"elamigos":     true,
	"kaos":         true,
	"empress":      true,
	"rune":         true,
	"goldberg":     true,
	"insaneramzes": true,
	"portable":     true,
}

// repackGroups são reconhecidos como início de sufixo após separador.
var repackGroups = map[string]bool{
	"fitgirl": true, "dodi": true, "elamigos": true, "kaos": true,
	"empress": true, "rune": true, "goldberg": true, "insaneramzes": true,
	"portable": true, "repack": true,
}

// removeBracketedBlocks remove [...] e (...) (inclusive aninhados do mesmo
// tipo). Um bloco não fechado descarta o restante da string.
func removeBracketedBlocks(s string) string {
	var b strings.Builder
	depthSquare, depthParen := 0, 0
	for _, r := range s {
		switch r {
		case '[':
			depthSquare++
		case ']':
			if depthSquare > 0 {
				depthSquare--
			}
		case '(':
			depthParen++
		case ')':
			if depthParen > 0 {
				depthParen--
			}
		default:
			if depthSquare == 0 && depthParen == 0 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

var separatorRe = regexp.MustCompile(`\s+[-–—|]\s+`)

// cutRepackGroupSuffix corta a string no primeiro separador cujo segmento
// começa com um grupo de repack conhecido ("Game - FitGirl Repack" → "Game").
func cutRepackGroupSuffix(s string) string {
	locs := separatorRe.FindAllStringIndex(s, -1)
	for _, loc := range locs {
		rest := strings.TrimSpace(s[loc[1]:])
		first := firstWord(rest)
		if repackGroups[first] {
			return strings.TrimSpace(s[:loc[0]])
		}
	}
	return s
}

func firstWord(s string) string {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(fields[0])
}

// normalizePunctuation mantém apenas letras/dígitos (e '.' entre dígitos,
// para preservar o reconhecimento de versões como v1.0.4), em minúsculas.
func normalizePunctuation(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		switch {
		case r == '\'' || r == '’':
			// Apóstrofo em nome próprio some sem virar espaço ("Assassin's" → "assassins").
			continue
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		case r == '.' && i > 0 && i+1 < len(runes) &&
			unicode.IsDigit(runes[i-1]) && unicode.IsDigit(runes[i+1]):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	return b.String()
}

func isNumericToken(tok string) bool {
	for _, r := range tok {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return tok != ""
}

func isVersionToken(tok string) bool { return versionTokenRe.MatchString(tok) }

// isVersionishNumber é um token numérico simples ou uma versão pontuada.
func isVersionishNumber(tok string) bool {
	return isNumericToken(tok) || versionTokenRe.MatchString(tok) || versionNumberRe.MatchString(tok)
}

var versionNumberRe = regexp.MustCompile(`^\d+(\.\d+)+$`)
