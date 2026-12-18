package appcore

import (
	"encoding/json"
	"testing"
	"time"

	"truco-tui/internal/truco"
)

// Quando o host começa a partida, todo convidado presente no lobby deve ser
// arrastado para a mesa sem ação própria: o snapshot do convidado passa a
// mode=client_match com lobby.started=true e a partida presente (todos os
// assentos), e ele recebe o evento match_started (antes só o host recebia).
func TestHostStartDragsGuestFromLobbyToTable(t *testing.T) {
	host := NewRuntime()
	defer func() { _ = host.Close() }()
	guest := NewRuntime()
	defer func() { _ = guest.Close() }()

	hostPayload, _ := json.Marshal(CreateHostPayload{
		BindAddr:   "127.0.0.1:0",
		HostName:   "Host",
		NumPlayers: 2,
		Variant:    VariantMineiro,
	})
	if err := host.DispatchIntent(AppIntent{Kind: IntentCreateHostSession, Payload: hostPayload}); err != nil {
		t.Fatalf("create_host_session: %v", err)
	}
	inviteKey := host.SnapshotBundle().Lobby.InviteKey
	if inviteKey == "" {
		t.Fatal("host lobby invite key is empty")
	}

	joinPayload, _ := json.Marshal(JoinSessionPayload{Key: inviteKey, PlayerName: "Guest"})
	if err := guest.DispatchIntent(AppIntent{Kind: IntentJoinSession, Payload: joinPayload}); err != nil {
		t.Fatalf("join_session: %v", err)
	}

	// Antes do start: convidado no lobby, partida ausente, started=false.
	guestState := guest.SnapshotBundle()
	if guestState.Mode != ModeClientLobby || guestState.Match != nil {
		t.Fatalf("guest before start: mode=%q match=%v, want client_lobby/nil", guestState.Mode, guestState.Match)
	}
	if guestState.Lobby == nil || guestState.Lobby.Started {
		t.Fatalf("guest lobby before start: %+v, want started=false", guestState.Lobby)
	}
	if guestState.Lobby.Variant != VariantMineiro || guestState.Variant != VariantMineiro {
		t.Fatalf("guest lobby variant before start = %q/%q, want mineiro (anunciada pelo host)",
			guestState.Lobby.Variant, guestState.Variant)
	}

	// Espera o host enxergar o lobby cheio antes de começar.
	deadline := time.Now().Add(5 * time.Second)
	for {
		lobby := host.SnapshotBundle().Lobby
		if lobby != nil && len(lobby.Slots) == 2 && lobby.Slots[1] != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("host lobby never filled: %+v", lobby)
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = drainEvents(guest)

	if err := host.DispatchIntent(AppIntent{Kind: IntentStartHostedMatch}); err != nil {
		t.Fatalf("start_hosted_match: %v", err)
	}

	// Sem nenhuma ação do convidado, o snapshot dele deve virar mesa.
	matchStartedEvents := 0
	deadline = time.Now().Add(5 * time.Second)
	for {
		for _, ev := range drainEvents(guest) {
			if ev.Kind == EventMatchStarted {
				matchStartedEvents++
			}
		}
		guestState = guest.SnapshotBundle()
		if guestState.Mode == ModeClientMatch && guestState.Match != nil &&
			guestState.Lobby != nil && guestState.Lobby.Started && matchStartedEvents > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("guest not dragged to table: mode=%q lobby=%+v match=%v match_started=%d",
				guestState.Mode, guestState.Lobby, guestState.Match != nil, matchStartedEvents)
		}
		time.Sleep(10 * time.Millisecond)
	}

	if matchStartedEvents != 1 {
		t.Fatalf("guest match_started events = %d, want exactly 1", matchStartedEvents)
	}
	if guestState.Variant != VariantMineiro || guestState.Match.Variant != truco.VariantMineiro {
		t.Fatalf("guest variant = %q/%q, want mineiro", guestState.Variant, guestState.Match.Variant)
	}
	if len(guestState.Match.Players) != 2 {
		t.Fatalf("guest match players = %d, want 2 (todos os assentos na mesa)", len(guestState.Match.Players))
	}
	names := map[string]bool{}
	for _, p := range guestState.Match.Players {
		names[p.Name] = true
	}
	if !names["Host"] || !names["Guest"] {
		t.Fatalf("guest match player names = %v, want Host+Guest", names)
	}
	if guestState.Lobby.AssignedSeat != 1 || guestState.Match.CurrentPlayerIdx != 1 {
		t.Fatalf("guest seat = lobby %d / match %d, want 1/1",
			guestState.Lobby.AssignedSeat, guestState.Match.CurrentPlayerIdx)
	}

	hostState := host.SnapshotBundle()
	if hostState.Mode != ModeHostMatch || hostState.Lobby == nil || !hostState.Lobby.Started || hostState.Match == nil {
		t.Fatalf("host after start: mode=%q lobby=%+v match=%v", hostState.Mode, hostState.Lobby, hostState.Match != nil)
	}
}
