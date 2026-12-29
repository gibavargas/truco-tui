package main

// Public matchmaking ("jogar online público").
//
// Architecture recap (invite flow): every browser session owns an
// appcore.Runtime held in memory by this process. A host runtime creates a
// netp2p.HostSession and exposes an invite key; a guest runtime joins that
// host with the key (IntentJoinSession); the host then starts the match
// (IntentStartHostedMatch) and every lobby member is dragged to the table
// by the normal lobby -> match transition (match_started event, started
// lobby, match snapshot) on their next poll.
//
// The public queue reuses exactly that path. Players wait in per
// (variant, table-size) FIFO queues held by this process. When a queue
// reaches the table size (2 for 1x1, 4 for 2x2), the first player in line
// becomes the host of a normal invite table, the others join it as guests
// with the invite key (never exposed to them), and the match is started
// immediately — nobody clicks anything. For 2x2 the arrival order forms
// the partnerships: 1st+2nd against 3rd+4th (the 2nd joins as the host's
// partner, seat 2; the 3rd and 4th take the opponent seats 1 and 3).
//
// Because both runtimes live in this same process, guests dial the host
// over loopback: the invite key's advertised address is rewritten to
// 127.0.0.1 (same port/token/fingerprint) before joining, and the table
// transport is forced to tcp_tls. No relay/tailnet or hairpin routing is
// involved, and no new service exists — the queue is in-process state
// guarded by one mutex, like sessionStore and the relay server.
//
// Pairing is atomic under that mutex: table creation runs while the lock
// is held (loopback joins are fast), so a cancel either lands before the
// group is formed (the player is removed and can never be paired as a
// ghost) or after the table exists (the cancel reports "matched"; leaving
// the table itself is the existing reset/closeSession flow). A player is
// in at most one queue entry, keyed by browser session, so re-entering
// never duplicates and nobody can be seated at two tables.
//
// Waiting is heartbeat-based: join/status polls refresh lastSeen, and an
// entry with no poll for queueHeartbeatTTL is expired (closed tab, hidden
// tab — the UI stops polling while hidden). Expiry is swept lazily on
// every queue operation, which is sufficient because pairing only happens
// inside those operations. After queueSoftTimeout of waiting the status
// reports timedOut so the UI can offer fallbacks (keep waiting via
// extend, play the CPU, create an invite table); the entry itself stays
// queued until the player chooses or stops polling.

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"truco-tui/internal/appcore"
	"truco-tui/internal/chatguard"
	"truco-tui/internal/netp2p"
)

const (
	// queueSoftTimeout is how long a player waits before the UI offers
	// fallbacks. It does not remove the player from the queue.
	queueSoftTimeout = 90 * time.Second
	// queueHeartbeatTTL expires entries whose client stopped polling
	// (closed/hidden tab). The UI polls about once a second while waiting.
	queueHeartbeatTTL = 30 * time.Second
	// queueResultTTL keeps a matched/failed outcome readable long enough
	// for the client's next status poll after pairing.
	queueResultTTL = 5 * time.Minute
	// queueMaxWaitingPerKey caps one (variant, size) queue. The total is
	// already bounded by maxBrowserSessions, one entry per session.
	queueMaxWaitingPerKey = 64
	// queueMaxCreateAttempts bounds table-creation retries for one group
	// before its members get a "failed" outcome instead of requeueing.
	queueMaxCreateAttempts = 2
	// Fixed-window join rate limits (same shape as cmd/truco-relay).
	// Idempotent re-joins and extends are not counted.
	queueJoinLimitPerSession = 12
	queueJoinLimitPerIP      = 120
	queueJoinRateWindow      = time.Minute
	// queueMaxNameRunes mirrors netp2p's player-name cap so a queued name
	// can never fail the guest join after pairing.
	queueMaxNameRunes = 32
)

const (
	queueStatusWaiting = "waiting"
	queueStatusMatched = "matched"
	queueStatusFailed  = "failed"
	queueStatusNone    = "none"
)

