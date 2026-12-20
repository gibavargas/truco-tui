package truco

// Red-team da IA e das regras: simula partidas inteiras com um assento
// "humano" controlado por uma política exploradora (estratégia óbvia) contra
// a CPU, conferindo em cada passo invariantes do motor (conservação de
// cartas, legalidade da vez, vencedor de cada vaza recalculado, desfecho da
// mão segundo a regra oficial de empates, contabilidade do placar).
//
// O harness é onisciente de propósito (AuthoritativeSnapshot): ele não joga,
// só audita. As políticas exploradoras enxergam apenas a própria mão.

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

type rtView struct {
	g       *Game
	pid     int
	team    int
	snap    Snapshot
	cards   []Card
	variant Variant
}

func (v rtView) power(c Card) int { return v.variant.CardPower(c, v.snap.CurrentHand.Manilha) }
func (v rtView) level() int       { return v.variant.StakeLevel(v.snap.CurrentHand.Stake) }

func (v rtView) sortedIdx() []int {
	idx := make([]int, len(v.cards))
	for i := range idx {
		idx[i] = i
	}
	for i := 0; i < len(idx); i++ {
		for j := i + 1; j < len(idx); j++ {
			if v.power(v.cards[idx[j]]) < v.power(v.cards[idx[i]]) {
				idx[i], idx[j] = idx[j], idx[i]
			}
		}
	}
	return idx
}

func (v rtView) tableBest() int {
	best := -1
	for _, pc := range v.snap.CurrentHand.RoundCards {
		if pc.FaceDown || pc.Card.Rank == "" {
			continue
		}
		if p := v.power(pc.Card); p > best {
			best = p
		}
	}
	return best
}

// rtSensibleCard: jogo de carta "sensato" de um humano médio — abre com a do
// meio, mata com a menor carta que ganha, descarta a mais fraca.
func rtSensibleCard(v rtView) int {
	sorted := v.sortedIdx()
	if len(v.snap.CurrentHand.RoundCards) == 0 {
		return sorted[len(sorted)/2]
	}
	best := v.tableBest()
	w, wp := -1, 1000
	for i, c := range v.cards {
		if p := v.power(c); p > best && p < wp {
			w, wp = i, p
		}
	}
	if w >= 0 {
		return w
	}
	return sorted[0]
}

// rtPolicy é a estratégia exploradora do assento "humano".
type rtPolicy struct {
	name string
	// ask decide pedir truco quando é a vez e é permitido.
	ask func(v rtView) bool
	// resp decide a resposta a um pedido: 0 = correr, 1 = aceitar, 2 = aumentar.
	resp func(v rtView) int
	// card escolhe (índice, virada).
	card func(v rtView) (int, bool)
	// mao11 decide a mão especial.
	mao11 func(v rtView) bool
}

func rtStrongMedium(v rtView) (int, int) {
	return countStrongCards(v.cards, v.variant, v.snap.CurrentHand.Manilha)
}

func rtQuality(v rtView) float64 {
	return evaluateHand(v.cards, v.variant, v.snap.CurrentHand.Manilha)
}

var rtAlwaysAccept = func(v rtView) int { return 1 }

func rtCardBy(mode string) func(v rtView) (int, bool) {
	return func(v rtView) (int, bool) {
		switch mode {
		case "strongest":
			s := v.sortedIdx()
			return s[len(s)-1], false
		case "weakest":
			return v.sortedIdx()[0], false
		case "facedown":
			if v.snap.CurrentHand.Round >= 2 && !v.snap.CurrentHand.IsMaoDeFerro {
				return v.sortedIdx()[0], true
			}
			return rtSensibleCard(v), false
		default:
			return rtSensibleCard(v), false
		}
	}
}

var rtMao11Default = func(v rtView) bool {
	s, _ := rtStrongMedium(v)
	return s >= 1 || rtQuality(v) >= 3.5
}

