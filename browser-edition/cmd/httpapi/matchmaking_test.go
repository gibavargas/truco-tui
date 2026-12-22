package main

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"truco-tui/internal/appcore"
	"truco-tui/internal/netp2p"
)

func queueOf(t *testing.T, res map[string]interface{}) map[string]interface{} {
	t.Helper()
	queue, ok := res["queue"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected queue object in result, got %v", res)
	}
	return queue
}

func joinQueue(t *testing.T, srv *apiServer, sid, name, variant string, numPlayers int) map[string]interface{} {
	t.Helper()
	res := postAction(t, srv, "joinPublicQueue", sid, map[string]interface{}{
		"name":       name,
		"variant":    variant,
		"numPlayers": numPlayers,
	})
	if res["ok"] != true {
		t.Fatalf("joinPublicQueue failed: %v", res)
	}
	return res
}

func queueStatus(t *testing.T, srv *apiServer, sid string) map[string]interface{} {
	t.Helper()
	res := postAction(t, srv, "publicQueueStatus", sid, nil)
	if res["ok"] != true {
		t.Fatalf("publicQueueStatus failed: %v", res)
	}
	return res
}

func waitForMode(t *testing.T, srv *apiServer, sid, mode string) map[string]interface{} {
	t.Helper()
	var last map[string]interface{}
	waitForHTTPCondition(t, 3*time.Second, func() bool {
		last = postAction(t, srv, "pollEvents", sid, nil)
		return last["mode"] == mode && parseBundle(t, last)["match"] != nil
	}, "session should reach mode "+mode+" with a match")
	return last
}

func TestPublicQueuePairsOneVsOneAndDragsBothToTable(t *testing.T) {
	srv := newAPIServer()
	alice := createSession(t, srv)
	bob := createSession(t, srv)

	resA := joinQueue(t, srv, alice, "Alice", "paulista", 2)
	queueA := queueOf(t, resA)
	if queueA["status"] != queueStatusWaiting || queueA["position"] != float64(1) || queueA["waitingCount"] != float64(1) {
		t.Fatalf("first joiner should wait alone at position 1, got %v", queueA)
	}
	if queueA["variant"] != "paulista" || queueA["numPlayers"] != float64(2) || queueA["timedOut"] == true {
		t.Fatalf("waiting snapshot mismatch: %v", queueA)
	}

	// Second joiner completes the table synchronously: matched as guest.
	resB := joinQueue(t, srv, bob, "Bob", "paulista", 2)
	queueB := queueOf(t, resB)
	if queueB["status"] != queueStatusMatched || queueB["role"] != "guest" || queueB["seat"] != float64(1) {
		t.Fatalf("second joiner should be matched as guest seat 1, got %v", queueB)
	}

	// First in line is the host and learns it from the status poll alone.
	queueA = queueOf(t, queueStatus(t, srv, alice))
	if queueA["status"] != queueStatusMatched || queueA["role"] != "host" || queueA["seat"] != float64(0) {
		t.Fatalf("first joiner should be matched as host seat 0, got %v", queueA)
	}

	// Nobody clicks start: polling drags both to the started table.
	hostRes := waitForMode(t, srv, alice, appcore.ModeHostMatch)
	guestRes := waitForMode(t, srv, bob, appcore.ModeClientMatch)
	for _, res := range []map[string]interface{}{hostRes, guestRes} {
		bundle := parseBundle(t, res)
		match := bundle["match"].(map[string]interface{})
		if match["Variant"] != "paulista" || match["NumPlayers"] != float64(2) {
			t.Fatalf("match mismatch: variant=%v players=%v", match["Variant"], match["NumPlayers"])
		}
		lobby := bundle["lobby"].(map[string]interface{})
		if lobby["started"] != true {
			t.Fatalf("lobby should be started, got %v", lobby)
		}
		slots := lobby["slots"].([]interface{})
		if slots[0] != "Alice" || slots[1] != "Bob" {
			t.Fatalf("slots = %v, want [Alice Bob]", slots)
		}
	}
}

