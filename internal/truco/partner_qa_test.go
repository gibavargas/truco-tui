package truco

import (
	"strings"
	"testing"
)

func TestParsePartnerMessageQuestionsClaimsAndIntents(t *testing.T) {
	cases := []struct {
		text      string
		pendingQ  bool
		isQ       bool
		strength  PartnerStrength
		intent    PartnerIntent
		wantMatch bool
	}{
		{"Tem algo aí, parceiro?", false, true, PartnerStrengthUnknown, PartnerIntentNone, true},
		{"tá forte?", false, true, PartnerStrengthUnknown, PartnerIntentNone, true},
		{"Got anything?", false, true, PartnerStrengthUnknown, PartnerIntentNone, true},
		{"Tenho zap!", false, false, PartnerStrengthManilha, PartnerIntentNone, true},
		{"tô com manilha e pode pedir truco", false, false, PartnerStrengthManilha, PartnerIntentTruco, true},
		{"tô forte aqui", false, false, PartnerStrengthStrong, PartnerIntentNone, true},
		{"tô mais ou menos", false, false, PartnerStrengthMedium, PartnerIntentNone, true},
		{"não tenho nada, corre!", false, false, PartnerStrengthWeak, PartnerIntentFold, true},
		{"joga virada!", false, false, PartnerStrengthUnknown, PartnerIntentFaceDown, true},
		{"deixa comigo", false, false, PartnerStrengthUnknown, PartnerIntentCover, true},
		{"sim", true, false, PartnerStrengthStrong, PartnerIntentNone, true},
		{"não", true, false, PartnerStrengthWeak, PartnerIntentNone, true},
		{"sim", false, false, PartnerStrengthUnknown, PartnerIntentNone, false},
		{"Boa jogada!", false, false, PartnerStrengthUnknown, PartnerIntentNone, false},
	}

	for _, tc := range cases {
		got := ParsePartnerMessage(tc.text, tc.pendingQ)
		if got.Matched != tc.wantMatch || got.IsQuestion != tc.isQ || got.Strength != tc.strength || got.Intent != tc.intent {
			t.Errorf("ParsePartnerMessage(%q, %v) = %+v, want matched=%v isQ=%v strength=%v intent=%v",
				tc.text, tc.pendingQ, got, tc.wantMatch, tc.isQ, tc.strength, tc.intent)
		}
	}
}

func TestGenerateCPUQuestionAndHandlePartnerChat(t *testing.T) {
	g, err := NewGame([]string{"Você", "CPU-1", "Parceiro-CPU", "CPU-2"}, []bool{false, true, true, true})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}

	// Primeira chamada gera pergunta do parceiro CPU (seat 2).
	author, q, ok := GenerateCPUQuestion(g, 0, "pt-BR")
	if !ok || author != "Parceiro-CPU" || q == "" {
		t.Fatalf("expected CPU partner question, got author=%q q=%q ok=%v", author, q, ok)
	}
	// Não repete pergunta na mesma mão.
	if _, _, ok2 := GenerateCPUQuestion(g, 0, "pt-BR"); ok2 {
		t.Fatalf("expected no duplicate question in same hand")
	}

	// Usuário responde "tenho manilha" -> grava sinal para o CPU parceiro (seat 2).
	replyAuthor, reply, replied := HandlePartnerChat(g, 0, "tenho manilha", "pt-BR")
	if !replied || replyAuthor != "Parceiro-CPU" || reply == "" {
		t.Fatalf("expected CPU partner reply, got author=%q reply=%q ok=%v", replyAuthor, reply, replied)
	}
	sig, hasSig := g.PartnerSignalFor(2)
	if !hasSig || sig.Strength != PartnerStrengthManilha {
		t.Fatalf("expected PartnerStrengthManilha for CPU partner, got hasSig=%v sig=%+v", hasSig, sig)
	}

	// Usuário pergunta "tem algo?" -> CPU responde sem sobrescrever o sinal do usuário.
	_, ans, okAns := HandlePartnerChat(g, 0, "tem algo?", "pt-BR")
	if !okAns || ans == "" {
		t.Fatalf("expected answer to user question")
	}
	sigAfter, _ := g.PartnerSignalFor(2)
	if sigAfter.Strength != PartnerStrengthManilha {
		t.Fatalf("user question should not erase previous signal; got %+v", sigAfter)
	}

	// Nova mão limpa sinais e permite nova pergunta.
	g.StartNewHand()
	if _, hasSig := g.PartnerSignalFor(2); hasSig {
		t.Fatalf("expected partner signals to reset on new hand")
	}
	if _, _, ok3 := GenerateCPUQuestion(g, 0, "pt-BR"); !ok3 {
		t.Fatalf("expected CPU partner to be able to ask again on new hand")
	}
}

