package main

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"truco-tui/internal/appcore"
	"truco-tui/internal/netp2p"
	"truco-tui/internal/truco"
)

const maxBrowserSessions = 256

type browserSession struct {
	rt           *appcore.Runtime
	dataDir      string
	lastSeen     time.Time
	spectateCode string

	subMu               sync.Mutex
	subs                []*sseSub
	originBucket        string
	matchTrackedMode    string
	matchTrackedVariant string
	matchFinishCounted  bool
}

func (bs *browserSession) setOriginBucket(bucket string) {
	bs.subMu.Lock()
	bs.originBucket = bucket
	bs.subMu.Unlock()
}

func (bs *browserSession) getOriginBucket() string {
	bs.subMu.Lock()
	defer bs.subMu.Unlock()
	return bs.originBucket
}

func (bs *browserSession) beginTrackedMatch(mode, variant string) {
	bs.subMu.Lock()
	bs.matchTrackedMode = mode
	bs.matchTrackedVariant = variant
	bs.matchFinishCounted = false
	bs.subMu.Unlock()
}

func (bs *browserSession) clearTrackedMatch() {
	bs.subMu.Lock()
	bs.matchTrackedMode = ""
	bs.matchTrackedVariant = ""
	bs.matchFinishCounted = false
	bs.subMu.Unlock()
}

func (bs *browserSession) observeMatchState(stats *productStats, match *truco.Snapshot) {
	if stats == nil || match == nil {
		return
	}
	bs.subMu.Lock()
	mode := bs.matchTrackedMode
	variant := bs.matchTrackedVariant
	counted := bs.matchFinishCounted
	if mode == "" {
		bs.subMu.Unlock()
		return
	}
	if match.MatchFinished && !counted {
		bs.matchFinishCounted = true
		bs.subMu.Unlock()
		stats.recordMatchCompleted(mode, variant)
		return
	}
	if !match.MatchFinished && counted {
		// Rematch started a fresh match on the same session.
		bs.matchFinishCounted = false
		origin := bs.originBucket
		bs.subMu.Unlock()
		stats.recordMatchStarted(mode, string(match.Variant), len(match.Players), origin)
		return
	}
	bs.subMu.Unlock()
}

func (bs *browserSession) getSpectateCode() string {
	bs.subMu.Lock()
	defer bs.subMu.Unlock()
	return bs.spectateCode
}

func (bs *browserSession) setSpectateCode(code string) {
	bs.subMu.Lock()
	bs.spectateCode = code
	bs.subMu.Unlock()
}

func (bs *browserSession) close() {
	if bs == nil {
		return
	}
	bs.closeAllSSESubs()
	if bs.rt != nil {
		_ = bs.rt.Close()
	}
	if strings.TrimSpace(bs.dataDir) != "" {
		_ = os.RemoveAll(bs.dataDir)
	}
}

type sessionStore struct {
	mu       sync.Mutex
	sessions map[string]*browserSession
	onEvict  func(sessionID string)
}

func newSessionStore() *sessionStore {
	return &sessionStore{sessions: make(map[string]*browserSession)}
}

func (s *sessionStore) get(id string) *browserSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	if bs := s.sessions[id]; bs != nil {
		bs.lastSeen = time.Now()
	}
	return s.sessions[id]
}

func resolveAppDataDir() string {
	dir, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, "Truco")
}

func resolveSessionDataDir(sessionID string) string {
	base := resolveAppDataDir()
	if base != "" {
		dir := filepath.Join(base, "browser-sessions", sessionID)
		if err := os.MkdirAll(dir, 0o700); err == nil {
			return dir
		}
	}
	dir, err := os.MkdirTemp("", "truco-browser-"+sessionID+"-")
	if err != nil {
		return ""
	}
	return dir
}

func (s *sessionStore) create() string {
	s.mu.Lock()
	var expired []*browserSession
	var expiredIDs []string
	if len(s.sessions) >= maxBrowserSessions {
		for id, bs := range s.sessions {
			if bs == nil || time.Since(bs.lastSeen) > 30*time.Minute {
				if bs != nil {
					expired = append(expired, bs)
				}
				expiredIDs = append(expiredIDs, id)
				delete(s.sessions, id)
			}
		}
	}
	if len(s.sessions) >= maxBrowserSessions {
		onEvict := s.onEvict
		s.mu.Unlock()
		for _, bs := range expired {
			bs.close()
		}
		if onEvict != nil {
			for _, id := range expiredIDs {
				onEvict(id)
			}
		}
		return ""
	}
	id := randomKey()
	dataDir := resolveSessionDataDir(id)
	s.sessions[id] = &browserSession{
		rt:       appcore.NewRuntimeWithConfig(appcore.RuntimeConfig{AppDataDir: dataDir}),
		dataDir:  dataDir,
		lastSeen: time.Now(),
	}
	onEvict := s.onEvict
	s.mu.Unlock()
	for _, bs := range expired {
		bs.close()
	}
	if onEvict != nil {
		for _, id := range expiredIDs {
			onEvict(id)
		}
	}
	return id
}

