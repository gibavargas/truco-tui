package truco

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Visual partner signals for 2x2 matches ("sinais de parceiro").
const (
	SignalZap       = "zap"
	SignalCopas     = "copas"
	SignalEspadilha = "espadilha"
	SignalPicafumo  = "picafumo"
	SignalLiso      = "liso"

	partnerSignalCooldown = 4 * time.Second
)

var (
	ErrSignalInvalid      = errors.New("invalid_signal")
	ErrSignalNot2v2       = errors.New("signal_requires_4_players")
	ErrSignalInactiveHand = errors.New("signal_hand_inactive")
	ErrSignalMaoDeFerro   = errors.New("signal_mao_de_ferro")
	ErrSignalCooldown     = errors.New("signal_cooldown")
)

// SignalOutcome describes the result of sending a visual partner signal in 2x2.
type SignalOutcome struct {
	SenderSeat int    `json:"sender_seat"`
	SenderName string `json:"sender_name"`
	Team       int    `json:"team"`
	Signal     string `json:"signal"`
	Caught     bool   `json:"caught"`
	Hand       int    `json:"hand"`
}

// ParsePartnerVisualSignal validates and normalizes a visual signal id.
func ParsePartnerVisualSignal(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case SignalZap:
		return SignalZap, nil
	case SignalCopas:
		return SignalCopas, nil
	case SignalEspadilha:
		return SignalEspadilha, nil
	case SignalPicafumo:
		return SignalPicafumo, nil
	case SignalLiso:
		return SignalLiso, nil
	default:
		return "", fmt.Errorf("%w: %q (expected zap, copas, espadilha, picafumo, or liso)", ErrSignalInvalid, raw)
	}
}

func visualSignalToPartnerEval(sig string) (PartnerStrength, PartnerIntent) {
	switch sig {
	case SignalZap:
		return PartnerStrengthManilha, PartnerIntentTruco
	case SignalCopas:
		return PartnerStrengthManilha, PartnerIntentCover
	case SignalEspadilha, SignalPicafumo:
		return PartnerStrengthStrong, PartnerIntentNone
	case SignalLiso:
		return PartnerStrengthWeak, PartnerIntentFold
	default:
		return PartnerStrengthUnknown, PartnerIntentNone
	}
}

// SendPartnerSignal emits a 2x2 visual partner signal (with catch probability
// for opponents). The first signal by a team in a hand has a 28% chance of being
// noticed by opponents; subsequent signals in the same hand rise to 55%.
func (g *Game) SendPartnerSignal(playerID int, rawSignal string) (SignalOutcome, error) {
	return g.SendPartnerSignalAt(playerID, rawSignal, time.Now())
}

// SendPartnerSignalAt is SendPartnerSignal with an explicit clock (for tests).
func (g *Game) SendPartnerSignalAt(playerID int, rawSignal string, now time.Time) (SignalOutcome, error) {
	sig, err := ParsePartnerVisualSignal(rawSignal)
	if err != nil {
		return SignalOutcome{}, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if g.numPlayers != 4 {
		return SignalOutcome{}, ErrSignalNot2v2
	}
	if g.ended || g.hand.Finished {
		return SignalOutcome{}, ErrSignalInactiveHand
	}
	if g.hand.IsMaoDeFerro {
		return SignalOutcome{}, ErrSignalMaoDeFerro
	}
	pi := g.playerIndexByIDLocked(playerID)
	if pi < 0 {
		return SignalOutcome{}, fmt.Errorf("jogador inválido: %d", playerID)
	}

	if g.signalLastAt == nil {
		g.signalLastAt = map[int]time.Time{}
	}
	if last, ok := g.signalLastAt[playerID]; ok && now.Sub(last) < partnerSignalCooldown {
		return SignalOutcome{}, ErrSignalCooldown
	}
	g.signalLastAt[playerID] = now

	if g.signalCountByTeam == nil {
		g.signalCountByTeam = map[int]int{}
	}
	team := g.players[pi].Team
	g.signalCountByTeam[team]++
	count := g.signalCountByTeam[team]

	catchProb := 0.28
	if count >= 2 {
		catchProb = 0.55
	}
	caught := cpuFloat64() < catchProb

	outcome := SignalOutcome{
		SenderSeat: playerID,
		SenderName: g.players[pi].Name,
		Team:       team,
		Signal:     sig,
		Caught:     caught,
		Hand:       g.handCount,
	}

	strength, intent := visualSignalToPartnerEval(sig)
	if g.partnerSignals == nil {
		g.partnerSignals = map[int]PartnerSignal{}
	}
	g.partnerSignals[playerID] = PartnerSignal{
		FromPlayerID: playerID,
		Strength:     strength,
		Intent:       intent,
		RawMessage:   "[sinal:" + sig + "]",
		Round:        g.hand.Round,
	}
	// If opponents caught the signal, expose the reading via talk memory so
	// opponent CPUs react as well.
	if caught {
		g.recordTalkLocked(playerID, strength, intent, "[sinal:"+sig+"]")
	}

	return outcome, nil
}