func TestPublicQueueDoesNotPairAcrossVariants(t *testing.T) {
	srv := newAPIServer()
	paulista := createSession(t, srv)
	mineiroA := createSession(t, srv)
	mineiroB := createSession(t, srv)

	joinQueue(t, srv, paulista, "Paulista", "paulista", 2)
	res := joinQueue(t, srv, mineiroA, "MineiroA", "mineiro", 2)
	if queueOf(t, res)["status"] != queueStatusWaiting {
		t.Fatalf("mineiro player must not pair with paulista queue: %v", queueOf(t, res))
	}
	res = joinQueue(t, srv, mineiroB, "MineiroB", "mineiro", 2)
	if queueOf(t, res)["status"] != queueStatusMatched {
		t.Fatalf("second mineiro player should pair: %v", queueOf(t, res))
	}
	if got := queueOf(t, queueStatus(t, srv, paulista)); got["status"] != queueStatusWaiting || got["waitingCount"] != float64(1) {
		t.Fatalf("paulista player should still wait alone, got %v", got)
	}
	guestRes := waitForMode(t, srv, mineiroB, appcore.ModeClientMatch)
	match := parseBundle(t, guestRes)["match"].(map[string]interface{})
	if match["Variant"] != "mineiro" {
		t.Fatalf("paired match variant = %v, want mineiro", match["Variant"])
	}
}

func TestPublicQueuePairsTwoVsTwoByArrivalPartnerships(t *testing.T) {
	srv := newAPIServer()
	names := []string{"Um", "Dois", "Tres", "Quatro"}
	sids := make([]string, 4)
	for i, name := range names {
		sids[i] = createSession(t, srv)
		res := joinQueue(t, srv, sids[i], name, "mineiro", 4)
		queue := queueOf(t, res)
		if i < 3 {
			if queue["status"] != queueStatusWaiting || queue["waitingCount"] != float64(i+1) || queue["position"] != float64(i+1) {
				t.Fatalf("joiner %d should wait at position %d, got %v", i, i+1, queue)
			}
		} else if queue["status"] != queueStatusMatched {
			t.Fatalf("fourth joiner should complete the table, got %v", queue)
		}
	}

	// Partnerships by arrival: 1st+2nd (seats 0,2) against 3rd+4th (1,3).
	wantSeats := []float64{0, 2, 1, 3}
	for i, sid := range sids {
		queue := queueOf(t, queueStatus(t, srv, sid))
		if queue["status"] != queueStatusMatched || queue["seat"] != wantSeats[i] {
			t.Fatalf("player %d matched snapshot = %v, want seat %v", i, queue, wantSeats[i])
		}
	}
	hostRes := waitForMode(t, srv, sids[0], appcore.ModeHostMatch)
	match := parseBundle(t, hostRes)["match"].(map[string]interface{})
	if match["Variant"] != "mineiro" || match["NumPlayers"] != float64(4) {
		t.Fatalf("match mismatch: %v", match)
	}
	slots := parseBundle(t, hostRes)["lobby"].(map[string]interface{})["slots"].([]interface{})
	wantSlots := []string{"Um", "Tres", "Dois", "Quatro"}
	for seat, want := range wantSlots {
		if slots[seat] != want {
			t.Fatalf("slots = %v, want %v", slots, wantSlots)
		}
	}
	for _, sid := range sids[1:] {
		waitForMode(t, srv, sid, appcore.ModeClientMatch)
	}
}

