package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"truco-tui/internal/appcore"
)

func postActionHTTP(t *testing.T, srv http.Handler, action, sessionID string, body map[string]interface{}) (int, map[string]interface{}) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/api/"+action, &buf)
	req.Header.Set("Content-Type", "application/json")
	if sessionID != "" {
		req.Header.Set("X-Session-ID", sessionID)
	}
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	var result map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response for %s: %v\nbody: %s", action, err, w.Body.String())
	}
	return w.Code, result
}

func postAction(t *testing.T, srv http.Handler, action, sessionID string, body map[string]interface{}) map[string]interface{} {
	t.Helper()
	_, result := postActionHTTP(t, srv, action, sessionID, body)
	return result
}

func createSession(t *testing.T, srv http.Handler) string {
	t.Helper()
	res := postAction(t, srv, "createSession", "", nil)
	if !res["ok"].(bool) {
		t.Fatalf("createSession failed: %v", res["error"])
	}
	sid, _ := res["sessionId"].(string)
	if sid == "" {
		t.Fatalf("missing sessionId: %v", res)
	}
	return sid
}

func parseBundle(t *testing.T, res map[string]interface{}) map[string]interface{} {
	t.Helper()
	bundle, ok := res["bundle"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected bundle in result, got %v", res["bundle"])
	}
	return bundle
}

func parseSnapshot(t *testing.T, res map[string]interface{}) map[string]interface{} {
	t.Helper()
	raw, ok := res["snapshot"].(string)
	if !ok || raw == "" {
		t.Fatalf("expected snapshot JSON string in result")
	}
	var snap map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	return snap
}

func eventKinds(t *testing.T, res map[string]interface{}) []string {
	t.Helper()
	raw, ok := res["events"].([]interface{})
	if !ok {
		t.Fatalf("expected events array, got %T", res["events"])
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		ev, ok := item.(map[string]interface{})
		if !ok {
			t.Fatalf("expected event object, got %T", item)
		}
		kind, _ := ev["kind"].(string)
		out = append(out, kind)
	}
	return out
}

func requireSessionNetwork(t *testing.T, res map[string]interface{}) map[string]interface{} {
	t.Helper()
	session, ok := res["session"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected session in response")
	}
	network, ok := session["network"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected session.network in response, got %v", session["network"])
	}
	return network
}

func containsKind(kinds []string, target string) bool {
	for _, kind := range kinds {
		if kind == target {
			return true
		}
	}
	return false
}

func eventsContainText(t *testing.T, res map[string]interface{}, text string) bool {
	t.Helper()
	raw, ok := res["events"].([]interface{})
	if !ok {
		t.Fatalf("expected events array, got %T", res["events"])
	}
	for _, item := range raw {
		ev, ok := item.(map[string]interface{})
		if !ok {
			t.Fatalf("expected event object, got %T", item)
		}
		payload, ok := ev["payload"].(map[string]interface{})
		if !ok {
			continue
		}
		for _, value := range payload {
			if s, ok := value.(string); ok && strings.Contains(s, text) {
				return true
			}
		}
	}
	return false
}

func replacementInviteKey(t *testing.T, res map[string]interface{}) string {
	t.Helper()
	raw, ok := res["events"].([]interface{})
	if !ok {
		t.Fatalf("expected events array, got %T", res["events"])
	}
	for _, item := range raw {
		ev, ok := item.(map[string]interface{})
		if !ok {
			t.Fatalf("expected event object, got %T", item)
		}
		if ev["kind"] != appcore.EventReplacementInvite {
			continue
		}
		payload, ok := ev["payload"].(map[string]interface{})
		if !ok {
			t.Fatalf("expected replacement payload, got %T", ev["payload"])
		}
		key, _ := payload["invite_key"].(string)
		return key
	}
	return ""
}

func waitForHTTPCondition(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timeout waiting: %s", msg)
}

func createAndStart(t *testing.T, srv http.Handler) string {
	t.Helper()
	sid := createSession(t, srv)
	res := postAction(t, srv, "startGame", sid, map[string]interface{}{
		"numPlayers": 2,
		"name":       "Tester",
	})
	if !res["ok"].(bool) {
		t.Fatalf("startGame failed: %v", res["error"])
	}
	return sid
}

func advanceBrowserSessionUntilPlayableRound(t *testing.T, srv http.Handler, sid string, minRound int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		res := postAction(t, srv, "snapshot", sid, nil)
		snap := parseSnapshot(t, res)
		hand := snap["CurrentHand"].(map[string]interface{})
		round := int(hand["Round"].(float64))
		pending, _ := snap["PendingRaiseFor"].(float64)
		turn := int(snap["TurnPlayer"].(float64))
		roundCards, _ := hand["RoundCards"].([]interface{})

		if round >= minRound && turn == 0 && int(pending) == -1 && len(roundCards) == 0 {
			return
		}
		if int(pending) == 0 {
			res = postAction(t, srv, "accept", sid, nil)
			if !res["ok"].(bool) {
				t.Fatalf("accept pending truco failed while advancing browser round: %v", res["error"])
			}
			continue
		}
		if turn == 0 {
			res = postAction(t, srv, "play", sid, map[string]interface{}{"cardIndex": 0})
			if !res["ok"].(bool) {
				t.Fatalf("play while advancing browser round failed: %v", res["error"])
			}
			continue
		}
		_ = postAction(t, srv, "autoCpuLoopTick", sid, nil)
	}
	t.Fatalf("timeout advancing browser session to playable round %d", minRound)
}

