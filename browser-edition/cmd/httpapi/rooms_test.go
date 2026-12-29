package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"truco-tui/internal/netp2p"
)

func assertNoRawInProcKeyLeak(t *testing.T, label string, payload map[string]interface{}) {
	t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("%s marshal failed: %v", label, err)
	}
	raw := string(b)
	if strings.Contains(raw, "inproc-") {
		t.Fatalf("%s leaked raw inproc address: %s", label, raw)
	}
	// Base64-encoded JSON invite keys always start with "eyJ".
	if strings.Contains(raw, `"invite_key":"eyJ`) || strings.Contains(raw, `"inviteKey":"eyJ`) {
		t.Fatalf("%s leaked raw base64 invite key: %s", label, raw)
	}
}

func TestRoomCodeLifecycleAndSecurity(t *testing.T) {
	srv := newAPIServer()
	hostSID := createSession(t, srv)
	guestSID := createSession(t, srv)

	// Host tries to pass legacy relay_url / transport_mode — server must ignore them and use inproc.
	st, hostRes := postActionHTTP(t, srv, "startOnlineHost", hostSID, map[string]interface{}{
		"name":           "HostZeroRelay",
		"numPlayers":     2,
		"variant":        "paulista",
		"relay_url":      "://evil-invalid-relay.example",
		"transport_mode": "relay_quic_v2",
	})
	if st != http.StatusOK || hostRes["ok"] != true {
		t.Fatalf("startOnlineHost failed: st=%d res=%+v", st, hostRes)
	}
	assertNoRawInProcKeyLeak(t, "startOnlineHost", hostRes)
	sess := hostRes["session"].(map[string]interface{})
	code, _ := sess["roomCode"].(string)
	inviteKey, _ := sess["inviteKey"].(string)
	if len(code) != roomCodeLength || normalizeRoomCode(code) == "" {
		t.Fatalf("invalid roomCode: %q", code)
	}
	if inviteKey != code {
		t.Fatalf("inviteKey=%q want roomCode=%q", inviteKey, code)
	}
	bundle := parseBundle(t, hostRes)
	lobby := bundle["lobby"].(map[string]interface{})
	if lobby["invite_key"] != code {
		t.Fatalf("bundle.lobby.invite_key=%q want %q", lobby["invite_key"], code)
	}
	netInfo := requireSessionNetwork(t, hostRes)
	if netInfo["transport"] != netp2p.TransportInProc {
		t.Fatalf("transport=%v want %s", netInfo["transport"], netp2p.TransportInProc)
	}

	// Reject empty code.
	stEmpty, resEmpty := postActionHTTP(t, srv, "joinOnline", guestSID, map[string]interface{}{"name": "G"})
	if stEmpty != http.StatusBadRequest || resEmpty["error_code"] != "missing_room_code" {
		t.Fatalf("empty code: st=%d code=%v", stEmpty, resEmpty["error_code"])
	}

	// Reject arbitrary base64 invite key (SSRF/external dial protection).
	fakeKey, err := netp2p.EncodeInviteKey(netp2p.InviteKey{
		Addr:             "127.0.0.1:9999",
		Token:            "tok",
		Fingerprint:      "abcd",
		Transport:        netp2p.TransportTCPTLS,
		TransportVersion: 2,
	})
	if err != nil {
		t.Fatalf("encode fakeKey: %v", err)
	}
	stFake, resFake := postActionHTTP(t, srv, "joinOnline", guestSID, map[string]interface{}{
		"name": "Attacker",
		"key":  fakeKey,
	})
	if stFake != http.StatusBadRequest || resFake["error_code"] != "invalid_room_code" {
		t.Fatalf("base64 key: st=%d code=%v", stFake, resFake["error_code"])
	}

	// Unknown valid-format 6-char code -> 404 room_not_found.
	stMiss, resMiss := postActionHTTP(t, srv, "joinOnline", guestSID, map[string]interface{}{
		"name": "Guest",
		"code": "AAAAAA",
	})
	if stMiss != http.StatusNotFound || resMiss["error_code"] != "room_not_found" {
		t.Fatalf("missing room: st=%d code=%v", stMiss, resMiss["error_code"])
	}

	// Case- and hyphen-insensitive join via "code".
	formatted := strings.ToLower(code[:3] + "-" + code[3:])
	stJoin, joinRes := postActionHTTP(t, srv, "joinOnline", guestSID, map[string]interface{}{
		"name": "Guest",
		"code": formatted,
		"role": "auto",
	})
	if stJoin != http.StatusOK || joinRes["ok"] != true {
		t.Fatalf("joinOnline via formatted code failed: st=%d res=%+v", stJoin, joinRes)
	}
	assertNoRawInProcKeyLeak(t, "joinOnline", joinRes)
	guestSess := joinRes["session"].(map[string]interface{})
	if guestSess["inviteKey"] != "" {
		t.Fatalf("guest leaked inviteKey=%q", guestSess["inviteKey"])
	}
	guestBundle := parseBundle(t, joinRes)
	guestLobby := guestBundle["lobby"].(map[string]interface{})
	if v, _ := guestLobby["invite_key"].(string); v != "" {
		t.Fatalf("guest leaked lobby.invite_key=%q", v)
	}

	// Error responses on host session (runtimeErrResult) MUST also redact raw keys.
	stBadPlay, badPlayRes := postActionHTTP(t, srv, "play", hostSID, map[string]interface{}{"cardIndex": 99})
	if stBadPlay == http.StatusOK {
		t.Fatalf("expected invalid play to fail, got 200")
	}
	assertNoRawInProcKeyLeak(t, "host bad play (runtimeErrResult)", badPlayRes)
	if badPlayRes["session"].(map[string]interface{})["inviteKey"] != code {
		t.Fatalf("expected error response session.inviteKey=%q, got %v", code, badPlayRes["session"].(map[string]interface{})["inviteKey"])
	}

	// Start match and confirm drained events (lobby_updated) contain zero raw keys.
	stStart, startRes := postActionHTTP(t, srv, "startOnlineMatch", hostSID, map[string]interface{}{"fillWithCPU": false})
	if stStart != http.StatusOK || startRes["ok"] != true {
		t.Fatalf("startOnlineMatch failed: st=%d res=%+v", stStart, startRes)
	}
	assertNoRawInProcKeyLeak(t, "startOnlineMatch", startRes)

	// Closing the host invalidates the room code immediately.
	stClose, _ := postActionHTTP(t, srv, "closeSession", hostSID, map[string]interface{}{})
	if stClose != http.StatusOK {
		t.Fatalf("closeSession st=%d", stClose)
	}
	guest2 := createSession(t, srv)
	stAfter, resAfter := postActionHTTP(t, srv, "joinOnline", guest2, map[string]interface{}{
		"name": "Late",
		"code": code,
	})
	if stAfter != http.StatusNotFound || resAfter["error_code"] != "room_not_found" {
		t.Fatalf("after host close: st=%d code=%v", stAfter, resAfter["error_code"])
	}
}

