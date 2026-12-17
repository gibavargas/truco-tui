package truco

import (
	"context"
	"errors"
	"fmt"
	randv2 "math/rand/v2"
	"sort"
	"strings"
	"sync"
)

const (
	TargetPoints = 12
)

// Player representa um jogador humano ou CPU.
type Player struct {
	ID             int
	Name           string
	CPU            bool
	ProvisionalCPU bool
	Team           int
	Hand           []Card
	Score          int
}

// PlayedCard mantém o histórico da vazA atual.
type PlayedCard struct {
	PlayerID int
	Card     Card
	FaceDown bool
}

// TrickPile mantém o monte de uma vaza já resolvida.
type TrickPile struct {
	Winner int
	Team   int
	Round  int
	Cards  []PlayedCard
}

// HandState mantém o estado da mão atual.
type HandState struct {
	Vira             Card
	Manilha          Rank
	Stake            int
	TrucoByTeam      int // -1 quando não existe pedido pendente
	RaiseRequester   int // jogador que pediu truco; -1 quando não há
	TurnBeforeRaise  int // jogador que tinha a vez antes da cadeia de truco; -1 quando não há
	Dealer           int
	Turn             int
	Round            int
	RoundStart       int
	RoundCards       []PlayedCard
	TrickResults     []int // team id ou -1 para empate
	TrickWins        map[int]int
	WinnerTeam       int
	Finished         bool
	PendingRaiseFor  int  // time que precisa responder, -1 quando não há
	IsMaoDeOnze      bool `json:"IsMaoDeOnze,omitempty"`      // true quando exatamente um time tem 11 pontos
	IsMaoDeFerro     bool `json:"IsMaoDeFerro,omitempty"`     // true quando ambos os times têm 11 pontos (cartas no escuro)
	MaoDeOnzeTeam    int  `json:"MaoDeOnzeTeam"`              // time com 11 pontos na Mão de 11; -1 caso contrário
	MaoDeOnzePending bool `json:"MaoDeOnzePending,omitempty"` // true enquanto o time da Mão de 11 decide se joga (3 pts) ou corre (1 pt)
}

// Snapshot fornece uma visão pronta para renderização na TUI.
type Snapshot struct {
	Players          []Player
	NumPlayers       int
	CurrentHand      HandState
	LastTrickCards   []PlayedCard
	TrickPiles       []TrickPile
	MatchPoints      map[int]int
	TurnPlayer       int
	CurrentTeamTurn  int
	Logs             []string
	WinnerTeam       int
	MatchFinished    bool
	CanAskTruco      bool
	PendingRaiseFor  int
	PendingRaiseBy   int
	PendingRaiseTo   int
	CurrentPlayerIdx int
	LastTrickSeq     int
	LastTrickTeam    int
	LastTrickWinner  int
	LastTrickTie     bool
	LastTrickRound   int
	HandAudit        *HandAudit `json:"HandAudit,omitempty"`
	LastHandAudit    *HandAudit `json:"LastHandAudit,omitempty"`
}

// Game concentra regras e sincronização para partida local/offline.
type Game struct {
	mu sync.Mutex

	rng            *randv2.Rand
	mixer          *EntropyMixer
	deterministic  bool
	handCount      int
	entropySources []string
	players        []Player
	numPlayers int
	points     map[int]int

	hand          HandState
	handAudit     HandAudit
	handReveal    HandReveal
	lastHandAudit *HandAudit
	logs          []string

	winnerTeam int
	ended      bool

	lastTrickSeq    int
	lastTrickTeam   int
	lastTrickWinner int
	lastTrickTie    bool
	lastTrickRound  int
	lastTrickCards        []PlayedCard
	trickPiles            []TrickPile
	partnerSignals        map[int]PartnerSignal
	partnerQuestionsAsked map[int]string
}

func NewGame(playerNames []string, cpuFlags []bool) (*Game, error) {
	rng, sources, err := newSecureRNGWithSources(defaultMixer)
	if err != nil {
		return nil, fmt.Errorf("falha ao inicializar RNG seguro: %w", err)
	}
	return newGameWithRNG(playerNames, cpuFlags, rng, defaultMixer, sources, false)
}

func NewGameWithSeed(playerNames []string, cpuFlags []bool, seedLo, seedHi uint64) (*Game, error) {
	return newGameWithRNG(playerNames, cpuFlags, randv2.New(randv2.NewPCG(seedLo, seedHi)), nil, []string{"seed-determinístico"}, true)
}