type queueKey struct {
	variant    string
	numPlayers int
}

type queueEntry struct {
	sessionID  string
	name       string
	key        queueKey
	enqueuedAt time.Time
	lastSeen   time.Time
	attempts   int
}

type queueResult struct {
	status     string // matched | failed
	key        queueKey
	seat       int
	role       string // host | guest
	errCode    string
	errMessage string
	finishedAt time.Time
}

type queueRateWindow struct {
	start time.Time
	count int
}

type publicQueue struct {
	mu        sync.Mutex
	waiting   map[queueKey][]*queueEntry
	bySession map[string]*queueEntry
	results   map[string]*queueResult
	joinRates map[string]*queueRateWindow
	now       func() time.Time
	// createTable seats a full group at a normal invite table and starts
	// the match, returning each member's seat in group order. It runs
	// with mu held. Tests substitute a fake; production uses
	// apiServer.createPublicTable.
	createTable func(members []*queueEntry) ([]int, error)
}

func newPublicQueue() *publicQueue {
	return &publicQueue{
		waiting:   make(map[queueKey][]*queueEntry),
		bySession: make(map[string]*queueEntry),
		results:   make(map[string]*queueResult),
		joinRates: make(map[string]*queueRateWindow),
		now:       time.Now,
	}
}

// queueSnapshot is the wire shape returned under "queue" by every
// matchmaking action. It exposes counts only — never other players'
// identities.
type queueSnapshot struct {
	Status             string `json:"status"`
	Variant            string `json:"variant,omitempty"`
	NumPlayers         int    `json:"numPlayers,omitempty"`
	Position           int    `json:"position,omitempty"`
	WaitingCount       int    `json:"waitingCount,omitempty"`
	WaitedSeconds      int    `json:"waitedSeconds"`
	SoftTimeoutSeconds int    `json:"softTimeoutSeconds,omitempty"`
	TimedOut           bool   `json:"timedOut,omitempty"`
	Seat               *int   `json:"seat,omitempty"`
	Role               string `json:"role,omitempty"`
	ErrorCode          string `json:"error_code,omitempty"`
	Error              string `json:"error,omitempty"`
}

func (q *publicQueue) snapshotMap(snap queueSnapshot) map[string]interface{} {
	return mustJSONObject(snap)
}

// clientIP identifies the caller for rate limiting. Behind the production
// Cloudflare tunnel every request arrives from loopback, so the
// CF-Connecting-IP header (set by Cloudflare) is preferred when present;
// spoofing it can only evade the per-IP limit, never the per-session one.
func clientIP(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return host
}

// sanitizeQueueName applies the same name treatment as the invite flow
// (chatguard sanitization, netp2p length cap). Empty names fall back to a
// generic label, as startOnlineHost/joinOnline fall back to Host/Player.
// Duplicate names are allowed, exactly as in invite tables.
func sanitizeQueueName(raw string) string {
	name := chatguard.SanitizeName(raw)
	if name == "" {
		return "Jogador"
	}
	if runes := []rune(name); len(runes) > queueMaxNameRunes {
		name = strings.TrimSpace(string(runes[:queueMaxNameRunes]))
	}
	if name == "" {
		return "Jogador"
	}
	return name
}

