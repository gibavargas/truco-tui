package appcore

import (
	"encoding/json"
	"testing"
)

func TestExpansionMixedTableAndCPUFill(t *testing.T) {
	hostRT := NewRuntime()
	defer hostRT.Close()
	guestRT := NewRuntime()
	defer guestRT.Close()

	mustDispatch := func(rt *Runtime, kind string, payload any) {
		t.Helper()
		var raw json.RawMessage
		if payload != nil {
			b, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			raw = b
		}
		if err := rt.DispatchIntent(AppIntent{Kind: kind, Payload: raw}); err != nil {
			t.Fatalf("dispatch %s failed: %v", kind, err)
		}
	}

	mustDispatch(hostRT, IntentCreateHostSession, CreateHostPayload{
		BindAddr:   "127.0.0.1:0",
		HostName:   "Ana",
		Variant:    "mineiro",
		NumPlayers: 4,
	})
	inviteKey := hostRT.SnapshotBundle().Lobby.InviteKey
	if inviteKey == "" {
		t.Fatal("expected invite key")
	}

	mustDispatch(guestRT, IntentJoinSession, JoinSessionPayload{
		Key:         inviteKey,
		PlayerName:  "Beto",
		DesiredRole: DesiredRolePartner,
	})

	// Host starts 4p match filling remaining 2 open slots with permanent CPUs.
	mustDispatch(hostRT, IntentStartHostedMatch, StartHostedMatchPayload{
		FillWithCPU: true,
		CPUProfile:  "mestre",
	})

	bundle := hostRT.SnapshotBundle()
	if bundle.Mode != ModeHostMatch {
		t.Fatalf("host mode = %q, want %q", bundle.Mode, ModeHostMatch)
	}
	if bundle.Match == nil || bundle.Match.NumPlayers != 4 {
		t.Fatalf("expected 4-player match snapshot")
	}
	if bundle.Match.CPUProfile != "mestre" {
		t.Fatalf("match CPUProfile = %q, want mestre", bundle.Match.CPUProfile)
	}

	cpuCount := 0
	for _, p := range bundle.Match.Players {
		if p.CPU {
			cpuCount++
		}
	}
	if cpuCount != 2 {
		t.Fatalf("expected 2 permanent CPU players in mixed table, got %d", cpuCount)
	}
	permCount := 0
	for _, slot := range bundle.UI.LobbySlots {
		if slot.IsPermanentCPU {
			permCount++
		}
	}
	if permCount != 2 {
		t.Fatalf("expected 2 lobby slots marked IsPermanentCPU, got %d", permCount)
	}
}

func TestExpansionOfflineSignalsAndRematch(t *testing.T) {
	rt := NewRuntime()
	defer rt.Close()
	raw, _ := json.Marshal(NewOfflineGamePayload{
		PlayerNames: []string{"Voce", "CPU-adv-1", "CPU-amiga", "CPU-adv-2"},
		CPUFlags:    []bool{false, true, true, true},
		Variant:     "paulista",
		CPUProfile:  "malandro",
	})
	if err := rt.DispatchIntent(AppIntent{Kind: IntentNewOfflineGame, Payload: raw}); err != nil {
		t.Fatal(err)
	}
	b := rt.SnapshotBundle()
	if !b.UI.Actions.CanSendSignal {
		t.Fatal("expected CanSendSignal=true in 4p active hand")
	}
	sigRaw, _ := json.Marshal(SendSignalPayload{Signal: "zap"})
	if err := rt.DispatchIntent(AppIntent{Kind: IntentSendSignal, Payload: sigRaw}); err != nil {
		t.Fatalf("send_signal failed: %v", err)
	}
	foundSignal := false
	for {
		ev, ok := rt.PollEvent()
		if !ok {
			break
		}
		if ev.Kind == EventPartnerSignal {
			foundSignal = true
		}
	}
	if !foundSignal {
		t.Fatal("expected partner_signal event")
	}
	if err := rt.DispatchIntent(AppIntent{Kind: IntentRequestRematch}); err != nil {
		t.Fatalf("request_rematch offline failed: %v", err)
	}
	b2 := rt.SnapshotBundle()
	if b2.Match == nil || b2.Match.CPUProfile != "malandro" {
		t.Fatalf("rematch should preserve CPUProfile=malandro, got %+v", b2.Match)
	}
	if b2.Series == nil {
		t.Fatal("expected Series snapshot on bundle")
	}
}
