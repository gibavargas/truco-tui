package truco

import (
	"testing"
)

func TestParseCPUProfile(t *testing.T) {
	cases := []struct {
		in   string
		want CPUProfile
		ok   bool
	}{
		{"", CPUProfileAleatorio, true},
		{"  ", CPUProfileAleatorio, true},
		{"aleatorio", CPUProfileAleatorio, true},
		{"RANDOM", CPUProfileAleatorio, true},
		{"prudente", CPUProfilePrudente, true},
		{"EQUILIBRADO", CPUProfileEquilibrado, true},
		{"Malandro", CPUProfileMalandro, true},
		{"mestre", CPUProfileMestre, true},
		{"insano", "", false},
	}
	for _, tc := range cases {
		got, err := ParseCPUProfile(tc.in)
		if tc.ok && err != nil {
			t.Errorf("ParseCPUProfile(%q) unexpected error: %v", tc.in, err)
		}
		if !tc.ok && err == nil {
			t.Errorf("ParseCPUProfile(%q) expected error, got %q", tc.in, got)
		}
		if tc.ok && got != tc.want {
			t.Errorf("ParseCPUProfile(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCPUProfileMindCalibration(t *testing.T) {
	g, err := NewGame([]string{"A", "B"}, []bool{true, true})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.SetCPUProfile(CPUProfilePrudente); err != nil {
		t.Fatal(err)
	}
	prud := g.cpuMindFor(0)
	if prud.bluff > 0.12 || prud.aggression > 0.30 {
		t.Fatalf("expected conservative prudente mind, got %+v", prud)
	}
	if err := g.SetCPUProfile(CPUProfileMalandro); err != nil {
		t.Fatal(err)
	}
	mal := g.cpuMindFor(0)
	if mal.bluff < 0.50 || mal.aggression < 0.65 {
		t.Fatalf("expected aggressive malandro mind, got %+v", mal)
	}
	if g.Snapshot(0).CPUProfile != CPUProfileMalandro {
		t.Fatalf("snapshot CPUProfile = %q, want malandro", g.Snapshot(0).CPUProfile)
	}
}

func TestCPUProfileRandomizedPerSeat(t *testing.T) {
	seen := map[CPUProfile]int{}
	sawMixedMatch := false
	for trial := 0; trial < 40; trial++ {
		g, err := NewGame([]string{"H", "C1", "C2", "C3"}, []bool{false, true, true, true})
		if err != nil {
			t.Fatal(err)
		}
		if g.CPUProfile() != CPUProfileAleatorio {
			t.Fatalf("default CPUProfile = %q, want aleatorio", g.CPUProfile())
		}
		p1 := g.CPUProfileFor(1)
		p2 := g.CPUProfileFor(2)
		p3 := g.CPUProfileFor(3)
		for _, p := range []CPUProfile{p1, p2, p3} {
			if p == CPUProfileAleatorio || !p.Valid() {
				t.Fatalf("expected concrete CPU profile per seat, got %q", p)
			}
			seen[p]++
		}
		// Seat profile must stay stable within the match.
		if g.CPUProfileFor(1) != p1 || g.CPUProfileFor(2) != p2 || g.CPUProfileFor(3) != p3 {
			t.Fatalf("seat CPU profile changed mid-match")
		}
		if p1 != p2 || p2 != p3 {
			sawMixedMatch = true
		}
		// Decision context must inherit the seat's concrete profile for noiseScale.
		snap := g.Snapshot(1)
		dc := g.decisionContextFor(1, snap, snap.Players[1].Hand, trickContext{}, 0, 0, 0)
		if dc.cpuProfile != p1 {
			t.Fatalf("decisionContext cpuProfile = %q, want seat profile %q", dc.cpuProfile, p1)
		}
	}
	if !sawMixedMatch {
		t.Fatalf("expected at least one 4p match with distinct CPU profiles across seats")
	}
	for _, p := range concreteCPUProfiles {
		if seen[p] == 0 {
			t.Fatalf("profile %q was never drawn across 120 randomized CPU seats: %+v", p, seen)
		}
	}
}

func TestMineiroRemainingStrongerManilhas(t *testing.T) {
	copas := Card{Rank: R7, Suit: Hearts}
	zap := Card{Rank: R4, Suit: Clubs}
	picafumo := Card{Rank: R7, Suit: Diamonds}

	if got := mineiroRemainingStrongerManilhas(copas, nil, []Card{copas}); got != 1 {
		t.Fatalf("with zap unseen, stronger than copas = %d, want 1", got)
	}
	if got := mineiroRemainingStrongerManilhas(copas, []Card{zap}, []Card{copas}); got != 0 {
		t.Fatalf("after zap is seen, stronger than copas = %d, want 0", got)
	}
	if got := mineiroRemainingStrongerManilhas(picafumo, []Card{zap}, []Card{picafumo}); got != 2 {
		t.Fatalf("with only zap seen, stronger than picafumo = %d, want 2", got)
	}
	bonusBefore := mineiroManilhaBonus([]Card{copas}, nil)
	bonusAfter := mineiroManilhaBonus([]Card{copas}, []Card{zap})
	if bonusAfter <= bonusBefore {
		t.Fatalf("expected bonus after zap played (%v) > before (%v)", bonusAfter, bonusBefore)
	}
}

func TestCPUProfileSimulationMineiroAndPaulista(t *testing.T) {
	for _, variant := range []Variant{VariantPaulista, VariantMineiro} {
		g, err := NewGameWithSeedAndVariant([]string{"P1", "P2"}, []bool{true, true}, variant, 42, 99)
		if err != nil {
			t.Fatal(err)
		}
		if err := g.SetCPUProfile(CPUProfileMestre); err != nil {
			t.Fatal(err)
		}
		steps := 0
		for !g.MatchEnded() && steps < 5000 {
			steps++
			s := g.Snapshot(0)
			if s.CurrentHand.Finished {
				g.StartNewHand()
				continue
			}
			isCPU, pid := g.IsCPUTurn()
			if !isCPU {
				t.Fatalf("expected CPU turn in all-CPU %s game", variant)
			}
			act := DecideCPUAction(g, pid)
			var actErr error
			switch act.Kind {
			case "ask_truco":
				actErr = g.AskTruco(pid)
			case "raise":
				actErr = g.RaiseTruco(pid)
			case "accept", "refuse":
				if p, _ := g.IsMaoDeOnzePending(); p {
					actErr = g.RespondMaoDeOnze(pid, act.Kind == "accept")
				} else {
					actErr = g.RespondTruco(pid, act.Kind == "accept")
				}
			case "play":
				actErr = g.PlayCard(pid, act.CardIndex)
			case "play_facedown":
				actErr = g.PlayCardFaceDown(pid, act.CardIndex)
			}
			if actErr != nil {
				t.Fatalf("%s step %d action %+v error: %v", variant, steps, act, actErr)
			}
		}
		if !g.MatchEnded() {
			t.Fatalf("%s match did not finish within %d steps", variant, steps)
		}
	}
}
