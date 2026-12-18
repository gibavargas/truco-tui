package truco

import (
	"encoding/json"
	"testing"
)

func newMineiroGame(t *testing.T, points0, points1 int) *Game {
	t.Helper()
	g, err := NewGameWithSeedAndVariant([]string{"p1", "p2"}, []bool{false, false}, VariantMineiro, 11, 22)
	if err != nil {
		t.Fatalf("NewGameWithSeedAndVariant: %v", err)
	}
	g.mu.Lock()
	g.points[0] = points0
	g.points[1] = points1
	g.startHandLocked(1) // start = seat 0 (team 0)
	g.mu.Unlock()
	return g
}

func TestVariantParseNormalize(t *testing.T) {
	if got, err := ParseVariant(""); err != nil || got != VariantPaulista {
		t.Fatalf("ParseVariant(\"\") = %q, %v; want paulista", got, err)
	}
	if got, err := ParseVariant(" Mineiro "); err != nil || got != VariantMineiro {
		t.Fatalf("ParseVariant(mineiro) = %q, %v", got, err)
	}
	if _, err := ParseVariant("gaucho"); err == nil {
		t.Fatal("ParseVariant(gaucho) should error")
	}
	if _, err := NewGameWithVariant([]string{"a", "b"}, []bool{false, false}, "gaucho"); err == nil {
		t.Fatal("NewGameWithVariant with unknown variant should error")
	}
}

func TestMineiroFixedManilhaOrder(t *testing.T) {
	zap := Card{Rank: R4, Suit: Clubs}
	copas := Card{Rank: R7, Suit: Hearts}
	espadilha := Card{Rank: RA, Suit: Spades}
	picaFumo := Card{Rank: R7, Suit: Diamonds}
	three := Card{Rank: R3, Suit: Clubs}

	ordered := []Card{zap, copas, espadilha, picaFumo, three}
	for i := 0; i+1 < len(ordered); i++ {
		if VariantMineiro.CompareCards(ordered[i], ordered[i+1], "") <= 0 {
			t.Fatalf("%s should beat %s in mineiro", ordered[i], ordered[i+1])
		}
	}
	for _, m := range MineiroManilhas() {
		if !VariantMineiro.IsManilha(m, "") {
			t.Fatalf("%s should be a fixed manilha", m)
		}
	}
}

func TestMineiroCommonCardsOrder(t *testing.T) {
	// Os outros 4, 7 e A são cartas comuns na ordem 3>2>A>K>J>Q>7>6>5>4.
	cases := []struct {
		stronger, weaker Card
	}{
		{Card{Rank: R3, Suit: Diamonds}, Card{Rank: R2, Suit: Clubs}},
		{Card{Rank: R2, Suit: Diamonds}, Card{Rank: RA, Suit: Clubs}}, // A de Paus é comum
		{Card{Rank: RA, Suit: Hearts}, Card{Rank: RK, Suit: Clubs}},
		{Card{Rank: RK, Suit: Diamonds}, Card{Rank: RJ, Suit: Clubs}},
		{Card{Rank: RJ, Suit: Diamonds}, Card{Rank: RQ, Suit: Clubs}},
		{Card{Rank: RQ, Suit: Diamonds}, Card{Rank: R7, Suit: Clubs}}, // 7 de Paus é comum
		{Card{Rank: R7, Suit: Spades}, Card{Rank: R6, Suit: Clubs}},
		{Card{Rank: R6, Suit: Diamonds}, Card{Rank: R5, Suit: Clubs}},
		{Card{Rank: R5, Suit: Diamonds}, Card{Rank: R4, Suit: Spades}}, // 4 de Espadas é comum
	}
	for _, tc := range cases {
		if VariantMineiro.CompareCards(tc.stronger, tc.weaker, "") <= 0 {
			t.Fatalf("%s should beat %s in mineiro", tc.stronger, tc.weaker)
		}
		if VariantMineiro.IsManilha(tc.stronger, "") || VariantMineiro.IsManilha(tc.weaker, "") {
			t.Fatalf("%s/%s should be common cards", tc.stronger, tc.weaker)
		}
	}
	// Empates entre comuns de mesmo valor.
	if got := VariantMineiro.CompareCards(Card{Rank: R3, Suit: Clubs}, Card{Rank: R3, Suit: Hearts}, ""); got != 0 {
		t.Fatalf("3 vs 3 should tie, got %d", got)
	}
	if got := VariantMineiro.CompareCards(Card{Rank: R7, Suit: Clubs}, Card{Rank: R7, Suit: Spades}, ""); got != 0 {
		t.Fatalf("common 7 vs common 7 should tie, got %d", got)
	}
}

