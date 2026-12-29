package main

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"

	"truco-tui/internal/appcore"
	"truco-tui/internal/truco"
)

type spectatorRegistry struct {
	mu          sync.Mutex
	codeToHost  map[string]string
	hostToCode  map[string]string
	watchers    map[string]map[string]struct{} // code -> set of spectator sessionIDs
}

func newSpectatorRegistry() *spectatorRegistry {
	return &spectatorRegistry{
		codeToHost: map[string]string{},
		hostToCode: map[string]string{},
		watchers:   map[string]map[string]struct{}{},
	}
}

func newSpectatorCode() string {
	var b [5]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("entropy source failed")
	}
	return strings.ToUpper(hex.EncodeToString(b[:]))
}

func (sr *spectatorRegistry) ensureCode(hostSessionID string) string {
	sr.mu.Lock()
	defer sr.mu.Unlock()
	if code, ok := sr.hostToCode[hostSessionID]; ok {
		return code
	}
	code := newSpectatorCode()
	sr.hostToCode[hostSessionID] = code
	sr.codeToHost[code] = hostSessionID
	sr.watchers[code] = map[string]struct{}{}
	return code
}

func (sr *spectatorRegistry) hostForCode(code string) string {
	sr.mu.Lock()
	defer sr.mu.Unlock()
	return sr.codeToHost[strings.ToUpper(strings.TrimSpace(code))]
}

func (sr *spectatorRegistry) codeForHost(hostSessionID string) string {
	sr.mu.Lock()
	defer sr.mu.Unlock()
	return sr.hostToCode[hostSessionID]
}

func (sr *spectatorRegistry) addWatcher(code, spectatorSessionID string) int {
	code = strings.ToUpper(strings.TrimSpace(code))
	sr.mu.Lock()
	defer sr.mu.Unlock()
	if _, ok := sr.codeToHost[code]; !ok {
		return 0
	}
	if sr.watchers[code] == nil {
		sr.watchers[code] = map[string]struct{}{}
	}
	sr.watchers[code][spectatorSessionID] = struct{}{}
	return len(sr.watchers[code])
}

func (sr *spectatorRegistry) removeWatcher(code, spectatorSessionID string) {
	code = strings.ToUpper(strings.TrimSpace(code))
	sr.mu.Lock()
	defer sr.mu.Unlock()
	if w, ok := sr.watchers[code]; ok {
		delete(w, spectatorSessionID)
	}
}

func (sr *spectatorRegistry) count(code string) int {
	code = strings.ToUpper(strings.TrimSpace(code))
	sr.mu.Lock()
	defer sr.mu.Unlock()
	return len(sr.watchers[code])
}

func (sr *spectatorRegistry) removeHost(hostSessionID string) {
	sr.mu.Lock()
	defer sr.mu.Unlock()
	code, ok := sr.hostToCode[hostSessionID]
	if !ok {
		return
	}
	delete(sr.hostToCode, hostSessionID)
	delete(sr.codeToHost, code)
	delete(sr.watchers, code)
}

func (srv *apiServer) handleSpectate(sessionID string, bs *browserSession, body map[string]interface{}) (int, map[string]interface{}) {
	code := strings.ToUpper(strings.TrimSpace(strVal(body, "code", "")))
	if code == "" {
		return http.StatusBadRequest, errResult("missing_spectator_code", "spectator code is required")
	}
	hostID := srv.spectators.hostForCode(code)
	if hostID == "" || srv.store.get(hostID) == nil {
		return http.StatusNotFound, errResult("spectator_table_not_found", "table not found or already closed")
	}
	srv.queue.forget(sessionID)
	srv.rooms.removeHost(sessionID)
	srv.spectators.removeHost(sessionID)
	_ = dispatchIntent(bs.rt, appcore.IntentCloseSession, nil)
	if prev := bs.getSpectateCode(); prev != "" && prev != code {
		srv.spectators.removeWatcher(prev, sessionID)
	}
	bs.setSpectateCode(code)
	srv.spectators.addWatcher(code, sessionID)
	out := srv.spectatorResult(bs, requestOptions{slim: true}, false)
	bs.notify()
	return http.StatusOK, out
}

func (srv *apiServer) spectatorResult(bs *browserSession, opts requestOptions, allowUnchanged bool) map[string]interface{} {
	code := bs.getSpectateCode()
	hostID := srv.spectators.hostForCode(code)
	hostBS := srv.store.get(hostID)
	if hostBS == nil || hostBS.rt == nil {
		return map[string]interface{}{
			"ok":            true,
			"mode":          "spectator",
			"sessionClosed": true,
			"spectator": map[string]interface{}{
				"code":   code,
				"count":  0,
				"closed": true,
			},
		}
	}
	bundle, ok := hostBS.rt.ReadOnlySnapshot()
	if !ok {
		return map[string]interface{}{
			"ok":   true,
			"mode": "spectator",
			"spectator": map[string]interface{}{
				"code":  code,
				"count": srv.spectators.count(code),
			},
		}
	}
	masked := maskSpectatorBundle(bundle)
	normalized := normalizeBundleJSON(masked)
	// Never leak private hands or invite keys through spectator responses.
	count := srv.spectators.count(code)
	session := map[string]interface{}{
		"mode":           "spectator",
		"variant":        masked.Variant,
		"spectatorCode":  code,
		"spectatorCount": count,
	}
	rev := computeStateRev(normalized, "spectator", masked.Variant, session)
	if allowUnchanged && opts.lastStateRev != "" && rev != "" && opts.lastStateRev == rev {
		return map[string]interface{}{
			"ok":        true,
			"unchanged": true,
			"rev":       rev,
		}
	}
	out := map[string]interface{}{
		"ok":      true,
		"rev":     rev,
		"mode":    "spectator",
		"variant": masked.Variant,
		"bundle":  normalized,
		"session": session,
		"spectator": map[string]interface{}{
			"code":  code,
			"count": count,
		},
	}
	if tt := srv.tables.snapshotForSession(hostID); tt != nil {
		out["turnTimer"] = tt
	}
	return out
}

// maskSpectatorBundle strips ALL private player hands, invite keys, and event logs.
func maskSpectatorBundle(in appcore.SnapshotBundle) appcore.SnapshotBundle {
	out := in
	out.Mode = "spectator"
	out.Diagnostics = appcore.DiagnosticsSnapshot{
		EventBacklog: 0,
		EventLog:     []string{},
	}
	out.UI.Actions = appcore.ActionSnapshot{
		LocalPlayerID:   -1,
		LocalTeam:       -1,
		CanCloseSession: true,
	}
	if in.Lobby != nil {
		lobbyCopy := *in.Lobby
		lobbyCopy.InviteKey = ""
		out.Lobby = &lobbyCopy
	}
	if in.Match != nil {
		m := *in.Match
		m.Players = make([]truco.Player, len(in.Match.Players))
		for i, p := range in.Match.Players {
			cp := p
			// Replace every card with an empty placeholder so spectators see card
			// count (back of cards) without ever receiving Rank or Suit.
			maskedHand := make([]truco.Card, len(p.Hand))
			cp.Hand = maskedHand
			m.Players[i] = cp
		}
		// Never leak unrevealed hands in HandAudit before hand completion.
		if m.HandAudit != nil && !m.CurrentHand.Finished {
			auditCopy := *m.HandAudit
			auditCopy.Reveal = nil
			m.HandAudit = &auditCopy
		}
		out.Match = &m
	}
	return out
}