func rtPolicies() []rtPolicy {
	return []rtPolicy{
		// 1. Pedir truco sempre na primeira vaza (o exploit já reportado).
		{name: "ask_first_trick", card: rtCardBy("sensible"), mao11: rtMao11Default, resp: rtAlwaysAccept,
			ask: func(v rtView) bool { return v.snap.CurrentHand.Round == 1 }},
		// 2. Nunca pede, nunca corre (paga tudo).
		{name: "never_fold", card: rtCardBy("sensible"), mao11: rtMao11Default, resp: rtAlwaysAccept,
			ask: func(v rtView) bool { return false }},
		// 3. Nunca pede, corre de tudo.
		{name: "always_fold", card: rtCardBy("sensible"), mao11: rtMao11Default, resp: func(v rtView) int { return 0 },
			ask: func(v rtView) bool { return false }},
		// 4. Pede sempre que pode e aumenta toda resposta.
		{name: "always_raise", card: rtCardBy("sensible"), mao11: rtMao11Default,
			resp: func(v rtView) int {
				if v.snap.PendingRaiseTo < TargetPoints {
					return 2
				}
				return 1
			},
			ask: func(v rtView) bool { return true }},
		// 5-7. Políticas de carta fixas (sem truco).
		{name: "strongest_first", card: rtCardBy("strongest"), mao11: rtMao11Default, resp: rtAlwaysAccept,
			ask: func(v rtView) bool { return false }},
		{name: "weakest_first", card: rtCardBy("weakest"), mao11: rtMao11Default, resp: rtAlwaysAccept,
			ask: func(v rtView) bool { return false }},
		{name: "facedown_spam", card: rtCardBy("facedown"), mao11: rtMao11Default, resp: rtAlwaysAccept,
			ask: func(v rtView) bool { return false }},
		// 8. Pede truco depois de fazer a primeira vaza.
		{name: "ask_after_first_trick", card: rtCardBy("sensible"), mao11: rtMao11Default, resp: rtAlwaysAccept,
			ask: func(v rtView) bool {
				return len(v.snap.CurrentHand.TrickResults) > 0 && v.snap.CurrentHand.TrickResults[0] == v.team
			}},
		// 9. "Humano razoável": pede com mão forte, corre só de aposta alta com lixo.
		{name: "greedy_human", card: rtCardBy("sensible"),
			mao11: rtMao11Default,
			resp: func(v rtView) int {
				s, _ := rtStrongMedium(v)
				if v.level() >= 2 && s == 0 && rtQuality(v) < 2.0 {
					return 0
				}
				if s >= 2 && v.snap.PendingRaiseTo < TargetPoints {
					return 2
				}
				return 1
			},
			ask: func(v rtView) bool {
				s, _ := rtStrongMedium(v)
				return s >= 2 || rtQuality(v) >= 4.5
			}},
	}
}

// rtReferee aplica a regra oficial de empates (paulista e mineira) à sequência
// de vazas da mão e devolve (vencedor, vazas jogadas). -1 = ninguém pontua;
// -2 = mão em curso.
//
// Empate na 1ª → decide a 2ª. 1ª decidida + empate na 2ª → leva quem fez a 1ª
// (mão encerra na 2ª). 1 × 1 + empate na 3ª → quem fez a 1ª. Duas empatadas →
// decide a 3ª (empate na 3ª → ninguém). Vence quem fizer 2 vazas.
func rtReferee(results []int) (int, int) {
	if len(results) >= 2 {
		if results[0] != -1 && results[1] == results[0] {
			return results[0], 2
		}
		// 1ª empatada: a 2ª decide; 1ª decidida e 2ª empatada: leva quem fez a
		// 1ª (regra oficial paulista e mineira — a mão nem vai à 3ª vaza)
		if results[0] == -1 && results[1] != -1 {
			return results[1], 2
		}
		if results[0] != -1 && results[1] == -1 {
			return results[0], 2
		}
	}
	if len(results) < 3 {
		return -2, 0
	}
	r0, r1, r2 := results[0], results[1], results[2]
	switch {
	case r0 == -1 && r1 == -1:
		return r2, 3
	case r0 != -1 && r1 != -1:
		if r2 != -1 {
			return r2, 3
		}
		return r0, 3
	}
	return -2, 0
}