func TestMineiroGameStartsWithoutViraStakeTwo(t *testing.T) {
	g := newMineiroGame(t, 0, 0)
	snap := g.Snapshot(0)
	if snap.Variant != VariantMineiro {
		t.Fatalf("snapshot variant = %q, want mineiro", snap.Variant)
	}
	if g.Variant() != VariantMineiro {
		t.Fatalf("game variant = %q", g.Variant())
	}
	if snap.CurrentHand.Stake != 2 {
		t.Fatalf("initial stake = %d, want 2", snap.CurrentHand.Stake)
	}
	if snap.CurrentHand.Vira != (Card{}) || snap.CurrentHand.Manilha != "" {
		t.Fatalf("mineiro must have no vira/manilha, got vira=%+v manilha=%q", snap.CurrentHand.Vira, snap.CurrentHand.Manilha)
	}
	for _, p := range snap.Players {
		if len(p.Hand) != 3 {
			t.Fatalf("player %d hand = %d cards, want 3", p.ID, len(p.Hand))
		}
	}
}

func TestPaulistaRemainsDefault(t *testing.T) {
	g, err := NewGameWithSeed([]string{"p1", "p2"}, []bool{false, false}, 1, 2)
	if err != nil {
		t.Fatalf("NewGameWithSeed: %v", err)
	}
	snap := g.Snapshot(0)
	if snap.Variant != VariantPaulista {
		t.Fatalf("default variant = %q, want paulista", snap.Variant)
	}
	if snap.CurrentHand.Stake != 1 {
		t.Fatalf("paulista initial stake = %d, want 1", snap.CurrentHand.Stake)
	}
	if snap.CurrentHand.Vira.Rank == "" || snap.CurrentHand.Manilha != NextRank(snap.CurrentHand.Vira.Rank) {
		t.Fatalf("paulista vira/manilha broken: %+v", snap.CurrentHand)
	}
	// Escada paulista intacta.
	if VariantPaulista.NextStake(1) != 3 || VariantPaulista.NextStake(3) != 6 ||
		VariantPaulista.NextStake(6) != 9 || VariantPaulista.NextStake(9) != 12 ||
		VariantPaulista.NextStake(12) != 12 {
		t.Fatal("paulista ladder changed")
	}
	if VariantMineiro.NextStake(2) != 4 || VariantMineiro.NextStake(4) != 6 ||
		VariantMineiro.NextStake(6) != 10 || VariantMineiro.NextStake(10) != 12 ||
		VariantMineiro.NextStake(12) != 12 {
		t.Fatal("mineiro ladder wrong")
	}
	if VariantMineiro.RaiseLabel(4) != "truco" || VariantMineiro.RaiseLabel(10) != "dez" ||
		VariantPaulista.RaiseLabel(9) != "nove" {
		t.Fatal("raise labels wrong")
	}
}