func (s *sessionStore) closeAll() {
	s.mu.Lock()
	var all []*browserSession
	for id, bs := range s.sessions {
		if bs != nil {
			all = append(all, bs)
		}
		delete(s.sessions, id)
	}
	s.mu.Unlock()
	for _, bs := range all {
		bs.close()
	}
}

func (s *sessionStore) sweepIDs(maxIdle time.Duration) []string {
	s.mu.Lock()
	var expired []*browserSession
	var expiredIDs []string
	for id, bs := range s.sessions {
		if bs == nil || time.Since(bs.lastSeen) <= maxIdle {
			continue
		}
		expired = append(expired, bs)
		expiredIDs = append(expiredIDs, id)
		delete(s.sessions, id)
	}
	s.mu.Unlock()
	for _, bs := range expired {
		bs.close()
	}
	return expiredIDs
}

func (s *sessionStore) delete(id string) bool {
	s.mu.Lock()
	bs, ok := s.sessions[id]
	if ok {
		delete(s.sessions, id)
	}
	s.mu.Unlock()
	if ok {
		bs.close()
	}
	return ok
}

type apiServer struct {
	store       *sessionStore
	queue       *publicQueue
	tables      *publicTableTracker
	spectators  *spectatorRegistry
	rooms       *roomRegistry
	stats       *productStats
	tokenSecret []byte
}

func newAPIServer() *apiServer {
	srv := &apiServer{
		store:       newSessionStore(),
		queue:       newPublicQueue(),
		tables:      newPublicTableTracker(),
		spectators:  newSpectatorRegistry(),
		rooms:       newRoomRegistry(),
		stats:       newProductStats(),
		tokenSecret: loadOrCreateTokenSecret(),
	}
	srv.queue.createTable = srv.createPublicTable
	srv.store.onEvict = func(id string) {
		srv.rooms.removeHost(id)
		srv.spectators.removeHost(id)
	}
	return srv
}

type requestOptions struct {
	slim         bool
	lastStateRev string
	originBucket string
}

func (srv *apiServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Security headers
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-XSS-Protection", "1; mode=block")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")

	action := strings.TrimPrefix(r.URL.Path, "/api/")
	action = strings.TrimSuffix(action, "/")
	if action == "" {
		action = r.URL.Query().Get("action")
	}

	// Lightweight active RTT probe used by the browser client on all browsers
	// (including Safari/iOS where navigator.connection is unavailable). Also
	// exposes build commit/time so "merged" vs "live" is verifiable externally.
	if action == "ping" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		bi := resolveBuildInfo()
		payload := map[string]interface{}{
			"ok":     true,
			"commit": bi.Commit,
		}
		if bi.BuildTime != "" {
			payload["buildTime"] = bi.BuildTime
		}
		writeJSON(w, http.StatusOK, payload)
		return
	}

	// Anonymous aggregate product counters (no PII, no IPs, no session IDs).
	if action == "stats" && r.Method == http.MethodGet {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, srv.stats.snapshot(resolveBuildInfo()))
		return
	}

	// Real-time Server-Sent Events stream (replaces high-frequency polling).
	if action == "stream" {
		srv.handleStream(w, r)
		return
	}

	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errResult("method_not_allowed", "only POST is allowed"))
		return
	}

	if action == "" {
		writeJSON(w, http.StatusBadRequest, errResult("missing_action", "missing action"))
		return
	}

	sessionID := r.Header.Get("X-Session-ID")
	if sessionID == "" {
		sessionID = r.URL.Query().Get("session_id")
	}

	var body map[string]interface{}
	if r.Body != nil {
		defer r.Body.Close()
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeJSON(w, http.StatusRequestEntityTooLarge, errResult("payload_too_large", "request body too large"))
				return
			}
			writeJSON(w, http.StatusBadRequest, errResult("invalid_json_body", "invalid JSON body"))
			return
		}
	}
	if body == nil {
		body = map[string]interface{}{}
	}

	opts := requestOptions{
		slim:         strings.TrimSpace(r.Header.Get("X-Slim-Response")) == "1",
		lastStateRev: strings.TrimSpace(r.Header.Get("X-Last-State-Rev")),
		originBucket: classifyOriginBucket(r.Header.Get("Referer"), r.Host),
	}
	status, result := srv.dispatch(action, sessionID, clientIP(r), body, opts)
	writeJSON(w, status, result)
}

