package truco

import (
	"context"
	"errors"
	"fmt"
	randv2 "math/rand/v2"
	"sort"
	"strings"
	"sync"
	"time"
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
	// Vira/Manilha só existem no paulista. No mineiro ficam vazios
	// (Card{} e "") porque as manilhas são fixas e não há vira.
	Vira            Card
	Manilha         Rank
	Stake           int
	TrucoByTeam     int // -1 quando não existe pedido pendente
	RaiseRequester  int // jogador que pediu truco; -1 quando não há
	TurnBeforeRaise int // jogador que tinha a vez antes da cadeia de truco; -1 quando não há
	Dealer          int
	Turn            int
	Round           int
	RoundStart      int
	RoundCards      []PlayedCard
	TrickResults    []int // team id ou -1 para empate
	TrickWins       map[int]int
	WinnerTeam      int
	Finished        bool
	PendingRaiseFor int // time que precisa responder, -1 quando não há
	// Os campos IsMaoDeOnze/MaoDeOnzeTeam/MaoDeOnzePending descrevem a mão
	// especial da variante: Mão de 11 no paulista (jogar=3, correr=1) e
	// Mão de 10 no mineiro (jogar=4, correr=2). Os nomes foram mantidos
	// por compatibilidade de protocolo; use Snapshot.Variant para rotular.
	IsMaoDeOnze      bool `json:"IsMaoDeOnze,omitempty"`      // true quando exatamente um time está no limiar da mão especial (11 paulista / 10 mineiro)
	IsMaoDeFerro     bool `json:"IsMaoDeFerro,omitempty"`     // true quando ambos os times estão no limiar (11x11 paulista / 10x10 mineiro; cartas no escuro)
	MaoDeOnzeTeam    int  `json:"MaoDeOnzeTeam"`              // time no limiar da mão especial; -1 caso contrário
	MaoDeOnzePending bool `json:"MaoDeOnzePending,omitempty"` // true enquanto o time da mão especial decide se joga ou corre
}

// Snapshot fornece uma visão pronta para renderização na TUI.
type Snapshot struct {
	// Variant é a variante de regras da partida ("paulista" ou "mineiro").
	// Campo aditivo: snapshots antigos não o trazem e ausência significa
	// paulista; clientes antigos simplesmente o ignoram.
	Variant          Variant    `json:"Variant,omitempty"`
	CPUProfile       CPUProfile `json:"CPUProfile,omitempty"`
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
	variant        Variant
	cpuProfile     CPUProfile
	players        []Player
	numPlayers     int
	points         map[int]int

	hand          HandState
	handAudit     HandAudit
	handReveal    HandReveal
	lastHandAudit *HandAudit
	logs          []string

	winnerTeam int
	ended      bool

	lastTrickSeq          int
	lastTrickTeam         int
	lastTrickWinner       int
	lastTrickTie          bool
	lastTrickRound        int
	lastTrickCards        []PlayedCard
	trickPiles            []TrickPile
	partnerSignals        map[int]PartnerSignal
	partnerQuestionsAsked map[int]string
	signalLastAt          map[int]time.Time
	signalCountByTeam     map[int]int

	// Memória da IA (cpu_mind.go): temperamento por assento, leitura por time,
	// fala da mesa com a credibilidade de quem falou, pedidos de truco da mão
	// (para conferir blefe na revelação) e o registro ordenado das cartas
	// jogadas na mão (alimenta a auditoria — vaza empatada também entra).
	handPlayLog  []PlayedCard
	minds        map[int]*cpuMind
	reads        map[int]*teamRead
	talk         map[int]TableTalk
	cred         map[int]float64
	asksThisHand map[int]askRecord
}

// NewGame cria uma partida de Truco Paulista (variante padrão).
func NewGame(playerNames []string, cpuFlags []bool) (*Game, error) {
	return NewGameWithVariant(playerNames, cpuFlags, VariantPaulista)
}

