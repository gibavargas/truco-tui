package ui

import (
	"fmt"
	"strings"

	"truco-tui/internal/truco"
)

// Variant-aware rendering helpers for the TUI.
//
// The snapshot is the single source of truth for the rule set:
// Snapshot.Variant is "paulista" or "mineiro" (absent in snapshots from
// older hosts, which means paulista). Every stake ladder, raise label,
// vira/manilha display and special-hand label in the table view goes
// through these helpers so a mineiro match never renders paulista
// affordances (vira, dynamic manilha, 1-3-6-9-12 ladder, Mão de 11).

// snapshotVariant returns the normalized variant of a snapshot.
func snapshotVariant(s truco.Snapshot) truco.Variant {
	return s.Variant.Normalize()
}

// variant returns the variant of the match currently rendered.
func (m UIModel) variant() truco.Variant {
	return snapshotVariant(m.snapshot)
}

// isMineiro reports whether the rendered match uses Truco Mineiro rules.
func (m UIModel) isMineiro() bool {
	return m.variant().IsMineiro()
}

// variantDisplayName is the localized display name of a variant.
func variantDisplayName(v truco.Variant) string {
	if v.IsMineiro() {
		return tr("variant_mineiro_name")
	}
	return tr("variant_paulista_name")
}

// parseVariantChoice parses the offline/host setup prompt answer.
// Empty (plain Enter) and "1" mean paulista, the historical default;
// "2" means mineiro. Names and single letters are accepted too.
func parseVariantChoice(raw string) (truco.Variant, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "1", "p", "paulista":
		return truco.VariantPaulista, true
	case "2", "m", "mineiro":
		return truco.VariantMineiro, true
	default:
		return truco.VariantPaulista, false
	}
}

// fixedManilhasLabel lists the fixed mineiro manilhas strongest first,
// e.g. "4♣ > 7♥ > A♠ > 7♦" (zap > 7 de copas > espadilha > pica-fumo).
func fixedManilhasLabel() string {
	parts := make([]string, 0, 4)
	for _, c := range truco.MineiroManilhas() {
		parts = append(parts, suitSymbol(c))
	}
	return strings.Join(parts, " > ")
}

// nextStake is the variant-aware raise target from the current stake
// (paulista 1>3>6>9>12, mineiro 2>4>6>10>12).
func (m UIModel) nextStake(current int) int {
	return m.variant().NextStake(current)
}

// raiseLabel names a raise target in the current variant
// ("truco" for 3 paulista / 4 mineiro, "seis", "nove"/"dez", "doze").
func (m UIModel) raiseLabel(stake int) string {
	return raiseLabelForVariant(m.variant(), stake)
}

func raiseLabelForVariant(v truco.Variant, stake int) string {
	switch v.RaiseLabel(stake) {
	case "truco":
		return tr("truco_call_truco")
	case "seis":
		return tr("truco_call_six")
	case "nove":
		return tr("truco_call_nine")
	case "dez":
		return tr("truco_call_ten")
	case "doze":
		return tr("truco_call_twelve")
	default:
		return fmt.Sprintf("%d", stake)
	}
}

// stakeLadderLabelFor renders the variant ladder with the current stake
// in [brackets] and a pending raise target in {braces}.
func (m UIModel) stakeLadderLabelFor(current, pending int) string {
	return stakeLadderLabelForVariant(m.variant(), current, pending)
}

func stakeLadderLabelForVariant(v truco.Variant, current, pending int) string {
	steps := v.StakeLadder()
	parts := make([]string, 0, len(steps))
	for _, step := range steps {
		switch {
		case pending == step:
			parts = append(parts, fmt.Sprintf("{%d}", step))
		case current == step:
			parts = append(parts, fmt.Sprintf("[%d]", step))
		default:
			parts = append(parts, fmt.Sprintf("%d", step))
		}
	}
	return strings.Join(parts, ">")
}

// specialHandRespondLabel is the status alert while the local team
// decides the special hand (Mão de 11 vale 3 / Mão de 10 jogar vale 4,
// correr vale 2).
func (m UIModel) specialHandRespondLabel() string {
	if m.isMineiro() {
		return tr("status_mao_de_dez_respond_format")
	}
	return tr("status_mao_de_onze_respond_format")
}

// specialHandWaitLabel is the status alert while the other team decides.
func (m UIModel) specialHandWaitLabel(team int) string {
	if m.isMineiro() {
		return fmt.Sprintf(tr("status_mao_de_dez_wait_format"), team)
	}
	return fmt.Sprintf(tr("status_mao_de_onze_wait_format"), team)
}

// centerSpecialHandLabel is the table-center banner for the special hand.
func (m UIModel) centerSpecialHandLabel(team int) string {
	if m.isMineiro() {
		return fmt.Sprintf(tr("center_mao_de_dez_format"), team)
	}
	return fmt.Sprintf(tr("center_mao_de_onze_format"), team)
}

// ferroStatusLabel names Mão de Ferro with the variant threshold
// (11x11 paulista, 10x10 vale 2 mineiro).
func (m UIModel) ferroStatusLabel() string {
	if m.isMineiro() {
		return tr("status_mao_de_ferro_mineiro")
	}
	return tr("status_mao_de_ferro")
}

// centerFerroLabel is the table-center Mão de Ferro banner.
func (m UIModel) centerFerroLabel() string {
	if m.isMineiro() {
		return tr("center_mao_de_ferro_mineiro")
	}
	return tr("center_mao_de_ferro")
}

// leadingCardIndexesForVariant marks the currently winning played
// card(s) under the variant's card power. In mineiro the fixed
// manilhas outrank everything and the manilha rank argument is ignored.
func leadingCardIndexesForVariant(v truco.Variant, played []truco.PlayedCard, manilha truco.Rank) map[int]bool {
	out := make(map[int]bool, len(played))
	if len(played) == 0 {
		return out
	}
	best := -1
	for i := range played {
		if played[i].FaceDown || played[i].Card.Rank == "" {
			continue
		}
		if p := v.CardPower(played[i].Card, manilha); p > best {
			best = p
		}
	}
	if best < 0 {
		return out
	}
	for i := range played {
		if played[i].FaceDown || played[i].Card.Rank == "" {
			continue
		}
		if v.CardPower(played[i].Card, manilha) == best {
			out[i] = true
		}
	}
	return out
}