func (srv *apiServer) dispatch(action, sessionID, ip string, body map[string]interface{}, opts requestOptions) (int, map[string]interface{}) {
	if action == "createSession" {
		id := srv.store.create()
		if id == "" {
			return http.StatusServiceUnavailable, errResult("session_limit_reached", "maximum concurrent browser sessions reached")
		}
		if bs := srv.store.get(id); bs != nil {
			bs.setOriginBucket(opts.originBucket)
		}
		return http.StatusOK, map[string]interface{}{
			"ok":          true,
			"sessionId":   id,
			"resumeToken": srv.mintResumeToken(id, time.Now()),
		}
	}
	if action == "resumeSession" {
		return srv.handleResumeSession(body)
	}
	if action == "publicQueueCounts" {
		return srv.publicQueueCounts()
	}

	bs := srv.store.get(sessionID)
	if bs == nil {
		return http.StatusNotFound, errResult("session_not_found", "session not found")
	}

	if action == "spectate" {
		return srv.handleSpectate(sessionID, bs, body)
	}

	// Read-only enforcement for spectator sessions (default-deny).
	if specCode := bs.getSpectateCode(); specCode != "" {
		switch action {
		case "snapshot", "pullOnlineEvents", "pollEvents":
			return http.StatusOK, srv.spectatorResult(bs, opts, true)
		case "setLocale":
			if err := dispatchIntent(bs.rt, appcore.IntentSetLocale, appcore.SetLocalePayload{
				Locale: strVal(body, "locale", appcore.LocalePTBR),
			}); err != nil {
				return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "set_locale_failed", err)
			}
			return http.StatusOK, srv.spectatorResult(bs, opts, false)
		case "reset":
			srv.spectators.removeWatcher(specCode, sessionID)
			bs.setSpectateCode("")
			bs.notify()
			return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, true, opts, false)
		case "leaveSession", "closeSession":
			srv.spectators.removeWatcher(specCode, sessionID)
			srv.store.delete(sessionID)
			return http.StatusOK, map[string]interface{}{"ok": true, "sessionClosed": true}
		default:
			return http.StatusForbidden, errResult("spectator_read_only", "spectator sessions are read-only")
		}
	}

	notifyAfter := func() {
		bs.notify()
	}

	switch action {
	case "setLocale":
		if err := dispatchIntent(bs.rt, appcore.IntentSetLocale, appcore.SetLocalePayload{
			Locale: strVal(body, "locale", appcore.LocalePTBR),
		}); err != nil {
			return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "set_locale_failed", err)
		}
		notifyAfter()
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, true, opts, false)

	case "joinPublicQueue":
		srv.rooms.removeHost(sessionID)
		srv.spectators.removeHost(sessionID)
		st, res := srv.joinPublicQueue(sessionID, ip, body)
		notifyAfter()
		return st, res

	case "publicQueueStatus":
		return srv.publicQueueStatus(sessionID)

	case "leavePublicQueue":
		st, res := srv.leavePublicQueue(sessionID)
		notifyAfter()
		return st, res

	case "startGame":
		// Starting anything else leaves the public queue for real, so no
		// ghost entry can be paired afterwards.
		srv.queue.forget(sessionID)
		srv.rooms.removeHost(sessionID)
		srv.spectators.removeHost(sessionID)
		variant, ok := variantVal(body)
		if !ok {
			return http.StatusBadRequest, errResult("invalid_variant", "variant must be \"paulista\" or \"mineiro\"")
		}
		cpuProfile, err := truco.ParseCPUProfile(strVal(body, "cpuProfile", ""))
		if err != nil {
			return http.StatusBadRequest, errResult("invalid_cpu_profile", err.Error())
		}
		numPlayers := sanitizeNumPlayers(intVal(body, "numPlayers", 2))
		name := strVal(body, "name", "") // empty -> localized default in offlinePlayers
		names, cpus := offlinePlayers(name, numPlayers, bs.rt.Locale())
		if err := dispatchIntent(bs.rt, appcore.IntentNewOfflineGame, appcore.NewOfflineGamePayload{
			PlayerNames: names,
			CPUFlags:    cpus,
			Variant:     variant,
			CPUProfile:  string(cpuProfile),
		}); err != nil {
			return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "start_game_failed", err)
		}
		origin := bs.getOriginBucket()
		if origin == "" {
			origin = opts.originBucket
		}
		bs.beginTrackedMatch("solo", variant)
		srv.stats.recordMatchStarted("solo", variant, numPlayers, origin)
		notifyAfter()
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, false, opts, false)

	case "snapshot":
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, false, opts, true)

	case "autoCpuLoopTick":
		if err := dispatchIntent(bs.rt, appcore.IntentTick, appcore.TickPayload{MaxSteps: 12}); err != nil {
			return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "tick_failed", err)
		}
		notifyAfter()
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, false, opts, false)

	case "newHand":
		if err := dispatchIntent(bs.rt, appcore.IntentNewHand, nil); err != nil {
			return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "new_hand_failed", err)
		}
		notifyAfter()
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, false, opts, false)

	case "play":
		idx := intVal(body, "cardIndex", -1)
		if idx < 0 {
			return http.StatusBadRequest, errResult("missing_card_index", "índice da carta ausente")
		}
		if err := dispatchIntent(bs.rt, appcore.IntentGameAction, appcore.GameActionPayload{
			Action:    "play",
			CardIndex: idx,
			FaceDown:  boolVal(body, "faceDown", false),
		}); err != nil {
			return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "game_action_failed", err)
		}
		notifyAfter()
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, false, opts, false)

	case "truco", "accept", "refuse":
		if err := dispatchIntent(bs.rt, appcore.IntentGameAction, appcore.GameActionPayload{
			Action: action,
		}); err != nil {
			return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "game_action_failed", err)
		}
		notifyAfter()
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, false, opts, false)

	case "sendSignal":
		sig := strVal(body, "signal", "")
		if err := dispatchIntent(bs.rt, appcore.IntentSendSignal, appcore.SendSignalPayload{Signal: sig}); err != nil {
			return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "signal_failed", err)
		}
		notifyAfter()
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, true, opts, false)

	case "requestRematch":
		if err := dispatchIntent(bs.rt, appcore.IntentRequestRematch, nil); err != nil {
			return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "rematch_failed", err)
		}
		notifyAfter()
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, true, opts, false)

	case "reset":
		srv.queue.forget(sessionID)
		srv.rooms.removeHost(sessionID)
		srv.spectators.removeHost(sessionID)
		bs.clearTrackedMatch()
		if err := dispatchIntent(bs.rt, appcore.IntentCloseSession, nil); err != nil {
			return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "close_session_failed", err)
		}
		notifyAfter()
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, true, opts, false)

	case "leaveSession", "closeSession":
		srv.queue.forget(sessionID)
		srv.rooms.removeHost(sessionID)
		srv.spectators.removeHost(sessionID)
		if !srv.store.delete(sessionID) {
			return http.StatusNotFound, errResult("session_not_found", "session not found")
		}
		return http.StatusOK, map[string]interface{}{"ok": true, "sessionClosed": true}

	case "startOnlineHost":
		srv.queue.forget(sessionID)
		srv.rooms.removeHost(sessionID)
		srv.spectators.removeHost(sessionID)
		variant, ok := variantVal(body)
		if !ok {
			return http.StatusBadRequest, errResult("invalid_variant", "variant must be \"paulista\" or \"mineiro\"")
		}
		// Browser-hosted tables always run strictly in-process over TLS 1.3
		// net.Pipe() — zero OS sockets, zero relays, zero external dials.
		if err := dispatchIntent(bs.rt, appcore.IntentCreateHostSession, appcore.CreateHostPayload{
			HostName:      strings.TrimSpace(strVal(body, "name", "Host")),
			Variant:       variant,
			NumPlayers:    sanitizeNumPlayers(intVal(body, "numPlayers", 2)),
			TransportMode: netp2p.TransportInProc,
		}); err != nil {
			return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "create_host_session_failed", err)
		}
		if lobby := bs.rt.SnapshotBundle().Lobby; lobby != nil && strings.TrimSpace(lobby.InviteKey) != "" {
			srv.rooms.registerHostRoom(sessionID, lobby.InviteKey)
		}
		srv.spectators.ensureCode(sessionID)
		notifyAfter()
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, true, opts, false)

	case "joinOnline":
		srv.queue.forget(sessionID)
		rawCode := strings.TrimSpace(strVal(body, "code", ""))
		if rawCode == "" {
			rawCode = strings.TrimSpace(strVal(body, "key", ""))
		}
		if rawCode == "" {
			return http.StatusBadRequest, errResult("missing_room_code", "room code is required")
		}
		if !srv.rooms.allowJoin(sessionID, ip) {
			return http.StatusTooManyRequests, errResult("rate_limited", "too many join attempts; please wait")
		}
		code := normalizeRoomCode(rawCode)
		if code == "" {
			return http.StatusBadRequest, errResult("invalid_room_code", "invalid room code")
		}
		hostID, rawKey, ok := srv.rooms.resolve(code)
		if !ok || srv.store.get(hostID) == nil {
			return http.StatusNotFound, errResult("room_not_found", "room not found or already closed")
		}
		srv.rooms.removeHost(sessionID)
		srv.spectators.removeHost(sessionID)
		if err := dispatchIntent(bs.rt, appcore.IntentJoinSession, appcore.JoinSessionPayload{
			Key:         rawKey,
			PlayerName:  strings.TrimSpace(strVal(body, "name", "Player")),
			DesiredRole: strings.TrimSpace(strVal(body, "role", appcore.DesiredRoleAuto)),
		}); err != nil {
			return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "join_session_failed", err)
		}
		notifyAfter()
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, true, opts, false)

	case "startOnlineMatch":
		cpuProfile, err := truco.ParseCPUProfile(strVal(body, "cpuProfile", ""))
		if err != nil {
			return http.StatusBadRequest, errResult("invalid_cpu_profile", err.Error())
		}
		fillWithCPU := boolVal(body, "fillWithCPU", false)
		if err := dispatchIntent(bs.rt, appcore.IntentStartHostedMatch, appcore.StartHostedMatchPayload{
			FillWithCPU: fillWithCPU,
			CPUProfile:  string(cpuProfile),
		}); err != nil {
			return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "start_hosted_match_failed", err)
		}
		snapBundle := bs.rt.SnapshotBundle()
		roomPlayers := 2
		if snapBundle.Match != nil && len(snapBundle.Match.Players) > 0 {
			roomPlayers = len(snapBundle.Match.Players)
		} else if snapBundle.Lobby != nil && snapBundle.Lobby.NumPlayers > 0 {
			roomPlayers = snapBundle.Lobby.NumPlayers
		}
		origin := bs.getOriginBucket()
		if origin == "" {
			origin = opts.originBucket
		}
		bs.beginTrackedMatch("room", snapBundle.Variant)
		srv.stats.recordMatchStarted("room", snapBundle.Variant, roomPlayers, origin)
		notifyAfter()
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, true, opts, false)

	case "sendChat":
		msg := strings.TrimSpace(strVal(body, "message", ""))
		if msg == "" {
			return http.StatusBadRequest, errResult("empty_chat_message", "chat message is empty")
		}
		if err := dispatchIntent(bs.rt, appcore.IntentSendChat, appcore.SendChatPayload{Text: msg}); err != nil {
			return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "send_chat_failed", err)
		}
		notifyAfter()
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, true, opts, false)

	case "sendHostVote":
		slot, ok := requireIntVal(body, "slot")
		if !ok {
			return http.StatusBadRequest, errResult("missing_slot", "missing or invalid slot")
		}
		if err := dispatchIntent(bs.rt, appcore.IntentVoteHost, appcore.HostVotePayload{
			CandidateSeat: slot,
		}); err != nil {
			return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "vote_host_failed", err)
		}
		notifyAfter()
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, true, opts, false)

	case "requestReplacementInvite":
		slot, ok := requireIntVal(body, "slot")
		if !ok {
			return http.StatusBadRequest, errResult("missing_slot", "missing or invalid slot")
		}
		if err := dispatchIntent(bs.rt, appcore.IntentRequestReplacementInvite, appcore.ReplacementInvitePayload{
			TargetSeat: slot,
		}); err != nil {
			return http.StatusUnprocessableEntity, srv.runtimeErrResult(sessionID, bs.rt, "request_replacement_invite_failed", err)
		}
		notifyAfter()
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, true, opts, false)

	case "pullOnlineEvents", "pollEvents":
		return http.StatusOK, srv.enrichedRuntimeResult(sessionID, bs, true, opts, true)

	default:
		return http.StatusBadRequest, errResult("unknown_action", "unknown action: "+action)
	}
}