func TestPublicQueueCancelRemovesAndNeverPairsGhost(t *testing.T) {
	srv := newAPIServer()
	ghost := createSession(t, srv)
	alice := createSession(t, srv)
	bob := createSession(t, srv)

	joinQueue(t, srv, ghost, "Ghost", "paulista", 2)
	res := postAction(t, srv, "leavePublicQueue", ghost, nil)
	if queueOf(t, res)["status"] != queueStatusNone {
		t.Fatalf("cancel should report none, got %v", queueOf(t, res))
	}
	// Cancel is idempotent.
	res = postAction(t, srv, "leavePublicQueue", ghost, nil)
	if queueOf(t, res)["status"] != queueStatusNone {
		t.Fatalf("second cancel should still report none, got %v", queueOf(t, res))
	}

	res = joinQueue(t, srv, alice, "Alice", "paulista", 2)
	if queueOf(t, res)["status"] != queueStatusWaiting || queueOf(t, res)["waitingCount"] != float64(1) {
		t.Fatalf("alice must wait alone, not pair with the cancelled ghost: %v", queueOf(t, res))
	}
	res = joinQueue(t, srv, bob, "Bob", "paulista", 2)
	if queueOf(t, res)["status"] != queueStatusMatched {
		t.Fatalf("bob should pair with alice: %v", queueOf(t, res))
	}
	if got := queueOf(t, queueStatus(t, srv, ghost)); got["status"] != queueStatusNone {
		t.Fatalf("cancelled player must stay out, got %v", got)
	}
}

func TestPublicQueueReentryDoesNotDuplicateAndMoveSwitchesQueue(t *testing.T) {
	srv := newAPIServer()
	alice := createSession(t, srv)
	bob := createSession(t, srv)

	joinQueue(t, srv, alice, "Alice", "paulista", 2)
	res := joinQueue(t, srv, alice, "Alice", "paulista", 2)
	if queue := queueOf(t, res); queue["status"] != queueStatusWaiting || queue["waitingCount"] != float64(1) || queue["position"] != float64(1) {
		t.Fatalf("re-entry must not duplicate the entry: %v", queue)
	}
	// Switching table size moves the single entry to the 2x2 queue.
	res = joinQueue(t, srv, alice, "Alice", "paulista", 4)
	if queue := queueOf(t, res); queue["status"] != queueStatusWaiting || queue["numPlayers"] != float64(4) || queue["waitingCount"] != float64(1) {
		t.Fatalf("move to 2x2 mismatch: %v", queue)
	}
	res = joinQueue(t, srv, bob, "Bob", "paulista", 2)
	if queue := queueOf(t, res); queue["status"] != queueStatusWaiting || queue["waitingCount"] != float64(1) {
		t.Fatalf("bob must wait alone in 1x1 after alice moved: %v", queue)
	}
}

func TestPublicQueueSoftTimeoutAndExtend(t *testing.T) {
	srv := newAPIServer()
	now := time.Now()
	srv.queue.now = func() time.Time { return now }
	alice := createSession(t, srv)
	joinQueue(t, srv, alice, "Alice", "paulista", 2)

	// Poll with a live heartbeat past the soft timeout: still queued, but
	// the status flags timedOut so the UI can offer fallbacks.
	var queue map[string]interface{}
	for waited := 0; waited <= int(queueSoftTimeout.Seconds()); waited += 10 {
		now = now.Add(10 * time.Second)
		queue = queueOf(t, queueStatus(t, srv, alice))
	}
	if queue["status"] != queueStatusWaiting || queue["timedOut"] != true {
		t.Fatalf("after soft timeout player should still wait with timedOut, got %v", queue)
	}
	if queue["softTimeoutSeconds"] != float64(int(queueSoftTimeout.Seconds())) {
		t.Fatalf("softTimeoutSeconds mismatch: %v", queue)
	}

	// "Continue waiting" resets the soft-timeout clock, same entry.
	res := postAction(t, srv, "joinPublicQueue", alice, map[string]interface{}{
		"name": "Alice", "variant": "paulista", "numPlayers": 2, "extend": true,
	})
	queue = queueOf(t, res)
	if queue["status"] != queueStatusWaiting || queue["timedOut"] == true || queue["waitedSeconds"] != float64(0) || queue["waitingCount"] != float64(1) {
		t.Fatalf("extend should reset the wait clock in place: %v", queue)
	}
}

