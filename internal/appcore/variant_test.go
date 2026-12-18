package appcore

import (
	"encoding/json"
	"strings"
	"testing"

	"truco-tui/internal/truco"
)

func TestRuntimeOfflineMineiroVariant(t *testing.T) {
	rt := NewRuntime()
	defer func() { _ = rt.Close() }()

	payload, err := json.Marshal(NewOfflineGamePayload{
		PlayerNames: []string{"Ana", "CPU-2"},
		CPUFlags:    []bool{false, true},
		Variant:     VariantMineiro,
		SeedLo:      7,
		SeedHi:      9,
	})
	if err != nil {
		t.Fatalf("Marshal payload: %v", err)
	}
	if err := rt.DispatchIntent(AppIntent{Kind: IntentNewOfflineGame, Payload: payload}); err != nil {
		t.Fatalf("Dispatch new_offline_game mineiro: %v", err)
	}

	state := rt.SnapshotBundle()
	if state.Variant != VariantMineiro {
		t.Fatalf("bundle variant = %q, want mineiro", state.Variant)
	}
	if state.Match == nil || state.Match.Variant != truco.VariantMineiro {
		t.Fatalf("match variant = %+v, want mineiro", state.Match)
	}
	if state.Match.CurrentHand.Stake != 2 {
		t.Fatalf("mineiro initial stake = %d, want 2", state.Match.CurrentHand.Stake)
	}
	if state.Match.CurrentHand.Vira.Rank != "" || state.Match.CurrentHand.Manilha != "" {
		t.Fatalf("mineiro must have no vira/manilha, got %+v", state.Match.CurrentHand)
	}
	// Versões não mudam: campo de variante é aditivo/opcional.
	if state.Versions.SnapshotSchema != SnapshotSchemaMajor {
		t.Fatalf("snapshot_schema_version = %d, want %d (sem bump)", state.Versions.SnapshotSchema, SnapshotSchemaMajor)
	}

	snapshotJSON, err := rt.SnapshotJSON()
	if err != nil {
		t.Fatalf("SnapshotJSON: %v", err)
	}
	if !strings.Contains(snapshotJSON, `"variant":"mineiro"`) {
		t.Fatalf("bundle JSON missing \"variant\":\"mineiro\": %s", snapshotJSON)
	}
	if !strings.Contains(snapshotJSON, `"Variant":"mineiro"`) {
		t.Fatalf("match JSON missing \"Variant\":\"mineiro\": %s", snapshotJSON)
	}
}

func TestRuntimeOfflineDefaultsToPaulista(t *testing.T) {
	rt := NewRuntime()
	defer func() { _ = rt.Close() }()

	// Payload antigo, sem o campo variant.
	payload := json.RawMessage(`{"player_names":["Ana","CPU-2"],"cpu_flags":[false,true],"seed_lo":7,"seed_hi":9}`)
	if err := rt.DispatchIntent(AppIntent{Kind: IntentNewOfflineGame, Payload: payload}); err != nil {
		t.Fatalf("Dispatch new_offline_game (payload antigo): %v", err)
	}
	state := rt.SnapshotBundle()
	if state.Variant != VariantPaulista || state.Match == nil || state.Match.Variant != truco.VariantPaulista {
		t.Fatalf("default variant = %q / %+v, want paulista", state.Variant, state.Match)
	}
	if state.Match.CurrentHand.Stake != 1 || state.Match.CurrentHand.Vira.Rank == "" {
		t.Fatalf("paulista stake/vira broken: %+v", state.Match.CurrentHand)
	}
}

func TestRuntimeRejectsInvalidVariant(t *testing.T) {
	rt := NewRuntime()
	defer func() { _ = rt.Close() }()

	payload, _ := json.Marshal(NewOfflineGamePayload{
		PlayerNames: []string{"Ana", "CPU-2"},
		CPUFlags:    []bool{false, true},
		Variant:     "gaucho",
	})
	if err := rt.DispatchIntent(AppIntent{Kind: IntentNewOfflineGame, Payload: payload}); err == nil {
		t.Fatal("invalid variant should be rejected")
	}
	if state := rt.SnapshotBundle(); state.Match != nil {
		t.Fatal("invalid variant must not start a match")
	}

	hostPayload, _ := json.Marshal(CreateHostPayload{
		HostName:   "Ana",
		NumPlayers: 2,
		Variant:    "gaucho",
	})
	if err := rt.DispatchIntent(AppIntent{Kind: IntentCreateHostSession, Payload: hostPayload}); err == nil {
		t.Fatal("invalid host variant should be rejected")
	}
}

func TestRuntimeHostLobbyCarriesVariant(t *testing.T) {
	rt := NewRuntime()
	defer func() { _ = rt.Close() }()

	payload, err := json.Marshal(CreateHostPayload{
		BindAddr:   "127.0.0.1:0",
		HostName:   "Ana",
		NumPlayers: 2,
		Variant:    VariantMineiro,
	})
	if err != nil {
		t.Fatalf("Marshal payload: %v", err)
	}
	if err := rt.DispatchIntent(AppIntent{Kind: IntentCreateHostSession, Payload: payload}); err != nil {
		t.Fatalf("Dispatch create_host_session mineiro: %v", err)
	}
	state := rt.SnapshotBundle()
	if state.Variant != VariantMineiro {
		t.Fatalf("bundle variant = %q, want mineiro", state.Variant)
	}
	if state.Lobby == nil || state.Lobby.Variant != VariantMineiro {
		t.Fatalf("lobby variant = %+v, want mineiro", state.Lobby)
	}
}