type rtReport struct {
	scenario    string
	matches     int
	exploitWins int
	hands       int
	anomalies   map[string]int
	samples     map[string]string
	// métricas de comportamento da CPU
	cpuFirstAsks      int // pedidos de truco da CPU na 1ª vaza
	cpuFirstAsksWeak  int // ... com mão fraca (blefe)
	expFirstAsks      int // pedidos do explorador na 1ª vaza
	cpuFacesRaise     int // vezes que a CPU respondeu a pedido do explorador
	cpuFoldsFirst     int // CPU correu desses pedidos
	cpuAcceptsFirst   int
	cpuFoldsAny       int
	stakes            map[int]int // valor da mão ao terminar por desistência
	endsByFold        int
	handsByPlay       int
	handRefMismatch   int
	avgHandsPerMatch  float64
	exploitPtsPerHand float64
	cpuPtsPerHand     float64
	cpuRaiseResp      int
	cpuAsksLater      int
	// leitura do exploit "pedir depois de fazer a 1ª vaza"
	expTrick1Wins        int
	expLaterAsks         int
	cpuTrick1Wins        int
	cpuFoldLater         int
	cpuAcceptLater       int
	acceptedLaterHandWon int // mão que a CPU pagou pedido tardio e ganhou
	awaitOutcome         string
	// 1ª vaza: quem abriu x quem fez
	t1ExpLeadExpWon, t1ExpLeadCPUWon, t1CPULeadExpWon, t1CPULeadCPUWon int
	exploiterSeats                                                     map[int]bool
	// calibração de handWinProb: CPU venceu a mão tendo feito/perdido/empatado a 1ª
	calMadeWon, calMadeTotal, calLostWon, calLostTotal, calTieWon, calTieTotal int
	// mão especial (10/11): quem decidiu jogar e se levou a mão
	mao11ExpN, mao11ExpAccept, mao11ExpWon                         int
	mao11CPUN, mao11CPUAccept, mao11CPUWon                         int
	mao11Await, mao11AwaitTeam                                     int // 0 = nada pendente; 1 = explorador jogou; 2 = CPU jogou
	calExpMadeWon, calExpMadeTotal, calExpLostWon, calExpLostTotal int
}

func (r *rtReport) anomaly(kind, detail string) {
	if r.anomalies == nil {
		r.anomalies = map[string]int{}
		r.samples = map[string]string{}
	}
	r.anomalies[kind]++
	if _, ok := r.samples[kind]; !ok && len(r.samples) < 60 {
		r.samples[kind] = detail
	}
}

func rtApplyCPU(g *Game, pid int, a CPUAction) error {
	switch a.Kind {
	case "ask_truco":
		return g.AskTruco(pid)
	case "raise":
		return g.RaiseTruco(pid)
	case "accept", "refuse":
		if pending, _ := g.IsMaoDeOnzePending(); pending {
			return g.RespondMaoDeOnze(pid, a.Kind == "accept")
		}
		return g.RespondTruco(pid, a.Kind == "accept")
	case "play":
		return g.PlayCard(pid, a.CardIndex)
	case "play_facedown":
		return g.PlayCardFaceDown(pid, a.CardIndex)
	}
	return fmt.Errorf("ação desconhecida %q", a.Kind)
}