func TestCreateSession(t *testing.T) {
	srv := newAPIServer()
	_ = createSession(t, srv)
}

func TestStartGameReturnsBundleSnapshotAndContractVersions(t *testing.T) {
	srv := newAPIServer()
	sid := createSession(t, srv)

	res := postAction(t, srv, "startGame", sid, map[string]interface{}{
		"numPlayers": 2,
		"name":       "Tester",
	})
	if !res["ok"].(bool) {
		t.Fatalf("startGame failed: %v", res["error"])
	}
	if res["mode"] != appcore.ModeOfflineMatch {
		t.Fatalf("mode = %v, want %q", res["mode"], appcore.ModeOfflineMatch)
	}

	bundle := parseBundle(t, res)
	versions := bundle["versions"].(map[string]interface{})
	if int(versions["core_api_version"].(float64)) != appcore.CoreAPIVersion {
		t.Fatalf("core_api_version = %v, want %d", versions["core_api_version"], appcore.CoreAPIVersion)
	}
	if int(versions["snapshot_schema_version"].(float64)) != appcore.SnapshotSchemaMajor {
		t.Fatalf("snapshot_schema_version = %v, want %d", versions["snapshot_schema_version"], appcore.SnapshotSchemaMajor)
	}

	snap := parseSnapshot(t, res)
	if int(snap["NumPlayers"].(float64)) != 2 {
		t.Fatalf("NumPlayers = %v, want 2", snap["NumPlayers"])
	}
}

func TestStartGameNormalizesEmptyMatchSlicesForBrowser(t *testing.T) {
	srv := newAPIServer()
	sid := createSession(t, srv)

	res := postAction(t, srv, "startGame", sid, map[string]interface{}{
		"numPlayers": 2,
		"name":       "Tester",
	})
	if !res["ok"].(bool) {
		t.Fatalf("startGame failed: %v", res["error"])
	}

	bundle := parseBundle(t, res)
	match, ok := bundle["match"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected bundle.match, got %T", bundle["match"])
	}
	hand, ok := match["CurrentHand"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected match.CurrentHand, got %T", match["CurrentHand"])
	}
	if roundCards, ok := hand["RoundCards"].([]interface{}); !ok || len(roundCards) != 0 {
		t.Fatalf("RoundCards = %v, want empty array", hand["RoundCards"])
	}
	if trickResults, ok := hand["TrickResults"].([]interface{}); !ok || len(trickResults) != 0 {
		t.Fatalf("TrickResults = %v, want empty array", hand["TrickResults"])
	}
	if logs, ok := match["Logs"].([]interface{}); !ok {
		t.Fatalf("Logs = %v, want array", match["Logs"])
	} else if len(logs) == 0 {
		t.Fatalf("Logs should contain at least the initial match events")
	}

	snap := parseSnapshot(t, res)
	snapHand := snap["CurrentHand"].(map[string]interface{})
	if roundCards, ok := snapHand["RoundCards"].([]interface{}); !ok || len(roundCards) != 0 {
		t.Fatalf("snapshot RoundCards = %v, want empty array", snapHand["RoundCards"])
	}
	if trickResults, ok := snapHand["TrickResults"].([]interface{}); !ok || len(trickResults) != 0 {
		t.Fatalf("snapshot TrickResults = %v, want empty array", snapHand["TrickResults"])
	}
}

func TestSetLocaleDrainsRuntimeEventsExactlyOnce(t *testing.T) {
	srv := newAPIServer()
	sid := createSession(t, srv)

	res := postAction(t, srv, "setLocale", sid, map[string]interface{}{
		"locale": appcore.LocaleENUS,
	})
	if !res["ok"].(bool) {
		t.Fatalf("setLocale failed: %v", res["error"])
	}
	kinds := eventKinds(t, res)
	if !containsKind(kinds, appcore.EventLocaleChanged) {
		t.Fatalf("expected %q in events, got %v", appcore.EventLocaleChanged, kinds)
	}

	res = postAction(t, srv, "pullOnlineEvents", sid, nil)
	if !res["ok"].(bool) {
		t.Fatalf("pullOnlineEvents failed: %v", res["error"])
	}
	kinds = eventKinds(t, res)
	if len(kinds) != 0 {
		t.Fatalf("expected drained queue to be empty, got %v", kinds)
	}
}

func TestPlayRequiresCardIndexErrorCode(t *testing.T) {
	srv := newAPIServer()
	sid := createSession(t, srv)
	_ = postAction(t, srv, "startGame", sid, map[string]interface{}{
		"numPlayers": 2,
		"name":       "Tester",
	})

	res := postAction(t, srv, "play", sid, nil)
	if res["ok"].(bool) {
		t.Fatalf("expected play without cardIndex to fail")
	}
	if res["error_code"] != "missing_card_index" {
		t.Fatalf("error_code = %v, want missing_card_index", res["error_code"])
	}
}