func TestCPUFaceDownWhenLastToPlayAndTeamLeading(t *testing.T) {
	g, err := NewGame([]string{"P0", "P1", "P2", "P3"}, []bool{false, true, true, true})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}

	g.mu.Lock()
	g.hand.Manilha = R4
	g.hand.Round = 2
	g.hand.Stake = 12 // foca na escolha de carta
	g.hand.Turn = 2
	g.hand.TrickResults = []int{0}
	g.hand.TrickWins = map[int]int{0: 1, 1: 0}
	g.hand.RoundCards = []PlayedCard{
		{PlayerID: 3, Card: Card{Rank: R7, Suit: Spades}},
		{PlayerID: 0, Card: Card{Rank: R3, Suit: Hearts}}, // parceiro (time 0) lidera
		{PlayerID: 1, Card: Card{Rank: RK, Suit: Clubs}},
	}
	g.players[2].Hand = []Card{
		{Rank: R5, Suit: Diamonds}, // mais fraca
		{Rank: R4, Suit: Clubs},    // zap
	}
	g.mu.Unlock()

	for name, decide := range map[string]func(*Game, int) CPUAction{
		"go":  DecideCPUAction,
		"cpp": DecideCPUActionCpp,
	} {
		act := decide(g, 2)
		if act.Kind != "play_facedown" || act.CardIndex != 0 {
			t.Errorf("[%s] expected play_facedown of weakest card (idx 0) as last player when team leads in R2, got %+v", name, act)
		}
	}
}

func TestCPUFaceDownWhenCannotBeatTableInRound2(t *testing.T) {
	g, err := NewGame([]string{"P0", "P1"}, []bool{true, true})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}

	g.mu.Lock()
	g.hand.Manilha = R4
	g.hand.Round = 2
	g.hand.Stake = 12
	g.hand.Turn = 0
	g.hand.TrickResults = []int{0} // vencemos a 1ª
	g.hand.TrickWins = map[int]int{0: 1, 1: 0}
	g.hand.RoundCards = []PlayedCard{
		{PlayerID: 1, Card: Card{Rank: R4, Suit: Clubs}}, // adversário jogou Zap
	}
	g.players[0].Hand = []Card{
		{Rank: R6, Suit: Hearts},
		{Rank: R2, Suit: Spades},
	}
	g.mu.Unlock()

	for name, decide := range map[string]func(*Game, int) CPUAction{
		"go":  DecideCPUAction,
		"cpp": DecideCPUActionCpp,
	} {
		act := decide(g, 0)
		if act.Kind != "play_facedown" || act.CardIndex != 0 {
			t.Errorf("[%s] expected play_facedown of weakest card when table cannot be beaten in R2, got %+v", name, act)
		}
	}
}

// No 2x2, depois de fazer a 1ª vaza, abrir a 2ª com a carta fraca VIRADA
// guarda a forte (Zap) para a 3ª — ou para o parceiro cobrir. (No 1x1 isso
// não vale: a virada entrega a vaza e a mão vira uma carta contra uma carta;
// lá quem abre com a forte tem duas chances de fechar.)
func TestCPULeadsFaceDownRound2AfterWinningRound1WithStrongBackup(t *testing.T) {
	g, err := NewGame([]string{"P0", "P1", "P2", "P3"}, []bool{true, true, true, true})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}

	g.mu.Lock()
	g.hand.Manilha = R4
	g.hand.Round = 2
	g.hand.Stake = 12
	g.hand.Turn = 0
	g.hand.TrickResults = []int{0} // fizemos a primeira
	g.hand.TrickWins = map[int]int{0: 1, 1: 0}
	g.hand.RoundCards = nil
	g.players[0].Hand = []Card{
		{Rank: R5, Suit: Diamonds}, // carta fraca para esconder
		{Rank: R4, Suit: Clubs},    // Zap guardado para a 3ª
	}
	g.mu.Unlock()

	for name, decide := range map[string]func(*Game, int) CPUAction{
		"go":  DecideCPUAction,
		"cpp": DecideCPUActionCpp,
	} {
		act := decide(g, 0)
		if act.Kind != "play_facedown" || act.CardIndex != 0 {
			t.Errorf("[%s] expected strategic face-down lead (idx 0) in R2 after winning R1 with Zap backup, got %+v", name, act)
		}
	}
}