// offlineCPUName names a CPU seat in the session locale, so the chat
// author reads naturally ("CPU-partner" in English, "CPU-amiga" in
// Portuguese) alongside the already-localized CPU chat lines.
func offlineCPUName(seat int, locale string) string {
	if strings.HasPrefix(strings.ToLower(locale), "en") {
		switch seat {
		case 1:
			return "CPU-opp-1"
		case 2:
			return "CPU-partner"
		case 3:
			return "CPU-opp-2"
		default:
			return "CPU-" + strconv.Itoa(seat+1)
		}
	}
	switch seat {
	case 1:
		return "CPU-adv-1"
	case 2:
		return "CPU-amiga"
	case 3:
		return "CPU-adv-2"
	default:
		return "CPU-" + strconv.Itoa(seat+1)
	}
}

func offlinePlayers(name string, numPlayers int, locale string) ([]string, []bool) {
	names := make([]string, numPlayers)
	cpus := make([]bool, numPlayers)
	for i := 0; i < numPlayers; i++ {
		if i == 0 {
			names[i] = strings.TrimSpace(name)
			if names[i] == "" {
				if strings.HasPrefix(strings.ToLower(locale), "en") {
					names[i] = "You"
				} else {
					names[i] = "Voce"
				}
			}
			continue
		}
		names[i] = offlineCPUName(i, locale)
		cpus[i] = true
	}
	return names, cpus
}

