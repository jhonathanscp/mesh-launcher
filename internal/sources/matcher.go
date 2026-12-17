package sources

import (
	"sort"
	"strconv"
	"strings"

	"github.com/jhonathanscp/mesh-launcher/internal/database/repository"
)

// MatcherVersion é a versão do algoritmo de matching. Ao subir, o
// re-matching completo roda na próxima abertura (ver EnsureMatcherVersion
// no syncer), mesmo que todas as fontes respondam 304.
const MatcherVersion = 3

// matcherVersionMetaKey é a chave em catalog_meta com a versão aplicada.
const matcherVersionMetaKey = "matcher_version"

// editionSuffixes são removidos SOMENTE na Camada 3 (fallback sem sufixo
// de edição), nunca na limpeza base — jogos que são a própria edição
// (ex.: uma entrada "Remastered" no catálogo) casam antes, nas Camadas 1/2.
var editionSuffixes = []string{
	"game of the year edition",
	"goty edition",
	"collectors edition",
	"directors cut",
	"anniversary edition",
	"definitive edition",
	"enhanced edition",
	"ultimate edition",
	"complete edition",
	"standard edition",
	"digital deluxe",
	"deluxe edition",
	"gold edition",
	"ultimate bundle",
	"complete bundle",
	"deluxe bundle",
	"remastered",
	"goty",
}

func stripEditionSuffix(normalized string) string {
	out := normalized
	for {
		changed := false
		for _, suf := range editionSuffixes {
			if out == suf {
				// Título inteiro é só o sufixo: não esvazia.
				continue
			}
			if strings.HasSuffix(out, " "+suf) {
				out = strings.TrimSpace(strings.TrimSuffix(out, " "+suf))
				changed = true
				break
			}
		}
		if !changed {
			return out
		}
	}
}

type catalogEntry struct {
	appID      int64
	popularity float64
	cleanKeys  []string // Camada 1 (basicNormalize)
	canonKeys  []string // Camada 2 (canonicalize das chaves 1)
}

// CatalogMatcher é o índice em memória do catalog_cache para os matches
// em camadas. Candidatos com a mesma chave são desempatados pelo maior
// popularity_score (depois pelo menor app_id, determinístico).
type CatalogMatcher struct {
	entries    []catalogEntry
	byClean    map[string][]int
	byCanon    map[string][]int
	tokenIndex map[string][]int
}

// NewCatalogMatcher pré-indexa as linhas do catálogo local.
func NewCatalogMatcher(rows []repository.CatalogTitleRow) *CatalogMatcher {
	m := &CatalogMatcher{
		byClean:    map[string][]int{},
		byCanon:    map[string][]int{},
		tokenIndex: map[string][]int{},
	}
	for _, row := range rows {
		keySet := map[string]bool{}
		addKey := func(k string) {
			k = basicNormalize(k)
			if k != "" {
				keySet[k] = true
			}
		}
		addKey(NormalizeTitle(row.Title))
		addKey(row.Title)
		addKey(row.NormalizedName)
		addKey(strings.ReplaceAll(row.Slug, "-", " "))
		if len(keySet) == 0 {
			continue
		}
		e := catalogEntry{appID: row.SteamAppID, popularity: row.PopularityScore}
		canonSet := map[string]bool{}
		for k := range keySet {
			e.cleanKeys = append(e.cleanKeys, k)
			ck := canonicalize(k)
			if !canonSet[ck] {
				canonSet[ck] = true
				e.canonKeys = append(e.canonKeys, ck)
			}
		}
		sort.Strings(e.cleanKeys)
		sort.Strings(e.canonKeys)
		m.entries = append(m.entries, e)
	}
	for i := range m.entries {
		e := &m.entries[i]
		for _, k := range e.cleanKeys {
			m.byClean[k] = append(m.byClean[k], i)
		}
		for _, k := range e.canonKeys {
			m.byCanon[k] = append(m.byCanon[k], i)
		}
		seenTok := map[string]bool{}
		for _, k := range e.canonKeys {
			for _, tok := range strings.Fields(k) {
				if !seenTok[tok] {
					seenTok[tok] = true
					m.tokenIndex[tok] = append(m.tokenIndex[tok], i)
				}
			}
		}
	}
	byPopularity := func(idxs []int) {
		sort.Slice(idxs, func(a, b int) bool {
			ea, eb := m.entries[idxs[a]], m.entries[idxs[b]]
			if ea.popularity != eb.popularity {
				return ea.popularity > eb.popularity
			}
			return ea.appID < eb.appID
		})
	}
	for _, idxs := range m.byClean {
		byPopularity(idxs)
	}
	for _, idxs := range m.byCanon {
		byPopularity(idxs)
	}
	return m
}

func (m *CatalogMatcher) lookup(index map[string][]int, key string) int64 {
	idxs := index[key]
	if len(idxs) == 0 {
		return 0
	}
	return m.entries[idxs[0]].appID
}