// join adds (or refreshes) the session's queue entry and pairs a full
// group immediately. It returns the caller's snapshot, or an HTTP status
// and error result for rate-limit / queue-full rejections.
func (srv *apiServer) joinPublicQueue(sessionID, ip string, body map[string]interface{}) (int, map[string]interface{}) {
	variant, ok := variantVal(body)
	if !ok || (variant != "" && variant != appcore.VariantPaulista && variant != appcore.VariantMineiro) {
		return http.StatusBadRequest, errResult("invalid_variant", "variant must be \"paulista\" or \"mineiro\"")
	}
	if variant == "" {
		variant = appcore.VariantPaulista
	}
	key := queueKey{variant: variant, numPlayers: sanitizeNumPlayers(intVal(body, "numPlayers", 2))}
	name := sanitizeQueueName(strVal(body, "name", ""))
	extend := boolVal(body, "extend", false)

	// Only an idle session may queue: pairing seats the player at a new
	// table, which would otherwise tear down a match/lobby in progress.
	if bs := srv.store.get(sessionID); bs != nil {
		if mode := bs.rt.SnapshotBundle().Mode; mode != appcore.ModeIdle {
			// Already matched at a public table is reported, not rejected,
			// so an idempotent re-join still reads as "matched" below.
			srv.queue.mu.Lock()
			res := srv.queue.results[sessionID]
			srv.queue.mu.Unlock()
			if res == nil || res.status != queueStatusMatched {
				return http.StatusConflict, errResult("queue_session_busy", "leave the current table before joining the public queue")
			}
		}
	}

	q := srv.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now()
	q.sweepLocked(now)

	if res := q.results[sessionID]; res != nil && res.status == queueStatusMatched {
		// Already seated at a public table; re-entering the queue requires
		// leaving that table first (reset/closeSession clears the result).
		return http.StatusOK, srv.queueResultLocked(sessionID, res)
	}
	// A failed outcome is consumed by joining again.
	delete(q.results, sessionID)

	if entry := q.bySession[sessionID]; entry != nil {
		entry.lastSeen = now
		entry.name = name
		if entry.key == key {
			if extend {
				entry.enqueuedAt = now
			}
			return http.StatusOK, srv.queueWaitingResultLocked(entry, now)
		}
		// Switching variant/size moves the single entry; it never duplicates.
		if !q.allowJoinLocked(sessionID, ip, now) {
			return http.StatusTooManyRequests, errResult("queue_rate_limited", "too many queue joins; wait a moment and try again")
		}
		if len(q.waiting[key]) >= queueMaxWaitingPerKey {
			return http.StatusServiceUnavailable, errResult("queue_full", "this public queue is full; try again in a moment")
		}
		q.removeEntryLocked(entry)
		entry.key = key
		entry.enqueuedAt = now
		entry.attempts = 0
		q.appendEntryLocked(entry)
		q.tryPairLocked(key)
		return http.StatusOK, srv.queueStatusResultLocked(sessionID, now)
	}

	if !q.allowJoinLocked(sessionID, ip, now) {
		return http.StatusTooManyRequests, errResult("queue_rate_limited", "too many queue joins; wait a moment and try again")
	}
	if len(q.waiting[key]) >= queueMaxWaitingPerKey {
		return http.StatusServiceUnavailable, errResult("queue_full", "this public queue is full; try again in a moment")
	}
	entry := &queueEntry{
		sessionID:  sessionID,
		name:       name,
		key:        key,
		enqueuedAt: now,
		lastSeen:   now,
	}
	q.appendEntryLocked(entry)
	q.tryPairLocked(key)
	return http.StatusOK, srv.queueStatusResultLocked(sessionID, now)
}

// status is the waiting-screen poll: it heartbeats the entry, sweeps
// expired ghosts, retries pairing for a requeued full group, and reports
// waiting/matched/failed/none. "none" after having waited means the entry
// expired (heartbeat) or was removed.
func (srv *apiServer) publicQueueStatus(sessionID string) (int, map[string]interface{}) {
	q := srv.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now()
	q.sweepLocked(now)
	if entry := q.bySession[sessionID]; entry != nil {
		entry.lastSeen = now
		q.tryPairLocked(entry.key)
	}
	return http.StatusOK, srv.queueStatusResultLocked(sessionID, now)
}

// leave removes the waiting entry for real: after it returns "none" the
// session cannot be paired. If a table was already formed the result is
// "matched" and leaving the table stays with reset/closeSession.
func (srv *apiServer) leavePublicQueue(sessionID string) (int, map[string]interface{}) {
	q := srv.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now()
	q.sweepLocked(now)
	if entry := q.bySession[sessionID]; entry != nil {
		q.removeEntryLocked(entry)
	}
	return http.StatusOK, srv.queueStatusResultLocked(sessionID, now)
}