func TestMineiroStakeLadderAcceptSequence(t *testing.T) {
	g := newMineiroGame(t, 0, 0)
	asker := g.Snapshot(0).TurnPlayer
	for _, want := range []int{4, 6, 10, 12} {
		responder := 1 - asker
		if err := g.AskTruco(asker); err != nil {
			t.Fatalf("AskTruco to %d: %v", want, err)
		}
		if got := g.Snapshot(0).PendingRaiseTo; got != want {
			t.Fatalf("PendingRaiseTo = %d, want %d", got, want)
		}
		if err := g.RespondTruco(responder, true); err != nil {
			t.Fatalf("RespondTruco accept %d: %v", want, err)
		}
		if got := g.Snapshot(0).CurrentHand.Stake; got != want {
			t.Fatalf("stake = %d, want %d", got, want)
		}
		asker = responder
		g.mu.Lock()
		g.hand.Turn = asker
		g.mu.Unlock()
	}
	if err := g.AskTruco(asker); err == nil {
		t.Fatal("AskTruco at stake 12 should error")
	}
}

func TestMineiroRefuseAwardsPreviousStake(t *testing.T) {
	// Correr entrega o valor anterior: 2, 4, 6 ou 10 conforme o degrau.
	for _, stake := range []int{2, 4, 6, 10} {
		g := newMineiroGame(t, 0, 0)
		g.mu.Lock()
		g.hand.Stake = stake
		g.hand.Turn = 0
		g.mu.Unlock()
		if err := g.AskTruco(0); err != nil {
			t.Fatalf("stake %d AskTruco: %v", stake, err)
		}
		if err := g.RespondTruco(1, false); err != nil {
			t.Fatalf("stake %d RespondTruco refuse: %v", stake, err)
		}
		snap := g.Snapshot(0)
		if snap.MatchPoints[0] != stake || snap.MatchPoints[1] != 0 {
			t.Fatalf("refusing raise from %d: points = %v, want asker +%d", stake, snap.MatchPoints, stake)
		}
	}
}

func TestMineiroRaiseChain(t *testing.T) {
	g := newMineiroGame(t, 0, 0)
	asker := g.Snapshot(0).TurnPlayer
	responder := 1 - asker
	if err := g.AskTruco(asker); err != nil {
		t.Fatalf("AskTruco: %v", err)
	}
	if err := g.RaiseTruco(responder); err != nil {
		t.Fatalf("RaiseTruco: %v", err)
	}
	snap := g.Snapshot(0)
	if snap.CurrentHand.Stake != 4 || snap.PendingRaiseTo != 6 {
		t.Fatalf("after raise: stake=%d pendingTo=%d, want 4/6", snap.CurrentHand.Stake, snap.PendingRaiseTo)
	}
	if err := g.RespondTruco(asker, true); err != nil {
		t.Fatalf("accept raise: %v", err)
	}
	if got := g.Snapshot(0).CurrentHand.Stake; got != 6 {
		t.Fatalf("stake = %d, want 6", got)
	}
}

func TestMineiroMaoDeDezAcceptPlaysForFourNoTruco(t *testing.T) {
	g := newMineiroGame(t, 10, 6)
	snap := g.Snapshot(0)
	if !snap.CurrentHand.IsMaoDeOnze || !snap.CurrentHand.MaoDeOnzePending || snap.CurrentHand.MaoDeOnzeTeam != 0 {
		t.Fatalf("expected mão de dez pending for team 0, got %+v", snap.CurrentHand)
	}
	if snap.CurrentHand.IsMaoDeFerro {
		t.Fatal("10x6 must not be mão de ferro")
	}
	if err := g.PlayCard(snap.TurnPlayer, 0); err == nil {
		t.Fatal("PlayCard should be rejected while mão de dez decision is pending")
	}
	if err := g.RespondMaoDeOnze(1, true); err == nil {
		t.Fatal("opponent must not decide the mão de dez")
	}
	if err := g.RespondSpecialHand(0, true); err != nil {
		t.Fatalf("RespondSpecialHand accept: %v", err)
	}
	snap = g.Snapshot(0)
	if snap.CurrentHand.Stake != 4 || snap.CurrentHand.MaoDeOnzePending {
		t.Fatalf("mão de dez accepted: stake=%d pending=%v, want 4/false", snap.CurrentHand.Stake, snap.CurrentHand.MaoDeOnzePending)
	}
	// Sem pedir truco na mão de dez, para nenhum dos times.
	for _, seat := range []int{0, 1} {
		g.mu.Lock()
		g.hand.Turn = seat
		g.mu.Unlock()
		if err := g.AskTruco(seat); err == nil {
			t.Fatalf("AskTruco by seat %d in mão de dez should error", seat)
		}
		if g.CanAskTrucoByPlayer(seat) {
			t.Fatalf("CanAskTrucoByPlayer(%d) must be false in mão de dez", seat)
		}
		if g.Snapshot(seat).CanAskTruco {
			t.Fatalf("snapshot CanAskTruco must be false in mão de dez (seat %d)", seat)
		}
	}
	if snap.MatchFinished {
		t.Fatal("asking truco in mineiro mão de dez must not end the match")
	}
}