func TestPlayFaceDownMasksBrowserSnapshot(t *testing.T) {
	srv := newAPIServer()
	sid := createAndStart(t, srv)
	advanceBrowserSessionUntilPlayableRound(t, srv, sid, 2)

	res := postAction(t, srv, "play", sid, map[string]interface{}{
		"cardIndex": 0,
		"faceDown":  true,
	})
	if !res["ok"].(bool) {
		t.Fatalf("play face-down failed: %v", res["error"])
	}

	snap := parseSnapshot(t, res)
	roundCardsRaw := snap["CurrentHand"].(map[string]interface{})["RoundCards"]
	roundCards, ok := roundCardsRaw.([]interface{})
	if !ok || len(roundCards) != 1 {
		t.Fatalf("round cards = %v, want one played card", roundCardsRaw)
	}
	played := roundCards[0].(map[string]interface{})
	if played["FaceDown"] != true {
		t.Fatalf("expected FaceDown=true, got %v", played["FaceDown"])
	}
	card := played["Card"].(map[string]interface{})
	if rank, _ := card["Rank"].(string); rank != "" {
		t.Fatalf("masked browser snapshot leaked rank %q", rank)
	}
}

func TestRuntimeErrorsExposeNormalizedErrorCodeAndBundle(t *testing.T) {
	srv := newAPIServer()
	sid := createSession(t, srv)

	code, res := postActionHTTP(t, srv, "startOnlineHost", sid, map[string]interface{}{
		"name":       "Host",
		"numPlayers": 2,
		"relay_url":  "://bad relay url",
	})
	if res["ok"].(bool) {
		t.Fatalf("expected invalid relay URL to fail")
	}
	if code == http.StatusOK {
		t.Fatalf("status = %d, want non-OK", code)
	}
	if res["error_code"] != "create_host_failed" {
		t.Fatalf("error_code = %v, want create_host_failed", res["error_code"])
	}
	bundle := parseBundle(t, res)
	connection := bundle["connection"].(map[string]interface{})
	lastError := connection["last_error"].(map[string]interface{})
	if lastError["code"] != "create_host_failed" {
		t.Fatalf("last_error.code = %v, want create_host_failed", lastError["code"])
	}
}

func TestStartOnlineHostIncludesNetworkSnapshot(t *testing.T) {
	srv := newAPIServer()
	sid := createSession(t, srv)

	res := postAction(t, srv, "startOnlineHost", sid, map[string]interface{}{
		"name":       "Host",
		"numPlayers": 2,
	})
	if !res["ok"].(bool) {
		t.Fatalf("startOnlineHost failed: %v", res["error"])
	}

	network := requireSessionNetwork(t, res)
	if network["transport"] != "tcp_tls" {
		t.Fatalf("transport = %v, want tcp_tls", network["transport"])
	}
	if mixed, _ := network["mixed_protocol_session"].(bool); mixed {
		t.Fatalf("mixed_protocol_session = %v, want false", mixed)
	}
	seatVersions, ok := network["seat_protocol_versions"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected seat_protocol_versions, got %v", network["seat_protocol_versions"])
	}
	if seatVersions["0"] != float64(2) {
		t.Fatalf("seat 0 protocol = %v, want 2", seatVersions["0"])
	}
}

func TestJoinOnlineIncludesNegotiatedProtocolVersion(t *testing.T) {
	srv := newAPIServer()
	hostSID := createSession(t, srv)
	clientSID := createSession(t, srv)

	hostRes := postAction(t, srv, "startOnlineHost", hostSID, map[string]interface{}{
		"name":       "Host",
		"numPlayers": 2,
	})
	if !hostRes["ok"].(bool) {
		t.Fatalf("startOnlineHost failed: %v", hostRes["error"])
	}
	session := hostRes["session"].(map[string]interface{})
	key := session["inviteKey"].(string)

	res := postAction(t, srv, "joinOnline", clientSID, map[string]interface{}{
		"name": "Guest",
		"key":  key,
		"role": "auto",
	})
	if !res["ok"].(bool) {
		t.Fatalf("joinOnline failed: %v", res["error"])
	}

	network := requireSessionNetwork(t, res)
	if network["transport"] != "tcp_tls" {
		t.Fatalf("transport = %v, want tcp_tls", network["transport"])
	}
	if network["negotiated_protocol_version"] != float64(2) {
		t.Fatalf("negotiated_protocol_version = %v, want 2", network["negotiated_protocol_version"])
	}
}