func TestPublicQueueHeartbeatExpiryDropsClosedTab(t *testing.T) {
	srv := newAPIServer()
	now := time.Now()
	srv.queue.now = func() time.Time { return now }
	closed := createSession(t, srv)
	alice := createSession(t, srv)
	bob := createSession(t, srv)

	joinQueue(t, srv, closed, "ClosedTab", "paulista", 2)
	// Tab closed: no status polls, heartbeat goes stale.
	now = now.Add(queueHeartbeatTTL + time.Second)
	res := joinQueue(t, srv, alice, "Alice", "paulista", 2)
	if queue := queueOf(t, res); queue["status"] != queueStatusWaiting || queue["waitingCount"] != float64(1) {
		t.Fatalf("expired ghost must be swept before pairing: %v", queue)
	}
	if got := queueOf(t, queueStatus(t, srv, closed)); got["status"] != queueStatusNone {
		t.Fatalf("expired player should report none, got %v", got)
	}
	res = joinQueue(t, srv, bob, "Bob", "paulista", 2)
	if queueOf(t, res)["status"] != queueStatusMatched {
		t.Fatalf("bob should pair with alice: %v", queueOf(t, res))
	}
}

func TestPublicQueueCreateFailureRequeuesThenReportsFailed(t *testing.T) {
	srv := newAPIServer()
	srv.queue.createTable = func(members []*queueEntry) ([]int, error) {
		return nil, errors.New("boom")
	}
	alice := createSession(t, srv)
	bob := createSession(t, srv)

	joinQueue(t, srv, alice, "Alice", "paulista", 2)
	res := joinQueue(t, srv, bob, "Bob", "paulista", 2)
	if queue := queueOf(t, res); queue["status"] != queueStatusWaiting || queue["waitingCount"] != float64(2) {
		t.Fatalf("first creation failure should requeue the group: %v", queue)
	}
	// A member's status poll triggers the bounded retry; it fails again
	// and both members get a failed outcome instead of spinning forever.
	if queue := queueOf(t, queueStatus(t, srv, alice)); queue["status"] != queueStatusFailed || queue["error_code"] != "queue_match_failed" {
		t.Fatalf("after retry cap alice should see failed, got %v", queue)
	}
	if queue := queueOf(t, queueStatus(t, srv, bob)); queue["status"] != queueStatusFailed {
		t.Fatalf("bob should also see failed, got %v", queue)
	}
	// Joining again consumes the failed outcome and queues fresh.
	res = joinQueue(t, srv, alice, "Alice", "paulista", 2)
	if queue := queueOf(t, res); queue["status"] != queueStatusWaiting || queue["waitingCount"] != float64(1) {
		t.Fatalf("rejoin after failure should queue fresh: %v", queue)
	}
}

func TestPublicQueueCreateRetryCanSucceed(t *testing.T) {
	srv := newAPIServer()
	attempts := 0
	srv.queue.createTable = func(members []*queueEntry) ([]int, error) {
		attempts++
		if attempts == 1 {
			return nil, errors.New("transient")
		}
		return []int{0, 1}, nil
	}
	alice := createSession(t, srv)
	bob := createSession(t, srv)
	joinQueue(t, srv, alice, "Alice", "mineiro", 2)
	joinQueue(t, srv, bob, "Bob", "mineiro", 2)
	if queue := queueOf(t, queueStatus(t, srv, alice)); queue["status"] != queueStatusMatched || queue["role"] != "host" {
		t.Fatalf("retry should match alice as host, got %v", queue)
	}
	if queue := queueOf(t, queueStatus(t, srv, bob)); queue["status"] != queueStatusMatched || queue["seat"] != float64(1) {
		t.Fatalf("retry should match bob at seat 1, got %v", queue)
	}
}