func dispatchIntent(rt *appcore.Runtime, kind string, payload interface{}) error {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		raw = b
	}
	return rt.DispatchIntent(appcore.AppIntent{Kind: kind, Payload: raw})
}

func (srv *apiServer) sanitizeBundleAndSession(sessionID string, bundle appcore.SnapshotBundle) (appcore.SnapshotBundle, map[string]interface{}, map[string]interface{}) {
	roomCode := srv.rooms.primaryCode(sessionID)
	// Never expose internal inproc invite keys outside the server.
	if bundle.Lobby != nil {
		lobbyCopy := *bundle.Lobby
		if roomCode != "" {
			lobbyCopy.InviteKey = roomCode
		} else {
			lobbyCopy.InviteKey = ""
		}
		bundle.Lobby = &lobbyCopy
	}
	normalizedBundle := normalizeBundleJSON(bundle)
	session := sessionFromBundle(bundle)
	if roomCode != "" {
		session["inviteKey"] = roomCode
		session["roomCode"] = roomCode
	}
	if code := srv.spectators.codeForHost(sessionID); code != "" {
		session["spectatorCode"] = code
		session["spectatorCount"] = srv.spectators.count(code)
	}
	return bundle, normalizedBundle, session
}

func (srv *apiServer) sanitizeEvents(sessionID string, events []interface{}) {
	roomCode := srv.rooms.primaryCode(sessionID)
	for i, ev := range events {
		m, ok := ev.(map[string]interface{})
		if !ok {
			continue
		}
		payload, ok := m["payload"].(map[string]interface{})
		if !ok || payload == nil {
			continue
		}
		kind, _ := m["kind"].(string)
		rawKey, hasKey := payload["invite_key"].(string)
		if !hasKey {
			continue
		}
		if kind == appcore.EventReplacementInvite {
			if strings.TrimSpace(rawKey) != "" && normalizeRoomCode(rawKey) == "" {
				if shortCode := srv.rooms.registerReplacementCode(sessionID, rawKey); shortCode != "" {
					payload["invite_key"] = shortCode
					payload["room_code"] = shortCode
				} else {
					delete(payload, "invite_key")
				}
			}
		} else {
			// host_created, lobby_updated, or any other event carrying invite_key.
			if roomCode != "" {
				payload["invite_key"] = roomCode
			} else {
				delete(payload, "invite_key")
			}
		}
		events[i] = m
	}
}

