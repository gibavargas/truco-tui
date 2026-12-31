package truco

import "math"

// Temperamento e memória da CPU.
//
// A IA não tem uma personalidade única nem probabilidades fixas: cada CPU
// sorteia, no começo da partida, um temperamento estável (agressão, blefe,
// sangue frio, confiança na fala alheia) e lê a mesa conforme o jogo acontece
// — quantas vezes o adversário pediu truco na primeira vaza com mão fraca,
// quantas vezes correu, o que cada jogador afirmou no chat e se a afirmação
// bateu com as cartas reveladas no fim da mão. As decisões saem de um valor
// esperado em pontos, com o ruído ("hesitação") e a tolerância ao risco do
// próprio temperamento.

const (
	credibilityDefault = 0.6
	credibilityAlpha   = 0.35
	// Priors de Laplace das leituras: antes de observar, assume-se que um
	// terço dos pedidos de truco na 1ª vaza é blefe e que o adversário corre
	// de 25% dos pedidos (quem corre de truco na 1ª vaza é minoria) — peso de
	// 3 e 4 observações, respectivamente.
	askBluffPrior   = 1.0 / 3.0
	askBluffPseudoK = 3.0
	foldPrior       = 0.30
	foldPseudoK     = 5.0
)

// cpuMind é o temperamento de um assento CPU na partida.
type cpuMind struct {
	profile         CPUProfile // perfil concreto sorteado/definido para este assento
	aggression      float64    // 0..1 — disposição a pedir/aumentar com mão média
	bluff           float64 // 0..1 — disposição a blefar quando a conta fecha
	nerve           float64 // 0..1 — quanto paga aposta alta sem manilha
	trust           float64 // 0..1 — peso da fala alheia antes de ter histórico
	lostStreak      int
	wonStreak       int
	momentum        float64 // −1..1 — reação a derrotas/vitórias seguidas
	bluffCaughtHand int     // número da mão em que o último blefe foi pago e perdido
	bluffCaught     int
}

// askRecord guarda um pedido de truco feito na mão para conferir, na
// revelação, se era blefe.
type askRecord struct {
	Round int
	Level int
}

// teamRead é o que a mesa já mostrou sobre um time ao longo da partida.
type teamRead struct {
	firstAsks      int
	firstAskBluffs int
	faced          int // respondeu a um pedido (aceitou, aumentou ou correu)
	folds          int // ... e correu
}

func (r teamRead) bluffRate() float64 {
	return (float64(r.firstAskBluffs) + askBluffPrior*askBluffPseudoK) / (float64(r.firstAsks) + askBluffPseudoK)
}

func (r teamRead) foldRate() float64 {
	return (float64(r.folds) + foldPrior*foldPseudoK) / (float64(r.faced) + foldPseudoK)
}

// TableTalk é uma afirmação/ordem dada no chat por um jogador (humano ou CPU)
// durante uma mão. Parceiro e adversários leem de formas diferentes.
type TableTalk struct {
	PlayerID int
	Strength PartnerStrength
	Intent   PartnerIntent
	Hand     int
	Round    int
	Text     string
}

// mindLocked devolve o temperamento do assento (criando na primeira decisão).
// Chamador segura g.mu.
func (g *Game) mindLocked(playerID int) *cpuMind {
	if g.minds == nil {
		g.minds = map[int]*cpuMind{}
	}
	m, ok := g.minds[playerID]
	if !ok {
		prof := g.cpuProfile.Normalize()
		if prof == CPUProfileAleatorio {
			prof = randomCPUProfile()
		}
		switch prof {
		case CPUProfilePrudente:
			m = &cpuMind{
				profile:    CPUProfilePrudente,
				aggression: 0.18 + 0.10*cpuFloat64(),
				bluff:      0.04 + 0.06*cpuFloat64(),
				nerve:      0.20 + 0.12*cpuFloat64(),
				trust:      0.40 + 0.30*cpuFloat64(),
			}
		case CPUProfileMalandro:
			m = &cpuMind{
				profile:    CPUProfileMalandro,
				aggression: 0.68 + 0.17*cpuFloat64(),
				bluff:      0.55 + 0.20*cpuFloat64(),
				nerve:      0.65 + 0.20*cpuFloat64(),
				trust:      0.20 + 0.30*cpuFloat64(),
			}
		case CPUProfileMestre:
			m = &cpuMind{
				profile:    CPUProfileMestre,
				aggression: 0.48 + 0.12*cpuFloat64(),
				bluff:      0.24 + 0.14*cpuFloat64(),
				nerve:      0.55 + 0.15*cpuFloat64(),
				trust:      0.25 + 0.25*cpuFloat64(),
			}
		default: // CPUProfileEquilibrado — preserves exact historical defaults
			m = &cpuMind{
				profile:    CPUProfileEquilibrado,
				aggression: 0.25 + 0.55*cpuFloat64(),
				bluff:      0.15 + 0.60*cpuFloat64(),
				nerve:      0.25 + 0.60*cpuFloat64(),
				trust:      0.30 + 0.50*cpuFloat64(),
			}
		}
		g.minds[playerID] = m
	}
	return m
}