func TestPublicQueueJoinRateLimitPerSession(t *testing.T) {
	srv := newAPIServer()
	alice := createSession(t, srv)
	for i := 0; i < queueJoinLimitPerSession; i++ {
		joinQueue(t, srv, alice, "Alice", "paulista", 4)
		postAction(t, srv, "leavePublicQueue", alice, nil)
	}
	code, res := postActionHTTP(t, srv, "joinPublicQueue", alice, map[string]interface{}{
		"name": "Alice", "variant": "paulista", "numPlayers": 4,
	})
	if code != 429 || res["error_code"] != "queue_rate_limited" {
		t.Fatalf("join beyond limit = %d %v, want 429 queue_rate_limited", code, res)
	}
	// Idempotent re-join/extend of a waiting entry is not rate limited.
	bob := createSession(t, srv)
	joinQueue(t, srv, bob, "Bob", "paulista", 4)
	for i := 0; i < queueJoinLimitPerSession+2; i++ {
		joinQueue(t, srv, bob, "Bob", "paulista", 4)
	}
}

func TestPublicQueueFullAndInvalidVariantAndBusySession(t *testing.T) {
	srv := newAPIServer()
	alice := createSession(t, srv)

	code, res := postActionHTTP(t, srv, "joinPublicQueue", alice, map[string]interface{}{
		"name": "Alice", "variant": "carioca", "numPlayers": 2,
	})
	if code != 400 || res["error_code"] != "invalid_variant" {
		t.Fatalf("invalid variant = %d %v, want 400 invalid_variant", code, res)
	}

	// Prefill the 1x1 paulista queue to its cap.
	key := queueKey{variant: "paulista", numPlayers: 2}
	srv.queue.mu.Lock()
	for i := 0; i < queueMaxWaitingPerKey; i++ {
		entry := &queueEntry{
			sessionID:  fmt.Sprintf("prefill-%d", i),
			name:       "Prefill",
			key:        key,
			enqueuedAt: time.Now(),
			lastSeen:   time.Now(),
		}
		srv.queue.appendEntryLocked(entry)
	}
	srv.queue.mu.Unlock()
	code, res = postActionHTTP(t, srv, "joinPublicQueue", alice, map[string]interface{}{
		"name": "Alice", "variant": "paulista", "numPlayers": 2,
	})
	if code != 503 || res["error_code"] != "queue_full" {
		t.Fatalf("full queue = %d %v, want 503 queue_full", code, res)
	}

	// A session already in a match cannot queue (pairing would tear it down).
	busy := createAndStart(t, srv)
	code, res = postActionHTTP(t, srv, "joinPublicQueue", busy, map[string]interface{}{
		"name": "Busy", "variant": "mineiro", "numPlayers": 2,
	})
	if code != 409 || res["error_code"] != "queue_session_busy" {
		t.Fatalf("busy session = %d %v, want 409 queue_session_busy", code, res)
	}
}

func TestPublicQueueEmptyAndDuplicateNames(t *testing.T) {
	srv := newAPIServer()
	alice := createSession(t, srv)
	bob := createSession(t, srv)
	joinQueue(t, srv, alice, "   ", "paulista", 2)
	res := joinQueue(t, srv, bob, "Jogador", "paulista", 2)
	if queueOf(t, res)["status"] != queueStatusMatched {
		t.Fatalf("empty/duplicate names should still pair: %v", queueOf(t, res))
	}
	hostRes := waitForMode(t, srv, alice, appcore.ModeHostMatch)
	slots := parseBundle(t, hostRes)["lobby"].(map[string]interface{})["slots"].([]interface{})
	if slots[0] != "Jogador" || slots[1] != "Jogador" {
		t.Fatalf("slots = %v, want duplicate fallback names allowed", slots)
	}
	if got := sanitizeQueueName(strings.Repeat("a", 40)); len([]rune(got)) != queueMaxNameRunes {
		t.Fatalf("long name should truncate to %d runes, got %q", queueMaxNameRunes, got)
	}
}