func TestOnlineHostJoinStartMatchAndChatContract(t *testing.T) {
	srv := newAPIServer()
	hostSID := createSession(t, srv)
	clientSID := createSession(t, srv)

	hostRes := postAction(t, srv, "startOnlineHost", hostSID, map[string]interface{}{
		"name":           "Host",
		"numPlayers":     2,
		"transport_mode": "tcp_tls",
	})
	if !hostRes["ok"].(bool) {
		t.Fatalf("startOnlineHost failed: %v", hostRes["error"])
	}
	session := hostRes["session"].(map[string]interface{})
	key := session["inviteKey"].(string)
	if key == "" {
		t.Fatal("expected visible invite key")
	}

	joinRes := postAction(t, srv, "joinOnline", clientSID, map[string]interface{}{
		"name": "Guest",
		"key":  key,
		"role": "auto",
	})
	if !joinRes["ok"].(bool) {
		t.Fatalf("joinOnline failed: %v", joinRes["error"])
	}
	if joinRes["mode"] != appcore.ModeClientLobby {
		t.Fatalf("client mode after join = %v, want %q", joinRes["mode"], appcore.ModeClientLobby)
	}

	waitForHTTPCondition(t, 2*time.Second, func() bool {
		res := postAction(t, srv, "pollEvents", hostSID, nil)
		session := res["session"].(map[string]interface{})
		slots, ok := session["slots"].([]interface{})
		return ok && len(slots) == 2 && slots[0] == "Host" && slots[1] == "Guest"
	}, "host lobby should show joined guest through the runtime session snapshot")

	startRes := postAction(t, srv, "startOnlineMatch", hostSID, nil)
	if !startRes["ok"].(bool) {
		t.Fatalf("startOnlineMatch failed: %v", startRes["error"])
	}
	if startRes["mode"] != appcore.ModeHostMatch {
		t.Fatalf("host mode after match start = %v, want %q", startRes["mode"], appcore.ModeHostMatch)
	}
	if !containsKind(eventKinds(t, startRes), appcore.EventMatchStarted) {
		t.Fatalf("host events after start did not include %q", appcore.EventMatchStarted)
	}

	waitForHTTPCondition(t, 2*time.Second, func() bool {
		res := postAction(t, srv, "pollEvents", clientSID, nil)
		if res["mode"] != appcore.ModeClientMatch {
			return false
		}
		bundle := parseBundle(t, res)
		if bundle["match"] == nil {
			return false
		}
		ui := bundle["ui"].(map[string]interface{})
		actions := ui["actions"].(map[string]interface{})
		return actions["can_close_session"] == true
	}, "client should receive match state and runtime-derived UI actions")

	chatRes := postAction(t, srv, "sendChat", clientSID, map[string]interface{}{
		"message": "boa mao",
	})
	if !chatRes["ok"].(bool) {
		t.Fatalf("sendChat failed: %v", chatRes["error"])
	}
	waitForHTTPCondition(t, 2*time.Second, func() bool {
		res := postAction(t, srv, "pollEvents", hostSID, nil)
		return eventsContainText(t, res, "boa mao")
	}, "host should receive client chat through online match events")

	closeRes := postAction(t, srv, "closeSession", clientSID, nil)
	if !closeRes["ok"].(bool) {
		t.Fatalf("closeSession failed: %v", closeRes["error"])
	}
	waitForHTTPCondition(t, 2*time.Second, func() bool {
		res := postAction(t, srv, "pollEvents", hostSID, nil)
		session := res["session"].(map[string]interface{})
		connected, ok := session["connected"].([]interface{})
		return ok && len(connected) == 2 && connected[0] == true && connected[1] == false
	}, "host should observe disconnected guest seat")

	replacementRes := postAction(t, srv, "requestReplacementInvite", hostSID, map[string]interface{}{
		"slot": 1,
	})
	if !replacementRes["ok"].(bool) {
		t.Fatalf("requestReplacementInvite failed: %v", replacementRes["error"])
	}
	if !containsKind(eventKinds(t, replacementRes), appcore.EventReplacementInvite) {
		t.Fatalf("replacement events did not include %q", appcore.EventReplacementInvite)
	}
	if replacementInviteKey(t, replacementRes) == "" {
		t.Fatal("expected replacement invite event to include invite key")
	}
}

func TestResetReturnsRuntimeToIdleAndEmitsSessionClosed(t *testing.T) {
	srv := newAPIServer()
	sid := createSession(t, srv)
	_ = postAction(t, srv, "startGame", sid, map[string]interface{}{
		"numPlayers": 2,
		"name":       "Tester",
	})

	code, res := postActionHTTP(t, srv, "reset", sid, nil)
	if code != http.StatusOK {
		t.Fatalf("status = %d, want %d", code, http.StatusOK)
	}
	if !res["ok"].(bool) {
		t.Fatalf("reset failed: %v", res["error"])
	}
	if res["mode"] != appcore.ModeIdle {
		t.Fatalf("mode = %v, want %q", res["mode"], appcore.ModeIdle)
	}
	bundle := parseBundle(t, res)
	if bundle["lobby"] != nil {
		t.Fatal("expected lobby to be cleared after reset")
	}
	kinds := eventKinds(t, res)
	if !containsKind(kinds, appcore.EventSessionClosed) {
		t.Fatalf("expected %q in events, got %v", appcore.EventSessionClosed, kinds)
	}
}

func TestNewHandStartsAnotherHandInSameMatch(t *testing.T) {
	srv := newAPIServer()
	sid := createAndStart(t, srv)

	res := postAction(t, srv, "newHand", sid, nil)
	if !res["ok"].(bool) {
		t.Fatalf("newHand failed: %v", res["error"])
	}
	if res["mode"] != appcore.ModeOfflineMatch {
		t.Fatalf("mode = %v, want %q", res["mode"], appcore.ModeOfflineMatch)
	}
}

func TestAutoCpuLoopTickReturnsBundle(t *testing.T) {
	srv := newAPIServer()
	sid := createAndStart(t, srv)

	res := postAction(t, srv, "autoCpuLoopTick", sid, nil)
	if !res["ok"].(bool) {
		t.Fatalf("autoCpuLoopTick failed: %v", res["error"])
	}
	if res["bundle"] == nil {
		t.Fatalf("expected bundle field in response")
	}
}

func TestCloseSessionDeletesBrowserSession(t *testing.T) {
	srv := newAPIServer()
	sid := createSession(t, srv)

	code, res := postActionHTTP(t, srv, "closeSession", sid, nil)
	if code != http.StatusOK {
		t.Fatalf("status = %d, want %d", code, http.StatusOK)
	}
	if !res["ok"].(bool) {
		t.Fatalf("closeSession failed: %v", res["error"])
	}
	if closed, _ := res["sessionClosed"].(bool); !closed {
		t.Fatalf("sessionClosed = %v, want true", res["sessionClosed"])
	}

	code, res = postActionHTTP(t, srv, "snapshot", sid, nil)
	if code != http.StatusNotFound {
		t.Fatalf("status after close = %d, want %d", code, http.StatusNotFound)
	}
	if res["error_code"] != "session_not_found" {
		t.Fatalf("error_code after close = %v, want session_not_found", res["error_code"])
	}
}

