package truco

import (
	"strings"
	"testing"
)

func newFaceDownTestGame(round int, p0, p1 Card) *Game {
	return &Game{
		players: []Player{
			{ID: 0, Name: "p1", Team: 0, Hand: []Card{p0}},
			{ID: 1, Name: "p2", Team: 1, Hand: []Card{p1}},
		},
		numPlayers: 2,
		points:     map[int]int{0: 0, 1: 0},
		hand: HandState{
			Vira:            Card{Rank: R7, Suit: Clubs},
			Manilha:         NextRank(R7),
			Stake:           1,
			TrucoByTeam:     -1,
			RaiseRequester:  -1,
			Dealer:          1,
			Turn:            0,
			Round:           round,
			RoundStart:      0,
			RoundCards:      []PlayedCard{},
			TrickResults:    []int{},
			TrickWins:       map[int]int{0: 0, 1: 0},
			WinnerTeam:      -1,
			Finished:        false,
			PendingRaiseFor: -1,
		},
		winnerTeam:      -1,
		lastTrickTeam:   -1,
		lastTrickWinner: -1,
	}
}

func TestStakeProgressionByTrucoResponses(t *testing.T) {
	names := []string{"p1", "p2"}
	cpus := []bool{false, false}
	g, err := NewGame(names, cpus)
	if err != nil {
		t.Fatalf("NewGame error: %v", err)
	}

	firstTurn := g.Snapshot(0).TurnPlayer
	if err := g.AskTruco(firstTurn); err != nil {
		t.Fatalf("AskTruco #1: %v", err)
	}
	if err := g.RespondTruco(1-firstTurn, true); err != nil {
		t.Fatalf("RespondTruco #1: %v", err)
	}
	if got := g.Snapshot(0).CurrentHand.Stake; got != 3 {
		t.Fatalf("stake = %d, want 3", got)
	}

	// O próximo aumento deve vir do time oposto ao último que pediu.
	secondTurn := 1 - firstTurn
	g.mu.Lock()
	g.hand.Turn = secondTurn
	g.mu.Unlock()
	if err := g.AskTruco(secondTurn); err != nil {
		t.Fatalf("AskTruco #2: %v", err)
	}
	if err := g.RespondTruco(firstTurn, true); err != nil {
		t.Fatalf("RespondTruco #2: %v", err)
	}
	if got := g.Snapshot(0).CurrentHand.Stake; got != 6 {
		t.Fatalf("stake = %d, want 6", got)
	}
}

func TestAskTrucoMovesTurnToOpponentAndAcceptRestoresRequester(t *testing.T) {
	names := []string{"p1", "p2", "p3", "p4"}
	cpus := []bool{false, false, false, false}
	g, err := NewGame(names, cpus)
	if err != nil {
		t.Fatalf("NewGame error: %v", err)
	}

	// Força o turno para o jogador 4 (CPU-4 em cenários reais) para validar regressão.
	g.mu.Lock()
	g.hand.Turn = 3
	g.mu.Unlock()

	if err := g.AskTruco(3); err != nil {
		t.Fatalf("AskTruco: %v", err)
	}
	snap := g.Snapshot(0)
	if snap.PendingRaiseFor != 0 {
		t.Fatalf("PendingRaiseFor = %d, want 0", snap.PendingRaiseFor)
	}
	if snap.TurnPlayer != 0 {
		t.Fatalf("TurnPlayer after ask = %d, want 0", snap.TurnPlayer)
	}

	if err := g.RespondTruco(0, true); err != nil {
		t.Fatalf("RespondTruco accept: %v", err)
	}
	snap = g.Snapshot(0)
	if snap.CurrentHand.Stake != 3 {
		t.Fatalf("stake = %d, want 3", snap.CurrentHand.Stake)
	}
	if snap.PendingRaiseFor != -1 {
		t.Fatalf("PendingRaiseFor = %d, want -1", snap.PendingRaiseFor)
	}
	if snap.TurnPlayer != 3 {
		t.Fatalf("TurnPlayer after accept = %d, want 3", snap.TurnPlayer)
	}
}