// rtTricksFromAudit reconstrói os resultados das vazas da mão que acabou de
// terminar a partir da revelação auditável (cartas jogadas em ordem).
func rtTricksFromAudit(g *Game, n int) ([]int, bool) {
	if g.lastHandAudit == nil || g.lastHandAudit.Reveal == nil {
		return nil, false
	}
	variant := g.variant.Normalize()
	played := g.lastHandAudit.Reveal.PlayedCards
	if len(played)%n != 0 || len(played) == 0 {
		return nil, false
	}
	players := g.players
	var out []int
	for t := 0; t+n <= len(played); t += n {
		trick := played[t : t+n]
		best := 0
		teams := map[int]bool{}
		for _, pc := range trick {
			p := 0
			if !pc.FaceDown && pc.Card != (Card{}) {
				p = variant.CardPower(pc.Card, g.lastHandAudit.Reveal.Manilha)
			}
			if p > best {
				best = p
				teams = map[int]bool{}
			}
			if p == best {
				team := -1
				for _, pl := range players {
					if pl.ID == pc.PlayerID {
						team = pl.Team
					}
				}
				teams[team] = true
			}
		}
		if len(teams) == 1 {
			for team := range teams {
				out = append(out, team)
			}
		} else {
			out = append(out, -1)
		}
	}
	return out, true
}

// playLogForHand devolve cópia do registro de cartas jogadas na mão atual.
func (g *Game) playLogForHand() []PlayedCard {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]PlayedCard(nil), g.handPlayLog...)
}

// rtCheckState confere invariantes de um estado onisciente dentro de uma mão.
func rtCheckState(g *Game, snap Snapshot, rep *rtReport, m, step int, prevPiles int) int {
	n := snap.NumPlayers
	variant := snap.Variant.Normalize()
	seen := map[Card]bool{}
	total := 0
	if !variant.IsMineiro() && snap.CurrentHand.Vira != (Card{}) {
		seen[snap.CurrentHand.Vira] = true
	}
	for _, p := range snap.Players {
		for _, c := range p.Hand {
			if c == (Card{}) {
				rep.anomaly("carta_vazia_na_mao", fmt.Sprintf("m%d passo%d jogador%d", m, step, p.ID))
				continue
			}
			if seen[c] {
				rep.anomaly("carta_duplicada", fmt.Sprintf("m%d passo%d %s na mão de %d", m, step, c, p.ID))
			}
			seen[c] = true
			total++
		}
	}
	for _, pc := range g.playLogForHand() {
		if pc.Card != (Card{}) {
			if seen[pc.Card] {
				rep.anomaly("carta_duplicada", fmt.Sprintf("m%d passo%d %s já jogada na mão (%d)", m, step, pc.Card, pc.PlayerID))
			}
			seen[pc.Card] = true
			total++
		}
	}
	if total != 3*n {
		rep.anomaly("conservacao_cartas", fmt.Sprintf("m%d passo%d total=%d esperado=%d (rodada %d, vazas %v)", m, step, total, 3*n, snap.CurrentHand.Round, snap.CurrentHand.TrickResults))
	}
	if len(snap.TrickPiles) < prevPiles {
		return len(snap.TrickPiles)
	}
	for pi := prevPiles; pi < len(snap.TrickPiles); pi++ {
		pile := snap.TrickPiles[pi]
		best := -1
		teamsAtBest := map[int]bool{}
		for _, pc := range pile.Cards {
			p := 0
			if !pc.FaceDown {
				p = variant.CardPower(pc.Card, snap.CurrentHand.Manilha)
			}
			if p > best {
				best = p
				teamsAtBest = map[int]bool{}
			}
			if p == best {
				teamsAtBest[teamForPlayer(snap.Players, pc.PlayerID)] = true
			}
		}
		if len(teamsAtBest) != 1 {
			rep.anomaly("vaza_empatada_no_monte", fmt.Sprintf("m%d vaza%d timesNoTopo=%v", m, pile.Round, teamsAtBest))
		}
		winnerPower := 0
		for _, pc := range pile.Cards {
			if pc.PlayerID == pile.Winner && !pc.FaceDown {
				winnerPower = variant.CardPower(pc.Card, snap.CurrentHand.Manilha)
			}
		}
		if winnerPower != best || len(pile.Cards) != n || pile.Round != pi+1 {
			rep.anomaly("vencedor_vaza_errado", fmt.Sprintf("m%d vaza%d winner=%d poder=%d topo=%d cartas=%d", m, pile.Round, pile.Winner, winnerPower, best, len(pile.Cards)))
		}
		start := pile.Cards[0].PlayerID
		for k, pc := range pile.Cards {
			if pc.PlayerID != (start+k)%n {
				rep.anomaly("ordem_da_vaza", fmt.Sprintf("m%d vaza%d posição%d jogador%d", m, pile.Round, k, pc.PlayerID))
			}
		}
		if pi > 0 {
			prev := snap.TrickPiles[pi-1]
			if prev.Team != -1 && start != prev.Winner {
				rep.anomaly("quem_abre_vaza", fmt.Sprintf("m%d vaza%d abriu=%d vencedor_anterior=%d", m, pile.Round, start, prev.Winner))
			}
		}
		if pile.Round == 1 {
			leaderIsExp := rep.exploiterSeats[start]
			winnerIsExp := rep.exploiterSeats[pile.Winner]
			switch {
			case leaderIsExp && winnerIsExp:
				rep.t1ExpLeadExpWon++
			case leaderIsExp:
				rep.t1ExpLeadCPUWon++
			case winnerIsExp:
				rep.t1CPULeadExpWon++
			default:
				rep.t1CPULeadCPUWon++
			}
		}
	}
	return len(snap.TrickPiles)
}

