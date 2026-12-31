package truco

import (
	"fmt"
	"math/rand"
	"testing"
)

// Regressões do red-team de 19–20/12/2026 (IA do truco): regra oficial de
// empates, auditoria completa, leitura de fala/pedido e sorteio do primeiro
// entregador. Cada caso veio de uma partida simulada exploradora.

func newLockedGame(t *testing.T, names []string, cpu []bool) *Game {
	t.Helper()
	g, err := NewGame(names, cpu)
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	return g
}

// Regra oficial de empates (paulista e mineira): 1ª empatada → a 2ª decide;
// 1ª decidida e 2ª empatada → leva quem fez a 1ª e a mão encerra ali (não há
// 3ª vaza); 1ª e 2ª empatadas → a 3ª decide; 1 × 1 e 3ª empatada → quem fez a
// 1ª; três empatadas → ninguém pontua. O motor já era assim: a versão que
// "corrigia" esse ponto no PR #356 estava errada e a revisão pegou.
func TestHandEndTieRulesOfficial(t *testing.T) {
	cases := []struct {
		name     string
		results  []int
		wins     [2]int
		finished bool
		winner   int
	}{
		{"1ª decidida + 2ª empatada → leva quem fez a 1ª, sem 3ª vaza", []int{0, -1}, [2]int{1, 0}, true, 0},
		{"1ª deles + 2ª empatada", []int{1, -1}, [2]int{0, 1}, true, 1},
		{"1ª empatada, 2ª decide", []int{-1, 1}, [2]int{0, 1}, true, 1},
		{"1ª empatada + 2ª empatada → vai à 3ª", []int{-1, -1}, [2]int{0, 0}, false, -1},
		{"1ª e 2ª empatadas, 3ª nossa", []int{-1, -1, 0}, [2]int{1, 0}, true, 0},
		{"1ª e 2ª empatadas, 3ª deles", []int{-1, -1, 1}, [2]int{0, 1}, true, 1},
		{"1 × 1 e 3ª empatada → quem fez a 1ª (nós)", []int{0, 1, -1}, [2]int{1, 1}, true, 0},
		{"1 × 1 e 3ª empatada → quem fez a 1ª (eles)", []int{1, 0, -1}, [2]int{1, 1}, true, 1},
		{"três empatadas → ninguém pontua", []int{-1, -1, -1}, [2]int{0, 0}, true, -1},
	}
	for _, c := range cases {
		g := newLockedGame(t, []string{"P0", "P1"}, []bool{true, true})
		g.mu.Lock()
		g.hand.TrickResults = c.results
		g.hand.TrickWins = map[int]int{0: c.wins[0], 1: c.wins[1]}
		g.hand.Finished = false
		g.hand.WinnerTeam = -1
		g.checkHandEndLocked()
		finished, winner := g.hand.Finished, g.hand.WinnerTeam
		g.mu.Unlock()
		if finished != c.finished || (c.finished && winner != c.winner) {
			t.Errorf("%s: esperado finished=%v winner=%d, obtido finished=%v winner=%d", c.name, c.finished, c.winner, finished, winner)
		}
	}
}