func TestAskTrucoRejectsOutOfTurn(t *testing.T) {
	names := []string{"p1", "p2"}
	cpus := []bool{false, false}
	g, err := NewGame(names, cpus)
	if err != nil {
		t.Fatalf("NewGame error: %v", err)
	}
	turn := g.Snapshot(0).TurnPlayer
	other := 1 - turn
	if err := g.AskTruco(other); err == nil {
		t.Fatalf("esperava erro ao pedir truco fora do turno")
	}
}

func TestRaiseTrucoChainsToNextLevel(t *testing.T) {
	g, err := NewGame([]string{"p1", "p2"}, []bool{false, false})
	if err != nil {
		t.Fatalf("NewGame error: %v", err)
	}

	asker := g.Snapshot(0).TurnPlayer
	responder := 1 - asker

	if err := g.AskTruco(asker); err != nil {
		t.Fatalf("AskTruco: %v", err)
	}
	if err := g.RaiseTruco(responder); err != nil {
		t.Fatalf("RaiseTruco: %v", err)
	}

	s := g.Snapshot(0)
	if s.CurrentHand.Stake != 3 {
		t.Fatalf("stake after raise = %d, want 3", s.CurrentHand.Stake)
	}
	if s.PendingRaiseFor != g.TeamOfPlayer(asker) {
		t.Fatalf("pendingRaiseFor = %d, want %d", s.PendingRaiseFor, g.TeamOfPlayer(asker))
	}
	if s.PendingRaiseTo != 6 {
		t.Fatalf("pendingRaiseTo = %d, want 6", s.PendingRaiseTo)
	}
	if s.CurrentHand.RaiseRequester != responder {
		t.Fatalf("raiseRequester = %d, want %d", s.CurrentHand.RaiseRequester, responder)
	}

	if err := g.RespondTruco(asker, true); err != nil {
		t.Fatalf("RespondTruco accept after raise: %v", err)
	}
	s = g.Snapshot(0)
	if s.CurrentHand.Stake != 6 {
		t.Fatalf("stake after accepting raise = %d, want 6", s.CurrentHand.Stake)
	}
	if s.PendingRaiseFor != -1 {
		t.Fatalf("pendingRaiseFor = %d, want -1", s.PendingRaiseFor)
	}
	if s.TurnPlayer != asker {
		t.Fatalf("turn after accept should return to original turn player: got %d, want %d", s.TurnPlayer, asker)
	}
}

func TestRaiseTrucoRejectsAtMaximum(t *testing.T) {
	g, err := NewGame([]string{"p1", "p2"}, []bool{false, false})
	if err != nil {
		t.Fatalf("NewGame error: %v", err)
	}

	asker := g.Snapshot(0).TurnPlayer
	responder := 1 - asker

	// Sobe até 9 e deixa pendente pedido para 12.
	for _, expectedStake := range []int{3, 6, 9} {
		g.mu.Lock()
		g.hand.Turn = asker
		g.mu.Unlock()
		if err := g.AskTruco(asker); err != nil {
			t.Fatalf("AskTruco (target %d): %v", expectedStake, err)
		}
		if err := g.RespondTruco(responder, true); err != nil {
			t.Fatalf("RespondTruco (target %d): %v", expectedStake, err)
		}
		if got := g.Snapshot(0).CurrentHand.Stake; got != expectedStake {
			t.Fatalf("stake = %d, want %d", got, expectedStake)
		}
		asker, responder = responder, asker
	}

	g.mu.Lock()
	g.hand.Turn = asker
	g.mu.Unlock()
	if err := g.AskTruco(asker); err != nil {
		t.Fatalf("AskTruco to 12 pending: %v", err)
	}
	if err := g.RaiseTruco(responder); err == nil {
		t.Fatalf("expected RaiseTruco error when pending call is already to 12")
	}
}

func TestCheckHandEndTieThenWinEndsHand(t *testing.T) {
	g := &Game{
		players: []Player{{ID: 0, Team: 0}, {ID: 1, Team: 1}},
		hand: HandState{
			TrickWins:    map[int]int{0: 1, 1: 0},
			TrickResults: []int{-1, 0},
			RoundStart:   0,
			WinnerTeam:   -1,
		},
	}
	g.checkHandEndLocked()

	if !g.hand.Finished {
		t.Fatalf("hand deveria terminar após empate na primeira e vitória na segunda")
	}
	if g.hand.WinnerTeam != 0 {
		t.Fatalf("winnerTeam = %d, want 0", g.hand.WinnerTeam)
	}
}