// Regra oficial de empates (red-team 19/12/2026): empatar a 2ª vaza NÃO fecha
// a mão — só o empate da 3ª vaza decide. Tendo feito a 1ª e sem carta que
// vença a mesa, a CPU descarta a fraca VIRADA e guarda a forte para a 3ª
// (decisiva; se a 3ª empatar, leva quem fez a 1ª — nós).
func TestCPULeadsFaceDownRound2AfterWinningRound1WhenTableCannotBeBeaten(t *testing.T) {
	g, err := NewGame([]string{"P0", "P1"}, []bool{true, true})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}

	g.mu.Lock()
	g.hand.Manilha = R4
	g.hand.Round = 2
	g.hand.Stake = 12
	g.hand.Turn = 0
	g.hand.TrickResults = []int{0} // vencemos a 1ª
	g.hand.TrickWins = map[int]int{0: 1, 1: 0}
	g.hand.RoundCards = []PlayedCard{
		{PlayerID: 1, Card: Card{Rank: R3, Suit: Hearts}},
	}
	g.players[0].Hand = []Card{
		{Rank: R5, Suit: Clubs},
		{Rank: R3, Suit: Spades}, // empata o 3♥, mas guardar para a 3ª vale mais
	}
	g.mu.Unlock()

	for name, decide := range map[string]func(*Game, int) CPUAction{
		"go":  DecideCPUAction,
		"cpp": DecideCPUActionCpp,
	} {
		act := decide(g, 0)
		if act.Kind != "play_facedown" || act.CardIndex != 0 {
			t.Errorf("[%s] expected face-down discard of weakest (idx 0), keeping the 3 for R3, got %+v", name, act)
		}
	}
}

// Tendo PERDIDO a 1ª vaza, na 2ª vaza empatar mantém a mão viva (a 3ª
// decide) — entregar a vaza de virada encerra a mão na hora.
func TestCPUTiesInRound2AfterLosingRound1ToStayAlive(t *testing.T) {
	g, err := NewGame([]string{"P0", "P1"}, []bool{true, true})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}

	g.mu.Lock()
	g.hand.Manilha = R4
	g.hand.Round = 2
	g.hand.Stake = 12
	g.hand.Turn = 1
	g.hand.TrickResults = []int{0} // perdemos a 1ª (time 0 fez)
	g.hand.TrickWins = map[int]int{0: 1, 1: 0}
	g.hand.RoundCards = []PlayedCard{
		{PlayerID: 0, Card: Card{Rank: RQ, Suit: Hearts}}, // adversário abriu com Q♥
	}
	g.players[1].Hand = []Card{
		{Rank: R6, Suit: Spades}, // não mata a mesa
		{Rank: RQ, Suit: Clubs},  // empata a mesa: mão segue para a 3ª
	}
	g.mu.Unlock()

	for name, decide := range map[string]func(*Game, int) CPUAction{
		"go":  DecideCPUAction,
		"cpp": DecideCPUActionCpp,
	} {
		act := decide(g, 1)
		if act.Kind != "play" || act.CardIndex != 1 {
			t.Errorf("[%s] expected face-up tie with Q♣ (idx 1) to keep the hand alive, got %+v", name, act)
		}
	}
}

