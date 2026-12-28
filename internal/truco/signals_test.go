package truco

import (
	"errors"
	"testing"
	"time"
)

func TestSendPartnerSignalValidations(t *testing.T) {
	// 2-player game must reject signals.
	g2, err := NewGame([]string{"A", "B"}, []bool{false, true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g2.SendPartnerSignal(0, SignalZap); !errors.Is(err, ErrSignalNot2v2) {
		t.Fatalf("expected ErrSignalNot2v2, got %v", err)
	}

	// 4-player game accepts valid signals and enforces cooldown.
	g4, err := NewGame([]string{"A", "B", "C", "D"}, []bool{false, true, true, true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g4.SendPartnerSignal(0, "piscar_invalido"); !errors.Is(err, ErrSignalInvalid) {
		t.Fatalf("expected ErrSignalInvalid, got %v", err)
	}
	t0 := time.Date(2026, 12, 28, 22, 0, 0, 0, time.UTC)
	out, err := g4.SendPartnerSignalAt(0, SignalZap, t0)
	if err != nil {
		t.Fatalf("unexpected signal error: %v", err)
	}
	if out.SenderSeat != 0 || out.Signal != SignalZap || out.Team != 0 {
		t.Fatalf("unexpected signal outcome: %+v", out)
	}
	// Partner CPU (seat 2) sees the signal.
	sig, ok := g4.PartnerSignalFor(2)
	if !ok || sig.Strength != PartnerStrengthManilha {
		t.Fatalf("partner should receive manilha signal, got ok=%v sig=%+v", ok, sig)
	}
	// Opponent CPU (seat 1) must not receive partner signal.
	if _, ok := g4.PartnerSignalFor(1); ok {
		t.Fatalf("opponent should not receive partner signal")
	}
	// Cooldown blocks immediate second signal.
	if _, err := g4.SendPartnerSignalAt(0, SignalLiso, t0.Add(1*time.Second)); !errors.Is(err, ErrSignalCooldown) {
		t.Fatalf("expected ErrSignalCooldown, got %v", err)
	}
	// After cooldown, second signal succeeds.
	if _, err := g4.SendPartnerSignalAt(0, SignalLiso, t0.Add(5*time.Second)); err != nil {
		t.Fatalf("expected signal after cooldown to succeed, got %v", err)
	}
	// Mao de Ferro blocks signals.
	g4.mu.Lock()
	g4.hand.IsMaoDeFerro = true
	g4.mu.Unlock()
	if _, err := g4.SendPartnerSignalAt(0, SignalCopas, t0.Add(12*time.Second)); !errors.Is(err, ErrSignalMaoDeFerro) {
		t.Fatalf("expected ErrSignalMaoDeFerro, got %v", err)
	}
}

func TestSendPartnerSignalCatchRateIncreases(t *testing.T) {
	firstCaught := 0
	secondCaught := 0
	const trials = 400
	base := time.Date(2026, 12, 28, 22, 0, 0, 0, time.UTC)
	for i := 0; i < trials; i++ {
		g, err := NewGame([]string{"A", "B", "C", "D"}, []bool{false, true, true, true})
		if err != nil {
			t.Fatal(err)
		}
		o1, err := g.SendPartnerSignalAt(0, SignalZap, base)
		if err != nil {
			t.Fatal(err)
		}
		if o1.Caught {
			firstCaught++
		}
		o2, err := g.SendPartnerSignalAt(0, SignalCopas, base.Add(10*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if o2.Caught {
			secondCaught++
		}
	}
	if secondCaught <= firstCaught {
		t.Fatalf("expected second signal catch count (%d) > first (%d) over %d trials", secondCaught, firstCaught, trials)
	}
}