func newGameWithRNG(playerNames []string, cpuFlags []bool, rng *randv2.Rand, mixer *EntropyMixer, sources []string, deterministic bool) (*Game, error) {
	if len(playerNames) != 2 && len(playerNames) != 4 {
		return nil, fmt.Errorf("quantidade de jogadores inválida: %d", len(playerNames))
	}
	if len(playerNames) != len(cpuFlags) {
		return nil, errors.New("playerNames e cpuFlags devem ter o mesmo tamanho")
	}

	g := &Game{
		rng:             rng,
		mixer:           mixer,
		deterministic:   deterministic,
		entropySources:  sources,
		numPlayers:      len(playerNames),
		points:          map[int]int{0: 0, 1: 0},
		winnerTeam:      -1,
		lastTrickTeam:   -1,
		lastTrickWinner: -1,
	}

	for i := range playerNames {
		team := i % 2
		g.players = append(g.players, Player{
			ID:             i,
			Name:           playerNames[i],
			CPU:            cpuFlags[i],
			ProvisionalCPU: false,
			Team:           team,
		})
	}
	g.startHandLocked(0)
	return g, nil
}

func NewGameFromSnapshot(s Snapshot) (*Game, error) {
	if s.NumPlayers != 2 && s.NumPlayers != 4 {
		return nil, fmt.Errorf("quantidade de jogadores inválida: %d", s.NumPlayers)
	}
	if len(s.Players) != s.NumPlayers {
		return nil, errors.New("snapshot inválido: jogadores inconsistentes")
	}
	rng, sources, err := newSecureRNGWithSources(defaultMixer)
	if err != nil {
		return nil, fmt.Errorf("falha ao inicializar RNG seguro: %w", err)
	}
	g := &Game{
		rng:             rng,
		mixer:           defaultMixer,
		entropySources:  sources,
		numPlayers:      s.NumPlayers,
		players:         make([]Player, len(s.Players)),
		points:          map[int]int{0: 0, 1: 0},
		winnerTeam:      s.WinnerTeam,
		ended:           s.MatchFinished,
		lastTrickSeq:    s.LastTrickSeq,
		lastTrickTeam:   s.LastTrickTeam,
		lastTrickWinner: s.LastTrickWinner,
		lastTrickTie:    s.LastTrickTie,
		lastTrickRound:  s.LastTrickRound,
		trickPiles:      append([]TrickPile(nil), s.TrickPiles...),
	}
	copy(g.players, s.Players)
	playedThisRound := make(map[int]bool, len(s.CurrentHand.RoundCards))
	for _, rc := range s.CurrentHand.RoundCards {
		playedThisRound[rc.PlayerID] = true
	}
	allValidHands := len(g.players) > 0
	totalCards := 0
	for i := range g.players {
		g.players[i].ID = i
		g.players[i].Hand = append([]Card(nil), s.Players[i].Hand...)
		totalCards += len(g.players[i].Hand)
		if len(g.players[i].Hand) == 0 {
			// Na 3ª vaza (2 vazas já concluídas), quem já jogou sua última carta
			// na mesa tem legitimamente 0 cartas na mão.
			if !(len(s.CurrentHand.TrickResults) >= 2 && playedThisRound[i]) {
				allValidHands = false
			}
			continue
		}
		for _, c := range g.players[i].Hand {
			if c.Rank == "" || c.Suit == "" {
				allValidHands = false
				break
			}
		}
	}
	if totalCards == 0 && len(s.CurrentHand.RoundCards) == 0 {
		allValidHands = false
	}
	g.hand = s.CurrentHand
	g.hand.RoundCards = append([]PlayedCard(nil), s.CurrentHand.RoundCards...)
	g.hand.TrickResults = append([]int(nil), s.CurrentHand.TrickResults...)
	if s.CurrentHand.TrickWins != nil {
		g.hand.TrickWins = make(map[int]int, len(s.CurrentHand.TrickWins))
		for k, v := range s.CurrentHand.TrickWins {
			g.hand.TrickWins[k] = v
		}
	}
	g.lastTrickCards = append([]PlayedCard(nil), s.LastTrickCards...)
	if s.HandAudit != nil {
		g.handAudit = *CloneHandAudit(s.HandAudit)
		if g.handCount == 0 && g.handAudit.HandNumber > 0 {
			g.handCount = g.handAudit.HandNumber
		}
	}
	if s.LastHandAudit != nil {
		g.lastHandAudit = CloneHandAudit(s.LastHandAudit)
		if g.handCount == 0 && g.lastHandAudit.HandNumber > 0 {
			g.handCount = g.lastHandAudit.HandNumber
		}
	}
	g.logs = append([]string(nil), s.Logs...)
	if s.MatchPoints != nil {
		g.points[0] = s.MatchPoints[0]
		g.points[1] = s.MatchPoints[1]
	}
	// Failover anti-cheat: se o snapshot de recuperação veio sem mãos válidas
	// (redatado ou Mão de Ferro mascarada) e a mão não terminou, distribui nova
	// mão preservando o placar da partida.
	if !allValidHands && !g.ended && !g.hand.Finished {
		g.startHandLocked(g.hand.Dealer)
	}
	return g, nil
}

func newSecureRNGWithSources(mixer *EntropyMixer) (*randv2.Rand, []string, error) {
	if mixer == nil {
		mixer = defaultMixer
	}
	return mixer.NewMixedRNG(context.Background())
}

