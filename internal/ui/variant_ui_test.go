package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"truco-tui/internal/truco"
)

func newMineiroModelForTest(t *testing.T) UIModel {
	t.Helper()
	g, err := truco.NewGameWithVariant(
		[]string{"Jogador-1", "Jogador-2"},
		[]bool{false, false},
		truco.VariantMineiro,
	)
	if err != nil {
		t.Fatalf("NewGameWithVariant(mineiro) error: %v", err)
	}
	m := InitialModel(g)
	m.width = 113
	m.height = 41
	return m
}

func TestParseVariantChoice(t *testing.T) {
	tests := []struct {
		raw  string
		want truco.Variant
		ok   bool
	}{
		{"", truco.VariantPaulista, true},
		{"1", truco.VariantPaulista, true},
		{"paulista", truco.VariantPaulista, true},
		{"P", truco.VariantPaulista, true},
		{"2", truco.VariantMineiro, true},
		{"mineiro", truco.VariantMineiro, true},
		{" M ", truco.VariantMineiro, true},
		{"3", truco.VariantPaulista, false},
		{"banana", truco.VariantPaulista, false},
	}
	for _, tt := range tests {
		got, ok := parseVariantChoice(tt.raw)
		if got != tt.want || ok != tt.ok {
			t.Fatalf("parseVariantChoice(%q) = (%q, %v), want (%q, %v)", tt.raw, got, ok, tt.want, tt.ok)
		}
	}
}

func TestMineiroStakeLadderAndRaiseLabels(t *testing.T) {
	m := newMineiroModelForTest(t)
	if got := m.nextStake(2); got != 4 {
		t.Fatalf("mineiro nextStake(2) = %d, want 4 (truco)", got)
	}
	if got := m.nextStake(6); got != 10 {
		t.Fatalf("mineiro nextStake(6) = %d, want 10 (dez)", got)
	}
	if got := m.raiseLabel(4); got != tr("truco_call_truco") {
		t.Fatalf("mineiro raiseLabel(4) = %q, want truco", got)
	}
	if got := m.raiseLabel(10); got != tr("truco_call_ten") {
		t.Fatalf("mineiro raiseLabel(10) = %q, want dez/ten", got)
	}
	if got := m.stakeLadderLabelFor(2, 4); got != "[2]>{4}>6>10>12" {
		t.Fatalf("mineiro ladder = %q, want [2]>{4}>6>10>12", got)
	}

	p := newUIModelForTest(t)
	if got := p.stakeLadderLabelFor(1, 3); got != "[1]>{3}>6>9>12" {
		t.Fatalf("paulista ladder = %q, want [1]>{3}>6>9>12", got)
	}
	if got := p.raiseLabel(9); got != tr("truco_call_nine") {
		t.Fatalf("paulista raiseLabel(9) = %q, want nove/nine", got)
	}
}

func TestMineiroViewHasNoViraAndShowsFixedManilhas(t *testing.T) {
	m := newMineiroModelForTest(t)
	if m.snapshot.Variant != truco.VariantMineiro {
		t.Fatalf("snapshot variant = %q, want mineiro", m.snapshot.Variant)
	}
	if m.snapshot.CurrentHand.Stake != 2 {
		t.Fatalf("mineiro initial stake = %d, want 2", m.snapshot.CurrentHand.Stake)
	}
	view := ansi.Strip(m.View())
	for _, want := range []string{"TRUCO MINEIRO", "4♣", "7♥", "A♠", "7♦", "[2]>4>6>10>12"} {
		if !strings.Contains(view, want) {
			t.Fatalf("mineiro view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Vira") || strings.Contains(view, "Flip") {
		t.Fatalf("mineiro view must not render a vira:\n%s", view)
	}
	if strings.Contains(view, "MÃO DE 11") || strings.Contains(view, "HAND OF 11") {
		t.Fatalf("mineiro view must not mention Mão de 11:\n%s", view)
	}
}

func TestMineiroSpecialHandAndFerroLabels(t *testing.T) {
	m := newMineiroModelForTest(t)
	m.snapshot.CurrentHand.IsMaoDeOnze = true
	m.snapshot.CurrentHand.MaoDeOnzePending = true
	m.snapshot.CurrentHand.MaoDeOnzeTeam = m.snapshot.Players[0].Team
	m.snapshot.CurrentPlayerIdx = 0
	lead := ansi.Strip(m.buildStatusLead())
	if !strings.Contains(lead, "10") || strings.Contains(lead, "11") {
		t.Fatalf("mineiro special-hand lead = %q, want Mão de 10 wording", lead)
	}
	if !strings.Contains(lead, "4") || !strings.Contains(lead, "2") {
		t.Fatalf("mineiro special-hand lead = %q, want jogar 4 / correr 2", lead)
	}

	m.snapshot.CurrentHand.MaoDeOnzePending = false
	m.snapshot.CurrentHand.IsMaoDeOnze = false
	m.snapshot.CurrentHand.IsMaoDeFerro = true
	ferro := ansi.Strip(m.buildStatusLead())
	if !strings.Contains(ferro, "10x10") {
		t.Fatalf("mineiro ferro lead = %q, want 10x10", ferro)
	}
}

func TestLeadingCardIndexesMineiroFixedManilhas(t *testing.T) {
	played := []truco.PlayedCard{
		{PlayerID: 0, Card: truco.Card{Rank: truco.R3, Suit: truco.Clubs}},
		{PlayerID: 1, Card: truco.Card{Rank: truco.R7, Suit: truco.Diamonds}}, // pica-fumo
		{PlayerID: 2, Card: truco.Card{Rank: truco.R4, Suit: truco.Clubs}},    // zap, strongest
		{PlayerID: 3, Card: truco.Card{Rank: truco.R4, Suit: truco.Hearts}},   // ordinary 4 in mineiro
	}
	got := leadingCardIndexesForVariant(truco.VariantMineiro, played, "")
	if len(got) != 1 || !got[2] {
		t.Fatalf("mineiro leading = %v, want only zap (idx 2)", got)
	}
}