// A revelação auditável precisa trazer TODAS as cartas jogadas na mão, em
// ordem — inclusive as de vazas empatadas, que não entram nos montes.
func TestHandAuditRevealIncludesTiedTrickCards(t *testing.T) {
	g := newLockedGame(t, []string{"P0", "P1"}, []bool{false, false})
	g.mu.Lock()
	g.hand.Manilha = R3
	g.hand.Vira = Card{Rank: R2, Suit: Spades}
	g.hand.Round = 1
	g.hand.Turn = 0
	g.hand.RoundStart = 0
	g.players[0].Hand = []Card{{Rank: R5, Suit: Hearts}, {Rank: R4, Suit: Spades}, {Rank: RK, Suit: Clubs}}
	g.players[1].Hand = []Card{{Rank: R4, Suit: Hearts}, {Rank: RK, Suit: Diamonds}, {Rank: RK, Suit: Spades}}
	g.mu.Unlock()
	play := func(pid int, c Card) {
		t.Helper()
		g.mu.Lock()
		idx := -1
		for i, hc := range g.players[pid].Hand {
			if hc == c {
				idx = i
			}
		}
		g.mu.Unlock()
		if idx < 0 {
			t.Fatalf("p%d sem %s", pid, c)
		}
		if err := g.PlayCard(pid, idx); err != nil {
			t.Fatalf("PlayCard p%d %s: %v", pid, c, err)
		}
	}
	play(0, Card{Rank: R5, Suit: Hearts}) // p0 abre com 5♥, p1 descarta 4♥
	play(1, Card{Rank: R4, Suit: Hearts})
	play(0, Card{Rank: R4, Suit: Spades}) // p0 abre a 2ª com 4♠, p1 mata com K♦
	play(1, Card{Rank: RK, Suit: Diamonds})
	play(1, Card{Rank: RK, Suit: Spades}) // 3ª: p1 abre K♠, p0 empata com K♣
	play(0, Card{Rank: RK, Suit: Clubs})  // 1 × 1 com a 3ª empatada → p0 (fez a 1ª)
	if g.lastHandAudit == nil || g.lastHandAudit.Reveal == nil {
		t.Fatal("auditoria da mão ausente")
	}
	played := g.lastHandAudit.Reveal.PlayedCards
	if len(played) != 6 {
		t.Fatalf("revelação com %d cartas, esperado 6 (vaza empatada incluída)", len(played))
	}
	if played[2].Card != (Card{Rank: R4, Suit: Spades}) || played[4].Card != (Card{Rank: RK, Suit: Spades}) || played[5].Card != (Card{Rank: RK, Suit: Clubs}) {
		t.Errorf("ordem das cartas na revelação incorreta: %v", played)
	}
	if s := g.AuthoritativeSnapshot(); s.MatchPoints[0] != 1 || s.MatchPoints[1] != 0 {
		t.Errorf("1 × 1 com a 3ª empatada deveria dar 1 ponto a quem fez a 1ª (p0), placar %v", s.MatchPoints)
	}
}

// Quem entrega primeiro é sorteado (o corte do baralho): entregador fixo no
// assento 0 dava vantagem sistemática a um time em partidas curtas.
func TestFirstDealerIsDrawnInRealGames(t *testing.T) {
	seen := map[int]bool{}
	for i := 0; i < 60; i++ {
		g := newLockedGame(t, []string{"P0", "P1"}, []bool{false, true})
		g.mu.Lock()
		seen[g.hand.Dealer] = true
		g.mu.Unlock()
	}
	if len(seen) < 2 {
		t.Errorf("primeiro entregador sempre o mesmo em 60 partidas reais: %v", seen)
	}
}

// A fala no chat conta: quem afirma manilha sem tê-la perde credibilidade; quem
// fala a verdade ganha. A credibilidade alimenta o peso do sinal do parceiro.
func TestTableTalkBuildsOrBurnsCredibility(t *testing.T) {
	g := newLockedGame(t, []string{"Human", "CPU"}, []bool{false, true})
	g.mu.Lock()
	g.handReveal.InitialHands = [][]Card{
		{{Rank: R5, Suit: Hearts}, {Rank: R6, Suit: Clubs}, {Rank: R7, Suit: Spades}}, // fraca, sem manilha
		{{Rank: R4, Suit: Clubs}, {Rank: R3, Suit: Hearts}, {Rank: R2, Suit: Spades}}, // zap + 3 + 2
	}
	g.handReveal.Manilha = R4
	g.mu.Unlock()
	if !g.ObserveTableTalk(0, "tenho zap, pode pedir") {
		t.Fatal("fala de força deveria ser registrada")
	}
	if !g.ObserveTableTalk(1, "tenho manilha") {
		t.Fatal("fala de força da CPU deveria ser registrada")
	}
	g.mu.Lock()
	// durante a mão, a fala de força do adversário vira leitura para a CPU
	score := g.talkScoreLocked(0)
	g.verifyTalkAndAsksLocked()
	liar, honest := g.credibilityLocked(0), g.credibilityLocked(1)
	g.mu.Unlock()
	if score <= 0 {
		t.Errorf("fala de força deveria elevar a leitura do time 0, ficou %.2f", score)
	}
	if liar >= 0.5 {
		t.Errorf("quem mentiu sobre manilha deveria perder credibilidade, ficou %.2f", liar)
	}
	if honest <= 0.5 {
		t.Errorf("quem falou a verdade deveria ganhar credibilidade, ficou %.2f", honest)
	}
}