func (g *Game) addLogLocked(msg string) {
	g.logs = append(g.logs, msg)
	if len(g.logs) > 120 {
		g.logs = g.logs[len(g.logs)-120:]
	}
}

func (g *Game) StartNewHand() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ended {
		return
	}
	dealer := (g.hand.Dealer + 1) % g.numPlayers
	g.startHandLocked(dealer)
}

func (g *Game) startHandLocked(dealer int) {
	if !g.deterministic && g.handCount > 0 {
		if rng, sources, err := newSecureRNGWithSources(g.mixer); err == nil {
			g.rng = rng
			g.entropySources = sources
		}
	}
	g.handCount++

	deck := NewDeck()
	deck.Shuffle(g.rng)
	g.trickPiles = nil
	g.partnerSignals = map[int]PartnerSignal{}
	g.partnerQuestionsAsked = map[int]string{}

	for i := range g.players {
		g.players[i].Hand = g.players[i].Hand[:0]
	}
	for c := 0; c < 3; c++ {
		for i := 0; i < g.numPlayers; i++ {
			card, ok := deck.Draw()
			if !ok {
				panic("baralho sem cartas durante distribuição")
			}
			g.players[i].Hand = append(g.players[i].Hand, card)
		}
	}
	for i := range g.players {
		sort.Slice(g.players[i].Hand, func(a, b int) bool {
			return normalPower[g.players[i].Hand[a].Rank] > normalPower[g.players[i].Hand[b].Rank]
		})
	}

	vira, ok := deck.Draw()
	if !ok {
		panic("não foi possível revelar a vira")
	}

	start := (dealer + 1) % g.numPlayers
	isMaoDeFerro := g.points[0] == TargetPoints-1 && g.points[1] == TargetPoints-1
	isMaoDeOnze := !isMaoDeFerro && (g.points[0] == TargetPoints-1 || g.points[1] == TargetPoints-1)
	maoDeOnzeTeam := -1
	turn := start
	if isMaoDeOnze {
		if g.points[0] == TargetPoints-1 {
			maoDeOnzeTeam = 0
		} else {
			maoDeOnzeTeam = 1
		}
		turn = g.nextResponderByTeamLocked(dealer, maoDeOnzeTeam)
	}

	g.hand = HandState{
		Vira:             vira,
		Manilha:          NextRank(vira.Rank),
		Stake:            1,
		TrucoByTeam:      -1,
		RaiseRequester:   -1,
		TurnBeforeRaise:  -1,
		Dealer:           dealer,
		Turn:             turn,
		Round:            1,
		RoundStart:       start,
		RoundCards:       []PlayedCard{},
		TrickResults:     []int{},
		TrickWins:        map[int]int{0: 0, 1: 0},
		WinnerTeam:       -1,
		Finished:         false,
		PendingRaiseFor:  -1,
		IsMaoDeOnze:      isMaoDeOnze,
		IsMaoDeFerro:     isMaoDeFerro,
		MaoDeOnzeTeam:    maoDeOnzeTeam,
		MaoDeOnzePending: isMaoDeOnze,
	}
	g.handAudit, g.handReveal = newHandAudit(g.handCount, dealer, vira, g.hand.Manilha, g.players)
	if len(g.entropySources) > 0 {
		g.addLogLocked(fmt.Sprintf("Entropia: ChaCha8+HKDF-SHA256 (%s).", strings.Join(g.entropySources, ", ")))
	}
	g.addLogLocked(fmt.Sprintf("Nova mão: vira %s, manilha %s.", g.hand.Vira, g.hand.Manilha))
	if isMaoDeFerro {
		g.addLogLocked("Mão de Ferro (11 x 11)! Cartas no escuro — pedir truco resulta em derrota automática.")
	} else if isMaoDeOnze {
		g.addLogLocked(fmt.Sprintf("Mão de 11 para o time %d! Aceite para jogar valendo 3 pontos ou corra (adversário ganha 1 ponto).", maoDeOnzeTeam+1))
	}
}

func (g *Game) nextSeatLocked(current int) int {
	return (current + 1) % g.numPlayers
}

func (g *Game) nextResponderByTeamLocked(fromPlayerID, team int) int {
	firstOnTeam := fromPlayerID
	seat := fromPlayerID
	for i := 0; i < g.numPlayers; i++ {
		seat = g.nextSeatLocked(seat)
		pi := g.playerIndexByIDLocked(seat)
		if pi < 0 || g.players[pi].Team != team {
			continue
		}
		if firstOnTeam == fromPlayerID {
			firstOnTeam = seat
		}
		if !g.players[pi].CPU {
			return seat
		}
	}
	return firstOnTeam
}

func (g *Game) playerIndexByIDLocked(id int) int {
	for i := range g.players {
		if g.players[i].ID == id {
			return i
		}
	}
	return -1
}

func (g *Game) PlayCard(playerID, handIndex int) error {
	return g.playCard(playerID, handIndex, false)
}