func TestUnknownActionReturnsStructuredError(t *testing.T) {
	srv := newAPIServer()
	sid := createSession(t, srv)

	code, res := postActionHTTP(t, srv, "doesNotExist", sid, nil)
	if res["ok"].(bool) {
		t.Fatalf("expected unknown action to fail")
	}
	if code == http.StatusOK {
		t.Fatalf("status = %d, want non-OK", code)
	}
	if res["error_code"] != "unknown_action" {
		t.Fatalf("error_code = %v, want unknown_action", res["error_code"])
	}
}

func TestMissingSessionReturnsNotFound(t *testing.T) {
	srv := newAPIServer()
	code, res := postActionHTTP(t, srv, "snapshot", "missing-session", nil)
	if code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", code, http.StatusNotFound)
	}
	if res["error_code"] != "session_not_found" {
		t.Fatalf("error_code = %v, want session_not_found", res["error_code"])
	}
}

func TestOnlyPostAllowed(t *testing.T) {
	srv := newAPIServer()
	req := httptest.NewRequest(http.MethodGet, "/api/createSession", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusMethodNotAllowed)
	}
	var res map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if res["error_code"] != "method_not_allowed" {
		t.Fatalf("error_code = %v, want method_not_allowed", res["error_code"])
	}
}

func TestResolveStaticRootUsesEnvOverride(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}

	t.Setenv("TRUCO_WEB_ROOT", dir)
	if got := resolveStaticRoot(); got != dir {
		t.Fatalf("resolveStaticRoot() = %q, want %q", got, dir)
	}
}

func TestStaticHandlerServesIndexAndAssets(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html><title>browser</title>"), 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "app.js"), []byte("console.log('ok')"), 0o644); err != nil {
		t.Fatalf("write asset: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "favicon.ico"), []byte("ico"), 0o644); err != nil {
		t.Fatalf("write favicon: %v", err)
	}

	handler := newStaticHandler(dir)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "<title>browser</title>") {
		t.Fatalf("GET / returned unexpected body: %s", w.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /assets/app.js = %d, want 200", w.Code)
	}

	req = httptest.NewRequest(http.MethodHead, "/favicon.ico", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("HEAD /favicon.ico = %d, want 200", w.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/round/truco", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /round/truco = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "<title>browser</title>") {
		t.Fatalf("client route fallback returned unexpected body: %s", w.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("GET /assets/missing.js = %d, want 404", w.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/favicon-missing.ico", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("GET /favicon-missing.ico = %d, want 404", w.Code)
	}
}

func TestOversizedPayloadReturns413AndMissingSlotReturns400(t *testing.T) {
	srv := newAPIServer()
	sid := createSession(t, srv)

	// Exceed MaxBytesReader (64KiB) -> 413 payload_too_large.
	huge := `{"message":"` + strings.Repeat("x", 70*1024) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/sendChat", strings.NewReader(huge))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Session-ID", sid)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusRequestEntityTooLarge)
	}
	var res map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode 413 body: %v", err)
	}
	if res["error_code"] != "payload_too_large" {
		t.Fatalf("error_code = %v, want payload_too_large", res["error_code"])
	}

	// Missing slot on sendHostVote / requestReplacementInvite -> 400 missing_slot (never silent slot 0).
	for _, action := range []string{"sendHostVote", "requestReplacementInvite"} {
		code, errBody := postActionHTTP(t, srv, action, sid, map[string]interface{}{})
		if code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want %d", action, code, http.StatusBadRequest)
		}
		if errBody["error_code"] != "missing_slot" {
			t.Fatalf("%s error_code = %v, want missing_slot", action, errBody["error_code"])
		}
	}
}

func TestBrowserSessionsIsolateAndCleanUpAppDataDirs(t *testing.T) {
	srv := newAPIServer()
	defer srv.store.closeAll()

	s1 := srv.store.create()
	s2 := srv.store.create()
	if s1 == "" || s2 == "" || s1 == s2 {
		t.Fatalf("expected two distinct session IDs, got %q and %q", s1, s2)
	}

	dir1 := srv.store.get(s1).dataDir
	dir2 := srv.store.get(s2).dataDir
	if dir1 == "" || dir2 == "" || dir1 == dir2 {
		t.Fatalf("expected distinct non-empty session dataDirs, got %q and %q", dir1, dir2)
	}
	if _, err := os.Stat(dir1); err != nil {
		t.Fatalf("expected session 1 dataDir to exist: %v", err)
	}

	srv.store.delete(s1)
	if _, err := os.Stat(dir1); !os.IsNotExist(err) {
		t.Fatalf("expected session 1 dataDir to be removed after delete, stat err=%v", err)
	}
	if _, err := os.Stat(dir2); err != nil {
		t.Fatalf("expected session 2 dataDir to remain intact, stat err=%v", err)
	}
}

