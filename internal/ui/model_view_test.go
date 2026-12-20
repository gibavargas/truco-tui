package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"truco-tui/internal/truco"
)

func newUIModelForTest(t *testing.T) UIModel {
	t.Helper()
	// Jogo com semente: primeiro entregador fixo (assento 0), então a mão
	// começa no assento 1 — em partida real o primeiro entregador é sorteado.
	g, err := truco.NewGameWithSeed([]string{"Jogador-1", "Jogador-2"}, []bool{false, false}, 7, 11)
	if err != nil {
		t.Fatalf("NewGame() error: %v", err)
	}
	m := InitialModel(g)
	m.width = 100
	m.height = 35
	return m
}

func newUIModelForFourPlayers(t *testing.T) UIModel {
	t.Helper()
	// Jogo com semente: primeiro entregador fixo (assento 0), então a mão
	// começa no assento 1 — em partida real o primeiro entregador é sorteado.
	g, err := truco.NewGameWithSeedAndVariant(
		[]string{"joao", "CPU-2", "CPU-3", "CPU-4"},
		[]bool{false, true, true, true},
		truco.VariantPaulista, 7, 11,
	)
	if err != nil {
		t.Fatalf("NewGame(4p) error: %v", err)
	}
	m := InitialModel(g)
	m.width = 113
	m.height = 41
	return m
}

func keyRune(r rune) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
}