func (srv *apiServer) enrichedRuntimeResult(sessionID string, bs *browserSession, includeEvents bool, opts requestOptions, allowUnchanged bool) map[string]interface{} {
	var events []interface{}
	if includeEvents {
		events = drainEvents(bs.rt)
		srv.sanitizeEvents(sessionID, events)
	}

	bundle, normalizedBundle, session := srv.sanitizeBundleAndSession(sessionID, bs.rt.SnapshotBundle())
	bs.observeMatchState(srv.stats, bundle.Match)
	rev := computeStateRev(normalizedBundle, bundle.Mode, bundle.Variant, session)

	if allowUnchanged && opts.lastStateRev != "" && rev != "" && opts.lastStateRev == rev && len(events) == 0 {
		return map[string]interface{}{
			"ok":        true,
			"unchanged": true,
			"rev":       rev,
		}
	}

	out := map[string]interface{}{
		"ok":      true,
		"rev":     rev,
		"bundle":  normalizedBundle,
		"mode":    bundle.Mode,
		"variant": bundle.Variant,
		"session": session,
	}
	if !opts.slim {
		if matchSnapshot, ok := normalizedBundle["match"]; ok && matchSnapshot != nil {
			out["snapshot"] = mustJSON(matchSnapshot)
		}
	}
	if includeEvents {
		out["events"] = events
	}
	if tt := srv.tables.snapshotForSession(sessionID); tt != nil {
		out["turnTimer"] = tt
	}
	return out
}