// NewGameWithVariant cria uma partida na variante indicada. A variante
// vazia significa paulista; valores desconhecidos retornam erro.
func NewGameWithVariant(playerNames []string, cpuFlags []bool, variant Variant) (*Game, error) {
	v, err := ParseVariant(string(variant))
	if err != nil {
		return nil, err
	}
	rng, sources, err := newSecureRNGWithSources(defaultMixer)
	if err != nil {
		return nil, fmt.Errorf("falha ao inicializar RNG seguro: %w", err)
	}
	return newGameWithRNG(playerNames, cpuFlags, v, rng, defaultMixer, sources, false, -1)
}

// NewGameWithSeed cria uma partida paulista determinística (testes/replay).
func NewGameWithSeed(playerNames []string, cpuFlags []bool, seedLo, seedHi uint64) (*Game, error) {
	return NewGameWithSeedAndVariant(playerNames, cpuFlags, VariantPaulista, seedLo, seedHi)
}

// NewGameWithSeedAndVariant é NewGameWithSeed na variante indicada.
func NewGameWithSeedAndVariant(playerNames []string, cpuFlags []bool, variant Variant, seedLo, seedHi uint64) (*Game, error) {
	v, err := ParseVariant(string(variant))
	if err != nil {
		return nil, err
	}
	return newGameWithRNG(playerNames, cpuFlags, v, randv2.New(randv2.NewPCG(seedLo, seedHi)), nil, []string{"seed-determinístico"}, true, -1)
}

// newSeededGameAtDealer é NewGameWithSeedAndVariant com o primeiro entregador
// fixado (harness de simulação: sem isso todo jogo com semente começa com o
// entregador no assento 0 e, em partidas curtas, o time do pé da 1ª vaza leva
// uma vantagem sistemática que não existe numa mesa real, onde o corte sorteia).
func newSeededGameAtDealer(playerNames []string, cpuFlags []bool, variant Variant, seedLo, seedHi uint64, firstDealer int) (*Game, error) {
	v, err := ParseVariant(string(variant))
	if err != nil {
		return nil, err
	}
	return newGameWithRNG(playerNames, cpuFlags, v, randv2.New(randv2.NewPCG(seedLo, seedHi)), nil, []string{"seed-determinístico"}, true, firstDealer)
}

func newGameWithRNG(playerNames []string, cpuFlags []bool, variant Variant, rng *randv2.Rand, mixer *EntropyMixer, sources []string, deterministic bool, firstDealer int) (*Game, error) {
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
		variant:         variant.Normalize(),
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
	// Quem entrega primeiro é sorteado (o "corte" do baralho na vida real). Com
	// o entregador fixo no assento 0, partidas curtas (2–5 mãos) davam vantagem
	// sistemática ao time que fica mais vezes no pé da 1ª vaza — quem responde
	// à abertura faz a primeira em ~75% (red-team 19/12/2026). Jogos com semente
	// (testes, paridade) mantêm o entregador 0 para serem reproduzíveis.
	if firstDealer < 0 || firstDealer >= g.numPlayers {
		firstDealer = 0
		if !deterministic {
			firstDealer = rng.IntN(g.numPlayers)
		}
	}
	g.startHandLocked(firstDealer)
	return g, nil
}

