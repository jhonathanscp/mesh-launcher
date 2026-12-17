package sources

import (
	"regexp"
	"strings"
	"unicode"
)

// NormalizeTitle extrai a chave básica normalizada de um título de
// release/repack (Etapa 5 refined): limpa ruído de release e normaliza
// caixa/pontuação/diacríticos. É a Camada 1 do matcher (ver matcher.go);
// algarismos romanos e o artigo "the" só são unificados na Camada 2
// (CanonicalTitle), para não colapsar jogos distintos por acidente.
//
// Pipeline:
//  1. CleanReleaseTitle: remove blocos [...]/ (...), corta extras após
//     "+ Incl./Including/With All DLCs", remove frases promocionais e de
//     cena (Free Download, FitGirl, CODEX...) e padrões soltos de
//     versão/build/rev/hotfix/patch;
//  2. normalização: minúsculas, sem diacríticos (fold latin), sem ™®©,
//     & -> and, apóstrofo some, pontuação -> espaço colapsado.
// O título original de exibição continua em source_items.raw_title.
func NormalizeTitle(raw string) string {
	s := CleanReleaseTitle(raw)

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
		case tok == "build" || tok == "update" || tok == "version" || tok == "rev" || tok == "revision" || tok == "patch" || tok == "hotfix":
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

// CleanReleaseTitle remove o ruído de release mantendo a forma legível
// do título (caixa e diacríticos preservados para exibição/debug).
func CleanReleaseTitle(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = removeBracketedBlocks(s)
	s = cutExtrasSuffix(s)
	s = cutRepackGroupSuffix(s)
	s = modVersionRe.ReplaceAllString(s, " ")
	s = promoPhraseRe.ReplaceAllString(s, " ")
	s = gotyEditionRe.ReplaceAllString(s, " ")
	s = allDlcsRe.ReplaceAllString(s, " ")
	s = looseVersionRe.ReplaceAllString(s, " ")
	s = strings.Trim(s, " \t\r\n-–—|:./")
	return strings.Join(strings.Fields(s), " ")
}

var (
	steamRipRe     = regexp.MustCompile(`(?i)\bsteam\s+rip\b`)
	gotyEditionRe  = regexp.MustCompile(`(?i)\bgoty(\s+edition)?\b`)
	allDlcsRe      = regexp.MustCompile(`(?i)\ball\s+dlcs?\b`)
	multiTokenRe   = regexp.MustCompile(`^multi(\d+)?$`)
	versionTokenRe = regexp.MustCompile(`^v\.?\d+(\.\d+)*[a-z]?$`)

	// Fatias de extras: "+ All DLCs", "+DLC", "+ Bonus", "+ OST", "+Unrated",
	// "Incl. ...", "Including ...", "With All DLCs" encerram o título base.
	plusExtrasRe = regexp.MustCompile(`(?i)(?:\s\+\s*|\+\s*(?:all\s+)?dlcs?\b|\+\s*unrated\b|\+\s*bonus\b|\+\s*ost\b)`)
	inclExtrasRe = regexp.MustCompile(`(?i)\s+(incl\.?|including|with\s+all\s+dlcs?)\b`)

	// Versões soltas em qualquer posição ("v1.5#368", "v.1.01.08", "v. 1.03",
	// "v.6624722", "v.12.12.04.15P", "v.CL22266", "v.102263+3065",
	// "v.1.0.1158.16_v7", "v.UE.4.27.0_1.5.7", "Build 1491.50",
	// "1.1.2p1.84573", "1.0.6c", "2.6.b", "Rev. 3", "HotFix #1.1", "Patch 4").
	looseVersionRe = regexp.MustCompile(`(?i)(?:\bv\.ue\.\d+(?:[._]\d+)*\b|\bv\.cl\d+\b|\bv\.\s*\d+(?:[._]\d+)*(?:[a-z0-9_]*)(?:\+\d+)?(?:\s*#\s*\d+)?\b|\bv\d+(?:\.\d+)+(?:[a-z0-9_]*)(?:\+\d+)?(?:\s*#\s*\d+)?\b|\bv\d+(?:#\s*\d+)?\b|\b\d+\.\d+(?:\.\d+)*(?:[a-z]\d+(?:\.\d+)*|\.?[a-z])?\b|\b(?:build|update|rev\.?|revision|patch)\s*\d+(?:\.\d+)*[a-z0-9-]*|\bhotfix\b(?:\s*#?\s*\d+(?:\.\d+)*)?)`)

	// Sufixo de versão de modificação em russo/inglês (ex.: "Версия модификации: 0.2.2-beta",
	// "Modification version: 0.1.2", "Modification version: Build 20260929-1516").
	modVersionRe = regexp.MustCompile(`(?i)(?:версия\s+модификации|modification\s+version)\s*:?\s*(?:build\s*)?[\d.a-z_-]+`)

	// Frases promocionais/de cena (ordem: mais longas primeiro).
	promoPhraseRe = regexp.MustCompile(`(?i)(?:\bfree\s+game\s+download\b|\bfree\s+download\b|\bfree\s+pc\s+game\b|\bfree\s+game\b|\bpre[-\s]?installed\b|\bfull\s+game\b|\bfull\s+version\b|\bpc\s+game\b|\bpc\s+download\b|\bpc\s+recompiled?\b|\bxbox\s+series\s+recompile\b|\bdirect\s+download\b|\bfitgirl\s+repack\b|\bdodi\s+repack\b|\bonline[-\s]?fix\b|\bno[-\s]?dvd\b|\bdrm[-\s]?free\b|\bwindows\s+7\s+fix\b|\bfast\s+install\b|\bslow\s+install\b|\bsteam\s*rip\b|\bfitgirl\b|\bdodi\b|\bsteamrip\b|\belamigos\b|\bkaos\b|\bxatab\b|\bchovka\b|\bgog\b|\brepack(?:\s+(?:by|от)\s+\S+)?\b|\bportable\b|\bcrackfix\b|\bdenuvoless\b|\bp2p\b|\bcodex\b|\brune\b|\btenoke\b|\bempress\b|\bskidrow\b|\bplaza\b|\bflt\b|\brazor1911\b|\bgoldberg\b|\binsaneramzes\b|\bлицензия\b|\bpc\s*\|\s*)`)
)

// cutExtrasSuffix corta o título no primeiro marcador de extras.
func cutExtrasSuffix(s string) string {
	cut := len(s)
	if loc := plusExtrasRe.FindStringIndex(s); loc != nil && loc[0] < cut {
		cut = loc[0]
	}
	if loc := inclExtrasRe.FindStringIndex(s); loc != nil && loc[0] < cut {
		cut = loc[0]
	}
	return strings.TrimSpace(s[:cut])
}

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
	"xatab":        true,
	"chovka":       true,
	"codex":        true,
	"tenoke":       true,
	"skidrow":      true,
	"plaza":        true,
	"flt":          true,
	"razor1911":    true,
	"denuvoless":   true,
	"crackfix":     true,
	"лицензия":     true,
}

