package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func doPost(t *testing.T, h http.Handler, action, sid string, payload map[string]any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if payload == nil {
		payload = map[string]any{}
	}
	if err := json.NewEncoder(&buf).Encode(payload); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/"+action, &buf)
	req.Header.Set("Content-Type", "application/json")
	if sid != "" {
		req.Header.Set("X-Session-ID", sid)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("action %s invalid json (%d): %s", action, w.Code, w.Body.String())
	}
	return w.Code, out
}

func TestResumeTokenRoundtripAndValidation(t *testing.T) {
	srv := newAPIServer()
	defer srv.store.closeAll()
	h := withGzip(srv)

	code, created := doPost(t, h, "createSession", "", nil)
	if code != 200 || created["ok"] != true {
		t.Fatalf("createSession failed: %d %+v", code, created)
	}
	sid := created["sessionId"].(string)
	tok := created["resumeToken"].(string)
	if tok == "" {
		t.Fatal("expected resumeToken from createSession")
	}

	// Start a game and verify resumeSession restores it.
	code, _ = doPost(t, h, "startGame", sid, map[string]any{"name": "Joao", "numPlayers": 2, "variant": "mineiro", "cpuProfile": "mestre"})
	if code != 200 {
		t.Fatalf("startGame failed: %d", code)
	}

	code, resumed := doPost(t, h, "resumeSession", "", map[string]any{"resumeToken": tok})
	if code != 200 || resumed["sessionId"] != sid {
		t.Fatalf("resumeSession failed: %d %+v", code, resumed)
	}
	if resumed["variant"] != "mineiro" {
		t.Fatalf("resumed variant = %v, want mineiro", resumed["variant"])
	}

	// Tampered token must fail with 404.
	code, bad := doPost(t, h, "resumeSession", "", map[string]any{"resumeToken": tok + "x"})
	if code != 404 || bad["error_code"] != "resume_expired" {
		t.Fatalf("expected 404 resume_expired for tampered token, got %d %+v", code, bad)
	}

	// Expired token must fail verification.
	if _, ok := srv.verifyResumeToken(tok, time.Now().Add(resumeTokenTTL+time.Second)); ok {
		t.Fatal("expected token to be expired after TTL")
	}
}

func TestSSEStreamUncompressedAndPushesState(t *testing.T) {
	srv := newAPIServer()
	defer srv.store.closeAll()
	ts := httptest.NewServer(withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv.ServeHTTP(w, r)
	})))
	defer ts.Close()

	_, created := doPost(t, srv, "createSession", "", nil)
	sid := created["sessionId"].(string)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/stream?session_id="+sid+"&slim=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("SSE connect failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("SSE status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("SSE content-type = %q", ct)
	}
	if ce := resp.Header.Get("Content-Encoding"); ce != "" {
		t.Fatalf("SSE must not be gzip-encoded, got Content-Encoding=%q", ce)
	}

	reader := bufio.NewReader(resp.Body)
	gotEvent := false
	for i := 0; i < 6; i++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		if strings.HasPrefix(line, "event: state") {
			gotEvent = true
			break
		}
	}
	if !gotEvent {
		t.Fatal("expected initial 'event: state' frame on SSE stream")
	}
}

func TestSpectatorMasksHandsAndBlocksMutations(t *testing.T) {
	srv := newAPIServer()
	defer srv.store.closeAll()

	_, hostRes := doPost(t, srv, "createSession", "", nil)
	hostID := hostRes["sessionId"].(string)
	_, specRes := doPost(t, srv, "createSession", "", nil)
	specID := specRes["sessionId"].(string)

	code, started := doPost(t, srv, "startOnlineHost", hostID, map[string]any{"name": "Host", "numPlayers": 4, "variant": "paulista"})
	if code != 200 {
		t.Fatalf("startOnlineHost failed: %d %+v", code, started)
	}
	sess := started["session"].(map[string]any)
	specCode, _ := sess["spectatorCode"].(string)
	if specCode == "" {
		t.Fatalf("expected spectatorCode in session, got %+v", sess)
	}

	// Fill remaining 3 seats with permanent CPUs and start.
	code, matched := doPost(t, srv, "startOnlineMatch", hostID, map[string]any{"fillWithCPU": true, "cpuProfile": "prudente"})
	if code != 200 {
		t.Fatalf("startOnlineMatch(fillWithCPU) failed: %d %+v", code, matched)
	}

	// Spectator attaches.
	code, view := doPost(t, srv, "spectate", specID, map[string]any{"code": specCode})
	if code != 200 || view["mode"] != "spectator" {
		t.Fatalf("spectate failed: %d %+v", code, view)
	}
	bundle := view["bundle"].(map[string]any)
	if lobby, ok := bundle["lobby"].(map[string]any); ok {
		if ik, _ := lobby["invite_key"].(string); ik != "" {
			t.Fatalf("spectator leaked invite_key: %q", ik)
		}
	}
	match := bundle["match"].(map[string]any)
	players := match["Players"].([]any)
	for _, rawP := range players {
		p := rawP.(map[string]any)
		hand, _ := p["Hand"].([]any)
		for _, rawC := range hand {
			c := rawC.(map[string]any)
			if r, _ := c["Rank"].(string); r != "" {
				t.Fatalf("spectator leaked card rank for player %v: %+v", p["Name"], c)
			}
			if s, _ := c["Suit"].(string); s != "" {
				t.Fatalf("spectator leaked card suit for player %v: %+v", p["Name"], c)
			}
		}
	}

	// Mutations by spectator must fail with 403.
	code, denied := doPost(t, srv, "play", specID, map[string]any{"cardIndex": 0})
	if code != 403 || denied["error_code"] != "spectator_read_only" {
		t.Fatalf("expected 403 spectator_read_only, got %d %+v", code, denied)
	}
}