func TestMineiroMaoDeDezRefuseAwardsTwo(t *testing.T) {
	g := newMineiroGame(t, 10, 6)
	if err := g.RespondMaoDeOnze(0, false); err != nil {
		t.Fatalf("refuse mão de dez: %v", err)
	}
	snap := g.Snapshot(0)
	if snap.MatchPoints[0] != 10 || snap.MatchPoints[1] != 8 {
		t.Fatalf("points = %v, want 10x8", snap.MatchPoints)
	}
	// Time continua com 10: próxima mão é mão de dez de novo.
	if !snap.CurrentHand.MaoDeOnzePending || snap.CurrentHand.MaoDeOnzeTeam != 0 {
		t.Fatalf("expected mão de dez again at 10x8, got %+v", snap.CurrentHand)
	}
}

func TestMineiroMaoDeDezRefuseIntoFerro(t *testing.T) {
	g := newMineiroGame(t, 10, 8)
	if err := g.RespondMaoDeOnze(0, false); err != nil {
		t.Fatalf("refuse mão de dez: %v", err)
	}
	snap := g.Snapshot(0)
	if snap.MatchPoints[0] != 10 || snap.MatchPoints[1] != 10 {
		t.Fatalf("points = %v, want 10x10", snap.MatchPoints)
	}
	if !snap.CurrentHand.IsMaoDeFerro || snap.CurrentHand.IsMaoDeOnze || snap.CurrentHand.MaoDeOnzePending {
		t.Fatalf("expected mão de ferro at 10x10, got %+v", snap.CurrentHand)
	}
	if snap.CurrentHand.Stake != 2 {
		t.Fatalf("ferro stake = %d, want 2", snap.CurrentHand.Stake)
	}
}

func TestMineiroMaoDeFerroBlindNoTruco(t *testing.T) {
	g := newMineiroGame(t, 10, 10)
	snap := g.Snapshot(0)
	if !snap.CurrentHand.IsMaoDeFerro || snap.CurrentHand.Stake != 2 {
		t.Fatalf("expected ferro stake 2, got %+v", snap.CurrentHand)
	}
	for i, c := range snap.Players[0].Hand {
		if c.Rank != "" || c.Suit != "" {
			t.Fatalf("ferro card %d must be masked, got %+v", i, c)
		}
	}
	turn := snap.TurnPlayer
	if err := g.AskTruco(turn); err == nil {
		t.Fatal("AskTruco in mineiro ferro should error")
	}
	if g.Snapshot(turn).MatchFinished {
		t.Fatal("asking in mineiro ferro must not be automatic defeat")
	}
	if err := g.PlayCardFaceDown(turn, 0); err == nil {
		t.Fatal("face-down play must be rejected in ferro")
	}
	if err := g.PlayCard(turn, 0); err != nil {
		t.Fatalf("blind play in ferro: %v", err)
	}
}

