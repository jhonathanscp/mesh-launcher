package sources

import (
	"regexp"
	"strings"
)

// OptionTaxonomy reúne os metadados operacionais classificados localmente
// segundo a documentação oficial da Hydra Library (formato, idiomas, online,
// consistência do downloader/hoster, DLCs e status de confiança da fonte).
type OptionTaxonomy struct {
	Format        string `json:"format,omitempty"`         // "Repack" | "Pré-instalado" | "Portable"
	FormatNote    string `json:"format_note,omitempty"`
	LanguageScope string `json:"language_scope,omitempty"` // "Todos os idiomas" | "EN / RU" | "Ver no título"
	LanguageNote  string `json:"language_note,omitempty"`
	Online        bool   `json:"online"`
	OnlineNote    string `json:"online_note,omitempty"`
	HosterTier    string `json:"hoster_tier,omitempty"`    // "recommended" | "standard" | "p2p" | "debrid"
	HosterNote    string `json:"hoster_note,omitempty"`
	DLCNote       string `json:"dlc_note,omitempty"`
	TrustedSource bool   `json:"trusted_source"`
}

const (
	FormatRepack       = "Repack"
	FormatPreInstalled = "Pré-instalado"
	FormatPortable     = "Portable"

	LangAllOfficial = "Todos os idiomas"
	LangEnRu        = "EN / RU"
	LangInTitle     = "Ver no título"

	HosterTierRecommended = "recommended"
	HosterTierStandard    = "standard"
	HosterTierP2P         = "p2p"
	HosterTierDebrid      = "debrid"
)

const (
	noteRepack       = "Versão compactada com instalador (setup.exe). Após instalar, os arquivos do instalador podem ser removidos para economizar espaço."
	notePreInstalled = "Jogo pré-instalado compactado — basta extrair com WinRAR ou 7-Zip para jogar."
	notePortable     = "Jogo pronto para uso imediato, sem necessidade de extração ou instalação."

	noteLangAll     = "Na maioria dos jogos, possui suporte para todos os idiomas oficiais do jogo."
	noteLangEnRu    = "Em jogos maiores, costuma incluir apenas Inglês e/ou Russo (jogos leves geralmente mantêm todos os idiomas)."
	noteLangInTitle = "Os idiomas disponíveis variam por release — verifique diretamente no título da opção."

	noteOnlineGeneral = "Suporta multiplayer online. Todos os jogadores devem estar na mesma versão; na Steam (Spacewar) joga apenas com outros usuários de Online-Fix; na Epic/Xbox pode funcionar com originais. Jogos com LAN funcionam com qualquer fonte via Radmin/rede local."

	noteDLCGOG     = "Na fonte GOG, as DLCs possuem instaladores (setups) separados além do jogo base."
	noteDLCGeneral = "Geralmente inclui DLCs disponíveis; confira o conteúdo exato no site oficial da fonte."
)

var (
	onlineTitleRe  = regexp.MustCompile(`(?i)\b(?:co-?op|multiplayer|online)\b`)
	wkeynhkOnline  = regexp.MustCompile(`(?i)\b(?:pioneer|canek77)\b`)
	portableTagRe  = regexp.MustCompile(`(?i)\[portable\]`)
	xatabRepackRe  = regexp.MustCompile(`(?i)\b(?:repack|gog)\b`)
)

// CanonicalSourceKind identifica a família conhecida da Hydra Library a
// partir do nome da fonte cadastrada/espelhada.
func CanonicalSourceKind(sourceName string) string {
	norm := strings.ToLower(strings.TrimSpace(sourceName))
	replacer := strings.NewReplacer("-", "", "_", "", "'", "", "’", "", " ", "")
	compact := replacer.Replace(norm)

	switch {
	case strings.Contains(compact, "dodi"):
		return "dodi"
	case strings.Contains(compact, "fitgirl"):
		return "fitgirl"
	case strings.Contains(compact, "gog"):
		return "gog"
	case strings.Contains(compact, "kaos"):
		return "kaoskrew"
	case strings.Contains(compact, "tinyrepack"):
		return "tinyrepacks"
	case strings.Contains(compact, "empress"):
		return "empress"
	case strings.Contains(compact, "xatab"):
		return "byxatab"
	case strings.Contains(compact, "rutracker"):
		return "rutracker"
	case strings.Contains(compact, "wkeynhk"):
		return "wkeynhk"
	case strings.Contains(compact, "onlinefix"):
		return "onlinefix"
	case strings.Contains(compact, "steamrip"):
		return "steamrip"
	case strings.Contains(compact, "atop"):
		return "atopgames"
	case strings.Contains(compact, "shisuy"):
		return "shisuy"
	case strings.Contains(compact, "steamgg"):
		return "steamgg"
	case strings.Contains(compact, "kazumi"):
		return "kazumi"
	default:
		return ""
	}
}

