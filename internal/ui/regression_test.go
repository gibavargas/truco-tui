package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"truco-tui/internal/truco"
)

func TestChatInputRoutesLetterQWithoutQuitting(t *testing.T) {
	m := newUIModelForTest(t)
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = updated.(UIModel)
	if m.activeTab != "chat" {
		t.Fatalf("activeTab = %q, want chat", m.activeTab)
	}

	updated, cmd := m.Update(keyRune('q'))
	m = updated.(UIModel)
	if cmd != nil {
		t.Fatalf("expected nil cmd (must not trigger tea.Quit while typing 'q' in chat)")
	}
	if m.chatInput != "q" {
		t.Fatalf("chatInput = %q, want %q", m.chatInput, "q")
	}
}

func TestBuildStatusLeadMaoDeOnzeFerroAndOutOfBoundsPlayer(t *testing.T) {
	m := newUIModelForTest(t)
	m.snapshot.CurrentPlayerIdx = 99 // out-of-bounds must safely clamp to 0
	m.snapshot.CurrentHand.IsMaoDeOnze = true
	m.snapshot.CurrentHand.MaoDeOnzePending = true
	m.snapshot.CurrentHand.MaoDeOnzeTeam = m.snapshot.Players[0].Team

	lead := ansi.Strip(m.buildStatusLead())
	if lead == "" {
		t.Fatal("expected non-empty status lead for Mão de Onze")
	}

	m.snapshot.CurrentHand.MaoDeOnzePending = false
	m.snapshot.CurrentHand.IsMaoDeOnze = false
	m.snapshot.CurrentHand.IsMaoDeFerro = true
	leadFerro := ansi.Strip(m.buildStatusLead())
	if !strings.Contains(strings.ToLower(leadFerro), "ferro") && !strings.Contains(strings.ToLower(leadFerro), "iron") {
		t.Fatalf("expected Mão de Ferro lead status, got %q", leadFerro)
	}
}

func TestLeadingCardIndexesIgnoresFaceDownCards(t *testing.T) {
	played := []truco.PlayedCard{
		{PlayerID: 0, FaceDown: true, Card: truco.Card{}},
		{PlayerID: 1, FaceDown: false, Card: truco.Card{Rank: truco.R3, Suit: truco.Clubs}},
	}
	got := leadingCardIndexes(played, truco.R4)
	if got[0] || !got[1] {
		t.Fatalf("leadingCardIndexes = %v, want only idx 1 leading", got)
	}

	allHidden := []truco.PlayedCard{
		{PlayerID: 0, FaceDown: true},
	}
	if gotHidden := leadingCardIndexes(allHidden, truco.R4); len(gotHidden) != 0 {
		t.Fatalf("expected no leading index when only face-down cards exist, got %v", gotHidden)
	}
}

func TestRenderOpponentPlayerRevealsFourPlayerMaoDeOnzePartner(t *testing.T) {
	m := newUIModelForFourPlayers(t)
	m.snapshot.CurrentHand.IsMaoDeOnze = true
	m.snapshot.CurrentHand.IsMaoDeFerro = false
	m.snapshot.Players[2].Hand = []truco.Card{
		{Rank: truco.R4, Suit: truco.Clubs},
		{Rank: truco.R7, Suit: truco.Hearts},
		{Rank: truco.RA, Suit: truco.Spades},
	}

	out := ansi.Strip(m.renderOpponentPlayer(&m.snapshot.Players[2], m.snapshot.TurnPlayer, 30, true, true, miniHandCompact, false, "top", 3))
	if !strings.Contains(out, "4") || !strings.Contains(out, "7") {
		t.Fatalf("expected revealed partner card values in 4P Mão de Onze top seat, got:\n%s", out)
	}
}
