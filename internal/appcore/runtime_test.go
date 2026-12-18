package appcore

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"truco-tui/internal/netp2p"
	"truco-tui/internal/truco"
)

func TestRuntimeOfflineSeededSnapshotAndActions(t *testing.T) {
	rt := NewRuntime()
	defer func() { _ = rt.Close() }()

	payload, err := json.Marshal(NewOfflineGamePayload{
		PlayerNames: []string{"Ana", "CPU-2"},
		CPUFlags:    []bool{false, true},
		SeedLo:      7,
		SeedHi:      9,
	})
	if err != nil {
		t.Fatalf("Marshal payload: %v", err)
	}
	if err := rt.DispatchIntent(AppIntent{Kind: IntentNewOfflineGame, Payload: payload}); err != nil {
		t.Fatalf("Dispatch new_offline_game: %v", err)
	}

	state := rt.SnapshotBundle()
	if state.Mode != ModeOfflineMatch {
		t.Fatalf("mode = %q, want %s", state.Mode, ModeOfflineMatch)
	}
	if state.Match == nil {
		t.Fatal("match snapshot is nil")
	}
	if len(state.Match.Players) != 2 {
		t.Fatalf("players = %d, want 2", len(state.Match.Players))
	}

	foundMatchUpdate := false
	foundSessionReady := false
	for {
		ev, ok := rt.PollEvent()
		if !ok {
			break
		}
		if ev.Kind == EventMatchUpdated {
			foundMatchUpdate = true
		}
		if ev.Kind == EventSessionReady {
			foundSessionReady = true
		}
	}
	if !foundMatchUpdate {
		t.Fatal("expected at least one match_updated event")
	}
	if !foundSessionReady {
		t.Fatal("expected session_ready event")
	}
}

func TestRuntimeSnapshotJSONIncludesVersions(t *testing.T) {
	rt := NewRuntime()
	defer func() { _ = rt.Close() }()

	snapshotJSON, err := rt.SnapshotJSON()
	if err != nil {
		t.Fatalf("SnapshotJSON: %v", err)
	}

	var state SnapshotBundle
	if err := json.Unmarshal([]byte(snapshotJSON), &state); err != nil {
		t.Fatalf("Unmarshal snapshot JSON: %v", err)
	}
	if state.Versions.CoreAPIVersion != CoreAPIVersion {
		t.Fatalf("core_api_version = %d, want %d", state.Versions.CoreAPIVersion, CoreAPIVersion)
	}
	if state.Versions.SnapshotSchema != SnapshotSchemaMajor {
		t.Fatalf("snapshot_schema_version = %d, want %d", state.Versions.SnapshotSchema, SnapshotSchemaMajor)
	}
}

func TestRuntimeSnapshotIncludesDerivedActionState(t *testing.T) {
	rt := NewRuntime()
	defer func() { _ = rt.Close() }()

	payload, err := json.Marshal(NewOfflineGamePayload{
		PlayerNames: []string{"Ana", "CPU-2"},
		CPUFlags:    []bool{false, true},
		SeedLo:      7,
		SeedHi:      9,
	})
	if err != nil {
		t.Fatalf("Marshal payload: %v", err)
	}
	if err := rt.DispatchIntent(AppIntent{Kind: IntentNewOfflineGame, Payload: payload}); err != nil {
		t.Fatalf("Dispatch new_offline_game: %v", err)
	}

	state := rt.SnapshotBundle()
	if state.UI.Actions.LocalPlayerID != 0 {
		t.Fatalf("LocalPlayerID = %d, want 0", state.UI.Actions.LocalPlayerID)
	}
	if state.UI.Actions.MustRespond {
		t.Fatal("did not expect pending truco response at start of offline match")
	}
	if state.Match.TurnPlayer == state.Match.CurrentPlayerIdx && !state.UI.Actions.CanPlayCard {
		t.Fatal("expected play action to be available when it is the local turn with no pending raise")
	}
	if !state.UI.Actions.CanCloseSession {
		t.Fatal("expected close session to be available outside idle mode")
	}
}

