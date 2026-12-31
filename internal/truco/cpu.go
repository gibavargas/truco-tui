package truco

import (
	"math"
	"math/rand"
	"sync"
	"time"
)

// cpuRand é o gerador das decisões probabilísticas do CPU. Instância
// própria (em vez do rand global) para os testes poderem semear uma
// sequência determinística sem rand.Seed, depreciado desde o Go 1.20.
var (
	cpuRandMu sync.Mutex
	cpuRand   = rand.New(rand.NewSource(time.Now().UnixNano()))
)

func cpuFloat64() float64 {
	cpuRandMu.Lock()
	defer cpuRandMu.Unlock()
	return cpuRand.Float64()
}

func cpuIntn(n int) int {
	cpuRandMu.Lock()
	defer cpuRandMu.Unlock()
	return cpuRand.Intn(n)
}

// CPUAction descreve a ação escolhida pela IA.
type CPUAction struct {
	Kind      string // "play", "play_facedown", "ask_truco", "raise", "accept", "refuse"
	CardIndex int
}

type trickContext struct {
	numPlayers          int
	round1Status        int // -1=não jogada, 0=nós vencemos, 1=eles venceram, 2=empatou (cangou)
	remainingAfterMe    int
	partnerStillToPlay  bool
	opponentStillToPlay bool
	partnerSig          PartnerSignal
	hasPartnerSig       bool
}

func buildTrickContext(s Snapshot, g *Game, playerID, team int) trickContext {
	ctx := trickContext{
		numPlayers:   s.NumPlayers,
		round1Status: -1,
	}
	if len(s.CurrentHand.TrickResults) > 0 {
		switch s.CurrentHand.TrickResults[0] {
		case team:
			ctx.round1Status = 0
		case 1 - team:
			ctx.round1Status = 1
		default:
			ctx.round1Status = 2
		}
	}

	played := make(map[int]bool, len(s.CurrentHand.RoundCards))
	for _, pc := range s.CurrentHand.RoundCards {
		played[pc.PlayerID] = true
	}
	rem := s.NumPlayers - len(s.CurrentHand.RoundCards) - 1
	if rem < 0 {
		rem = 0
	}
	ctx.remainingAfterMe = rem

	for _, p := range s.Players {
		if p.ID == playerID || played[p.ID] {
			continue
		}
		if p.Team == team {
			ctx.partnerStillToPlay = true
		} else {
			ctx.opponentStillToPlay = true
		}
	}

	if g != nil {
		ctx.partnerSig, ctx.hasPartnerSig = g.PartnerSignalFor(playerID)
	}
	return ctx
}

// teamEffectiveEvaluation combina a força da mão da CPU com o que o parceiro
// afirmou ter. weight (0..1) é o quanto a afirmação é levada a sério — depende
// da credibilidade de quem falou e do temperamento da CPU.
func teamEffectiveEvaluation(handQuality float64, strong int, ctx trickContext, weight float64) (effQuality float64, effStrong int) {
	effQuality = handQuality
	effStrong = strong
	if !ctx.hasPartnerSig || weight <= 0 {
		return effQuality, effStrong
	}
	switch ctx.partnerSig.Strength {
	case PartnerStrengthManilha:
		effQuality += 3.5 * weight
		if weight >= 0.5 {
			effStrong++
		}
	case PartnerStrengthStrong:
		effQuality += 2.2 * weight
	case PartnerStrengthMedium:
		effQuality += 0.8 * weight
	case PartnerStrengthWeak:
		effQuality -= 1.5 * weight
		if effQuality < 0 {
			effQuality = 0
		}
	}
	return effQuality, effStrong
}

// decisionContext reúne tudo o que a CPU sabe no momento de decidir: a própria
// mão, o estado da vaza, o temperamento sorteado e as leituras da mesa
// (histórico de pedidos/desistências do adversário, cartas que ele mostrou,
// o que cada um afirmou no chat e o quanto vale a palavra de cada um).
type decisionContext struct {
	g             *Game
	snap          Snapshot
	team          int
	variant       Variant
	cpuProfile    CPUProfile
	cards         []Card
	strong        int
	medium        int
	q             float64
	ctx           trickContext
	mind          cpuMind
	opp           teamRead
	oppTalk       float64 // −1.5..1.5 — adversários afirmaram força (+) ou fraqueza (−)
	oppWeak       float64 // −1..1 — cartas mostradas sugerem fraqueza (+) ou força (−)
	partnerWeight float64
	// cartas já mostradas nesta mão (viradas não contam), a 1ª vaza como foi
	// jogada (para condicionar a mão provável do adversário) e o placar
	seen                 []Card
	trick1               []PlayedCard
	ourScore, theirScore int
	handCount            int
}

// effQuality é a qualidade da mão ajustada por tudo que a mesa contou.
func (dc *decisionContext) effQuality() float64 {
	q, _ := teamEffectiveEvaluation(dc.q, dc.strong, dc.ctx, dc.partnerWeight)
	if dc.variant.IsMineiro() {
		q += mineiroManilhaBonus(dc.cards, dc.seen)
	}
	q += 0.9 * dc.oppWeak
	q -= 0.7 * dc.oppTalk * dc.mind.trust
	return q
}

// noiseScale modulates hesitation noise by CPU profile (mestre plays sharply).
func (dc *decisionContext) noiseScale(base float64) float64 {
	switch dc.cpuProfile.Normalize() {
	case CPUProfileMestre:
		return base * 0.30
	case CPUProfilePrudente:
		return base * 0.85
	default:
		return base
	}
}

// lossAversion é o peso das perdas em relação aos ganhos no valor esperado:
// CPU de sangue frio arrisca mais (λ < 1); CPU medrosa pesa a perda (λ > 1).
func (dc *decisionContext) lossAversion() float64 {
	lambda := 0.85 + 0.5*(1-dc.mind.nerve)
	// aposta baixa no começo da mão é barata: ninguém perde a partida no truco
	if dc.variant.StakeLevel(dc.snap.CurrentHand.Stake) == 0 {
		lambda *= 0.9
	}
	// sequência de derrotas: uns perseguem o prejuízo, outros ficam mais cuidadosos
	lambda *= 1 - 0.15*dc.mind.momentum*sign(dc.mind.aggression-0.5)
	// parceiro pediu calma ou incentivou truco
	if dc.partnerWeight > 0 {
		switch dc.ctx.partnerSig.Intent {
		case PartnerIntentFold:
			lambda *= 1 + 0.5*dc.partnerWeight
		case PartnerIntentTruco:
			lambda *= 1 - 0.3*dc.partnerWeight
		}
	}
	// aceitar e perder não pode encerrar a partida se correr mantém vivo
	S1 := float64(dc.variant.NextStake(dc.snap.CurrentHand.Stake))
	if dc.theirScore+int(S1) >= TargetPoints && dc.theirScore+dc.snap.CurrentHand.Stake < TargetPoints {
		lambda *= 1.5
	}
	// longe no placar, vale arriscar mais para voltar
	diff := dc.ourScore - dc.theirScore
	if diff <= -5 {
		lambda *= 0.8
	} else if diff >= 5 {
		lambda *= 1.2
	}
	return clamp(lambda, 0.5, 2.2)
}