func TestOfflinePlayersUseFriendlyAndOpponentCPUNames(t *testing.T) {
	names2, cpus2 := offlinePlayers("Joao", 2, "pt-BR")
	want2 := []string{"Joao", "CPU-adv-1"}
	if len(names2) != len(want2) || len(cpus2) != len(want2) {
		t.Fatalf("2p len mismatch: names=%v cpus=%v", names2, cpus2)
	}
	for i := range want2 {
		if names2[i] != want2[i] {
			t.Fatalf("2p names[%d] = %q, want %q", i, names2[i], want2[i])
		}
	}

	names4, cpus4 := offlinePlayers("Joao", 4, "pt-BR")
	want4 := []string{"Joao", "CPU-adv-1", "CPU-amiga", "CPU-adv-2"}
	if len(names4) != len(want4) || len(cpus4) != len(want4) {
		t.Fatalf("4p len mismatch: names=%v cpus=%v", names4, cpus4)
	}
	for i := range want4 {
		if names4[i] != want4[i] {
			t.Fatalf("4p names[%d] = %q, want %q", i, names4[i], want4[i])
		}
	}
}

func TestStartGameMineiroVariant(t *testing.T) {
	srv := newAPIServer()
	sid := createSession(t, srv)

	res := postAction(t, srv, "startGame", sid, map[string]interface{}{
		"name":       "Voce",
		"numPlayers": 2,
		"variant":    "mineiro",
	})
	if !res["ok"].(bool) {
		t.Fatalf("startGame mineiro failed: %v", res["error"])
	}
	if res["variant"] != "mineiro" {
		t.Fatalf("top-level variant = %v, want mineiro", res["variant"])
	}
	bundle := parseBundle(t, res)
	if bundle["variant"] != "mineiro" {
		t.Fatalf("bundle.variant = %v, want mineiro", bundle["variant"])
	}
	snap := parseSnapshot(t, res)
	if snap["Variant"] != "mineiro" {
		t.Fatalf("snapshot Variant = %v, want mineiro", snap["Variant"])
	}
	hand := snap["CurrentHand"].(map[string]interface{})
	if hand["Stake"] != float64(2) {
		t.Fatalf("mineiro opening stake = %v, want 2", hand["Stake"])
	}
	if manilha, _ := hand["Manilha"].(string); manilha != "" {
		t.Fatalf("mineiro Manilha = %q, want empty (fixed manilhas)", manilha)
	}
	vira := hand["Vira"].(map[string]interface{})
	if rank, _ := vira["Rank"].(string); rank != "" {
		t.Fatalf("mineiro Vira rank = %q, want empty (no vira)", rank)
	}
}

func TestStartGameDefaultsToPaulistaAndRejectsInvalidVariant(t *testing.T) {
	srv := newAPIServer()
	sid := createSession(t, srv)

	res := postAction(t, srv, "startGame", sid, map[string]interface{}{
		"name":       "Voce",
		"numPlayers": 2,
	})
	if !res["ok"].(bool) {
		t.Fatalf("startGame default failed: %v", res["error"])
	}
	if res["variant"] != "paulista" {
		t.Fatalf("default variant = %v, want paulista", res["variant"])
	}
	hand := parseSnapshot(t, res)["CurrentHand"].(map[string]interface{})
	if hand["Stake"] != float64(1) {
		t.Fatalf("paulista opening stake = %v, want 1", hand["Stake"])
	}

	for _, action := range []string{"startGame", "startOnlineHost"} {
		code, bad := postActionHTTP(t, srv, action, sid, map[string]interface{}{
			"name":       "Voce",
			"numPlayers": 2,
			"variant":    "carioca",
		})
		if bad["ok"].(bool) || bad["error_code"] != "invalid_variant" {
			t.Fatalf("%s invalid variant: code=%d res=%v, want invalid_variant error", action, code, bad)
		}
		code, bad = postActionHTTP(t, srv, action, sid, map[string]interface{}{
			"name":       "Voce",
			"numPlayers": 2,
			"variant":    42,
		})
		if code != http.StatusBadRequest || bad["error_code"] != "invalid_variant" {
			t.Fatalf("%s non-string variant: code=%d res=%v, want 400 invalid_variant", action, code, bad)
		}
	}
}

func TestOnlineMineiroLobbyVariantAndGuestDraggedToTable(t *testing.T) {
	srv := newAPIServer()
	hostSID := createSession(t, srv)
	clientSID := createSession(t, srv)

	hostRes := postAction(t, srv, "startOnlineHost", hostSID, map[string]interface{}{
		"name":       "Host",
		"numPlayers": 2,
		"variant":    "mineiro",
	})
	if !hostRes["ok"].(bool) {
		t.Fatalf("startOnlineHost mineiro failed: %v", hostRes["error"])
	}
	session := hostRes["session"].(map[string]interface{})
	if session["variant"] != "mineiro" {
		t.Fatalf("host session.variant = %v, want mineiro", session["variant"])
	}
	hostLobby := parseBundle(t, hostRes)["lobby"].(map[string]interface{})
	if hostLobby["variant"] != "mineiro" {
		t.Fatalf("host lobby.variant = %v, want mineiro", hostLobby["variant"])
	}
	key := session["inviteKey"].(string)

	joinRes := postAction(t, srv, "joinOnline", clientSID, map[string]interface{}{
		"name": "Guest",
		"key":  key,
		"role": "auto",
	})
	if !joinRes["ok"].(bool) {
		t.Fatalf("joinOnline failed: %v", joinRes["error"])
	}
	// The guest sees the table variant in the lobby, before any start.
	guestLobby := parseBundle(t, joinRes)["lobby"].(map[string]interface{})
	if guestLobby["variant"] != "mineiro" {
		t.Fatalf("guest lobby.variant = %v, want mineiro", guestLobby["variant"])
	}
	if joinRes["session"].(map[string]interface{})["variant"] != "mineiro" {
		t.Fatalf("guest session.variant = %v, want mineiro", joinRes["session"])
	}

	waitForHTTPCondition(t, 2*time.Second, func() bool {
		res := postAction(t, srv, "pollEvents", hostSID, nil)
		slots, ok := res["session"].(map[string]interface{})["slots"].([]interface{})
		return ok && len(slots) == 2 && slots[1] == "Guest"
	}, "host lobby should show joined guest")

	startRes := postAction(t, srv, "startOnlineMatch", hostSID, nil)
	if !startRes["ok"].(bool) {
		t.Fatalf("startOnlineMatch failed: %v", startRes["error"])
	}

	// No further guest action: polling alone must drag the guest to the
	// table (client_match + lobby.started + match present + match_started).
	sawMatchStarted := false
	waitForHTTPCondition(t, 2*time.Second, func() bool {
		res := postAction(t, srv, "pollEvents", clientSID, nil)
		if containsKind(eventKinds(t, res), appcore.EventMatchStarted) {
			sawMatchStarted = true
		}
		if res["mode"] != appcore.ModeClientMatch {
			return false
		}
		bundle := parseBundle(t, res)
		lobby := bundle["lobby"].(map[string]interface{})
		match, ok := bundle["match"].(map[string]interface{})
		return lobby["started"] == true && ok && match["Variant"] == "mineiro"
	}, "guest should be dragged to the mineiro table by polling alone")
	if !sawMatchStarted {
		t.Fatalf("guest never received %q event", appcore.EventMatchStarted)
	}
}