func TestCheckHandEndAllTieScoresNoPoints(t *testing.T) {
	g := &Game{
		players:    []Player{{ID: 0, Team: 0}, {ID: 1, Team: 1}},
		numPlayers: 2,
		points:     map[int]int{0: 4, 1: 5},
		hand: HandState{
			TrickWins:    map[int]int{0: 0, 1: 0},
			TrickResults: []int{-1, -1, -1},
			RoundStart:   1,
			WinnerTeam:   -1,
		},
	}
	g.checkHandEndLocked()

	if !g.hand.Finished {
		t.Fatalf("hand deveria terminar após três vazas")
	}
	if g.hand.WinnerTeam != -1 {
		t.Fatalf("winnerTeam = %d, want -1 (ninguém pontua)", g.hand.WinnerTeam)
	}
}

func TestTrickPilesPersistAcrossResolvedTricks(t *testing.T) {
	g := &Game{
		players: []Player{
			{ID: 0, Name: "p1", Team: 0},
			{ID: 1, Name: "p2", Team: 1},
		},
		numPlayers: 2,
		hand: HandState{
			Manilha:      "-",
			RoundStart:   0,
			TrickWins:    map[int]int{0: 0, 1: 0},
			TrickResults: []int{},
		},
		lastTrickWinner: -1,
		lastTrickTeam:   -1,
	}

	g.hand.RoundCards = []PlayedCard{
		{PlayerID: 0, Card: Card{Rank: "3", Suit: "Paus"}},
		{PlayerID: 1, Card: Card{Rank: "2", Suit: "Paus"}},
	}
	g.resolveTrickLocked()

	if got := len(g.trickPiles); got != 1 {
		t.Fatalf("trickPiles len after first trick = %d, want 1", got)
	}
	if got := g.trickPiles[0].Winner; got != 0 {
		t.Fatalf("first pile winner = %d, want 0", got)
	}
	if got := len(g.trickPiles[0].Cards); got != 2 {
		t.Fatalf("first pile card count = %d, want 2", got)
	}

	g.hand.RoundCards = []PlayedCard{
		{PlayerID: 1, Card: Card{Rank: "3", Suit: "Copas"}},
		{PlayerID: 0, Card: Card{Rank: "2", Suit: "Copas"}},
	}
	g.resolveTrickLocked()

	snap := g.Snapshot(0)
	if got := len(snap.TrickPiles); got != 2 {
		t.Fatalf("snapshot.TrickPiles len = %d, want 2", got)
	}
	if got := snap.TrickPiles[0].Winner; got != 0 {
		t.Fatalf("snapshot first pile winner = %d, want 0", got)
	}
	if got := snap.TrickPiles[1].Winner; got != 1 {
		t.Fatalf("snapshot second pile winner = %d, want 1", got)
	}
	if got := len(snap.TrickPiles[0].Cards); got != 2 {
		t.Fatalf("snapshot first pile card count = %d, want 2", got)
	}
}

func TestPlayCardRejectsOutOfTurn(t *testing.T) {
	names := []string{"p1", "p2"}
	cpus := []bool{false, false}
	g, err := NewGame(names, cpus)
	if err != nil {
		t.Fatalf("NewGame error: %v", err)
	}
	turn := g.Snapshot(0).TurnPlayer
	wrong := 1 - turn

	if err := g.PlayCard(wrong, 0); err == nil {
		t.Fatalf("esperava erro ao jogar fora do turno")
	}
}

func TestPlayCardFaceDownRejectsFirstTrick(t *testing.T) {
	g := newFaceDownTestGame(1, Card{Rank: RA, Suit: Spades}, Card{Rank: R4, Suit: Hearts})
	if err := g.PlayCardFaceDown(0, 0); err == nil {
		t.Fatalf("expected carta virada to be rejected on first trick")
	}
}