// Pedido de truco na 1ª vaza com mão fraca é conferido na revelação: conta
// como blefe na leitura do time e marca o image do blefador quando perde a mão.
func TestBluffAskIsReadAtReveal(t *testing.T) {
	g := newLockedGame(t, []string{"P0", "CPU"}, []bool{false, true})
	_ = g.cpuMindFor(1)
	g.mu.Lock()
	g.handReveal.InitialHands = [][]Card{
		{{Rank: R4, Suit: Spades}, {Rank: R3, Suit: Hearts}, {Rank: R2, Suit: Spades}},
		{{Rank: R5, Suit: Diamonds}, {Rank: R6, Suit: Spades}, {Rank: R7, Suit: Hearts}}, // sem manilha, fraca
	}
	g.handReveal.Manilha = R4
	g.asksThisHand = map[int]askRecord{1: {Round: 1, Level: 0}}
	g.hand.WinnerTeam = 0 // a CPU perdeu a mão com o blefe
	g.verifyTalkAndAsksLocked()
	read := *g.readLocked(1)
	caught := g.minds[1].bluffCaught
	g.mu.Unlock()
	if read.firstAsks != 1 || read.firstAskBluffs != 1 {
		t.Errorf("leitura do time 1 deveria ter 1 pedido na 1ª vaza e 1 blefe, got %+v", read)
	}
	if caught != 1 {
		t.Errorf("blefe pego deveria marcar o image do blefador, bluffCaught=%d", caught)
	}
	if g.reads[1].bluffRate() < 0.5 {
		t.Errorf("taxa de blefe lida deveria ser alta após 1/1, ficou %.2f", g.reads[1].bluffRate())
	}
}

// A leitura exata do 1x1: depois de perder a 1ª vaza para um adversário que
// gastou a manilha, K+Q voltam na maioria das mãos possíveis; com duas cartas
// mortas, quase nunca.
func TestComeBackProb1v1DistinguishesHands(t *testing.T) {
	mk := func(hand []Card) *decisionContext {
		g := newLockedGame(t, []string{"P0", "P1"}, []bool{false, true})
		g.mu.Lock()
		g.hand.Manilha = R3
		g.hand.Vira = Card{Rank: R2, Suit: Clubs}
		g.hand.Round = 2
		g.hand.Turn = 1
		g.hand.TrickResults = []int{0}
		g.players[1].Hand = append([]Card(nil), hand...)
		g.handPlayLog = []PlayedCard{{PlayerID: 1, Card: Card{Rank: RJ, Suit: Clubs}}, {PlayerID: 0, Card: Card{Rank: R3, Suit: Clubs}}}
		g.mu.Unlock()
		snap := g.Snapshot(1)
		cards := g.HandCards(1)
		ctx := buildTrickContext(snap, g, 1, 1)
		dc := g.decisionContextFor(1, snap, cards, ctx, 0, 1, 2)
		return &dc
	}
	strong := mk([]Card{{Rank: RK, Suit: Clubs}, {Rank: RQ, Suit: Spades}})
	weak := mk([]Card{{Rank: R4, Suit: Hearts}, {Rank: R5, Suit: Hearts}})
	ps, pw := strong.comeBackProb1v1(), weak.comeBackProb1v1()
	if ps < 0.6 || pw > 0.3 {
		t.Errorf("K+Q deveria voltar >= 60%% (ficou %.2f) e 4+5 <= 30%% (ficou %.2f)", ps, pw)
	}
	if h := strong.handWinProb(); h < 0.6 {
		t.Errorf("handWinProb deveria usar o cálculo exato no 1x1, ficou %.2f", h)
	}
}

