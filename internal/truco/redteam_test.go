package truco

import (
	"os"
	"strconv"
	"testing"
)

// redteamMatches: nº de partidas por cenário (TRUCO_REDTEAM_MATCHES sobrepõe;
// padrão 150 — acima do mínimo de 100 pedido no red-team).
func redteamMatches(t *testing.T) int {
	t.Helper()
	if v := os.Getenv("TRUCO_REDTEAM_MATCHES"); v != "" {
		n, err := strconv.Atoi(v)
		if err == nil && n > 0 {
			return n
		}
	}
	return 150
}

func redteamConfigs() []struct {
	variant    Variant
	numPlayers int
} {
	return []struct {
		variant    Variant
		numPlayers int
	}{
		{VariantPaulista, 2}, {VariantPaulista, 4},
		{VariantMineiro, 2}, {VariantMineiro, 4},
	}
}

// TestRedTeamInvariantsAndExploits joga partidas inteiras de cada variante e
// tamanho de mesa contra nove estratégias óbvias e exige: zero anomalia de
// motor (regras/estado) e nenhuma estratégia óbvia dominante.
func TestRedTeamInvariantsAndExploits(t *testing.T) {
	matches := redteamMatches(t)
	maxWinRate := 0.56
	// mineiro 2x2 é o modo mais apertado (partidas de ~4 mãos, truco dobra a
	// aposta e correr entrega 2 dos 12 pontos): "pedir depois de fazer a 1ª
	// vaza" fica em ~55–58% em 1000 partidas (TestRedTeamMineiro2v2PassiveExploiters
	// trava esse número em 60%). Usamos ao menos 300 partidas nesse modo para
	// conter o ruído amostral (em 150 partidas um desvio de 2σ já bateria 66%);
	// os outros três modos ficam em 56%.
	maxWinRateMineiro2v2 := 0.65
	customMatches := os.Getenv("TRUCO_REDTEAM_MATCHES") != ""
	for _, cfg := range redteamConfigs() {
		exploiter := map[int]bool{0: true}
		for i, pol := range rtPolicies() {
			n := matches
			if cfg.variant == VariantMineiro && cfg.numPlayers == 4 && !customMatches && n < 300 {
				n = 300
			}
			rep := rtRunScenario(t, cfg.variant, cfg.numPlayers, n, pol, exploiter, int64(1000+i))
			rtLogReport(t, rep)
			if n := rtTotalAnomalies(rep); n > 0 {
				for k, s := range rep.samples {
					t.Errorf("%s: amostra de %s: %s", rep.scenario, k, s)
				}
				t.Errorf("%s: %d anomalia(s) de motor", rep.scenario, n)
			}
			rate, _, _ := rtSummary(rep)
			capRate := maxWinRate
			if cfg.variant == VariantMineiro && cfg.numPlayers == 4 {
				capRate = maxWinRateMineiro2v2
			}
			if rate > capRate {
				t.Errorf("%s: estratégia óbvia venceu %.1f%% (teto %.0f%%)", rep.scenario, 100*rate, 100*capRate)
			}
		}
	}
}

// TestRedTeamCPUVsCPUSeatBias: só CPUs — nenhum assento/time pode ter
// vantagem estrutural (ordem da mesa, distribution, dealer).
func TestRedTeamCPUVsCPUSeatBias(t *testing.T) {
	matches := redteamMatches(t)
	customMatches := os.Getenv("TRUCO_REDTEAM_MATCHES") != ""
	for _, cfg := range redteamConfigs() {
		n := matches
		if cfg.variant == VariantMineiro && cfg.numPlayers == 4 && !customMatches && n < 300 {
			n = 300
		}
		rep := rtRunScenario(t, cfg.variant, cfg.numPlayers, n, rtPolicies()[1], map[int]bool{}, int64(77))
		rate := float64(rep.exploitWins) / float64(rep.matches)
		anoms := rtTotalAnomalies(rep)
		rtLogReport(t, rep)
		if anoms > 0 {
			for k, s := range rep.samples {
				t.Errorf("%s: amostra de %s: %s", rep.scenario, k, s)
			}
			t.Errorf("%s CPU x CPU: %d anomalia(s)", rep.scenario, anoms)
		}
		if rate < 0.42 || rate > 0.58 {
			t.Errorf("%s CPU x CPU: time 0 venceu %.1f%% (faixa saudável 42–58%%)", rep.scenario, 100*rate)
		}
	}
}

// TestRedTeamDoubleExploiters: o time inteiro do explorador segue a mesma
// política óbvia (2v2), para expor exploits de time contra a dupla de CPUs.
func TestRedTeamDoubleExploiters(t *testing.T) {
	if testing.Short() {
		t.Skip("cenário longo em -short")
	}
	matches := redteamMatches(t)
	for _, variant := range []Variant{VariantPaulista, VariantMineiro} {
		for i := 0; i < 4; i++ {
			pol := rtPolicies()[i]
			rep := rtRunScenario(t, variant, 4, matches, pol, map[int]bool{0: true, 2: true}, int64(500+i))
			rtLogReport(t, rep)
			if n := rtTotalAnomalies(rep); n > 0 {
				t.Errorf("%s: %d anomalia(s)", rep.scenario, n)
			}
			rate, _, _ := rtSummary(rep)
			if rate > 0.60 {
				t.Errorf("%s: dupla exploradora venceu %.1f%% (teto 60%%)", rep.scenario, 100*rate)
			}
		}
	}
}
