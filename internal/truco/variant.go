package truco

import (
	"fmt"
	"strings"
)

// Variant identifies which rule set a match uses.
//
// The zero value ("") is accepted everywhere a Variant is read from a
// snapshot or payload and means VariantPaulista, so snapshots and clients
// produced before variants existed keep their original meaning.
type Variant string

const (
	// VariantPaulista is the original rule set: dynamic manilha from the
	// vira, hand worth 1, raise ladder 3-6-9-12, Mão de 11 / Mão de Ferro
	// at 11 points.
	VariantPaulista Variant = "paulista"
	// VariantMineiro uses fixed manilhas (4♣ > 7♥ > A♠ > 7♦) with no vira,
	// hand worth 2, raise ladder 4-6-10-12, Mão de 10 / Mão de Ferro at
	// 10 points.
	VariantMineiro Variant = "mineiro"
)

// Normalize maps the empty variant (absent in old snapshots/payloads) to
// VariantPaulista and lower-cases/trims known values. Unknown values are
// returned as-is so callers can reject them with Valid/ParseVariant.
func (v Variant) Normalize() Variant {
	switch Variant(strings.ToLower(strings.TrimSpace(string(v)))) {
	case "", VariantPaulista:
		return VariantPaulista
	case VariantMineiro:
		return VariantMineiro
	default:
		return v
	}
}

// Valid reports whether v is a known variant after normalization. The empty
// variant is valid because it means VariantPaulista.
func (v Variant) Valid() bool {
	n := v.Normalize()
	return n == VariantPaulista || n == VariantMineiro
}

// ParseVariant validates a variant coming from a payload or snapshot.
// Empty means VariantPaulista; anything unknown is an error.
func ParseVariant(s string) (Variant, error) {
	v := Variant(s).Normalize()
	if v != VariantPaulista && v != VariantMineiro {
		return "", fmt.Errorf("variante inválida: %q (esperado %q ou %q)", s, VariantPaulista, VariantMineiro)
	}
	return v, nil
}

// IsMineiro reports whether the variant is Truco Mineiro.
func (v Variant) IsMineiro() bool {
	return v.Normalize() == VariantMineiro
}

// InitialStake is what a fresh hand is worth before any raise
// (paulista 1, mineiro 2).
func (v Variant) InitialStake() int {
	if v.IsMineiro() {
		return 2
	}
	return 1
}

// stakeLadder lists every accepted stake in ascending order, starting with
// the initial stake. Refusing a raise awards the previous rung, which is
// exactly the stake stored in the hand while a raise is pending.
func (v Variant) stakeLadder() []int {
	if v.IsMineiro() {
		return []int{2, 4, 6, 10, 12}
	}
	return []int{1, 3, 6, 9, 12}
}

// StakeLadder returns a copy of the accepted-stake ladder for the variant,
// from the initial stake to the maximum (12).
func (v Variant) StakeLadder() []int {
	return append([]int(nil), v.stakeLadder()...)
}

// NextStake returns the stake a raise from current asks for, or current
// itself when already at the maximum (12) or off-ladder.
func (v Variant) NextStake(current int) int {
	ladder := v.stakeLadder()
	for i, s := range ladder {
		if s == current && i+1 < len(ladder) {
			return ladder[i+1]
		}
	}
	return current
}

// StakeLevel is the rung index of a stake in the variant ladder
// (0 = initial stake, 4 = 12). Off-ladder stakes map to the nearest rung
// below. Heuristics use levels so thresholds mean the same in both
// variants even though the raw values differ.
func (v Variant) StakeLevel(stake int) int {
	level := 0
	for i, s := range v.stakeLadder() {
		if stake >= s {
			level = i
		}
	}
	return level
}

// RaiseLabel names a raise target ("truco", "seis", "nove"/"dez", "doze").
func (v Variant) RaiseLabel(stake int) string {
	switch stake {
	case 3, 4:
		return "truco"
	case 6:
		return "seis"
	case 9:
		return "nove"
	case 10:
		return "dez"
	case 12:
		return "doze"
	default:
		return fmt.Sprintf("%d", stake)
	}
}

// SpecialHandThreshold is the score that triggers the special hand
// (Mão de 11 in paulista, Mão de 10 in mineiro) and, for both teams,
// Mão de Ferro.
func (v Variant) SpecialHandThreshold() int {
	if v.IsMineiro() {
		return 10
	}
	return TargetPoints - 1 // 11
}

// SpecialHandPlayStake is what the special hand is worth when the team at
// the threshold accepts to play it (paulista 3, mineiro 4). No raises are
// allowed afterwards.
func (v Variant) SpecialHandPlayStake() int {
	if v.IsMineiro() {
		return 4
	}
	return 3
}

// SpecialHandRefuseStake is what the opponents score when the team at the
// threshold runs from the special hand (paulista 1, mineiro 2).
func (v Variant) SpecialHandRefuseStake() int {
	if v.IsMineiro() {
		return 2
	}
	return 1
}

// FerroStake is what Mão de Ferro is worth (paulista 1, mineiro 2).
func (v Variant) FerroStake() int {
	if v.IsMineiro() {
		return 2
	}
	return 1
}

// SpecialHandName is the display name of the special hand.
func (v Variant) SpecialHandName() string {
	if v.IsMineiro() {
		return "Mão de 10"
	}
	return "Mão de 11"
}

// mineiroManilhas are the fixed manilhas of Truco Mineiro, strongest first:
// zap (4♣), 7♥, espadilha (A♠), pica-fumo (7♦).
var mineiroManilhas = []Card{
	{Rank: R4, Suit: Clubs},
	{Rank: R7, Suit: Hearts},
	{Rank: RA, Suit: Spades},
	{Rank: R7, Suit: Diamonds},
}

// MineiroManilhas returns the fixed manilhas of Truco Mineiro, strongest
// first. Paulista has no fixed manilhas (they follow the vira).
func MineiroManilhas() []Card {
	return append([]Card(nil), mineiroManilhas...)
}

// IsManilha reports whether c is a manilha under the variant. In mineiro
// the manilha argument is ignored (manilhas are fixed); in paulista it is
// the dynamic manilha rank derived from the vira.
func (v Variant) IsManilha(c Card, manilha Rank) bool {
	if v.IsMineiro() {
		for _, m := range mineiroManilhas {
			if c == m {
				return true
			}
		}
		return false
	}
	return c.Rank == manilha
}

// CardPower ranks a card under the variant. Manilhas score 101-104
// (strongest 104), ordinary cards score by the common order
// 3>2>A>K>J>Q>7>6>5>4 (10 down to 1). In mineiro the manilha argument is
// ignored and the other 4s, 7s and aces are ordinary cards.
func (v Variant) CardPower(c Card, manilha Rank) int {
	if v.IsMineiro() {
		for i, m := range mineiroManilhas {
			if c == m {
				return 104 - i
			}
		}
		return normalPower[c.Rank]
	}
	return CardPower(c, manilha)
}

// CompareCards compares two cards under the variant: 1 if a wins,
// -1 if b wins, 0 on a tie.
func (v Variant) CompareCards(a, b Card, manilha Rank) int {
	pa := v.CardPower(a, manilha)
	pb := v.CardPower(b, manilha)
	if pa > pb {
		return 1
	}
	if pb > pa {
		return -1
	}
	return 0
}
