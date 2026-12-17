package sources_test

import (
	"testing"

	"github.com/jhonathanscp/mesh-launcher/internal/sources"
)

func TestNormalizeTitle(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"fitgirl brackets e versão", "Cyberpunk 2077 [v2.12 + All DLCs] [FitGirl Repack]", "cyberpunk 2077"},
		{"sufixo FitGirl", "Cyberpunk 2077 - FitGirl", "cyberpunk 2077"},
		{"ano entre parênteses", "Resident Evil 4 (2023) [DODI Repack]", "resident evil 4"},
		{"dois pontos", "THE WITCHER 3: WILD HUNT", "the witcher 3 wild hunt"},
		{"MULTi em colchetes", "NieR Automata [MULTi14]", "nier automata"},
		{"apóstrofo Baldur", "Baldur's Gate 3 - ElAmigos", "baldurs gate 3"},
		{"versão solta", "Elden Ring v1.10.1", "elden ring"},
		{"versão MULTi x64", "Elden Ring v1.10.1 MULTi12 x64", "elden ring"},
		{"diacríticos removidos", "God of War Ragnarök [ElAmigos]", "god of war ragnarok"},
		{"InsaneRamZes", "Hades II - InsaneRamZes", "hades ii"},
		{"GOG em parênteses", "Stardew Valley (GOG)", "stardew valley"},
		{"Steam Rip", "Hollow Knight Steam Rip", "hollow knight"},
		{"KaOs", "Doom Eternal [KaOs]", "doom eternal"},
		{"Empress", "Portal 2 - Empress", "portal 2"},
		{"Rune solto", "It Takes Two Rune", "it takes two"},
		{"Goldberg solto", "Hogwarts Legacy Goldberg", "hogwarts legacy"},
		{"Portable", "Red Dead Redemption 2 - Portable", "red dead redemption 2"},
		{"DODI Repack", "The Last of Us Part I [DODI Repack]", "the last of us part i"},
		{"GTA V", "Grand Theft Auto V [FitGirl Repack]", "grand theft auto v"},
		{"Assassin's com sufixo", "Assassin's Creed Mirage - FitGirl", "assassins creed mirage"},
		{"Update 3", "Sekiro Shadows Die Twice Update 3", "sekiro shadows die twice"},
		{"Build 12345", "Dark Souls III Build 12345", "dark souls iii"},
		{"Steam Rip em colchetes", "Tekken 8 [v1.05] [Steam Rip]", "tekken 8"},
		{"hífen Spider-Man", "Spider-Man Remastered - FitGirl", "spider man remastered"},
		{"MULTi separado", "Final Fantasy XVI MULTi 12", "final fantasy xvi"},
		{"símbolo de marca", "Horizon Zero Dawn™ Complete Edition", "horizon zero dawn complete edition"},
		{"GOTY solto", "Cyberpunk 2077 Ultimate Edition GOTY", "cyberpunk 2077 ultimate edition"},
		{"colchetes no início", "[FitGirl Repack] Elden Ring", "elden ring"},
		{"GOTY Edition", "NieR: Automata - GOTY Edition [ElAmigos]", "nier automata"},
		{"x86", "Ori and the Blind Forest Definitive Edition x86", "ori and the blind forest definitive edition"},
		{"número com vírgula", "Warhammer 40,000: Space Marine 2", "warhammer 40 000 space marine 2"},
		{"Sid Meier's", "Sid Meier's Civilization VI", "sid meiers civilization vi"},
		{"versão longa", "Dishonored 2 [DODI] v1.77.43.2", "dishonored 2"},
		{"x64 em colchetes", "Control Ultimate Edition [x64]", "control ultimate edition"},
		{"MULTi e GOG", "Prince of Persia The Lost Crown MULTi14 GOG", "prince of persia the lost crown"},
		{"Empress Repack", "Senua's Saga Hellblade II - Empress Repack", "senuas saga hellblade ii"},
		{"Steam em colchetes", "Persona 5 Royal [Steam]", "persona 5 royal"},
		{"Director's Cut", "Death Stranding Director's Cut [FitGirl]", "death stranding directors cut"},
		{"só tags", "[FitGirl Repack] (v1.04)", ""},
		{"DLCs solto", "Some Game All DLCs", "some game"},
		// SteamRIP e afins: sufixos promocionais (causa raiz do 0% local).
		{"Stray Free Game", "Stray Free Game", "stray"},
		{"Stray Free Download versão", "Stray Free Download (v1.5#368)", "stray"},
		{"Free Download solto", "Wartales Free Download (v1.0.49946)", "wartales"},
		{"Pre-Installed + extra", "Cyberpunk 2077 Pre-Installed + Phantom Liberty", "cyberpunk 2077"},
		{"Build solto com número grande", "Red Dead Redemption 2 Build 1491.50 (DODI Repack)", "red dead redemption 2"},
		{"Deluxe mantido na camada 1", "Dark Souls III – Deluxe Edition", "dark souls iii deluxe edition"},
		{"e-comercial vira and", "Dungeons & Dragons", "dungeons and dragons"},
		{"marca registrada some", "Some Game® Deluxe", "some game deluxe"},
		{"rev e hotfix", "Some Game Rev. 3 HotFix 2", "some game"},
		{"incluindo DLCs corta", "Some Game Including All DLCs", "some game"},
		// Casos reais da auditoria multi-fonte (OnlineFix, Xatab, Free GOG, FitGirl, DODI, SteamRip).
		{"onlinefix Factorio", "Factorio 2.0.73", "factorio"},
		{"onlinefix Factorio antigo", "Factorio 1.1.104", "factorio"},
		{"gog Factorio +DLC colado", "Factorio v2.1.24+DLC", "factorio"},
		{"xatab Factorio com v.", "Factorio v.2.0.77 [Папка игры (Steam)] (2020)", "factorio"},
		{"xatab Factorio GOG Lic", "Factorio v.1.1.104 [GOG] (2020) Лицензия", "factorio"},
		{"xatab v. pontuado", "Queen's Domain v.1.01.08 [Архив] (2026)", "queens domain"},
		{"xatab v. com espaço", "Hoa v. 1.03 [GOG] (2021) Лицензия", "hoa"},
		{"xatab v.CL", "Sacred 2 Remaster v.CL22266 [RePack Decepticon] (2025)", "sacred 2 remaster"},
		{"xatab v.+plus", "Mortal Shell II v.102263+3065 [Папка игры] (2026)", "mortal shell ii"},
		{"onlinefix mod russo colado", "Cyberpunk 2077 Build 23102026Версия модификации:  0.2.2-beta", "cyberpunk 2077"},
		{"onlinefix mod ingles", "Papers, Please 1.4.11 Modification version: 0.1.2", "papers please"},
		{"onlinefix sufixo letra", "Stream Train 1.0.6c", "stream train"},
		{"onlinefix sufixo ponto letra", "PEAK 2.6.b", "peak"},
		{"onlinefix versao patch", "Solium Infernum 1.1.2p1.84573", "solium infernum"},
		{"preserva PC no titulo real", "PC Store Together 1.4.5", "pc store together"},
	}

	if len(cases) < 30 {
		t.Fatalf("suíte deve ter pelo menos 30 casos, tem %d", len(cases))
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sources.NormalizeTitle(tc.raw); got != tc.want {
				t.Errorf("NormalizeTitle(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}