// No 2x2, lixo puro (sem manilha, 3 ou 2, e parceiro calado) não paga "pra
// ver" um pedido da 1ª vaza: ali quem pede é quase sempre aposta de valor e
// a dupla perde ~94% — o piso anti-blefe vale só para o 1x1 (onde o blefe
// mora) e, no 2x2, para a dupla com alguma carta.
func TestJunkHandDoesNotPayToSeeIn2v2(t *testing.T) {
	junk := []Card{{Rank: R4, Suit: Spades}, {Rank: R5, Suit: Hearts}, {Rank: R6, Suit: Clubs}}
	acceptRate := func(numPlayers int) float64 {
		names := make([]string, numPlayers)
		flags := make([]bool, numPlayers)
		for i := range names {
			names[i] = fmt.Sprintf("P%d", i)
			flags[i] = true
		}
		g, err := newSeededGameAtDealer(names, flags, VariantPaulista, 3, 5, 0)
		if err != nil {
			t.Fatal(err)
		}
		const seat = 1
		g.mu.Lock()
		g.hand.Manilha = R3
		g.hand.Vira = Card{Rank: R2, Suit: Spades}
		g.hand.Round = 1
		g.hand.Stake = 1
		g.hand.TrickResults = nil
		g.hand.Turn = seat
		g.players[seat].Hand = append([]Card(nil), junk...)
		for i := range g.players {
			if i != seat {
				g.players[i].Hand = []Card{{Rank: R7, Suit: Hearts}, {Rank: RQ, Suit: Clubs}, {Rank: RK, Suit: Diamonds}}
			}
		}
		g.handPlayLog = nil
		g.mu.Unlock()
		team := g.players[seat].Team
		snap := g.Snapshot(seat)
		cards := g.HandCards(seat)
		strong, medium := countStrongCards(cards, VariantPaulista, R3)
		q := evaluateHand(cards, VariantPaulista, R3)
		accepts := 0
		const tries = 2000
		prev := cpuRand
		cpuRand = rand.New(rand.NewSource(42))
		defer func() { cpuRand = prev }()
		for i := 0; i < tries; i++ {
			g.mu.Lock()
			g.minds = nil
			g.mu.Unlock()
			ctx := buildTrickContext(snap, g, seat, team)
			dc := g.decisionContextFor(seat, snap, cards, ctx, strong, medium, q)
			if respondToRaise(dc).Kind == "accept" {
				accepts++
			}
		}
		return float64(accepts) / tries
	}
	r4, r2 := acceptRate(4), acceptRate(2)
	t.Logf("lixo puro paga o pedido da 1ª vaza: 2x2 %.0f%%, 1x1 %.0f%%", 100*r4, 100*r2)
	if r := r4; r > 0.25 {
		t.Errorf("2x2: lixo puro pagou pedido da 1ª vaza em %.0f%% das vezes (esperado ≤ 25%%)", 100*r)
	}
	if r := r2; r < 0.40 {
		t.Errorf("1x1: lixo deve continuar pagando de vez em quando o pedido da 1ª vaza (piso anti-blefe), pagou %.0f%%", 100*r)
	}
}

