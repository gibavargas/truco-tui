package appcore

import (
	"encoding/json"
	"testing"
)

func drainEvents(rt *Runtime) []AppEvent {
	var out []AppEvent
	for {
		ev, ok := rt.PollEvent()
		if !ok {
			break
		}
		out = append(out, ev)
	}
	return out
}

func TestRuntimePerInstanceLocaleIsolationAndCloseSafety(t *testing.T) {
	rtPT := NewRuntimeWithConfig(RuntimeConfig{})
	rtEN := NewRuntimeWithConfig(RuntimeConfig{})
	defer func() { _ = rtPT.Close() }()
	defer func() { _ = rtEN.Close() }()

	enPayload, _ := json.Marshal(SetLocalePayload{Locale: LocaleENUS})
	if err := rtEN.DispatchIntent(AppIntent{Kind: IntentSetLocale, Payload: enPayload}); err != nil {
		t.Fatalf("set_locale en-US failed: %v", err)
	}

	if got := rtPT.SnapshotBundle().Locale; got != LocalePTBR {
		t.Fatalf("rtPT locale = %q, want %q", got, LocalePTBR)
	}
	if got := rtEN.SnapshotBundle().Locale; got != LocaleENUS {
		t.Fatalf("rtEN locale = %q, want %q", got, LocaleENUS)
	}

	// Closing session twice or on idle must be non-blocking and safe.
	if err := rtPT.DispatchIntent(AppIntent{Kind: IntentCloseSession}); err != nil {
		t.Fatalf("close_session failed: %v", err)
	}
	if err := rtEN.Close(); err != nil {
		t.Fatalf("Close() failed: %v", err)
	}
}

func TestActionSnapshotCapabilitiesAndNoTickEventNoise(t *testing.T) {
	rt := NewRuntimeWithConfig(RuntimeConfig{})
	defer func() { _ = rt.Close() }()

	payload, err := json.Marshal(NewOfflineGamePayload{
		PlayerNames: []string{"Ana", "CPU-2"},
		CPUFlags:    []bool{false, true},
		SeedLo:      13,
		SeedHi:      37,
	})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	if err := rt.DispatchIntent(AppIntent{Kind: IntentNewOfflineGame, Payload: payload}); err != nil {
		t.Fatalf("new_offline_game: %v", err)
	}
	_ = drainEvents(rt)

	// Round 1: CanPlayFaceDown must be false; CanNewHand must be true in offline match.
	bundle := rt.SnapshotBundle()
	if bundle.UI.Actions.CanPlayFaceDown {
		t.Fatalf("CanPlayFaceDown should be false in Round 1")
	}
	if !bundle.UI.Actions.CanNewHand {
		t.Fatalf("CanNewHand should be true in active offline match")
	}

	// IntentTick should never emit a synthetic "tick" event.
	tickPayload, _ := json.Marshal(TickPayload{MaxSteps: 1})
	if err := rt.DispatchIntent(AppIntent{Kind: IntentTick, Payload: tickPayload}); err != nil {
		t.Fatalf("tick failed: %v", err)
	}
	for _, ev := range drainEvents(rt) {
		if ev.Kind == "tick" {
			t.Fatalf("unexpected \"tick\" event emitted: %+v", ev)
		}
	}
}

func TestReplacementInviteRequiresTableHost(t *testing.T) {
	rt := NewRuntimeWithConfig(RuntimeConfig{})
	defer func() { _ = rt.Close() }()

	// Calling request_replacement_invite outside an active host/client session fails cleanly.
	payload, _ := json.Marshal(ReplacementInvitePayload{TargetSeat: 1})
	err := rt.DispatchIntent(AppIntent{Kind: IntentRequestReplacementInvite, Payload: payload})
	if err == nil {
		t.Fatal("expected error requesting replacement invite without online session")
	}
}