func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}

// pointsEV é o valor esperado, em pontos "nosso menos deles", de disputar uma
// mão valendo stake com chance p de vencer e aversão λ à perda.
func pointsEV(p float64, stake int, lambda float64) float64 {
	s := float64(stake)
	return p*s - (1-p)*s*lambda
}

// stakeCalm reduz a hesitação conforme a aposta sobe: decisão de 12 pontos é
// pensada, não titubeada (3 = truco paulista é a referência, fator 1).
func stakeCalm(nextStake int) float64 {
	if nextStake <= 0 {
		return 1
	}
	return math.Sqrt(3 / float64(nextStake))
}

// simTail1v1 joga as vazas que sobrem no 1x1 com cartas conhecidas — a mão
// da CPU e uma hipótese de mão do adversário — sob a política "abre com a mais
// forte, mata com a menor que ganha, empata quando o empate ajuda, senão a mais
// fraca", seguindo a regra oficial de empates (1ª empatada → a 2ª decide;
// 1ª decidida + empate na 2ª ou 3ª → leva quem fez a 1ª; 3 empatadas → ninguém).
// leadCard != nil quando a vaza atual já foi aberta com essa carta, por
// leadBy (0 = CPU, 1 = adversário); senão cpuLeads diz quem abre. prior traz
// as vazas já decididas (índice 0 = CPU, 1 = adversário) e madeFirst quem fez
// a 1ª (0 = CPU, 1 = adversário, -1 = 1ª empatada). Devolve true se a CPU
// leva a mão.
func simTail1v1(cpu, opp []Card, leadCard *Card, leadBy int, cpuLeads bool, prior [2]int, madeFirst int, variant Variant, manilha Rank) float64 {
	pow := func(c Card) int { return variant.CardPower(c, manilha) }
	strongFirst := func(cards []Card) []Card {
		out := append([]Card(nil), cards...)
		for i := 0; i < len(out)-1; i++ {
			for j := i + 1; j < len(out); j++ {
				if pow(out[j]) > pow(out[i]) {
					out[i], out[j] = out[j], out[i]
				}
			}
		}
		return out
	}
	hands := [2][]Card{strongFirst(cpu), strongFirst(opp)}
	leader := 0
	if leadCard != nil {
		leader = leadBy
	} else if !cpuLeads {
		leader = 1
	}
	total := prior
	var pending *Card
	if leadCard != nil {
		c := *leadCard
		pending = &c
	}
	for round := 0; round < 2 && total[0] < 2 && total[1] < 2; round++ {
		var leadCard Card
		if pending != nil {
			leadCard = *pending
			pending = nil
		} else {
			if len(hands[leader]) == 0 || len(hands[1-leader]) == 0 {
				break
			}
			leadCard = hands[leader][0]
			hands[leader] = hands[leader][1:]
		}
		responder := 1 - leader
		resp := hands[responder]
		idx := -1
		for i, c := range resp {
			if pow(c) > pow(leadCard) && (idx == -1 || pow(c) < pow(resp[idx])) {
				idx = i
			}
		}
		if idx == -1 && (madeFirst == responder || madeFirst == -1) {
			for i, c := range resp {
				if pow(c) == pow(leadCard) {
					idx = i
					break
				}
			}
		}
		if idx == -1 {
			idx = len(resp) - 1 // mais fraca (ordenada forte→fraca)
		}
		respCard := resp[idx]
		hands[responder] = append(append([]Card{}, resp[:idx]...), resp[idx+1:]...)
		pl, pr := pow(leadCard), pow(respCard)
		switch {
		case pl > pr:
			total[leader]++
			if madeFirst == -1 {
				return boolFloat(leader == 0)
			}
		case pr > pl:
			total[responder]++
			leader = responder
			if madeFirst == -1 {
				return boolFloat(leader == 0)
			}
		default:
			if madeFirst != -1 {
				// 1ª decidida + empate na 2ª ou na 3ª: leva quem fez a 1ª na hora.
				return boolFloat(madeFirst == 0)
			}
			if round == 1 || len(hands[0]) == 0 || len(hands[1]) == 0 {
				// Três vazas empatadas: ninguém pontua (0,5 = nem ganha nem perde).
				return 0.5
			}
			// 1ª e 2ª empatadas: quem abriu volta a abrir a 3ª.
		}
	}
	return boolFloat(total[0] > total[1])
}