// ClassifyOptionTaxonomy classifica formato, idiomas, suporte online,
// consistência do downloader/hoster e notas de DLC a partir dos metadados
// locais da opção de download.
func ClassifyOptionTaxonomy(sourceName, rawTitle, protocol, hosterLabel string) OptionTaxonomy {
	kind := CanonicalSourceKind(sourceName)
	isTorrent := strings.EqualFold(strings.TrimSpace(protocol), ProtocolTorrent)

	out := OptionTaxonomy{
		TrustedSource: kind != "",
	}

	// 1. Formato & Idiomas (regras exatas da documentação Hydra Library).
	switch kind {
	case "dodi", "fitgirl", "gog":
		out.Format = FormatRepack
		out.FormatNote = noteRepack
		out.LanguageScope = LangAllOfficial
		out.LanguageNote = noteLangAll
	case "kaoskrew", "tinyrepacks", "empress":
		out.Format = FormatRepack
		out.FormatNote = noteRepack
		out.LanguageScope = LangEnRu
		out.LanguageNote = noteLangEnRu
	case "byxatab":
		if xatabRepackRe.MatchString(rawTitle) {
			out.Format = FormatRepack
			out.FormatNote = noteRepack
			out.LanguageScope = LangEnRu
			out.LanguageNote = noteLangEnRu
		} else {
			out.Format = FormatPortable
			out.FormatNote = notePortable
			out.LanguageScope = LangAllOfficial
			out.LanguageNote = noteLangAll
		}
	case "rutracker", "wkeynhk":
		if portableTagRe.MatchString(rawTitle) {
			out.Format = FormatPortable
			out.FormatNote = notePortable
		} else {
			out.Format = FormatRepack
			out.FormatNote = noteRepack
		}
		out.LanguageScope = LangInTitle
		out.LanguageNote = noteLangInTitle
	case "onlinefix":
		out.Format = FormatPreInstalled
		out.FormatNote = notePreInstalled
		out.LanguageScope = LangAllOfficial
		out.LanguageNote = noteLangAll
	case "steamrip", "atopgames", "shisuy", "steamgg":
		out.Format = FormatPreInstalled
		out.FormatNote = notePreInstalled
		out.LanguageScope = LangEnRu
		out.LanguageNote = noteLangEnRu
	case "kazumi":
		if isTorrent {
			out.Format = FormatPortable
			out.FormatNote = notePortable
		} else {
			out.Format = FormatPreInstalled
			out.FormatNote = notePreInstalled
		}
		out.LanguageScope = LangInTitle
		out.LanguageNote = noteLangInTitle
	default:
		// Fonte customizada: inferência conservadora por palavras no título.
		lowerTitle := strings.ToLower(rawTitle)
		switch {
		case portableTagRe.MatchString(rawTitle) || strings.Contains(lowerTitle, "portable"):
			out.Format = FormatPortable
			out.FormatNote = notePortable
		case strings.Contains(lowerTitle, "repack") || strings.Contains(lowerTitle, "gog"):
			out.Format = FormatRepack
			out.FormatNote = noteRepack
		case strings.Contains(lowerTitle, "pre-installed") || strings.Contains(lowerTitle, "preinstalled"):
			out.Format = FormatPreInstalled
			out.FormatNote = notePreInstalled
		}
	}

	// 2. Online / Multiplayer.
	if kind == "onlinefix" ||
		onlineTitleRe.MatchString(rawTitle) ||
		(kind == "wkeynhk" && wkeynhkOnline.MatchString(rawTitle)) {
		out.Online = true
		out.OnlineNote = noteOnlineGeneral
	}

	// 3. Downloader / Hoster.
	cleanHoster := strings.TrimSpace(strings.TrimPrefix(hosterLabel, "HTTP • "))
	switch {
	case isTorrent || strings.EqualFold(cleanHoster, "Torrent"):
		out.HosterTier = HosterTierP2P
		out.HosterNote = "Download P2P via Torrent — depende de seeds e peers ativos para velocidade máxima."
	case isDebridHoster(cleanHoster):
		out.HosterTier = HosterTierDebrid
		out.HosterNote = "Serviço Debrid pago (" + cleanHoster + ") para download direto rápido e consistente."
	case isRecommendedHoster(cleanHoster):
		out.HosterTier = HosterTierRecommended
		out.HosterNote = cleanHoster + " é um dos hosters gratuitos mais consistentes de download direto (arquivo compactado). Serviços Debrid (Real-Debrid, Torbox, Nimbus) também oferecem alta estabilidade."
	default:
		out.HosterTier = HosterTierStandard
		label := cleanHoster
		if label == "" {
			label = "HTTP Direto"
		}
		out.HosterNote = label + " é um hoster gratuito de download direto (arquivo compactado); a velocidade pode variar. Gofile, VikingFile e Buzzheavier costumam ser mais consistentes, além de serviços Debrid (Real-Debrid, Torbox, Nimbus)."
	}

	// 4. DLCs.
	if kind == "gog" || (kind == "byxatab" && strings.Contains(strings.ToLower(rawTitle), "gog")) {
		out.DLCNote = noteDLCGOG
	} else if out.TrustedSource {
		out.DLCNote = noteDLCGeneral
	}

	return out
}

func isRecommendedHoster(hoster string) bool {
	switch strings.ToLower(strings.TrimSpace(hoster)) {
	case "gofile", "vikingfile", "buzzheavier":
		return true
	default:
		return false
	}
}

func isDebridHoster(hoster string) bool {
	lower := strings.ToLower(strings.TrimSpace(hoster))
	return strings.Contains(lower, "real-debrid") ||
		strings.Contains(lower, "realdebrid") ||
		strings.Contains(lower, "torbox") ||
		strings.Contains(lower, "nimbus")
}
