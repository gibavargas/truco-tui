package truco

import (
	"strings"
	"testing"
)

func TestSnapshotRedactionAndMaoDeOnzePartnerReveal(t *testing.T) {
	g, err := NewGameWithSeed([]string{"P0", "P1", "P2", "P3"}, []bool{false, false, false, false}, 11, 22)
	if err != nil {
		t.Fatalf("NewGameWithSeed: %v", err)
	}

	// Normal hand: only own cards are visible in Snapshot(0).
	norm := g.Snapshot(0)
	for i, c := range norm.Players[0].Hand {
		if c.Rank == "" || c.Suit == "" {
			t.Fatalf("normal hand: expected own card at idx %d to be visible, got %+v", i, c)
		}
	}
	for _, hiddenSeat := range []int{1, 2, 3} {
		for i, c := range norm.Players[hiddenSeat].Hand {
			if c.Rank != "" || c.Suit != "" {
				t.Fatalf("normal hand: expected seat %d card %d to be masked, got %+v", hiddenSeat, i, c)
			}
		}
	}

	// 4P Mão de Onze for Team 0 (seats 0 and 2): both seats on Team 0 are revealed to each other;
	// Team 1 (seats 1 and 3) remain masked to Team 0, and vice versa.
	g.mu.Lock()
	g.points[0] = 11
	g.points[1] = 3
	g.startHandLocked(1)
	g.mu.Unlock()

	snap0 := g.Snapshot(0)
	if !snap0.CurrentHand.IsMaoDeOnze || snap0.CurrentHand.MaoDeOnzeTeam != 0 {
		t.Fatalf("expected MaoDeOnze for team 0, got %+v", snap0.CurrentHand)
	}
	for _, team0Seat := range []int{0, 2} {
		for i, c := range snap0.Players[team0Seat].Hand {
			if c.Rank == "" || c.Suit == "" {
				t.Fatalf("MaoDeOnze: expected team 0 seat %d card %d visible to seat 0, got %+v", team0Seat, i, c)
			}
		}
	}
	for _, team1Seat := range []int{1, 3} {
		for i, c := range snap0.Players[team1Seat].Hand {
			if c.Rank != "" || c.Suit != "" {
				t.Fatalf("MaoDeOnze: expected opponent seat %d card %d masked to seat 0, got %+v", team1Seat, i, c)
			}
		}
	}

	snap1 := g.Snapshot(1)
	for _, maskedSeat := range []int{0, 2, 3} {
		for i, c := range snap1.Players[maskedSeat].Hand {
			if c.Rank != "" || c.Suit != "" {
				t.Fatalf("MaoDeOnze: expected seat %d card %d masked to seat 1, got %+v", maskedSeat, i, c)
			}
		}
	}

	// Mão de Ferro (11x11): all players' hands must be masked in Snapshot(0).
	g.mu.Lock()
	g.points[0] = 11
	g.points[1] = 11
	g.startHandLocked(1)
	g.mu.Unlock()

	ferro := g.Snapshot(0)
	if !ferro.CurrentHand.IsMaoDeFerro {
		t.Fatalf("expected IsMaoDeFerro at 11x11")
	}
	for seat := range ferro.Players {
		for i, c := range ferro.Players[seat].Hand {
			if c.Rank != "" || c.Suit != "" {
				t.Fatalf("MaoDeFerro: expected seat %d card %d masked, got %+v", seat, i, c)
			}
		}
	}
}

func TestFinishedHandGuardsAndSetPlayerName(t *testing.T) {
	g, err := NewGame([]string{"Ana", "CPU-2"}, []bool{false, true})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}

	if g.SetPlayerName(0, "   ") {
		t.Fatal("SetPlayerName should reject blank name")
	}
	if g.SetPlayerName(0, "Ana") {
		t.Fatal("SetPlayerName should return false when unchanged")
	}
	if g.SetPlayerName(99, "Outro") {
		t.Fatal("SetPlayerName should return false for invalid player ID")
	}
	if !g.SetPlayerName(0, "  Bia  ") {
		t.Fatal("SetPlayerName should trim and accept valid new name")
	}
	if got := g.PlayerName(0); got != "Bia" {
		t.Fatalf("PlayerName(0) = %q, want %q", got, "Bia")
	}

	g.mu.Lock()
	g.hand.Turn = 1
	g.hand.PendingRaiseFor = 1
	g.hand.Finished = true
	g.mu.Unlock()

	if cpu, id := g.IsCPUTurn(); cpu || id != -1 {
		t.Fatalf("IsCPUTurn on finished hand = (%v, %d), want (false, -1)", cpu, id)
	}
	if err := g.RespondTruco(1, true); err == nil {
		t.Fatal("expected RespondTruco on finished hand to fail")
	}

	g.mu.Lock()
	g.ended = true
	g.winnerTeam = 0
	g.mu.Unlock()

	g.StartNewHand()
	if !g.Snapshot(0).MatchFinished {
		t.Fatal("StartNewHand should be a no-op when match is already ended")
	}
}