func TestRoomJoinRateLimitAndReplacementCode(t *testing.T) {
	rr := newRoomRegistry()
	now := time.Now()
	rr.now = func() time.Time { return now }

	primary := rr.registerHostRoom("host-1", "raw-primary")
	rep := rr.registerReplacementCode("host-1", "raw-replacement-1")
	if rep == primary || normalizeRoomCode(rep) == "" {
		t.Fatalf("invalid replacement code: primary=%q rep=%q", primary, rep)
	}
	// Idempotent for same raw replacement key.
	if rep2 := rr.registerReplacementCode("host-1", "raw-replacement-1"); rep2 != rep {
		t.Fatalf("expected same replacement code %q, got %q", rep, rep2)
	}
	if _, raw, ok := rr.resolve(rep); !ok || raw != "raw-replacement-1" {
		t.Fatalf("resolve replacement failed: ok=%v raw=%q", ok, raw)
	}
	rr.removeHost("host-1")
	if _, _, ok := rr.resolve(primary); ok {
		t.Fatal("primary code survived removeHost")
	}
	if _, _, ok := rr.resolve(rep); ok {
		t.Fatal("replacement code survived removeHost")
	}

	for i := 0; i < roomJoinLimitPerSession; i++ {
		if !rr.allowJoin("sess-rl", "203.0.113.10") {
			t.Fatalf("unexpected rate limit at attempt %d", i+1)
		}
	}
	if rr.allowJoin("sess-rl", "203.0.113.10") {
		t.Fatal("expected rate limit to trigger after quota")
	}
	now = now.Add(roomJoinRateWindow + time.Second)
	if !rr.allowJoin("sess-rl", "203.0.113.10") {
		t.Fatal("expected rate limit window to reset")
	}
}