func rtRunScenario(t *testing.T, variant Variant, numPlayers, matches int, pol rtPolicy, exploiterSeats map[int]bool, seed int64) rtReport {
	t.Helper()
	scenario := fmt.Sprintf("%s/%dp/%s", variant, numPlayers, pol.name)
	rep := rtReport{scenario: scenario, matches: matches, stakes: map[int]int{}, exploiterSeats: exploiterSeats}
	cpuRand = rand.New(rand.NewSource(seed))
	handsTotal := 0
	for m := 0; m < matches; m++ {
		names := make([]string, numPlayers)
		flags := make([]bool, numPlayers)
		for i := 0; i < numPlayers; i++ {
			names[i] = fmt.Sprintf("P%d", i)
			flags[i] = !exploiterSeats[i]
		}
		// primeiro entregador alternando entre as partidas (numa mesa real o
		// corte sorteia; com semente ele seria sempre o assento 0)
		g, err := newSeededGameAtDealer(names, flags, variant, uint64(9000+m), uint64(31+m), m%numPlayers)
		if err != nil {
			t.Fatalf("NewGame: %v", err)
		}
		prevPiles := 0
		prevPoints := map[int]int{0: 0, 1: 0}
		steps := 0
		for ; steps < 30000 && !g.MatchEnded(); steps++ {
			snap := g.AuthoritativeSnapshot()
			handAtStart := g.handCount
			beganPending := snap.PendingRaiseFor != -1 || snap.CurrentHand.MaoDeOnzePending
			turn := snap.TurnPlayer

			if snap.CurrentHand.MaoDeOnzePending {
				if exploiterSeats[turn] {
					v := rtView{g, turn, snap.CurrentHand.MaoDeOnzeTeam, g.Snapshot(turn), g.HandCards(turn), variant}
					play := pol.mao11(v)
					rep.mao11ExpN++
					if play {
						rep.mao11ExpAccept++
						rep.mao11Await, rep.mao11AwaitTeam = 1, snap.CurrentHand.MaoDeOnzeTeam
					}
					if err := g.RespondMaoDeOnze(turn, play); err != nil {
						rep.anomaly("mao11_resposta_invalidada", fmt.Sprintf("m%d %v", m, err))
					}
				} else {
					act := DecideCPUAction(g, turn)
					rep.mao11CPUN++
					if act.Kind == "accept" {
						rep.mao11CPUAccept++
						rep.mao11Await, rep.mao11AwaitTeam = 2, snap.CurrentHand.MaoDeOnzeTeam
					}
					if err := g.RespondMaoDeOnze(turn, act.Kind == "accept"); err != nil {
						rep.anomaly("cpu_mao11_invalida", fmt.Sprintf("m%d %v", m, err))
					}
				}
			} else if snap.PendingRaiseFor != -1 {
				if exploiterSeats[turn] {
					v := rtView{g, turn, snap.CurrentHand.PendingRaiseFor, g.Snapshot(turn), g.HandCards(turn), variant}
					var err error
					switch pol.resp(v) {
					case 2:
						if err = g.RaiseTruco(turn); err != nil {
							if err2 := g.RespondTruco(turn, true); err2 != nil {
								rep.anomaly("explorer_raise_invalidado", fmt.Sprintf("m%d %v / %v", m, err, err2))
							} else {
								err = nil
							}
						}
					case 1:
						err = g.RespondTruco(turn, true)
					default:
						err = g.RespondTruco(turn, false)
					}
					if err != nil {
						rep.anomaly("explorer_resposta_invalidada", fmt.Sprintf("m%d %v", m, err))
					}
				} else {
					act := DecideCPUAction(g, turn)
					fromExploiter := exploiterSeats[snap.CurrentHand.RaiseRequester]
					if fromExploiter {
						rep.cpuFacesRaise++
						switch act.Kind {
						case "accept":
							rep.cpuAcceptsFirst++
						case "refuse":
							rep.cpuFoldsFirst++
						case "raise":
							rep.cpuRaiseResp++
						}
						if snap.CurrentHand.Round >= 2 && snap.CurrentHand.TrickResults[0] == 1-snap.CurrentHand.PendingRaiseFor {
							rep.expLaterAsks++
							if act.Kind == "refuse" {
								rep.cpuFoldLater++
							} else {
								rep.cpuAcceptLater++
								rep.awaitOutcome = "cpu_paid_late"
							}
						}
					}
					if act.Kind == "refuse" {
						rep.cpuFoldsAny++
					}
					if err := rtApplyCPU(g, turn, act); err != nil {
						rep.anomaly("cpu_resposta_invalidada", fmt.Sprintf("m%d %v", m, err))
					}
				}
			} else if exploiterSeats[turn] {
				v := rtView{g, turn, g.TeamOfPlayer(turn), g.Snapshot(turn), g.HandCards(turn), variant}
				if len(snap.CurrentHand.TrickResults) > 0 && snap.CurrentHand.TrickResults[0] == v.team && len(snap.CurrentHand.RoundCards) == 0 {
					rep.expTrick1Wins++
				}
				if g.CanAskTrucoByPlayer(turn) && pol.ask(v) {
					if snap.CurrentHand.Round == 1 {
						rep.expFirstAsks++
					}
					if err := g.AskTruco(turn); err != nil {
						rep.anomaly("explorer_ask_invalidado", fmt.Sprintf("m%d %v", m, err))
					}
					continue
				}
				idx, fd := pol.card(v)
				var err error
				if fd {
					err = g.PlayCardFaceDown(turn, idx)
				} else {
					err = g.PlayCard(turn, idx)
				}
				if err != nil {
					rep.anomaly("explorer_play_invalidado", fmt.Sprintf("m%d %v", m, err))
				}
			} else {
				if len(snap.CurrentHand.TrickResults) > 0 && snap.CurrentHand.TrickResults[0] == g.TeamOfPlayer(turn) && len(snap.CurrentHand.RoundCards) == 0 && snap.CurrentHand.Stake == variant.InitialStake() {
					rep.cpuTrick1Wins++
				}
				act := DecideCPUAction(g, turn)
				if act.Kind == "ask_truco" {
					if snap.CurrentHand.Round == 1 {
						cards := g.HandCards(turn)
						s, _ := countStrongCards(cards, variant, snap.CurrentHand.Manilha)
						rep.cpuFirstAsks++
						if s == 0 && evaluateHand(cards, variant, snap.CurrentHand.Manilha) < 2.5 {
							rep.cpuFirstAsksWeak++
						}
					} else {
						rep.cpuAsksLater++
					}
				}
				if err := rtApplyCPU(g, turn, act); err != nil {
					rep.anomaly("cpu_acao_invalidada", fmt.Sprintf("m%d kind=%s card=%d: %v", m, act.Kind, act.CardIndex, err))
					_ = g.PlayCard(turn, 0)
				}
			}

			snap2 := g.AuthoritativeSnapshot()
			if g.handCount == handAtStart && !snap2.MatchFinished {
				prevPiles = rtCheckState(g, snap2, &rep, m, steps, prevPiles)
			} else {
				// a mão fechou neste passo
				if rep.mao11Await != 0 {
					if snap2.MatchPoints[rep.mao11AwaitTeam] > prevPoints[rep.mao11AwaitTeam] {
						if rep.mao11Await == 1 {
							rep.mao11ExpWon++
						} else {
							rep.mao11CPUWon++
						}
					}
					rep.mao11Await = 0
				}
				if beganPending {
					rep.endsByFold++
					rep.stakes[snap.CurrentHand.Stake]++
				} else {
					rep.handsByPlay++
					if tricks, ok := rtTricksFromAudit(g, numPlayers); ok {
						w, _ := rtReferee(tricks)
						scored := -1
						if snap2.MatchPoints[0] > prevPoints[0] {
							scored = 0
						} else if snap2.MatchPoints[1] > prevPoints[1] {
							scored = 1
						}
						if w == -2 {
							rep.anomaly("mão_sem_desfecho_pelo_juiz", fmt.Sprintf("m%d vazas=%v creditado=%d", m, tricks, scored))
						} else if scored != w {
							rep.handRefMismatch++
							rep.anomaly("desfecho_mao_vs_regra", fmt.Sprintf("m%d vazas=%v regra_oficial=%d motor_creditou=%d", m, tricks, w, scored))
						}
						// calibração: chance real de vencer a mão conforme quem fez a 1ª vaza
						if len(exploiterSeats) > 0 {
							made := tricks[0] == 1 // time da CPU fez a 1ª
							expWon := scored == 0
							switch {
							case made && scored == 1:
								rep.calMadeWon++
								rep.calMadeTotal++
							case made:
								rep.calMadeTotal++
							case tricks[0] == 0 && scored == 1:
								rep.calLostWon++
								rep.calLostTotal++
							case tricks[0] == 0:
								rep.calLostTotal++
							case tricks[0] == -1 && scored == 1:
								rep.calTieWon++
								rep.calTieTotal++
							case tricks[0] == -1:
								rep.calTieTotal++
							}
							// espelho do ponto de vista do explorador (simetria do jogo de cartas)
							switch {
							case tricks[0] == 0 && expWon:
								rep.calExpMadeWon++
								rep.calExpMadeTotal++
							case tricks[0] == 0:
								rep.calExpMadeTotal++
							case tricks[0] == 1 && expWon:
								rep.calExpLostWon++
								rep.calExpLostTotal++
							case tricks[0] == 1:
								rep.calExpLostTotal++
							}
						}
					} else {
						rep.anomaly("auditoria_ausente", fmt.Sprintf("m%d", m))
					}
				}
				rep.hands++
				rep.exploitPtsPerHand += float64(snap2.MatchPoints[0] - prevPoints[0])
				rep.cpuPtsPerHand += float64(snap2.MatchPoints[1] - prevPoints[1])
				if rep.awaitOutcome == "cpu_paid_late" && snap2.MatchPoints[1] > prevPoints[1] {
					rep.acceptedLaterHandWon++
				}
				if rep.awaitOutcome == "cpu_paid_late" && rtLateOutcomeHook != nil {
					// sonda de calibração: desfecho de cada mão em que a CPU
					// pagou um pedido tardio do explorador
					rtLateOutcomeHook(snap2.MatchPoints[1] > prevPoints[1])
				}
				rep.awaitOutcome = ""
				prevPoints = map[int]int{0: snap2.MatchPoints[0], 1: snap2.MatchPoints[1]}
				prevPiles = 0
				if snap2.MatchFinished {
					break
				}
			}
		}
		if steps >= 30000 {
			rep.anomaly("partida_nao_terminou", fmt.Sprintf("m%d", m))
		}
		snap := g.AuthoritativeSnapshot()
		if snap.WinnerTeam == 0 {
			rep.exploitWins++
		}
		handsTotal += g.handCount
	}
	rep.avgHandsPerMatch = float64(handsTotal) / float64(matches)
	if rep.hands > 0 {
		rep.exploitPtsPerHand /= float64(rep.hands)
		rep.cpuPtsPerHand /= float64(rep.hands)
	}
	return rep
}