func TestPublicQueueLeaveAfterMatchedAndResetClearsResult(t *testing.T) {
	srv := newAPIServer()
	alice := createSession(t, srv)
	bob := createSession(t, srv)
	joinQueue(t, srv, alice, "Alice", "paulista", 2)
	joinQueue(t, srv, bob, "Bob", "paulista", 2)
	waitForMode(t, srv, alice, appcore.ModeHostMatch)

	// Cancel after the table exists reports matched; it does not eject.
	res := postAction(t, srv, "leavePublicQueue", alice, nil)
	if queueOf(t, res)["status"] != queueStatusMatched {
		t.Fatalf("leave after matched should report matched, got %v", queueOf(t, res))
	}
	// Re-joining while matched is idempotent, not a second entry.
	res = joinQueue(t, srv, alice, "Alice", "mineiro", 2)
	if queue := queueOf(t, res); queue["status"] != queueStatusMatched || queue["variant"] != "paulista" {
		t.Fatalf("re-join while matched should report the existing table: %v", queue)
	}
	// Reset leaves the table and clears the outcome; queueing works again.
	postAction(t, srv, "reset", alice, nil)
	if got := queueOf(t, queueStatus(t, srv, alice)); got["status"] != queueStatusNone {
		t.Fatalf("reset should clear queue outcome, got %v", got)
	}
	res = joinQueue(t, srv, alice, "Alice", "mineiro", 2)
	if queueOf(t, res)["status"] != queueStatusWaiting {
		t.Fatalf("alice should queue again after reset: %v", queueOf(t, res))
	}
}

func TestPublicQueueStartingOtherModesLeavesQueue(t *testing.T) {
	srv := newAPIServer()
	alice := createSession(t, srv)
	bob := createSession(t, srv)
	joinQueue(t, srv, alice, "Alice", "paulista", 2)
	// Fallback path: play the CPU instead. The queue entry must be gone.
	res := postAction(t, srv, "startGame", alice, map[string]interface{}{
		"name": "Alice", "numPlayers": 2, "variant": "paulista",
	})
	if res["ok"] != true {
		t.Fatalf("startGame fallback failed: %v", res)
	}
	res = joinQueue(t, srv, bob, "Bob", "paulista", 2)
	if queue := queueOf(t, res); queue["status"] != queueStatusWaiting || queue["waitingCount"] != float64(1) {
		t.Fatalf("bob must not pair with alice after her CPU fallback: %v", queue)
	}
}

func TestPublicQueueConcurrentJoinsPairAtomically(t *testing.T) {
	srv := newAPIServer()
	const players = 10
	sids := make([]string, players)
	for i := range sids {
		sids[i] = createSession(t, srv)
	}
	var wg sync.WaitGroup
	for i, sid := range sids {
		wg.Add(1)
		go func(i int, sid string) {
			defer wg.Done()
			_, _ = postActionHTTP(t, srv, "joinPublicQueue", sid, map[string]interface{}{
				"name": fmt.Sprintf("P%d", i), "variant": "paulista", "numPlayers": 2,
			})
		}(i, sid)
	}
	wg.Wait()

	hosts, guests := 0, 0
	for _, sid := range sids {
		queue := queueOf(t, queueStatus(t, srv, sid))
		if queue["status"] != queueStatusMatched {
			t.Fatalf("every concurrent joiner should be matched exactly once, got %v", queue)
		}
		switch queue["role"] {
		case "host":
			hosts++
			if queue["seat"] != float64(0) {
				t.Fatalf("host seat = %v, want 0", queue["seat"])
			}
		case "guest":
			guests++
			if queue["seat"] != float64(1) {
				t.Fatalf("guest seat = %v, want 1", queue["seat"])
			}
		default:
			t.Fatalf("unexpected role in %v", queue)
		}
	}
	if hosts != players/2 || guests != players/2 {
		t.Fatalf("hosts=%d guests=%d, want %d each (one host per table)", hosts, guests, players/2)
	}
}