// publicQueueCounts returns aggregate waiting counts per (variant, table size)
// after sweeping stale heartbeat entries. Exposes counts only — never player
// identities or session IDs.
func (srv *apiServer) publicQueueCounts() (int, map[string]interface{}) {
	q := srv.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	q.sweepLocked(q.now())
	return http.StatusOK, map[string]interface{}{
		"ok": true,
		"queueCounts": map[string]interface{}{
			appcore.VariantPaulista: map[string]int{
				"2": len(q.waiting[queueKey{variant: appcore.VariantPaulista, numPlayers: 2}]),
				"4": len(q.waiting[queueKey{variant: appcore.VariantPaulista, numPlayers: 4}]),
			},
			appcore.VariantMineiro: map[string]int{
				"2": len(q.waiting[queueKey{variant: appcore.VariantMineiro, numPlayers: 2}]),
				"4": len(q.waiting[queueKey{variant: appcore.VariantMineiro, numPlayers: 4}]),
			},
		},
	}
}

// forget drops any queue entry/result for a session. Called when the
// player starts something else (CPU game, invite host/join, reset) or the
// browser session closes, so no ghost can be paired afterwards.
func (q *publicQueue) forget(sessionID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if entry := q.bySession[sessionID]; entry != nil {
		q.removeEntryLocked(entry)
	}
	delete(q.results, sessionID)
}

func (q *publicQueue) appendEntryLocked(entry *queueEntry) {
	q.waiting[entry.key] = append(q.waiting[entry.key], entry)
	q.bySession[entry.sessionID] = entry
}