func TestRuntimeSnapshotBundlePreservesTrickPiles(t *testing.T) {
	rt := NewRuntime()
	defer func() { _ = rt.Close() }()

	game, err := truco.NewGame([]string{"A", "B"}, []bool{false, false})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}

	gameState := game.Snapshot(0)
	gameState.LastTrickCards = []truco.PlayedCard{
		{PlayerID: 0, Card: truco.Card{Rank: "3", Suit: "Paus"}},
		{PlayerID: 1, Card: truco.Card{Rank: "2", Suit: "Paus"}},
	}
	gameState.LastTrickWinner = 0
	gameState.TrickPiles = []truco.TrickPile{
		{
			Winner: 0,
			Team:   0,
			Round:  1,
			Cards:  append([]truco.PlayedCard(nil), gameState.LastTrickCards...),
		},
	}

	rt.match = ptrMatch(gameState)

	state := rt.SnapshotBundle()
	if state.Match == nil {
		t.Fatal("match snapshot is nil")
	}
	if got := len(state.Match.TrickPiles); got != 1 {
		t.Fatalf("TrickPiles len = %d, want 1", got)
	}
	if got := len(state.Match.TrickPiles[0].Cards); got != 2 {
		t.Fatalf("TrickPiles[0].Cards len = %d, want 2", got)
	}
	if got := len(state.Match.LastTrickCards); got != 2 {
		t.Fatalf("LastTrickCards len = %d, want 2", got)
	}
}

func TestRuntimeSnapshotIncludesLobbySlotParityState(t *testing.T) {
	game, err := truco.NewGame([]string{"Host", "Guest"}, []bool{false, false})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	if !game.SetPlayerCPU(1, true, true) {
		t.Fatal("expected provisional CPU toggle to succeed")
	}

	rt := NewRuntime()
	rt.mode = ModeHostMatch
	rt.game = game
	rt.localSeat = 0
	rt.lobby = &LobbySnapshot{
		InviteKey:      "abc",
		Slots:          []string{"Host", "Guest"},
		AssignedSeat:   0,
		NumPlayers:     2,
		Started:        true,
		HostSeat:       0,
		ConnectedSeats: map[int]bool{0: true, 1: false},
	}
	rt.match = ptrMatch(game.Snapshot(0))

	state := rt.SnapshotBundle()
	if len(state.UI.LobbySlots) != 2 {
		t.Fatalf("LobbySlots = %d, want 2", len(state.UI.LobbySlots))
	}
	target := state.UI.LobbySlots[1]
	if target.Status != "provisional_cpu" {
		t.Fatalf("slot status = %q, want provisional_cpu", target.Status)
	}
	if !target.CanVoteHost {
		t.Fatal("expected occupied remote seat to be votable")
	}
	if !target.CanRequestReplacement {
		t.Fatal("expected disconnected occupied seat to allow replacement invite")
	}
	if !target.IsProvisionalCPU {
		t.Fatal("expected provisional CPU marker on disconnected seat")
	}
}

func TestRuntimeCloseSessionReturnsToIdleAndEmitsEvent(t *testing.T) {
	rt := NewRuntime()
	defer func() { _ = rt.Close() }()

	payload, err := json.Marshal(NewOfflineGamePayload{
		PlayerNames: []string{"Ana", "CPU-2"},
		CPUFlags:    []bool{false, true},
	})
	if err != nil {
		t.Fatalf("Marshal payload: %v", err)
	}
	if err := rt.DispatchIntent(AppIntent{Kind: IntentNewOfflineGame, Payload: payload}); err != nil {
		t.Fatalf("Dispatch new_offline_game: %v", err)
	}
	if err := rt.DispatchIntent(AppIntent{Kind: IntentCloseSession}); err != nil {
		t.Fatalf("Dispatch close_session: %v", err)
	}

	state := rt.SnapshotBundle()
	if state.Mode != ModeIdle {
		t.Fatalf("mode = %q, want %q", state.Mode, ModeIdle)
	}
	if state.Match != nil {
		t.Fatal("expected match snapshot to be cleared")
	}
	if state.Lobby != nil {
		t.Fatal("expected lobby snapshot to be cleared")
	}

	foundSessionClosed := false
	for {
		ev, ok := rt.PollEvent()
		if !ok {
			break
		}
		if ev.Kind == EventSessionClosed {
			foundSessionClosed = true
		}
	}
	if !foundSessionClosed {
		t.Fatal("expected session_closed event")
	}
}