func (g *Game) PlayCardFaceDown(playerID, handIndex int) error {
	return g.playCard(playerID, handIndex, true)
}

func (g *Game) playCard(playerID, handIndex int, faceDown bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.ended {
		return errors.New("partida já terminou")
	}
	if g.hand.Finished {
		return errors.New("mão já finalizada")
	}
	if g.hand.MaoDeOnzePending {
		return errors.New("decisão da mão de 11 pendente")
	}
	if g.hand.PendingRaiseFor != -1 {
		return errors.New("existe um pedido de truco pendente")
	}
	if g.hand.Turn != playerID {
		return errors.New("não é a vez do jogador")
	}

	pi := g.playerIndexByIDLocked(playerID)
	if pi < 0 {
		return errors.New("jogador inválido")
	}
	if handIndex < 0 || handIndex >= len(g.players[pi].Hand) {
		return errors.New("índice de carta inválido")
	}
	if faceDown && g.hand.IsMaoDeFerro {
		return errors.New("carta virada não é permitida na Mão de Ferro")
	}
	if faceDown && g.hand.Round < 2 {
		return errors.New("carta virada só é permitida a partir da segunda vaza")
	}

	card := g.players[pi].Hand[handIndex]
	if g.hand.Round == 1 && len(g.hand.RoundCards) == 0 {
		g.lastTrickCards = nil
	}
	g.players[pi].Hand = append(g.players[pi].Hand[:handIndex], g.players[pi].Hand[handIndex+1:]...)
	g.hand.RoundCards = append(g.hand.RoundCards, PlayedCard{PlayerID: playerID, Card: card, FaceDown: faceDown})
	if faceDown {
		g.addLogLocked(fmt.Sprintf("%s jogou carta virada.", g.players[pi].Name))
	} else {
		g.addLogLocked(fmt.Sprintf("%s jogou %s.", g.players[pi].Name, card))
	}

	if len(g.hand.RoundCards) < g.numPlayers {
		g.hand.Turn = g.nextSeatLocked(g.hand.Turn)
		return nil
	}

	g.resolveTrickLocked()
	g.checkHandEndLocked()

	if g.hand.Finished {
		g.finishHandLocked()
	}
	return nil
}

func effectivePlayedPower(pc PlayedCard, manilha Rank) int {
	if pc.FaceDown {
		return 0
	}
	return CardPower(pc.Card, manilha)
}

func (g *Game) resolveTrickLocked() {
	roundNum := g.hand.Round
	g.lastTrickCards = append([]PlayedCard(nil), g.hand.RoundCards...)
	best := g.hand.RoundCards[0]
	bestPower := effectivePlayedPower(best, g.hand.Manilha)
	bestIdx := g.playerIndexByIDLocked(best.PlayerID)
	bestTeam := -1
	if bestIdx >= 0 {
		bestTeam = g.players[bestIdx].Team
	}
	isTie := false

	for i := 1; i < len(g.hand.RoundCards); i++ {
		rc := g.hand.RoundCards[i]
		p := effectivePlayedPower(rc, g.hand.Manilha)
		rcIdx := g.playerIndexByIDLocked(rc.PlayerID)
		rcTeam := -1
		if rcIdx >= 0 {
			rcTeam = g.players[rcIdx].Team
		}
		if p > bestPower {
			best = rc
			bestPower = p
			bestTeam = rcTeam
			isTie = false
		} else if p == bestPower && rcTeam != bestTeam {
			isTie = true
		}
	}

	result := -1
	if !isTie {
		winnerIdx := g.playerIndexByIDLocked(best.PlayerID)
		team := g.players[winnerIdx].Team
		g.hand.TrickWins[team]++
		result = team
		g.lastTrickTeam = team
		g.lastTrickWinner = best.PlayerID
		g.lastTrickTie = false
		g.lastTrickRound = roundNum
		g.lastTrickSeq++
		g.trickPiles = append(g.trickPiles, TrickPile{
			Winner: best.PlayerID,
			Team:   team,
			Round:  roundNum,
			Cards:  append([]PlayedCard(nil), g.hand.RoundCards...),
		})
		g.hand.RoundStart = best.PlayerID
		g.hand.Turn = best.PlayerID
		g.addLogLocked(fmt.Sprintf("Vaza %d: %s venceu.", g.hand.Round, g.players[winnerIdx].Name))
	} else {
		g.lastTrickTeam = -1
		g.lastTrickWinner = -1
		g.lastTrickTie = true
		g.lastTrickRound = roundNum
		g.lastTrickSeq++
		g.addLogLocked(fmt.Sprintf("Vaza %d empatou.", g.hand.Round))
		g.hand.Turn = g.hand.RoundStart
	}

	g.hand.TrickResults = append(g.hand.TrickResults, result)
	g.hand.Round++
	g.hand.RoundCards = g.hand.RoundCards[:0]
}