// Regressões dos casos de borda da regra oficial de empates na IA (Go e C++):
//  1. 3ª vaza em 1 × 1 tendo feito a 1ª: empatar fecha a mão a nosso favor —
//     a única carta que empata tem que ser jogada ABERTA (nunca virada).
//  2. 2ª vaza após 1ª empatada, mesmo atrás no placar: empatar mantém a mão viva
//     (3ª decide) em vez de entregar a mão na hora — joga a carta que empata ABERTA.
//  3. 2ª vaza após perder a 1ª: empatar entrega a mão do mesmo jeito — descarta
//     VIRADA quando não pode vencer, mesmo se a carta mais fraca empataria a mesa.
//  4. 3ª vaza após duas empatadas: empatar cancela a mão (0 pts) em vez de dar
//     os pontos ao adversário — joga a única carta que empata ABERTA.
func TestCPUTieRuleEdgeCases(t *testing.T) {
	engines := map[string]func(*Game, int) CPUAction{
		"go": DecideCPUAction,
	}

	t.Run("R3_1x1_won_R1_ties_face_up_to_win", func(t *testing.T) {
		g := newLockedGame(t, []string{"P0", "P1"}, []bool{true, true})
		g.mu.Lock()
		g.hand.Manilha = R4
		g.hand.Round = 3
		g.hand.Stake = 12
		g.hand.Turn = 0
		g.hand.TrickResults = []int{0, 1}
		g.hand.TrickWins = map[int]int{0: 1, 1: 1}
		g.hand.RoundCards = []PlayedCard{{PlayerID: 1, Card: Card{Rank: R3, Suit: Hearts}}}
		g.players[0].Hand = []Card{{Rank: R3, Suit: Spades}}
		g.mu.Unlock()
		for name, decide := range engines {
			act := decide(g, 0)
			if act.Kind != "play" || act.CardIndex != 0 {
				t.Errorf("[%s] 1×1 na 3ª (fez 1ª): deveria jogar 3♠ ABERTA para empatar e vencer a mão, got %+v", name, act)
			}
		}
	})

	t.Run("R2_after_R1_tie_behind_in_score_ties_face_up", func(t *testing.T) {
		g := newLockedGame(t, []string{"P0", "P1"}, []bool{true, true})
		g.mu.Lock()
		g.points[0] = 2
		g.points[1] = 8
		g.hand.Manilha = R4
		g.hand.Round = 2
		g.hand.Stake = 12
		g.hand.Turn = 0
		g.hand.TrickResults = []int{-1}
		g.hand.TrickWins = map[int]int{0: 0, 1: 0}
		g.hand.RoundCards = []PlayedCard{{PlayerID: 1, Card: Card{Rank: RQ, Suit: Hearts}}}
		g.players[0].Hand = []Card{
			{Rank: R5, Suit: Spades},
			{Rank: RQ, Suit: Clubs},
		}
		g.mu.Unlock()
		for name, decide := range engines {
			act := decide(g, 0)
			if act.Kind != "play" || act.CardIndex != 1 {
				t.Errorf("[%s] 2ª após 1ª empatada (atrás no placar): deveria empatar ABERTA com Q♣ (idx 1), got %+v", name, act)
			}
		}
	})

	t.Run("R2_after_lost_R1_weak_tying_card_still_facedown", func(t *testing.T) {
		g := newLockedGame(t, []string{"P0", "P1"}, []bool{true, true})
		g.mu.Lock()
		g.hand.Manilha = R4
		g.hand.Round = 2
		g.hand.Stake = 12
		g.hand.Turn = 1
		g.hand.TrickResults = []int{0}
		g.hand.TrickWins = map[int]int{0: 1, 1: 0}
		g.hand.RoundCards = []PlayedCard{{PlayerID: 0, Card: Card{Rank: R5, Suit: Hearts}}}
		g.players[1].Hand = []Card{
			{Rank: R5, Suit: Spades},
			{Rank: R5, Suit: Clubs},
		}
		g.mu.Unlock()
		for name, decide := range engines {
			act := decide(g, 1)
			if act.Kind != "play_facedown" {
				t.Errorf("[%s] 2ª após perder a 1ª sem vencedor: empatar perde do mesmo jeito, deveria descartar virada, got %+v", name, act)
			}
		}
	})

	t.Run("R3_after_two_ties_ties_face_up_to_cancel", func(t *testing.T) {
		g := newLockedGame(t, []string{"P0", "P1"}, []bool{true, true})
		g.mu.Lock()
		g.points[0] = 2
		g.points[1] = 8
		g.hand.Manilha = R4
		g.hand.Round = 3
		g.hand.Stake = 12
		g.hand.Turn = 0
		g.hand.TrickResults = []int{-1, -1}
		g.hand.TrickWins = map[int]int{0: 0, 1: 0}
		g.hand.RoundCards = []PlayedCard{{PlayerID: 1, Card: Card{Rank: R3, Suit: Hearts}}}
		g.players[0].Hand = []Card{{Rank: R3, Suit: Spades}}
		g.mu.Unlock()
		for name, decide := range engines {
			act := decide(g, 0)
			if act.Kind != "play" || act.CardIndex != 0 {
				t.Errorf("[%s] 3ª após duas empatadas: deveria jogar 3♠ ABERTA para cancelar a mão, got %+v", name, act)
			}
		}
	})
}