func TestRuntimeClientLobbyPreservesDesiredRoleAcrossRefresh(t *testing.T) {
	rt := NewRuntime()

	rt.mode = ModeClientLobby
	rt.lobby = &LobbySnapshot{
		Role:         DesiredRolePartner,
		Slots:        []string{"Ana", "CPU-2"},
		AssignedSeat: 1,
		NumPlayers:   2,
		Started:      false,
		HostSeat:     0,
		ConnectedSeats: map[int]bool{
			0: true,
			1: true,
		},
	}
	rt.client = &netp2p.ClientSession{}

	rt.updateClientLobbyLocked()

	if rt.lobby == nil {
		t.Fatal("expected lobby snapshot to remain available")
	}
	if rt.lobby.Role != DesiredRolePartner {
		t.Fatalf("role = %q, want %q", rt.lobby.Role, DesiredRolePartner)
	}
}

func TestRunTickLoopFlushesOnceAfterMultipleSteps(t *testing.T) {
	stepCalls := 0
	flushCalls := 0

	changed, err := runTickLoop(12, nil, func() (bool, error) {
		stepCalls++
		return stepCalls <= 3, nil
	}, func() {
		flushCalls++
	})
	if err != nil {
		t.Fatalf("runTickLoop returned error: %v", err)
	}
	if !changed {
		t.Fatal("expected changed=true")
	}
	if stepCalls != 4 {
		t.Fatalf("stepCalls = %d, want 4", stepCalls)
	}
	if flushCalls != 1 {
		t.Fatalf("flushCalls = %d, want 1", flushCalls)
	}
}

func TestRunTickLoopFlushesPendingChangesBeforeError(t *testing.T) {
	stepCalls := 0
	flushCalls := 0

	changed, err := runTickLoop(12, nil, func() (bool, error) {
		stepCalls++
		switch stepCalls {
		case 1:
			return true, nil
		case 2:
			return false, json.Unmarshal([]byte("{"), &struct{}{})
		default:
			return false, nil
		}
	}, func() {
		flushCalls++
	})
	if err == nil {
		t.Fatal("expected runTickLoop to return an error")
	}
	if !changed {
		t.Fatal("expected changed=true before error")
	}
	if flushCalls != 1 {
		t.Fatalf("flushCalls = %d, want 1", flushCalls)
	}
}

func ptrMatch(s truco.Snapshot) *truco.Snapshot {
	return &s
}

func TestRuntimeTickDoesNotLetCPUPartnerStealPendingTrucoFromHuman(t *testing.T) {
	game, err := truco.NewGameWithSeed(
		[]string{"Jogador", "CPU-adv1", "CPU-amiga", "CPU-adv2"},
		[]bool{false, true, true, true},
		1, 2,
	)
	if err != nil {
		t.Fatalf("NewGameWithSeed: %v", err)
	}

	// Advance until it is CPU-adv1's turn (seat 1) or play cards until seat 1 has the turn.
	for i := 0; i < 4; i++ {
		turn := game.Snapshot(0).TurnPlayer
		if turn == 1 {
			break
		}
		if err := game.PlayCard(turn, 0); err != nil {
			t.Fatalf("PlayCard(%d, 0): %v", turn, err)
		}
	}
	if err := game.AskTruco(1); err != nil {
		t.Fatalf("AskTruco(1): %v", err)
	}

	rt := NewRuntime()
	defer func() { _ = rt.Close() }()
	rt.mode = ModeOfflineMatch
	rt.game = game
	rt.localSeat = 0
	rt.match = ptrMatch(game.Snapshot(0))

	tickPayload, _ := json.Marshal(TickPayload{MaxSteps: 12})
	if err := rt.DispatchIntent(AppIntent{Kind: IntentTick, Payload: tickPayload}); err != nil {
		t.Fatalf("IntentTick: %v", err)
	}

	state := rt.SnapshotBundle()
	if state.Match == nil {
		t.Fatal("match snapshot is nil")
	}
	if state.Match.PendingRaiseFor != 0 {
		t.Fatalf("PendingRaiseFor = %d, want 0 (CPU-amiga must not auto-respond)", state.Match.PendingRaiseFor)
	}
	if !state.UI.Actions.CanRefuse {
		t.Fatal("expected CanRefuse=true for local human player")
	}

	refusePayload, _ := json.Marshal(GameActionPayload{Action: "refuse"})
	if err := rt.DispatchIntent(AppIntent{Kind: IntentGameAction, Payload: refusePayload}); err != nil {
		t.Fatalf("refuse after tick failed: %v", err)
	}
}