func TestMineiroMaoDeDezPartnerReveal(t *testing.T) {
	g, err := NewGameWithSeedAndVariant(
		[]string{"p1", "p2", "p3", "p4"}, []bool{false, false, false, false}, VariantMineiro, 3, 4)
	if err != nil {
		t.Fatalf("NewGameWithSeedAndVariant: %v", err)
	}
	g.mu.Lock()
	g.points[0] = 10
	g.points[1] = 4
	g.startHandLocked(3)
	g.mu.Unlock()

	snap := g.Snapshot(0)
	if !snap.CurrentHand.MaoDeOnzePending || snap.CurrentHand.MaoDeOnzeTeam != 0 {
		t.Fatalf("expected mão de dez for team 0, got %+v", snap.CurrentHand)
	}
	for i, c := range snap.Players[2].Hand {
		if c.Rank == "" {
			t.Fatalf("partner card %d should be visible in mão de dez", i)
		}
	}
	for _, seat := range []int{1, 3} {
		for i, c := range snap.Players[seat].Hand {
			if c.Rank != "" {
				t.Fatalf("opponent seat %d card %d must stay masked", seat, i)
			}
		}
	}
	oppSnap := g.Snapshot(1)
	for i, c := range oppSnap.Players[3].Hand {
		if c.Rank != "" {
			t.Fatalf("opponent partner card %d must not be revealed", i)
		}
	}
}

func TestMineiroTrickResolutionUsesFixedManilhas(t *testing.T) {
	cases := []struct {
		name       string
		p0, p1     Card
		wantWinner int
	}{
		{"zap beats 3", Card{Rank: R4, Suit: Clubs}, Card{Rank: R3, Suit: Clubs}, 0},
		{"pica-fumo beats common ace", Card{Rank: RA, Suit: Clubs}, Card{Rank: R7, Suit: Diamonds}, 1},
		{"common 4 loses to 5", Card{Rank: R4, Suit: Spades}, Card{Rank: R5, Suit: Diamonds}, 1},
		{"espadilha beats 3", Card{Rank: R3, Suit: Hearts}, Card{Rank: RA, Suit: Spades}, 1},
	}
	for _, tc := range cases {
		g := &Game{
			variant:    VariantMineiro,
			players:    []Player{{ID: 0, Name: "p1", Team: 0}, {ID: 1, Name: "p2", Team: 1}},
			numPlayers: 2,
			points:     map[int]int{0: 0, 1: 0},
			hand: HandState{
				Stake:           2,
				TrucoByTeam:     -1,
				RaiseRequester:  -1,
				TurnBeforeRaise: -1,
				Round:           1,
				RoundStart:      0,
				TrickWins:       map[int]int{0: 0, 1: 0},
				WinnerTeam:      -1,
				PendingRaiseFor: -1,
				MaoDeOnzeTeam:   -1,
			},
			winnerTeam:      -1,
			lastTrickTeam:   -1,
			lastTrickWinner: -1,
		}
		g.hand.RoundCards = []PlayedCard{
			{PlayerID: 0, Card: tc.p0},
			{PlayerID: 1, Card: tc.p1},
		}
		g.resolveTrickLocked()
		if g.lastTrickWinner != tc.wantWinner {
			t.Fatalf("%s: winner = %d, want %d", tc.name, g.lastTrickWinner, tc.wantWinner)
		}
	}
}