func boolFloat(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// comeBackProb1v1 calcula, com as cartas já visíveis, a chance de a CPU
// levar a mão nas vazas que faltam no 1x1, enumerando as mãos possíveis do
// adversário CONDICIONADAS a como a 1ª vaza foi jogada (quem fez a vaza
// gastou a menor carta que ganhava, ou abriu com a do meio) — mais fiel que
// qualquer heurística de "qualidade". Devolve -1 quando não dá para calcular.
func (dc *decisionContext) comeBackProb1v1() float64 {
	if dc.snap.NumPlayers != 2 || len(dc.cards) > 2 {
		return -1
	}
	unseen := dc.unseenCards()
	if len(unseen) == 0 {
		return -1
	}
	variant := dc.variant
	manilha := dc.snap.CurrentHand.Manilha
	pow := func(c Card) int { return variant.CardPower(c, manilha) }
	res := dc.snap.CurrentHand.TrickResults
	team := dc.team
	madeFirst := -1
	if len(res) > 0 {
		switch res[0] {
		case team:
			madeFirst = 0
		case 1 - team:
			madeFirst = 1
		}
	}
	var prior [2]int
	for _, r := range res {
		if r == team {
			prior[0]++
		} else if r == 1-team {
			prior[1]++
		}
	}

	// A vaza atual já foi aberta? A carta na mesa pode ser NOSSA (abrimos a
	// vaza e o adversário subiu a aposta antes de responder) ou dele — tratar
	// qualquer carta na mesa como abertura do adversário fazia a CPU comparar
	// a carta que lhe sobrou com a própria carta na mesa e correr de seis
	// mesmo tendo aberto com o zap. Carta virada entra como abertura de força
	// zero (qualquer carta mata), de quem a jogou.
	var leadCard *Card
	leadBy := -1
	cpuPlayed, oppPlayed := false, false
	for _, pc := range dc.snap.CurrentHand.RoundCards {
		c := pc.Card
		if pc.FaceDown || c.Rank == "" {
			c = Card{} // virada: força zero
		}
		if teamForPlayer(dc.snap.Players, pc.PlayerID) == team {
			cpuPlayed = true
			leadBy = 0
		} else {
			oppPlayed = true
			leadBy = 1
		}
		leadCard = &c
	}
	// Cartas que o adversário ainda tem na mão: 3 menos as vazas decididas e
	// a carta que ele já pôs na mesa nesta vaza. Enumerar pares quando ele
	// só tem uma carta lhe dá a escolha da melhor de duas — outro desconto
	// indevido na nossa chance.
	oppRemaining := 3 - len(res)
	if oppPlayed {
		oppRemaining--
	}
	cpuRemaining := 3 - len(res)
	if cpuPlayed {
		cpuRemaining--
	}
	if oppRemaining < 0 || oppRemaining > 2 || len(dc.cards) != cpuRemaining {
		return -1
	}
	// quem abre a vaza atual quando ninguém jogou ainda: quem fez a vaza anterior
	// (ou quem abriu a vaza empatada, via RoundStart).
	cpuLeads := madeFirst == 0
	if len(res) > 0 && res[len(res)-1] == -1 {
		cpuLeads = teamForPlayer(dc.snap.Players, dc.snap.CurrentHand.RoundStart) == team
	} else if len(res) >= 2 && res[len(res)-1] == 1-team {
		cpuLeads = false
	} else if len(res) >= 2 && res[len(res)-1] == team {
		cpuLeads = true
	}

	type pair = [2]Card
	var pairs []pair
	// Hipóteses de mão do adversário: pares (a, b) dentre as cartas não vistas
	// que batem com o que a 1ª vaza revelou sobre o jogo dele.
	if t1 := dc.trick1; len(t1) == 2 && len(res) == 1 && madeFirst != -1 && leadCard == nil {
		lead, resp := t1[0], t1[1]
		ourLead := teamForPlayer(dc.snap.Players, lead.PlayerID) == team
		for i := 0; i < len(unseen); i++ {
			for j := i + 1; j < len(unseen); j++ {
				a, b := pow(unseen[i]), pow(unseen[j])
				ok := false
				switch {
				case ourLead && madeFirst == 1:
					// ele matou nossa abertura com a MENOR carta que ganhava:
					// nenhuma outra carta dele fica entre a nossa e a dele
					lo, hi := pow(lead.Card), pow(resp.Card)
					ok = !(a > lo && a < hi) && !(b > lo && b < hi)
				case !ourLead && madeFirst == 1:
					// ele abriu com a do meio e não tínhamos quem matasse: as
					// duas que lhe sobram são uma abaixo e uma acima da abertura
					mid := pow(lead.Card)
					ok = (a < mid && b > mid) || (b < mid && a > mid)
				case ourLead && madeFirst == 0:
					// fizemos a 1ª abrindo: ele não tinha quem matasse — as duas
					// que lhe sobram não matam a nossa abertura
					top := pow(lead.Card)
					ok = a <= top && b <= top
				default:
					// ele abriu com a do meio e matamos: as duas que lhe sobram são
					// uma abaixo e uma acima da abertura
					mid := pow(lead.Card)
					ok = (a < mid && b > mid) || (b < mid && a > mid)
				}
				if ok {
					pairs = append(pairs, pair{unseen[i], unseen[j]})
				}
			}
		}
	}
	// Enumera só as cartas que o adversário ainda tem na mão (oppRemaining):
	// 2 antes de ele jogar na vaza atual, 1 depois que ele abriu, 0 na última
	// vaza já aberta por ele. A simulação recebe a abertura da mesa com o
	// dono certo — nossa ou dele.
	var oppHands [][]Card
	switch oppRemaining {
	case 0:
		oppHands = [][]Card{{}}
	case 1:
		for _, u := range unseen {
			oppHands = append(oppHands, []Card{u})
		}
	default:
		if len(pairs) == 0 {
			for i := 0; i < len(unseen); i++ {
				for j := i + 1; j < len(unseen); j++ {
					pairs = append(pairs, pair{unseen[i], unseen[j]})
				}
			}
		}
		for _, pr := range pairs {
			oppHands = append(oppHands, []Card{pr[0], pr[1]})
		}
	}
	win, total := 0.0, 0
	for _, oh := range oppHands {
		total++
		win += simTail1v1(dc.cards, oh, leadCard, leadBy, cpuLeads, prior, madeFirst, variant, manilha)
	}
	if total == 0 {
		return -1
	}
	return float64(win) / float64(total)
}

// unseenCards devolve as cartas que o adversário pode ter: o baralho menos as
// cartas da CPU, as jogadas face-up nesta mão e a vira.
func (dc *decisionContext) unseenCards() []Card {
	gone := map[Card]bool{}
	for _, c := range dc.cards {
		gone[c] = true
	}
	for _, pc := range dc.seen {
		gone[pc] = true
	}
	if v := dc.snap.CurrentHand.Vira; v != (Card{}) {
		gone[v] = true
	}
	var out []Card
	for _, r := range allRanks {
		for _, s := range allSuits {
			c := Card{Rank: r, Suit: s}
			if !gone[c] {
				out = append(out, c)
			}
		}
	}
	return out
}

// DecideCPUAction escolhe a ação da CPU: um valor esperado em pontos sobre a
// leitura da mesa, temperado pela personalidade sorteada do assento e pela
// hesitação (ruído) — a mesma situação não gera sempre a mesma resposta.
func DecideCPUAction(g *Game, playerID int) CPUAction {
	snap := g.Snapshot(playerID)
	team := g.TeamOfPlayer(playerID)
	cards := g.HandCards(playerID)
	variant := snap.Variant.Normalize()
	hand := snap.CurrentHand
	// Sem cartas na mão ainda há decisão quando o adversário sobe a aposta
	// depois da nossa última carta (abrimos a 3ª vaza com o zap e ele pede
	// seis): correr no automático entregava a mão ganha. Só recusa direto
	// quando não há pedido pendente para responder.
	if len(cards) == 0 && hand.PendingRaiseFor != team {
		return CPUAction{Kind: "refuse"}
	}
	strong, medium := countStrongCards(cards, variant, hand.Manilha)
	q := evaluateHand(cards, variant, hand.Manilha)
	ctx := buildTrickContext(snap, g, playerID, team)
	dc := g.decisionContextFor(playerID, snap, cards, ctx, strong, medium, q)

	// === Decisão de Mão de 11 / 10 ===
	if hand.MaoDeOnzePending && hand.MaoDeOnzeTeam == team {
		totalStrong := strong
		totalQuality := q
		threshold := 3.5 - 0.6*dc.mind.nerve
		if snap.NumPlayers == 4 {
			threshold = 6.5 - 0.8*dc.mind.nerve
			for _, p := range snap.Players {
				if p.ID != playerID && p.Team == team {
					partnerCards := g.HandCards(p.ID)
					ps, _ := countStrongCards(partnerCards, variant, hand.Manilha)
					totalStrong += ps
					totalQuality += evaluateHand(partnerCards, variant, hand.Manilha)
				}
			}
		}
		if ctx.hasPartnerSig && ctx.partnerSig.Intent == PartnerIntentFold && dc.partnerWeight >= 0.5 && totalStrong == 0 && totalQuality < threshold+1.0 {
			return CPUAction{Kind: "refuse"}
		}
		if totalStrong >= 1 || totalQuality >= threshold {
			return CPUAction{Kind: "accept"}
		}
		return CPUAction{Kind: "refuse"}
	}

	// === Mão de Ferro (11x11 paulista / 10x10 mineiro): cartas no escuro ===
	if hand.IsMaoDeFerro && len(cards) > 0 {
		return CPUAction{Kind: "play", CardIndex: cpuIntn(len(cards))}
	}

	if hand.PendingRaiseFor == team {
		if cpuRespondOverride != nil {
			// gancho de instrumentação do harness de simulação (nil em produção)
			if act := cpuRespondOverride(dc); act.Kind != "" {
				return act
			}
		}
		return respondToRaise(dc)
	}
	if len(cards) == 0 {
		return CPUAction{Kind: "refuse"}
	}
	if g.CanAskTrucoByPlayer(playerID) {
		if act, ok := considerAskTruco(dc); ok {
			return act
		}
	}

	var cardIdx int
	var faceDown bool
	if cpuCardOverride != nil {
		// gancho de instrumentação do harness de simulação (nil em produção)
		if cardIdx, faceDown = cpuCardOverride(snap, team, cards, ctx, dc.mind); faceDown && !canPlayFaceDown(snap) {
			faceDown = false
		}
	} else {
		cardIdx, faceDown = chooseCardToPlay(snap, team, cards, ctx, dc.mind)
	}
	if faceDown {
		return CPUAction{Kind: "play_facedown", CardIndex: cardIdx}
	}
	return CPUAction{Kind: "play", CardIndex: cardIdx}
}

// cpuCardOverride, quando definido, substitui chooseCardToPlay (só o harness
// de simulação usa; nil em produção).
var cpuCardOverride func(s Snapshot, team int, cards []Card, ctx trickContext, mind cpuMind) (int, bool)

// cpuRespondOverride, quando definido, substitui a resposta a um pedido de
// truco (só o harness; nil em produção). Devolvendo CPUAction{} segue normal.
var cpuRespondOverride func(dc decisionContext) CPUAction

func canPlayFaceDown(s Snapshot) bool {
	return s.CurrentHand.Round >= 2 && !s.CurrentHand.IsMaoDeFerro
}

// decisionContextFor monta a leitura da mesa para a decisão (memória da IA).
func (g *Game) decisionContextFor(playerID int, snap Snapshot, cards []Card, ctx trickContext, strong, medium int, q float64) decisionContext {
	g.mu.Lock()
	defer g.mu.Unlock()
	team := g.players[g.playerIndexByIDLocked(playerID)].Team
	mind := *g.mindLocked(playerID)
	seatProfile := mind.profile
	if seatProfile == "" {
		seatProfile = g.cpuProfile.Normalize()
	}
	dc := decisionContext{
		g:          g,
		snap:       snap,
		team:       team,
		variant:    snap.Variant.Normalize(),
		cpuProfile: seatProfile,
		cards:      cards,
		strong:     strong,
		medium:     medium,
		q:          q,
		ctx:        ctx,
		mind:       mind,
		opp:        *g.readLocked(1 - team),
		oppTalk:    g.talkScoreLocked(1 - team),
		oppWeak:    weaknessRead(snap, 1-team, snap.Variant.Normalize()),
		ourScore:   snap.MatchPoints[team],
		theirScore: snap.MatchPoints[1-team],
		handCount:  g.handCount,
	}
	// cartas que a CPU já viu nesta mão (as viradas continuam ocultas)
	for _, pc := range g.handPlayLog {
		if !pc.FaceDown && pc.Card != (Card{}) {
			dc.seen = append(dc.seen, pc.Card)
		}
	}
	if n := len(g.players); len(g.handPlayLog) >= n {
		dc.trick1 = append([]PlayedCard(nil), g.handPlayLog[:n]...)
	}
	// peso da palavra do parceiro: credibilidade dele × quanto a CPU se deixa levar
	if ctx.hasPartnerSig {
		for _, p := range g.players {
			if p.ID != playerID && p.Team == team {
				cred := g.credibilityLocked(p.ID)
				dc.partnerWeight = clamp(2*cred-0.3, 0, 1) * (0.55 + 0.45*dc.mind.trust)
				break
			}
		}
	}
	return dc
}

// selectionDiscount: quando o adversário pediu truco, a mão dele não é
// aleatória — pede quem tem carta ou quem blefa. A leitura da taxa de blefe
// dele diz quanto descontar da nossa chance de vencer. Pedido na 1ª vaza,
// antes de qualquer carta, é o que mais seleciona; depois disso o estado da
// mão (quem fez a 1ª) já entra em handWinProb e o desconto é menor.
func (dc *decisionContext) selectionDiscount() float64 {
	level := dc.variant.StakeLevel(dc.snap.CurrentHand.Stake)
	bluffRate := dc.opp.bluffRate()
	switch {
	case level == 0 && dc.snap.CurrentHand.Round == 1:
		return 0.50 + 0.50*bluffRate
	case level >= 3:
		return 0.70 + 0.25*bluffRate
	default:
		// pedido depois da 1ª vaza: a vantagem de quem pede já está em
		// handWinProb (fez a primeira vaza); o desconto só cobre a carta
		return 0.88 + 0.12*bluffRate
	}
}

// cardQualityValue é a contribuição de uma carta para a qualidade da mão
// (mesma escala de evaluateHand, por carta).
func cardQualityValue(c Card, variant Variant, manilha Rank) float64 {
	switch p := variant.CardPower(c, manilha); {
	case p >= 103:
		return 4.5
	case p >= 100:
		return 3.0
	case p >= 9:
		return 1.8
	case p >= 7:
		return 1.0
	case p >= 5:
		return 0.4
	default:
		return 0
	}
}

// cardEdge compara as cartas que ainda temos com a carta média de um baralho
// (≈0.98 na escala de evaluateHand): +1 = mão remanescente muito forte.
func cardEdge(cards []Card, variant Variant, manilha Rank) float64 {
	if len(cards) == 0 {
		return 0
	}
	var total float64
	for _, c := range cards {
		total += cardQualityValue(c, variant, manilha)
	}
	return clamp((total/float64(len(cards))-0.98)/1.2, -1, 1)
}

// handWinProb estima a chance de levar ESTA mão com o que a mesa já mostrou:
// qualidade da mão antes da 1ª vaza; depois dela, quem fez a primeira vaza
// manda (quem fez precisa de só mais uma; quem perdeu precisa das duas); na
// 3ª vaza, a carta que sobrou contra a do adversário e a regra do empate.
func (dc *decisionContext) handWinProb() float64 {
	s := dc.snap.CurrentHand
	team := dc.team
	res := s.TrickResults
	edge := cardEdge(dc.cards, dc.variant, s.Manilha) + 0.5*dc.oppWeak
	edge = clamp(edge, -1.2, 1.2)

	// 1x1 depois da 1ª vaza: cálculo exato sobre as mãos possíveis do
	// adversário (política "abre forte, mata com a menor") — mais fiel que
	// qualquer centro fixo, e distingue manilha+3 de duas cartas mortas.
	if len(res) >= 1 && dc.snap.NumPlayers == 2 {
		if p := dc.comeBackProb1v1(); p >= 0 {
			return clamp(p, 0.03, 0.97)
		}
	}

	// Somos o pé da vaza e a nossa carta mata a mesa (ou empata fechando a mão): a vaza/mão é nossa.
	best, leading, hasTable := tableLeadState(dc.snap)
	if hasTable && dc.ctx.remainingAfterMe == 0 && len(dc.cards) > 0 {
		strongest := strongestCardIndex(dc.cards, dc.variant, s.Manilha)
		topPower := dc.variant.CardPower(dc.cards[strongest], s.Manilha)
		if leading != team {
			if topPower > best {
				if s.Round == 3 || (s.Round == 2 && (dc.ctx.round1Status == 0 || dc.ctx.round1Status == 2)) {
					return 0.97
				}
				return clamp(0.62+0.15*edge, 0.5, 0.85)
			}
			if topPower == best && tieMeaning(dc.snap, team).wins {
				return 0.97
			}
		}
	}

	switch len(res) {
	case 0:
		p := winProb(dc.effQuality())
		if hasTable {
			if leading == team {
				p += 0.08
			} else if leading == 1-team {
				p -= 0.08
			}
		}
		return clamp(p, 0.03, 0.95)
	case 1:
		// Calibrado por simulação (redteam): depois da 1ª vaza, quem a fez
		// vence a mão ~72% no 1x1 e ~76% no 2x2; quem perdeu, ~22% e ~38% —
		// no 1x1 quem perdeu gastou carta na abertura e precisa das duas.
		made, lost := 0.72, 0.18
		if dc.snap.NumPlayers == 4 {
			// 2x2: calibrado no harness (sempre-pagando pedido tardio): quem
			// perdeu a 1ª vaza volta só ~15%; quem fez converte ~78%
			made, lost = 0.78, 0.17
		}
		switch res[0] {
		case team:
			return clamp(made+0.12*edge, made-0.25, 0.96)
		case 1 - team:
			return clamp(lost+0.12*edge, 0.04, lost+0.22)
		default:
			// empatou a primeira: a 2ª vaza decide
			return clamp(0.50+0.15*edge, 0.2, 0.8)
		}
	default:
		tie := tieMeaning(dc.snap, team)
		p := 0.47 + 0.3*edge
		if tie.wins {
			p += 0.04
		} else if tie.loses {
			p -= 0.04
		}
		return clamp(p, 0.04, 0.96)
	}
}

// deterrenceFloor é a frequência mínima de pagar um pedido com mão fraca para
// que blefar não dê lucro certo: depende da taxa de blefe observada do
// adversário (b), do que custa correr em relação ao que se perde pagando
// (b*) e do degrau da aposta — blefe se paga no degrau baixo, não no teto.
func (dc *decisionContext) deterrenceFloor(level int) float64 {
	S0 := float64(dc.snap.CurrentHand.Stake)
	S1 := float64(dc.variant.NextStake(dc.snap.CurrentHand.Stake))
	if S1 <= S0 {
		return 0
	}
	bStar := (0.8*S1 - S0) / (1.4 * S1)
	floor := clamp(0.5+(dc.opp.bluffRate()-bStar)/0.12, 0, 0.85)
	switch level {
	case 0:
		return floor
	case 1:
		return floor * 0.7
	case 2:
		return floor * 0.35
	default:
		return floor * 0.15
	}
}

// respondToRaise decide correr, aceitar ou aumentar diante de um pedido.
func respondToRaise(dc decisionContext) CPUAction {
	variant := dc.variant
	stake := dc.snap.CurrentHand.Stake
	S1 := variant.NextStake(stake)
	S2 := variant.NextStake(S1)
	level := variant.StakeLevel(stake)

	// Mão imbatível na prática: aumenta sempre (sem ruído — quem tem o jogo não hesita).
	if dc.strong >= 2 && dc.q >= 8 {
		if S2 > S1 {
			return CPUAction{Kind: "raise"}
		}
		return CPUAction{Kind: "accept"}
	}

	p := clamp(dc.handWinProb()*dc.selectionDiscount(), 0.02, 0.97)
	lambda := dc.lossAversion()

	foldEV := -float64(stake)
	acceptEV := pointsEV(p, S1, lambda) + hesitation(dc.noiseScale(0.25*stakeCalm(S1)))
	pAccept := sigmoid((acceptEV - foldEV) / 0.45)
	// Parceiro que declarou manilha (com alguma credibilidade) muda a mão no
	// 2x2: uma manilha a mais na dupla vale mais que qualquer conta da nossa
	// própria mão — a dupla paga o truco inicial quase sempre.
	// (só na 1ª vaza: depois dela, com a vaza perdida, uma manilha do parceiro
	// volta a mão em apenas ~20% — a contamanda e a dupla corre)
	if level == 0 && dc.snap.CurrentHand.Round == 1 && len(dc.snap.CurrentHand.TrickResults) == 0 &&
		dc.ctx.hasPartnerSig && dc.ctx.partnerSig.Strength == PartnerStrengthManilha && dc.partnerWeight >= 0.4 {
		pAccept = math.Max(pAccept, 0.9)
		if dc.ctx.partnerSig.Intent == PartnerIntentTruco {
			pAccept = 1
		}
	}
	// Estratégia mista só contra pedido na 1ª vaza, antes de qualquer carta —
	// é ali que o blefe mora. Pedido depois da 1ª vaza é aposta de valor de
	// quem já fez a vaza: pagar "pra não ser blefado" é pagar caro por nada.
	firstAsk := level == 0 && dc.snap.CurrentHand.Round == 1 && len(dc.snap.CurrentHand.TrickResults) == 0
	if firstAsk && p < 0.45 {
		// com mão fraca, paga na frequência que mata o lucro do blefe —
		// variando com o temperamento (sangue frio paga mais). No 2x2 o piso
		// cai pela metade para lixo puro (sem manilha, sem 3, sem 2 e parceiro
		// calado): essa mão perde ~94% para quem pede na 1ª vaza com carta, e
		// na dupla quem pede é bem mais aposta de valor do que blefe.
		floor := dc.deterrenceFloor(level) * (0.6 + 0.4*dc.mind.nerve)
		if dc.snap.NumPlayers == 4 && dc.effQuality() < 2.5 {
			floor *= 0.6
		}
		pAccept = math.Max(pAccept, floor)
	}
	// Parceiro pediu calma ("corre", "não têm nada"): a dupla corre, a menos
	// que a nossa própria mão se baste (duas manilhas) — vale acima do piso
	// anti-blefe, porque o parceiro conhece a mão dele e nós não.
	if dc.ctx.hasPartnerSig && dc.ctx.partnerSig.Intent == PartnerIntentFold && dc.partnerWeight >= 0.35 && dc.strong < 2 {
		pAccept = math.Min(pAccept, 0.05)
	}

	raiseEV := math.Inf(-1)
	foldOpp := dc.opp.foldRate()
	if S2 > S1 && !(dc.strong == 0 && level >= 2) {
		// aumentar expõe a mão a uma nova seleção: quem paga aumento tem carta
		// (e, com a aposta já alta, quem pediu também) — a mão deles é
		// selecionada duas vezes, então a nossa estimativa é descontada
		pStay := p * 0.85 * dc.selectionDiscount()
		raiseEV = foldOpp*float64(S1) + (1-foldOpp)*pointsEV(pStay, S2, lambda) + hesitation(dc.noiseScale(0.3*stakeCalm(S2)))
	}

	if raiseEV > acceptEV && raiseEV > foldEV {
		if cpuFloat64() < sigmoid((raiseEV-math.Max(acceptEV, foldEV))/0.5)*(0.5+0.5*dc.mind.aggression) {
			return CPUAction{Kind: "raise"}
		}
	}
	if cpuFloat64() < pAccept {
		return CPUAction{Kind: "accept"}
	}
	return CPUAction{Kind: "refuse"}
}

// considerAskTruco avalia pedir truco (ou aumentar a aposta sem pedido
// pendente) comparando o valor esperado do pedido com o de seguir jogando.
func considerAskTruco(dc decisionContext) (CPUAction, bool) {
	variant := dc.variant
	stake := dc.snap.CurrentHand.Stake
	if stake >= 12 {
		return CPUAction{}, false
	}
	level := variant.StakeLevel(stake)
	S1 := variant.NextStake(stake)
	lambda := dc.lossAversion()
	p := dc.handWinProb()
	playEV := pointsEV(p, stake, lambda)

	// quanto o adversário costuma correr: menos na 1ª vaza com aposta inicial,
	// bem menos quando a aposta já subiu
	rawFoldOpp := dc.opp.foldRate()
	foldOpp := rawFoldOpp
	if !(level == 0 && dc.snap.CurrentHand.Round == 1) {
		foldOpp *= 0.55
	}
	if dc.variant.IsMineiro() {
		// no mineiro correr custa 2 dos 12 pontos (no paulista, 1): quem pede
		// não conta tanto com a fuga do adversário para justificar o pedido
		foldOpp *= 0.6
	}
	// blefe recém-pego: o adversário passa a pagar — o image manda calar um pouco
	if dc.handCountSinceBluffCaught() <= 2 {
		foldOpp *= 0.5
	}
	// se eles aceitam, a mão deles é selecionada (pagou = tem carta ou também
	// blefa) — mas quem nunca corre não seleciona nada: paga com tudo
	pPaid := clamp(p*(1-0.3*rawFoldOpp*(1-dc.opp.bluffRate())), 0.02, 0.97)
	askEV := foldOpp*float64(stake) + (1-foldOpp)*pointsEV(pPaid, S1, lambda) + hesitation(dc.noiseScale(0.3*stakeCalm(S1)))

	margin := 0.35 * (1 - dc.mind.aggression)
	leadingTricks := dc.snap.CurrentHand.TrickWins[dc.team] > dc.snap.CurrentHand.TrickWins[1-dc.team]
	if leadingTricks {
		// quem fez a primeira vaza pede truco por direito: a margem cai
		margin *= 0.15
	}
	if askEV-playEV <= margin {
		return CPUAction{}, false
	}
	prob := sigmoid((askEV - playEV - margin) / 0.25)
	// aposta de valor: com a mão claramente à frente (fez a 1ª vaza, pé que
	// mata a mesa), quem pede não hesita — é o truco clássico de quem fez a
	// primeira; a frequência só varia um pouco com o temperamento
	if level == 0 && p >= 0.65 {
		prob = math.Max(prob, 0.9+0.1*(dc.mind.aggression-0.5))
	}
	// blefe (mão fraca): só entra se for do temperamento, no degrau inicial e
	// sem ter sido pego há pouco — e nunca vira rotina. Contra quem nunca
	// correu ainda, blefe é prejuízo certo: a fração usada aqui é só a
	// observada (sem prior), então a CPU não blefa "no escuro".
	if dc.q < 2.0 && dc.strong == 0 && dc.snap.CurrentHand.Round == 1 {
		if level > 0 || dc.handCountSinceBluffCaught() <= 2 {
			return CPUAction{}, false
		}
		empFold := 0.0
		if dc.opp.faced > 0 {
			empFold = float64(dc.opp.folds) / float64(dc.opp.faced)
		}
		bluffEV := empFold*float64(stake) + (1-empFold)*pointsEV(clamp(0.2*(1-0.3*empFold), 0.02, 0.97), S1, lambda)
		if bluffEV-playEV <= 0.15 {
			return CPUAction{}, false
		}
		prob = sigmoid((bluffEV-playEV-0.15)/0.25) * (0.25 + 0.75*dc.mind.bluff)
	}
	if cpuFloat64() < prob {
		return CPUAction{Kind: "ask_truco"}, true
	}
	return CPUAction{}, false
}

func (dc *decisionContext) handCountSinceBluffCaught() int {
	if dc.mind.bluffCaughtHand == 0 {
		return 99
	}
	return dc.handCount - dc.mind.bluffCaughtHand
}

// countStrongCards returns counts of strong (manilhas, power >= 100) and medium (3, 2, A — power 8-10) cards.
func countStrongCards(cards []Card, variant Variant, manilha Rank) (strong, medium int) {
	for _, c := range cards {
		p := variant.CardPower(c, manilha)
		if p >= 100 {
			strong++
		} else if p >= 8 {
			medium++
		}
	}
	return
}

// evaluateHand assigns a numeric quality score (0-10+) to the hand.
// Higher = better hand overall.
func evaluateHand(cards []Card, variant Variant, manilha Rank) float64 {
	var total float64
	for _, c := range cards {
		p := variant.CardPower(c, manilha)
		switch {
		case p >= 103: // Zap (4♣), 7♥ — manilhas altas
			total += 4.5
		case p >= 100: // Outras manilhas (A♠, 7♦)
			total += 3.0
		case p >= 9: // 3, 2 — cartas normais mais fortes
			total += 1.8
		case p >= 7: // A, K
			total += 1.0
		case p >= 5: // J, Q
			total += 0.4
		}
	}
	return total
}

// === Decisão de Carta e Jogo Virado (Face-Down) ===

// Peso fixo das aberturas da 1ª vaza (o restante vem do temperamento): carta
// forte (cpuOpenStrongBias) e carta fraca (cpuOpenWeakBias); o meio fica com o
// resto. Variáveis para o harness de simulação calibrar; produção usa os
// valores calibrados contra as estratégias exploradoras.
var (
	cpuOpenStrongBias   = 0.0
	cpuOpenStrongTemper = 0.06
	cpuOpenWeakBias     = 0.00
	cpuOpenWeakTemper   = 0.0
	cpuLeadStrongProb   = 1.0
)

// tieState resume, para a escolha de carta, o que um empate nesta vaza significa
// segundo a regra oficial (paulista e mineira):
// - 2ª vaza: 1ª decidida → empate fecha a mão para quem fez a 1ª; 1ª empatada → empate mantém a mão viva (3ª decide).
// - 3ª vaza: 1 × 1 → empate fecha a mão para quem fez a 1ª; 1ª e 2ª empatadas → empate cancela a mão (ninguém pontua).
type tieState struct {
	wins  bool // empatar esta vaza fecha a mão para nós
	draws bool // empatar mantém a mão viva (2ª vaza após 1ª empatada) ou cancela a mão (3ª após duas empatadas)
	loses bool // empatar esta vaza fecha a mão para eles
}

func tieMeaning(s Snapshot, team int) tieState {
	res := s.CurrentHand.TrickResults
	// 2ª vaza: empatar fecha a mão para quem fez a 1ª (regra oficial paulista
	// e mineira); com a 1ª empatada, o empate mantém a mão viva (a 3ª decide)
	// em vez de entregá-la a quem vencer a 2ª.
	if s.CurrentHand.Round == 2 && len(res) == 1 {
		switch res[0] {
		case team:
			return tieState{wins: true}
		case 1 - team:
			return tieState{loses: true}
		default:
			return tieState{draws: true}
		}
	}
	if s.CurrentHand.Round != 3 || len(res) < 2 {
		return tieState{}
	}
	r0, r1 := res[0], res[1]
	switch {
	case r0 == team && r1 == 1-team:
		return tieState{wins: true}
	case r0 == 1-team && r1 == team:
		return tieState{loses: true}
	case r0 == -1 && r1 == -1:
		return tieState{draws: true}
	}
	return tieState{}
}

// chooseCardToPlay decides which card to play and whether to play it face-down.
// Returns (cardIndex, faceDown).
func chooseCardToPlay(s Snapshot, team int, cards []Card, ctx trickContext, mind cpuMind) (int, bool) {
	variant := s.Variant.Normalize()
	manilha := s.CurrentHand.Manilha
	canFaceDown := s.CurrentHand.Round >= 2 && !s.CurrentHand.IsMaoDeFerro

	tableBest, leadingTeam, hasTable := tableLeadState(s)
	weakest := weakestCardIndex(cards, variant, manilha)
	strongest := strongestCardIndex(cards, variant, manilha)
	weakPower := variant.CardPower(cards[weakest], manilha)
	strongPower := variant.CardPower(cards[strongest], manilha)

	// Regra oficial de empates (paulista e mineira): 2ª vaza empatada fecha para
	// quem fez a 1ª (ou mantém viva se a 1ª empatou); 3ª vaza empatada fecha para
	// quem fez a 1ª (ou cancela a mão se 1ª e 2ª empataram).
	tie := tieMeaning(s, team)
	// Precisamos vencer (ou empatar quando o empate fecha a mão) esta vaza.
	mustWinTrick := s.CurrentHand.Round == 3 || (s.CurrentHand.Round == 2 && (ctx.round1Status == 1 || ctx.round1Status == 2))
	// A disposição a jogar virada varia com o temperamento.
	faceDownAggro := 0.25 + 0.55*mind.bluff

	// === Caso de última carta (1 carta na mão) ===
	if len(cards) == 1 {
		if canFaceDown && hasTable {
			// Se nosso time já está vencendo e ninguém mais joga depois de nós, esconde a carta.
			if leadingTeam == team && ctx.remainingAfterMe == 0 {
				return 0, true
			}
			// Se adversário está vencendo e nossa única carta não vence (nem empata quando empate ajuda), joga virada para não revelar blefe/fraqueza.
			if leadingTeam != team {
				canBeat := strongPower > tableBest
				canTieToWin := (tie.wins || tie.draws) && strongPower == tableBest
				if !canBeat && !canTieToWin && !ctx.partnerStillToPlay {
					return 0, true
				}
			}
		}
		return 0, false
	}

	// === Sem cartas na mesa (abrindo a vaza) ===
	if !hasTable {
		// Rodada 2 após vencer a 1ª ("fizemos a primeira").
		if canFaceDown && s.CurrentHand.Round == 2 && ctx.round1Status == 0 {
			partnerHasFirepower := ctx.hasPartnerSig && (ctx.partnerSig.Strength >= PartnerStrengthStrong || ctx.partnerSig.Intent == PartnerIntentFaceDown || ctx.partnerSig.Intent == PartnerIntentCover)
			hasStrongBackup := strongPower >= 9 && weakPower <= 6
			if ctx.numPlayers == 2 {
				// 1x1: carta virada entrega a 2ª vaza de graça (qualquer carta mata
				// uma virada) e joga tudo para a 3ª, disputada por uma carta só.
				// Quem abre com a mais forte tem duas chances de fechar a mão; a
				// virada fica para o blefe ocasional ou quando não há o que esconder.
				if cpuFloat64() < cpuLeadStrongProb {
					return strongest, false
				}
				return weakest, true
			}
			// 4 jogadores: esconder a fraca guarda a forte para a 3ª (ou para o
			// parceiro cobrir), mas com carta que fecha a mão é comum jogá-la.
			if partnerHasFirepower {
				return weakest, true
			}
			if hasStrongBackup {
				if strongPower >= 100 || cpuFloat64() < faceDownAggro {
					return weakest, true
				}
				return strongest, false
			}
			return weakest, true
		}

		// Rodada 2 após empate na 1ª ("cangou a primeira"): quem vence a 2ª leva a mão inteira!
		// Joga a carta mais forte de cara (nunca virada).
		if s.CurrentHand.Round == 2 && ctx.round1Status == 2 {
			return strongest, false
		}

		// Rodada 2 após perder a 1ª: precisamos vencer esta vaza.
		if s.CurrentHand.Round == 2 && ctx.round1Status == 1 {
			if ctx.hasPartnerSig && ctx.partnerSig.Strength == PartnerStrengthManilha && strongPower < 100 && weakPower <= 6 {
				// Parceiro tem manilha e joga depois: podemos sair baixo para ele matar se precisar.
				return weakest, false
			}
			if canFaceDown && weakPower <= 6 && cpuFloat64() < 0.2*faceDownAggro {
				// Blefe raro: sai virado na vaza decisiva para guardar a forte — só
				// quando o parceiro ainda pode salvar.
				if ctx.partnerStillToPlay {
					return weakest, true
				}
			}
			return strongest, false
		}

		// Rodada 3 (decisiva): quem abre joga a mais forte — vencer fecha a mão,
		// e um empate aqui só favorece a quem fez a 1ª vaza.
		if s.CurrentHand.Round == 3 {
			return strongest, false
		}

		// Rodada 1: abertura estratégica. Contra quem mata com a menor carta
		// possível, abrir fraco (guardando as boas para as duas vazas seguintes)
		// é o que mais vence mão — calibrado por simulação; a agressividade
		// desloca um pouco da abertura para a carta forte.
		if s.CurrentHand.Round == 1 && len(cards) >= 3 {
			// Se parceiro disse que está fraco e temos carta forte, tentar fazer a primeira!
			if ctx.hasPartnerSig && ctx.partnerSig.Strength == PartnerStrengthWeak && strongPower >= 9 {
				return middleCardIndex(cards, variant, manilha), false
			}
			r := cpuFloat64()
			pStrong := cpuOpenStrongBias + cpuOpenStrongTemper*mind.aggression
			pWeak := pStrong + cpuOpenWeakBias + cpuOpenWeakTemper*(1-mind.aggression)
			if r < pStrong {
				return strongest, false
			}
			if r < pWeak {
				return weakest, false
			}
			return middleCardIndex(cards, variant, manilha), false
		}
		return weakest, false
	}

	// Only face-down cards on the table (power 0): any card wins — spend the weakest.
	if hasTable && tableBest < 0 && ctx.remainingAfterMe == 0 && leadingTeam != team {
		return weakest, false
	}

	// === Nosso time já está vencendo a vaza ===
	if leadingTeam == team {
		// Se o parceiro está liderando com carta baixa/média e ainda há adversário para jogar,
		// avaliar se vale "cobrir" com uma carta mais segura em vaza decisiva.
		if ctx.opponentStillToPlay && tableBest <= 6 && mustWinTrick {
			if cover := lowestWinningCardIndex(cards, variant, manilha, tableBest); cover >= 0 && variant.CardPower(cards[cover], manilha) >= 8 {
				return cover, false
			}
		}

		// Jogar virado quando o time já garantiu a vaza:
		// - Se somos o último a jogar ("pé"): SEMPRE vale esconder a carta fraca (custo zero, esconde informação).
		// - Se parceiro garantiu com manilha (>=100) ou 2/3 com a 1ª vaza já ganha: esconde o descarte.
		// - Se parceiro pediu explicitamente para jogar virada.
		if canFaceDown {
			if ctx.remainingAfterMe == 0 {
				return weakest, true
			}
			if tableBest >= 100 || (tableBest >= 9 && ctx.round1Status == 0 && s.CurrentHand.Round == 2) {
				return weakest, true
			}
			if ctx.hasPartnerSig && ctx.partnerSig.Intent == PartnerIntentFaceDown {
				return weakest, true
			}
			if weakPower <= 5 && cpuFloat64() < 0.3*faceDownAggro/0.5 {
				return weakest, true
			}
		}
		return weakest, false
	}

	// === Adversário está vencendo (ou empatado) na mesa ===
	winner := lowestWinningCardIndex(cards, variant, manilha, tableBest)
	tying := -1
	if tie.wins || tie.draws {
		tying = tyingCardIndex(cards, variant, manilha, tableBest)
	}

	// Se somos o último a jogar ("pé") e temos carta que vence (ou empata
	// fechando/mantendo a mão), usar imediatamente!
	if ctx.remainingAfterMe == 0 {
		if winner >= 0 {
			return winner, false
		}
		if tying >= 0 {
			return tying, false
		}
		// Não consegue vencer nem empatar a favor: joga virada na rodada >= 2
		// para não entregar informação. Tendo perdido a 1ª, empatar a 2ª
		// entrega a mão do mesmo jeito (leva quem fez a 1ª) — virada.
		if canFaceDown && !(s.CurrentHand.Round == 2 && (tie.wins || tie.draws) && weakPower == tableBest) {
			return weakest, true
		}
		return weakest, false
	}

	// Ainda há jogadores depois de nós.
	// Se parceiro ainda joga depois de nós e afirmou ter Manilha / cobrir:
	// podemos economizar nossa carta forte (especialmente na rodada 1 ou rodada 2 quando já fizemos a 1ª).
	if ctx.partnerStillToPlay && ctx.hasPartnerSig &&
		(ctx.partnerSig.Strength == PartnerStrengthManilha || ctx.partnerSig.Intent == PartnerIntentCover) {
		if s.CurrentHand.Round == 1 || (s.CurrentHand.Round == 2 && ctx.round1Status == 0) {
			if winner < 0 || variant.CardPower(cards[winner], manilha) >= 100 {
				if canFaceDown && weakPower != tableBest {
					return weakest, true
				}
				return weakest, false
			}
		}
	}

	// Se temos carta que empata e isso fecha a mão a nosso favor e não temos vencedor barato, empatar é excelente.
	if winner < 0 && tying >= 0 {
		return tying, false
	}

	if winner >= 0 {
		// Mata com a menor carta que ganha — sempre. Guardar a manilha para a
		// 3ª vaza abrindo mão da 1ª custa caro: quem faz a primeira leva a mão
		// ~72% e ganha o direito de pedir truco (red-team 19/12).
		return winner, false
	}

	// Não pode ganhar nem empatar a favor:
	// Na rodada >= 2, jogar virada esconde nossa carta fraca (e evita revelar o que sobrou).
	if canFaceDown && !(s.CurrentHand.Round == 2 && (tie.wins || tie.draws) && weakPower == tableBest) {
		return weakest, true
	}
	return weakest, false
}

// === Helpers ===

func tableLeadState(s Snapshot) (bestPower int, leadingTeam int, hasCards bool) {
	if len(s.CurrentHand.RoundCards) == 0 {
		return -1, -1, false
	}
	bestPower = -1
	teamCounts := map[int]int{}
	for _, pc := range s.CurrentHand.RoundCards {
		if pc.FaceDown || pc.Card.Rank == "" {
			continue
		}
		p := s.Variant.Normalize().CardPower(pc.Card, s.CurrentHand.Manilha)
		if p > bestPower {
			bestPower = p
			teamCounts = map[int]int{}
		}
		if p == bestPower {
			t := teamForPlayer(s.Players, pc.PlayerID)
			teamCounts[t]++
		}
	}
	if len(teamCounts) == 1 {
		for team := range teamCounts {
			return bestPower, team, true
		}
	}
	return bestPower, -1, true
}

func teamForPlayer(players []Player, playerID int) int {
	for _, p := range players {
		if p.ID == playerID {
			return p.Team
		}
	}
	return -1
}

func weakestCardIndex(cards []Card, variant Variant, manilha Rank) int {
	idx := 0
	best := variant.CardPower(cards[0], manilha)
	for i := 1; i < len(cards); i++ {
		p := variant.CardPower(cards[i], manilha)
		if p < best {
			best = p
			idx = i
		}
	}
	return idx
}

func strongestCardIndex(cards []Card, variant Variant, manilha Rank) int {
	idx := 0
	best := variant.CardPower(cards[0], manilha)
	for i := 1; i < len(cards); i++ {
		p := variant.CardPower(cards[i], manilha)
		if p > best {
			best = p
			idx = i
		}
	}
	return idx
}

func middleCardIndex(cards []Card, variant Variant, manilha Rank) int {
	type pair struct {
		idx   int
		power int
	}
	ordered := make([]pair, 0, len(cards))
	for i, c := range cards {
		ordered = append(ordered, pair{idx: i, power: variant.CardPower(c, manilha)})
	}
	for i := 0; i < len(ordered)-1; i++ {
		for j := i + 1; j < len(ordered); j++ {
			if ordered[j].power < ordered[i].power {
				ordered[i], ordered[j] = ordered[j], ordered[i]
			}
		}
	}
	return ordered[len(ordered)/2].idx
}

func lowestWinningCardIndex(cards []Card, variant Variant, manilha Rank, minPower int) int {
	idx := -1
	best := 1000
	for i, c := range cards {
		p := variant.CardPower(c, manilha)
		if p <= minPower {
			continue
		}
		if p < best {
			best = p
			idx = i
		}
	}
	return idx
}

func tyingCardIndex(cards []Card, variant Variant, manilha Rank, targetPower int) int {
	for i, c := range cards {
		if variant.CardPower(c, manilha) == targetPower {
			return i
		}
	}
	return -1
}