func (g *Game) checkHandEndLocked() {
	if g.hand.TrickWins[0] >= 2 {
		g.hand.WinnerTeam = 0
		g.hand.Finished = true
		return
	}
	if g.hand.TrickWins[1] >= 2 {
		g.hand.WinnerTeam = 1
		g.hand.Finished = true
		return
	}

	results := g.hand.TrickResults
	if len(results) == 2 {
		if results[0] == -1 && results[1] != -1 {
			g.hand.WinnerTeam = results[1]
			g.hand.Finished = true
			return
		}
		if results[0] != -1 && results[1] == -1 {
			g.hand.WinnerTeam = results[0]
			g.hand.Finished = true
			return
		}
	}

	if len(results) >= 3 {
		if g.hand.TrickWins[0] > g.hand.TrickWins[1] {
			g.hand.WinnerTeam = 0
		} else if g.hand.TrickWins[1] > g.hand.TrickWins[0] {
			g.hand.WinnerTeam = 1
		} else {
			firstNonTie := -1
			for _, r := range results {
				if r != -1 {
					firstNonTie = r
					break
				}
			}
			if firstNonTie != -1 {
				g.hand.WinnerTeam = firstNonTie
			} else {
				// Regra oficial do Truco Paulista: 3 vazas empatadas cancelam a mão (ninguém pontua).
				g.hand.WinnerTeam = -1
			}
		}
		g.hand.Finished = true
	}
}

func (g *Game) finalizeHandAuditLocked() {
	// Fecha e preserva a auditoria revelável da mão concluída para verificação pós-quântica pelos clientes.
	if g.handAudit.Commitment != "" {
		completed := CloneHandAudit(&g.handAudit)
		rev := g.handReveal
		rev.InitialHands = cloneInitialHands(g.handReveal.InitialHands)
		var played []PlayedCard
		for _, pile := range g.trickPiles {
			for _, pc := range pile.Cards {
				if pc.FaceDown {
					pc.Card = Card{}
				}
				played = append(played, pc)
			}
		}
		for _, pc := range g.hand.RoundCards {
			if pc.FaceDown {
				pc.Card = Card{}
			}
			played = append(played, pc)
		}
		rev.PlayedCards = played
		completed.Reveal = &rev
		g.lastHandAudit = completed
	}
}

func (g *Game) finishHandLocked() {
	team := g.hand.WinnerTeam
	if team < 0 {
		g.addLogLocked(fmt.Sprintf("Mão encerrada empatada (3 vazas empatadas). Ninguém pontua. Placar: %d x %d.", g.points[0], g.points[1]))
		g.finalizeHandAuditLocked()
		dealer := (g.hand.Dealer + 1) % g.numPlayers
		g.startHandLocked(dealer)
		return
	}
	g.points[team] += g.hand.Stake
	g.addLogLocked(fmt.Sprintf("Mão encerrada: time %d ganhou %d ponto(s). Placar: %d x %d.", team+1, g.hand.Stake, g.points[0], g.points[1]))
	g.finalizeHandAuditLocked()

	if g.points[team] >= TargetPoints {
		g.ended = true
		g.winnerTeam = team
		g.addLogLocked(fmt.Sprintf("Partida encerrada: time %d venceu!", team+1))
		return
	}

	dealer := (g.hand.Dealer + 1) % g.numPlayers
	g.startHandLocked(dealer)
}

// RespondMaoDeOnze registra a decisão do time com 11 pontos: jogar valendo 3 pontos ou correr (adversário ganha 1 ponto).
func (g *Game) RespondMaoDeOnze(playerID int, play bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.ended || g.hand.Finished {
		return errors.New("mão já finalizada")
	}
	if !g.hand.MaoDeOnzePending {
		return errors.New("não há decisão de Mão de 11 pendente")
	}
	pi := g.playerIndexByIDLocked(playerID)
	if pi < 0 {
		return errors.New("jogador inválido")
	}
	team := g.players[pi].Team
	if team != g.hand.MaoDeOnzeTeam {
		return errors.New("seu time não decide a Mão de 11")
	}

	g.hand.MaoDeOnzePending = false
	if play {
		g.hand.Stake = 3
		g.hand.Turn = g.hand.RoundStart
		g.addLogLocked(fmt.Sprintf("%s aceitou a Mão de 11! Mão agora vale 3 pontos.", g.players[pi].Name))
		return nil
	}

	opponentTeam := 1 - team
	g.hand.Stake = 1
	g.hand.WinnerTeam = opponentTeam
	g.hand.Finished = true
	g.addLogLocked(fmt.Sprintf("%s correu da Mão de 11.", g.players[pi].Name))
	g.finishHandLocked()
	return nil
}