// simTail1v1 deve respeitar a regra oficial de empates: 1ª decidida + 2ª empatada
// encerra imediatamente a favor de quem fez a 1ª; 1ª empatada + 2ª decidida encerra
// imediatamente a favor de quem fez a 2ª.
func TestSimTail1v1OfficialTieRules(t *testing.T) {
	// CPU fez a 1ª (madeFirst=0), adversário já abriu a 2ª com K♥ (segurando 3♦
	// para a 3ª); CPU tem K♠ e 4♣ (manilha = 7): empatar a 2ª com K♠ ganha na hora!
	leadK := Card{Rank: RK, Suit: Hearts}
	cpu := []Card{{Rank: RK, Suit: Spades}, {Rank: R4, Suit: Clubs}}
	opp := []Card{{Rank: R3, Suit: Diamonds}}
	if simTail1v1(cpu, opp, &leadK, 1, false, [2]int{1, 0}, 0, VariantPaulista, R7) != 1 {
		t.Errorf("simTail1v1: 1ª nossa + 2ª empatada com K deveria fechar a mão a nosso favor na hora")
	}
	// Adversário fez a 1ª (madeFirst=1), CPU abre 2ª com K♠ (segurando Q♣),
	// adversário tem K♥ e 4♦: adversário empata a 2ª com K♥ e leva a mão na hora!
	cpu2 := []Card{{Rank: RK, Suit: Spades}, {Rank: RQ, Suit: Clubs}}
	opp2 := []Card{{Rank: RK, Suit: Hearts}, {Rank: R4, Suit: Diamonds}}
	if simTail1v1(cpu2, opp2, nil, -1, true, [2]int{0, 1}, 1, VariantPaulista, R7) != 0 {
		t.Errorf("simTail1v1: 1ª deles + 2ª empatada com K deveria fechar a mão a favor deles na hora")
	}
	// 1ª empatada (madeFirst=-1), CPU abre 2ª com 3♣ e vence K♥ (adversário ainda
	// teria 2♦, mas a mão acaba na 2ª): CPU ganha na hora!
	cpu3 := []Card{{Rank: R3, Suit: Clubs}, {Rank: R4, Suit: Spades}}
	opp3 := []Card{{Rank: RK, Suit: Hearts}, {Rank: R2, Suit: Diamonds}}
	if simTail1v1(cpu3, opp3, nil, -1, true, [2]int{0, 0}, -1, VariantPaulista, R7) != 1 {
		t.Errorf("simTail1v1: 1ª empatada + 2ª nossa deveria fechar a mão a nosso favor na hora")
	}
}