func (q *publicQueue) removeEntryLocked(entry *queueEntry) {
	list := q.waiting[entry.key]
	for i, candidate := range list {
		if candidate == entry {
			q.waiting[entry.key] = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(q.waiting[entry.key]) == 0 {
		delete(q.waiting, entry.key)
	}
	delete(q.bySession, entry.sessionID)
}

// sweepLocked expires heartbeat-stale entries, stale outcomes and stale
// rate windows. Lazy, on every queue operation.
func (q *publicQueue) sweepLocked(now time.Time) {
	for _, entry := range q.bySession {
		if now.Sub(entry.lastSeen) > queueHeartbeatTTL {
			q.removeEntryLocked(entry)
		}
	}
	for sessionID, res := range q.results {
		if now.Sub(res.finishedAt) > queueResultTTL {
			delete(q.results, sessionID)
		}
	}
	for key, window := range q.joinRates {
		if now.Sub(window.start) >= queueJoinRateWindow {
			delete(q.joinRates, key)
		}
	}
}

func (q *publicQueue) allowJoinLocked(sessionID, ip string, now time.Time) bool {
	allow := func(key string, limit int) bool {
		window := q.joinRates[key]
		if window == nil || now.Sub(window.start) >= queueJoinRateWindow {
			window = &queueRateWindow{start: now}
			q.joinRates[key] = window
		}
		window.count++
		return window.count <= limit
	}
	// Both counters advance on every counted join, like the relay's
	// fixed-window limiter.
	sessionOK := allow("session:"+sessionID, queueJoinLimitPerSession)
	ipOK := allow("ip:"+ip, queueJoinLimitPerIP)
	return sessionOK && ipOK
}

// tryPairLocked forms tables while the queue holds a full group. Table
// creation runs under the queue mutex (see package comment), so pairing
// is atomic against joins, cancels and status polls.
func (q *publicQueue) tryPairLocked(key queueKey) {
	for len(q.waiting[key]) >= key.numPlayers {
		group := append([]*queueEntry(nil), q.waiting[key][:key.numPlayers]...)
		for _, entry := range group {
			q.removeEntryLocked(entry)
		}
		seats, err := q.createTable(group)
		now := q.now()
		if err == nil {
			for i, entry := range group {
				role := "guest"
				if i == 0 {
					role = "host"
				}
				q.results[entry.sessionID] = &queueResult{
					status:     queueStatusMatched,
					key:        key,
					seat:       seats[i],
					role:       role,
					finishedAt: now,
				}
			}
			continue
		}
		// Creation failed and was rolled back. Requeue the group at the
		// front (arrival order and waited time preserved) for one retry
		// on a later join/status; after the attempt cap, report failure
		// so the UI can offer its fallbacks instead of spinning.
		requeue := true
		for _, entry := range group {
			entry.attempts++
			if entry.attempts >= queueMaxCreateAttempts {
				requeue = false
			}
		}
		if !requeue {
			for _, entry := range group {
				q.results[entry.sessionID] = &queueResult{
					status:     queueStatusFailed,
					key:        key,
					errCode:    "queue_match_failed",
					errMessage: err.Error(),
					finishedAt: now,
				}
			}
			continue
		}
		for i := len(group) - 1; i >= 0; i-- {
			entry := group[i]
			entry.lastSeen = now
			q.waiting[key] = append([]*queueEntry{entry}, q.waiting[key]...)
			q.bySession[entry.sessionID] = entry
		}
		// Do not retry inside this same operation; the next join or
		// status poll of any member triggers the next attempt.
		return
	}
}

// queueStatusResultLocked renders the caller's current queue state plus
// their runtime bundle (so a matched poll lands straight on the table).
func (srv *apiServer) queueStatusResultLocked(sessionID string, now time.Time) map[string]interface{} {
	q := srv.queue
	if entry := q.bySession[sessionID]; entry != nil {
		return srv.queueWaitingResultLocked(entry, now)
	}
	if res := q.results[sessionID]; res != nil {
		return srv.queueResultLocked(sessionID, res)
	}
	out := srv.queueBundleResult(sessionID)
	out["queue"] = q.snapshotMap(queueSnapshot{Status: queueStatusNone})
	return out
}

func (srv *apiServer) queueWaitingResultLocked(entry *queueEntry, now time.Time) map[string]interface{} {
	q := srv.queue
	position := 0
	for i, candidate := range q.waiting[entry.key] {
		if candidate == entry {
			position = i + 1
			break
		}
	}
	waited := int(now.Sub(entry.enqueuedAt).Seconds())
	if waited < 0 {
		waited = 0
	}
	out := srv.queueBundleResult(entry.sessionID)
	out["queue"] = q.snapshotMap(queueSnapshot{
		Status:             queueStatusWaiting,
		Variant:            entry.key.variant,
		NumPlayers:         entry.key.numPlayers,
		Position:           position,
		WaitingCount:       len(q.waiting[entry.key]),
		WaitedSeconds:      waited,
		SoftTimeoutSeconds: int(queueSoftTimeout.Seconds()),
		TimedOut:           waited >= int(queueSoftTimeout.Seconds()),
	})
	return out
}

func (srv *apiServer) queueResultLocked(sessionID string, res *queueResult) map[string]interface{} {
	seat := res.seat
	snap := queueSnapshot{
		Status:     res.status,
		Variant:    res.key.variant,
		NumPlayers: res.key.numPlayers,
		Role:       res.role,
		ErrorCode:  res.errCode,
		Error:      res.errMessage,
	}
	if res.status == queueStatusMatched {
		snap.Seat = &seat
	}
	out := srv.queueBundleResult(sessionID)
	out["queue"] = srv.queue.snapshotMap(snap)
	return out
}

// queueBundleResult is enrichedRuntimeResult for the caller's session, or a
// bare ok result if the browser session vanished mid-operation.
func (srv *apiServer) queueBundleResult(sessionID string) map[string]interface{} {
	bs := srv.store.get(sessionID)
	if bs == nil {
		return map[string]interface{}{"ok": true}
	}
	return srv.enrichedRuntimeResult(sessionID, bs, true, requestOptions{}, false)
}

// createPublicTable seats a full queue group at a normal invite table:
// first in line hosts, the rest join with the invite key, then the host
// starts the match. Any failure rolls every member's runtime back to idle
// so a retry (or the UI fallbacks) starts from a clean state. Runs with
// the queue mutex held; runtime event loops never take that mutex.
func (srv *apiServer) createPublicTable(members []*queueEntry) ([]int, error) {
	if len(members) == 0 {
		return nil, fmt.Errorf("empty matchmaking group")
	}
	key := members[0].key
	sessions := make([]*browserSession, len(members))
	for i, member := range members {
		bs := srv.store.get(member.sessionID)
		if bs == nil {
			return nil, fmt.Errorf("browser session gone for queued player")
		}
		sessions[i] = bs
	}
	rollback := func(err error) ([]int, error) {
		for _, bs := range sessions {
			_ = dispatchIntent(bs.rt, appcore.IntentCloseSession, nil)
		}
		return nil, err
	}

	host := members[0]
	// Public-table guests are runtimes in this process, so run the table
	// strictly in-process over TLS 1.3 net.Pipe() (zero OS sockets).
	if err := dispatchIntent(sessions[0].rt, appcore.IntentCreateHostSession, appcore.CreateHostPayload{
		HostName:      host.name,
		Variant:       key.variant,
		NumPlayers:    key.numPlayers,
		TransportMode: netp2p.TransportInProc,
	}); err != nil {
		return rollback(fmt.Errorf("create public table host: %w", err))
	}
	inviteKey := ""
	if lobby := sessions[0].rt.SnapshotBundle().Lobby; lobby != nil {
		inviteKey = lobby.InviteKey
	}
	if inviteKey == "" {
		return rollback(fmt.Errorf("public table host produced no invite key"))
	}
	joinKey := inviteKey

	seats := make([]int, len(members))
	seats[0] = 0
	for i := 1; i < len(members); i++ {
		// 2x2 partnerships by arrival: 2nd is the host's partner, 3rd and
		// 4th are the opponents. 1x1 ignores the role.
		role := appcore.DesiredRoleOpponent
		if i == 1 && key.numPlayers == 4 {
			role = appcore.DesiredRolePartner
		}
		if err := dispatchIntent(sessions[i].rt, appcore.IntentJoinSession, appcore.JoinSessionPayload{
			Key:         joinKey,
			PlayerName:  members[i].name,
			DesiredRole: role,
		}); err != nil {
			return rollback(fmt.Errorf("join public table: %w", err))
		}
		if lobby := sessions[i].rt.SnapshotBundle().Lobby; lobby != nil {
			seats[i] = lobby.AssignedSeat
		}
	}
	if err := dispatchIntent(sessions[0].rt, appcore.IntentStartHostedMatch, nil); err != nil {
		return rollback(fmt.Errorf("start public table match: %w", err))
	}
	bySeat := make([]string, key.numPlayers)
	for i, member := range members {
		if seats[i] >= 0 && seats[i] < len(bySeat) {
			bySeat[seats[i]] = member.sessionID
		}
	}
	srv.spectators.ensureCode(members[0].sessionID)
	srv.tables.registerTable(members[0].sessionID, bySeat)
	sessions[0].beginTrackedMatch("public_queue", key.variant)
	srv.stats.recordMatchStarted("public_queue", key.variant, key.numPlayers, sessions[0].getOriginBucket())
	for _, bs := range sessions {
		bs.notify()
	}
	return seats, nil
}

// loopbackInviteKey rewrites an invite key's advertised host to loopback,
// keeping port, token and TLS fingerprint. Host and guests are runtimes
// in this process, so the join never needs the advertised (LAN/public)
// address. Falls back to the original key if anything does not parse.
func loopbackInviteKey(key string) string {
	inv, err := netp2p.DecodeInviteKey(key)
	if err != nil || inv.Transport != netp2p.TransportTCPTLS {
		return key
	}
	_, port, err := net.SplitHostPort(inv.Addr)
	if err != nil || port == "" {
		return key
	}
	inv.Addr = net.JoinHostPort("127.0.0.1", port)
	rewritten, err := netp2p.EncodeInviteKey(inv)
	if err != nil {
		return key
	}
	return rewritten
}