func NewGameFromSnapshot(s Snapshot) (*Game, error) {
	if s.NumPlayers != 2 && s.NumPlayers != 4 {
		return nil, fmt.Errorf("quantidade de jogadores inválida: %d", s.NumPlayers)
	}
	if len(s.Players) != s.NumPlayers {
		return nil, errors.New("snapshot inválido: jogadores inconsistentes")
	}
	variant, err := ParseVariant(string(s.Variant))
	if err != nil {
		return nil, fmt.Errorf("snapshot inválido: %w", err)
	}
	rng, sources, err := newSecureRNGWithSources(defaultMixer)
	if err != nil {
		return nil, fmt.Errorf("falha ao inicializar RNG seguro: %w", err)
	}
	g := &Game{
		rng:             rng,
		mixer:           defaultMixer,
		entropySources:  sources,
		variant:         variant,
		cpuProfile:      s.CPUProfile.Normalize(),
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
	g.signalCountByTeam = map[int]int{}
	g.handPlayLog = nil
	g.asksThisHand = nil
	g.talk = map[int]TableTalk{}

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
	variant := g.variant.Normalize()
	for i := range g.players {
		hand := g.players[i].Hand
		sort.Slice(hand, func(a, b int) bool {
			if variant.IsMineiro() {
				// Manilhas fixas no topo; no paulista mantém a ordenação
				// histórica por valor normal (a manilha depende da vira).
				return variant.CardPower(hand[a], "") > variant.CardPower(hand[b], "")
			}
			return normalPower[hand[a].Rank] > normalPower[hand[b].Rank]
		})
	}

	// Só o paulista revela vira; no mineiro as manilhas são fixas e
	// Vira/Manilha ficam vazios no estado e no snapshot.
	var vira Card
	var manilha Rank
	if !variant.IsMineiro() {
		drawn, ok := deck.Draw()
		if !ok {
			panic("não foi possível revelar a vira")
		}
		vira = drawn
		manilha = NextRank(vira.Rank)
	}

	start := (dealer + 1) % g.numPlayers
	threshold := variant.SpecialHandThreshold()
	isMaoDeFerro := g.points[0] == threshold && g.points[1] == threshold
	isMaoDeOnze := !isMaoDeFerro && (g.points[0] == threshold || g.points[1] == threshold)
	maoDeOnzeTeam := -1
	turn := start
	if isMaoDeOnze {
		if g.points[0] == threshold {
			maoDeOnzeTeam = 0
		} else {
			maoDeOnzeTeam = 1
		}
		turn = g.nextResponderByTeamLocked(dealer, maoDeOnzeTeam)
	}
	stake := variant.InitialStake()
	if isMaoDeFerro {
		stake = variant.FerroStake()
	}

	g.hand = HandState{
		Vira:             vira,
		Manilha:          manilha,
		Stake:            stake,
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
	g.handAudit, g.handReveal = newHandAudit(variant, g.handCount, dealer, vira, g.hand.Manilha, g.players)
	if len(g.entropySources) > 0 {
		g.addLogLocked(fmt.Sprintf("Entropia: ChaCha8+HKDF-SHA256 (%s).", strings.Join(g.entropySources, ", ")))
	}
	if variant.IsMineiro() {
		g.addLogLocked("Nova mão de Truco Mineiro: manilhas fixas 4 de Paus (zap), 7 de Copas, A de Espadas (espadilha) e 7 de Ouros (pica-fumo).")
	} else {
		g.addLogLocked(fmt.Sprintf("Nova mão: vira %s, manilha %s.", g.hand.Vira, g.hand.Manilha))
	}
	if isMaoDeFerro {
		if variant.IsMineiro() {
			g.addLogLocked("Mão de Ferro (10 x 10)! Cartas no escuro, mão vale 2 — sem pedidos de truco.")
		} else {
			g.addLogLocked("Mão de Ferro (11 x 11)! Cartas no escuro — pedir truco resulta em derrota automática.")
		}
	} else if isMaoDeOnze {
		g.addLogLocked(fmt.Sprintf("%s para o time %d! Aceite para jogar valendo %d pontos ou corra (adversário ganha %d ponto(s)).",
			variant.SpecialHandName(), maoDeOnzeTeam+1, variant.SpecialHandPlayStake(), variant.SpecialHandRefuseStake()))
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
		return fmt.Errorf("decisão da %s pendente", g.variant.Normalize().SpecialHandName())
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
	g.handPlayLog = append(g.handPlayLog, PlayedCard{PlayerID: playerID, Card: card, FaceDown: faceDown})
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

func (g *Game) effectivePlayedPower(pc PlayedCard) int {
	if pc.FaceDown {
		return 0
	}
	return g.variant.Normalize().CardPower(pc.Card, g.hand.Manilha)
}

func (g *Game) resolveTrickLocked() {
	roundNum := g.hand.Round
	g.lastTrickCards = append([]PlayedCard(nil), g.hand.RoundCards...)
	best := g.hand.RoundCards[0]
	bestPower := g.effectivePlayedPower(best)
	bestIdx := g.playerIndexByIDLocked(best.PlayerID)
	bestTeam := -1
	if bestIdx >= 0 {
		bestTeam = g.players[bestIdx].Team
	}
	isTie := false

	for i := 1; i < len(g.hand.RoundCards); i++ {
		rc := g.hand.RoundCards[i]
		p := g.effectivePlayedPower(rc)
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
		// Registro ordenado de TODAS as cartas jogadas na mão (inclusive os
		// descartes das vazas empatadas, que não entram nos montes exibidos).
		// Carta virada segue mascarada: o compromisso por assento permite ao
		// cliente conferir a autenticidade sem o motor revelar a carta.
		played := make([]PlayedCard, len(g.handPlayLog))
		copy(played, g.handPlayLog)
		for i := range played {
			if played[i].FaceDown {
				played[i].Card = Card{}
			}
		}
		rev.PlayedCards = played
		completed.Reveal = &rev
		g.lastHandAudit = completed
	}
}

func (g *Game) finishHandLocked() {
	team := g.hand.WinnerTeam
	// Antes de embaralhar a próxima mão: confere blefes/falas com as cartas
	// ainda reveláveis e atualiza a memória da IA.
	g.verifyTalkAndAsksLocked()
	g.noteHandResultLocked()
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

// RespondMaoDeOnze registra a decisão do time na mão especial da variante:
// paulista Mão de 11 (jogar valendo 3 ou correr, adversário ganha 1) e
// mineiro Mão de 10 (jogar valendo 4 ou correr, adversário ganha 2).
// O nome histórico foi mantido por compatibilidade; veja RespondSpecialHand.
func (g *Game) RespondMaoDeOnze(playerID int, play bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.ended || g.hand.Finished {
		return errors.New("mão já finalizada")
	}
	variant := g.variant.Normalize()
	if !g.hand.MaoDeOnzePending {
		return fmt.Errorf("não há decisão de %s pendente", variant.SpecialHandName())
	}
	pi := g.playerIndexByIDLocked(playerID)
	if pi < 0 {
		return errors.New("jogador inválido")
	}
	team := g.players[pi].Team
	if team != g.hand.MaoDeOnzeTeam {
		return fmt.Errorf("seu time não decide a %s", variant.SpecialHandName())
	}

	g.hand.MaoDeOnzePending = false
	if play {
		g.hand.Stake = variant.SpecialHandPlayStake()
		g.hand.Turn = g.hand.RoundStart
		g.addLogLocked(fmt.Sprintf("%s aceitou a %s! Mão agora vale %d pontos.", g.players[pi].Name, variant.SpecialHandName(), g.hand.Stake))
		return nil
	}

	opponentTeam := 1 - team
	g.hand.Stake = variant.SpecialHandRefuseStake()
	g.hand.WinnerTeam = opponentTeam
	g.hand.Finished = true
	g.addLogLocked(fmt.Sprintf("%s correu da %s.", g.players[pi].Name, variant.SpecialHandName()))
	g.finishHandLocked()
	return nil
}

// RespondSpecialHand é o nome genérico (por variante) de RespondMaoDeOnze.
func (g *Game) RespondSpecialHand(playerID int, play bool) error {
	return g.RespondMaoDeOnze(playerID, play)
}

func (g *Game) AskTruco(playerID int) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.ended || g.hand.Finished {
		return errors.New("não é possível pedir truco agora")
	}
	variant := g.variant.Normalize()
	if g.hand.MaoDeOnzePending {
		return fmt.Errorf("decida a %s antes de jogar", variant.SpecialHandName())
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
	// No mineiro não há derrota automática: mão de 10 e mão de ferro simplesmente não aceitam pedidos.
	if !variant.IsMineiro() && g.points[team] == TargetPoints-1 {
		g.addLogLocked(fmt.Sprintf("%s pediu truco com 11 pontos! Derrota automática — time %d venceu a partida!", g.players[pi].Name, opponentTeam+1))
		g.hand.WinnerTeam = opponentTeam
		g.hand.Finished = true
		g.points[opponentTeam] = TargetPoints
		g.ended = true
		g.winnerTeam = opponentTeam
		g.finalizeHandAuditLocked()
		return nil
	}
	if g.hand.IsMaoDeFerro {
		return errors.New("não é possível pedir truco na Mão de Ferro")
	}
	if g.hand.IsMaoDeOnze {
		return fmt.Errorf("não é possível pedir truco na %s", variant.SpecialHandName())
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
	// Memória da IA: o pedido fica registrado para conferir, na revelação da
	// mão, se era blefe (pedido cedo com mão fraca).
	if g.asksThisHand == nil {
		g.asksThisHand = map[int]askRecord{}
	}
	g.asksThisHand[playerID] = askRecord{Round: g.hand.Round, Level: variant.StakeLevel(g.hand.Stake)}
	g.addLogLocked(fmt.Sprintf("%s pediu %s!", g.players[pi].Name, variant.RaiseLabel(variant.NextStake(g.hand.Stake))))
	return nil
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
		variant := g.variant.Normalize()
		g.hand.Stake = variant.NextStake(g.hand.Stake)
		g.addLogLocked(fmt.Sprintf("%s aceitou %s. Aposta agora vale %d.", g.players[pi].Name, variant.RaiseLabel(g.hand.Stake), g.hand.Stake))
		g.readLocked(team).faced++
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
	r := g.readLocked(team)
	r.faced++
	r.folds++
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

	variant := g.variant.Normalize()
	acceptedStake := variant.NextStake(g.hand.Stake)
	if acceptedStake <= g.hand.Stake {
		return errors.New("pedido atual já está no máximo")
	}
	raisedStake := variant.NextStake(acceptedStake)
	if raisedStake <= acceptedStake {
		return errors.New("aposta já está no máximo para novo aumento")
	}

	// Ao aumentar, o time aceita o valor atual e imediatamente pede o próximo.
	// Preserva TurnBeforeRaise para devolver a vez ao jogador original após aceite final.
	if g.hand.TurnBeforeRaise < 0 {
		g.hand.TurnBeforeRaise = g.hand.RaiseRequester
	}
	g.hand.Stake = acceptedStake
	g.readLocked(team).faced++
	opponentTeam := 1 - team
	g.hand.PendingRaiseFor = opponentTeam
	g.hand.TrucoByTeam = team
	g.hand.RaiseRequester = playerID
	g.hand.Turn = g.nextResponderByTeamLocked(playerID, opponentTeam)
	g.addLogLocked(fmt.Sprintf("%s aumentou para %s!", g.players[pi].Name, variant.RaiseLabel(raisedStake)))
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
		pendingTo = g.variant.Normalize().NextStake(g.hand.Stake)
	}

	canAskTruco := !g.ended &&
		!g.hand.Finished &&
		!g.hand.MaoDeOnzePending &&
		g.hand.PendingRaiseFor == -1 &&
		g.hand.Stake < 12 &&
		(forTeam < 0 || forTeam != g.hand.TrucoByTeam)
	if canAskTruco && (g.hand.IsMaoDeOnze || g.hand.IsMaoDeFerro) {
		if g.variant.Normalize().IsMineiro() {
			// Mão de 10 / Mão de Ferro do mineiro: sem pedidos para ninguém.
			canAskTruco = false
		} else {
			// Com 11 pontos, pedir truco é permitido ao humano (e implica derrota automática).
			// Para o time com menos de 11 pontos na Mão de 11, pedir truco é bloqueado.
			canAskTruco = forTeam >= 0 && g.points[forTeam] == TargetPoints-1
		}
	}

	return Snapshot{
		Variant:          g.variant.Normalize(),
		CPUProfile:       g.cpuProfile.Normalize(),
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

// Variant retorna a variante de regras da partida (nunca vazia).
func (g *Game) Variant() Variant {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.variant.Normalize()
}

func (g *Game) IsMaoDeOnzePending() (bool, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.hand.MaoDeOnzePending, g.hand.MaoDeOnzeTeam
}

// IsSpecialHandPending é o nome genérico (por variante) de IsMaoDeOnzePending.
func (g *Game) IsSpecialHandPending() (bool, int) {
	return g.IsMaoDeOnzePending()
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