// cpuMindFor devolve uma cópia do temperamento do assento (uso interno do pacote).
func (g *Game) cpuMindFor(playerID int) cpuMind {
	g.mu.Lock()
	defer g.mu.Unlock()
	return *g.mindLocked(playerID)
}

func (g *Game) readLocked(team int) *teamRead {
	if g.reads == nil {
		g.reads = map[int]*teamRead{}
	}
	r, ok := g.reads[team]
	if !ok {
		r = &teamRead{}
		g.reads[team] = r
	}
	return r
}

func (g *Game) credibilityLocked(playerID int) float64 {
	if g.cred == nil {
		g.cred = map[int]float64{}
	}
	if c, ok := g.cred[playerID]; ok {
		return c
	}
	// sem histórico, a fala vale um pouco (benefício da dúvida): peso 0.2 na
	// leitura — 0.5 neutro faria o chat inteiro não contar nas primeiras mãos
	return credibilityDefault
}

// CredibilityOf devolve o quanto as afirmações no chat do assento bateram
// com as cartas reveladas (0 = sempre mentiu, 1 = sempre falou a verdade,
// 0.5 = sem histórico).
func (g *Game) CredibilityOf(playerID int) float64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.credibilityLocked(playerID)
}

// ObserveTableTalk registra uma mensagem de chat de qualquer assento para a
// IA ler (parceiro lê como sinal; adversário lê como leitura não confiável).
// Devolve true se a mensagem continha força/intenção reconhecível.
func (g *Game) ObserveTableTalk(playerID int, text string) bool {
	parsed := ParsePartnerMessage(text, false)
	if !parsed.Matched || (parsed.Strength == PartnerStrengthUnknown && parsed.Intent == PartnerIntentNone) {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.recordTalkLocked(playerID, parsed.Strength, parsed.Intent, text)
	return true
}

// recordTalkLocked guarda a última fala do assento na mão atual.
func (g *Game) recordTalkLocked(playerID int, strength PartnerStrength, intent PartnerIntent, text string) {
	if g.talk == nil {
		g.talk = map[int]TableTalk{}
	}
	prev := g.talk[playerID]
	sig := TableTalk{PlayerID: playerID, Strength: strength, Intent: intent, Hand: g.handCount, Round: g.hand.Round, Text: text}
	if sig.Hand == prev.Hand {
		if sig.Strength == PartnerStrengthUnknown {
			sig.Strength = prev.Strength
		}
		if sig.Intent == PartnerIntentNone {
			sig.Intent = prev.Intent
		}
	}
	g.talk[playerID] = sig
}

// talkScoreLocked resume, para o time adversário, o que os adversários
// afirmaram na mão: +1 = "estou forte", −1 = "estou fraco", ponderado pela
// credibilidade de quem falou (fala de quem sempre mente é lida ao contrário).
func (g *Game) talkScoreLocked(team int) float64 {
	score := 0.0
	for pid, t := range g.talk {
		if t.Hand != g.handCount {
			continue
		}
		pi := g.playerIndexByIDLocked(pid)
		if pi < 0 || g.players[pi].Team != team {
			continue
		}
		cred := g.credibilityLocked(pid)
		weight := 2*cred - 1
		switch t.Strength {
		case PartnerStrengthManilha:
			score += 1.0 * weight
		case PartnerStrengthStrong:
			score += 0.8 * weight
		case PartnerStrengthMedium:
			score += 0.25 * weight
		case PartnerStrengthWeak:
			score -= 0.8 * weight
		}
		if t.Strength == PartnerStrengthUnknown {
			switch t.Intent {
			case PartnerIntentTruco, PartnerIntentFold, PartnerIntentCover:
				// "truco!", "corre!", "deixa comigo": bravata = afirmação de força
				score += 0.5 * weight
			}
		}
	}
	return clamp(score, -1.5, 1.5)
}

// verifyTalkAndAsksLocked roda no fechamento da mão com as cartas reveladas:
// confere os pedidos de truco (blefe?) e as falas do chat (mentira?) e
// atualiza as leituras da mesa.
func (g *Game) verifyTalkAndAsksLocked() {
	reveal := g.handReveal
	if len(reveal.InitialHands) == 0 {
		return
	}
	variant := g.variant.Normalize()
	strongOf := func(pid int) (int, float64) {
		pi := g.playerIndexByIDLocked(pid)
		if pi < 0 || pi >= len(reveal.InitialHands) {
			return 0, 0
		}
		cards := reveal.InitialHands[pi]
		s, _ := countStrongCards(cards, variant, reveal.Manilha)
		return s, evaluateHand(cards, variant, reveal.Manilha)
	}
	if g.asksThisHand != nil {
		for pid, rec := range g.asksThisHand {
			pi := g.playerIndexByIDLocked(pid)
			if pi < 0 {
				continue
			}
			s, q := strongOf(pid)
			weak := s == 0 && q < 2.5
			if rec.Round == 1 && rec.Level == 0 {
				r := g.readLocked(g.players[pi].Team)
				r.firstAsks++
				if weak {
					r.firstAskBluffs++
					// blefe pego: o image do blefador fica marcado por umas mãos
					if m, ok := g.minds[pid]; ok && g.hand.WinnerTeam != g.players[pi].Team {
						m.bluffCaughtHand = g.handCount
						m.bluffCaught++
					}
				}
			}
		}
		g.asksThisHand = nil
	}
	for pid, t := range g.talk {
		if t.Hand != g.handCount {
			continue
		}
		s, q := strongOf(pid)
		var truthful float64
		switch t.Strength {
		case PartnerStrengthManilha, PartnerStrengthStrong:
			truthful = b2f(s >= 1 || q >= 4.2)
		case PartnerStrengthMedium:
			truthful = b2f(q >= 1.5 && q < 4.6 && s <= 1)
		case PartnerStrengthWeak:
			truthful = b2f(s == 0 && q < 3.0)
		default:
			continue
		}
		prev := g.credibilityLocked(pid)
		if g.cred == nil {
			g.cred = map[int]float64{}
		}
		g.cred[pid] = clamp(prev+(truthful-prev)*credibilityAlpha, 0.02, 0.98)
	}
	g.talk = map[int]TableTalk{}
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func sigmoid(x float64) float64 {
	return 1 / (1 + math.Exp(-x))
}

// winProb estima a chance de levar a mão a partir da qualidade (0..~13).
// Calibrada por simulação (ver calibrate_win_prob_test.go): mão mediana ≈ 50%.
func winProb(q float64) float64 {
	return sigmoid((q - 3.2) / 1.9)
}

// hesitation é o ruído de decisão ("hesitação humana"): aproximação de uma
// normal centrada em 0 com desvio-padrão ~scale.
func hesitation(scale float64) float64 {
	if scale <= 0 {
		return 0
	}
	return (cpuFloat64() + cpuFloat64() + cpuFloat64() - 1.5) * 1.63 * scale
}

// noteHandResultLocked ajusta o momento (sequência de derrotas/vitórias).
func (g *Game) noteHandResultLocked() {
	for _, m := range g.minds {
		m.momentum *= 0.5
	}
	if g.hand.WinnerTeam < 0 {
		return
	}
	for pid, m := range g.minds {
		pi := g.playerIndexByIDLocked(pid)
		if pi < 0 {
			continue
		}
		if g.players[pi].Team == g.hand.WinnerTeam {
			m.wonStreak++
			m.lostStreak = 0
			m.momentum = clamp(m.momentum+0.25, -1, 1)
		} else {
			m.lostStreak++
			m.wonStreak = 0
			m.momentum = clamp(m.momentum-0.25, -1, 1)
		}
	}
}

// weaknessRead lê as cartas que o time adversário já mostrou na mão:
// +1 = parece fraco (escondeu carta, abriu com lixo), −1 = parece forte.
func weaknessRead(snap Snapshot, oppTeam int, variant Variant) float64 {
	read := 0.0
	seen := 0
	plays := append([]PlayedCard{}, snap.CurrentHand.RoundCards...)
	for _, pile := range snap.TrickPiles {
		plays = append(plays, pile.Cards...)
	}
	for k, pc := range plays {
		if teamForPlayer(snap.Players, pc.PlayerID) != oppTeam {
			continue
		}
		seen++
		isLead := k == 0 || (k >= snap.NumPlayers && (k%snap.NumPlayers) == 0)
		if pc.FaceDown {
			if isLead {
				read += 0.35
			} else {
				read += 0.15
			}
			continue
		}
		if pc.Card == (Card{}) {
			continue
		}
		p := variant.CardPower(pc.Card, snap.CurrentHand.Manilha)
		switch {
		case p >= 100:
			read -= 0.45
		case p >= 9:
			read -= 0.3
		case p <= 5:
			read += 0.2
		}
	}
	if seen == 0 {
		return 0
	}
	return clamp(read/math.Sqrt(float64(seen)), -1, 1)
}
