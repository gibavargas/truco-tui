package truco

import "testing"

// TestRedTeamCalibrateOpening varre os pesos de abertura da 1ª vaza contra as
// políticas mais agressivas (pedir truco depois de fazer a 1ª vaza, nunca
// correr, humano ganancioso) e imprime a taxa de vitória do explorador por
// combinação. Serve para calibrar cpuOpenStrongBias/cpuOpenWeakBias.
func TestRedTeamCalibrateOpening(t *testing.T) {
	if testing.Short() {
		t.Skip("varredura longa em -short")
	}
	origS, origW := cpuOpenStrongBias, cpuOpenWeakBias
	defer func() { cpuOpenStrongBias, cpuOpenWeakBias = origS, origW }()
	pols := rtPolicies()
	type cfg struct{ s, w float64 }
	for _, c := range []cfg{{0.0, 0.0}, {0.0, 0.10}, {0.05, 0.0}, {0.05, 0.10}, {0.15, 0.0}, {0.30, 0.0}, {0.30, 0.10}, {0.50, 0.0}} {
		cpuOpenStrongBias, cpuOpenWeakBias = c.s, c.w
		for _, variant := range []Variant{VariantPaulista, VariantMineiro} {
			for _, pi := range []int{7, 1, 8} {
				rep := rtRunScenario(t, variant, 2, 400, pols[pi], map[int]bool{0: true}, int64(4100+int(c.s*100)*10+int(c.w*100)+pi))
				rate, _, _ := rtSummary(rep)
				t.Logf("forte +%.2f fraca +%.2f | %-30s expl vence %5.1f%% | fez1ª→vence: CPU %.0f%% expl %.0f%% | perdeu1ª→vence: CPU %.0f%% expl %.0f%%",
					c.s, c.w, rep.scenario, 100*rate,
					pct(rep.calMadeWon, rep.calMadeTotal), pct(rep.calExpMadeWon, rep.calExpMadeTotal),
					pct(rep.calLostWon, rep.calLostTotal), pct(rep.calExpLostWon, rep.calExpLostTotal))
				if n := rtTotalAnomalies(rep); n > 0 {
					t.Errorf("%s: %d anomalias: %v", rep.scenario, n, rep.anomalies)
				}
			}
		}
	}
}
