package sources_test

import (
	"testing"

	"github.com/jhonathanscp/mesh-launcher/internal/sources"
)

func TestClassifyOptionTaxonomyFormatsAndLanguages(t *testing.T) {
	cases := []struct {
		name       string
		source     string
		title      string
		protocol   string
		hoster     string
		wantFmt    string
		wantLang   string
		wantOnline bool
		wantTier   string
		wantTrust  bool
	}{
		{
			name: "FitGirl repack", source: "FitGirl Repacks",
			title: "Cyberpunk 2077 [FitGirl Repack]", protocol: "torrent", hoster: "Torrent",
			wantFmt: sources.FormatRepack, wantLang: sources.LangAllOfficial,
			wantOnline: false, wantTier: sources.HosterTierP2P, wantTrust: true,
		},
		{
			name: "DODI repack", source: "DODI",
			title: "Elden Ring [DODI Repack]", protocol: "torrent", hoster: "Torrent",
			wantFmt: sources.FormatRepack, wantLang: sources.LangAllOfficial,
			wantOnline: false, wantTier: sources.HosterTierP2P, wantTrust: true,
		},
		{
			name: "Free GOG repack", source: "Free GOG",
			title: "Factorio v2.1.24+DLC", protocol: "http", hoster: "HTTP • Gofile",
			wantFmt: sources.FormatRepack, wantLang: sources.LangAllOfficial,
			wantOnline: false, wantTier: sources.HosterTierRecommended, wantTrust: true,
		},
		{
			name: "KaOsKrew repack EN/RU", source: "KaOsKrew",
			title: "Game v1.0", protocol: "torrent", hoster: "Torrent",
			wantFmt: sources.FormatRepack, wantLang: sources.LangEnRu,
			wantOnline: false, wantTier: sources.HosterTierP2P, wantTrust: true,
		},
		{
			name: "ByXatab portable", source: "Xatab",
			title: "Factorio v.2.0.77 [Папка игры (Steam)] (2020)", protocol: "torrent", hoster: "Torrent",
			wantFmt: sources.FormatPortable, wantLang: sources.LangAllOfficial,
			wantOnline: false, wantTier: sources.HosterTierP2P, wantTrust: true,
		},
		{
			name: "ByXatab repack", source: "ByXatab",
			title: "Battlefield V [RePack Decepticon]", protocol: "torrent", hoster: "Torrent",
			wantFmt: sources.FormatRepack, wantLang: sources.LangEnRu,
			wantOnline: false, wantTier: sources.HosterTierP2P, wantTrust: true,
		},
		{
			name: "ByXatab GOG", source: "Xatab",
			title: "Hoa v. 1.03 [GOG] (2021) Лицензия", protocol: "torrent", hoster: "Torrent",
			wantFmt: sources.FormatRepack, wantLang: sources.LangEnRu,
			wantOnline: false, wantTier: sources.HosterTierP2P, wantTrust: true,
		},
		{
			name: "RuTracker portable", source: "RuTracker",
			title: "Hades II [Portable] RUS/ENG", protocol: "torrent", hoster: "Torrent",
			wantFmt: sources.FormatPortable, wantLang: sources.LangInTitle,
			wantOnline: false, wantTier: sources.HosterTierP2P, wantTrust: true,
		},
		{
			name: "RuTracker repack", source: "RuTracker",
			title: "Hades II RePack RUS/ENG", protocol: "torrent", hoster: "Torrent",
			wantFmt: sources.FormatRepack, wantLang: sources.LangInTitle,
			wantOnline: false, wantTier: sources.HosterTierP2P, wantTrust: true,
		},
		{
			name: "Wkeynhk Pioneer online", source: "Wkeynhk",
			title: "Palworld [Pioneer] [Portable] MULTi", protocol: "torrent", hoster: "Torrent",
			wantFmt: sources.FormatPortable, wantLang: sources.LangInTitle,
			wantOnline: true, wantTier: sources.HosterTierP2P, wantTrust: true,
		},
		{
			name: "Wkeynhk Canek77 repack", source: "Wkeynhk",
			title: "Left 4 Dead 2 Canek77", protocol: "torrent", hoster: "Torrent",
			wantFmt: sources.FormatRepack, wantLang: sources.LangInTitle,
			wantOnline: true, wantTier: sources.HosterTierP2P, wantTrust: true,
		},
		{
			name: "Online-Fix pre-installed + online", source: "onlinefix",
			title: "Factorio 2.0.73", protocol: "http", hoster: "HTTP • VikingFile",
			wantFmt: sources.FormatPreInstalled, wantLang: sources.LangAllOfficial,
			wantOnline: true, wantTier: sources.HosterTierRecommended, wantTrust: true,
		},
		{
			name: "SteamRip Coop + Buzzheavier", source: "SteamRip",
			title: "Phasmophobia Free Download (v0.21.0.0 + Co-op)", protocol: "http", hoster: "HTTP • Buzzheavier",
			wantFmt: sources.FormatPreInstalled, wantLang: sources.LangEnRu,
			wantOnline: true, wantTier: sources.HosterTierRecommended, wantTrust: true,
		},
		{
			name: "SteamGG standard hoster", source: "SteamGG",
			title: "Game Free Download", protocol: "http", hoster: "HTTP • DataNodes",
			wantFmt: sources.FormatPreInstalled, wantLang: sources.LangEnRu,
			wantOnline: false, wantTier: sources.HosterTierStandard, wantTrust: true,
		},
		{
			name: "Kazumi torrent = Portable", source: "Kazumi",
			title: "Game v1.0", protocol: "torrent", hoster: "Torrent",
			wantFmt: sources.FormatPortable, wantLang: sources.LangInTitle,
			wantOnline: false, wantTier: sources.HosterTierP2P, wantTrust: true,
		},
		{
			name: "Kazumi HTTP = Pre-instalado", source: "Kazumi",
			title: "Game v1.0", protocol: "http", hoster: "HTTP • Gofile",
			wantFmt: sources.FormatPreInstalled, wantLang: sources.LangInTitle,
			wantOnline: false, wantTier: sources.HosterTierRecommended, wantTrust: true,
		},
		{
			name: "Fonte desconhecida sem trust", source: "Custom Mirror",
			title: "Game Multiplayer", protocol: "http", hoster: "HTTP Direto",
			wantFmt: "", wantLang: "",
			wantOnline: true, wantTier: sources.HosterTierStandard, wantTrust: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := sources.ClassifyOptionTaxonomy(tc.source, tc.title, tc.protocol, tc.hoster)
			if got.Format != tc.wantFmt {
				t.Errorf("Format = %q, want %q", got.Format, tc.wantFmt)
			}
			if got.LanguageScope != tc.wantLang {
				t.Errorf("LanguageScope = %q, want %q", got.LanguageScope, tc.wantLang)
			}
			if got.Online != tc.wantOnline {
				t.Errorf("Online = %v, want %v", got.Online, tc.wantOnline)
			}
			if got.HosterTier != tc.wantTier {
				t.Errorf("HosterTier = %q, want %q", got.HosterTier, tc.wantTier)
			}
			if got.TrustedSource != tc.wantTrust {
				t.Errorf("TrustedSource = %v, want %v", got.TrustedSource, tc.wantTrust)
			}
		})
	}
}