func TestLoopbackInviteKeyRewritesOnlyHost(t *testing.T) {
	srv := newAPIServer()
	host := createSession(t, srv)
	res := postAction(t, srv, "startOnlineHost", host, map[string]interface{}{
		"name": "Host", "numPlayers": 2, "variant": "paulista",
	})
	key := res["session"].(map[string]interface{})["inviteKey"].(string)
	original, err := netp2p.DecodeInviteKey(key)
	if err != nil {
		t.Fatalf("decode invite: %v", err)
	}
	rewritten, err := netp2p.DecodeInviteKey(loopbackInviteKey(key))
	if err != nil {
		t.Fatalf("decode rewritten invite: %v", err)
	}
	hostPart, port, err := net.SplitHostPort(rewritten.Addr)
	if err != nil || hostPart != "127.0.0.1" {
		t.Fatalf("rewritten addr = %q, want loopback", rewritten.Addr)
	}
	_, originalPort, _ := net.SplitHostPort(original.Addr)
	if port != originalPort || rewritten.Token != original.Token || rewritten.Fingerprint != original.Fingerprint {
		t.Fatalf("rewrite must keep port/token/fingerprint: %+v vs %+v", rewritten, original)
	}
	if got := loopbackInviteKey("not-a-key"); got != "not-a-key" {
		t.Fatalf("unparseable key should pass through, got %q", got)
	}
}

func TestPublicQueueCountsReportsPerVariantAndSizeAndSweepsExpired(t *testing.T) {
	srv := newAPIServer()
	now := time.Now()
	srv.queue.now = func() time.Time { return now }

	readCounts := func() map[string]map[string]int {
		t.Helper()
		// Works without a session ID (read-only aggregate counts).
		res := postAction(t, srv, "publicQueueCounts", "", nil)
		if res["ok"] != true {
			t.Fatalf("publicQueueCounts failed: %v", res)
		}
		raw, ok := res["queueCounts"].(map[string]interface{})
		if !ok {
			t.Fatalf("missing queueCounts in %v", res)
		}
		out := make(map[string]map[string]int)
		for _, variant := range []string{"paulista", "mineiro"} {
			vmap := raw[variant].(map[string]interface{})
			out[variant] = map[string]int{
				"2": int(vmap["2"].(float64)),
				"4": int(vmap["4"].(float64)),
			}
		}
		return out
	}

	got := readCounts()
	if got["paulista"]["2"] != 0 || got["paulista"]["4"] != 0 || got["mineiro"]["2"] != 0 || got["mineiro"]["4"] != 0 {
		t.Fatalf("initial counts should be all zero, got %v", got)
	}

	p2 := createSession(t, srv)
	p4a := createSession(t, srv)
	p4b := createSession(t, srv)
	m4 := createSession(t, srv)
	joinQueue(t, srv, p2, "Ana", "paulista", 2)
	joinQueue(t, srv, p4a, "Beto", "paulista", 4)
	joinQueue(t, srv, p4b, "Caio", "paulista", 4)
	joinQueue(t, srv, m4, "Duda", "mineiro", 4)

	got = readCounts()
	if got["paulista"]["2"] != 1 || got["paulista"]["4"] != 2 || got["mineiro"]["2"] != 0 || got["mineiro"]["4"] != 1 {
		t.Fatalf("unexpected live counts: %v", got)
	}

	// Pairing paulista 2p drops its waiting count back to 0 while leaving others intact.
	p2b := createSession(t, srv)
	joinQueue(t, srv, p2b, "Eva", "paulista", 2)
	got = readCounts()
	if got["paulista"]["2"] != 0 || got["paulista"]["4"] != 2 || got["mineiro"]["4"] != 1 {
		t.Fatalf("counts after 2p pairing mismatch: %v", got)
	}

	// Stale heartbeats are swept before counting.
	now = now.Add(queueHeartbeatTTL + time.Second)
	got = readCounts()
	if got["paulista"]["4"] != 0 || got["mineiro"]["4"] != 0 {
		t.Fatalf("expired entries must be swept from counts, got %v", got)
	}
}