func rtSummary(rep rtReport) (rate, cpuFolds, weakBluff float64) {
	rate = float64(rep.exploitWins) / float64(rep.matches)
	if rep.cpuFoldsFirst+rep.cpuAcceptsFirst+rep.cpuRaiseResp > 0 {
		cpuFolds = float64(rep.cpuFoldsFirst) / float64(rep.cpuFoldsFirst+rep.cpuAcceptsFirst+rep.cpuRaiseResp)
	}
	if rep.cpuFirstAsks > 0 {
		weakBluff = float64(rep.cpuFirstAsksWeak) / float64(rep.cpuFirstAsks)
	}
	return
}

func rtLogReport(t *testing.T, rep rtReport) {
	t.Helper()
	rate, cpuFolds, weakBluff := rtSummary(rep)
	anoms := []string{}
	for k, v := range rep.anomalies {
		anoms = append(anoms, fmt.Sprintf("%s=%d", k, v))
	}
	rtSort(anoms)
	t.Logf("%-34s expl vence %5.1f%% | mãos/partida %.1f | pts/mão expl %.2f x CPU %.2f | 1ª vaza: expl pediu %d, CPU correu %.0f%% | CPU pediu %d (blefe %.0f%%), pediu depois %d | depois da 1ª: expl pediu %d/%d, CPU correu %.0f%%, CPU pagou e ganhou %d/%d; CPU fez a 1ª %d e pediu %d | 1ª vaza: expl abre→expl faz %d/%d, CPU abre→CPU faz %d/%d | CPU vence a mão: fez a 1ª %.0f%%, perdeu a 1ª %.0f%%, 1ª empatada %.0f%% | expl vence: fez a 1ª %.0f%%, perdeu a 1ª %.0f%% | desistência %d/%d | mão especial: expl jogou %d/%d e ganhou %d; CPU jogou %d/%d e ganhou %d | %s",
		rep.scenario, 100*rate, rep.avgHandsPerMatch, rep.exploitPtsPerHand, rep.cpuPtsPerHand,
		rep.expFirstAsks, 100*cpuFolds, rep.cpuFirstAsks, 100*weakBluff, rep.cpuAsksLater,
		rep.expLaterAsks, rep.expTrick1Wins, pct(rep.cpuFoldLater, rep.expLaterAsks), rep.acceptedLaterHandWon, rep.cpuAcceptLater, rep.cpuTrick1Wins, rep.cpuAsksLater,
		rep.t1ExpLeadExpWon, rep.t1ExpLeadExpWon+rep.t1ExpLeadCPUWon, rep.t1CPULeadCPUWon, rep.t1CPULeadExpWon+rep.t1CPULeadCPUWon,
		pct(rep.calMadeWon, rep.calMadeTotal), pct(rep.calLostWon, rep.calLostTotal), pct(rep.calTieWon, rep.calTieTotal),
		pct(rep.calExpMadeWon, rep.calExpMadeTotal), pct(rep.calExpLostWon, rep.calExpLostTotal),
		rep.endsByFold, rep.hands,
		rep.mao11ExpAccept, rep.mao11ExpN, rep.mao11ExpWon, rep.mao11CPUAccept, rep.mao11CPUN, rep.mao11CPUWon,
		strings.Join(anoms, " "))
}

func pct(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}

func rtSort(s []string) {
	for i := 0; i < len(s); i++ {
		for j := i + 1; j < len(s); j++ {
			if s[j] < s[i] {
				s[i], s[j] = s[j], s[i]
			}
		}
	}
}

func rtTotalAnomalies(rep rtReport) int {
	n := 0
	for _, v := range rep.anomalies {
		n += v
	}
	return n
}