// Regressão (23/12/2026): a CPU corria de seis "independente da mão" quando
// era ela quem tinha aberto a vaza atual. comeBackProb1v1 tratava qualquer
// carta na mesa como abertura do adversário: com o zap na mesa e lixo na mão,
// comparava o lixo com o próprio zap, estimava p(vencer)=0 e corria ~100%.
// Na 3ª vaza era pior: sem cartas na mão, DecideCPUAction recusava direto.
func TestCPUPaysSixAfterLeadingTrick(t *testing.T) {
	zap := Card{Rank: R4, Suit: Clubs}
	junk := Card{Rank: R5, Suit: Hearts}
	mk := func(variant Variant, stake, round int, results []int, table []PlayedCard, hand []Card) *Game {
		g, err := newSeededGameAtDealer([]string{"P0", "CPU"}, []bool{false, true}, variant, 3, 5, 0)
		if err != nil {
			t.Fatal(err)
		}
		g.mu.Lock()
		if variant.IsMineiro() {
			g.hand.Manilha = ""
			g.hand.Vira = Card{}
		} else {
			g.hand.Manilha = R4
			g.hand.Vira = Card{Rank: R3, Suit: Clubs}
		}
		g.hand.Round = round
		g.hand.Stake = stake
		g.hand.PendingRaiseFor = 1
		g.hand.TrucoByTeam = 0
		g.hand.TrickResults = append([]int(nil), results...)
		g.hand.RoundCards = append([]PlayedCard(nil), table...)
		g.hand.Turn = 1
		g.players[1].Hand = append([]Card(nil), hand...)
		g.players[0].Hand = []Card{{Rank: R7, Suit: Spades}, {Rank: RK, Suit: Diamonds}}
		log := []PlayedCard{
			{PlayerID: 0, Card: Card{Rank: RJ, Suit: Hearts}},
			{PlayerID: 1, Card: Card{Rank: RQ, Suit: Hearts}},
		}
		if round == 3 {
			log = append(log,
				PlayedCard{PlayerID: 0, Card: Card{Rank: RK, Suit: Hearts}},
				PlayedCard{PlayerID: 1, Card: Card{Rank: RQ, Suit: Spades}})
		}
		g.handPlayLog = append(log, table...)
		g.minds = map[int]*cpuMind{1: {aggression: 0.5, bluff: 0.45, nerve: 0.55, trust: 0.55}}
		g.mu.Unlock()
		return g
	}
	comeBack := func(g *Game, variant Variant) float64 {
		snap := g.Snapshot(1)
		cards := g.HandCards(1)
		strong, medium := countStrongCards(cards, variant, g.hand.Manilha)
		q := evaluateHand(cards, variant, g.hand.Manilha)
		ctx := buildTrickContext(snap, g, 1, 1)
		dc := g.decisionContextFor(1, snap, cards, ctx, strong, medium, q)
		return dc.comeBackProb1v1()
	}
	payRate := func(g *Game) float64 {
		prev := cpuRand
		cpuRand = rand.New(rand.NewSource(42))
		defer func() { cpuRand = prev }()
		pay := 0
		const tries = 500
		for i := 0; i < tries; i++ {
			if k := DecideCPUAction(g, 1).Kind; k == "accept" || k == "raise" {
				pay++
			}
		}
		return float64(pay) / tries
	}

	for _, v := range []struct {
		name  string
		v     Variant
		stake int
	}{{"paulista", VariantPaulista, 3}, {"mineiro", VariantMineiro, 4}} {
		// Ela fez a 1ª, abriu a 2ª com o zap (resto lixo) e o adversário subiu
		// pra seis: a mão está ganha, tem que pagar.
		g := mk(v.v, v.stake, 2, []int{1}, []PlayedCard{{PlayerID: 1, Card: zap}}, []Card{junk})
		if p := comeBack(g, v.v); p < 0.99 {
			t.Errorf("[%s] zap na mesa na 2ª (fez a 1ª): p(vencer) deveria ser ~1, ficou %.3f", v.name, p)
		}
		if r := payRate(g); r < 0.9 {
			t.Errorf("[%s] zap na mesa na 2ª: deveria pagar os seis, pagou %.0f%%", v.name, 100*r)
		}
		// 3ª vaza 1x1, ela abriu com o zap e não tem mais cartas: idem.
		g = mk(v.v, v.stake, 3, []int{1, 0}, []PlayedCard{{PlayerID: 1, Card: zap}}, nil)
		if p := comeBack(g, v.v); p < 0.99 {
			t.Errorf("[%s] zap na mesa na 3ª: p(vencer) deveria ser ~1, ficou %.3f", v.name, p)
		}
		if r := payRate(g); r < 0.9 {
			t.Errorf("[%s] zap na mesa na 3ª sem cartas: deveria pagar os seis, pagou %.0f%%", v.name, 100*r)
		}
		// Monotonicidade: quanto mais forte a carta que ela abriu, maior a
		// chance estimada (antes, qualquer abertura dela valia ~0).
		leads := []Card{zap, {Rank: R3, Suit: Hearts}, {Rank: RA, Suit: Hearts}, junk}
		prevP := 2.0
		for _, lead := range leads {
			rest := junk
			if lead == junk {
				rest = Card{Rank: R6, Suit: Spades}
			}
			g = mk(v.v, v.stake, 2, []int{1}, []PlayedCard{{PlayerID: 1, Card: lead}}, []Card{rest})
			p := comeBack(g, v.v)
			if p > prevP {
				t.Errorf("[%s] p(vencer) deveria cair com abertura mais fraca: %v deu %.3f após %.3f", v.name, lead, p, prevP)
			}
			prevP = p
		}
		// Adversário abriu a 2ª com 3 e ela tem A+lixo tendo feito a 1ª: ele
		// só tem UMA carta na mão — enumerar pares (a melhor de duas pra ele)
		// derrubava p(vencer) de ~0,71 para ~0,49 no paulista.
		g = mk(v.v, v.stake, 2, []int{1},
			[]PlayedCard{{PlayerID: 0, Card: Card{Rank: R3, Suit: Spades}}},
			[]Card{{Rank: RA, Suit: Hearts}, junk})
		if p := comeBack(g, v.v); p < 0.6 {
			t.Errorf("[%s] opp abriu 3 na 2ª, A+lixo e fez a 1ª: p(vencer) deveria ser >= 0,6, ficou %.3f", v.name, p)
		}
	}
}