// CPU seat names (the chat authors) follow the session locale.
func TestOfflinePlayersLocalizedNames(t *testing.T) {
	namesEN, _ := offlinePlayers("", 4, "en-US")
	wantEN := []string{"You", "CPU-opp-1", "CPU-partner", "CPU-opp-2"}
	for i, want := range wantEN {
		if namesEN[i] != want {
			t.Errorf("en-US seat %d = %q, want %q", i, namesEN[i], want)
		}
	}
	namesPT, _ := offlinePlayers("", 4, "pt-BR")
	wantPT := []string{"Voce", "CPU-adv-1", "CPU-amiga", "CPU-adv-2"}
	for i, want := range wantPT {
		if namesPT[i] != want {
			t.Errorf("pt-BR seat %d = %q, want %q", i, namesPT[i], want)
		}
	}
}

func TestStaticHandlerCacheHeadersAndWasmContentType(t *testing.T) {
	root := t.TempDir()
	assetsDir := filepath.Join(root, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}
	files := map[string][]byte{
		"index.html":                   []byte("<!doctype html>"),
		"assets/app.deadbeef.js":       []byte("console.log('app')"),
		"assets/app.cafebabe.css":      []byte("body{}"),
		"assets/wasm_exec.1234abcd.js": []byte("// wasm exec"),
		"assets/truco.a1b2c3d4.wasm":   []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00},
		"assets/unhashed.js":           []byte("// unhashed"),
		"assets/unhashed.wasm":         []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00},
	}
	for rel, content := range files {
		if err := os.WriteFile(filepath.Join(root, rel), content, 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	handler := newStaticHandler(root)
	cases := []struct {
		path            string
		wantCache       string
		wantContentType string
	}{
		{"/", "no-cache", ""},
		{"/assets/app.deadbeef.js", "public, max-age=31536000, immutable", ""},
		{"/assets/app.cafebabe.css", "public, max-age=31536000, immutable", ""},
		{"/assets/wasm_exec.1234abcd.js", "public, max-age=31536000, immutable", ""},
		{"/assets/truco.a1b2c3d4.wasm", "public, max-age=31536000, immutable", "application/wasm"},
		{"/assets/unhashed.js", "no-cache", ""},
		{"/assets/unhashed.wasm", "no-cache", "application/wasm"},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", tc.path, w.Code)
		}
		if got := w.Header().Get("Cache-Control"); got != tc.wantCache {
			t.Errorf("GET %s Cache-Control = %q, want %q", tc.path, got, tc.wantCache)
		}
		if tc.wantContentType != "" {
			if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, tc.wantContentType) {
				t.Errorf("GET %s Content-Type = %q, want prefix %q", tc.path, got, tc.wantContentType)
			}
		}
	}
}

func TestPingEndpointGetHeadAndNoGzip(t *testing.T) {
	srv := newAPIServer()
	mux := http.NewServeMux()
	mux.Handle("/api/", srv)
	handler := withGzip(mux)

	// GET /api/ping returns 200 JSON, no-store, and skips gzip so RTT measurements are clean.
	req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/ping status = %d, want 200", w.Code)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("GET /api/ping Cache-Control = %q, want no-store", got)
	}
	if got := w.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("GET /api/ping Content-Encoding = %q, want empty (uncompressed)", got)
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode /api/ping response: %v", err)
	}
	if payload["ok"] != true {
		t.Fatalf("GET /api/ping ok = %v, want true", payload["ok"])
	}

	// HEAD /api/ping returns 204 with no-store.
	headReq := httptest.NewRequest(http.MethodHead, "/api/ping", nil)
	headW := httptest.NewRecorder()
	handler.ServeHTTP(headW, headReq)
	if headW.Code != http.StatusNoContent {
		t.Fatalf("HEAD /api/ping status = %d, want 204", headW.Code)
	}
	if got := headW.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("HEAD /api/ping Cache-Control = %q, want no-store", got)
	}

	// Trailing-slash /api/ping/ also skips gzip and returns 200 no-store.
	slashReq := httptest.NewRequest(http.MethodGet, "/api/ping/", nil)
	slashReq.Header.Set("Accept-Encoding", "gzip")
	slashW := httptest.NewRecorder()
	handler.ServeHTTP(slashW, slashReq)
	if slashW.Code != http.StatusOK {
		t.Fatalf("GET /api/ping/ status = %d, want 200", slashW.Code)
	}
	if got := slashW.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("GET /api/ping/ Content-Encoding = %q, want empty", got)
	}
}

