package truco

import (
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

// teamEffectiveEvaluation combina a força da mão da CPU com o que o parceiro afirmou ter.
func teamEffectiveEvaluation(handQuality float64, strong int, ctx trickContext) (effQuality float64, effStrong int) {
	effQuality = handQuality
	effStrong = strong
	if !ctx.hasPartnerSig {
		return effQuality, effStrong
	}
	switch ctx.partnerSig.Strength {
	case PartnerStrengthManilha:
		effQuality += 3.5
		effStrong++
	case PartnerStrengthStrong:
		effQuality += 2.2
	case PartnerStrengthMedium:
		effQuality += 0.8
	case PartnerStrengthWeak:
		effQuality -= 1.5
		if effQuality < 0 {
			effQuality = 0
		}
	}
	return effQuality, effStrong
}

// DecideCPUAction executa uma heurística refinada de truco para a CPU,
// ciente da variante da partida (manilhas fixas e escada do mineiro).
// Considera qualidade da mão, resultado da 1ª vaza, posição na mesa, quando convém
// jogar virado (carta coberta) e sinais/afirmações do parceiro.
func DecideCPUAction(g *Game, playerID int) CPUAction {
	snap := g.Snapshot(playerID)
	team := g.TeamOfPlayer(playerID)
	cards := g.HandCards(playerID)
	if len(cards) == 0 {
		return CPUAction{Kind: "refuse"}
	}

	variant := snap.Variant.Normalize()
	strong, medium := countStrongCards(cards, variant, snap.CurrentHand.Manilha)
	handQuality := evaluateHand(cards, variant, snap.CurrentHand.Manilha)
	ctx := buildTrickContext(snap, g, playerID, team)

	// === Decisão de Mão de 11 ===
	if snap.CurrentHand.MaoDeOnzePending && snap.CurrentHand.MaoDeOnzeTeam == team {
		totalStrong := strong
		totalQuality := handQuality
		threshold := 3.5
		if snap.NumPlayers == 4 {
			threshold = 6.5
			for _, p := range snap.Players {
				if p.ID != playerID && p.Team == team {
					partnerCards := g.HandCards(p.ID)
					ps, _ := countStrongCards(partnerCards, variant, snap.CurrentHand.Manilha)
					totalStrong += ps
					totalQuality += evaluateHand(partnerCards, variant, snap.CurrentHand.Manilha)
				}
			}
		}
		if ctx.hasPartnerSig && ctx.partnerSig.Intent == PartnerIntentFold && totalStrong == 0 && totalQuality < threshold+1.0 {
			return CPUAction{Kind: "refuse"}
		}
		if totalStrong >= 1 || totalQuality >= threshold {
			return CPUAction{Kind: "accept"}
		}
		return CPUAction{Kind: "refuse"}
	}

	// === Mão de Ferro (11x11 paulista / 10x10 mineiro): cartas no escuro ===
	if snap.CurrentHand.IsMaoDeFerro {
		return CPUAction{Kind: "play", CardIndex: cpuIntn(len(cards))}
	}

	effQuality, effStrong := teamEffectiveEvaluation(handQuality, strong, ctx)

	// === Responder a pedido de truco ===
	if snap.PendingRaiseFor == team {
		if shouldRaiseOnResponse(snap, team, effQuality, effStrong, strong, ctx) {
			return CPUAction{Kind: "raise"}
		}
		if shouldAcceptRaise(snap, team, effQuality, effStrong, strong, medium, ctx) {
			return CPUAction{Kind: "accept"}
		}
		return CPUAction{Kind: "refuse"}
	}

	// === Pedir truco ===
	if g.CanAskTrucoByPlayer(playerID) && shouldAskTruco(snap, team, effQuality, effStrong, strong, ctx) {
		return CPUAction{Kind: "ask_truco"}
	}

	// === Jogar carta ===
	cardIdx, faceDown := chooseCardToPlay(snap, team, cards, ctx)
	if faceDown {
		return CPUAction{Kind: "play_facedown", CardIndex: cardIdx}
	}
	return CPUAction{Kind: "play", CardIndex: cardIdx}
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

// === Decisões de Truco ===

func shouldAcceptRaise(s Snapshot, team int, effQuality float64, effStrong, ownStrong, medium int, ctx trickContext) bool {
	stake := s.CurrentHand.Stake
	level := s.Variant.Normalize().StakeLevel(stake)
	ourWins := s.CurrentHand.TrickWins[team]
	theirWins := s.CurrentHand.TrickWins[1-team]

	// Parceiro pediu para correr/segurar: só aceita se a própria mão for muito forte ou já estiver com vantagem clara
	if ctx.hasPartnerSig && ctx.partnerSig.Intent == PartnerIntentFold {
		if ownStrong >= 2 {
			return true
		}
		if ourWins > theirWins && ownStrong >= 1 && level <= 2 {
			return true
		}
		return false
	}

	// Parceiro afirmou ter manilha ou incentivou truco
	if ctx.hasPartnerSig && ctx.partnerSig.Strength == PartnerStrengthManilha && level <= 2 {
		return true
	}
	if ctx.hasPartnerSig && ctx.partnerSig.Intent == PartnerIntentTruco && level <= 2 && effQuality >= 3.0 {
		return true
	}

	// Parceiro afirmou estar fraco e nós também não temos manilha nem vantagem de vazas.
	// No primeiro pedido da mão isso não é fuga automática: correr de todo
	// truco na 1ª vaza entrega o ponto inicial de graça e transforma o blefe
	// em estratégia dominante (bug reportado em 19/12/2026).
	if ctx.hasPartnerSig && ctx.partnerSig.Strength == PartnerStrengthWeak && ownStrong == 0 && ourWins <= theirWins && level >= 1 {
		return false
	}

	// Sempre aceita com mão combinada muito forte
	if effStrong >= 2 && effQuality >= 6 {
		return true
	}
	// Aceita com 1 manilha (própria ou do parceiro) se a aposta ainda é razoável
	if effStrong >= 1 && level <= 2 {
		return true
	}
	// Aceita se já está vencendo as vazas e a aposta não é absurda
	if ourWins > theirWins && level <= 3 {
		return true
	}
	// Aceita aposta baixa com cartas médias no início
	if level <= 1 && s.CurrentHand.Round <= 2 && (effStrong >= 1 || medium >= 2 || effQuality >= 3.2) {
		return true
	}
	// Primeiro pedido da mão (truco na 1ª vaza): pagar pra ver com frequência
	// razoável mesmo sem manilha. Fugir custa o ponto inicial e, se for a
	// resposta padrão, pedir truco sempre vira estratégia dominante para o
	// adversário. Com mão decente (qualidade >= 1.8, ex.: um 2 ou um 3) aceita;
	// com mão fraca aceita numa fração das vezes — o suficiente para o blefe deixar de ser
	// lucro garantido, sem pagar 3 pontos com lixo sempre.
	// Exceção: se aceitar e perder fecha a partida para eles, mas correr
	// ainda mantém o jogo vivo, o piso não se aplica.
	if level == 0 && s.CurrentHand.Round == 1 {
		variant := s.Variant.Normalize()
		acceptLosesMatch := s.MatchPoints[1-team]+variant.NextStake(stake) >= TargetPoints
		refuseKeepsAlive := s.MatchPoints[1-team]+stake < TargetPoints
		if !(acceptLosesMatch && refuseKeepsAlive) {
			if effQuality >= 1.8 {
				return true
			}
			if cpuFloat64() < 0.30 {
				return true
			}
		}
	}
	// Bluff ocasional: aceita aposta baixa mesmo com mão fraca (evita se parceiro disse estar seco)
	if level <= 1 && (!ctx.hasPartnerSig || ctx.partnerSig.Strength != PartnerStrengthWeak) && cpuFloat64() < 0.30 {
		return true
	}
	return false
}

func shouldRaiseOnResponse(s Snapshot, team int, effQuality float64, effStrong, ownStrong int, ctx trickContext) bool {
	stake := s.CurrentHand.Stake
	level := s.Variant.Normalize().StakeLevel(stake)
	if stake >= 12 {
		return false
	}
	if ctx.hasPartnerSig && ctx.partnerSig.Intent == PartnerIntentFold && ownStrong < 2 {
		return false
	}
	ourWins := s.CurrentHand.TrickWins[team]
	theirWins := s.CurrentHand.TrickWins[1-team]

	// Aumenta com manilhas fortes (próprias ou combinadas com parceiro)
	if effStrong >= 3 && level <= 2 {
		return true
	}
	if effStrong >= 2 && level <= 1 {
		return true
	}
	if ctx.hasPartnerSig && ctx.partnerSig.Strength == PartnerStrengthManilha && ownStrong >= 1 && level <= 2 {
		return true
	}
	// Aumenta se está vencendo e tem mão decente
	if ourWins > theirWins && effQuality >= 4.5 && level <= 2 {
		return true
	}
	return false
}

func shouldAskTruco(s Snapshot, team int, effQuality float64, effStrong, ownStrong int, ctx trickContext) bool {
	stake := s.CurrentHand.Stake
	level := s.Variant.Normalize().StakeLevel(stake)
	if stake >= 12 {
		return false
	}
	if ctx.hasPartnerSig && ctx.partnerSig.Intent == PartnerIntentFold && ownStrong < 2 {
		return false
	}
	ourWins := s.CurrentHand.TrickWins[team]
	theirWins := s.CurrentHand.TrickWins[1-team]

	// Parceiro incentivou truco explicitamente
	if ctx.hasPartnerSig && ctx.partnerSig.Intent == PartnerIntentTruco && level <= 2 && (effQuality >= 3.0 || ctx.partnerSig.Strength >= PartnerStrengthStrong) {
		return true
	}
	// Parceiro afirmou estar fraco: só pede truco se a própria mão carregar sozinha
	if ctx.hasPartnerSig && ctx.partnerSig.Strength == PartnerStrengthWeak && ownStrong < 2 && ourWins <= theirWins {
		return false
	}

	// Pede truco com mão muito forte
	if effStrong >= 3 {
		return true
	}
	// Pede truco com 2 manilhas (próprias ou 1 minha + 1 do parceiro)
	if effStrong >= 2 && level <= 1 {
		return true
	}
	// Pede truco se está vencendo vazas com mão combinada boa
	if ourWins > theirWins && effQuality >= 5.0 && level <= 1 {
		return true
	}
	// Pede truco se fizemos a primeira e temos carta forte + parceiro forte
	if ctx.round1Status == 0 && effQuality >= 5.5 && level == 0 {
		return true
	}
	// Bluff: pede truco com mão fraca às vezes (10% chance), desde que parceiro não tenha pedido calma
	if level == 0 && s.CurrentHand.Round == 1 && (!ctx.hasPartnerSig || ctx.partnerSig.Strength != PartnerStrengthWeak) && cpuFloat64() < 0.10 {
		return true
	}
	return false
}

// === Decisão de Carta e Jogo Virado (Face-Down) ===

// chooseCardToPlay decides which card to play and whether to play it face-down.
// Returns (cardIndex, faceDown).
func chooseCardToPlay(s Snapshot, team int, cards []Card, ctx trickContext) (int, bool) {
	variant := s.Variant.Normalize()
	manilha := s.CurrentHand.Manilha
	canFaceDown := s.CurrentHand.Round >= 2 && !s.CurrentHand.IsMaoDeFerro

	tableBest, leadingTeam, hasTable := tableLeadState(s)
	weakest := weakestCardIndex(cards, variant, manilha)
	strongest := strongestCardIndex(cards, variant, manilha)
	weakPower := variant.CardPower(cards[weakest], manilha)
	strongPower := variant.CardPower(cards[strongest], manilha)

	// Um empate nesta vaza vence a mão inteira se já vencemos a 1ª vaza.
	tieWinsHand := ctx.round1Status == 0 && s.CurrentHand.Round >= 2
	// Precisamos vencer (ou empatar se tieWinsHand) esta vaza para não perder a mão.
	mustWinTrick := s.CurrentHand.Round == 3 || (s.CurrentHand.Round == 2 && (ctx.round1Status == 1 || ctx.round1Status == 2))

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
				canTieToWin := tieWinsHand && strongPower == tableBest
				if !canBeat && !canTieToWin && !ctx.partnerStillToPlay {
					return 0, true
				}
			}
		}
		return 0, false
	}

	// === Sem cartas na mesa (abrindo a vaza) ===
	if !hasTable {
		// Rodada 2 após vencer a 1ª ("fizemos a primeira"):
		// Cenário clássico de jogar virado! Esconde a carta fraca na 2ª vaza para guardar
		// a carta forte para a 3ª (ou deixar o parceiro forte decidir) e induzir blefe/truco.
		if canFaceDown && s.CurrentHand.Round == 2 && ctx.round1Status == 0 {
			partnerHasFirepower := ctx.hasPartnerSig && (ctx.partnerSig.Strength >= PartnerStrengthStrong || ctx.partnerSig.Intent == PartnerIntentFaceDown || ctx.partnerSig.Intent == PartnerIntentCover)
			hasStrongBackup := strongPower >= 9 && weakPower <= 6
			if partnerHasFirepower || (hasStrongBackup && (strongPower >= 100 || cpuFloat64() < 0.65)) {
				return weakest, true
			}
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
			return strongest, false
		}

		// Rodada 1: abertura estratégica
		if s.CurrentHand.Round == 1 && len(cards) >= 3 {
			// Se parceiro disse que está fraco e temos carta forte, tentar fazer a primeira!
			if ctx.hasPartnerSig && ctx.partnerSig.Strength == PartnerStrengthWeak && strongPower >= 9 {
				return middleCardIndex(cards, variant, manilha), false
			}
			r := cpuFloat64()
			if r < 0.12 {
				return strongest, false
			}
			if r < 0.30 {
				return weakest, false
			}
			return middleCardIndex(cards, variant, manilha), false
		}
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
		// - Se parceiro garantiu com manilha (>=100) ou 2/3 com 1ª vaza já ganha: esconde o descarte.
		// - Se parceiro pediu explicitamente para jogar virada.
		if canFaceDown {
			if ctx.remainingAfterMe == 0 {
				return weakest, true
			}
			if tableBest >= 100 || (tableBest >= 9 && ctx.round1Status == 0) {
				return weakest, true
			}
			if ctx.hasPartnerSig && ctx.partnerSig.Intent == PartnerIntentFaceDown {
				return weakest, true
			}
			if weakPower <= 5 && cpuFloat64() < 0.30 {
				return weakest, true
			}
		}
		return weakest, false
	}

	// === Adversário está vencendo (ou empatado) na mesa ===
	// Se fizemos a 1ª vaza, empatar na 2ª ou 3ª já ganha a mão!
	winner := lowestWinningCardIndex(cards, variant, manilha, tableBest)
	tying := -1
	if tieWinsHand {
		tying = tyingCardIndex(cards, variant, manilha, tableBest)
	}

	// Se somos o último a jogar ("pé") e temos carta que vence (ou empata vencendo a mão), usar imediatamente!
	if ctx.remainingAfterMe == 0 {
		if winner >= 0 {
			return winner, false
		}
		if tying >= 0 {
			return tying, false
		}
		// Não consegue vencer nem empatar: joga virada na rodada >= 2 para não entregar informação.
		if canFaceDown {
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
				if canFaceDown {
					return weakest, true
				}
				return weakest, false
			}
		}
	}

	// Se temos carta que empata e isso fecha a mão (fizemos a 1ª) e não temos vencedor barato, empatar é excelente.
	if winner < 0 && tying >= 0 {
		return tying, false
	}

	if winner >= 0 {
		winPower := variant.CardPower(cards[winner], manilha)
		// Na rodada 2, se já fizemos a 1ª vaza e precisamos gastar uma manilha alta contra
		// adversário que ainda joga depois, às vezes vale esconder a fraca virada para dominar a 3ª.
		if canFaceDown && s.CurrentHand.Round == 2 && ctx.round1Status == 0 && ctx.opponentStillToPlay && winPower >= 103 && weakPower <= 6 {
			if ctx.hasPartnerSig && ctx.partnerSig.Intent == PartnerIntentFaceDown {
				return weakest, true
			}
		}
		// Rodada 1: evitar gastar manilha logo de cara se ainda temos opções (30% de chance)
		if winPower >= 100 && s.CurrentHand.Round == 1 && !mustWinTrick && len(cards) > 1 {
			if cpuFloat64() < 0.30 {
				return weakest, false
			}
		}
		return winner, false
	}

	// Não pode ganhar nem empatar para vencer:
	// Na rodada >= 2, jogar virada esconde nossa carta fraca (e evita revelar o que sobrou).
	if canFaceDown {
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