func TestTurnTimerAutoPlaysOnTimeout(t *testing.T) {
	srv := newAPIServer()
	defer srv.store.closeAll()
	srv.tables.turnTimeout = 200 * time.Millisecond

	_, p1 := doPost(t, srv, "createSession", "", nil)
	_, p2 := doPost(t, srv, "createSession", "", nil)
	s1 := p1["sessionId"].(string)
	s2 := p2["sessionId"].(string)

	_, j1 := doPost(t, srv, "joinPublicQueue", s1, map[string]any{"name": "P1", "numPlayers": 2, "variant": "paulista"})
	if j1["ok"] != true {
		t.Fatalf("j1 failed: %+v", j1)
	}
	_, j2 := doPost(t, srv, "joinPublicQueue", s2, map[string]any{"name": "P2", "numPlayers": 2, "variant": "paulista"})
	if j2["ok"] != true {
		t.Fatalf("j2 failed: %+v", j2)
	}

	// First tick initializes the turn key/start timestamp.
	srv.stepTurnTimers()
	tt := srv.tables.snapshotForSession(s1)
	if tt == nil || tt["active"] != true {
		t.Fatalf("expected active turn timer, got %+v", tt)
	}

	// Advance past turnTimeout and tick again — should trigger an auto action without panic.
	time.Sleep(250 * time.Millisecond)
	srv.stepTurnTimers()
}

func TestCPUProfileValidationInHTTPAPI(t *testing.T) {
	srv := newAPIServer()
	defer srv.store.closeAll()

	_, c := doPost(t, srv, "createSession", "", nil)
	sid := c["sessionId"].(string)

	code, bad := doPost(t, srv, "startGame", sid, map[string]any{"name": "A", "numPlayers": 2, "cpuProfile": "nope"})
	if code != 400 || bad["error_code"] != "invalid_cpu_profile" {
		t.Fatalf("expected 400 invalid_cpu_profile, got %d %+v", code, bad)
	}
}

func TestTurnTimer2x2MapsSeatToCorrectSession(t *testing.T) {
	srv := newAPIServer()
	defer srv.store.closeAll()
	srv.tables.turnTimeout = 150 * time.Millisecond

	var sids [4]string
	for i := 0; i < 4; i++ {
		_, c := doPost(t, srv, "createSession", "", nil)
		sids[i] = c["sessionId"].(string)
		_, j := doPost(t, srv, "joinPublicQueue", sids[i], map[string]any{
			"name":       "P" + string(rune('1'+i)),
			"numPlayers": 4,
			"variant":    "paulista",
		})
		if j["ok"] != true {
			t.Fatalf("join %d failed: %+v", i, j)
		}
	}

	// Verify members slice is indexed strictly by seat (seats 1 & 2 must NOT be swapped).
	srv.tables.mu.Lock()
	tid := srv.tables.bySession[sids[0]]
	entry := srv.tables.tables[tid]
	members := append([]string(nil), entry.members...)
	srv.tables.mu.Unlock()
	if len(members) != 4 {
		t.Fatalf("expected 4 members, got %d", len(members))
	}
	for seat, sid := range members {
		bs := srv.store.get(sid)
		if bs == nil {
			t.Fatalf("missing session for seat %d", seat)
		}
		b, ok := bs.rt.ReadOnlySnapshot()
		if !ok || b.Lobby == nil {
			t.Fatalf("missing lobby for seat %d", seat)
		}
		if b.Lobby.AssignedSeat != seat {
			t.Fatalf("seat mapping mismatch: members[%d] holds session with AssignedSeat=%d", seat, b.Lobby.AssignedSeat)
		}
	}

	// Trigger timeout and assert the card was actually played on the table!
	srv.stepTurnTimers()
	before, _ := srv.store.get(members[0]).rt.ReadOnlySnapshot()
	if before.Match == nil {
		t.Fatal("expected active match")
	}
	beforeCards := len(before.Match.CurrentHand.RoundCards)
	time.Sleep(220 * time.Millisecond)
	srv.stepTurnTimers()
	// Give host action loop a moment to process.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		after, _ := srv.store.get(members[0]).rt.ReadOnlySnapshot()
		if after.Match != nil && (len(after.Match.CurrentHand.RoundCards) > beforeCards || after.Match.CurrentHand.Round > before.Match.CurrentHand.Round) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("expected 2x2 turn timer auto-play to advance the table state")
}