// matchExact tenta Camadas 1 e 2 para uma chave já limpa/normalizada.
func (m *CatalogMatcher) matchExact(cleanKey string) int64 {
	if id := m.lookup(m.byClean, cleanKey); id > 0 {
		return id
	}
	return m.lookup(m.byCanon, canonicalize(cleanKey))
}

// Match devolve o steam_app_id do catálogo para o título bruto de um
// release, ou 0 quando nada casa com segurança. Ordem estrita:
// 1 exato limpo → 2 canônico → 3 sem sufixo de edição → 4 subtítulo/
// prefixo e similaridade controlada (só títulos longos).
func (m *CatalogMatcher) Match(rawTitle string) int64 {
	clean := CleanReleaseTitle(rawTitle)
	key := NormalizeTitle(rawTitle)
	if key == "" {
		return 0
	}
	// Camada 1 — exato limpo.
	if id := m.lookup(m.byClean, key); id > 0 {
		return id
	}
	// Camada 2 — canônico (romanos, artigo "the").
	canon := canonicalize(key)
	if id := m.lookup(m.byCanon, canon); id > 0 {
		return id
	}
	// Camada 3 — fallback sem sufixo de edição.
	if stripped := stripEditionSuffix(key); stripped != key {
		if id := m.matchExact(stripped); id > 0 {
			return id
		}
	}
	// Camada 4a — parte principal antes de separador de subtítulo.
	for _, prefix := range subtitlePrefixes(clean) {
		prefix = NormalizeTitle(prefix)
		if prefix == "" {
			continue
		}
		words := strings.Fields(prefix)
		if len(words) < 2 && len([]rune(prefix)) < 8 {
			continue
		}
		if id := m.matchExact(prefix); id > 0 {
			return id
		}
		// Prefixo principal pode carregar sufixo de edição
		// ("Elden Ring - Deluxe Edition" estilo invertido): tenta
		// também sem o sufixo sobre o prefixo.
		if stripped := stripEditionSuffix(prefix); stripped != prefix {
			if id := m.matchExact(stripped); id > 0 {
				return id
			}
		}
	}
	// Camada 4b — similaridade controlada (nunca em títulos curtos).
	if len([]rune(canon)) >= 10 {
		if id := m.matchSimilar(canon); id > 0 {
			return id
		}
	}
	return 0
}

// subtitlePrefixes devolve os prefixos do título limpo antes de cada
// separador de subtítulo (":", "-", "–", "—"), da esquerda para a direita.
func subtitlePrefixes(clean string) []string {
	var out []string
	for i, r := range clean {
		if r == ':' || r == '-' || r == '–' || r == '—' {
			prefix := strings.TrimSpace(clean[:i])
			if prefix != "" {
				out = append(out, prefix)
			}
		}
	}
	return out
}

// matchSimilar procura por similaridade >= 0.92 (Levenshtein sobre as
// chaves canônicas), exigindo primeira palavra igual e sequência
// numérica idêntica — cruzamentos como RE2×RE3 ou Stray×Stray Blade
// são rejeitados estruturalmente.
func (m *CatalogMatcher) matchSimilar(canon string) int64 {
	queryNums := numericTokens(canon)
	candidates := map[int]bool{}
	for _, tok := range strings.Fields(canon) {
		for _, idx := range m.tokenIndex[tok] {
			candidates[idx] = true
		}
	}
	bestID := int64(0)
	bestSim := 0.0
	bestPop := -1.0
	for idx := range candidates {
		e := &m.entries[idx]
		for _, key := range e.canonKeys {
			if !equalStringSlices(numericTokens(key), queryNums) {
				continue
			}
			if firstWordOf(key) != firstWordOf(canon) {
				continue
			}
			sim := stringSimilarity(canon, key)
			if sim < 0.92 {
				continue
			}
			if sim > bestSim || (sim == bestSim && e.popularity > bestPop) ||
				(sim == bestSim && e.popularity == bestPop && (bestID == 0 || e.appID < bestID)) {
				bestSim = sim
				bestPop = e.popularity
				bestID = e.appID
			}
		}
	}
	return bestID
}

func firstWordOf(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

func numericTokens(s string) []string {
	var out []string
	for _, tok := range strings.Fields(s) {
		if isNumericToken(tok) {
			out = append(out, tok)
		}
	}
	return out
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// stringSimilarity é 1 - dist(Levenshtein)/max(len) sobre runas.
func stringSimilarity(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	maxLen := len(ra)
	if len(rb) > maxLen {
		maxLen = len(rb)
	}
	if maxLen == 0 {
		return 1
	}
	// Poda segura: similaridade <= min/max; abaixo de 0.92 não serve.
	minLen := len(ra)
	if len(rb) < minLen {
		minLen = len(rb)
	}
	if float64(minLen)/float64(maxLen) < 0.92 {
		return 0
	}
	return 1 - float64(levenshtein(ra, rb))/float64(maxLen)
}

func levenshtein(a, b []rune) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min3(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

func min3(a, b, c int) int {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}

// FormatMatcherVersion devolve MatcherVersion como texto para catalog_meta.
func FormatMatcherVersion() string {
	return strconv.Itoa(MatcherVersion)
}