func TestPlayCardFaceDownMasksSnapshotButKeepsAuthoritativeCard(t *testing.T) {
	hidden := Card{Rank: RA, Suit: Spades}
	g := newFaceDownTestGame(2, hidden, Card{Rank: R4, Suit: Hearts})

	if err := g.PlayCardFaceDown(0, 0); err != nil {
		t.Fatalf("PlayCardFaceDown: %v", err)
	}

	masked := g.Snapshot(0)
	if len(masked.CurrentHand.RoundCards) != 1 {
		t.Fatalf("masked round cards = %d, want 1", len(masked.CurrentHand.RoundCards))
	}
	if masked.CurrentHand.RoundCards[0].FaceDown != true {
		t.Fatalf("expected masked snapshot to flag face-down card")
	}
	if masked.CurrentHand.RoundCards[0].Card.Rank != "" || masked.CurrentHand.RoundCards[0].Card.Suit != "" {
		t.Fatalf("masked snapshot leaked face-down card: %+v", masked.CurrentHand.RoundCards[0].Card)
	}

	full := g.AuthoritativeSnapshot()
	if got := full.CurrentHand.RoundCards[0].Card; got != hidden {
		t.Fatalf("authoritative snapshot card = %+v, want %+v", got, hidden)
	}

	lastLog := masked.Logs[len(masked.Logs)-1]
	if !strings.Contains(lastLog, "carta virada") {
		t.Fatalf("expected hidden-card log, got %q", lastLog)
	}
	if strings.Contains(lastLog, string(hidden.Rank)) || strings.Contains(lastLog, string(hidden.Suit)) {
		t.Fatalf("hidden-card log leaked rank/suit: %q", lastLog)
	}
}

func TestPlayCardFaceDownHasZeroPower(t *testing.T) {
	g := newFaceDownTestGame(2, Card{Rank: RA, Suit: Spades}, Card{Rank: R4, Suit: Hearts})

	if err := g.PlayCardFaceDown(0, 0); err != nil {
		t.Fatalf("PlayCardFaceDown: %v", err)
	}
	if err := g.PlayCard(1, 0); err != nil {
		t.Fatalf("PlayCard responder: %v", err)
	}

	snap := g.Snapshot(0)
	if got := snap.CurrentHand.TrickWins[1]; got != 1 {
		t.Fatalf("team 1 trick wins = %d, want 1 (face-down card must lose to any face-up card)", got)
	}
	if snap.LastTrickWinner != 1 {
		t.Fatalf("last trick winner = %d, want 1", snap.LastTrickWinner)
	}
	if snap.LastTrickSeq != 1 {
		t.Fatalf("last trick seq = %d, want 1", snap.LastTrickSeq)
	}
}

func TestAskTrucoPrefersHumanResponderOverCPUPartner(t *testing.T) {
	names := []string{"Jogador", "CPU-adv1", "CPU-amiga", "CPU-adv2"}
	cpus := []bool{false, true, true, true}
	g, err := NewGame(names, cpus)
	if err != nil {
		t.Fatalf("NewGame error: %v", err)
	}

	g.mu.Lock()
	g.hand.Turn = 1 // CPU-adv1
	g.mu.Unlock()

	if err := g.AskTruco(1); err != nil {
		t.Fatalf("AskTruco(1): %v", err)
	}

	snap := g.Snapshot(0)
	if snap.PendingRaiseFor != 0 {
		t.Fatalf("PendingRaiseFor = %d, want 0", snap.PendingRaiseFor)
	}
	if snap.TurnPlayer != 0 {
		t.Fatalf("TurnPlayer after CPU-adv1 ask = %d, want 0 (human)", snap.TurnPlayer)
	}
	if isCPU, pid := g.IsCPUTurn(); isCPU {
		t.Fatalf("IsCPUTurn() = (true, %d), want (false, -1) while human team must respond", pid)
	}

	if err := g.RespondTruco(0, false); err != nil {
		t.Fatalf("RespondTruco(0, false): %v", err)
	}
}