func TestMineiroSnapshotJSONAndRestore(t *testing.T) {
	g := newMineiroGame(t, 0, 0)
	raw, err := json.Marshal(g.AuthoritativeSnapshot())
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	if decoded["Variant"] != "mineiro" {
		t.Fatalf("snapshot JSON Variant = %v, want \"mineiro\"", decoded["Variant"])
	}
	var snap Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("unmarshal into Snapshot: %v", err)
	}
	restored, err := NewGameFromSnapshot(snap)
	if err != nil {
		t.Fatalf("NewGameFromSnapshot mineiro: %v", err)
	}
	if restored.Variant() != VariantMineiro || restored.Snapshot(0).CurrentHand.Stake != 2 {
		t.Fatalf("restored variant/stake = %q/%d", restored.Variant(), restored.Snapshot(0).CurrentHand.Stake)
	}

	// Snapshot antigo sem o campo Variant = paulista.
	delete(decoded, "Variant")
	rawOld, err := json.Marshal(decoded)
	if err != nil {
		t.Fatalf("marshal old snapshot: %v", err)
	}
	var oldSnap Snapshot
	if err := json.Unmarshal(rawOld, &oldSnap); err != nil {
		t.Fatalf("unmarshal old snapshot: %v", err)
	}
	if oldSnap.Variant != "" {
		t.Fatalf("old snapshot variant = %q, want empty", oldSnap.Variant)
	}
	// Mãos do snapshot mineiro são válidas; a restauração deve assumir
	// paulista sem erro (compatibilidade de leitura).
	restoredOld, err := NewGameFromSnapshot(oldSnap)
	if err != nil {
		t.Fatalf("NewGameFromSnapshot old: %v", err)
	}
	if restoredOld.Variant() != VariantPaulista {
		t.Fatalf("old snapshot restored as %q, want paulista", restoredOld.Variant())
	}
}

func TestMineiroHandAuditVerify(t *testing.T) {
	hands := [][]Card{
		{{Rank: R4, Suit: Clubs}, {Rank: R3, Suit: Hearts}, {Rank: R5, Suit: Diamonds}},
		{{Rank: R7, Suit: Hearts}, {Rank: R2, Suit: Spades}, {Rank: R6, Suit: Clubs}},
	}
	nonce := make([]byte, 32)
	for i := range nonce {
		nonce[i] = byte(i + 1)
	}
	audit, reveal := BuildHandAuditForVariant(VariantMineiro, 1, 0, Card{}, "", hands, nonce)
	audit.Reveal = &reveal
	if reveal.Variant != VariantMineiro {
		t.Fatalf("reveal variant = %q", reveal.Variant)
	}
	if err := VerifyHandAudit(audit.Commitment, audit, nil); err != nil {
		t.Fatalf("VerifyHandAudit mineiro: %v", err)
	}
	// Vira forjada numa revelação mineira deve falhar.
	forged := audit
	forgedReveal := reveal
	forgedReveal.Vira = Card{Rank: R7, Suit: Clubs}
	forgedReveal.Manilha = RQ
	forged.Reveal = &forgedReveal
	if err := VerifyHandAudit(forged.Commitment, forged, nil); err == nil {
		t.Fatal("mineiro reveal with vira should fail verification")
	}
}

func TestMineiroCPUEvaluationAndPlay(t *testing.T) {
	strong, medium := countStrongCards(
		[]Card{{Rank: R4, Suit: Clubs}, {Rank: R7, Suit: Hearts}, {Rank: R4, Suit: Spades}},
		VariantMineiro, "")
	if strong != 2 || medium != 0 {
		t.Fatalf("countStrongCards mineiro = %d/%d, want 2/0 (common 4 is weak)", strong, medium)
	}
	if q := evaluateHand([]Card{{Rank: R4, Suit: Clubs}}, VariantMineiro, ""); q < 4.5 {
		t.Fatalf("zap quality = %v, want >= 4.5", q)
	}
	if q := evaluateHand([]Card{{Rank: R4, Suit: Spades}}, VariantMineiro, ""); q != 0 {
		t.Fatalf("common 4 quality = %v, want 0", q)
	}

	// CPU é o último a jogar, adversário liderou com 3: deve matar com o zap.
	g := &Game{
		variant: VariantMineiro,
		players: []Player{
			{ID: 0, Name: "humano", Team: 0, Hand: []Card{{Rank: R5, Suit: Clubs}}},
			{ID: 1, Name: "cpu", CPU: true, Team: 1, Hand: []Card{{Rank: R4, Suit: Diamonds}, {Rank: R4, Suit: Clubs}}},
		},
		numPlayers: 2,
		points:     map[int]int{0: 0, 1: 0},
		hand: HandState{
			Stake:           12, // bloqueia pedido para focar na carta
			TrucoByTeam:     -1,
			RaiseRequester:  -1,
			TurnBeforeRaise: -1,
			Dealer:          0,
			Turn:            1,
			Round:           2,
			RoundStart:      0,
			RoundCards:      []PlayedCard{{PlayerID: 0, Card: Card{Rank: R3, Suit: Clubs}}},
			TrickResults:    []int{0},
			TrickWins:       map[int]int{0: 1, 1: 0},
			WinnerTeam:      -1,
			PendingRaiseFor: -1,
			MaoDeOnzeTeam:   -1,
		},
		winnerTeam:      -1,
		lastTrickTeam:   -1,
		lastTrickWinner: -1,
	}
	act := DecideCPUAction(g, 1)
	if act.Kind != "play" || act.CardIndex != 1 {
		t.Fatalf("CPU action = %+v, want play zap (index 1)", act)
	}
}