func (g *Game) AskTruco(playerID int) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.ended || g.hand.Finished {
		return errors.New("não é possível pedir truco agora")
	}
	if g.hand.MaoDeOnzePending {
		return errors.New("decida a Mão de 11 antes de jogar")
	}
	if g.hand.PendingRaiseFor != -1 {
		return errors.New("já existe pedido de truco pendente")
	}
	if g.hand.Turn != playerID {
		return errors.New("só o jogador da vez pode pedir truco")
	}
	pi := g.playerIndexByIDLocked(playerID)
	if pi < 0 {
		return errors.New("jogador inválido")
	}
	team := g.players[pi].Team
	opponentTeam := 1 - team

	// Regra do Truco Paulista: pedir truco com 11 pontos (Mão de 11 ou Mão de Ferro) implica em derrota automática.
	if g.points[team] == TargetPoints-1 {
		g.addLogLocked(fmt.Sprintf("%s pediu truco com 11 pontos! Derrota automática — time %d venceu a partida!", g.players[pi].Name, opponentTeam+1))
		g.hand.WinnerTeam = opponentTeam
		g.hand.Finished = true
		g.points[opponentTeam] = TargetPoints
		g.ended = true
		g.winnerTeam = opponentTeam
		g.finalizeHandAuditLocked()
		return nil
	}
	if g.hand.IsMaoDeOnze || g.hand.IsMaoDeFerro {
		return errors.New("não é possível pedir truco na Mão de 11")
	}
	if team == g.hand.TrucoByTeam {
		return errors.New("seu time já aumentou a aposta por último")
	}
	if g.hand.Stake >= 12 {
		return errors.New("aposta já está no máximo")
	}

	g.hand.TurnBeforeRaise = g.hand.Turn
	g.hand.PendingRaiseFor = opponentTeam
	g.hand.TrucoByTeam = team
	g.hand.RaiseRequester = playerID
	g.hand.Turn = g.nextResponderByTeamLocked(playerID, opponentTeam)
	g.addLogLocked(fmt.Sprintf("%s pediu %s!", g.players[pi].Name, raiseLabel(nextStake(g.hand.Stake))))
	return nil
}

func nextStake(s int) int {
	switch s {
	case 1:
		return 3
	case 3:
		return 6
	case 6:
		return 9
	case 9:
		return 12
	default:
		return s
	}
}

func raiseLabel(stake int) string {
	switch stake {
	case 3:
		return "truco"
	case 6:
		return "seis"
	case 9:
		return "nove"
	case 12:
		return "doze"
	default:
		return fmt.Sprintf("%d", stake)
	}
}

func (g *Game) RespondTruco(playerID int, accept bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.ended || g.hand.Finished {
		return errors.New("mão já finalizada")
	}
	if g.hand.PendingRaiseFor == -1 {
		return errors.New("não há pedido de truco pendente")
	}
	pi := g.playerIndexByIDLocked(playerID)
	if pi < 0 {
		return errors.New("jogador inválido")
	}
	team := g.players[pi].Team
	if team != g.hand.PendingRaiseFor {
		return errors.New("seu time não deve responder o truco")
	}

	if accept {
		g.hand.Stake = nextStake(g.hand.Stake)
		g.addLogLocked(fmt.Sprintf("%s aceitou %s. Aposta agora vale %d.", g.players[pi].Name, raiseLabel(g.hand.Stake), g.hand.Stake))
		g.hand.PendingRaiseFor = -1
		restoreTurn := g.hand.TurnBeforeRaise
		if g.playerIndexByIDLocked(restoreTurn) < 0 {
			restoreTurn = g.hand.RaiseRequester
		}
		if g.playerIndexByIDLocked(restoreTurn) >= 0 {
			g.hand.Turn = restoreTurn
		}
		g.hand.RaiseRequester = -1
		g.hand.TurnBeforeRaise = -1
		return nil
	}

	winner := 1 - g.hand.PendingRaiseFor
	g.addLogLocked(fmt.Sprintf("%s correu do truco.", g.players[pi].Name))
	g.hand.WinnerTeam = winner
	g.hand.Finished = true
	g.hand.PendingRaiseFor = -1
	g.hand.RaiseRequester = -1
	g.hand.TurnBeforeRaise = -1
	g.finishHandLocked()
	return nil
}

// RaiseTruco aceita o pedido pendente atual e já solicita o próximo degrau
// (ex.: pedido de 3 -> resposta sobe para 6).
func (g *Game) RaiseTruco(playerID int) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.ended || g.hand.Finished {
		return errors.New("não é possível aumentar o truco agora")
	}
	if g.hand.PendingRaiseFor == -1 {
		return errors.New("não há pedido de truco pendente")
	}
	pi := g.playerIndexByIDLocked(playerID)
	if pi < 0 {
		return errors.New("jogador inválido")
	}
	team := g.players[pi].Team
	if team != g.hand.PendingRaiseFor {
		return errors.New("seu time não deve responder o truco")
	}

	acceptedStake := nextStake(g.hand.Stake)
	if acceptedStake <= g.hand.Stake {
		return errors.New("pedido atual já está no máximo")
	}
	raisedStake := nextStake(acceptedStake)
	if raisedStake <= acceptedStake {
		return errors.New("aposta já está no máximo para novo aumento")
	}

	// Ao aumentar, o time aceita o valor atual e imediatamente pede o próximo.
	// Preserva TurnBeforeRaise para devolver a vez ao jogador original após aceite final.
	if g.hand.TurnBeforeRaise < 0 {
		g.hand.TurnBeforeRaise = g.hand.RaiseRequester
	}
	g.hand.Stake = acceptedStake
	opponentTeam := 1 - team
	g.hand.PendingRaiseFor = opponentTeam
	g.hand.TrucoByTeam = team
	g.hand.RaiseRequester = playerID
	g.hand.Turn = g.nextResponderByTeamLocked(playerID, opponentTeam)
	g.addLogLocked(fmt.Sprintf("%s aumentou para %s!", g.players[pi].Name, raiseLabel(raisedStake)))
	return nil
}