func TestSlimResponseOmitsDuplicatedSnapshot(t *testing.T) {
	srv := newAPIServer()
	sid := createAndStart(t, srv)

	// Legacy caller without X-Slim-Response still receives snapshot string.
	full := postAction(t, srv, "snapshot", sid, nil)
	if _, ok := full["snapshot"].(string); !ok {
		t.Fatalf("expected legacy snapshot string when X-Slim-Response is absent")
	}

	// Slim caller omits duplicated snapshot string while keeping bundle.match and rev.
	req := httptest.NewRequest(http.MethodPost, "/api/snapshot", nil)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Session-ID", sid)
	req.Header.Set("X-Slim-Response", "1")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("slim snapshot status = %d, want 200", w.Code)
	}
	var slim map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &slim); err != nil {
		t.Fatalf("decode slim snapshot: %v", err)
	}
	if _, exists := slim["snapshot"]; exists {
		t.Fatalf("expected X-Slim-Response: 1 to omit duplicated snapshot field")
	}
	if rev, _ := slim["rev"].(string); rev == "" {
		t.Fatalf("expected non-empty rev in slim snapshot")
	}
	bundle := parseBundle(t, slim)
	if bundle["match"] == nil {
		t.Fatalf("expected bundle.match to remain present in slim snapshot")
	}
}

func TestConditionalStateRevUnchangedAndInvalidation(t *testing.T) {
	srv := newAPIServer()
	sid := createSession(t, srv)

	// Initial pollEvents returns full state + rev and drains startup events.
	first := postAction(t, srv, "pollEvents", sid, nil)
	rev, _ := first["rev"].(string)
	if rev == "" {
		t.Fatalf("expected non-empty rev from pollEvents")
	}

	// Second pollEvents with matching X-Last-State-Rev and no pending events short-circuits.
	req := httptest.NewRequest(http.MethodPost, "/api/pollEvents", nil)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Session-ID", sid)
	req.Header.Set("X-Slim-Response", "1")
	req.Header.Set("X-Last-State-Rev", rev)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("conditional pollEvents status = %d, want 200", w.Code)
	}
	var unchanged map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &unchanged); err != nil {
		t.Fatalf("decode unchanged pollEvents: %v", err)
	}
	if unchanged["ok"] != true || unchanged["unchanged"] != true {
		t.Fatalf("expected ok=true, unchanged=true, got %v", unchanged)
	}
	if unchanged["rev"] != rev {
		t.Fatalf("unchanged rev = %v, want %q", unchanged["rev"], rev)
	}
	if _, hasBundle := unchanged["bundle"]; hasBundle {
		t.Fatalf("expected unchanged response to omit bundle payload")
	}

	// Mutate session state (startGame) and verify stale X-Last-State-Rev returns full updated state.
	_ = postAction(t, srv, "startGame", sid, map[string]interface{}{"numPlayers": 2, "name": "Tester"})
	reqAfter := httptest.NewRequest(http.MethodPost, "/api/pollEvents", nil)
	reqAfter.Header.Set("Content-Type", "application/json")
	reqAfter.Header.Set("X-Session-ID", sid)
	reqAfter.Header.Set("X-Slim-Response", "1")
	reqAfter.Header.Set("X-Last-State-Rev", rev)
	wAfter := httptest.NewRecorder()
	srv.ServeHTTP(wAfter, reqAfter)
	var after map[string]interface{}
	if err := json.Unmarshal(wAfter.Body.Bytes(), &after); err != nil {
		t.Fatalf("decode mutated pollEvents: %v", err)
	}
	if after["unchanged"] == true {
		t.Fatalf("expected full response after state change, got unchanged=true")
	}
	newRev, _ := after["rev"].(string)
	if newRev == "" || newRev == rev {
		t.Fatalf("expected new rev different from %q, got %q", rev, newRev)
	}
	if after["bundle"] == nil {
		t.Fatalf("expected bundle in response after state mutation")
	}

	// Immediately after pollEvents drains startGame events, the very next poll
	// with newRev must short-circuit (event_backlog must not invalidate rev).
	reqIdle := httptest.NewRequest(http.MethodPost, "/api/pollEvents", nil)
	reqIdle.Header.Set("Content-Type", "application/json")
	reqIdle.Header.Set("X-Session-ID", sid)
	reqIdle.Header.Set("X-Slim-Response", "1")
	reqIdle.Header.Set("X-Last-State-Rev", newRev)
	wIdle := httptest.NewRecorder()
	srv.ServeHTTP(wIdle, reqIdle)
	var idle map[string]interface{}
	if err := json.Unmarshal(wIdle.Body.Bytes(), &idle); err != nil {
		t.Fatalf("decode idle pollEvents after drain: %v", err)
	}
	if idle["ok"] != true || idle["unchanged"] != true {
		t.Fatalf("expected immediate unchanged=true after event drain, got %v", idle)
	}
}
