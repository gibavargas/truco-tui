package truco

import (
	"fmt"
	"strings"
)

// CPUProfile defines the personality/skill preset for CPU seats.
// Empty string normalizes to CPUProfileAleatorio, where each CPU seat
// independently draws one of the concrete profiles at match start.
type CPUProfile string

const (
	CPUProfileAleatorio   CPUProfile = "aleatorio"
	CPUProfilePrudente    CPUProfile = "prudente"
	CPUProfileEquilibrado CPUProfile = "equilibrado"
	CPUProfileMalandro    CPUProfile = "malandro"
	CPUProfileMestre      CPUProfile = "mestre"
)

var concreteCPUProfiles = []CPUProfile{
	CPUProfilePrudente,
	CPUProfileEquilibrado,
	CPUProfileMalandro,
	CPUProfileMestre,
}

func randomCPUProfile() CPUProfile {
	return concreteCPUProfiles[cpuIntn(len(concreteCPUProfiles))]
}

// Normalize maps empty string to CPUProfileAleatorio and lower-cases/trims known values.
func (p CPUProfile) Normalize() CPUProfile {
	switch CPUProfile(strings.ToLower(strings.TrimSpace(string(p)))) {
	case "", CPUProfileAleatorio, "random":
		return CPUProfileAleatorio
	case CPUProfileEquilibrado:
		return CPUProfileEquilibrado
	case CPUProfilePrudente:
		return CPUProfilePrudente
	case CPUProfileMalandro:
		return CPUProfileMalandro
	case CPUProfileMestre:
		return CPUProfileMestre
	default:
		return p
	}
}

// ParseCPUProfile validates a CPU profile string coming from a payload or UI.
func ParseCPUProfile(raw string) (CPUProfile, error) {
	p := CPUProfile(raw).Normalize()
	switch p {
	case CPUProfileAleatorio, CPUProfilePrudente, CPUProfileEquilibrado, CPUProfileMalandro, CPUProfileMestre:
		return p, nil
	default:
		return "", fmt.Errorf("invalid_cpu_profile: %q (expected aleatorio, prudente, equilibrado, malandro, or mestre)", raw)
	}
}

// Valid reports whether p is a known CPU profile after normalization.
func (p CPUProfile) Valid() bool {
	n := p.Normalize()
	return n == CPUProfileAleatorio || n == CPUProfilePrudente || n == CPUProfileEquilibrado || n == CPUProfileMalandro || n == CPUProfileMestre
}

// SetCPUProfile sets the CPU personality/skill preset for this match and
// clears previously randomized seat minds so the new preset takes effect cleanly.
func (g *Game) SetCPUProfile(p CPUProfile) error {
	parsed, err := ParseCPUProfile(string(p))
	if err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cpuProfile = parsed
	g.minds = nil
	return nil
}

// CPUProfile returns the normalized CPU profile for this match.
func (g *Game) CPUProfile() CPUProfile {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cpuProfile.Normalize()
}

// CPUProfileFor returns the concrete CPU profile assigned to a specific seat
// (drawing one randomly when the match uses CPUProfileAleatorio).
func (g *Game) CPUProfileFor(playerID int) CPUProfile {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.mindLocked(playerID).profile
}

// mineiroFixedManilhas lists the four fixed Truco Mineiro manilhas from strongest to weakest.
var mineiroFixedManilhas = []Card{
	{Rank: R4, Suit: Clubs},    // Zap (4♣)
	{Rank: R7, Suit: Hearts},   // Copas (7♥)
	{Rank: RA, Suit: Spades},   // Espadilha (A♠)
	{Rank: R7, Suit: Diamonds}, // Pica-fumo (7♦)
}

// mineiroRemainingStrongerManilhas counts how many fixed Mineiro manilhas strictly
// stronger than card have NOT appeared yet among seen face-up cards or our own hand.
func mineiroRemainingStrongerManilhas(card Card, seen []Card, hand []Card) int {
	p := VariantMineiro.CardPower(card, "")
	if p < 100 {
		// Any unseen manilha beats a non-manilha card.
		gone := make(map[Card]bool, len(seen)+len(hand))
		for _, c := range seen {
			gone[c] = true
		}
		for _, c := range hand {
			gone[c] = true
		}
		rem := 0
		for _, m := range mineiroFixedManilhas {
			if !gone[m] {
				rem++
			}
		}
		return rem
	}
	gone := make(map[Card]bool, len(seen)+len(hand))
	for _, c := range seen {
		gone[c] = true
	}
	for _, c := range hand {
		gone[c] = true
	}
	rem := 0
	for _, m := range mineiroFixedManilhas {
		if VariantMineiro.CardPower(m, "") > p && !gone[m] {
			rem++
		}
	}
	return rem
}

// mineiroManilhaBonus boosts hand evaluation in Mineiro when a held fixed manilha
// is effectively the highest remaining card (all stronger manilhas already played
// or held by the same player).
func mineiroManilhaBonus(cards []Card, seen []Card) float64 {
	bonus := 0.0
	for _, c := range cards {
		p := VariantMineiro.CardPower(c, "")
		if p < 100 {
			continue
		}
		strongerLeft := mineiroRemainingStrongerManilhas(c, seen, cards)
		if strongerLeft == 0 {
			// Effectively the Zap of the remaining deck.
			bonus += 1.2
		} else if strongerLeft == 1 && p < 103 {
			bonus += 0.5
		}
	}
	return bonus
}