func TestNewGameFromSnapshotRedealAndAuditRestore(t *testing.T) {
	orig, err := NewGameWithSeed([]string{"A", "B"}, []bool{false, false}, 101, 202)
	if err != nil {
		t.Fatalf("NewGameWithSeed: %v", err)
	}
	redacted := orig.Snapshot(0)
	redacted.MatchPoints = map[int]int{0: 6, 1: 4}
	redacted.HandAudit = &HandAudit{HandNumber: 5, Commitment: "commit-5"}

	restored, err := NewGameFromSnapshot(redacted)
	if err != nil {
		t.Fatalf("NewGameFromSnapshot: %v", err)
	}
	snap := restored.AuthoritativeSnapshot()
	if snap.MatchPoints[0] != 6 || snap.MatchPoints[1] != 4 {
		t.Fatalf("MatchPoints = %v, want 6x4", snap.MatchPoints)
	}
	for seat := range snap.Players {
		if len(snap.Players[seat].Hand) != 3 {
			t.Fatalf("expected redealt 3 cards for seat %d, got %d", seat, len(snap.Players[seat].Hand))
		}
		for i, c := range snap.Players[seat].Hand {
			if c.Rank == "" || c.Suit == "" {
				t.Fatalf("expected valid redealt card at seat %d idx %d, got %+v", seat, i, c)
			}
		}
	}
	if restored.handCount < 5 {
		t.Fatalf("expected handCount restored >= 5 from HandAudit, got %d", restored.handCount)
	}
}

func TestPartnerQAIronHandAndCppBehavior(t *testing.T) {
	g, err := NewGame([]string{"Você", "Opp1", "CPU-Parceiro", "Opp2"}, []bool{false, true, true, true})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}

	// Mixed signal + question ("Tenho zap! Truco?") records signal and answers question.
	author, reply, ok := HandlePartnerChat(g, 0, "Tenho zap! Truco?", "en-US")
	if !ok || author != "CPU-Parceiro" || reply == "" {
		t.Fatalf("expected partner reply on mixed signal+question, got ok=%v author=%q reply=%q", ok, author, reply)
	}
	sig, hasSig := g.PartnerSignalFor(2)
	if !hasSig || sig.Strength != PartnerStrengthManilha {
		t.Fatalf("expected PartnerStrengthManilha, got hasSig=%v sig=%+v", hasSig, sig)
	}

	// In Mão de Ferro (11x11), chat replies in blind mode and CPU never plays face down.
	g.mu.Lock()
	g.points[0] = 11
	g.points[1] = 11
	g.startHandLocked(1)
	g.hand.Round = 2
	g.hand.Turn = 2
	g.hand.TrickResults = []int{0}
	g.mu.Unlock()

	_, ferroReplyPT, okPT := HandlePartnerChat(g, 0, "tem algo?", "pt-BR")
	_, ferroReplyEN, okEN := HandlePartnerChat(g, 0, "got anything?", "en-US")
	if !okPT || !strings.Contains(ferroReplyPT, "Mão de Ferro") {
		t.Fatalf("expected PT-BR Mão de Ferro reply, got ok=%v reply=%q", okPT, ferroReplyPT)
	}
	if !okEN || !strings.Contains(ferroReplyEN, "Iron Hand") {
		t.Fatalf("expected EN-US Iron Hand reply, got ok=%v reply=%q", okEN, ferroReplyEN)
	}

	act := DecideCPUActionCpp(g, 2)
	if act.Kind != "play" {
		t.Fatalf("DecideCPUActionCpp in Mão de Ferro should play face-up, got %+v", act)
	}
}

func TestNewGameFromSnapshotPreservesLegitimateThirdTrickEmptyHand(t *testing.T) {
	orig, err := NewGameWithSeed([]string{"A", "B"}, []bool{false, false}, 77, 88)
	if err != nil {
		t.Fatalf("NewGameWithSeed: %v", err)
	}
	// Construct a legitimate 3rd-trick mid-round state where player 0 already played their 3rd card
	// (0 cards left in hand) and player 1 still holds 1 card to respond.
	orig.mu.Lock()
	orig.hand.Round = 3
	orig.hand.TrickResults = []int{0, 1}
	orig.hand.TrickWins = map[int]int{0: 1, 1: 1}
	orig.hand.Turn = 1
	orig.hand.RoundCards = []PlayedCard{
		{PlayerID: 0, Card: Card{Rank: R3, Suit: Clubs}},
	}
	orig.players[0].Hand = nil
	orig.players[1].Hand = []Card{{Rank: R2, Suit: Hearts}}
	orig.mu.Unlock()

	authSnap := orig.AuthoritativeSnapshot()
	restored, err := NewGameFromSnapshot(authSnap)
	if err != nil {
		t.Fatalf("NewGameFromSnapshot: %v", err)
	}
	got := restored.AuthoritativeSnapshot()
	if got.CurrentHand.Round != 3 {
		t.Fatalf("expected round 3 preserved without redeal, got round=%d", got.CurrentHand.Round)
	}
	if len(got.Players[0].Hand) != 0 || len(got.Players[1].Hand) != 1 || got.Players[1].Hand[0] != (Card{Rank: R2, Suit: Hearts}) {
		t.Fatalf("expected 3rd-trick hands preserved, got P0=%v P1=%v", got.Players[0].Hand, got.Players[1].Hand)
	}
	if len(got.CurrentHand.RoundCards) != 1 || got.CurrentHand.RoundCards[0].PlayerID != 0 {
		t.Fatalf("expected RoundCards preserved, got %+v", got.CurrentHand.RoundCards)
	}
}