func (g *Game) snapshotLocked(forPlayer int, maskFaceDown bool) Snapshot {
	forIdx := g.playerIndexByIDLocked(forPlayer)
	forTeam := -1
	if forIdx >= 0 {
		forTeam = g.players[forIdx].Team
	}
	revealPartnerMaoDeOnze := g.numPlayers == 4 &&
		g.hand.IsMaoDeOnze &&
		!g.hand.IsMaoDeFerro &&
		forTeam >= 0 &&
		forTeam == g.hand.MaoDeOnzeTeam

	players := make([]Player, len(g.players))
	for i := range g.players {
		players[i] = g.players[i]
		if maskFaceDown && !g.hand.Finished {
			if g.hand.IsMaoDeFerro {
				// Mão de Ferro (11 x 11): cartas no escuro — ninguém vê as próprias cartas até jogá-las na mesa.
				players[i].Hand = make([]Card, len(g.players[i].Hand))
				continue
			}
			isSelf := i == forIdx
			isRevealedPartner := revealPartnerMaoDeOnze && g.players[i].Team == forTeam
			if !isSelf && !isRevealedPartner {
				players[i].Hand = make([]Card, len(g.players[i].Hand))
				continue
			}
		}
		players[i].Hand = append([]Card(nil), g.players[i].Hand...)
	}
	logs := make([]string, len(g.logs))
	copy(logs, g.logs)
	hand := g.hand
	hand.RoundCards = append([]PlayedCard(nil), g.hand.RoundCards...)
	hand.TrickResults = append([]int(nil), g.hand.TrickResults...)
	if g.hand.TrickWins != nil {
		hand.TrickWins = make(map[int]int, len(g.hand.TrickWins))
		for k, v := range g.hand.TrickWins {
			hand.TrickWins[k] = v
		}
	}
	lastTrickCards := append([]PlayedCard(nil), g.lastTrickCards...)
	trickPiles := make([]TrickPile, len(g.trickPiles))
	for i, pile := range g.trickPiles {
		trickPiles[i] = pile
		trickPiles[i].Cards = append([]PlayedCard(nil), pile.Cards...)
	}
	if maskFaceDown {
		for i := range hand.RoundCards {
			if hand.RoundCards[i].FaceDown {
				hand.RoundCards[i].Card = Card{}
			}
		}
		for i := range lastTrickCards {
			if lastTrickCards[i].FaceDown {
				lastTrickCards[i].Card = Card{}
			}
		}
		for i := range trickPiles {
			for j := range trickPiles[i].Cards {
				if trickPiles[i].Cards[j].FaceDown {
					trickPiles[i].Cards[j].Card = Card{}
				}
			}
		}
	}

	var auditPtr *HandAudit
	if g.handAudit.Commitment != "" {
		a := CloneHandAudit(&g.handAudit)
		if g.hand.Finished {
			rev := g.handReveal
			rev.InitialHands = cloneInitialHands(g.handReveal.InitialHands)
			a.Reveal = &rev
		}
		auditPtr = a
	}

	currTeam := -1
	currIdx := g.playerIndexByIDLocked(g.hand.Turn)
	if currIdx >= 0 {
		currTeam = g.players[currIdx].Team
	}

	pendingBy := -1
	pendingTo := 0
	if g.hand.PendingRaiseFor != -1 {
		pendingBy = 1 - g.hand.PendingRaiseFor
		pendingTo = nextStake(g.hand.Stake)
	}

	canAskTruco := !g.ended &&
		!g.hand.Finished &&
		!g.hand.MaoDeOnzePending &&
		g.hand.PendingRaiseFor == -1 &&
		g.hand.Stake < 12 &&
		(forTeam < 0 || forTeam != g.hand.TrucoByTeam)
	if canAskTruco && (g.hand.IsMaoDeOnze || g.hand.IsMaoDeFerro) {
		// Com 11 pontos, pedir truco é permitido ao humano (e implica derrota automática).
		// Para o time com menos de 11 pontos na Mão de 11, pedir truco é bloqueado.
		canAskTruco = forTeam >= 0 && g.points[forTeam] == TargetPoints-1
	}

	return Snapshot{
		Players:          players,
		NumPlayers:       g.numPlayers,
		CurrentHand:      hand,
		LastTrickCards:   lastTrickCards,
		TrickPiles:       trickPiles,
		MatchPoints:      map[int]int{0: g.points[0], 1: g.points[1]},
		TurnPlayer:       g.hand.Turn,
		CurrentTeamTurn:  currTeam,
		Logs:             logs,
		WinnerTeam:       g.winnerTeam,
		MatchFinished:    g.ended,
		CanAskTruco:      canAskTruco,
		PendingRaiseFor:  g.hand.PendingRaiseFor,
		PendingRaiseBy:   pendingBy,
		PendingRaiseTo:   pendingTo,
		CurrentPlayerIdx: forIdx,
		LastTrickSeq:     g.lastTrickSeq,
		LastTrickTeam:    g.lastTrickTeam,
		LastTrickWinner:  g.lastTrickWinner,
		LastTrickTie:     g.lastTrickTie,
		LastTrickRound:   g.lastTrickRound,
		HandAudit:        auditPtr,
		LastHandAudit:    CloneHandAudit(g.lastHandAudit),
	}
}