func computeStateRev(normalizedBundle map[string]interface{}, mode, variant string, session map[string]interface{}) string {
	b, err := json.Marshal(map[string]interface{}{
		"bundle":  normalizedBundle,
		"mode":    mode,
		"variant": variant,
		"session": session,
	})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

func sessionFromBundle(bundle appcore.SnapshotBundle) map[string]interface{} {
	if bundle.Lobby == nil {
		return map[string]interface{}{}
	}
	mode := "client"
	if strings.Contains(bundle.Mode, "host") {
		mode = "host"
	}
	connected := make([]bool, bundle.Lobby.NumPlayers)
	for seat, isConnected := range bundle.Lobby.ConnectedSeats {
		if seat >= 0 && seat < len(connected) {
			connected[seat] = isConnected
		}
	}
	return map[string]interface{}{
		"mode":         mode,
		"variant":      bundle.Lobby.Variant,
		"inviteKey":    bundle.Lobby.InviteKey,
		"numPlayers":   bundle.Lobby.NumPlayers,
		"assignedSeat": bundle.Lobby.AssignedSeat,
		"hostSeat":     bundle.Lobby.HostSeat,
		"slots":        bundle.Lobby.Slots,
		"connected":    connected,
		"started":      bundle.Lobby.Started,
		"role":         bundle.Lobby.Role,
		"network":      bundle.Connection.Network,
	}
}

func drainEvents(rt *appcore.Runtime) []interface{} {
	events := []interface{}{}
	for {
		ev, ok := rt.PollEvent()
		if !ok {
			break
		}
		events = append(events, normalizeEvent(ev))
	}
	return events
}

func normalizeEvent(ev appcore.AppEvent) interface{} {
	b, err := json.Marshal(ev)
	if err != nil {
		return map[string]interface{}{
			"kind":      appcore.EventError,
			"sequence":  ev.Sequence,
			"timestamp": ev.Timestamp,
			"payload":   map[string]interface{}{"text": err.Error()},
		}
	}
	var out interface{}
	if err := json.Unmarshal(b, &out); err != nil {
		return map[string]interface{}{
			"kind":      appcore.EventError,
			"sequence":  ev.Sequence,
			"timestamp": ev.Timestamp,
			"payload":   map[string]interface{}{"text": err.Error()},
		}
	}
	return out
}

func sanitizeNumPlayers(v int) int {
	if v == 4 {
		return 4
	}
	return 2
}

func (srv *apiServer) runtimeErrResult(sessionID string, rt *appcore.Runtime, fallbackCode string, err error) map[string]interface{} {
	bundle, normalizedBundle, session := srv.sanitizeBundleAndSession(sessionID, rt.SnapshotBundle())
	code := fallbackCode
	message := err.Error()
	if bundle.Connection.LastError != nil {
		if strings.TrimSpace(bundle.Connection.LastError.Code) != "" {
			code = bundle.Connection.LastError.Code
		}
		if strings.TrimSpace(bundle.Connection.LastError.Message) != "" {
			message = bundle.Connection.LastError.Message
		}
	}
	out := errResult(code, message)
	out["bundle"] = normalizedBundle
	out["mode"] = bundle.Mode
	out["variant"] = bundle.Variant
	out["session"] = session
	return out
}

func errResult(code, msg string) map[string]interface{} {
	return map[string]interface{}{
		"ok":         false,
		"error":      msg,
		"error_code": code,
	}
}

func mustJSON(v interface{}) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func normalizeBundleJSON(bundle appcore.SnapshotBundle) map[string]interface{} {
	out := mustJSONObject(bundle)
	ensureArrayPath(out, "ui", "lobby_slots")
	ensureArrayPath(out, "diagnostics", "event_log")
	if _, ok := out["lobby"]; ok {
		ensureArrayPath(out, "lobby", "slots")
	}
	if _, ok := out["match"]; ok {
		ensureArrayPath(out, "match", "Players")
		ensureArrayPath(out, "match", "LastTrickCards")
		ensureArrayPath(out, "match", "TrickPiles")
		ensureArrayPath(out, "match", "Logs")
		ensureArrayPath(out, "match", "CurrentHand", "RoundCards")
		ensureArrayPath(out, "match", "CurrentHand", "TrickResults")
	}
	return out
}

func mustJSONObject(v interface{}) map[string]interface{} {
	b, err := json.Marshal(v)
	if err != nil {
		return map[string]interface{}{}
	}
	var out map[string]interface{}
	if err := json.Unmarshal(b, &out); err != nil {
		return map[string]interface{}{}
	}
	return out
}

func ensureArrayPath(root map[string]interface{}, path ...string) {
	if len(path) == 0 {
		return
	}
	current := root
	for i, key := range path {
		if i == len(path)-1 {
			if raw, ok := current[key]; !ok || raw == nil {
				current[key] = []interface{}{}
			}
			return
		}
		next, ok := current[key].(map[string]interface{})
		if !ok {
			return
		}
		current = next
	}
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func strVal(body map[string]interface{}, key, fallback string) string {
	if v, ok := body[key]; ok {
		if s, ok := v.(string); ok {
			s = strings.TrimSpace(s)
			if s != "" {
				return s
			}
		}
	}
	return fallback
}

// variantVal reads the optional "variant" field ("paulista" default when
// absent, "mineiro" for Truco Mineiro). A present non-string value is a
// client error; unknown strings are passed through so the core rejects
// them with its invalid_variant error.
func variantVal(body map[string]interface{}) (string, bool) {
	raw, present := body["variant"]
	if !present || raw == nil {
		return "", true
	}
	variant, isString := raw.(string)
	if !isString {
		return "", false
	}
	return strings.TrimSpace(variant), true
}

func intVal(body map[string]interface{}, key string, fallback int) int {
	if v, ok := body[key]; ok {
		switch n := v.(type) {
		case float64:
			return int(n)
		case string:
			if i, err := strconv.Atoi(n); err == nil {
				return i
			}
		}
	}
	return fallback
}

func boolVal(body map[string]interface{}, key string, fallback bool) bool {
	if v, ok := body[key]; ok {
		switch b := v.(type) {
		case bool:
			return b
		case string:
			switch strings.ToLower(strings.TrimSpace(b)) {
			case "1", "true", "yes", "on":
				return true
			case "0", "false", "no", "off":
				return false
			}
		case float64:
			return b != 0
		}
	}
	return fallback
}

func requireIntVal(body map[string]interface{}, key string) (int, bool) {
	v, ok := body[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(n))
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func randomKey() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("entropy source failed")
	}
	return strings.ToUpper(hex.EncodeToString(b[:]))
}

func main() {
	port := os.Getenv("TRUCO_API_PORT")
	if port == "" {
		port = "9090"
	}
	host := os.Getenv("TRUCO_API_HOST")
	if host == "" {
		host = "127.0.0.1"
	}

	srv := newAPIServer()
	staticRoot := resolveStaticRoot()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		sweeper := time.NewTicker(5 * time.Minute)
		defer sweeper.Stop()
		turnTick := time.NewTicker(1 * time.Second)
		defer turnTick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-turnTick.C:
				srv.stepTurnTimers()
			case <-sweeper.C:
				if expired := srv.store.sweepIDs(2 * time.Hour); len(expired) > 0 {
					for _, id := range expired {
						srv.rooms.removeHost(id)
						srv.spectators.removeHost(id)
					}
					log.Printf("expired %d idle browser session(s)", len(expired))
				}
			}
		}
	}()

	mux := http.NewServeMux()
	mux.Handle("/api/", srv)
	mux.Handle("/", newStaticHandler(staticRoot))

	addr := net.JoinHostPort(host, port)
	log.Printf("Truco HTTP API listening on %s", addr)
	if staticRoot != "" {
		log.Printf("Serving browser assets from %s", staticRoot)
	}
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           withGzip(mux),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			log.Printf("graceful shutdown error: %v", err)
		}
		srv.store.closeAll()
	}()
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		stop()
		<-shutdownDone
		log.Fatalf("server error: %v", err)
	}
	<-shutdownDone
}