func TestIsCPUTurnWaitsForHumanTeammateWhenTurnHolderBecomesProvisionalCPU(t *testing.T) {
	names := []string{"Host", "CPU-adv1", "Partner", "CPU-adv2"}
	cpus := []bool{false, true, false, true}
	g, err := NewGame(names, cpus)
	if err != nil {
		t.Fatalf("NewGame error: %v", err)
	}

	g.mu.Lock()
	g.hand.Turn = 1 // CPU-adv1
	g.mu.Unlock()

	if err := g.AskTruco(1); err != nil {
		t.Fatalf("AskTruco(1): %v", err)
	}
	if got := g.Snapshot(0).TurnPlayer; got != 2 {
		t.Fatalf("TurnPlayer = %d, want 2 (next clockwise human on team 0)", got)
	}

	// Simulate Partner (seat 2) disconnecting and becoming a provisional CPU mid-truco.
	if !g.SetPlayerCPU(2, true, true) {
		t.Fatal("expected SetPlayerCPU(2, true, true) to succeed")
	}
	if isCPU, pid := g.IsCPUTurn(); isCPU {
		t.Fatalf("IsCPUTurn() = (true, %d), want (false, -1) while Host (seat 0) is still human", pid)
	}

	// If all players on the responding team are CPUs, IsCPUTurn should allow the CPU to respond.
	if !g.SetPlayerCPU(0, true, true) {
		t.Fatal("expected SetPlayerCPU(0, true, true) to succeed")
	}
	if isCPU, pid := g.IsCPUTurn(); !isCPU || pid != 2 {
		t.Fatalf("IsCPUTurn() = (%v, %d), want (true, 2) when entire responding team is CPU", isCPU, pid)
	}
}

func TestBothCardsFaceDownTiesTrick(t *testing.T) {
	g := newFaceDownTestGame(2, Card{Rank: R3, Suit: Spades}, Card{Rank: R4, Suit: Hearts})

	if err := g.PlayCardFaceDown(0, 0); err != nil {
		t.Fatalf("PlayCardFaceDown p0: %v", err)
	}
	if err := g.PlayCardFaceDown(1, 0); err != nil {
		t.Fatalf("PlayCardFaceDown p1: %v", err)
	}

	snap := g.Snapshot(0)
	if !snap.LastTrickTie {
		t.Fatalf("expected tie when both cards are played face-down")
	}
}

func TestFourPlayerTeammatesSameHighCardWinsNotTie(t *testing.T) {
	g := &Game{
		players: []Player{
			{ID: 0, Name: "p1", Team: 0},
			{ID: 1, Name: "p2", Team: 1},
			{ID: 2, Name: "p3", Team: 0},
			{ID: 3, Name: "p4", Team: 1},
		},
		numPlayers: 4,
		hand: HandState{
			Manilha:      R4,
			Round:        1,
			RoundStart:   0,
			TrickWins:    map[int]int{0: 0, 1: 0},
			TrickResults: []int{},
		},
		lastTrickWinner: -1,
		lastTrickTeam:   -1,
	}
	g.hand.RoundCards = []PlayedCard{
		{PlayerID: 0, Card: Card{Rank: R3, Suit: Clubs}},
		{PlayerID: 1, Card: Card{Rank: R5, Suit: Hearts}},
		{PlayerID: 2, Card: Card{Rank: R3, Suit: Spades}},
		{PlayerID: 3, Card: Card{Rank: R6, Suit: Diamonds}},
	}
	g.resolveTrickLocked()

	if g.lastTrickTie {
		t.Fatalf("teammates playing equal highest cards must win the trick, not tie")
	}
	if g.lastTrickTeam != 0 || g.hand.TrickWins[0] != 1 {
		t.Fatalf("expected team 0 to win trick, got team=%d wins=%v", g.lastTrickTeam, g.hand.TrickWins)
	}
}