func TestMineiroCPURespondsAndMaoDeDezDecision(t *testing.T) {
	mk := func(cpuHand []Card, pendingRaise bool, maoDeDez bool) *Game {
		hand := HandState{
			Stake:           2,
			TrucoByTeam:     -1,
			RaiseRequester:  -1,
			TurnBeforeRaise: -1,
			Dealer:          1,
			Turn:            1,
			Round:           1,
			RoundStart:      0,
			RoundCards:      []PlayedCard{},
			TrickResults:    []int{},
			TrickWins:       map[int]int{0: 0, 1: 0},
			WinnerTeam:      -1,
			PendingRaiseFor: -1,
			MaoDeOnzeTeam:   -1,
		}
		if pendingRaise {
			hand.PendingRaiseFor = 1
			hand.TrucoByTeam = 0
			hand.RaiseRequester = 0
			hand.TurnBeforeRaise = 0
		}
		if maoDeDez {
			hand.IsMaoDeOnze = true
			hand.MaoDeOnzePending = true
			hand.MaoDeOnzeTeam = 1
		}
		return &Game{
			variant: VariantMineiro,
			players: []Player{
				{ID: 0, Name: "humano", Team: 0, Hand: []Card{{Rank: R5, Suit: Clubs}, {Rank: R6, Suit: Clubs}, {Rank: RQ, Suit: Clubs}}},
				{ID: 1, Name: "cpu", CPU: true, Team: 1, Hand: cpuHand},
			},
			numPlayers:      2,
			points:          map[int]int{0: 0, 1: 0},
			hand:            hand,
			winnerTeam:      -1,
			lastTrickTeam:   -1,
			lastTrickWinner: -1,
		}
	}

	zapHand := []Card{{Rank: R4, Suit: Clubs}, {Rank: R4, Suit: Diamonds}, {Rank: R5, Suit: Diamonds}}
	if act := DecideCPUAction(mk(zapHand, true, false), 1); act.Kind != "accept" && act.Kind != "raise" {
		t.Fatalf("CPU with zap facing truco (to 4) = %+v, want accept/raise", act)
	}
	if act := DecideCPUAction(mk(zapHand, false, true), 1); act.Kind != "accept" {
		t.Fatalf("CPU with zap in mão de dez = %+v, want accept", act)
	}
	weakHand := []Card{{Rank: R4, Suit: Diamonds}, {Rank: R5, Suit: Diamonds}, {Rank: R6, Suit: Diamonds}}
	if act := DecideCPUAction(mk(weakHand, false, true), 1); act.Kind != "refuse" {
		t.Fatalf("CPU weak in mão de dez = %+v, want refuse", act)
	}
	// Mão de ferro: CPU joga alguma carta válida, sem pedir truco.
	ferro := mk(weakHand, false, false)
	ferro.hand.IsMaoDeFerro = true
	ferro.points[0], ferro.points[1] = 10, 10
	if act := DecideCPUAction(ferro, 1); act.Kind != "play" || act.CardIndex < 0 || act.CardIndex >= len(weakHand) {
		t.Fatalf("CPU in ferro = %+v, want valid play", act)
	}
}