func TestPartnerSignalGuidesTrucoOutcome(t *testing.T) {
	// Cenário 1: CPU tem mão fraca (sem manilha), adversário pediu truco.
	// Se parceiro disse "não tenho nada / corre", CPU deve recusar.
	g1, err := NewGame([]string{"Human", "Opp1", "CPU-Partner", "Opp2"}, []bool{false, true, true, true})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	g1.mu.Lock()
	g1.hand.Manilha = R4
	g1.hand.Stake = 1
	g1.hand.PendingRaiseFor = 0
	g1.hand.TrucoByTeam = 1
	g1.players[2].Hand = []Card{
		{Rank: R5, Suit: Clubs},
		{Rank: R6, Suit: Hearts},
		{Rank: R7, Suit: Spades},
	}
	g1.mu.Unlock()
	g1.SetPartnerSignal(0, PartnerSignal{Strength: PartnerStrengthWeak, Intent: PartnerIntentFold})

	for name, decide := range map[string]func(*Game, int) CPUAction{
		"go":  DecideCPUAction,
		"cpp": DecideCPUActionCpp,
	} {
		act := decide(g1, 2)
		if act.Kind != "refuse" {
			t.Errorf("[%s] expected refuse when weak hand + partner claims weak/fold, got %+v", name, act)
		}
	}

	// Cenário 2: mesma mão fraca da CPU, mas parceiro afirmou "tenho manilha" e "pede truco" -> CPU aceita!
	g1.SetPartnerSignal(0, PartnerSignal{Strength: PartnerStrengthManilha, Intent: PartnerIntentTruco})
	for name, decide := range map[string]func(*Game, int) CPUAction{
		"go":  DecideCPUAction,
		"cpp": DecideCPUActionCpp,
	} {
		act := decide(g1, 2)
		if act.Kind != "accept" && act.Kind != "raise" {
			t.Errorf("[%s] expected accept/raise when partner claims Manilha+Truco, got %+v", name, act)
		}
	}
}

// CPU chat must follow the session locale: English lines for en-US,
// Portuguese unchanged for pt-BR (both variants share the same lines).
func TestCPUChatFollowsLocale(t *testing.T) {
	ptMarkers := []string{"parceiro", "Tem algo", "Beleza", "Fechado", "Entendido", "Tranquilo", "Vish", "Bora", "Show"}

	// Single-word markers match whole words ("tô" -> "to" must not hit
	// English "to"); phrases match as substrings.
	hasMarker := func(line, marker string) bool {
		normLine, normMarker := normalizePartnerText(line), normalizePartnerText(marker)
		if strings.Contains(normMarker, " ") {
			return strings.Contains(normLine, normMarker)
		}
		return containsWord(normLine, normMarker)
	}
	assertNoPT := func(t *testing.T, label, line string) {
		t.Helper()
		for _, m := range ptMarkers {
			if hasMarker(line, m) {
				t.Errorf("%s: English line %q contains Portuguese marker %q", label, line, m)
			}
		}
	}

	for _, variant := range []Variant{VariantPaulista, VariantMineiro} {
		g, err := NewGameWithVariant([]string{"You", "CPU-opp-1", "CPU-partner", "CPU-opp-2"},
			[]bool{false, true, true, true}, variant)
		if err != nil {
			t.Fatalf("NewGameWithVariant(%s): %v", variant, err)
		}
		author, q, ok := GenerateCPUQuestion(g, 0, "en-US")
		if !ok || author != "CPU-partner" || q == "" {
			t.Fatalf("%s: expected EN CPU question, got author=%q q=%q ok=%v", variant, author, q, ok)
		}
		assertNoPT(t, "question", q)

		for _, msg := range []string{"Got anything?", "I have manilha", "I'm weak", "Play face-down", "Call truco"} {
			_, reply, replied := HandlePartnerChat(g, 0, msg, "en-US")
			if !replied || reply == "" {
				t.Fatalf("%s: expected EN reply to %q", variant, msg)
			}
			assertNoPT(t, "reply to "+msg, reply)
		}
	}

	// pt-BR stays Portuguese.
	g, err := NewGame([]string{"Você", "CPU-1", "Parceiro-CPU", "CPU-2"}, []bool{false, true, true, true})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	_, q, ok := GenerateCPUQuestion(g, 0, "pt-BR")
	if !ok || q == "" {
		t.Fatalf("expected PT CPU question")
	}
	found := false
	for _, m := range ptMarkers {
		if hasMarker(q, m) {
			found = true
		}
	}
	if !found {
		t.Errorf("pt-BR question %q lost its Portuguese wording", q)
	}
}