func TestRuntimeOfflineChatGuardrails(t *testing.T) {
	rt := NewRuntime()
	defer func() { _ = rt.Close() }()

	startPayload, _ := json.Marshal(NewOfflineGamePayload{
		PlayerNames: []string{"Jogador", "CPU-1"},
		CPUFlags:    []bool{false, true},
	})
	if err := rt.DispatchIntent(AppIntent{Kind: IntentNewOfflineGame, Payload: startPayload}); err != nil {
		t.Fatalf("NewOfflineGame: %v", err)
	}

	send := func(text string) error {
		p, _ := json.Marshal(SendChatPayload{Text: text})
		return rt.DispatchIntent(AppIntent{Kind: IntentSendChat, Payload: p})
	}

	// Normal message with ANSI codes should be sanitized and succeed.
	if err := send("\x1b[32mBoa jogada!\x1b[0m"); err != nil {
		t.Fatalf("valid chat failed: %v", err)
	}
	foundSanitized := false
	for {
		ev, ok := rt.PollEvent()
		if !ok {
			break
		}
		if ev.Kind == EventChat {
			if m, ok := ev.Payload.(map[string]any); ok && m["text"] == "Boa jogada!" {
				foundSanitized = true
			}
		}
	}
	if !foundSanitized {
		t.Fatalf("expected sanitized EventChat for Boa jogada!")
	}

	// Links and abusive content must be rejected.
	if err := send("https://spam.example"); err == nil {
		t.Fatal("expected link in chat to fail")
	}
	if err := send("vai tomar no cu"); err == nil {
		t.Fatal("expected abusive language in chat to fail")
	}

	// Flood/rate limit must reject excess messages.
	for i := 0; i < 4; i++ {
		_ = send(fmt.Sprintf("msg %d", i))
	}
	if err := send("msg extra"); err == nil {
		t.Fatal("expected rate-limited chat to fail")
	}
}


func TestRuntimeOfflinePartnerQA(t *testing.T) {
	rt := NewRuntime()
	defer func() { _ = rt.Close() }()

	startPayload, _ := json.Marshal(NewOfflineGamePayload{
		PlayerNames: []string{"Você", "CPU-1", "Parceiro-CPU", "CPU-2"},
		CPUFlags:    []bool{false, true, true, true},
	})
	if err := rt.DispatchIntent(AppIntent{Kind: IntentNewOfflineGame, Payload: startPayload}); err != nil {
		t.Fatalf("NewOfflineGame: %v", err)
	}

	// Ao iniciar partida 2v2 offline, o parceiro CPU deve perguntar no chat.
	foundQuestion := false
	for {
		ev, ok := rt.PollEvent()
		if !ok {
			break
		}
		if ev.Kind == EventChat {
			if m, ok := ev.Payload.(map[string]any); ok && m["author"] == "Parceiro-CPU" {
				foundQuestion = true
			}
		}
	}
	if !foundQuestion {
		t.Fatalf("expected initial EventChat question from Parceiro-CPU in 4p offline match")
	}

	// Usuário responde "tenho manilha" e recebe confirmação do parceiro CPU.
	chatPayload, _ := json.Marshal(SendChatPayload{Text: "tenho manilha"})
	if err := rt.DispatchIntent(AppIntent{Kind: IntentSendChat, Payload: chatPayload}); err != nil {
		t.Fatalf("SendChat: %v", err)
	}
	foundReply := false
	for {
		ev, ok := rt.PollEvent()
		if !ok {
			break
		}
		if ev.Kind == EventChat {
			if m, ok := ev.Payload.(map[string]any); ok && m["author"] == "Parceiro-CPU" {
				foundReply = true
			}
		}
	}
	if !foundReply {
		t.Fatalf("expected EventChat reply from Parceiro-CPU after partner claim")
	}
}

func TestRecordIntentRedactsInviteKey(t *testing.T) {
	rt := NewRuntime()
	defer func() { _ = rt.Close() }()
	rt.mu.Lock()
	rt.recordIntentLocked(AppIntent{Kind: "join_session", Payload: json.RawMessage(`{"key":"segredo-123","name":"Ana"}`)})
	rt.mu.Unlock()
	log := rt.SnapshotBundle().Diagnostics.EventLog
	if len(log) != 1 {
		t.Fatalf("event log len = %d, want 1", len(log))
	}
	if strings.Contains(log[0], "segredo-123") {
		t.Fatalf("invite key leaked into event log: %s", log[0])
	}
	if !strings.Contains(log[0], `"key":"***"`) || !strings.Contains(log[0], `"name":"Ana"`) {
		t.Fatalf("unexpected redacted log entry: %s", log[0])
	}
}