// repackGroups são reconhecidos como início de sufixo após separador.
var repackGroups = map[string]bool{
	"fitgirl": true, "dodi": true, "elamigos": true, "kaos": true,
	"empress": true, "rune": true, "goldberg": true, "insaneramzes": true,
	"portable": true, "repack": true, "steamrip": true, "xatab": true,
	"chovka": true, "codex": true, "tenoke": true, "skidrow": true,
	"plaza": true, "flt": true, "razor1911": true, "denuvoless": true,
	"crackfix": true, "online": true,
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

// foldDiacritic mapeia letras latinas acentuadas para ASCII base
// (àáâãäå→a, èéêë→e, ìíîï→i, òóôõöø→o, ùúûü→u, ýÿ→y, ñ→n, ç→c,
// ß→ss, æ→ae, œ→oe, ł→l, đ→d, þ→th). Tudo em minúsculas.
var foldDiacritic = map[rune]string{
	'à': "a", 'á': "a", 'â': "a", 'ã': "a", 'ä': "a", 'å': "a", 'ā': "a", 'ă': "a", 'ą': "a",
	'è': "e", 'é': "e", 'ê': "e", 'ë': "e", 'ē': "e", 'ĕ': "e", 'ė': "e", 'ę': "e", 'ě': "e",
	'ì': "i", 'í': "i", 'î': "i", 'ï': "i", 'ĩ': "i", 'ī': "i", 'ĭ': "i", 'į': "i", 'ı': "i",
	'ò': "o", 'ó': "o", 'ô': "o", 'õ': "o", 'ö': "o", 'ø': "o", 'ō': "o", 'ŏ': "o", 'ő': "o",
	'ù': "u", 'ú': "u", 'û': "u", 'ü': "u", 'ũ': "u", 'ū': "u", 'ŭ': "u", 'ů': "u", 'ű': "u", 'ų': "u",
	'ý': "y", 'ÿ': "y", 'ñ': "n", 'ç': "c", 'ć': "c", 'č': "c", 'ş': "s", 'š': "s", 'ś': "s",
	'ß': "ss", 'æ': "ae", 'œ': "oe", 'ł': "l", 'đ': "d", 'þ': "th", 'ð': "d", 'ŋ': "n",
}

// basicNormalize é a normalização da Camada 1 aplicada a qualquer título
// (releases já limpos ou nomes do catálogo): minúsculas, fold de
// diacríticos, sem ™®©, & -> and, apóstrofo some, pontuação -> espaço.
func basicNormalize(s string) string {
	return strings.Join(strings.Fields(normalizePunctuation(s)), " ")
}

// normalizePunctuation mantém letras/dígitos (e '.' entre dígitos, para
// preservar o reconhecimento de versões como v1.0.4), em minúsculas e
// sem diacríticos. Símbolos ™®© somem sem virar espaço.
func normalizePunctuation(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		switch {
		case r == '\'' || r == '’' || r == '™' || r == '®' || r == '©':
			continue
		case r == '&':
			b.WriteString(" and ")
		case r == '.':
			if i > 0 && i+1 < len(runes) && unicode.IsDigit(runes[i-1]) && unicode.IsDigit(runes[i+1]) {
				b.WriteRune(r)
			} else {
				b.WriteRune(' ')
			}
		default:
			lower := unicode.ToLower(r)
			if folded, ok := foldDiacritic[lower]; ok {
				b.WriteString(folded)
			} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
				b.WriteRune(lower)
			} else {
				b.WriteRune(' ')
			}
		}
	}
	return b.String()
}

// romanNumerals converte algarismos romanos isolados (tokens inteiros).
var romanNumerals = map[string]string{
	"ii": "2", "iii": "3", "iv": "4", "v": "5", "vi": "6",
	"vii": "7", "viii": "8", "ix": "9", "x": "10",
}

// canonicalize aplica a Camada 2 sobre uma string já na Camada 1:
// algarismos romanos isolados viram dígitos e o artigo inicial "the " sai.
func canonicalize(normalized string) string {
	fields := strings.Fields(normalized)
	out := fields[:0]
	for _, tok := range fields {
		if num, ok := romanNumerals[tok]; ok {
			tok = num
		}
		out = append(out, tok)
	}
	if len(out) > 1 && out[0] == "the" {
		out = out[1:]
	}
	return strings.Join(out, " ")
}

// CanonicalTitle é a chave da Camada 2 para um título de release.
func CanonicalTitle(raw string) string {
	return canonicalize(NormalizeTitle(raw))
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