func TestTabCycle(t *testing.T) {
	m := newUIModelForTest(t)

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(UIModel)
	if m.activeTab != "chat" {
		t.Fatalf("activeTab after 1st TAB = %q, want %q", m.activeTab, "chat")
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(UIModel)
	if m.activeTab != "log" {
		t.Fatalf("activeTab after 2nd TAB = %q, want %q", m.activeTab, "log")
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(UIModel)
	if m.activeTab != "mesa" {
		t.Fatalf("activeTab after 3rd TAB = %q, want %q", m.activeTab, "mesa")
	}
}

func TestInvalidPlayShowsErrorInStatus(t *testing.T) {
	m := newUIModelForTest(t)

	// No estado inicial de NewGame, a mão começa no jogador 2 (seat 1),
	// então seat 0 jogar carta deve gerar erro de turno.
	updated, _ := m.Update(keyRune('1'))
	m = updated.(UIModel)

	if m.err == nil {
		t.Fatalf("expected m.err after invalid play, got nil")
	}
	if !strings.Contains(m.err.Error(), "não é a vez") {
		t.Fatalf("unexpected error message: %q", m.err.Error())
	}

	view := m.View()
	if !strings.Contains(view, "Erro:") {
		t.Fatalf("view should contain status error marker; view=%q", view)
	}
}

func TestViewReflectsSelectedTabPanel(t *testing.T) {
	m := newUIModelForTest(t)

	// chat
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(UIModel)
	view := m.View()
	if !strings.Contains(view, "CHAT:") && !strings.Contains(view, "CHAT (offline)") {
		t.Fatalf("chat panel not rendered; view=%q", view)
	}

	// log
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(UIModel)
	view = m.View()
	expectedLogSummary := lastLine(m.snapshot.Logs)
	if expectedLogSummary == "" {
		expectedLogSummary = "sem eventos recentes"
	}
	if !strings.Contains(view, expectedLogSummary) && !strings.Contains(view, "LOG DA PARTIDA") {
		t.Fatalf("log panel not rendered; view=%q", view)
	}
}

func TestChatInputCursorEditing(t *testing.T) {
	m := newUIModelForTest(t)

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(UIModel)

	updated, _ = m.Update(keyRune('a'))
	m = updated.(UIModel)
	updated, _ = m.Update(keyRune('b'))
	m = updated.(UIModel)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	m = updated.(UIModel)
	updated, _ = m.Update(keyRune('X'))
	m = updated.(UIModel)

	if m.chatInput != "aXb" {
		t.Fatalf("chatInput = %q, want %q", m.chatInput, "aXb")
	}
	if m.chatCursor != 2 {
		t.Fatalf("chatCursor = %d, want %d", m.chatCursor, 2)
	}
}

func TestChatEnterAppendsLocalMessage(t *testing.T) {
	m := newUIModelForTest(t)

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(UIModel)
	updated, _ = m.Update(keyRune('o'))
	m = updated.(UIModel)
	updated, _ = m.Update(keyRune('i'))
	m = updated.(UIModel)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(UIModel)

	if m.chatInput != "" {
		t.Fatalf("chatInput after Enter = %q, want empty", m.chatInput)
	}
	if len(m.chatLog) == 0 {
		t.Fatalf("expected chat log message after Enter")
	}
	last := m.chatLog[len(m.chatLog)-1]
	if !strings.Contains(last, "Jogador-1: oi") {
		t.Fatalf("unexpected chat message %q", last)
	}
}

func TestGameplayShortcutDoesNotPlayWhileTypingInChat(t *testing.T) {
	m := newUIModelForTest(t)

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(UIModel)
	updated, _ = m.Update(keyRune('1'))
	m = updated.(UIModel)

	if m.chatInput != "1" {
		t.Fatalf("chatInput = %q, want %q", m.chatInput, "1")
	}
	if m.err != nil {
		t.Fatalf("did not expect gameplay error while in chat, got %v", m.err)
	}
}

func TestScoreHistoryFromLogsMatchesAllLocales(t *testing.T) {
	logs := []string{
		"abc",
		"Mão encerrada: time 1 ganhou 1 ponto(s).",
		"foo",
		"Hand ended: team 2 gained 3 points.",
		"Partida encerrada: time 1 venceu!",
		"Match ended: team 2 won!",
	}
	got := scoreHistoryFromLogs(logs, 3)
	if len(got) != 3 {
		t.Fatalf("scoreHistoryFromLogs len=%d, want 3 (got=%v)", len(got), got)
	}
}

func TestLeadingCardIndexes(t *testing.T) {
	manilha := truco.RA
	played := []truco.PlayedCard{
		{PlayerID: 0, Card: truco.Card{Rank: truco.R7, Suit: truco.Spades}},
		{PlayerID: 1, Card: truco.Card{Rank: truco.R2, Suit: truco.Hearts}},
		{PlayerID: 2, Card: truco.Card{Rank: truco.RA, Suit: truco.Clubs}}, // manilha, strongest
	}

	got := leadingCardIndexes(played, manilha)
	if !got[2] {
		t.Fatalf("expected index 2 to be leading")
	}
	if got[0] || got[1] {
		t.Fatalf("unexpected leading index map: %+v", got)
	}
}

func TestCompactLayoutRendersAt80x24(t *testing.T) {
	m := newUIModelForTest(t)
	m.width = 80
	m.height = 24
	view := m.View()
	if !strings.Contains(view, "TRUCO PAULISTA") {
		t.Fatalf("compact view missing header; view=%q", view)
	}
	if !strings.Contains(view, "Abas:") {
		t.Fatalf("compact view missing tabs; view=%q", view)
	}
}

func TestComputeLayoutProfiles(t *testing.T) {
	lpCompact := computeLayout(80, 24)
	if !lpCompact.compact {
		t.Fatalf("80x24 should be compact profile")
	}
	if lpCompact.panelLines != 1 {
		t.Fatalf("compact panelLines = %d, want 1", lpCompact.panelLines)
	}

	lpLarge := computeLayout(113, 41)
	if lpLarge.compact {
		t.Fatalf("113x41 should not be compact profile")
	}
	if lpLarge.panelLines != 3 {
		t.Fatalf("non-compact panelLines = %d, want 3", lpLarge.panelLines)
	}
}

func TestViewFitsBoundsAcrossTerminalSizes(t *testing.T) {
	m := newUIModelForFourPlayers(t)
	sizes := []struct {
		w int
		h int
	}{
		{80, 24},
		{90, 28},
		{113, 41},
		{140, 50},
	}

	for _, sz := range sizes {
		assertViewFitsBounds(t, &m, sz.w, sz.h)
	}
}

func TestViewShowsCurrentTurnClues(t *testing.T) {
	m := newUIModelForFourPlayers(t)
	view := m.View()
	if !strings.Contains(view, "Vez:") {
		t.Fatalf("turn badge is missing: view=%q", view)
	}
	if !strings.Contains(view, "▶") {
		t.Fatalf("active-player marker is missing: view=%q", view)
	}
}

func TestHelpControlsOfflineOmitsOnlineCommands(t *testing.T) {
	m := newUIModelForTest(t)
	line := m.helpControls()
	if strings.Contains(line, "/host") || strings.Contains(line, "/invite") {
		t.Fatalf("offline help should not show online commands: %q", line)
	}
}

func TestHelpControlsOnlineHostShowsGovernanceCommands(t *testing.T) {
	m := newUIModelForTest(t)
	m.isOnline = true
	m.isHost = true
	line := m.helpControls()
	if !strings.Contains(line, "/host") || !strings.Contains(line, "/invite") {
		t.Fatalf("online host help should show governance commands: %q", line)
	}
}

func TestTablePanelShowsCurrentActionSummary(t *testing.T) {
	m := newUIModelForTest(t)
	m.snapshot.TurnPlayer = m.snapshot.Players[m.localPlayerIdx].ID

	panel := m.renderTabPanel(100, 3)
	if !strings.Contains(panel, "Ações:") {
		t.Fatalf("table panel should show action summary: %q", panel)
	}
	if !strings.Contains(panel, "[1-3]") {
		t.Fatalf("table panel should advertise playable card keys: %q", panel)
	}
}

func TestCompactLogPanelShowsLatestErrorInsteadOfOnlyHeader(t *testing.T) {
	m := newUIModelForTest(t)
	m.activeTab = "log"
	m.errorLog = []string{"Erro: conexão perdida"}

	panel := m.renderTabPanel(80, 1)
	if !strings.Contains(panel, "conexão perdida") {
		t.Fatalf("compact log panel should surface latest error: %q", panel)
	}
}

func TestRoleLaneIncludesLocalRole(t *testing.T) {
	m := newUIModelForFourPlayers(t)
	roleLane := m.renderRoleLane(120)
	if !strings.Contains(strings.ToLower(roleLane), "você") &&
		!strings.Contains(strings.ToLower(roleLane), "you") {
		t.Fatalf("role lane should contain local role marker: %q", roleLane)
	}
}

func TestViewHighlightsLeadingRoundCard(t *testing.T) {
	m := newUIModelForFourPlayers(t)
	m.snapshot.CurrentHand.Manilha = truco.RA
	m.snapshot.CurrentHand.RoundCards = []truco.PlayedCard{
		{PlayerID: 0, Card: truco.Card{Rank: truco.R7, Suit: truco.Spades}},
		{PlayerID: 1, Card: truco.Card{Rank: truco.RA, Suit: truco.Clubs}}, // strongest
	}

	view := m.View()
	if !strings.Contains(view, "★") {
		t.Fatalf("leading-card marker is missing: view=%q", view)
	}
}

func TestOnlineFaceDownKeyRoutesWhenAvailable(t *testing.T) {
	m := onlineMatchModel{
		mode:    onlineModeHost,
		UIModel: newUIModelForTest(t),
	}
	m.snapshot.CurrentHand.Round = 2
	m.snapshot.PendingRaiseFor = -1
	m.snapshot.TurnPlayer = m.snapshot.Players[m.localPlayerIdx].ID

	if !m.canFaceDownNow() {
		t.Fatalf("expected face-down action to be available in test setup")
	}

	updated, _ := m.Update(keyRune('v'))
	m = updated.(onlineMatchModel)
	if !m.faceDownMode {
		t.Fatalf("expected face-down mode to toggle on in online match")
	}
}

func TestShowsTrickEndOverlay(t *testing.T) {
	// Jogo com semente: primeiro entregador fixo (assento 0), então a mão
	// começa no assento 1 — em partida real o primeiro entregador é sorteado.
	g, err := truco.NewGameWithSeed([]string{"Jogador-1", "Jogador-2"}, []bool{false, false}, 7, 11)
	if err != nil {
		t.Fatalf("NewGame() error: %v", err)
	}
	m := InitialModel(g)
	m.width = 100
	m.height = 35

	s := g.Snapshot(0)
	first := s.TurnPlayer
	second := 1 - first
	if err := g.PlayCard(first, 0); err != nil {
		t.Fatalf("PlayCard(first): %v", err)
	}
	if err := g.PlayCard(second, 0); err != nil {
		t.Fatalf("PlayCard(second): %v", err)
	}

	updated, _ := m.Update(syncMsg{snapshot: g.Snapshot(0)})
	m = updated.(UIModel)
	if m.trickOverlayMsg == "" {
		t.Fatalf("expected trick overlay active")
	}
	view := m.View()
	if !strings.Contains(view, "Fim da vaza") &&
		!strings.Contains(view, "Recolhendo vaza...") &&
		!strings.Contains(view, "Recolhendo vaza para") {
		t.Fatalf("expected trick end transition overlay; view=%q", view)
	}
	if strings.Contains(view, "Recolhendo vaza...") || strings.Contains(view, "Recolhendo vaza para") {
		return
	}

	if m.snapshot.LastTrickTie {
		if !strings.Contains(view, "empatou") {
			t.Fatalf("expected tie message; view=%q", view)
		}
		return
	}
	localTeam := m.snapshot.Players[m.localPlayerIdx].Team
	if m.snapshot.LastTrickTeam == localTeam {
		if !strings.Contains(view, "sua equipe") {
			t.Fatalf("expected own-team message; view=%q", view)
		}
		return
	}
	if !strings.Contains(view, "equipe adversaria") {
		t.Fatalf("expected opponent-team message; view=%q", view)
	}
}

func TestTrucoKeyRaisesWhenLocalTeamMustRespond(t *testing.T) {
	// Jogo com semente: primeiro entregador fixo (assento 0), então a mão
	// começa no assento 1 — em partida real o primeiro entregador é sorteado.
	g, err := truco.NewGameWithSeed([]string{"Jogador-1", "Jogador-2"}, []bool{false, false}, 7, 11)
	if err != nil {
		t.Fatalf("NewGame() error: %v", err)
	}
	m := InitialModel(g)
	m.width = 100
	m.height = 35

	// Local (seat 0) precisa responder pedido do adversário e [t] deve subir.
	turn := g.Snapshot(0).TurnPlayer
	if turn != 1 {
		if err := g.PlayCard(turn, 0); err != nil {
			t.Fatalf("PlayCard(turn) to rotate turn: %v", err)
		}
	}
	if got := g.Snapshot(0).TurnPlayer; got != 1 {
		t.Fatalf("expected opponent turn before ask, got %d", got)
	}
	if err := g.AskTruco(1); err != nil {
		t.Fatalf("AskTruco(opponent): %v", err)
	}

	updated, _ := m.Update(syncMsg{snapshot: g.Snapshot(0)})
	m = updated.(UIModel)
	updated, _ = m.Update(keyRune('t'))
	m = updated.(UIModel)

	s := g.Snapshot(0)
	if s.CurrentHand.Stake != 3 {
		t.Fatalf("stake after raise = %d, want 3", s.CurrentHand.Stake)
	}
	if s.PendingRaiseFor != 1 {
		t.Fatalf("pending team after raise = %d, want 1", s.PendingRaiseFor)
	}
	if s.PendingRaiseTo != 6 {
		t.Fatalf("pending raise-to = %d, want 6", s.PendingRaiseTo)
	}
	if m.err != nil {
		t.Fatalf("did not expect error, got %v", m.err)
	}
}

func TestGameplayInputIsBlockedDuringTrickOverlay(t *testing.T) {
	m := newUIModelForTest(t)
	m.trickOverlayMsg = "Vaza 1: ponto da sua equipe."

	updated, _ := m.Update(keyRune('1'))
	m = updated.(UIModel)

	if m.err != nil {
		t.Fatalf("expected no gameplay error while overlay is active, got: %v", m.err)
	}
}

func TestViewFitsAtLeast100ResolutionCombinations(t *testing.T) {
	m := newUIModelForFourPlayers(t)
	widths := []int{80, 84, 88, 92, 96, 100, 104, 108, 112, 116}
	heights := []int{24, 26, 28, 30, 32, 34, 36, 38, 40, 42}

	count := 0
	for _, w := range widths {
		for _, h := range heights {
			assertViewFitsBounds(t, &m, w, h)
			count++
		}
	}
	if count < 100 {
		t.Fatalf("expected at least 100 resolution combinations, got %d", count)
	}
}

func assertViewFitsBounds(t *testing.T, m *UIModel, w, h int) {
	t.Helper()
	m.width = w
	m.height = h
	view := m.View()
	lines := strings.Split(view, "\n")

	if len(lines) != h {
		t.Fatalf("view height mismatch at %dx%d: got %d lines", w, h, len(lines))
	}
	for i, line := range lines {
		if got := lipgloss.Width(line); got != w {
			t.Fatalf("line %d width mismatch at %dx%d: width=%d", i+1, w, h, got)
		}
	}
}

func cardAppearsInPlainView(plain string, c truco.Card) bool {
	sym := cardSuitGlyph(c.Suit)
	rank := string(c.Rank)
	return strings.Contains(plain, rank+sym) || strings.Contains(plain, rank+" "+sym)
}

func TestLocalHandCardsAlwaysVisibleAcrossResolutions(t *testing.T) {
	resolutions := []struct {
		w int
		h int
	}{
		{64, 18},
		{72, 20},
		{80, 24},
		{80, 35},
		{80, 50},
		{90, 28},
		{100, 30},
		{104, 32},
		{105, 33},
		{108, 34},
		{113, 41},
		{120, 36},
		{140, 45}, // exact reported bug dimension
		{160, 24}, // ultra-wide short
		{180, 33}, // wide near compact boundary
		{200, 50},
	}

	buildTwoPlayerWithPile := func() UIModel {
		g, err := truco.NewGameWithSeed([]string{"joao", "CPU-2"}, []bool{false, true}, 7, 11)
		if err != nil {
			t.Fatalf("NewGame(2p) error: %v", err)
		}
		m := InitialModel(g)
		m.dealFrames = 0
		m.snapshot.TurnPlayer = 0
		m.snapshot.CurrentHand.Turn = 0
		m.snapshot.CurrentHand.Round = 2
		m.snapshot.CurrentHand.Vira = truco.Card{Rank: truco.RQ, Suit: truco.Diamonds}
		m.snapshot.CurrentHand.Manilha = truco.RJ
		m.snapshot.Players[0].Hand = []truco.Card{
			{Rank: truco.RA, Suit: truco.Spades},
			{Rank: truco.R7, Suit: truco.Hearts},
		}
		m.snapshot.Players[1].Hand = []truco.Card{
			{Rank: truco.R4, Suit: truco.Clubs},
			{Rank: truco.R5, Suit: truco.Diamonds},
		}
		m.snapshot.TrickPiles = []truco.TrickPile{
			{Winner: 0, Team: 0, Round: 1, Cards: []truco.PlayedCard{
				{PlayerID: 0, Card: truco.Card{Rank: truco.R3, Suit: truco.Clubs}},
				{PlayerID: 1, Card: truco.Card{Rank: truco.R6, Suit: truco.Spades}},
			}},
		}
		return m
	}

	buildFourPlayerBusy := func() UIModel {
		m := newUIModelForFourPlayers(t)
		m.dealFrames = 0
		m.snapshot.TurnPlayer = 0
		m.snapshot.CurrentHand.Turn = 0
		m.snapshot.CurrentHand.Round = 3
		m.snapshot.CurrentHand.Vira = truco.Card{Rank: truco.R4, Suit: truco.Clubs}
		m.snapshot.CurrentHand.Manilha = truco.R5
		m.snapshot.Players[0].Hand = []truco.Card{
			{Rank: truco.RK, Suit: truco.Hearts},
			{Rank: truco.R2, Suit: truco.Spades},
			{Rank: truco.R6, Suit: truco.Diamonds},
		}
		m.snapshot.CurrentHand.RoundCards = []truco.PlayedCard{
			{PlayerID: 1, Card: truco.Card{Rank: truco.R7, Suit: truco.Clubs}},
			{PlayerID: 2, Card: truco.Card{Rank: truco.R5, Suit: truco.Spades}}, // leading manilha
			{PlayerID: 3, Card: truco.Card{Rank: truco.R3, Suit: truco.Diamonds}},
		}
		m.snapshot.TrickPiles = []truco.TrickPile{
			{Winner: 0, Team: 0, Round: 1, Cards: []truco.PlayedCard{{PlayerID: 0}, {PlayerID: 1}, {PlayerID: 2}, {PlayerID: 3}}},
			{Winner: 0, Team: 0, Round: 2, Cards: []truco.PlayedCard{{PlayerID: 0}, {PlayerID: 1}, {PlayerID: 2}, {PlayerID: 3}}},
			{Winner: 2, Team: 0, Round: 1, Cards: []truco.PlayedCard{{PlayerID: 0}, {PlayerID: 1}, {PlayerID: 2}, {PlayerID: 3}}},
		}
		m.playAnimFrames = 4
		m.playAnimCardIndex = 2
		return m
	}

	scenarios := []struct {
		name  string
		model UIModel
	}{
		{"2p_round2_with_monte", buildTwoPlayerWithPile()},
		{"4p_round3_busy_with_flight_and_montes", buildFourPlayerBusy()},
	}

	for _, sc := range scenarios {
		for _, sz := range resolutions {
			m := sc.model
			assertViewFitsBounds(t, &m, sz.w, sz.h)

			plain := ansi.Strip(m.View())
			me := m.snapshot.Players[0]

			// Every card in the local player's hand MUST be visible.
			for idx, card := range me.Hand {
				if !cardAppearsInPlainView(plain, card) {
					t.Fatalf("%s at %dx%d: hand card #%d (%s) missing from rendered view:\n%s",
						sc.name, sz.w, sz.h, idx+1, suitSymbol(card), plain)
				}
				keyLabel := "[" + string(rune('1'+idx)) + "]"
				if !strings.Contains(plain, keyLabel) {
					t.Fatalf("%s at %dx%d: card index %s missing from rendered view:\n%s",
						sc.name, sz.w, sz.h, keyLabel, plain)
				}
			}

			// Vira card and played cards must be visible too.
			if !cardAppearsInPlainView(plain, m.snapshot.CurrentHand.Vira) {
				t.Fatalf("%s at %dx%d: vira (%s) missing from view:\n%s",
					sc.name, sz.w, sz.h, suitSymbol(m.snapshot.CurrentHand.Vira), plain)
			}
			for _, pc := range m.snapshot.CurrentHand.RoundCards {
				if !pc.FaceDown && !cardAppearsInPlainView(plain, pc.Card) {
					t.Fatalf("%s at %dx%d: played card (%s) missing from view:\n%s",
						sc.name, sz.w, sz.h, suitSymbol(pc.Card), plain)
				}
			}
		}
	}
}

func TestCardArtUniformWidths(t *testing.T) {
	tiers := []cardVisualTier{cardTierFull, cardTierMedium, cardTierCompact, cardTierInline}
	sampleCard := truco.Card{Rank: truco.RQ, Suit: truco.Diamonds}

	checkUniform := func(label, art string) {
		t.Helper()
		lines := strings.Split(art, "\n")
		if len(lines) == 0 {
			t.Fatalf("%s rendered empty", label)
		}
		wantW := lipgloss.Width(lines[0])
		for i, line := range lines {
			if got := lipgloss.Width(line); got != wantW {
				t.Fatalf("%s line %d width=%d, want %d (art=%q)", label, i, got, wantW, art)
			}
		}
	}

	for _, tier := range tiers {
		checkUniform("card_normal", renderCardForTier(sampleCard, false, tier))
		checkUniform("card_leading", renderCardForTier(sampleCard, true, tier))
		checkUniform("card_back", renderCardBackForTier(tier))
		checkUniform("card_ghost", renderGhostCardForTier(tier, false))
		checkUniform("card_ghost_flash", renderGhostCardForTier(tier, true))
	}
}

func TestEnforceLineBackgroundPreservesNestedLayers(t *testing.T) {
	feltBG := "\x1b[48;5;22m"
	boxBG := "\x1b[48;5;23m"
	cardSeq := "\x1b[38;5;160;48;5;230m"
	fgOnly := "\x1b[38;5;220m"

	// Inner card + foreground-only text inside a box, then placed on felt.
	boxContent := "│ " + cardSeq + "Q♦" + ansiReset + "  " + fgOnly + "[1]" + ansiReset + " │"
	boxLine := enforceLineBackground(boxContent, boxBG)
	tableLine := enforceLineBackground("   "+boxLine+"   ", feltBG)

	if !strings.HasSuffix(tableLine, ansiReset) {
		t.Fatalf("table line must terminate with ANSI reset, got %q", tableLine)
	}

	// Simulate an ANSI SGR tracker across every printed rune.
	activeBG := ""
	type cell struct {
		ch rune
		bg string
	}
	var cells []cell
	for i := 0; i < len(tableLine); {
		if tableLine[i] == '\x1b' && i+1 < len(tableLine) && tableLine[i+1] == '[' {
			end := strings.IndexByte(tableLine[i:], 'm')
			if end < 0 {
				t.Fatalf("unterminated CSI sequence at %d", i)
			}
			seq := tableLine[i : i+end+1]
			switch {
			case seq == "\x1b[0m" || seq == "\x1b[m" || seq == "\x1b[49m":
				activeBG = ""
			case strings.Contains(seq, "48;5;22"):
				activeBG = "22"
			case strings.Contains(seq, "48;5;230"):
				activeBG = "230"
			case strings.Contains(seq, "48;5;23"):
				activeBG = "23"
			}
			i += end + 1
			continue
		}
		r := []rune(tableLine[i:])[0]
		cells = append(cells, cell{ch: r, bg: activeBG})
		i += len(string(r))
	}

	if activeBG != "" {
		t.Fatalf("expected activeBG to be reset at end of line, still %q", activeBG)
	}

	var plain strings.Builder
	for _, c := range cells {
		plain.WriteRune(c.ch)
	}
	if got := plain.String(); got != "   │ Q♦  [1] │   " {
		t.Fatalf("unexpected plain output %q", got)
	}

	// Verify exact background per character:
	// [0..2] felt (22), [3..4] box (23), [5..6] card Q♦ (230),
	// [7..13] box gap + [1] + box right (23), [14..16] felt (22).
	wantBGs := []string{
		"22", "22", "22",
		"23", "23",
		"230", "230",
		"23", "23", "23", "23", "23", "23", "23",
		"22", "22", "22",
	}
	for i, want := range wantBGs {
		if cells[i].bg != want {
			t.Fatalf("cell %d (%q) bg=%q, want %q (cells=%+v)", i, cells[i].ch, cells[i].bg, want, cells)
		}
	}
}

func TestAllocateVerticalZonesPriority(t *testing.T) {
	// Case 1: Fits comfortably — preserves every section height and sums to tableBodyH.
	topH, midH, botH := allocateVerticalZones(35, 7, 11, 10)
	if topH+midH+botH != 35 {
		t.Fatalf("sum=%d, want 35", topH+midH+botH)
	}
	if topH < 7 || midH < 11 || botH < 10 {
		t.Fatalf("unexpected shrinking when fitting: top=%d mid=%d bot=%d", topH, midH, botH)
	}

	// Case 2: Extreme overflow — bottom hand retains priority.
	topH, midH, botH = allocateVerticalZones(8, 5, 5, 5)
	if topH+midH+botH != 8 {
		t.Fatalf("overflow sum=%d, want 8", topH+midH+botH)
	}
	if botH < 5 {
		t.Fatalf("bottom hand should be preserved first under overflow, got botH=%d", botH)
	}
}

func TestMatchProgressBarAndRoadTo12InTopBar(t *testing.T) {
	if got := ansi.Strip(renderMatchProgressBar(0, teamOneColor, true)); got != "○○○ ○○○ ○○○ ○○○" {
		t.Fatalf("grouped 0/12 bar = %q", got)
	}
	if got := ansi.Strip(renderMatchProgressBar(4, teamTwoColor, true)); got != "●●● ●○○ ○○○ ○○○" {
		t.Fatalf("grouped 4/12 bar = %q", got)
	}
	if got := ansi.Strip(renderMatchProgressBar(11, teamOneColor, false)); got != "●●●●●●●●●●●○" {
		t.Fatalf("compact 11/12 bar = %q", got)
	}
	if got := ansi.Strip(renderMatchProgressBar(15, teamOneColor, false)); got != "●●●●●●●●●●●●" {
		t.Fatalf("clamped 15/12 bar = %q", got)
	}

	m := newUIModelForTest(t)
	m.dealFrames = 0
	m.snapshot.MatchPoints[0] = 1
	m.snapshot.MatchPoints[1] = 4

	for _, sz := range []struct{ w, h int }{{64, 18}, {80, 24}, {113, 41}, {133, 47}} {
		assertViewFitsBounds(t, &m, sz.w, sz.h)
		plain := ansi.Strip(m.View())
		if !strings.Contains(plain, "1/12") || !strings.Contains(plain, "4/12") {
			t.Fatalf("missing 1/12 or 4/12 counters at %dx%d:\n%s", sz.w, sz.h, plain)
		}
		if !strings.Contains(plain, "●") || !strings.Contains(plain, "○") {
			t.Fatalf("missing road-to-12 progress pips at %dx%d:\n%s", sz.w, sz.h, plain)
		}
	}
}

func TestTrucoDisputeShowsExplicitRaiseAcceptFoldKeys(t *testing.T) {
	m := newUIModelForTest(t)
	m.dealFrames = 0
	m.snapshot.PendingRaiseFor = m.snapshot.Players[0].Team
	m.snapshot.PendingRaiseTo = 3
	m.snapshot.CurrentHand.Stake = 1
	m.snapshot.CurrentHand.RaiseRequester = 1

	// 1) During the Truco flash overlay, explicit keys for Aceitar, Subir, Correr must appear.
	m.trucoFlashFrames = trucoFlashAnimFrames
	assertViewFitsBounds(t, &m, 100, 32)
	overlayPlain := strings.ToLower(ansi.Strip(m.View()))
	for _, token := range []string{"[a]", "aceitar", "[t]", "subir", "[r]", "correr"} {
		if !strings.Contains(overlayPlain, token) {
			t.Fatalf("truco overlay missing %q:\n%s", token, overlayPlain)
		}
	}

	// 2) After the flash ends, the table dispute banner + action bars must still show all 3 keys without clipping hand cards.
	m.trucoFlashFrames = 0
	for _, sz := range []struct{ w, h int }{{64, 18}, {80, 24}, {133, 47}} {
		assertViewFitsBounds(t, &m, sz.w, sz.h)
		plain := strings.ToLower(ansi.Strip(m.View()))
		for _, token := range []string{"[a]", "aceitar", "[t]", "subir", "[r]", "correr"} {
			if !strings.Contains(plain, token) {
				t.Fatalf("dispute view at %dx%d missing %q:\n%s", sz.w, sz.h, token, plain)
			}
		}
	}

	// 3) At stake 12 (DOZE), raising past 12 must not be offered.
	m.snapshot.PendingRaiseTo = 12
	if m.canRaisePendingNow() {
		t.Fatalf("canRaisePendingNow() should be false when PendingRaiseTo == 12")
	}
	view12 := strings.ToLower(ansi.Strip(m.View()))
	if strings.Contains(view12, "[t] subir") {
		t.Fatalf("should not offer [t] subir at stake 12:\n%s", view12)
	}
}

func TestTrucoDisputeAliasKeysRaiseAndFold(t *testing.T) {
	// 's' raises when responding to Truco
	g1, err := truco.NewGameWithSeed([]string{"Jogador-1", "Jogador-2"}, []bool{false, false}, 7, 11)
	if err != nil {
		t.Fatalf("NewGame() error: %v", err)
	}
	if g1.Snapshot(0).TurnPlayer != 1 {
		_ = g1.PlayCard(0, 0)
	}
	if err := g1.AskTruco(1); err != nil {
		t.Fatalf("AskTruco(1): %v", err)
	}
	m1 := InitialModel(g1)
	m1.width, m1.height = 100, 32
	updated, _ := m1.Update(syncMsg{snapshot: g1.Snapshot(0)})
	m1 = updated.(UIModel)
	updated, _ = m1.Update(keyRune('s'))
	m1 = updated.(UIModel)
	if g1.Snapshot(0).PendingRaiseTo != 6 {
		t.Fatalf("expected 's' alias to raise to 6, got PendingRaiseTo=%d (err=%v)", g1.Snapshot(0).PendingRaiseTo, m1.err)
	}

	// 'c' folds (correr) when responding to Truco
	g2, err := truco.NewGameWithSeed([]string{"Jogador-1", "Jogador-2"}, []bool{false, false}, 7, 11)
	if err != nil {
		t.Fatalf("NewGame() error: %v", err)
	}
	if g2.Snapshot(0).TurnPlayer != 1 {
		_ = g2.PlayCard(0, 0)
	}
	if err := g2.AskTruco(1); err != nil {
		t.Fatalf("AskTruco(1): %v", err)
	}
	m2 := InitialModel(g2)
	m2.width, m2.height = 100, 32
	updated, _ = m2.Update(syncMsg{snapshot: g2.Snapshot(0)})
	m2 = updated.(UIModel)
	updated, _ = m2.Update(keyRune('c'))
	m2 = updated.(UIModel)
	if g2.Snapshot(0).MatchPoints[1] != 1 {
		t.Fatalf("expected 'c' alias to fold and award 1 point to team 2, got MatchPoints=%v (err=%v)", g2.Snapshot(0).MatchPoints, m2.err)
	}
}

func TestOfflineChatGuardrailsAndInputLimits(t *testing.T) {
	m := newUIModelForTest(t)
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(UIModel)

	// Control characters are ignored during chat input.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o', '\x1b', '\x07', 'i'}})
	m = updated.(UIModel)
	if m.chatInput != "oi" {
		t.Fatalf("chatInput after control runes = %q, want %q", m.chatInput, "oi")
	}

	// Input caps at MaxMessageLen (256) runes.
	longRunes := make([]rune, 300)
	for i := range longRunes {
		longRunes[i] = 'a'
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: longRunes})
	m = updated.(UIModel)
	if len([]rune(m.chatInput)) != 256 {
		t.Fatalf("chatInput rune len = %d, want 256", len([]rune(m.chatInput)))
	}

	// Reset input and submit a blocked URL; should set transient error and not log to chatLog.
	m.chatInput = "https://evil.example"
	m.chatCursor = len([]rune(m.chatInput))
	beforeLen := len(m.chatLog)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(UIModel)
	if m.err == nil {
		t.Fatal("expected transient error for blocked link in offline chat")
	}
	if len(m.chatLog) != beforeLen {
		t.Fatalf("blocked chat message should not be appended to chatLog; got %v", m.chatLog)
	}
}