func (g *Game) Snapshot(forPlayer int) Snapshot {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.snapshotLocked(forPlayer, true)
}

func (g *Game) AuthoritativeSnapshot() Snapshot {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.snapshotLocked(0, false)
}

func (g *Game) IsCPUTurn() (bool, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ended || g.hand.Finished {
		return false, -1
	}
	if g.hand.MaoDeOnzePending && g.hand.MaoDeOnzeTeam != -1 {
		for _, p := range g.players {
			if p.Team == g.hand.MaoDeOnzeTeam && !p.CPU {
				return false, -1
			}
		}
	}
	if g.hand.PendingRaiseFor != -1 {
		for _, p := range g.players {
			if p.Team == g.hand.PendingRaiseFor && !p.CPU {
				return false, -1
			}
		}
	}
	pi := g.playerIndexByIDLocked(g.hand.Turn)
	if pi < 0 {
		return false, -1
	}
	return g.players[pi].CPU, g.players[pi].ID
}

func (g *Game) TeamOfPlayer(playerID int) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	pi := g.playerIndexByIDLocked(playerID)
	if pi < 0 {
		return -1
	}
	return g.players[pi].Team
}

// CanAskTrucoByPlayer indica se o jogador pode pedir truco no estado atual.
// Essa checagem é usada pela CPU para evitar loops de tentativa inválida.
func (g *Game) CanAskTrucoByPlayer(playerID int) bool {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.ended || g.hand.Finished {
		return false
	}
	if g.hand.MaoDeOnzePending || g.hand.IsMaoDeOnze || g.hand.IsMaoDeFerro {
		return false
	}
	if g.hand.PendingRaiseFor != -1 {
		return false
	}
	if g.hand.Turn != playerID {
		return false
	}
	pi := g.playerIndexByIDLocked(playerID)
	if pi < 0 {
		return false
	}
	team := g.players[pi].Team
	if team == g.hand.TrucoByTeam {
		return false
	}
	if g.hand.Stake >= 12 {
		return false
	}
	return true
}

func (g *Game) IsMaoDeOnzePending() (bool, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.hand.MaoDeOnzePending, g.hand.MaoDeOnzeTeam
}

func (g *Game) PendingTeamToRespond() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.hand.PendingRaiseFor
}

func (g *Game) PlayerName(playerID int) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	pi := g.playerIndexByIDLocked(playerID)
	if pi < 0 {
		return ""
	}
	return g.players[pi].Name
}

func (g *Game) SetPlayerName(playerID int, name string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	pi := g.playerIndexByIDLocked(playerID)
	if pi < 0 {
		return false
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || g.players[pi].Name == trimmed {
		return false
	}
	g.players[pi].Name = trimmed
	return true
}

func (g *Game) HandCards(playerID int) []Card {
	g.mu.Lock()
	defer g.mu.Unlock()
	pi := g.playerIndexByIDLocked(playerID)
	if pi < 0 {
		return nil
	}
	out := make([]Card, len(g.players[pi].Hand))
	copy(out, g.players[pi].Hand)
	return out
}

func (g *Game) SetPlayerCPU(playerID int, cpu bool, provisional bool) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	pi := g.playerIndexByIDLocked(playerID)
	if pi < 0 {
		return false
	}
	changed := g.players[pi].CPU != cpu || g.players[pi].ProvisionalCPU != provisional
	g.players[pi].CPU = cpu
	g.players[pi].ProvisionalCPU = provisional
	return changed
}

func (g *Game) PlayerCPU(playerID int) (bool, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	pi := g.playerIndexByIDLocked(playerID)
	if pi < 0 {
		return false, false
	}
	return g.players[pi].CPU, g.players[pi].ProvisionalCPU
}

func (g *Game) MatchEnded() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.ended
}
