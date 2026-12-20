package truco

import "testing"

// rtLateOutcomeHook, quando definido, recebe o desfecho (CPU pontuou?) de cada
// mão em que a CPU pagou um pedido tardio do explorador (sondas de calibração).
var rtLateOutcomeHook func(cpuScored bool)

type lateSample struct {
	edge float64 // cardEdge da mão remanescente da CPU que decidiu
	max  int     // força da melhor carta restante
	man  int     // manilhas restantes na mão de quem decidiu
	won  bool
	turn int // 1 = quem decidiu é o pé da 2ª vaza (joga depois do abridor)
}

func rtPolicyByName(name string) rtPolicy {
	for _, p := range rtPolicies() {
		if p.name == name {
			return p
		}
	}
	panic("política desconhecida: " + name)
}

// TestRedTeamCalibrateLateAsk2v2 mede, no 2x2, a chance real de voltar depois
// de perder a 1ª vaza em função da mão remanescente de quem responde. Só
// loga: é a medição que sustenta os centros de handWinProb (17% no 2x2).
func TestRedTeamCalibrateLateAsk2v2(t *testing.T) {
	if testing.Short() {
		t.Skip("sonda de calibração")
	}
	pol := rtPolicyByName("ask_after_first_trick")
	samples := make([]lateSample, 0, 4000)
	prevResp, prevHook := cpuRespondOverride, rtLateOutcomeHook
	defer func() { cpuRespondOverride, rtLateOutcomeHook = prevResp, prevHook }()
	var cur *lateSample
	cpuRespondOverride = func(dc decisionContext) CPUAction {
		s := dc.snap.CurrentHand
		if dc.snap.NumPlayers == 4 && s.Round >= 2 && len(s.TrickResults) >= 1 && s.TrickResults[0] != dc.team {
			man, mx := 0, 0
			for _, c := range dc.cards {
				if p := dc.variant.CardPower(c, s.Manilha); p >= 100 {
					man++
					if p > mx {
						mx = p
					}
				}
			}
			samples = append(samples, lateSample{edge: cardEdge(dc.cards, dc.variant, s.Manilha), max: mx, man: man, turn: btoi(dc.snap.TurnPlayer == s.RoundStart)})
			cur = &samples[len(samples)-1]
			return CPUAction{Kind: "accept"}
		}
		return CPUAction{}
	}
	rtLateOutcomeHook = func(won bool) {
		if cur != nil {
			cur.won = won
			cur = nil
		}
	}
	for _, variant := range []Variant{VariantPaulista, VariantMineiro} {
		samples = samples[:0]
		for i := 0; i < 4; i++ {
			rtRunScenario(t, variant, 4, 200, pol, map[int]bool{0: true}, int64(5000+i))
		}
		won := 0
		for _, s := range samples {
			if s.won {
				won++
			}
		}
		t.Logf("%s 2x2: pagou pedido tardio depois de perder a 1ª e voltou %.1f%% (n=%d)", variant, pct(won, len(samples)), len(samples))
		type bucket struct {
			name  string
			match func(s lateSample) bool
			won   int
			n     int
		}
		bs := []bucket{
			{"manilha na mão", func(s lateSample) bool { return s.man > 0 }, 0, 0},
			{"sem manilha, edge>=0.15", func(s lateSample) bool { return s.man == 0 && s.edge >= 0.15 }, 0, 0},
			{"sem manilha, -0.15<edge<0.15", func(s lateSample) bool { return s.man == 0 && s.edge < 0.15 && s.edge > -0.15 }, 0, 0},
			{"sem manilha, edge<=-0.15", func(s lateSample) bool { return s.man == 0 && s.edge <= -0.15 }, 0, 0},
		}
		for i := range bs {
			for _, s := range samples {
				if bs[i].match(s) {
					bs[i].n++
					if s.won {
						bs[i].won++
					}
				}
			}
			if bs[i].n > 0 {
				t.Logf("  %-28s volta %5.1f%%  (n=%d)", bs[i].name, pct(bs[i].won, bs[i].n), bs[i].n)
			}
		}
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// No 2x2 a vantagem de um explorador não pode depender do time em que ele
// senta: com o primeiro entregador alternando, trocar o explorador do time 0
// para o time 1 muda a taxa por menos de 10 pontos.
func TestRedTeamPassiveExploiterSeatIndependent(t *testing.T) {
	if testing.Short() {
		t.Skip("simulação longa")
	}
	for _, variant := range []Variant{VariantMineiro, VariantPaulista} {
		for _, name := range []string{"never_fold", "weakest_first"} {
			pol := rtPolicyByName(name)
			var w0, w1, n int
			for i := 0; i < 4; i++ {
				r0 := rtRunScenario(t, variant, 4, 200, pol, map[int]bool{0: true}, int64(9700+i))
				r1 := rtRunScenario(t, variant, 4, 200, pol, map[int]bool{1: true}, int64(9700+i))
				w0 += r0.exploitWins
				w1 += r1.matches - r1.exploitWins // explorador no time 1
				n += r0.matches
			}
			r0, r1 := 100*float64(w0)/float64(n), 100*float64(w1)/float64(n)
			t.Logf("%s 2x2 %s: explorador no time 0 vence %.1f%% | no time 1 vence %.1f%% (%d partidas cada)", variant, name, r0, r1, n)
			if d := r0 - r1; d > 10 || d < -10 {
				t.Errorf("%s 2x2 %s: vantagem do explorador depende do time (%.1f%% x %.1f%%)", variant, name, r0, r1)
			}
		}
	}
}

// Mineiro 2x2 é o modo mais apertado (partidas de ~3 mãos, truco dobra a
// aposta): as sondas de 150 partidas ficam a menos de 4 pontos do teto, então
// cada política é confirmada com 1000 partidas.
func TestRedTeamMineiro2v2PassiveExploiters(t *testing.T) {
	if testing.Short() {
		t.Skip("simulação longa")
	}
	// limite conhecido: "pedir depois de fazer a 1ª vaza" fica em ~58% (correr
	// entrega 2 dos 12 pontos e a volta depois de perder a 1ª vaza é ~15%)
	const maxWinRate = 0.60
	seed := int64(777)
	for _, name := range []string{"weakest_first", "ask_after_first_trick", "never_fold", "always_raise", "strongest_first", "ask_first_trick"} {
		pol := rtPolicyByName(name)
		wins, total := 0, 0
		for i := 0; i < 5; i++ {
			rep := rtRunScenario(t, VariantMineiro, 4, 200, pol, map[int]bool{0: true}, seed+int64(i))
			wins += rep.exploitWins
			total += rep.matches
		}
		rate := float64(wins) / float64(total)
		t.Logf("mineiro/4p/%-22s expl vence %5.1f%% (%d partidas)", pol.name, 100*rate, total)
		if rate > maxWinRate {
			t.Errorf("mineiro/4p/%s: estratégia óbvia venceu %.1f%% em %d partidas (teto 60%%)", pol.name, 100*rate, total)
		}
	}
}
