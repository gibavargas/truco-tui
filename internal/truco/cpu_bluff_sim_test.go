package truco

import (
	"math/rand"
	"testing"
)

// Simulação do exploit reportado: pedir truco na primeira vaza em toda mão.
// O "exploiter" (jogador 0) pede truco assim que pode na rodada 1, aceita
// qualquer aumento e joga cartas pela mesma heurística do CPU; o CPU
// (jogador 1) decide tudo por DecideCPUAction. Se fugir do primeiro pedido
// for a resposta padrão, o exploiter embolsa o ponto inicial em quase toda
// mão sem precisar de carta.
func simulateAlwaysAskFirstTrick(t *testing.T, variant Variant, numPlayers, matches int) (exploiterWins, cpuWins, asks, folds int) {
	t.Helper()
	for m := 0; m < matches; m++ {
		names := []string{"Exploiter", "CPU-1", "CPU-2", "CPU-3"}[:numPlayers]
		flags := []bool{false, true, true, true}[:numPlayers]
		g, err := NewGameWithSeedAndVariant(
			names, flags, variant,
			uint64(1000+m), uint64(77+m))
		if err != nil {
			t.Fatalf("NewGame: %v", err)
		}
		askedThisHand := false
		lastHandCount := -1
		for steps := 0; steps < 10000 && !g.MatchEnded(); steps++ {
			snap := g.Snapshot(0)
			if g.handCount != lastHandCount {
				lastHandCount = g.handCount
				askedThisHand = false
			}
			turn := snap.TurnPlayer

			if snap.CurrentHand.MaoDeOnzePending {
				team := snap.CurrentHand.MaoDeOnzeTeam
				pid := 0
				for i := 0; i < numPlayers; i++ {
					if g.TeamOfPlayer(i) == team {
						pid = i
						break
					}
				}
				act := DecideCPUAction(g, pid)
				if err := g.RespondMaoDeOnze(pid, act.Kind == "accept"); err != nil {
					t.Fatalf("RespondMaoDeOnze: %v", err)
				}
				continue
			}

			if snap.PendingRaiseFor != -1 {
				if turn == 0 {
					// Exploiter nunca corre de aumento: paga pra ver.
					if err := g.RespondTruco(0, true); err != nil {
						t.Fatalf("RespondTruco exploiter: %v", err)
					}
					continue
				}
				act := DecideCPUAction(g, turn)
				switch act.Kind {
				case "raise":
					if err := g.RaiseTruco(turn); err != nil {
						t.Fatalf("RaiseTruco: %v", err)
					}
				case "accept":
					if err := g.RespondTruco(turn, true); err != nil {
						t.Fatalf("RespondTruco accept: %v", err)
					}
				default:
					if askedThisHand && snap.CurrentHand.Round == 1 {
						folds++
					}
					if err := g.RespondTruco(turn, false); err != nil {
						t.Fatalf("RespondTruco refuse: %v", err)
					}
				}
				continue
			}

			if turn == 0 && !askedThisHand && snap.CurrentHand.Round == 1 && g.CanAskTrucoByPlayer(0) {
				askedThisHand = true
				asks++
				if err := g.AskTruco(0); err != nil {
					t.Fatalf("AskTruco: %v", err)
				}
				continue
			}

			act := DecideCPUAction(g, turn)
			switch act.Kind {
			case "ask_truco":
				if turn == 0 {
					// Exploiter só pede na primeira; fora isso joga carta.
					if err := g.PlayCard(turn, 0); err != nil {
						t.Fatalf("PlayCard exploiter: %v", err)
					}
				} else if err := g.AskTruco(turn); err != nil {
					t.Fatalf("AskTruco CPU: %v", err)
				}
			case "play_facedown":
				if err := g.PlayCardFaceDown(turn, act.CardIndex); err != nil {
					t.Fatalf("PlayCardFaceDown: %v", err)
				}
			case "play":
				if err := g.PlayCard(turn, act.CardIndex); err != nil {
					t.Fatalf("PlayCard: %v", err)
				}
			default:
				t.Fatalf("ação inesperada %q do jogador %d", act.Kind, turn)
			}
		}
		if !g.MatchEnded() {
			t.Fatalf("partida %d não terminou", m)
		}
		if g.Snapshot(0).WinnerTeam == g.TeamOfPlayer(0) {
			exploiterWins++
		} else {
			cpuWins++
		}
	}
	return
}

func TestCPUAlwaysAskFirstTrickSimulation(t *testing.T) {
	cpuRand = rand.New(rand.NewSource(42))
	for _, variant := range []Variant{VariantPaulista, VariantMineiro} {
		for _, numPlayers := range []int{2, 4} {
			ew, cw, asks, folds := simulateAlwaysAskFirstTrick(t, variant, numPlayers, 1000)
			foldRate := float64(folds) / float64(asks)
			winRate := float64(ew) / float64(ew+cw)
			t.Logf("%s %dx%d: exploiter %d x %d CPU em 1000 partidas (%.1f%%); pedidos na 1ª vaza=%d, CPU correu=%d (%.0f%%)",
				variant, numPlayers/2, numPlayers/2, ew, cw, 100*winRate, asks, folds, 100*foldRate)
			// Critério do bug: pedir truco sempre na primeira não pode ser
			// estratégia dominante nem render fuga na maioria das vezes. No 2x2 a
			// dupla com lixo puro corre mais (piso anti-blefe reduzido: contra
			// quem pede com carta, pagar custa o dobro) — o teto sobe um pouco,
			// a vitória do blefador continua limitada abaixo.
			maxFold := 0.40
			if numPlayers == 4 {
				maxFold = 0.45
			}
			if foldRate > maxFold {
				t.Errorf("%s %d jogadores: CPU correu de %.0f%% dos pedidos na 1ª vaza (máx 40%%)",
					variant, numPlayers, 100*foldRate)
			}
			if winRate > 0.55 {
				t.Errorf("%s %d jogadores: blefe sempre venceu %.1f%% das partidas (máx 55%%)",
					variant, numPlayers, 100*winRate)
			}
		}
	}
}