func resolveStaticRoot() string {
	if envRoot := strings.TrimSpace(os.Getenv("TRUCO_WEB_ROOT")); envRoot != "" {
		if info, err := os.Stat(envRoot); err == nil && info.IsDir() {
			return envRoot
		}
	}

	exePath, err := os.Executable()
	if err == nil {
		exeDir := filepath.Dir(exePath)
		if hasIndexHTML(exeDir) {
			return exeDir
		}
	}

	for _, candidate := range []string{
		filepath.Join("browser-edition", "dist"),
		"dist",
	} {
		if hasIndexHTML(candidate) {
			return candidate
		}
	}

	return ""
}

func hasIndexHTML(root string) bool {
	info, err := os.Stat(filepath.Join(root, "index.html"))
	return err == nil && !info.IsDir()
}

var hashedAssetRe = regexp.MustCompile(`\.[a-f0-9]{8,}\.[^./]+$`)

func newStaticHandler(root string) http.Handler {
	if root == "" {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		})
	}

	fileServer := http.FileServer(http.Dir(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/" {
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, filepath.Join(root, "index.html"))
			return
		}

		assetPath := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(filepath.Clean(r.URL.Path), "/")))
		if info, err := os.Stat(assetPath); err == nil && !info.IsDir() {
			if r.URL.Path == "/sw.js" {
				w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
				w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			} else if r.URL.Path == "/manifest.webmanifest" {
				w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
				w.Header().Set("Cache-Control", "no-cache")
			} else if strings.HasPrefix(r.URL.Path, "/assets/") {
				if strings.HasSuffix(r.URL.Path, ".wasm") {
					w.Header().Set("Content-Type", "application/wasm")
				}
				if hashedAssetRe.MatchString(r.URL.Path) {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
			} else if strings.HasSuffix(r.URL.Path, ".png") || strings.HasSuffix(r.URL.Path, ".ico") || strings.HasSuffix(r.URL.Path, ".svg") {
				w.Header().Set("Cache-Control", "public, max-age=86400")
			}
			fileServer.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") || path.Ext(r.URL.Path) != "" {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(root, "index.html"))
	})
}

var gzipWriterPool = sync.Pool{
	New: func() interface{} {
		w, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
		return w
	},
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gw          *gzip.Writer
	wroteHeader bool
	wroteBody   bool
	skipGzip    bool
}

func (g *gzipResponseWriter) WriteHeader(code int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	if code == http.StatusNoContent || code == http.StatusNotModified {
		g.skipGzip = true
		g.ResponseWriter.WriteHeader(code)
		return
	}
	g.Header().Del("Content-Length")
	g.Header().Set("Content-Encoding", "gzip")
	g.Header().Add("Vary", "Accept-Encoding")
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if g.skipGzip {
		return g.ResponseWriter.Write(b)
	}
	g.wroteBody = true
	return g.gw.Write(b)
}

func shouldGzipRequest(r *http.Request) bool {
	if r.Method == http.MethodHead {
		return false
	}
	if strings.TrimSuffix(r.URL.Path, "/") == "/api/ping" || strings.TrimSuffix(r.URL.Path, "/") == "/api/stream" {
		return false
	}
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		return false
	}
	ext := strings.ToLower(path.Ext(r.URL.Path))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".ico", ".woff2", ".gz":
		return false
	default:
		return true
	}
}

func withGzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !shouldGzipRequest(r) {
			next.ServeHTTP(w, r)
			return
		}
		gw := gzipWriterPool.Get().(*gzip.Writer)
		gw.Reset(w)
		grw := &gzipResponseWriter{ResponseWriter: w, gw: gw}
		defer func() {
			if grw.wroteBody && !grw.skipGzip {
				_ = gw.Close()
			}
			gw.Reset(io.Discard)
			gzipWriterPool.Put(gw)
		}()
		next.ServeHTTP(grw, r)
	})
}