func TestMaoDeOnzeAcceptAndRefuseAndMaoDeFerroTransition(t *testing.T) {
	g, err := NewGameWithSeed([]string{"p1", "p2"}, []bool{false, false}, 1, 2)
	if err != nil {
		t.Fatalf("NewGameWithSeed: %v", err)
	}
	g.mu.Lock()
	g.points[0] = 11
	g.points[1] = 10
	g.startHandLocked(0)
	g.mu.Unlock()

	snap := g.Snapshot(0)
	if !snap.CurrentHand.IsMaoDeOnze || !snap.CurrentHand.MaoDeOnzePending || snap.CurrentHand.MaoDeOnzeTeam != 0 {
		t.Fatalf("expected MaoDeOnze pending for team 0, got %+v", snap.CurrentHand)
	}
	if err := g.PlayCard(snap.TurnPlayer, 0); err == nil {
		t.Fatalf("expected PlayCard to be rejected while MaoDeOnze decision is pending")
	}
	if g.CanAskTrucoByPlayer(0) {
		t.Fatalf("CPU CanAskTrucoByPlayer must be false during MaoDeOnze")
	}

	// Correr da Mão de 11 dá 1 ponto ao adversário (10 -> 11), iniciando Mão de Ferro (11 x 11)!
	if err := g.RespondMaoDeOnze(0, false); err != nil {
		t.Fatalf("RespondMaoDeOnze refuse: %v", err)
	}
	snap = g.Snapshot(0)
	if snap.MatchPoints[0] != 11 || snap.MatchPoints[1] != 11 {
		t.Fatalf("expected 11 x 11 after refuse, got %v", snap.MatchPoints)
	}
	if !snap.CurrentHand.IsMaoDeFerro || snap.CurrentHand.IsMaoDeOnze || snap.CurrentHand.MaoDeOnzePending {
		t.Fatalf("expected MaoDeFerro at 11 x 11, got %+v", snap.CurrentHand)
	}
	// Cartas devem estar mascaradas no Snapshot na Mão de Ferro.
	for i, c := range snap.Players[0].Hand {
		if c.Rank != "" || c.Suit != "" {
			t.Fatalf("expected masked card at idx %d in MaoDeFerro, got %+v", i, c)
		}
	}
	if err := g.PlayCardFaceDown(snap.TurnPlayer, 0); err == nil {
		t.Fatalf("expected face-down play to be rejected in MaoDeFerro")
	}
}

func TestAskTrucoAtElevenCausesAutomaticDefeat(t *testing.T) {
	g, err := NewGameWithSeed([]string{"p1", "p2"}, []bool{false, false}, 3, 4)
	if err != nil {
		t.Fatalf("NewGameWithSeed: %v", err)
	}
	g.mu.Lock()
	g.points[0] = 11
	g.points[1] = 5
	g.startHandLocked(1) // start = 0 (team 0)
	g.mu.Unlock()

	if err := g.RespondMaoDeOnze(0, true); err != nil {
		t.Fatalf("RespondMaoDeOnze accept: %v", err)
	}
	snap := g.Snapshot(0)
	if snap.CurrentHand.Stake != 3 || snap.CurrentHand.MaoDeOnzePending {
		t.Fatalf("expected stake=3 and pending=false after accepting MaoDeOnze, got stake=%d pending=%v", snap.CurrentHand.Stake, snap.CurrentHand.MaoDeOnzePending)
	}
	// Time adversário (< 11 pontos) não pode pedir truco na Mão de 11.
	g.mu.Lock()
	g.hand.Turn = 1
	g.mu.Unlock()
	if err := g.AskTruco(1); err == nil {
		t.Fatalf("expected opponent (<11) AskTruco to be rejected in MaoDeOnze")
	}

	// Time com 11 pontos pedir truco implica derrota automática!
	g.mu.Lock()
	g.hand.Turn = 0
	g.mu.Unlock()
	if err := g.AskTruco(0); err != nil {
		t.Fatalf("AskTruco at 11 should resolve as automatic defeat, got err: %v", err)
	}
	snap = g.Snapshot(0)
	if !snap.MatchFinished || snap.WinnerTeam != 1 {
		t.Fatalf("expected automatic defeat (match finished, winner=1), got finished=%v winner=%d", snap.MatchFinished, snap.WinnerTeam)
	}
}

func TestAskTrucoInMaoDeFerroCausesAutomaticDefeat(t *testing.T) {
	g, err := NewGameWithSeed([]string{"p1", "p2"}, []bool{false, false}, 5, 6)
	if err != nil {
		t.Fatalf("NewGameWithSeed: %v", err)
	}
	g.mu.Lock()
	g.points[0] = 11
	g.points[1] = 11
	g.startHandLocked(1) // start = 0
	g.mu.Unlock()

	if err := g.AskTruco(0); err != nil {
		t.Fatalf("AskTruco in MaoDeFerro: %v", err)
	}
	snap := g.Snapshot(0)
	if !snap.MatchFinished || snap.WinnerTeam != 1 {
		t.Fatalf("expected automatic defeat in MaoDeFerro, got finished=%v winner=%d", snap.MatchFinished, snap.WinnerTeam)
	}
}
